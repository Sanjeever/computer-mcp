package server

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type BackgroundArgs struct {
	Button       string             `json:"button,omitempty"`
	Count        int                `json:"count,omitempty"`
	Hover        int                `json:"hover_ms,omitempty"`
	Duration     int                `json:"duration_ms,omitempty"`
	Path         []desktop.Point    `json:"path,omitempty"`
	ObserveAfter *ActionObservation `json:"observe_after,omitempty"`
	SnapshotID   string             `json:"snapshot_id"`
	Op           string             `json:"op"`
	Point        *desktop.Point     `json:"point,omitempty"`
	DX           int                `json:"delta_x,omitempty"`
	DY           int                `json:"delta_y,omitempty"`
	ElementID    string             `json:"element_id,omitempty"`
	Key          string             `json:"key,omitempty"`
	Text         string             `json:"text,omitempty"`
}

func background(ctx context.Context, s *state, a BackgroundArgs) response {
	snap, err := s.latestSnapshot(a.SnapshotID)
	if err != nil {
		return response{err: err}
	}
	r := runBackground(ctx, s, snap, a, s.publishAction)
	if r.err != nil || a.ObserveAfter == nil {
		return r
	}
	result := r.value.(actionResult)
	result.observing = true
	s.publishAction(result)
	next := observe(ctx, s, ObserveArgs{WindowID: snap.Window.ID, Screenshot: a.ObserveAfter.Screenshot})
	result.observationErr = next.err
	if next.err == nil {
		result.Observation = next.value.(*Snapshot)
	}
	return response{value: result, image: next.image}
}

func (a BackgroundArgs) plan(ctx context.Context, snap *Snapshot, in *desktop.Input) (*desktop.Element, error) {
	if err := snap.checkExpiry(); err != nil {
		return nil, err
	}
	if snap.Window == nil || snap.Window.Menu {
		return nil, desktop.Fail("invalid_argument", "background messages require a window")
	}
	if a.Op != "click" && (a.Button != "" || a.Count != 0) || a.Op != "move" && a.Hover != 0 || a.Op != "drag" && (a.Path != nil || a.Duration != 0) || a.Op != "scroll" && (a.DX != 0 || a.DY != 0) {
		return nil, desktop.Fail("invalid_argument", "unexpected message arguments")
	}
	switch a.Op {
	case "click", "scroll", "move", "drag":
		if a.ElementID != "" || a.Key != "" || a.Text != "" || snap.CaptureMode != "window" || (a.Point == nil) != (a.Op == "drag") {
			return nil, desktop.Fail("invalid_argument", "use point or drag path from window capture")
		}
		if a.Op == "drag" {
			d, err := dragDuration(a.Path, a.Duration)
			if err != nil {
				return nil, err
			}
			path, err := mapDragPath(ctx, snap, a.Path)
			if err != nil {
				return nil, err
			}
			in.Point, in.Path, in.Duration = path[0], path, d
			return nil, nil
		}
		if a.Op == "scroll" && (a.DX < -100 || a.DX > 100 || a.DY < -100 || a.DY > 100 || a.DX == 0 && a.DY == 0) {
			return nil, desktop.Fail("invalid_argument", "scroll requires nonzero wheel deltas in -100..100")
		}
		if a.Hover < 0 || a.Hover > 3000 {
			return nil, desktop.Fail("invalid_argument", "hover_ms: 0..3000")
		}
		if a.Op == "click" {
			if a.Button == "" {
				a.Button = "left"
			}
			if a.Count == 0 {
				a.Count = 1
			}
			if !slices.Contains([]string{"left", "right", "middle"}, a.Button) || a.Count < 1 || a.Count > 2 {
				return nil, desktop.Fail("invalid_argument", "button: left/right/middle, count: 1/2")
			}
			in.Button, in.Count = a.Button, a.Count
		}
		p, err := imagePoint(snap, *a.Point)
		in.Point, in.DX, in.DY = p, a.DX, a.DY
		return nil, err
	case "key", "type":
		if a.ElementID == "" || a.Point != nil || a.DX != 0 || a.DY != 0 {
			return nil, desktop.Fail("invalid_argument", "provide a control element_id")
		}
		if a.Op == "key" {
			a.Key = canonicalKey(a.Key)
			if a.Text != "" || !desktop.ValidKey(a.Key) || slices.Contains([]string{"shift", "ctrl", "alt", "meta"}, a.Key) {
				return nil, desktop.Fail("invalid_argument", "one non-modifier key required")
			}
			in.Keys = []string{a.Key}
		} else {
			if a.Key != "" || len(a.Text) == 0 || len(a.Text) > 4096 || strings.ContainsRune(a.Text, 0) {
				return nil, desktop.Fail("invalid_argument", "type requires 1..4096 bytes without NUL")
			}
			in.Text = a.Text
		}
		i := slices.IndexFunc(snap.Elements, func(v desktop.Element) bool { return v.ID == a.ElementID })
		if i < 0 {
			return nil, desktop.Fail("stale_snapshot", a.ElementID)
		}
		e := &snap.Elements[i]
		if !e.Enabled || e.Password {
			return nil, desktop.Fail("action_unavailable", a.Op)
		}
		return e, nil
	default:
		return nil, desktop.Fail("invalid_argument", "op: click, scroll, move, drag, key, type")
	}
}

