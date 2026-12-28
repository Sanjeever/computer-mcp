package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
	"github.com/gofrs/flock"
)

const snapshotLifetime = 60 * time.Second

type Snapshot struct {
	// Arguments for using the returned image's pixels directly on a live step.
	ImageInput *imageInput `json:"image_input,omitempty"`
	// Raw image comparison and patch geometry for opt-in visual observations.
	VisualDiff *visualDiff `json:"visual_diff,omitempty"`
	// Explicit native capture engine used for this image.
	CaptureEngine       string                   `json:"capture_engine,omitempty"`
	Popups              []popupSummary           `json:"popups,omitempty"`
	PopupsTruncated     bool                     `json:"popups_truncated,omitempty"`
	RecommendedWindowID string                   `json:"recommended_window_id,omitempty"`
	Capabilities        *observationCapabilities `json:"capabilities,omitempty"`
	ID                  string                   `json:"snapshot_id"`
	Window              *desktop.Window          `json:"window,omitempty"`
	Displays            []desktop.Display        `json:"displays,omitempty"`
	Elements            []desktop.Element        `json:"elements"`
	Focused             *desktop.ControlSummary  `json:"focused,omitempty"`
	FocusError          string                   `json:"focus_error,omitempty"`
	Truncated           bool                     `json:"truncated"`
	TruncationReasons   []string                 `json:"truncation_reasons,omitempty"`
	Region              desktop.Rect             `json:"region"`
	ImageWidth          int                      `json:"image_width,omitempty"`
	ImageHeight         int                      `json:"image_height,omitempty"`
	ScreenshotOnly      bool                     `json:"screenshot_only,omitempty"`
	Created             time.Time                `json:"created_at"`
	ExpiresAt           time.Time                `json:"expires_at"`
	Scope               desktop.ObserveOptions   `json:"-"`
	CaptureMode         string                   `json:"capture_mode,omitempty"`
	OCR                 []desktop.RecognizedText `json:"ocr,omitempty"`
	OCRTruncated        bool                     `json:"ocr_truncated,omitempty"`
	OCRRequested        bool                     `json:"-"`
	maxWidth            int
}

func (s *Snapshot) stamp() {
	if s.ImageWidth > 0 && s.ImageHeight > 0 {
		if s.Window == nil {
			s.ImageInput = &imageInput{Space: "desktop_image"}
		} else if !s.Window.Menu {
			s.ImageInput = &imageInput{Space: "image", WindowID: s.Window.ID}
		}
	}
	s.Created = time.Now().UTC()
	s.ExpiresAt = s.Created.Add(snapshotLifetime)
}

func (s *Snapshot) expired() bool { return !time.Now().Before(s.ExpiresAt) }

type response struct {
	// A diff becomes the next baseline only after its target is verified.
	pendingFrame *frameBase
	original     []byte
	value        any
	image        []byte
	err          error
	timing       *stageTiming
}
type job struct {
	ctx            context.Context
	run            func(context.Context, *state) response
	result         chan response
	mouseDelivery  atomic.Pointer[mouseObservationResult]
	actionProgress atomic.Pointer[actionResult]
	batchProgress  atomic.Pointer[batchProgress]
	progress       requestProgress
}
type Engine struct {
	// Visual mode is opt-in so existing native-coordinate clients are unchanged.
	visual     bool
	jobs       chan *job
	done       chan struct{}
	stop       context.CancelFunc
	ctx        context.Context
	logTimings bool
}
type state struct {
	// Enable the live image-coordinate and feedback defaults.
	visual bool
	// Metadata for the most recently returned image, independent of UIA churn.
	view           *Snapshot
	visuals        frameHistory
	templates      []visualTemplate
	desktopImage   *Snapshot
	images         imageHistory
	searches       searchHistory
	backend        desktop.Backend
	snapshot       *Snapshot
	previous       *Snapshot
	mouseDelivery  *atomic.Pointer[mouseObservationResult]
	actionProgress *atomic.Pointer[actionResult]
	batchProgress  *atomic.Pointer[batchProgress]
}

func NewEngine(parent context.Context) *Engine {
	return newEngine(parent, desktop.New)
}

func NewVisualEngine(parent context.Context) *Engine {
	return newEngineMode(parent, desktop.New, true)
}

func newEngine(parent context.Context, open func() (desktop.Backend, error)) *Engine {
	return newEngineMode(parent, open, false)
}

func newEngineMode(parent context.Context, open func() (desktop.Backend, error), visual bool) *Engine {
	ctx, cancel := context.WithCancel(parent)
	e := &Engine{
		visual: visual,
		jobs:   make(chan *job, 16), done: make(chan struct{}), stop: cancel, ctx: ctx,
		logTimings: os.Getenv("COMPUTER_MCP_TIMINGS") == "1",
	}
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(e.done)
		var b desktop.Backend
		defer func() {
			if b != nil {
				b.Close()
			}
		}()
		cache, cacheErr := os.UserCacheDir()
		lock := flock.New(filepath.Join(cache, "computer-mcp", "desktop.lock"))
		s := &state{visual: visual}
		for {
			var expiry <-chan time.Time
			cacheOwner, hasCache := b.(desktop.IdleCapture)
			if hasCache {
				expiry = cacheOwner.CaptureExpiry()
			}
			select {
			case <-ctx.Done():
				return
			case <-expiry:
				cacheOwner.ReleaseCapture()
			case j := <-e.jobs:
				if err := j.ctx.Err(); err != nil {
					j.finish(response{err: err})
					continue
				}
				j.progress.begin("desktop_lock")
				if cacheErr != nil {
					j.finish(response{err: cacheErr})
					continue
				}
				if err := os.MkdirAll(filepath.Dir(lock.Path()), 0700); err != nil {
					j.finish(response{err: err})
					continue
				}
				acquired, err := lock.TryLock()
				if err != nil {
					j.finish(response{err: err})
					continue
				}
				if !acquired {
					j.finish(response{err: desktop.Fail("busy", "")})
					continue
				}
				j.progress.begin("request")
				if b == nil {
					b, err = open()
					s.backend = b
				}
				var r response
				if err != nil {
					r.err = err
				} else {
					s.mouseDelivery = &j.mouseDelivery
					s.actionProgress = &j.actionProgress
					s.batchProgress = &j.batchProgress
					r = j.run(j.ctx, s)
					s.mouseDelivery = nil
					s.actionProgress = nil
					s.batchProgress = nil
				}
				if err = lock.Unlock(); err != nil && r.err == nil {
					r.err = err
				}
				j.finish(r)
			}
		}
	}()
	return e
}
func (e *Engine) Close() {
	e.stop()
	select {
	case <-e.done:
	case <-time.After(2 * time.Second):
	}
}
func (e *Engine) call(ctx context.Context, name string, f func(context.Context, *state) response) response {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	stop := context.AfterFunc(e.ctx, cancel)
	defer stop()
	j := &job{run: f, result: make(chan response, 1), progress: requestProgress{tool: name, log: e.logTimings}}
	j.progress.begin("queue")
	j.ctx = desktop.WithStageReporter(ctx, j.progress.begin)
	select {
	case <-e.done:
		return j.withTiming(response{err: context.Canceled})
	case <-ctx.Done():
		return j.withTiming(response{err: ctx.Err()})
	case e.jobs <- j:
	default:
		return response{err: desktop.Fail("busy", "")}
	}
	select {
	case r := <-j.result:
		return j.withTiming(r)
	case <-ctx.Done():
		return j.withTiming(j.interrupted(ctx.Err()))
	case <-e.done:
		return j.withTiming(j.interrupted(context.Canceled))
	}
}

