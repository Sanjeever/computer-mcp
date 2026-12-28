package server

import (
	"context"
	"strings"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type batchInput struct {
	mode       string
	step       batchStepArgs
	input      desktop.Input
	background BackgroundArgs
}

func (a batchStepArgs) hasInputArgs() bool {
	return a.Mode != "" || a.Point != nil || a.Button != "" || a.Count != 0 || a.Keys != nil || a.FocusName != ""
}

func (a batchStepArgs) planInput(ctx context.Context, s *state, snap *Snapshot) (batchInput, error) {
	bad := func(detail string) (batchInput, error) { return batchInput{}, desktop.Fail("invalid_argument", detail) }
	if snap.Window == nil || snap.Window.Menu || a.Value != nil || a.Timeout < 0 || a.Timeout > 10000 || len(a.FocusName) > 1024 {
		return bad("invalid window input arguments")
	}
	if err := snap.checkExpiry(); err != nil {
		return batchInput{}, err
	}
	_, messages := s.backend.(desktop.BackgroundBackend)
	out := batchInput{mode: a.Mode, step: a}
	if a.Mode == "auto" {
		out.mode = "foreground"
		if messages {
			preferred := ""
			if snap.Capabilities != nil {
				preferred = snap.Capabilities.PreferredPointerMode
			} else {
				_, preferred = pointerStrategy(snap.Window.ClassName, "")
			}
			backgroundClick := a.Op == "click" && snap.CaptureMode == "window" && preferred != "foreground" && (!snap.Window.Active || preferred == "background")
			if backgroundClick || a.Op != "click" && a.ElementID != "" {
				out.mode = "background"
			}
		}
	}
	if out.mode != "foreground" && out.mode != "background" {
		return bad("click, key and type require mode foreground, background or auto")
	}
	if a.Op == "click" {
		if a.Point == nil || a.ElementID != "" || a.Text != "" || a.Keys != nil || a.FocusName != "" || a.Timeout != 0 {
			return bad("click requires a point")
		}
		if a.Button == "" {
			a.Button = "left"
		}
		if a.Count == 0 {
			a.Count = 1
		}
		if (a.Button != "left" && a.Button != "right" && a.Button != "middle") || a.Count < 1 || a.Count > 2 {
			return bad("invalid button or count")
		}
		p, err := imagePoint(snap, *a.Point)
		if err != nil {
			return batchInput{}, err
		}
		out.input = desktop.Input{Point: p, Button: a.Button, Count: a.Count}
	} else {
		if a.Point != nil || a.Count != 0 || a.Button != "" {
			return bad("unexpected pointer arguments")
		}
		if a.Op == "key" {
			if a.Text != "" {
				return bad("key requires keys")
			}
			if err := validateChord(a.Keys); err != nil {
				return batchInput{}, err
			}
			out.input.Keys = canonicalKeys(a.Keys)
		} else {
			if a.Keys != nil || len(a.Text) == 0 || len(a.Text) > 4096 || strings.ContainsRune(a.Text, 0) {
				return bad("type requires 1..4096 bytes of non-NUL text")
			}
			out.input.Text = a.Text
		}
	}
	if out.mode == "background" {
		if !messages {
			return batchInput{}, desktop.Fail("unsupported_operation", "background messages")
		}
		if a.FocusName != "" || a.Timeout != 0 || len(a.Keys) > 1 {
			return bad("focus_name, timeout_ms and chords require foreground mode")
		}
		out.background = BackgroundArgs{Op: a.Op, ElementID: a.ElementID, Point: a.Point, Text: a.Text, Button: a.Button, Count: a.Count}
		if len(a.Keys) > 0 {
			out.background.Key = a.Keys[0]
		}
		_, err := out.background.plan(ctx, snap, &out.input)
		return out, err
	}
	if a.ElementID != "" {
		return bad("foreground keyboard targets the current focus, use focus_name")
	}
	return out, nil
}

func (a batchInput) run(ctx context.Context, s *state, snap *Snapshot, publish func(actionResult)) response {
	if a.mode == "background" {
		return runBackground(ctx, s, snap, a.background, publish)
	}
	if err := s.validateSnapshotTarget(snap); err != nil {
		return response{err: err}
	}
	if a.step.Op == "click" {
		if err := s.backend.CheckPoint(*snap.Window, a.input.Point, snap.CaptureMode == "screen"); err != nil {
			return response{err: err}
		}
	} else if err := prepareKeyboard(ctx, s, snap.Window.ID, false, a.step.FocusName, a.step.Timeout); err != nil {
		return response{err: err}
	}
	if err := s.validateSnapshotTarget(snap); err != nil {
		return response{err: err}
	}
	if err := ctx.Err(); err != nil {
		return response{err: err}
	}
	publish(actionResult{Delivery: "unknown"})
	if err := ctx.Err(); err != nil {
		return response{err: err}
	}
	s.snapshot = nil
	desktop.ReportStage(ctx, "input")
	if err := s.backend.Input(ctx, a.step.Op, a.input); err != nil {
		return response{err: err}
	}
	publish(actionResult{Delivery: "delivered_unverified"})
	return response{}
}
