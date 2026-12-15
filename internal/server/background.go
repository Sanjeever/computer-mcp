package server

import (
	"context"
	"slices"
	"strings"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type BackgroundArgs struct {
	SnapshotID string         `json:"snapshot_id"`
	Op         string         `json:"op"`
	Point      *desktop.Point `json:"point,omitempty"`
	DX         int            `json:"delta_x,omitempty"`
	DY         int            `json:"delta_y,omitempty"`
	ElementID  string         `json:"element_id,omitempty"`
	Key        string         `json:"key,omitempty"`
	Text       string         `json:"text,omitempty"`
}

func background(ctx context.Context, s *state, a BackgroundArgs) response {
	b, ok := s.backend.(desktop.BackgroundBackend)
	if !ok {
		return response{err: desktop.Fail("unsupported_operation", "computer_background")}
	}
	snap, err := s.latestSnapshot(a.SnapshotID)
	if err != nil {
		return response{err: err}
	}
	if err := snap.checkExpiry(); err != nil {
		return response{err: err}
	}
	if snap.Window == nil || snap.Window.Menu {
		return invalid("background messages require a window")
	}
	var e *desktop.Element
	var in desktop.Input
	switch a.Op {
	case "click", "scroll":
		if a.Point == nil || a.ElementID != "" || a.Key != "" || a.Text != "" || snap.CaptureMode != "window" {
			return invalid("provide a point from a window capture")
		}
		if a.DX < -100 || a.DX > 100 || a.DY < -100 || a.DY > 100 || (a.DX == 0 && a.DY == 0) != (a.Op == "click") {
			return invalid("only scroll requires nonzero wheel deltas in -100..100")
		}
		in.Point, err = imagePoint(snap, *a.Point)
		if err != nil {
			return response{err: err}
		}
		in.DX, in.DY = a.DX, a.DY
	case "key", "type":
		if a.ElementID == "" || a.Point != nil || a.DX != 0 || a.DY != 0 {
			return invalid("provide a control element_id")
		}
		if a.Op == "key" {
			if a.Text != "" || !desktop.ValidKey(a.Key) || slices.Contains([]string{"shift", "ctrl", "alt", "meta"}, a.Key) {
				return invalid("one non-modifier key required")
			}
			in.Keys = []string{a.Key}
		} else {
			if a.Key != "" || len(a.Text) == 0 || len(a.Text) > 4096 || strings.ContainsRune(a.Text, 0) {
				return invalid("type requires 1..4096 bytes without NUL")
			}
			in.Text = a.Text
		}
		i := slices.IndexFunc(snap.Elements, func(v desktop.Element) bool { return v.ID == a.ElementID })
		if i < 0 {
			return response{err: desktop.Fail("stale_snapshot", a.ElementID)}
		}
		e = &snap.Elements[i]
		if !e.Enabled || e.Password {
			return response{err: desktop.Fail("action_unavailable", a.Op)}
		}
	default:
		return invalid("op: click, scroll, key, type")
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
	s.publishAction(result)
	if err = ctx.Err(); err != nil {
		return response{err: err}
	}
	s.snapshot = nil
	desktop.ReportStage(ctx, "input")
	if err = dispatch(); err != nil {
		return response{value: result, err: err}
	}
	result.Delivery = "delivered_unverified"
	s.publishAction(result)
	return response{value: result}
}