func (j *job) interrupted(err error) response {
	select {
	case r := <-j.result:
		return r
	default:
	}
	// A blocked native call still holds the worker. Return the last published
	// input progress without waiting for the provider.
	if progress := j.batchProgress.Load(); progress != nil {
		return progress.interrupted(err)
	}
	if progress := j.actionProgress.Load(); progress != nil {
		result := *progress
		if result.observing {
			result.observationErr = err
			return response{value: result}
		}
		return response{value: result, err: err}
	}
	if delivered := j.mouseDelivery.Load(); delivered != nil {
		if delivered.transitionPending {
			result := *delivered
			result.transitionErr = err
			return response{value: result}
		}
		if delivered.observationPending {
			return response{value: delivered.failed(err, nil)}
		}
		return response{value: *delivered}
	}
	return response{err: err}
}
func findWindow(b desktop.Backend, id string, active bool) (desktop.Window, error) {
	if manager, ok := b.(desktop.WindowManager); ok && id != "" {
		w, err := manager.LookupWindow(id, false)
		if err != nil || !active || w.Active && w.BlockedBy == "" {
			return w, err
		}
		// 失败时才枚举窗口，为调用方保留前台窗口诊断。
	}
	windows, err := b.Windows()
	if err != nil {
		return desktop.Window{}, err
	}
	for _, w := range windows {
		if (id == "" && w.Active) || w.ID == id {
			if active && w.BlockedBy != "" {
				return w, desktop.Fail("window_blocked", w.BlockedBy)
			}
			if active && !w.Active {
				return w, desktop.Fail("not_active", windowFocusDetail(id, windows))
			}
			return w, nil
		}
	}
	return desktop.Window{}, desktop.Fail("window_not_found", id)
}
func (s *state) current(id string) (*Snapshot, error) {
	snap, err := s.latestSnapshot(id)
	if err != nil {
		return nil, err
	}
	if err := s.validateSnapshotTarget(snap); err != nil {
		return nil, err
	}
	return snap, nil
}

func (s *state) latestSnapshot(id string) (*Snapshot, error) {
	snap := s.snapshot
	if snap == nil {
		return nil, desktop.Fail("stale_snapshot", "no current snapshot; input, wait, window mutations and failed observations invalidate snapshots")
	}
	if snap.ID != id {
		target := "desktop"
		if snap.Window != nil {
			target = "window_id=" + snap.Window.ID
		}
		return nil, desktop.Fail("stale_snapshot", "latest observation is "+target+"; earlier snapshots are invalid")
	}
	return snap, nil
}

func (s *state) validateSnapshotTarget(snap *Snapshot) error {
	if err := snap.checkExpiry(); err != nil {
		return err
	}
	if snap.Window == nil {
		return checkDisplayLayout(s.backend, snap.Displays)
	}
	if snap.Window.Menu {
		menu, _ := observeMenu(s.backend, *snap.Window)
		if menu.ID != snap.Window.ID || menu.Bounds != snap.Window.Bounds {
			return desktop.Fail("stale_snapshot", "menu identity or geometry changed")
		}
		return nil
	}
	w, err := findWindow(s.backend, snap.Window.ID, true)
	var de *desktop.Error
	if err != nil && !(errors.As(err, &de) && de.Code == "not_active" && w.MouseActive) {
		return err
	}
	if w.PID != snap.Window.PID || w.Bounds != snap.Window.Bounds {
		return desktop.Fail("stale_snapshot", "window geometry changed")
	}
	if w.OwnerID != snap.Window.OwnerID {
		return desktop.Fail("stale_snapshot", "window ownership changed")
	}
	return nil
}

func (s *Snapshot) checkExpiry() error {
	if s.expired() {
		return desktop.Fail("stale_snapshot", "snapshot exceeded its 60-second lifetime at "+s.ExpiresAt.Format(time.RFC3339Nano))
	}
	return nil
}
func imagePoint(s *Snapshot, p desktop.Point) (desktop.Point, error) {
	if s.ImageWidth == 0 || s.ImageHeight == 0 {
		return desktop.Point{}, desktop.Fail("invalid_argument", "snapshot has no image; observe the target with screenshot=true and use the new image and snapshot_id")
	}
	if math.IsNaN(p.X) || math.IsNaN(p.Y) || p.X < 0 || p.Y < 0 || p.X >= float64(s.ImageWidth) || p.Y >= float64(s.ImageHeight) {
		return desktop.Point{}, desktop.Fail("invalid_argument", fmt.Sprintf("point (%g,%g) is outside the %dx%d snapshot image; use coordinates from its top-left corner", p.X, p.Y, s.ImageWidth, s.ImageHeight))
	}
	return desktop.Point{X: s.Region.X + p.X*s.Region.Width/float64(s.ImageWidth), Y: s.Region.Y + p.Y*s.Region.Height/float64(s.ImageHeight)}, nil
}

