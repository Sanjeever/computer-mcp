package server

import (
	"context"
	"testing"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type readDesktop struct {
	*fakeDesktop
	reads int
}

func (b *readDesktop) ReadText(_ context.Context, _ desktop.Window, _ desktop.Element, limit int) (string, string, error) {
	b.reads++
	return "甲😀乙丙", "text_pattern", nil
}
func TestReadRange(t *testing.T) {
	s, f := setup()
	b := &readDesktop{fakeDesktop: f}
	s.backend = b
	observe(t.Context(), s, ObserveArgs{WindowID: "w1"})
	a := ReadArgs{SnapshotID: s.snapshot.ID, ElementID: "0", MaxChars: 2}
	first := readText(t.Context(), s, a).value.(textResult)
	if first.Text != "甲😀" || first.NextOffset != 2 || !first.Truncated {
		t.Fatal(first)
	}
	a.Offset = first.NextOffset
	second := readText(t.Context(), s, a).value.(textResult)
	if second.Text != "乙丙" || second.Truncated || second.NextOffset != 0 {
		t.Fatal(second)
	}
	s.snapshot.Elements[0].Password = true
	requireCode(t, readText(t.Context(), s, a), "action_unavailable")
	s.snapshot = nil
	requireCode(t, readText(t.Context(), s, a), "stale_snapshot")
	if b.reads != 2 {
		t.Fatal("read rejected reference")
	}
}
