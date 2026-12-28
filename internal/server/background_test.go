package server

import (
	"context"
	"errors"
	"testing"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type messageDesktop struct {
	*fakeDesktop
	dispatched int
	verify     func() error
}

func (b *messageDesktop) PrepareBackground(_ context.Context, w desktop.Window, e *desktop.Element, op string, in desktop.Input) (*desktop.BackgroundDispatch, error) {
	if w.Active || (e != nil) != (op == "key" || op == "type" || op == "insert") {
		return nil, errors.New("wrong target")
	}
	return &desktop.BackgroundDispatch{Send: func() error { b.dispatched++; b.input = in; return b.inputErr }, Verify: b.verify}, nil
}

func TestBackgroundPointerOptions(t *testing.T) {
	s, f := setup()
	f.windows[0].Active = false
	b := &messageDesktop{fakeDesktop: f}
	s.backend = b
	p := desktop.Point{X: 23, Y: 25}
	for _, a := range []BackgroundArgs{{Op: "click", Button: "right", Count: 2, Point: &p}, {Op: "move", Hover: 1, Point: &p}, {Op: "drag", Path: []desktop.Point{p, {X: 30, Y: 30}}, Duration: 150}} {
		observe(t.Context(), s, ObserveArgs{WindowID: "w1", Screenshot: true})
		a.SnapshotID = s.snapshot.ID
		bad := a
		bad.Button = "invalid"
		requireCode(t, background(t.Context(), s, bad), "invalid_argument")
		a.ObserveAfter = &ActionObservation{}
		r := background(t.Context(), s, a)
		if r.err != nil || r.value.(actionResult).Observation == nil || b.input.Point != (desktop.Point{X: -54, Y: 150}) || b.input.Count != a.Count || b.input.Button != a.Button || len(b.input.Path) != len(a.Path) {
			t.Fatal(a, r, b.input)
		}
	}
	if b.inputs != 0 || b.dispatched != 3 {
		t.Fatal("unexpected physical or duplicate dispatch")
	}
}

func TestInsertVerificationReceipts(t *testing.T) {
	s, f := setup()
	f.windows[0].Active = false
	b := &messageDesktop{fakeDesktop: f}
	s.backend = b
	step := Step{Action: "insert", WindowSelector: WindowSelector{WindowID: "w1"}, Target: Target{Name: "Save"}, Text: "new"}
	b.verify = func() error { return nil }
	r := act(t.Context(), s, ActArgs{Step: step})
	if r.err != nil || r.value.(batchResult).Steps[0].Delivery != "delivered_verified" {
		t.Fatal(r)
	}
	b.verify = func() error { return desktop.Fail("action_unverified", "changed") }
	r = run(t.Context(), s, RunArgs{Steps: []Step{step, step}})
	requireCode(t, r, "action_unverified")
	out := r.value.(batchResult)
	if b.dispatched != 2 || out.Steps[0].Delivery != "delivered_unverified" || out.Steps[1].Status != "not_run" {
		t.Fatal(out)
	}
}
func TestBackgroundMessages(t *testing.T) {
	s, f := setup()
	f.windows[0].Active = false
	b := &messageDesktop{fakeDesktop: f}
	s.backend = b
	observe(t.Context(), s, ObserveArgs{WindowID: "w1", Screenshot: true})
	a := BackgroundArgs{SnapshotID: s.snapshot.ID, Op: "click", Point: &desktop.Point{X: 10, Y: 10}}
	s.snapshot.CaptureMode = "screen"
	requireCode(t, background(t.Context(), s, a), "invalid_argument")
	s.snapshot.CaptureMode = "window"
	f.windows[0].BlockedBy = "popup"
	requireCode(t, background(t.Context(), s, a), "window_blocked")
	f.windows[0].BlockedBy = ""
	r := background(t.Context(), s, a)
	if r.err != nil || r.value.(actionResult).Delivery != "delivered_unverified" || b.input.Point != (desktop.Point{X: -80, Y: 120}) || b.inputs != 0 || b.dispatched != 1 {
		t.Fatalf("dispatch: %+v", r)
	}
	requireCode(t, background(t.Context(), s, a), "stale_snapshot")
	observe(t.Context(), s, ObserveArgs{WindowID: "w1"})
	a = BackgroundArgs{SnapshotID: s.snapshot.ID, Op: "key", ElementID: "0", Key: "ctrl"}
	requireCode(t, background(t.Context(), s, a), "invalid_argument")
	a.Key = "down"
	s.snapshot.Elements[0].Password = true
	requireCode(t, background(t.Context(), s, a), "action_unavailable")
	s.snapshot.Elements[0].Password = false
	b.inputErr = errors.New("partial")
	r = background(t.Context(), s, a)
	if r.err == nil || r.value.(actionResult).Delivery != "unknown" || b.dispatched != 2 || s.snapshot != nil {
		t.Fatal("lost uncertain delivery")
	}
}