type StatusArgs struct{}
type WindowArgs struct {
	IncludeMinimized bool          `json:"include_minimized,omitempty"`
	Action           string        `json:"action"`
	WindowID         string        `json:"window_id,omitempty"`
	ByApp            string        `json:"by_app,omitempty"`
	ByTitle          string        `json:"by_title,omitempty"`
	Timeout          int           `json:"timeout_ms,omitempty"`
	Bounds           *desktop.Rect `json:"bounds,omitempty"`
}
type ObserveArgs struct {
	// An explicit image request always shows a full view in visual mode.
	resetVisual bool
	// Return a baseline, a changed crop or an unchanged receipt.
	VisualDiff bool `json:"visual_diff,omitempty"`
	// Opt-in native capture engine.
	CaptureEngine string `json:"capture_engine,omitempty"`
	// Magnification for small screenshot regions.
	Scale           int           `json:"scale,omitempty"`
	InteractiveOnly bool          `json:"interactive_only,omitempty"`
	VisibleOnly     bool          `json:"visible_only,omitempty"`
	Desktop         bool          `json:"desktop,omitempty"`
	WindowID        string        `json:"window_id,omitempty"`
	Screenshot      bool          `json:"screenshot,omitempty"`
	ScreenshotOnly  bool          `json:"screenshot_only,omitempty"`
	MaxElements     int           `json:"max_elements,omitempty"`
	MaxWidth        int           `json:"max_width,omitempty"`
	Region          *desktop.Rect `json:"region,omitempty"`
	RootID          string        `json:"root_id,omitempty"`
	SnapshotID      string        `json:"snapshot_id,omitempty"`
	Text            string        `json:"text,omitempty"`
	Role            string        `json:"role,omitempty"`
	AutomationID    string        `json:"automation_id,omitempty"`
	Compact         bool          `json:"compact,omitempty"`
	MaxDepth        int           `json:"max_depth,omitempty"`
	SinceSnapshotID string        `json:"since_snapshot_id,omitempty"`
	CaptureMode     string        `json:"capture_mode,omitempty"`
	OCR             bool          `json:"ocr,omitempty"`
}
type ClickArgs struct {
	SnapshotID        string             `json:"snapshot_id"`
	ElementID         string             `json:"element_id,omitempty"`
	Point             *desktop.Point     `json:"point,omitempty"`
	ReportHit         *bool              `json:"report_hit,omitempty"`
	Button            string             `json:"button,omitempty"`
	Count             int                `json:"count,omitempty"`
	HoldKeys          []string           `json:"hold_keys,omitempty"`
	ObserveAfter      *MouseObservation  `json:"observe_after,omitempty"`
	CaptureTransition *TransitionOptions `json:"capture_transition,omitempty"`
}
type MoveArgs struct {
	SnapshotID        string             `json:"snapshot_id"`
	Point             desktop.Point      `json:"point"`
	Hover             int                `json:"hover_ms,omitempty"`
	CaptureTransition *TransitionOptions `json:"capture_transition,omitempty"`
}
type TypeArgs struct {
	WindowID     string `json:"window_id"`
	Text         string `json:"text"`
	AutoActivate bool   `json:"auto_activate,omitempty"`
	FocusName    string `json:"focus_name,omitempty"`
	Timeout      int    `json:"timeout_ms,omitempty"`
}
type KeyArgs struct {
	WindowID     string   `json:"window_id"`
	Keys         []string `json:"keys"`
	AutoActivate bool     `json:"auto_activate,omitempty"`
	FocusName    string   `json:"focus_name,omitempty"`
	Timeout      int      `json:"timeout_ms,omitempty"`
}
type ScrollArgs struct {
	SnapshotID string        `json:"snapshot_id"`
	Point      desktop.Point `json:"point"`
	DX         int           `json:"delta_x,omitempty"`
	DY         int           `json:"delta_y,omitempty"`
	HoldKeys   []string      `json:"hold_keys,omitempty"`
}
type DragArgs struct {
	SnapshotID   string            `json:"snapshot_id"`
	From         *desktop.Point    `json:"from,omitempty"`
	To           *desktop.Point    `json:"to,omitempty"`
	Path         []desktop.Point   `json:"path,omitempty"`
	Duration     int               `json:"duration_ms,omitempty"`
	HoldKeys     []string          `json:"hold_keys,omitempty"`
	ObserveAfter *MouseObservation `json:"observe_after,omitempty"`
}
type WaitArgs struct {
	WindowID  string `json:"window_id"`
	Text      string `json:"text,omitempty"`
	Timeout   int    `json:"timeout_ms,omitempty"`
	Active    bool   `json:"active,omitempty"`
	Focused   bool   `json:"focused,omitempty"`
	FocusName string `json:"focus_name,omitempty"`
}

func invalid(detail string) response { return response{err: desktop.Fail("invalid_argument", detail)} }
func delivered(err error) response {
	return response{value: map[string]any{"input_delivered": err == nil}, err: err}
}

