package server

import (
	"errors"
	"image"
	"testing"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

func TestVisualDesktopFeedback(t *testing.T) {
	_, f := setup()
	f.displays = []desktop.Display{{ID: "primary", Bounds: desktop.Rect{Width: 1680, Height: 875}}}
	frame := image.NewRGBA(image.Rect(0, 0, 1440, 750))
	n := 0
	b := &transitionDesktop{fakeDesktop: f, sample: func() (*image.RGBA, error) {
		n++
		if n >= 2 {
			frame.Pix[180*frame.Stride+240*4] = 255
		}
		return frame, nil
	}}
	cs, _ := connectTestMode(t, b, true)
	var base Snapshot
	r := batchTestCall(t, cs, "computer_observe", map[string]any{"desktop": true, "max_width": 1440}, &base)
	if r.IsError || base.ImageInput.Space != "desktop_image" || base.VisualDiff.Status != "baseline" {
		t.Fatal(base)
	}
	var out batchResult
	r = batchTestCall(t, cs, "computer_run", map[string]any{"steps": []any{map[string]any{"action": "click", "point": desktop.Point{X: 240, Y: 180}}}}, &out)
	if r.IsError || len(r.Content) != 2 || f.input.Point != (desktop.Point{X: 280, Y: 210}) || out.Observation == nil || out.Observation.ImageWidth != 25 || out.Observation.VisualDiff.BaseID != base.ID {
		t.Fatal(out, f.input)
	}
	var second batchResult
	r = batchTestCall(t, cs, "computer_act", map[string]any{"action": "click", "point": desktop.Point{X: 12, Y: 12}}, &second)
	if r.IsError || f.input.Point != (desktop.Point{X: 280, Y: 210}) || second.Observation.VisualDiff.Status != "unchanged" || len(r.Content) != 1 {
		t.Fatal(second, f.input)
	}
	r = batchTestCall(t, cs, "computer_observe", map[string]any{"desktop": true}, &base)
	if r.IsError || len(r.Content) != 2 || base.ImageWidth != 1440 {
		t.Fatal(base)
	}
}

func TestVisualWindowBoundInputAndOptOut(t *testing.T) {
	s, f := setup()
	s.visual = true
	f.displays = []desktop.Display{{Bounds: desktop.Rect{Width: 1000, Height: 800}}}
	b := &transitionDesktop{fakeDesktop: f, sample: func() (*image.RGBA, error) { return image.NewRGBA(image.Rect(0, 0, 500, 400)), nil }}
	s.backend = b
	if r := observe(t.Context(), s, ObserveArgs{Desktop: true}); r.err != nil {
		t.Fatal(r.err)
	}
	a := ActArgs{Step: Step{Action: "click", WindowSelector: WindowSelector{WindowID: "w1"}, Point: &desktop.Point{X: 110, Y: 120}}, ObserveAfter: &liveObservation{Off: true}}
	r := act(t.Context(), s, a)
	if r.err != nil || f.input.Point != (desktop.Point{X: 220, Y: 240}) || len(f.pointChecks) != 1 || r.value.(batchResult).Observation != nil {
		t.Fatal(r, f.input)
	}
	a.Space = "window"
	if r := act(t.Context(), s, a); r.err != nil || f.input.Point != (desktop.Point{X: 10, Y: 220}) {
		t.Fatal(r, f.input)
	}
	a.Space = ""
	a.ObserveAfter.Screenshot = true
	requireCode(t, act(t.Context(), s, a), "invalid_argument")
	a.ObserveAfter.Screenshot = false
	f.displays[0].Bounds.Width = 1300
	requireCode(t, act(t.Context(), s, a), "stale_snapshot")
	if f.inputs != 2 {
		t.Fatal("wrong dispatch count")
	}
}

func TestVisualWindowSingleFollowUp(t *testing.T) {
	s, f := setup()
	s.visual = true
	b := &sampledWindow{fakeDesktop: f, frame: image.NewRGBA(image.Rect(0, 0, 500, 250))}
	s.backend = b
	if r := observe(t.Context(), s, ObserveArgs{ScreenshotOnly: true}); r.err != nil {
		t.Fatal(r.err)
	}
	step := Step{Action: "click", Point: &desktop.Point{X: 120, Y: 75}}
	r := run(t.Context(), s, RunArgs{Steps: []Step{step, step}})
	if r.err != nil || f.input.Point != (desktop.Point{X: 140, Y: 250}) || f.inputs != 2 || r.value.(batchResult).Observation.VisualDiff.Status != "unchanged" {
		t.Fatal(r, f.input)
	}
	b.failure = errors.New("capture failed")
	r = act(t.Context(), s, ActArgs{Step: step})
	out := r.value.(batchResult)
	if r.err != nil || !errors.Is(out.observationErr, b.failure) || out.Steps[0].Delivery != "delivered_unverified" || f.inputs != 3 {
		t.Fatal(r, out)
	}
}
