package server

import (
	"context"
	"runtime"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

// Keep the original window pinned throughout the edit. Report each dispatch
// before entering a provider so a timeout cannot make a partial edit look safe
// to repeat. The caller's step index stays stable.
func (a Step) enterText(ctx context.Context, s *state, w desktop.Window, receipt *batchStepResult, report func()) error {
	receipt.Mode = "physical"
	modifier := "ctrl"
	if runtime.GOOS == "darwin" {
		modifier = "meta"
	}
	if err := prepareKeyboard(ctx, s, w.ID, false, "", 0); err != nil {
		return err
	}
	send := func(phase string, dispatch func() error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		receipt.Phase = phase
		receipt.Delivery = "unknown"
		report()
		if err := ctx.Err(); err != nil {
			return err
		}
		s.snapshot = nil
		desktop.ReportStage(ctx, phase)
		if err := dispatch(); err != nil {
			return err
		}
		receipt.Delivery = "delivered_unverified"
		report()
		return nil
	}
	keyboard := func(phase, op string, in desktop.Input) error {
		if err := prepareKeyboard(ctx, s, w.ID, false, "", 0); err != nil {
			return err
		}
		return send(phase, func() error { return s.backend.Input(ctx, op, in) })
	}
	if a.Action == "paste" {
		b, ok := s.backend.(desktop.Clipboard)
		if !ok {
			return desktop.Fail("unsupported_operation", "clipboard")
		}
		if err := send("clipboard_write", func() error { return b.WriteClipboard(ctx, a.Text) }); err != nil {
			return err
		}
		return keyboard("paste", "key", desktop.Input{Keys: []string{modifier, "v"}})
	}
	a.Action = "click"
	in := desktop.Input{Count: a.Count}
	if in.Count == 0 {
		in.Count = 2
	}
	if err := a.pointer(ctx, s, w, nil, &in, "physical"); err != nil {
		return err
	}
	if a.desktopPoint() {
		if !w.Bounds.Contains(in.Point) {
			return desktop.Fail("invalid_argument", "edit point outside active window")
		}
		if err := s.backend.CheckPoint(w, in.Point, false); err != nil {
			return err
		}
	}
	if err := send("click", func() error { return s.backend.Input(ctx, "click", in) }); err != nil {
		return err
	}
	if err := keyboard("select_all", "key", desktop.Input{Keys: []string{modifier, "a"}}); err != nil {
		return err
	}
	if err := keyboard("type", "type", desktop.Input{Text: a.Text}); err != nil {
		return err
	}
	if a.Submit {
		return keyboard("submit", "key", desktop.Input{Keys: []string{"enter"}})
	}
	return nil
}