func status(ctx context.Context, s *state, _ StatusArgs) response {
	v, err := s.backend.Status()
	return response{value: v, err: err}
}
func window(ctx context.Context, s *state, a WindowArgs) response {
	manager, managed := s.backend.(desktop.WindowManager)
	extended := slices.Contains([]string{"restore", "minimize", "maximize", "show_noactivate", "close", "topmost", "not_topmost"}, a.Action)
	if a.IncludeMinimized && a.Action != "list" {
		return invalid("include_minimized requires list")
	}
	if !managed && (extended || a.IncludeMinimized) {
		return response{err: desktop.Fail("unsupported_operation", "Windows window management")}
	}
	if a.Timeout < 0 || a.Timeout > 10000 || (a.Timeout != 0 && a.Action != "activate") {
		return invalid("timeout_ms: 1..10000, for activate only")
	}
	if a.WindowID != "" && (a.ByApp != "" || a.ByTitle != "") {
		return invalid("window_id cannot be combined with by_app or by_title")
	}
	if a.Action == "list" {
		if a.WindowID != "" || a.Bounds != nil {
			return invalid("list does not accept window_id or bounds")
		}
		var v []desktop.Window
		var err error
		if a.IncludeMinimized {
			v, err = manager.ListWindows(true)
		} else {
			v, err = s.backend.Windows()
		}
		v = selectWindows(v, a.ByApp, a.ByTitle)
		return response{value: map[string]any{"windows": v}, err: err}
	}
	if (a.WindowID == "" && a.ByApp == "" && a.ByTitle == "") || (!extended && a.Action != "activate" && a.Action != "move") {
		return invalid("valid window operation and target required")
	}
	if a.Action == "move" && (a.Bounds == nil || !a.Bounds.Valid()) {
		return invalid("valid bounds required")
	}
	if a.Action != "move" && a.Bounds != nil {
		return invalid("bounds require move")
	}
	if a.WindowID == "" {
		var all []desktop.Window
		var err error
		if extended {
			all, err = manager.ListWindows(true)
		} else {
			all, err = s.backend.Windows()
		}
		if err != nil {
			return response{err: err}
		}
		matches := selectWindows(all, a.ByApp, a.ByTitle)
		if len(matches) == 0 {
			return response{err: desktop.Fail("window_not_found", "selector matched no windows")}
		}
		if len(matches) != 1 {
			return response{err: desktop.Fail("ambiguous_window", fmt.Sprintf("%d windows match; use list with the same filters and select window_id", len(matches)))}
		}
		a.WindowID = matches[0].ID
	}
	var w desktop.Window
	var err error
	if extended {
		w, err = manager.LookupWindow(a.WindowID, true)
	} else {
		w, err = findWindow(s.backend, a.WindowID, false)
	}
	if err != nil {
		return response{err: err}
	}
	if err := ctx.Err(); err != nil {
		return response{err: err}
	}
	r := desktop.Rect{}
	if a.Bounds != nil {
		r = *a.Bounds
	}
	s.snapshot = nil
	if a.Action == "activate" {
		w, err = activateWindow(ctx, s.backend, w, a.Timeout)
		return response{value: w, err: err}
	}
	if err = s.backend.Window(w, a.Action, r); err != nil {
		return response{err: err}
	}
	if a.Action == "close" {
		return response{value: map[string]any{"window_id": w.ID, "delivery": "delivered_unverified"}}
	}
	if extended {
		w, err = manager.LookupWindow(a.WindowID, true)
	} else {
		w, err = findWindow(s.backend, a.WindowID, false)
	}
	return response{value: w, err: err}
}
func selectWindows(windows []desktop.Window, app, title string) []desktop.Window {
	result := make([]desktop.Window, 0, len(windows))
	for _, w := range windows {
		if app != "" && !strings.EqualFold(w.App, app) && !strings.EqualFold(w.AppID, app) {
			continue
		}
		if title != "" && !strings.Contains(strings.ToLower(w.Title), strings.ToLower(title)) {
			continue
		}
		result = append(result, w)
	}
	return result
}
func observe(ctx context.Context, s *state, a ObserveArgs) response {
	if s.visual && !a.VisualDiff && (a.Desktop || a.ScreenshotOnly) && !a.OCR && a.Scale <= 1 && a.MaxElements == 0 {
		a.resetVisual = true
		a.VisualDiff = true
	}
	r := observeTarget(ctx, s, a, nil)
	if r.err == nil {
		s.commitObservation(&r)
	}
	return r
}

func (s *state) commitObservation(r *response) {
	if r.pendingFrame != nil {
		s.visuals.remember(*r.pendingFrame)
		r.pendingFrame = nil
	}
	if len(r.image) > 0 {
		s.rememberImage(s.snapshot)
	}
}

