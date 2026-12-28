package server

import (
	"image"
	"testing"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

func TestLiveFollowPopupOverMCP(t *testing.T) {
	_, b := setupClickDesktop()
	main := b.windows[0]
	dialog := desktop.Window{ID: "font", OwnerID: main.ID, PID: main.PID, Active: true, Bounds: desktop.Rect{X: 1369, Y: 82, Width: 311, Height: 520}}
	b.afterInput = func() {
		if b.inputs == 1 {
			b.windows[0].Active = false
			b.windows = append(b.windows, dialog)
		} else {
			main.Active = true
			b.windows = []desktop.Window{main}
		}
	}
	cs, _ := connectBatchTest(t, b)
	for i, want := range []string{"font", main.ID} {
		var got batchResult
		r := batchTestCall(t, cs, "computer_act", map[string]any{"action": "click", "point": desktop.Point{X: 100, Y: 369}, "observe_after": map[string]any{"screenshot_only": true, "follow_popup": true, "max_width": 800}}, &got)
		if r.IsError || len(r.Content) != 2 || got.Observation == nil || got.Observation.ImageInput.WindowID != want || got.Steps[0].Delivery != "delivered_unverified" || b.calls != 0 || b.inputs != i+1 {
			t.Fatalf("step %d: %+v", i, got)
		}
	}
}

func TestLiveDiffReusesExplicitObservation(t *testing.T) {
	s, f := setup()
	b := &sampledWindow{fakeDesktop: f, frame: image.NewRGBA(image.Rect(0, 0, 80, 60))}
	s.backend = b
	crop := &desktop.Rect{X: -25, Y: 201, Width: 160, Height: 120}
	if r := observe(t.Context(), s, ObserveArgs{VisualDiff: true, Region: crop}); r.err != nil {
		t.Fatal(r.err)
	}
	base := s.snapshot.ID
	after := &liveObservation{VisualDiff: true, Region: crop}
	a := RunArgs{Steps: []Step{{Action: "key", Keys: []string{"escape"}}}, ObserveAfter: after}
	r := run(t.Context(), s, a)
	out := r.value.(batchResult)
	if r.err != nil || out.Observation == nil || out.Observation.VisualDiff.Status != "unchanged" || out.Observation.VisualDiff.BaseID != base || len(r.image) > 0 || f.calls != 0 {
		t.Fatal(r.err, out)
	}
	after.MaxWidth = 10
	requireCode(t, run(t.Context(), s, a), "invalid_argument")
	if f.inputs != 1 {
		t.Fatal("malformed observation was not validated before dispatch")
	}
}

func TestLiveFollowPopupRejectsFocusTheft(t *testing.T) {
	s, b := setupClickDesktop()
	b.afterInput = func() {
		b.windows = []desktop.Window{{ID: "other", PID: 99, Active: true, Bounds: b.windows[0].Bounds}}
	}
	r := act(t.Context(), s, ActArgs{Step: Step{Action: "key", Keys: []string{"enter"}}, ObserveAfter: &liveObservation{ScreenshotOnly: true, FollowPopup: true}})
	out := r.value.(batchResult)
	if r.err != nil || out.observationErr == nil || out.Observation != nil || b.captureMode != "" || b.inputs != 1 || out.Steps[0].Delivery != "delivered_unverified" {
		t.Fatal(r.err, out)
	}
}
