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
}

func (b *messageDesktop) PrepareBackground(_ context.Context, w desktop.Window, e *desktop.Element, op string, in desktop.Input) (func() error, error) {
	if w.Active || (e == nil) != (op == "scroll" || op == "click") {
		return nil, errors.New("wrong target")
	}
	return func() error { b.dispatched++; b.input = in; return b.inputErr }, nil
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