func observeTarget(ctx context.Context, s *state, a ObserveArgs, target *desktop.Window) response {
	if a.Scale < 0 || a.Scale > 4 || a.Scale > 1 && (a.Region == nil || !a.Screenshot && !a.ScreenshotOnly && !a.Desktop) {
		return invalid("scale: 1..4 with a screenshot region")
	}
	if (a.VisibleOnly || a.InteractiveOnly) && runtime.GOOS != "windows" {
		return response{err: desktop.Fail("unsupported_operation", "visible_only and interactive_only")}
	}
	if a.AutomationID != "" {
		if runtime.GOOS != "windows" {
			return response{err: desktop.Fail("unsupported_operation", "automation_id")}
		}
		if a.Desktop || len(a.AutomationID) > 512 {
			return invalid("automation_id requires window mode and at most 512 bytes")
		}
	}
	hasSemanticFilters := a.RootID != "" || a.Text != "" || a.Role != "" || a.AutomationID != "" || a.Compact || a.VisibleOnly || a.InteractiveOnly || a.MaxDepth != 0 || a.SinceSnapshotID != ""
	if a.VisualDiff {
		if hasSemanticFilters || a.OCR || a.Scale > 1 || a.MaxElements != 0 {
			return invalid("visual_diff requires image-only observation without OCR, scaling or control filters")
		}
		a.Screenshot = true
		a.ScreenshotOnly = !a.Desktop
	}
	if a.ScreenshotOnly {
		if a.Desktop || hasSemanticFilters {
			return invalid("screenshot_only requires window mode without semantic filters or diffs")
		}
		a.Screenshot = true
	}
	if a.OCR && !a.Screenshot && !a.Desktop {
		return invalid("ocr requires screenshot=true")
	}
	if a.OCR {
		capabilities, err := s.backend.Status()
		if err != nil {
			return response{err: err}
		}
		if !capabilities.OCR {
			return response{err: desktop.Fail("unsupported_operation", "OCR is unavailable on this platform")}
		}
	}
	if a.CaptureMode != "" && a.CaptureMode != "window" && a.CaptureMode != "screen" {
		return invalid("capture_mode: window or screen")
	}
	switch a.CaptureEngine {
	case "":
	case "auto":
		if !a.Desktop && !a.Screenshot {
			return invalid("auto requires a screenshot")
		}
	case "gdi":
		if !a.Desktop && (a.CaptureMode != "screen" || !a.Screenshot) {
			return invalid("gdi requires desktop=true or a screen screenshot")
		}
	case "dxgi":
		if !a.Desktop && (a.CaptureMode != "screen" || !a.Screenshot) {
			return invalid("dxgi requires desktop=true or a screen screenshot")
		}
	case "wgc", "print_window":
		if a.Desktop || a.CaptureMode == "screen" || !a.Screenshot {
			return invalid("wgc and print_window require a window screenshot")
		}
	default:
		return invalid("unknown capture_engine")
	}
	if a.Desktop && a.CaptureMode == "window" {
		return invalid("desktop mode requires screen capture")
	}
	if !a.Desktop && !a.Screenshot && a.CaptureMode != "" {
		return invalid("capture_mode requires screenshot=true")
	}
	if a.MaxDepth == 0 {
		a.MaxDepth = 64
	}
	if a.MaxDepth < 1 || a.MaxDepth > 64 || len(a.Text) > 1024 || len(a.Role) > 128 {
		return invalid("max_depth: 1..64; text <=1024 bytes; role <=128 bytes")
	}
	if (a.RootID == "") != (a.SnapshotID == "") {
		return invalid("root_id requires snapshot_id and vice versa")
	}
	if a.RootID != "" {
		if s.snapshot == nil || s.snapshot.ID != a.SnapshotID || s.snapshot.expired() || s.snapshot.Window == nil {
			return response{err: desktop.Fail("stale_snapshot", "subtree root")}
		}
		if a.WindowID != "" && a.WindowID != s.snapshot.Window.ID {
			return invalid("subtree belongs to another window")
		}
		a.WindowID = s.snapshot.Window.ID
		found := false
		for _, e := range s.snapshot.Elements {
			if e.ID == a.RootID {
				found = true
				break
			}
		}
		if !found {
			return response{err: desktop.Fail("stale_snapshot", "subtree root")}
		}
	}
	if a.SinceSnapshotID != "" && (s.previous == nil || s.previous.ID != a.SinceSnapshotID) {
		return response{err: desktop.Fail("stale_snapshot", "diff base is not the latest observation")}
	}
	if a.SinceSnapshotID != "" && s.previous.ScreenshotOnly {
		return invalid("diff requires a base observation with accessibility elements")
	}
	if a.MaxElements == 0 {
		a.MaxElements = 200
	}
	if a.MaxWidth == 0 {
		a.MaxWidth = 1440
	}
	if a.MaxElements < 1 || a.MaxElements > 1000 || a.MaxWidth < 320 || a.MaxWidth > 2560 {
		return invalid("max_elements: 1..1000; max_width: 320..2560")
	}
	if a.Desktop {
		if a.RootID != "" || a.Text != "" || a.Role != "" || a.Compact || a.VisibleOnly || a.InteractiveOnly || a.SinceSnapshotID != "" {
			return invalid("desktop mode does not accept semantic filters or diffs")
		}
		if a.WindowID != "" {
			return invalid("desktop mode does not accept window_id")
		}
		s.snapshot = nil
		desktop.ReportStage(ctx, "display_layout")
		status, err := s.backend.Status()
		if err != nil {
			return response{err: err}
		}
		if len(status.Displays) == 0 {
			return invalid("no active displays")
		}
		region := status.Displays[0].Bounds
		if a.Region != nil {
			region = *a.Region
		}
		if !region.Valid() {
			return invalid("invalid capture region")
		}
		intersects := false
		for _, d := range status.Displays {
			r := d.Bounds
			if region.X < r.X+r.Width && region.X+region.Width > r.X && region.Y < r.Y+r.Height && region.Y+region.Height > r.Y {
				intersects = true
				break
			}
		}
		if !intersects {
			return invalid("region is outside active displays")
		}
		a.CaptureEngine, err = selectCaptureEngine(s.backend, a.CaptureEngine, nil, true)
		if err != nil {
			return response{err: err}
		}
		if a.VisualDiff {
			a.CaptureMode = "screen"
			return s.visualObservation(ctx, a, nil, region, status.Displays)
		}
		desktop.ReportStage(ctx, "capture")
		var capture desktop.Capture
		if gpuCapture(a.CaptureEngine) {
			capture, region, err = captureFrame(ctx, s.backend, a.CaptureEngine, nil, region, a.MaxWidth)
		} else {
			capture, err = s.backend.Capture(ctx, region, a.MaxWidth)
		}
		if err == nil && a.Scale > 1 {
			capture, err = magnify(capture, a.Scale)
		}
		if err != nil {
			return response{err: err}
		}
		if err = ctx.Err(); err != nil {
			return response{err: err}
		}
		token := make([]byte, 16)
		if _, err = rand.Read(token); err != nil {
			return response{err: err}
		}
		snap := &Snapshot{ID: hex.EncodeToString(token), Displays: slices.Clone(status.Displays), Elements: []desktop.Element{}, Region: region, ImageWidth: capture.Width, ImageHeight: capture.Height, CaptureMode: "screen", maxWidth: a.MaxWidth}
		snap.CaptureEngine = a.CaptureEngine
		if a.OCR {
			if err := recognize(ctx, s.backend, snap, capture, a.MaxElements); err != nil {
				return response{err: err}
			}
		}
		snap.stamp()
		s.snapshot = snap
		s.previous = snap
		s.desktopImage = snap
		return response{value: snap, image: capture.Data}
	}
	if !a.Screenshot && a.MaxWidth != 1440 {
		return invalid("max_width requires screenshot=true")
	}
	s.snapshot = nil
	var w desktop.Window
	if target != nil {
		w = *target
	} else if s.previous != nil && s.previous.Window != nil && s.previous.Window.Menu && a.WindowID == s.previous.Window.ID {
		w, _ = observeMenu(s.backend, *s.previous.Window)
		if w.ID != a.WindowID {
			return response{err: desktop.Fail("stale_snapshot", "menu identity changed; observe its owner again")}
		}
	} else {
		var err error
		desktop.ReportStage(ctx, "window_list")
		w, err = findWindow(s.backend, a.WindowID, false)
		if err != nil {
			return response{err: err}
		}
	}
	if !w.Bounds.Valid() {
		return invalid("window has no visible bounds")
	}
	if w.Menu && a.Screenshot {
		if a.CaptureMode == "window" || a.CaptureEngine == "wgc" || a.CaptureEngine == "print_window" {
			return invalid("menu screenshots require capture_mode=screen")
		}
		if hasSemanticFilters {
			return invalid("menu screenshots do not accept semantic filters or diffs")
		}
		a.CaptureMode = "screen"
		a.ScreenshotOnly = true
	}
	region := w.Bounds
	if a.Region != nil {
		region = *a.Region
		if !rectWithin(region, w.Bounds) {
			return invalid(fmt.Sprintf("region %+v is outside window bounds %+v; use desktop coordinates", region, w.Bounds))
		}
	}
	if a.Screenshot {
		engine, err := selectCaptureEngine(s.backend, a.CaptureEngine, &w, a.CaptureMode == "screen")
		if err != nil {
			return response{err: err}
		}
		a.CaptureEngine = engine
	}
	if a.VisualDiff {
		if w.Menu {
			return invalid("use a desktop region for menu visual diffs")
		}
		if a.CaptureMode == "" {
			a.CaptureMode = "window"
		}
		return s.visualObservation(ctx, a, &w, region, nil)
	}
	options := desktop.ObserveOptions{Limit: a.MaxElements, RootID: a.RootID, Region: a.Region, Text: a.Text, Role: a.Role, AutomationID: a.AutomationID, Compact: a.Compact, MaxDepth: a.MaxDepth}
	options.VisibleOnly, options.InteractiveOnly = a.VisibleOnly, a.InteractiveOnly
	if a.SinceSnapshotID != "" && (s.previous.Window == nil || s.previous.Window.ID != w.ID || !sameScope(s.previous.Scope, options) || s.previous.OCRRequested != a.OCR) {
		return invalid("diff requires the same window and observation filters")
	}
	var elements []desktop.Element
	var truncated desktop.Truncation
	var err error
	if !a.ScreenshotOnly {
		desktop.ReportStage(ctx, "accessibility")
		elements, truncated, err = s.backend.Observe(ctx, w, options)
		if err != nil {
			return response{err: err}
		}
	}
	if elements == nil {
		elements = []desktop.Element{}
	}
	elements = slices.Clone(elements)
	for i := range elements {
		elements[i].Name = clip(elements[i].Name, 512)
		if len(elements[i].AutomationID) > 512 {
			elements[i].AutomationID = ""
		}
		elements[i].Value = clip(elements[i].Value, 1024)
		if elements[i].Password {
			elements[i].Value = ""
		}
	}
	token := make([]byte, 16)
	if _, err = rand.Read(token); err != nil {
		return response{err: err}
	}
	snap := &Snapshot{
		ID: hex.EncodeToString(token), Window: &w, Elements: elements, Region: region, Scope: options,
		Truncated: truncated != 0, TruncationReasons: truncated.Reasons(), ScreenshotOnly: a.ScreenshotOnly,
	}
	if !a.ScreenshotOnly && !w.Menu {
		snap.Capabilities = describeCapabilities(snap)
	}
	if observer, ok := s.backend.(desktop.PopupObserver); ok && !w.Menu {
		popups, err := observer.OwnedPopups(w)
		if err != nil {
			return response{err: err}
		}
		snap.describePopups(popups)
	}
	var data []byte
	if a.Screenshot {
		var capture desktop.Capture
		desktop.ReportStage(ctx, "capture")
		if a.CaptureMode == "" {
			a.CaptureMode = "window"
		}
		snap.CaptureEngine = a.CaptureEngine
		if gpuCapture(a.CaptureEngine) {
			capture, snap.Region, err = captureFrame(ctx, s.backend, a.CaptureEngine, &w, region, a.MaxWidth)
		} else if a.CaptureMode == "window" {
			capture, err = s.backend.CaptureWindow(ctx, w, region, a.MaxWidth)
		} else {
			capture, err = s.backend.Capture(ctx, region, a.MaxWidth)
		}
		if err == nil && a.Scale > 1 {
			capture, err = magnify(capture, a.Scale)
		}
		if err != nil {
			return response{err: err}
		}
		data = capture.Data
		snap.ImageWidth = capture.Width
		snap.ImageHeight = capture.Height
		snap.CaptureMode = a.CaptureMode
		snap.maxWidth = a.MaxWidth
		if a.OCR {
			if err := recognize(ctx, s.backend, snap, capture, a.MaxElements); err != nil {
				return response{err: err}
			}
		}
	}
	if err = ctx.Err(); err != nil {
		return response{err: err}
	}
	if w.Menu {
		current, _ := observeMenu(s.backend, w)
		if current.ID != w.ID || current.Bounds != w.Bounds {
			return response{err: desktop.Fail("stale_snapshot", "menu changed during observation")}
		}
	}
	snap.stamp()
	s.snapshot = snap
	var value any = snap
	if a.SinceSnapshotID != "" {
		value = diffSnapshots(s.previous, snap)
	}
	s.previous = snap
	return response{value: value, image: data}
}

