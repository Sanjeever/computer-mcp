package desktop

import (
	"context"
	"fmt"
	"image"
	"math"
	"strings"
	"time"
)

type Rect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type PointerState struct {
	// Current desktop pointer position.
	Position Point
	// System timestamp of the last input event, without key contents.
	LastInput uint32
}

type PointerObserver interface {
	// PointerState rejects active button presses and held modifiers.
	PointerState() (PointerState, error)
}

type PointerGuide interface {
	// Display a temporary nonactivating pointer without moving the mouse.
	ShowPointer(context.Context, Point, time.Duration) error
}

func (r Rect) Valid() bool {
	return finite(r.X) && finite(r.Y) && finite(r.Width) && finite(r.Height) && r.Width > 0 && r.Height > 0 && r.Width <= 32768 && r.Height <= 32768
}
func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func (r Rect) Contains(p Point) bool {
	return p.X >= r.X && p.Y >= r.Y && p.X < r.X+r.Width && p.Y < r.Y+r.Height
}
func (r Rect) Center() Point { return Point{r.X + r.Width/2, r.Y + r.Height/2} }
func (r Rect) Intersects(other Rect) bool {
	return r.X < other.X+other.Width && r.X+r.Width > other.X && r.Y < other.Y+other.Height && r.Y+r.Height > other.Y
}

type ObserveOptions struct {
	Limit           int    `json:"limit"`
	RootID          string `json:"root_id,omitempty"`
	Region          *Rect  `json:"region,omitempty"`
	Text            string `json:"text,omitempty"`
	Role            string `json:"role,omitempty"`
	AutomationID    string `json:"automation_id,omitempty"`
	Compact         bool   `json:"compact,omitempty"`
	InteractiveOnly bool   `json:"interactive_only,omitempty"`
	VisibleOnly     bool   `json:"visible_only,omitempty"`
	MaxDepth        int    `json:"max_depth"`
}

type Truncation uint8

const (
	TruncatedElementLimit Truncation = 1 << iota
	TruncatedNodeLimit
	TruncatedTimeLimit
	TruncatedDepthLimit
	TruncatedProviderError
	TruncatedUnspecified
)

func (t Truncation) Reasons() []string {
	var reasons []string
	for _, reason := range []struct {
		flag Truncation
		name string
	}{
		{TruncatedElementLimit, "element_limit"},
		{TruncatedNodeLimit, "node_limit"},
		{TruncatedTimeLimit, "time_limit"},
		{TruncatedDepthLimit, "depth_limit"},
		{TruncatedProviderError, "provider_error"},
	} {
		if t&reason.flag != 0 {
			reasons = append(reasons, reason.name)
		}
	}
	return reasons
}

func (o ObserveOptions) Includes(e Element) bool {
	if o.InteractiveOnly && len(e.AvailableActions) == 0 || o.VisibleOnly && e.Offscreen {
		return false
	}
	if o.AutomationID != "" && o.AutomationID != e.AutomationID {
		return false
	}
	if o.Region != nil && !o.Region.Intersects(e.Bounds) {
		return false
	}
	if o.Role != "" && !strings.EqualFold(e.Role, o.Role) && !strings.EqualFold(e.ControlType, o.Role) {
		return false
	}
	if o.Text != "" && !strings.Contains(e.Name, o.Text) && (e.Password || !strings.Contains(e.Value, o.Text)) {
		return false
	}
	if o.Compact && e.Name == "" && e.Value == "" && !e.Focused {
		role := e.ControlType
		if role == "" {
			role = e.Role
		}
		switch strings.ToLower(role) {
		case "group", "pane", "axgroup", "axlayoutarea", "axscrollarea":
			return false
		}
	}
	return true
}

type ProcessAccess struct {
	IntegrityLevel string `json:"integrity_level,omitempty"`
	Elevated       *bool  `json:"elevated,omitempty"`
}

type Window struct {
	ProcessAccess
	InputRestriction string `json:"input_restriction,omitempty"`
	Cloaked          *bool  `json:"cloaked,omitempty"`
	ID               string `json:"window_id"`
	PID              int    `json:"pid"`
	App              string `json:"app"`
	AppID            string `json:"app_id,omitempty"`
	Title            string `json:"title"`
	Bounds           Rect   `json:"bounds"`
	Active           bool   `json:"active"`
	MouseActive      bool   `json:"mouse_active,omitempty"`
	Menu             bool   `json:"menu,omitempty"`
	BlockedBy        string `json:"blocked_by,omitempty"`
	OwnerID          string `json:"-"`
	ClassName        string `json:"class_name,omitempty"`
	Minimized        bool   `json:"minimized,omitempty"`
	Maximized        bool   `json:"maximized,omitempty"`
	Topmost          bool   `json:"topmost,omitempty"`
}

type WindowManager interface {
	LookupWindow(id string, includeMinimized bool) (Window, error)
	ListWindows(includeMinimized bool) ([]Window, error)
}

type PopupObserver interface {
	OwnedPopups(Window) ([]Window, error)
}
type Element struct {
	ID               string   `json:"element_id"`
	Parent           string   `json:"parent_id,omitempty"`
	Role             string   `json:"role"`
	ControlType      string   `json:"control_type,omitempty"`
	AutomationID     string   `json:"automation_id,omitempty"`
	Framework        string   `json:"-"`
	Offscreen        bool     `json:"offscreen,omitempty"`
	Name             string   `json:"name,omitempty"`
	Value            string   `json:"value,omitempty"`
	Bounds           Rect     `json:"bounds"`
	Enabled          bool     `json:"enabled"`
	Focused          bool     `json:"focused"`
	Password         bool     `json:"password,omitempty"`
	OCRText          string   `json:"ocr_text,omitempty"`
	AvailableActions []string `json:"available_actions,omitempty"`
	Checked          *bool    `json:"checked,omitempty"`
	Selected         *bool    `json:"selected,omitempty"`
	Expanded         *bool    `json:"expanded,omitempty"`
}

