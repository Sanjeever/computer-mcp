package server

import (
	"context"
	"strings"
	"testing"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type memoryClipboard struct {
	*fakeDesktop
	text   string
	writes int
}

func (b *memoryClipboard) ReadClipboard() (string, error) { return b.text, b.err }
func (b *memoryClipboard) WriteClipboard(_ context.Context, text string) error {
	b.writes++
	b.text = text
	return b.err
}

func TestClipboardProtocol(t *testing.T) {
	_, f := setup()
	b := &memoryClipboard{fakeDesktop: f}
	cs, _ := connectBatchTest(t, b)
	var got map[string]any
	value := "中文 🌍\nsecond"
	r := batchTestCall(t, cs, "computer_clipboard", map[string]any{"action": "write", "text": value}, &got)
	if r.IsError || got["delivery"] != "delivered_unverified" || got["text"] != nil {
		t.Fatal(got)
	}
	r = batchTestCall(t, cs, "computer_clipboard", map[string]any{"action": "read"}, &got)
	if r.IsError || got["text"] != value || b.inputs != 0 {
		t.Fatal(got)
	}
	for _, text := range []string{"a\x00b", strings.Repeat("x", desktop.MaxClipboardBytes+1)} {
		requireCode(t, clipboard(t.Context(), &state{backend: b}, ClipboardArgs{Action: "write", Text: &text}), "invalid_argument")
	}
	if b.writes != 1 {
		t.Fatal("invalid clipboard writes")
	}
	b.err = desktop.Fail("native_error", "clipboard busy")
	r = batchTestCall(t, cs, "computer_clipboard", map[string]any{"action": "write", "text": ""}, &got)
	if !r.IsError || got["delivery"] != "unknown" || b.writes != 2 {
		t.Fatal(got)
	}
}

func TestVisualClipboardAlias(t *testing.T) {
	_, f := setup()
	b := &memoryClipboard{fakeDesktop: f}
	cs, _ := connectTestMode(t, b, true)
	var write actionResult
	r := batchTestCall(t, cs, "clipboard", map[string]any{"action": "write", "text": "字幕"}, &write)
	if r.IsError || b.writes != 1 || write.Delivery != "delivered_unverified" {
		t.Fatal(write)
	}
	var read map[string]string
	r = batchTestCall(t, cs, "computer_clipboard", map[string]any{"action": "read"}, &read)
	if r.IsError || read["text"] != "字幕" {
		t.Fatal(read)
	}
}