func rectWithin(region, bounds desktop.Rect) bool {
	return region.Valid() && bounds.Contains(desktop.Point{X: region.X, Y: region.Y}) &&
		region.X+region.Width <= bounds.X+bounds.Width && region.Y+region.Height <= bounds.Y+bounds.Height
}
func clip(v string, n int) string {
	r := []rune(v)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return v
}
func click(ctx context.Context, s *state, a ClickArgs) response {
	if (a.ElementID == "") == (a.Point == nil) {
		return invalid("provide exactly one of element_id or point")
	}
	if a.Button == "" {
		a.Button = "left"
	}
	if a.Count == 0 {
		a.Count = 1
	}
	if (a.Button != "left" && a.Button != "right" && a.Button != "middle") || a.Count < 1 || a.Count > 2 {
		return invalid("button: left/right/middle; count: 1/2")
	}
	snap, err := s.mouseSnapshot(a.SnapshotID, a.HoldKeys)
	if err != nil {
		return response{err: err}
	}
	if err := a.ObserveAfter.validate(snap); err != nil {
		return response{err: err}
	}
	var transition *transitionCapture
	if a.CaptureTransition != nil {
		transition, err = beginTransition(ctx, s.backend, snap, a.CaptureTransition)
		if err != nil {
			return response{err: err}
		}
		if _, err := s.mouseSnapshot(a.SnapshotID, a.HoldKeys); err != nil {
			return response{err: err}
		}
	}
	p, hit, err := clickPoint(ctx, s.backend, snap, a, a.ReportHit == nil)
	if err != nil {
		return response{err: err}
	}
	if a.ReportHit != nil && *a.ReportHit {
		observer, ok := s.backend.(desktop.ClickHitObserver)
		if !ok {
			return response{err: desktop.Fail("unsupported_operation", "report_hit is available on Windows")}
		}
		desktop.ReportStage(ctx, "hit_test")
		value := observer.ClickHit(ctx, p)
		if err := ctx.Err(); err != nil {
			return response{err: err}
		}
		// UIA can block while the target or display layout changes.
		if _, err := s.mouseSnapshot(a.SnapshotID, a.HoldKeys); err != nil {
			return response{err: err}
		}
		if _, _, err := clickPoint(ctx, s.backend, snap, a, false); err != nil {
			return response{err: err}
		}
		if value.Control != nil {
			value.Control.Role = clip(value.Control.Role, 128)
			value.Control.Name = clip(value.Control.Name, 512)
		}
		hit = &value
	}
	if err := ctx.Err(); err != nil {
		return response{err: err}
	}
	s.snapshot = nil
	desktop.ReportStage(ctx, "input")
	dispatchedAt := time.Now()
	err = s.backend.Input(ctx, "click", desktop.Input{Point: p, Button: a.Button, Count: a.Count, HoldKeys: a.HoldKeys})
	if err != nil || a.ObserveAfter == nil && hit == nil && transition == nil {
		return delivered(err)
	}
	result := s.confirmMouseInput(mouseObservationResult{Hit: hit, transitionPending: transition != nil, observationPending: a.ObserveAfter != nil})
	if transition != nil {
		result = transition.afterInput(ctx, s, result, dispatchedAt)
	}
	if a.ObserveAfter == nil {
		return response{value: result}
	}
	return observeAfterMouseInput(ctx, s, snap, *a.ObserveAfter, result)
}