func runBackground(ctx context.Context, s *state, snap *Snapshot, a BackgroundArgs, publish func(actionResult)) response {
	var in desktop.Input
	e, err := a.plan(ctx, snap, &in)
	if err != nil {
		return response{err: err}
	}
	return dispatchBackground(ctx, s, snap, a, e, in, publish)
}

func dispatchBackground(ctx context.Context, s *state, snap *Snapshot, a BackgroundArgs, e *desktop.Element, in desktop.Input, publish func(actionResult)) response {
	b, ok := s.backend.(desktop.BackgroundBackend)
	if !ok {
		return response{err: desktop.Fail("unsupported_operation", "computer_background")}
	}
	current, err := findWindow(s.backend, snap.Window.ID, false)
	if err != nil {
		return response{err: err}
	}
	if current.BlockedBy != "" {
		return response{err: desktop.Fail("window_blocked", current.BlockedBy)}
	}
	if current.PID != snap.Window.PID || current.OwnerID != snap.Window.OwnerID || current.Bounds != snap.Window.Bounds || current.Cloaked != nil && *current.Cloaked {
		return response{err: desktop.Fail("stale_snapshot", "window changed or cloaked")}
	}
	if current.InputRestriction == "higher_integrity" {
		return response{err: desktop.Fail("permission_denied", "higher_integrity")}
	}
	dispatch, err := b.PrepareBackground(ctx, current, e, a.Op, in)
	if err != nil {
		return response{err: err}
	}
	if err = snap.checkExpiry(); err != nil {
		return response{err: err}
	}
	result := actionResult{Delivery: "unknown"}
	publish(result)
	if err = ctx.Err(); err != nil {
		return response{err: err}
	}
	s.snapshot = nil
	desktop.ReportStage(ctx, "input")
	if err = dispatch.Send(); err != nil {
		return response{value: result, err: err}
	}
	result.Delivery = "delivered_unverified"
	publish(result)
	if dispatch.Verify != nil {
		desktop.ReportStage(ctx, "background_verify")
		if err := dispatch.Verify(); err != nil {
			return response{value: result, err: err}
		}
		result.Delivery = "delivered_verified"
		publish(result)
	}
	if a.Hover > 0 {
		select {
		case <-ctx.Done():
			return response{value: result, err: ctx.Err()}
		case <-time.After(time.Duration(a.Hover) * time.Millisecond):
		}
	}
	return response{value: result}
}