// ActionBackend operates on retained accessibility objects on the desktop worker.
// ResolveAction also verifies membership in the original window, without hit testing.
type ActionBackend interface {
	ResolveAction(context.Context, Window, string) (Element, error)
	PerformAction(context.Context, string, string, string) error
}

// 准备和派发在同一桌面线程完成，校验失败时保留快照。
type BackgroundBackend interface {
	PrepareBackground(context.Context, Window, *Element, string, Input) (*BackgroundDispatch, error)
}

type BackgroundDispatch struct {
	// Send attempts the mutation once.
	Send func() error
	// Verify is a read-only postcondition when the recipient supports it.
	Verify func() error
}

type TextReader interface {
	ReadText(context.Context, Window, Element, int) (string, string, error)
}

const MaxClipboardBytes = 1 << 20

type Clipboard interface {
	ReadClipboard() (string, error)
	WriteClipboard(context.Context, string) error
}

type ResourceOpener interface {
	OpenResource(action, resource string) error
}

type Display struct {
	ID     string `json:"display_id"`
	Bounds Rect   `json:"bounds"`
}
type Status struct {
	ProcessAccess
	Platform      string    `json:"platform"`
	Accessibility bool      `json:"accessibility"`
	ScreenCapture bool      `json:"screen_capture"`
	OCR           bool      `json:"ocr"`
	Displays      []Display `json:"displays"`
}
type Capture struct {
	Data   []byte
	Width  int
	Height int
}

type ScreenSample struct {
	Image      *image.RGBA
	CapturedAt time.Time
}

// ScreenSampler obtains a sampled screen image on the desktop worker.
type ScreenSampler interface {
	SampleScreen(context.Context, Rect, int, int) (ScreenSample, error)
}

// WindowSampler lends uncompressed window pixels for the duration of visit.
// Width zero keeps native resolution. Never retain the image or its backing
// storage after the callback.
type WindowSampler interface {
	InspectWindow(context.Context, Window, Rect, int, func(*image.RGBA)) error
}
type RecognizedText struct {
	Text       string  `json:"text"`
	Bounds     Rect    `json:"bounds"`
	Confidence float64 `json:"confidence"`
}
type Input struct {
	Point    Point
	Path     []Point
	Button   string
	Count    int
	Text     string
	Keys     []string
	HoldKeys []string
	DX       int
	DY       int
	Duration int
}
type Backend interface {
	Status() (Status, error)
	Windows() ([]Window, error)
	Observe(context.Context, Window, ObserveOptions) ([]Element, Truncation, error)
	Resolve(string) (Element, error)
	Focus(Window) (Element, error)
	Window(Window, string, Rect) error
	Input(context.Context, string, Input) error
	Capture(context.Context, Rect, int) (Capture, error)
	CaptureWindow(context.Context, Window, Rect, int) (Capture, error)
	CheckPoint(window Window, point Point, allowMenu bool) error
	ElementClickPoint(context.Context, Window, Element) (Point, error)
	Recognize(context.Context, Capture, int) ([]RecognizedText, bool, error)
	Close()
}

// MenuObserver finds a visible menu for an exact owner. A candidate without a
// verified identity can provide bounds for a caller-initiated desktop crop.
type MenuObserver interface {
	ActiveMenu(owner Window) (verified Window, suggestedRegion *Rect)
}

type ClickHit struct {
	DesktopPoint Point           `json:"desktop_point"`
	WindowID     string          `json:"window_id,omitempty"`
	Control      *ControlSummary `json:"control,omitempty"`
	ControlError string          `json:"control_error,omitempty"`
}

type ControlSummary struct {
	Role   string `json:"role"`
	Name   string `json:"name,omitempty"`
	Bounds Rect   `json:"bounds"`
}

type ClickHitObserver interface {
	ClickWindowHit(window *Window, point Point) (ClickHit, error)
	ClickHit(context.Context, Point) ClickHit
}

type Error struct {
	Code   string
	Detail string
	// Structured hit or coordinate diagnostics for pointer failures.
	PointContext *PointContext
	// Zero-based vertex of an invalid or obscured drag path.
	PathIndex *int
	// Optional desktop crop for inspecting a same-process overlay.
	SuggestedRegion *Rect
}

type PointContext struct {
	// Coordinate system of the rejected point.
	Space string `json:"space"`
	// Point in the specified coordinate space.
	Point Point `json:"point"`
	// Actual target window rectangle on the desktop.
	WindowBounds Rect `json:"window_bounds"`
	// Window-relative equivalent only if the caller meant a desktop point.
	IfScreenUseWindowPoint *Point `json:"if_screen_use_window_point,omitempty"`
	// Window found by the native hit test.
	HitRootWindowID string `json:"hit_root_window_id,omitempty"`
	// Relationship of the topmost window to the requested target.
	HitRelation string `json:"hit_relation,omitempty"`
}

func (e *Error) Error() string       { return fmt.Sprintf("%s: %s", e.Code, e.Detail) }
func Fail(code, detail string) error { return &Error{Code: code, Detail: detail} }