func clickPoint(ctx context.Context, backend desktop.Backend, snap *Snapshot, a ClickArgs, reportWindow bool) (desktop.Point, *desktop.ClickHit, error) {
	var p desktop.Point
	var err error
	if a.Point != nil {
		p, err = imagePoint(snap, *a.Point)
		if err != nil {
			return p, nil, err
		}
		if observer, ok := backend.(desktop.ClickHitObserver); ok && reportWindow {
			hit, err := observer.ClickWindowHit(snap.Window, p)
			return p, &hit, err
		}
		if snap.Window != nil {
			err = backend.CheckPoint(*snap.Window, p, snap.CaptureMode == "screen")
		}
	} else {
		var old *desktop.Element
		for i := range snap.Elements {
			if snap.Elements[i].ID == a.ElementID {
				old = &snap.Elements[i]
				break
			}
		}
		if old == nil {
			return p, nil, desktop.Fail("stale_snapshot", a.ElementID)
		}
		var now desktop.Element
		now, err = backend.Resolve(a.ElementID)
		if err == nil && (now.Role != old.Role || clip(now.Name, 512) != old.Name || now.Bounds != old.Bounds || !now.Enabled || !now.Bounds.Valid()) {
			err = desktop.Fail("stale_snapshot", a.ElementID)
		}
		if err == nil {
			p, err = backend.ElementClickPoint(ctx, *snap.Window, now)
		}
	}
	return p, nil, err
}
func validateHoldKeys(keys []string) error {
	seen := map[string]bool{}
	for _, k := range keys {
		if seen[k] || (k != "ctrl" && k != "alt" && k != "shift" && k != "meta" && k != "space") {
			return desktop.Fail("invalid_argument", "hold_keys accepts unique ctrl, alt, shift, meta, space keys")
		}
		seen[k] = true
	}
	return nil
}

func (s *state) mouseSnapshot(id string, keys []string) (*Snapshot, error) {
	if err := validateHoldKeys(keys); err != nil {
		return nil, err
	}
	snap, err := s.current(id)
	if err != nil || len(keys) == 0 {
		return snap, err
	}
	if snap.Window == nil {
		return nil, desktop.Fail("invalid_argument", "hold_keys requires an active window snapshot")
	}
	_, err = findWindow(s.backend, snap.Window.ID, true)
	return snap, err
}
func move(ctx context.Context, s *state, a MoveArgs) response {
	if a.Hover < 0 || a.Hover > 3000 {
		return invalid("hover_ms: 0..3000")
	}
	snap, err := s.current(a.SnapshotID)
	if err != nil {
		return response{err: err}
	}
	p, err := imagePoint(snap, a.Point)
	if err != nil {
		return response{err: err}
	}
	var transition *transitionCapture
	if a.CaptureTransition != nil {
		transition, err = beginTransition(ctx, s.backend, snap, a.CaptureTransition)
		if err != nil {
			return response{err: err}
		}
		if err := s.validateSnapshotTarget(snap); err != nil {
			return response{err: err}
		}
	}
	if snap.Window != nil {
		if err := s.backend.CheckPoint(*snap.Window, p, snap.CaptureMode == "screen"); err != nil {
			return response{err: err}
		}
	}
	if err := ctx.Err(); err != nil {
		return response{err: err}
	}
	s.snapshot = nil
	desktop.ReportStage(ctx, "input")
	dispatchedAt := time.Now()
	if err := s.backend.Input(ctx, "move", desktop.Input{Point: p}); err != nil {
		return delivered(err)
	}
	hoverUntil := time.Now().Add(time.Duration(a.Hover) * time.Millisecond)
	var result mouseObservationResult
	if transition != nil {
		result = s.confirmMouseInput(mouseObservationResult{transitionPending: true})
		result = transition.afterInput(ctx, s, result, dispatchedAt)
	}
	if remaining := time.Until(hoverUntil); remaining > 0 {
		timer := time.NewTimer(remaining)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			if transition == nil {
				return delivered(ctx.Err())
			}
		case <-timer.C:
		}
	}
	if transition != nil {
		return response{value: result}
	}
	return delivered(nil)
}
func typeText(ctx context.Context, s *state, a TypeArgs) response {
	if a.WindowID == "" || len(a.Text) == 0 || len(a.Text) > 65536 || strings.ContainsRune(a.Text, 0) {
		return invalid("window_id and 1..65536 bytes of non-NUL text required")
	}
	if err := prepareKeyboard(ctx, s, a.WindowID, a.AutoActivate, a.FocusName, a.Timeout); err != nil {
		return response{err: err}
	}
	s.snapshot = nil
	desktop.ReportStage(ctx, "input")
	return delivered(s.backend.Input(ctx, "type", desktop.Input{Text: a.Text}))
}
func key(ctx context.Context, s *state, a KeyArgs) response {
	if a.WindowID == "" {
		return invalid("window_id and 1..5 keys required")
	}
	if err := validateChord(a.Keys); err != nil {
		return response{err: err}
	}
	if err := prepareKeyboard(ctx, s, a.WindowID, a.AutoActivate, a.FocusName, a.Timeout); err != nil {
		return response{err: err}
	}
	s.snapshot = nil
	desktop.ReportStage(ctx, "input")
	return delivered(s.backend.Input(ctx, "key", desktop.Input{Keys: canonicalKeys(a.Keys)}))
}

func canonicalKey(k string) string {
	if strings.EqualFold(k, "esc") {
		return "escape"
	}
	return k
}

// A valid chord has only one non-modifier, always at the end.
func canonicalKeys(keys []string) []string {
	if last := len(keys) - 1; last >= 0 && canonicalKey(keys[last]) != keys[last] {
		keys = slices.Clone(keys)
		keys[last] = canonicalKey(keys[last])
	}
	return keys
}

