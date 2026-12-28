package server

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type sharedDesktop struct {
	*fakeDesktop
	pointer    desktop.PointerState
	reads      int
	takeover   int
	held       bool
	operations []string
	fail       error
	cancel     context.CancelFunc
}

func (b *sharedDesktop) PointerState() (desktop.PointerState, error) {
	b.reads++
	if b.held {
		return desktop.PointerState{}, desktop.Fail("user_takeover", "held")
	}
	if b.reads == b.takeover {
		b.pointer.LastInput++
		b.pointer.Position.X += 40
	}
	return b.pointer, nil
}

func (b *sharedDesktop) Input(ctx context.Context, op string, in desktop.Input) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b.operations = append(b.operations, op)
	b.pointer.Position = in.Point
	if op == "move" {
		return nil
	}
	if b.cancel != nil {
		b.cancel()
	}
	return b.fail
}

func TestSharedInputAndTakeover(t *testing.T) {
	original := desktop.Point{X: -715, Y: 920}
	for _, tc := range []struct {
		name     string
		takeover int
		held     bool
		want     []string
		delivery string
	}{
		{"restore", 0, false, []string{"click", "move"}, "delivered_unverified"},
		{"button_held", 0, true, nil, "not_delivered"},
		{"moving_before", 2, false, nil, "not_delivered"},
		{"moving_after", 3, false, []string{"click"}, "delivered_unverified"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, f := setup()
			b := &sharedDesktop{fakeDesktop: f, takeover: tc.takeover, held: tc.held, pointer: desktop.PointerState{Position: original}}
			s.backend = b
			step := Step{Action: "click", Mode: "shared", Point: &desktop.Point{X: 20, Y: 10}}
			steps := []Step{step}
			if tc.name != "restore" {
				steps = append(steps, step)
			}
			r := run(t.Context(), s, RunArgs{Steps: steps})
			got := r.value.(batchResult)
			if tc.name == "restore" {
				if r.err != nil || !got.Steps[0].PointerRestored || b.pointer.Position != original {
					t.Fatal(r.err, got)
				}
			} else {
				requireCode(t, r, "user_takeover")
				if got.Steps[1].Status != "not_run" || got.Steps[0].PointerRestored {
					t.Fatal(got)
				}
			}
			if !slices.Equal(b.operations, tc.want) || got.Steps[0].Delivery != tc.delivery {
				t.Fatal(b.operations, got)
			}
		})
	}
}

func TestSharedCancellationRestoresWithoutReplay(t *testing.T) {
	s, f := setup()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	b := &sharedDesktop{fakeDesktop: f, cancel: cancel, fail: errors.New("uncertain scroll")}
	s.backend = b
	a := ActArgs{Step: Step{Action: "scroll", Mode: "shared", Point: &desktop.Point{X: 40, Y: 50}, DY: 3}}
	r := act(ctx, s, a)
	if !errors.Is(r.err, b.fail) || !slices.Equal(b.operations, []string{"scroll", "move"}) || r.value.(batchResult).Steps[0].Delivery != "unknown" {
		t.Fatal(r, b.operations)
	}
	a.HoldKeys = []string{"shift"}
	requireCode(t, act(t.Context(), s, a), "invalid_argument")
}

func TestSharedPrefersSemanticAndBackground(t *testing.T) {
	a := ActArgs{Step: Step{WindowSelector: WindowSelector{WindowID: "w1"}, Action: "click", Mode: "shared", Target: Target{Name: "Save"}}}
	s, b, _ := setupAction(t, "invoke")
	if r := act(t.Context(), s, a); r.err != nil || b.dispatches != 1 || b.inputs != 0 {
		t.Fatal(r)
	}
	s, f := setup()
	f.windows[0].Active = false
	messages := &messageDesktop{fakeDesktop: f}
	s.backend = messages
	if r := act(t.Context(), s, a); r.err != nil || messages.dispatched != 1 || messages.inputs != 0 {
		t.Fatal(r)
	}
}
