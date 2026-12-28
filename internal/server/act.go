package server

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type Step struct {
	WindowSelector
	// Operation to perform.
	Action string `json:"action"`
	// Current control selector or saved search number.
	Target Target `json:"target,omitempty"`
	// Exact OCR region to locate in a newly captured window.
	OCRText string `json:"ocr_text,omitempty"`
	// Route chosen before dispatch.
	Mode string `json:"mode,omitempty"`
	// Replacement text, option or range value.
	Value *string `json:"value,omitempty"`
	// Text inserted at the caret.
	Text string `json:"text,omitempty"`
	// Press Enter after replacing a visual field.
	Submit bool `json:"submit,omitempty"`
	// Keyboard chord in press order.
	Keys []string `json:"keys,omitempty"`
	// Pointer location in the requested coordinate space.
	Point *desktop.Point `json:"point,omitempty"`
	// Window pixels/points, normalized fraction, screen or image.
	Space string `json:"space,omitempty"`
	// Mouse button.
	Button string `json:"button,omitempty"`
	// Click count.
	Count int `json:"count,omitempty"`
	// Horizontal wheel delta.
	DX int `json:"delta_x,omitempty"`
	// Vertical wheel delta.
	DY int `json:"delta_y,omitempty"`
	// Modifiers held during physical mouse input.
	HoldKeys []string `json:"hold_keys,omitempty"`
	// Drag vertices.
	Path []desktop.Point `json:"path,omitempty"`
	// Drag duration.
	Duration int `json:"duration_ms,omitempty"`
	// Condition observed by a wait step.
	Until string `json:"until,omitempty"`
	// Desktop-coordinate crop for visual waits and checkpoints.
	Region *desktop.Rect `json:"region,omitempty"`
	// Explicit engine for visual waits and screenshot checkpoints.
	CaptureEngine string `json:"capture_engine,omitempty"`
	// Requested RGB color for native window searches.
	Color string `json:"color,omitempty"`
	// Caller-assigned name of a native-resolution crop held in this session.
	TemplateID string `json:"template_id,omitempty"`
	// Explicit target-to-source scale ratios for image matching.
	TemplateScales []float64 `json:"template_scales,omitempty"`
	// Inclusive per-channel variation allowed in a color match.
	Tolerance int `json:"tolerance,omitempty"`
	// Per-condition time budget.
	Timeout int `json:"timeout_ms,omitempty"`
}

type ActArgs struct {
	Step
	// Request a fresh observation after this action.
	ObserveAfter *liveObservation `json:"observe_after,omitempty"`
}