func validateChord(keys []string) error {
	if len(keys) < 1 || len(keys) > 5 {
		return desktop.Fail("invalid_argument", "1..5 keys required")
	}
	seen := map[string]bool{}
	normal := 0
	for _, k := range keys {
		k = canonicalKey(k)
		if seen[k] || !desktop.ValidKey(k) {
			return desktop.Fail("invalid_argument", "unknown or repeated key: "+k)
		}
		seen[k] = true
		if k != "ctrl" && k != "alt" && k != "shift" && k != "meta" {
			normal++
		}
	}
	if normal != 1 {
		return desktop.Fail("invalid_argument", "a chord requires exactly one non-modifier key")
	}
	if slices.Contains([]string{"ctrl", "alt", "shift", "meta"}, keys[len(keys)-1]) {
		return desktop.Fail("invalid_argument", "put modifiers before the final key")
	}
	return nil
}
func scroll(ctx context.Context, s *state, a ScrollArgs) response {
	if a.DX < -100 || a.DX > 100 || a.DY < -100 || a.DY > 100 || (a.DX == 0 && a.DY == 0) {
		return invalid("nonzero wheel delta in -100..100 required")
	}
	snap, err := s.mouseSnapshot(a.SnapshotID, a.HoldKeys)
	if err != nil {
		return response{err: err}
	}
	p, err := imagePoint(snap, a.Point)
	if err != nil {
		return response{err: err}
	}
	if snap.Window != nil {
		if err := s.backend.CheckPoint(*snap.Window, p, false); err != nil {
			return response{err: err}
		}
	}
	s.snapshot = nil
	return delivered(s.backend.Input(ctx, "scroll", desktop.Input{Point: p, DX: a.DX, DY: a.DY, HoldKeys: a.HoldKeys}))
}
func drag(ctx context.Context, s *state, a DragArgs) response {
	path := a.Path
	if path != nil {
		if a.From != nil || a.To != nil {
			return invalid("provide either from and to, or path with 2..128 image points")
		}
	} else {
		if a.From == nil || a.To == nil {
			return invalid("provide either from and to, or path with 2..128 image points")
		}
		path = []desktop.Point{*a.From, *a.To}
	}
	duration, err := dragDuration(path, a.Duration)
	if err != nil {
		return response{err: err}
	}
	snap, err := s.mouseSnapshot(a.SnapshotID, a.HoldKeys)
	if err != nil {
		return response{err: err}
	}
	if err := a.ObserveAfter.validate(snap); err != nil {
		return response{err: err}
	}
	points, err := mapDragPath(ctx, snap, path)
	if err != nil {
		return response{err: err}
	}
	if err := checkDragPath(ctx, s.backend, snap.Window, points); err != nil {
		return response{err: err}
	}
	s.snapshot = nil
	desktop.ReportStage(ctx, "input")
	err = s.backend.Input(ctx, "drag", desktop.Input{Path: points, Duration: duration, HoldKeys: a.HoldKeys})
	if err != nil || a.ObserveAfter == nil {
		return delivered(err)
	}
	return observeAfterMouseInput(ctx, s, snap, *a.ObserveAfter, s.confirmMouseInput(mouseObservationResult{observationPending: true}))
}

func dragDuration(path []desktop.Point, duration int) (int, error) {
	if len(path) < 2 || len(path) > 128 {
		return 0, desktop.Fail("invalid_argument", "path must contain 2..128 image points")
	}
	if duration == 0 {
		return 500, nil
	}
	if duration < 100 || duration > 3000 {
		return 0, desktop.Fail("invalid_argument", "duration_ms: 100..3000")
	}
	return duration, nil
}

func mapDragPath(ctx context.Context, snap *Snapshot, path []desktop.Point) ([]desktop.Point, error) {
	points := make([]desktop.Point, len(path))
	for i, point := range path {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		mapped, err := imagePoint(snap, point)
		if err != nil {
			return nil, err
		}
		points[i] = mapped
	}
	return points, nil
}

func checkDragPath(ctx context.Context, backend desktop.Backend, window *desktop.Window, points []desktop.Point) error {
	if window != nil {
		for i, point := range points {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := backend.CheckPoint(*window, point, false); err != nil {
				return pathFailure(err, i)
			}
		}
	}
	return ctx.Err()
}
func wait(ctx context.Context, s *state, a WaitArgs) response {
	if a.WindowID == "" {
		return invalid("window_id required")
	}
	if a.Timeout == 0 {
		a.Timeout = 5000
	}
	if a.Timeout < 1 || a.Timeout > 10000 || len(a.Text) > 1024 || len(a.FocusName) > 1024 {
		return invalid("timeout_ms: 1..10000; text <=1024 bytes")
	}
	s.snapshot = nil
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, time.Duration(a.Timeout)*time.Millisecond)
	defer cancel()
	finished := func() response {
		if err := parent.Err(); err != nil {
			return response{err: err}
		}
		return response{value: map[string]any{"matched": false}}
	}
	for {
		if ctx.Err() != nil {
			return finished()
		}
		desktop.ReportStage(ctx, "window_list")
		w, err := findWindow(s.backend, a.WindowID, a.Active || a.Focused || a.FocusName != "")
		ready := err == nil
		if ready && (a.Focused || a.FocusName != "") {
			var focused desktop.Element
			desktop.ReportStage(ctx, "focus")
			focused, err = s.backend.Focus(w)
			ready = err == nil && focused.Focused && (a.FocusName == "" || focused.Name == a.FocusName)
		}
		if ready {
			if a.Text == "" {
				return response{value: map[string]any{"matched": true, "window": w}}
			}
			var nodes []desktop.Element
			desktop.ReportStage(ctx, "accessibility")
			nodes, _, err = s.backend.Observe(ctx, w, desktop.ObserveOptions{Limit: 500, MaxDepth: 64, Text: a.Text})
			if err == nil {
				for _, n := range nodes {
					if strings.Contains(n.Name, a.Text) || (!n.Password && strings.Contains(n.Value, a.Text)) {
						return response{value: map[string]any{"matched": true, "window": w}}
					}
				}
			}
		}
		var de *desktop.Error
		if ctx.Err() != nil {
			return finished()
		}
		if err != nil && (!errors.As(err, &de) || (de.Code != "window_not_found" && de.Code != "not_active")) {
			return response{err: err}
		}
		select {
		case <-ctx.Done():
			return finished()
		case <-time.After(200 * time.Millisecond):
		}
	}
}
func errorCode(err error) (string, string) {
	var de *desktop.Error
	if errors.As(err, &de) {
		return de.Code, de.Detail
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout", ""
	}
	if errors.Is(err, context.Canceled) {
		return "canceled", ""
	}
	return "native_error", fmt.Sprint(err)
}
