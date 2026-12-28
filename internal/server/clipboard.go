package server

import (
	"context"
	"strings"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type ClipboardArgs struct {
	// Explicit operation on the system clipboard.
	Action string `json:"action"`
	// UTF-8 replacement text. Empty text is a valid write.
	Text *string `json:"text,omitempty"`
}

func clipboard(ctx context.Context, s *state, a ClipboardArgs) response {
	b, ok := s.backend.(desktop.Clipboard)
	if !ok {
		return response{err: desktop.Fail("unsupported_operation", "clipboard")}
	}
	if err := ctx.Err(); err != nil {
		return response{err: err}
	}
	switch a.Action {
	case "read":
		if a.Text != nil {
			return invalid("read does not take text")
		}
		desktop.ReportStage(ctx, "clipboard_read")
		text, err := b.ReadClipboard()
		if err != nil {
			return response{err: err}
		}
		return response{value: map[string]any{"text": text}}
	case "write":
		if a.Text == nil || len(*a.Text) > desktop.MaxClipboardBytes || strings.ContainsRune(*a.Text, 0) {
			return invalid("write requires text up to 1 MiB without NUL")
		}
		desktop.ReportStage(ctx, "clipboard_write")
		result := actionResult{Delivery: "unknown"}
		s.publishAction(result)
		if err := b.WriteClipboard(ctx, *a.Text); err != nil {
			return response{value: result, err: err}
		}
		result.Delivery = "delivered_unverified"
		return response{value: result}
	default:
		return invalid("action: read or write")
	}
}