func (a Step) validate() error {
	bad := func(detail string) error { return desktop.Fail("invalid_argument", detail) }
	if a.Action == "edit" || a.Action == "paste" {
		if a.Mode != "" && a.Mode != "physical" || a.Target != (Target{}) || len(a.Text) == 0 || len(a.Text) > 65536 || strings.ContainsRune(a.Text, 0) {
			return bad("edit and paste require physical input and 1..65536 bytes of text without NUL")
		}
		if a.Action == "edit" {
			if a.Point == nil || a.Button != "" || len(a.HoldKeys) > 0 {
				return bad("edit requires a plain click point")
			}
			a.Action, a.Text, a.Submit = "click", "", false
		} else {
			a.Action = "type"
		}
	}
	if a.Submit {
		return bad("submit requires edit")
	}
	if err := a.Target.validate(); err != nil {
		return err
	}
	if a.WindowID != "" && (a.ByApp != "" || a.ByTitle != "") {
		return bad("use window_id or window filters")
	}
	if !slices.Contains([]string{"", "auto", "semantic", "physical", "background", "shared"}, a.Mode) {
		return bad("unknown mode")
	}
	if a.Mode == "shared" && (a.Action != "click" && a.Action != "scroll" || len(a.HoldKeys) > 0) {
		return bad("shared mode accepts click or scroll without hold_keys")
	}
	if err := validateHoldKeys(a.HoldKeys); err != nil {
		return err
	}
	has := a.Target != (Target{})
	template := a.TemplateID != ""
	if template || a.TemplateScales != nil || a.Action == "save_template" || a.Action == "find_image" || a.Until == "image" {
		if err := a.validateTemplate(); err != nil {
			return err
		}
		if a.Action == "click" || a.Action == "move" || a.Action == "scroll" || a.Action == "point" {
			has = true
		}
	}
	if a.CaptureEngine != "" {
		visual := template || a.OCRText != "" && a.CaptureEngine != "dxgi" || a.Action == "screenshot" || a.Action == "pixel" || a.Action == "find_color" || a.Until == "color" || a.Until == "changed" || a.Until == "stable"
		if !visual || !slices.Contains([]string{"auto", "print_window", "dxgi", "wgc"}, a.CaptureEngine) {
			return bad("use auto, print_window, dxgi or wgc on a visual step")
		}
	}
	if a.OCRText != "" {
		if has || a.Point != nil || a.Mode == "semantic" || len(a.OCRText) > 1024 || !slices.Contains([]string{"click", "move", "scroll", "point"}, a.Action) {
			return bad("ocr_text requires a pointer action without point or target")
		}
		has = true
	}
	if a.Action != "wait" && (a.Until != "" || a.Timeout != 0) {
		return bad("until and timeout_ms require wait")
	}
	colorQuery := a.Action == "find_color" || a.Until == "color"
	if colorQuery {
		if _, err := a.colorRange(); err != nil {
			return err
		}
	} else if a.Color != "" || !template && a.Tolerance != 0 {
		return bad("color and tolerance require find_color or a color wait")
	}
	if a.Region != nil && (!a.Region.Valid() || !template && a.Action != "screenshot" && a.Until != "stable" && a.Until != "changed" && !colorQuery) {
		return bad("region requires a screenshot or visual wait")
	}
	if a.Action != "drag" && (a.Path != nil || a.Action != "point" && a.Duration != 0) ||
		a.Action != "click" && (a.Button != "" || a.Count != 0) ||
		a.Action != "scroll" && (a.DX != 0 || a.DY != 0) ||
		a.Action != "type" && a.Action != "insert" && a.Text != "" || a.Action != "key" && a.Keys != nil ||
		a.Point == nil && a.Path == nil && a.Space != "" ||
		a.Action != "click" && a.Action != "scroll" && a.Action != "drag" && len(a.HoldKeys) > 0 {
		return bad("arguments do not apply to " + a.Action)
	}
	switch a.Action {
	case "pixel":
		if a.Point == nil || has || a.Mode != "" || a.Value != nil || !slices.Contains([]string{"", "window", "normalized", "screen", "image"}, a.Space) {
			return bad("pixel requires one window, screen, normalized or image point")
		}
	case "read", "wait", "screenshot", "find_color", "save_template", "find_image":
		if a.Point != nil || a.Mode != "" || a.Value != nil {
			return bad("unexpected observation arguments")
		}
		if a.Action == "wait" {
			return a.validateWait()
		}
		if has != (a.Action == "read") {
			return bad("read requires a target; screenshot and find_color take a window")
		}
	case "click", "move", "scroll", "drag", "point":
		if a.Action == "point" && (a.Mode != "" || a.Duration != 0 && (a.Duration < 100 || a.Duration > 3000)) {
			return bad("point takes no mode and accepts duration_ms from 100 to 3000")
		}
		if a.Action == "drag" {
			if a.Point != nil || has {
				return bad("drag requires only a path")
			}
			if _, err := dragDuration(a.Path, a.Duration); err != nil {
				return err
			}
		} else if has == (a.Point != nil) {
			return bad("choose target or point")
		}
		if !slices.Contains([]string{"", "window", "normalized", "screen", "image"}, a.Space) && !a.desktopPoint() {
			return bad("invalid coordinate space")
		}
		if a.desktopPoint() && (a.WindowSelector != (WindowSelector{}) || a.Mode == "background" || len(a.HoldKeys) > 0) {
			return bad("desktop points require physical input without a window selector or hold_keys")
		}
		if a.Count < 0 || a.Count > 2 || !slices.Contains([]string{"", "left", "right", "middle"}, a.Button) {
			return bad("invalid click")
		}
		if a.Action == "scroll" && (a.DX == 0 && a.DY == 0 || a.DX < -100 || a.DX > 100 || a.DY < -100 || a.DY > 100) {
			return bad("invalid wheel delta")
		}
		if a.Mode == "semantic" && !a.canInvoke() {
			return bad("semantic pointer input requires a plain control click")
		}
		if a.Mode == "background" && len(a.HoldKeys) > 0 {
			return bad("hold_keys require physical input")
		}
	case "insert":
		if !has || a.Point != nil || a.Mode == "physical" || a.Mode == "semantic" || len(a.Text) == 0 || len(a.Text) > 65536 || strings.ContainsRune(a.Text, 0) {
			return bad("insert requires a Windows edit target and 1..65536 bytes without NUL")
		}
	case "type", "key":
		if a.Point != nil || a.Mode == "semantic" || has && a.Mode == "physical" || !has && a.Mode == "background" {
			return bad("background keyboard requires a target; physical keyboard uses focus")
		}
		if a.Action == "type" && (len(a.Text) == 0 || len(a.Text) > 65536 || strings.ContainsRune(a.Text, 0)) {
			return bad("type requires 1..65536 bytes without NUL")
		}
		if a.Action == "key" {
			if err := validateChord(a.Keys); err != nil {
				return err
			}
		}
		if has && (len(a.Keys) > 1 || len(a.Text) > 4096) {
			return bad("background keyboard requires a single key or up to 4096 bytes")
		}
	case "activate":
		if has || a.Point != nil || a.Mode != "" {
			return bad("activate takes a window selector")
		}
	default:
		if !has || a.Point != nil || a.Mode == "physical" || a.Mode == "background" {
			return bad("control action requires a target and semantic or auto mode")
		}
		return validateControlAction(a.controlOp(), a.Value)
	}
	if a.Value != nil {
		return bad("unexpected value")
	}
	return nil
}

