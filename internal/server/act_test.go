package server

import (
	"errors"
	"strings"
	"testing"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

func TestActUsesLiveNumberOverMCP(t *testing.T) {
	_, b, a := setupAction(t, "set_value")
	cs, _ := connectBatchTest(t, b)
	var hits searchResult
	r := batchTestCall(t, cs, "computer_find", map[string]any{"window_id": "w1", "target": map[string]any{"name": "Save"}}, &hits)
	if r.IsError || len(hits.Matches) != 1 {
		t.Fatal(r.Content)
	}
	for _, value := range []string{*a.Value, "changed"} {
		var result batchResult
		r = batchTestCall(t, cs, "computer_act", map[string]any{"action": "fill", "target": map[string]any{"ref": hits.Matches[0].Ref}, "value": value, "observe_after": map[string]any{}}, &result)
		if r.IsError || result.Observation == nil || result.Observation.Elements[0].Value != value || result.Steps[0].Mode != "semantic" || result.Steps[0].Delivery != "delivered_verified" {
			t.Fatalf("%+v", result)
		}
	}
	if b.dispatches != 2 || b.inputs != 0 || b.windows[0].Active {
		t.Fatal("unexpected dispatch or activation")
	}
}

func TestLiveInsertionRequiresBackgroundControl(t *testing.T) {
	s, f := setup()
	f.windows[0].Active = false
	f.nodes[0].ControlType = "edit"
	b := &messageDesktop{fakeDesktop: f}
	s.backend = b
	step := Step{Action: "insert", WindowSelector: WindowSelector{WindowID: "w1"}, Target: Target{Role: "edit"}, Text: strings.Repeat("中文", 1200)}
	r := act(t.Context(), s, ActArgs{Step: step})
	if r.err != nil || b.dispatched != 1 || b.input.Text != step.Text || r.value.(batchResult).Steps[0].Mode != "background" {
		t.Fatal(r)
	}
	step.Mode = "physical"
	requireCode(t, act(t.Context(), s, ActArgs{Step: step}), "invalid_argument")
	step.Mode = ""
	step.Target = Target{}
	requireCode(t, act(t.Context(), s, ActArgs{Step: step}), "invalid_argument")
	if b.dispatched != 1 || f.inputs != 0 {
		t.Fatal("unexpected input")
	}
}

func TestActSelectsOneRoute(t *testing.T) {
	s, b, _ := setupAction(t, "invoke")
	a := ActArgs{Step: Step{WindowSelector: WindowSelector{WindowID: "w1"}, Action: "click", Target: Target{Name: "Save"}}}
	b.nodes = append(b.nodes, b.nodes[0])
	requireCode(t, act(t.Context(), s, a), "ambiguous_target")
	b.nodes = b.nodes[:1]
	b.dispatchErr = errors.New("uncertain")
	r := act(t.Context(), s, a)
	if r.err == nil || b.inputs != 0 || b.dispatches != 1 || r.value.(batchResult).Steps[0].Delivery != "unknown" {
		t.Fatal(r)
	}
}

func TestLiveBackgroundRoutes(t *testing.T) {
	for _, op := range []string{"legacy_invoke", "legacy_set_value", "check", "uncheck"} {
		t.Run(op, func(t *testing.T) {
			s, b, _ := setupAction(t, op)
			step := Step{WindowSelector: WindowSelector{WindowID: "w1"}, Action: "click", Target: Target{Name: "Save"}}
			switch op {
			case "legacy_set_value":
				value := "new"
				step.Action, step.Value = "fill", &value
			case "check", "uncheck":
				b.nodes[0].ControlType = "check_box"
			}
			r := act(t.Context(), s, ActArgs{Step: step})
			if r.err != nil {
				t.Fatal(r.err)
			}
			got := r.value.(batchResult).Steps[0]
			if got.Mode != "semantic" || got.Method != op || b.inputs != 0 || b.dispatches != 1 {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestAutoInactivePointerUsesMessagesOnce(t *testing.T) {
	s, f := setup()
	f.windows[0].Active = false
	f.windows[0].ClassName = "WindowsForms10.Window.8.app"
	b := &messageDesktop{fakeDesktop: f}
	s.backend = b
	step := Step{WindowSelector: WindowSelector{WindowID: "w1"}, Action: "click", Point: &desktop.Point{X: 15, Y: 40}}
	for _, op := range []string{"click", "move", "scroll", "drag"} {
		a := step
		a.Action = op
		if op == "scroll" {
			a.DY = 1
		}
		if op == "drag" {
			a.Path = []desktop.Point{*a.Point, {X: 45, Y: 80}}
			a.Point = nil
		}
		r := act(t.Context(), s, ActArgs{Step: a})
		if r.err != nil || r.value.(batchResult).Steps[0].Mode != "background" {
			t.Fatal(op, r)
		}
	}
	f.inputErr = errors.New("unknown delivery")
	if r := act(t.Context(), s, ActArgs{Step: step}); r.err == nil || r.value.(batchResult).Steps[0].Delivery != "unknown" {
		t.Fatal(r)
	}
	f.windows[0].ClassName = "Chrome_WidgetWin_1"
	requireCode(t, act(t.Context(), s, ActArgs{Step: step}), "not_active")
	f.windows[0].ClassName = "#32770"
	step.Mode = "physical"
	requireCode(t, act(t.Context(), s, ActArgs{Step: step}), "not_active")
	if b.dispatched != 5 || b.inputs != 0 {
		t.Fatalf("messages=%d physical=%d", b.dispatched, b.inputs)
	}
}

func TestActPointsAndDrag(t *testing.T) {
	s, b := setup()
	a := ActArgs{Step: Step{Action: "click", Point: &desktop.Point{X: 0.5, Y: 0.5}, Space: "normalized"}}
	if r := act(t.Context(), s, a); r.err != nil || b.input.Point != (desktop.Point{X: 400, Y: 350}) {
		t.Fatal(r, b.input)
	}
	a.Point.X = 1
	requireCode(t, act(t.Context(), s, a), "invalid_argument")
	a.Step = Step{Action: "drag", Path: []desktop.Point{{X: 10, Y: 5}, {X: 20, Y: 5}}}
	if r := act(t.Context(), s, a); r.err != nil || b.input.Path[0].X != -90 || b.input.Duration != 500 {
		t.Fatal(r, b.input)
	}
	b.windows[0].Active = false
	mb := &messageDesktop{fakeDesktop: b}
	s.backend = mb
	a.WindowID = "w1"
	a.Mode = "background"
	if r := act(t.Context(), s, a); r.err != nil || mb.dispatched != 1 || b.inputs != 2 {
		t.Fatal(r)
	}
}

func TestWindowImageSurvivesOtherObservationsAndMovement(t *testing.T) {
	s, b := setup()
	b.windows = append(b.windows, desktop.Window{ID: "w2", Bounds: b.windows[0].Bounds})
	crop := desktop.Rect{X: 100, Y: 150, Width: 200, Height: 100}
	for _, a := range []ObserveArgs{{WindowID: "w1", ScreenshotOnly: true, Region: &crop}, {WindowID: "w2", Screenshot: true}, {WindowID: "w1"}} {
		if r := observe(t.Context(), s, a); r.err != nil {
			t.Fatal(r.err)
		}
	}
	b.windows[0].Bounds.X += 30
	a := ActArgs{Step: Step{Action: "move", Space: "image", Point: &desktop.Point{X: 250, Y: 125}}}
	for range 2 {
		if r := act(t.Context(), s, a); r.err != nil || b.input.Point != (desktop.Point{X: 230, Y: 200}) {
			t.Fatal(r, b.input)
		}
	}
	b.windows[0].Bounds.Width += 1
	requireCode(t, act(t.Context(), s, a), "stale_snapshot")
}

func TestDesktopDragAcrossDisplays(t *testing.T) {
	s, b := setup()
	b.windows = nil
	b.displays = []desktop.Display{{Bounds: desktop.Rect{X: -800, Width: 800, Height: 600}}, {Bounds: desktop.Rect{Width: 1200, Height: 900}}}
	a := ActArgs{Step: Step{Action: "drag", Space: "desktop", Path: []desktop.Point{{X: -600, Y: 400}, {X: 1000, Y: 800}}}}
	if r := act(t.Context(), s, a); r.err != nil || b.inputs != 1 || b.input.Path[0].X != -600 || b.input.Path[1].X != 1000 {
		t.Fatal(r, b.input)
	}
	a.Path[0].Y = 700
	requireCode(t, act(t.Context(), s, a), "invalid_argument")
	if b.inputs != 1 {
		t.Fatal("drag started outside display")
	}
}

func TestDesktopImageUsesItsOwnCropAndLayout(t *testing.T) {
	s, b := setup()
	b.displays = []desktop.Display{{ID: "left", Bounds: desktop.Rect{X: -1200, Width: 1200, Height: 900}}}
	a := ActArgs{Step: Step{Action: "click", Space: "desktop_image", Point: &desktop.Point{X: 100, Y: 50}}}
	requireCode(t, act(t.Context(), s, a), "stale_snapshot")
	if r := observe(t.Context(), s, ObserveArgs{Desktop: true, Region: &desktop.Rect{X: -1100, Y: 20, Width: 1000, Height: 500}}); r.err != nil {
		t.Fatal(r.err)
	}
	if r := observe(t.Context(), s, ObserveArgs{ScreenshotOnly: true}); r.err != nil {
		t.Fatal(r.err)
	}
	if r := act(t.Context(), s, a); r.err != nil || b.input.Point != (desktop.Point{X: -900, Y: 120}) {
		t.Fatal(r, b.input)
	}
	b.displays[0].Bounds.Width = 1100
	requireCode(t, act(t.Context(), s, a), "stale_snapshot")
}
