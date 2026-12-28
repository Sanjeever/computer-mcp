package server

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

// Prefer a missed action to a tug of war. This guard observes activity only
// during this step, without installing hooks or recording user input.
func (a Step) sharedInput(ctx context.Context, s *state, w desktop.Window, e *desktop.Element, in *desktop.Input, receipt *batchStepResult, report func()) error {
	pointer, ok := s.backend.(desktop.PointerObserver)
	if !ok {
		return desktop.Fail("unsupported_operation", "Windows shared pointer")
	}
	before, err := pointer.PointerState()
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(60 * time.Millisecond):
	}
	if !a.desktopPoint() {
		current, err := findWindow(s.backend, w.ID, false)
		if err != nil {
			return err
		}
		if current.PID != w.PID || current.Bounds != w.Bounds || current.OwnerID != w.OwnerID {
			return desktop.Fail("stale_target", "window changed before shared input")
		}
		w = current
	}
	if err := a.pointer(ctx, s, w, e, in, "physical"); err != nil {
		return err
	}
	ready, err := pointer.PointerState()
	if err != nil {
		return err
	}
	if ready != before {
		return desktop.Fail("user_takeover", "activity before dispatch")
	}
	receipt.Delivery = "unknown"
	report()
	if err := ctx.Err(); err != nil {
		receipt.Delivery = "not_delivered"
		return err
	}
	s.snapshot = nil
	desktop.ReportStage(ctx, "shared_input")
	dispatchErr := s.backend.Input(ctx, a.Action, *in)
	if dispatchErr == nil {
		receipt.Delivery = "delivered_unverified"
		report()
	}
	// Windows SetCursorPos converts both coordinates to signed integers.
	expected := desktop.Point{X: math.Trunc(in.Point.X), Y: math.Trunc(in.Point.Y)}
	restoreErr := restorePointer(ctx, s.backend, pointer, before.Position, expected)
	receipt.PointerRestored = restoreErr == nil
	return errors.Join(dispatchErr, restoreErr)
}

func restorePointer(ctx context.Context, b desktop.Backend, observer desktop.PointerObserver, original, expected desktop.Point) error {
	current, err := observer.PointerState()
	if err != nil {
		return err
	}
	if current.Position != expected {
		return desktop.Fail("user_takeover", "pointer moved after dispatch")
	}
	if original == expected {
		return nil
	}
	// Cancellation must not strand the pointer at the automation target.
	if err := b.Input(context.WithoutCancel(ctx), "move", desktop.Input{Point: original}); err != nil {
		return err
	}
	current, err = observer.PointerState()
	if err != nil {
		return err
	}
	if current.Position != original {
		return desktop.Fail("user_takeover", "pointer moved during restoration")
	}
	return nil
}
