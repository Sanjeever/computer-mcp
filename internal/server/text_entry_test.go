package server

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type entryDesktop struct {
	*memoryClipboard
	ops    []string
	lostAt int
	failAt int
}

func (b *entryDesktop) Input(ctx context.Context, op string, in desktop.Input) error {
	b.ops = append(b.ops, op)
	if op == "click" && in.Count != 2 {
		return errors.New("expected double click")
	}
	if len(b.ops) == b.failAt {
		return errors.New("partial dispatch")
	}
	if len(b.ops) == b.lostAt {
		b.windows[0].Active = false
	}
	return b.fakeDesktop.Input(ctx, op, in)
}

func TestEditBatchAndPasteOverMCP(t *testing.T) {
	_, f := setup()
	b := &entryDesktop{memoryClipboard: &memoryClipboard{fakeDesktop: f}}
	cs, _ := connectBatchTest(t, b)
	steps := []any{
		map[string]any{"action": "edit", "point": desktop.Point{X: 110, Y: 20}, "text": "15", "submit": true},
		map[string]any{"action": "edit", "point": desktop.Point{X: 110, Y: 60}, "text": "-2"},
		map[string]any{"action": "paste", "text": "从清晨到星夜"},
	}
	var out batchResult
	r := batchTestCall(t, cs, "computer_run", map[string]any{"steps": steps}, &out)
	if r.IsError || len(out.Steps) != 3 || out.Steps[0].Phase != "submit" || out.Steps[1].Phase != "type" || out.Steps[2].Phase != "paste" {
		t.Fatal(out)
	}
	if !slices.Equal(b.ops, []string{"click", "key", "type", "key", "click", "key", "type", "key"}) || b.writes != 1 || b.text != "从清晨到星夜" || b.input.Keys[1] != "v" {
		t.Fatal(b.ops, b.input, b.writes)
	}
}

func TestEditPartialFailureDoesNotReplay(t *testing.T) {
	step := Step{Action: "edit", Point: &desktop.Point{X: 105, Y: 20}, Text: "15", Submit: true}
	s, f := setup()
	b := &entryDesktop{memoryClipboard: &memoryClipboard{fakeDesktop: f}, lostAt: 1}
	s.backend = b
	r := run(t.Context(), s, RunArgs{Steps: []Step{step, step}})
	requireCode(t, r, "not_active")
	got := r.value.(batchResult)
	if len(b.ops) != 1 || got.Steps[0].Phase != "click" || got.Steps[0].Delivery != "delivered_unverified" || got.Steps[1].Status != "not_run" {
		t.Fatal(got)
	}
	f.windows[0].Active = true
	b.ops = nil
	b.lostAt = 0
	b.failAt = 3
	r = act(t.Context(), s, ActArgs{Step: step})
	got = r.value.(batchResult)
	if r.err == nil || len(b.ops) != 3 || got.Steps[0].Phase != "type" || got.Steps[0].Delivery != "unknown" {
		t.Fatal(got)
	}
	for _, bad := range []Step{{Action: "paste", Text: "x", Point: step.Point}, {Action: "edit", Text: "x"}, {Action: "edit", Text: "x", Point: step.Point, Mode: "background"}, {Action: "key", Keys: []string{"enter"}, Submit: true}} {
		requireCode(t, run(t.Context(), s, RunArgs{Steps: []Step{step, bad}}), "invalid_argument")
	}
	if len(b.ops) != 3 {
		t.Fatal("bad workflow dispatched input")
	}
}