func (a Step) controlOp() string {
	switch a.Action {
	case "fill":
		return "set_value"
	case "click":
		return "invoke"
	}
	return a.Action
}
func (a Step) canInvoke() bool {
	return a.Action == "click" && a.Target != (Target{}) && (a.Button == "" || a.Button == "left") && a.Count <= 1 && len(a.HoldKeys) == 0
}

func (a Step) desktopPoint() bool {
	return a.Space == "desktop" || a.Space == "desktop_image"
}

// Keep the source of a visual match distinct from the coordinate system
// used to report it. Only a window capture can target a covered window.
func (a *Step) visualPoint(w desktop.Window, p desktop.Point) {
	if a.CaptureEngine == "dxgi" {
		a.Space = "screen"
	} else {
		a.Space = "window"
		p.X -= w.Bounds.X
		p.Y -= w.Bounds.Y
	}
	a.Point = &p
}

func (a Step) locate(ctx context.Context, s *state) (desktop.Window, *desktop.Element, error) {
	if a.desktopPoint() {
		return desktop.Window{}, nil, nil
	}
	if a.Target == (Target{}) {
		w, err := a.resolve(s.backend)
		return w, nil, err
	}
	r, err := search(ctx, s, FindArgs{WindowSelector: a.WindowSelector, Target: a.Target})
	if err != nil {
		return desktop.Window{}, nil, err
	}
	if len(r.Matches) > 1 || r.Truncated && a.Target.Ref == 0 {
		return r.Window, nil, desktop.Fail("ambiguous_target", "narrow the search or choose a ref")
	}
	if len(r.Matches) == 0 {
		return r.Window, nil, desktop.Fail("target_not_found", "no matching control")
	}
	return r.Window, &r.Matches[0].Element, nil
}

// Choose a single advertised operation before dispatch. A failed or uncertain
// invocation must never turn into a second click through another input path.
func (a Step) semanticAction(e *desktop.Element) string {
	if e == nil {
		return ""
	}
	if a.Action == "fill" {
		if !slices.Contains(e.AvailableActions, "set_value") && slices.Contains(e.AvailableActions, "legacy_set_value") {
			return "legacy_set_value"
		}
		return "set_value"
	}
	if !a.canInvoke() {
		return ""
	}
	for _, op := range []string{"invoke", "legacy_invoke"} {
		if slices.Contains(e.AvailableActions, op) {
			return op
		}
	}
	if e.ControlType == "check_box" && e.Checked != nil {
		op := "check"
		if *e.Checked {
			op = "uncheck"
		}
		if slices.Contains(e.AvailableActions, op) {
			return op
		}
	}
	return ""
}

