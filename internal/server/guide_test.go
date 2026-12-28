package server

import (
	"context"
	"testing"
	"time"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type guideDesktop struct {
	*fakeDesktop
	shown    []desktop.Point
	duration time.Duration
}

func (b *guideDesktop) ShowPointer(ctx context.Context, p desktop.Point, d time.Duration) error {
	b.shown = append(b.shown, p)
	b.duration = d
	return ctx.Err()
}

func TestGuideDoesNotSendInput(t *testing.T) {
	_, f := setup()
	b := &guideDesktop{fakeDesktop: f}
	cs, _ := connectBatchTest(t, b)
	var got batchResult
	r := batchTestCall(t, cs, "computer_act", map[string]any{"action": "point", "target": map[string]any{"name": "Save"}}, &got)
	if r.IsError || got.Steps[0].Mode != "guide" || got.Steps[0].Delivery != "not_delivered" || len(b.shown) != 1 || b.shown[0] != (desktop.Point{X: 120, Y: 130}) || b.duration != time.Second || f.inputs != 0 {
		t.Fatal(got, b.shown)
	}
	s := &state{backend: b}
	a := ActArgs{Step: Step{Action: "point", Point: &desktop.Point{}, Duration: 3001}}
	requireCode(t, act(t.Context(), s, a), "invalid_argument")
	a.Duration = 200
	f.pointErr = desktop.Fail("target_obscured", "cover")
	requireCode(t, act(t.Context(), s, a), "target_obscured")
	if len(b.shown) != 1 || f.inputs != 0 {
		t.Fatal("unexpected guide or input")
	}
}
