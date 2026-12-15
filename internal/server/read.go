package server

import (
	"context"
	"slices"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type ReadArgs struct {
	SnapshotID string `json:"snapshot_id"`
	ElementID  string `json:"element_id"`
	Offset     int    `json:"offset,omitempty"`
	MaxChars   int    `json:"max_chars,omitempty"`
}

type textResult struct {
	Text       string `json:"text"`
	Source     string `json:"source"`
	Truncated  bool   `json:"truncated"`
	NextOffset int    `json:"next_offset,omitempty"`
}

func readText(ctx context.Context, s *state, a ReadArgs) response {
	snap, err := s.latestSnapshot(a.SnapshotID)
	if err != nil {
		return response{err: err}
	}
	return readSnapshotText(ctx, s, snap, a)
}

func readSnapshotText(ctx context.Context, s *state, snap *Snapshot, a ReadArgs) response {
	if a.MaxChars == 0 {
		a.MaxChars = 4000
	}
	if a.ElementID == "" || a.Offset < 0 || a.Offset > 65535 || a.MaxChars < 1 || a.MaxChars > 16000 {
		return invalid("element_id required, offset: 0..65535, max_chars: 1..16000")
	}
	b, ok := s.backend.(desktop.TextReader)
	if !ok {
		return response{err: desktop.Fail("unsupported_operation", "computer_read")}
	}
	if err := snap.checkExpiry(); err != nil {
		return response{err: err}
	}
	if snap.Window == nil || snap.Window.Menu || snap.ScreenshotOnly {
		return invalid("computer_read requires a window accessibility snapshot")
	}
	i := slices.IndexFunc(snap.Elements, func(e desktop.Element) bool { return e.ID == a.ElementID })
	if i < 0 {
		return response{err: desktop.Fail("stale_snapshot", a.ElementID)}
	}
	e := snap.Elements[i]
	if e.Password {
		return response{err: desktop.Fail("action_unavailable", "password")}
	}
	end := min(a.Offset+a.MaxChars, 65536)
	text, source, err := b.ReadText(ctx, *snap.Window, e, end+1)
	if err != nil {
		return response{err: err}
	}
	chars := []rune(text)
	end = min(end, len(chars))
	out := textResult{Source: source, Text: string(chars[min(a.Offset, end):end]), Truncated: end < len(chars)}
	if out.Truncated && end < 65536 {
		out.NextOffset = end
	}
	return response{value: out}
}