func (a Step) route(s *state, w desktop.Window, e *desktop.Element, semantic string) string {
	if a.Mode != "" && a.Mode != "auto" && a.Mode != "shared" {
		return a.Mode
	}
	if semantic != "" {
		return "semantic"
	}
	switch a.Action {
	case "click", "move", "scroll", "drag":
		if _, ok := s.backend.(desktop.BackgroundBackend); ok && !w.Active && !w.MouseActive && !a.desktopPoint() && len(a.HoldKeys) == 0 && a.Space != "screen" {
			framework := ""
			if e != nil {
				framework = e.Framework
			}
			_, preferred := pointerStrategy(w.ClassName, framework)
			if preferred != "foreground" {
				return "background"
			}
		}
		if a.Mode == "shared" {
			return "shared"
		}
		return "physical"
	case "insert":
		return "background"
	case "key", "type":
		if e != nil {
			return "background"
		}
		return "physical"
	case "activate":
		return "window"
	default:
		return "semantic"
	}
}

func (a Step) execute(ctx context.Context, s *state, receipt *batchStepResult, report func()) error {
	if a.Action == "wait" {
		return a.waitFor(ctx, s, receipt)
	}
	w, e, err := a.locate(ctx, s)
	if err != nil {
		return err
	}
	if a.Action == "edit" && a.desktopPoint() {
		w, err = findWindow(s.backend, "", true)
		if err != nil {
			return err
		}
	}
	receipt.WindowID = w.ID
	if w.ID != "" {
		receipt.source = &w
	}
	if a.Action == "edit" || a.Action == "paste" {
		return a.enterText(ctx, s, w, receipt, report)
	}
	if a.CaptureEngine != "" {
		a.CaptureEngine, err = selectCaptureEngine(s.backend, a.CaptureEngine, &w, false)
		if err != nil {
			return err
		}
		receipt.CaptureEngine = a.CaptureEngine
	}
	if a.TemplateID != "" {
		if err := a.inspectTemplate(ctx, s, w, receipt, nil); err != nil {
			return err
		}
		if a.Action == "save_template" || a.Action == "find_image" {
			return nil
		}
		match := receipt.Template
		if match.Bounds == nil {
			return desktop.Fail("target_not_found", "template")
		}
		if match.Multiple {
			return desktop.Fail("ambiguous_target", "multiple template matches")
		}
		// Native template bounds cover whole pixels. Rounding toward zero
		// would miss a one-pixel target on a negative-coordinate monitor.
		center := match.Bounds.Center()
		a.visualPoint(w, desktop.Point{X: math.Floor(center.X), Y: math.Floor(center.Y)})
		current, err := findWindow(s.backend, w.ID, false)
		if err != nil {
			return err
		}
		if current.PID != w.PID || current.Bounds != w.Bounds || current.Active != w.Active || current.BlockedBy != "" {
			return desktop.Fail("stale_target", "window changed during template search")
		}
	}
	if a.Action == "pixel" || a.Action == "find_color" {
		return a.inspectColor(ctx, s, w, receipt, nil)
	}
	if a.OCRText != "" {
		point, err := locateOCR(ctx, s, w, a.OCRText, a.CaptureEngine)
		if err != nil {
			return err
		}
		a.visualPoint(w, point)
	}
	if a.Action == "screenshot" {
		args := ObserveArgs{WindowID: w.ID, ScreenshotOnly: true, Region: a.Region, CaptureEngine: a.CaptureEngine}
		if a.CaptureEngine == "dxgi" {
			args.CaptureMode = "screen"
		}
		r := observeTarget(ctx, s, args, &w)
		if r.err == nil {
			s.rememberImage(s.snapshot)
			receipt.image = r.image
			receipt.ImageInput = s.snapshot.ImageInput
			receipt.ImageWidth, receipt.ImageHeight = s.snapshot.ImageWidth, s.snapshot.ImageHeight
		}
		return r.err
	}
	if a.Action == "point" {
		guide, ok := s.backend.(desktop.PointerGuide)
		if !ok {
			return desktop.Fail("unsupported_operation", "Windows pointer guide")
		}
		var in desktop.Input
		if err := a.pointer(ctx, s, w, e, &in, "physical"); err != nil {
			return err
		}
		if a.Duration == 0 {
			a.Duration = 1000
		}
		receipt.Mode = "guide"
		desktop.ReportStage(ctx, "pointer_guide")
		return guide.ShowPointer(ctx, in.Point, time.Duration(a.Duration)*time.Millisecond)
	}
	if a.Action == "read" {
		r := readSnapshotText(ctx, s, s.snapshot, ReadArgs{ElementID: e.ID})
		if r.err == nil {
			read := r.value.(textResult)
			receipt.Read = &read
		}
		return r.err
	}
	semantic := a.semanticAction(e)
	receipt.Mode = a.route(s, w, e, semantic)
	publish := func(r actionResult) {
		receipt.Delivery = r.Delivery
		receipt.AlreadySatisfied = r.AlreadySatisfied
		report()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	switch receipt.Mode {
	case "semantic":
		if semantic == "" {
			semantic = a.controlOp()
		}
		receipt.Method = semantic
		op := ActionArgs{Action: semantic, ElementID: e.ID, SnapshotID: s.snapshot.ID, Value: a.Value}
		r := runAction(ctx, s, op, s.snapshot, publish)
		if v, ok := r.value.(actionResult); ok {
			publish(v)
		}
		return r.err
	case "window":
		if w.Active {
			receipt.AlreadySatisfied = true
			return nil
		}
		s.snapshot = nil
		publish(actionResult{Delivery: "unknown"})
		_, err = activateWindow(ctx, s.backend, w, 0)
		if err == nil {
			receipt.Delivery = "delivered_verified"
		}
		return err
	case "background":
		if a.Action == "insert" {
			if e.Password || !e.Enabled {
				return desktop.Fail("action_unavailable", "insert")
			}
			return dispatchBackground(ctx, s, s.snapshot, BackgroundArgs{Op: "insert"}, e, desktop.Input{Text: a.Text}, publish).err
		}
		if a.Action == "type" || a.Action == "key" {
			args := BackgroundArgs{Op: a.Action, ElementID: e.ID, Text: a.Text}
			if a.Action == "key" {
				args.Key = a.Keys[0]
			}
			return runBackground(ctx, s, s.snapshot, args, publish).err
		}
	}
	in := desktop.Input{Keys: canonicalKeys(a.Keys), Text: a.Text, HoldKeys: a.HoldKeys, DX: a.DX, DY: a.DY, Button: a.Button, Count: a.Count}
	if receipt.Mode == "shared" {
		return a.sharedInput(ctx, s, w, e, &in, receipt, report)
	}
	if a.Action == "type" || a.Action == "key" {
		if err := prepareKeyboard(ctx, s, w.ID, false, "", 0); err != nil {
			return err
		}
	} else {
		if err := a.pointer(ctx, s, w, e, &in, receipt.Mode); err != nil {
			return err
		}
		if receipt.Mode == "background" {
			snap := &Snapshot{Window: &w}
			snap.stamp()
			return dispatchBackground(ctx, s, snap, BackgroundArgs{Op: a.Action}, nil, in, publish).err
		}
	}
	publish(actionResult{Delivery: "unknown"})
	if err := ctx.Err(); err != nil {
		return err
	}
	s.snapshot = nil
	desktop.ReportStage(ctx, "input")
	if err := s.backend.Input(ctx, a.Action, in); err != nil {
		return err
	}
	receipt.Delivery = "delivered_unverified"
	return nil
}

func (a Step) pointer(ctx context.Context, s *state, w desktop.Window, e *desktop.Element, in *desktop.Input, mode string) error {
	physical := mode == "physical"
	if a.Action != "point" && !a.desktopPoint() && physical && !w.Active && (!w.MouseActive || len(a.HoldKeys) > 0) {
		return desktop.Fail("not_active", w.ID)
	}
	if w.BlockedBy != "" {
		return desktop.Fail("window_blocked", w.BlockedBy)
	}
	if a.Action == "click" {
		if in.Button == "" {
			in.Button = "left"
		}
		if in.Count == 0 {
			in.Count = 1
		}
	}
	var displays []desktop.Display
	if a.Space == "desktop_image" {
		if s.desktopImage == nil {
			return desktop.Fail("stale_snapshot", "observe with desktop=true first")
		}
		displays = s.desktopImage.Displays
	} else if a.Space == "desktop" {
		status, err := s.backend.Status()
		if err != nil {
			return err
		}
		displays = status.Displays
	}
	convert := func(p desktop.Point) (desktop.Point, error) {
		switch a.Space {
		case "desktop_image":
			mapped, err := imagePoint(s.desktopImage, p)
			if err != nil {
				return p, err
			}
			p = mapped
			fallthrough
		case "desktop":
			for _, d := range displays {
				if d.Bounds.Contains(p) {
					return p, nil
				}
			}
			return p, desktop.Fail("invalid_argument", "point outside active displays")
		}
		return a.windowPoint(s, w, p, physical)
	}
	var err error
	switch {
	case e != nil:
		if !e.Enabled || !e.Bounds.Valid() {
			return desktop.Fail("action_unavailable", "control has no enabled pointer target")
		}
		if physical {
			returnPoint, err := s.backend.ElementClickPoint(ctx, w, *e)
			in.Point = returnPoint
			return err
		}
		in.Point = e.Bounds.Center()
		if !w.Bounds.Contains(in.Point) {
			return desktop.Fail("action_unavailable", "control outside window")
		}
	case a.Action == "drag":
		in.Duration, err = dragDuration(a.Path, a.Duration)
		if err != nil {
			return err
		}
		for i, p := range a.Path {
			point, err := convert(p)
			if err != nil {
				return pathFailure(err, i)
			}
			in.Path = append(in.Path, point)
		}
		in.Point = in.Path[0]
	default:
		in.Point, err = convert(*a.Point)
		if err != nil {
			return err
		}
	}
	if a.desktopPoint() {
		return checkDisplayLayout(s.backend, displays)
	}
	if physical {
		if a.Action == "drag" {
			return checkDragPath(ctx, s.backend, &w, in.Path)
		}
		return s.backend.CheckPoint(w, in.Point, false)
	}
	return nil
}

func act(ctx context.Context, s *state, a ActArgs) response {
	if err := a.validate(); err != nil {
		return response{err: err}
	}
	return (RunArgs{Steps: []Step{a.Step}, ObserveAfter: a.ObserveAfter}).execute(ctx, s)
}

func (a RunArgs) execute(ctx context.Context, s *state) response {
	if a.ObserveAfter == nil && s.visual && needsFeedback(a.Steps[len(a.Steps)-1]) {
		a.ObserveAfter = &liveObservation{automatic: true, VisualDiff: true}
	}
	if a.ObserveAfter != nil && a.ObserveAfter.Off {
		if *a.ObserveAfter != (liveObservation{Off: true}) {
			return invalid("observe_after.off must be used alone")
		}
		a.ObserveAfter = nil
	}
	if a.ObserveAfter != nil {
		if err := a.ObserveAfter.validate(a.Steps[len(a.Steps)-1]); err != nil {
			return response{err: err}
		}
	}
	p := batchProgress{actions: make([]batchStepResult, 0, len(a.Steps)), observeAfter: a.ObserveAfter != nil}
	report := func() { s.reportBatchProgress(p) }
	initial := a.WindowSelector
	if a.Repeat != nil {
		w, err := initial.resolve(s.backend)
		if err != nil {
			return response{err: err}
		}
		initial = WindowSelector{WindowID: w.ID}
	}
	scope := initial
	for pass := 0; ; pass++ {
		if a.Repeat != nil {
			p.checking = true
			report()
			matched, err := a.reached(ctx, s, initial.WindowID)
			if err != nil {
				return p.interrupted(err)
			}
			if matched {
				break
			}
			if pass == a.Repeat.Max {
				return p.interrupted(desktop.Fail("repeat_limit", "repeat.until"))
			}
			scope = initial
		}
		p.checking = false
		for range a.Steps {
			p.actions = append(p.actions, batchStepResult{Status: "not_run", Delivery: "not_delivered"})
		}
		report()
		for _, step := range a.Steps {
			i := p.completed
			if err := ctx.Err(); err != nil {
				return p.interrupted(err)
			}
			if step.WindowSelector == (WindowSelector{}) && step.Target.Ref == 0 && !step.desktopPoint() {
				step.WindowSelector = scope
			}
			if s.visual {
				if err := s.applyView(&step); err != nil {
					return p.interrupted(err)
				}
			}
			if err := step.execute(ctx, s, &p.actions[i], report); err != nil {
				return p.interrupted(err)
			}
			scope = WindowSelector{WindowID: p.actions[i].WindowID}
			p.actions[i].Status = "completed"
			p.completed++
			p.checking = a.Repeat != nil && p.completed == len(p.actions)
			report()
		}
		if a.Repeat == nil {
			break
		}
		// Let the application consume queued input before checking the next pass.
		select {
		case <-ctx.Done():
			return p.interrupted(ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
	p.checking = false
	report()
	out := batchResult{Steps: p.actions}
	if a.ObserveAfter == nil {
		return response{value: out}
	}
	return a.ObserveAfter.capture(ctx, s, scope.WindowID, out)
}
