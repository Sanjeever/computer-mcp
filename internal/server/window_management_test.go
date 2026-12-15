package server

import (
	"github.com/Sanjeever/computer-mcp/internal/desktop"
	"testing"
)

type managedDesktop struct {
	*fakeDesktop
	enumerations int
}

func (b *managedDesktop) Windows() ([]desktop.Window, error) { return b.ListWindows(false) }
func (b *managedDesktop) ListWindows(include bool) ([]desktop.Window, error) {
	b.enumerations++
	var out []desktop.Window
	for _, w := range b.windows {
		if include || !w.Minimized {
			out = append(out, w)
		}
	}
	return out, nil
}
func (b *managedDesktop) LookupWindow(id string, include bool) (desktop.Window, error) {
	for _, w := range b.windows {
		if w.ID == id && (include || !w.Minimized) {
			return w, nil
		}
	}
	return desktop.Window{}, desktop.Fail("window_not_found", id)
}
func (b *managedDesktop) Window(w desktop.Window, action string, _ desktop.Rect) error {
	if action == "close" {
		b.windows = nil
		return nil
	}
	b.windows[0].Minimized = action == "minimize"
	return nil
}
func TestWindowManagement(t *testing.T) {
	s, f := setup()
	call := func(a WindowArgs) response { return window(t.Context(), s, a) }
	requireCode(t, call(WindowArgs{Action: "restore", WindowID: "w1"}), "unsupported_operation")
	b := &managedDesktop{fakeDesktop: f}
	s.backend = b
	observe(t.Context(), s, ObserveArgs{WindowID: "w1"})
	if s.snapshot == nil || b.enumerations != 0 {
		t.Fatal("exact lookup enumerated desktop")
	}
	r := call(WindowArgs{Action: "minimize", WindowID: "w1"})
	if r.err != nil || !r.value.(desktop.Window).Minimized || s.snapshot != nil {
		t.Fatal(r)
	}
	requireCode(t, observe(t.Context(), s, ObserveArgs{WindowID: "w1"}), "window_not_found")
	for _, include := range []bool{true, false} {
		r := call(WindowArgs{Action: "list", IncludeMinimized: include})
		if (len(r.value.(map[string]any)["windows"].([]desktop.Window)) > 0) != include {
			t.Fatal(r)
		}
	}
	if r := call(WindowArgs{Action: "show_noactivate", WindowID: "w1"}); r.err != nil || r.value.(desktop.Window).Minimized {
		t.Fatal(r)
	}
	if r := call(WindowArgs{Action: "close", WindowID: "w1"}); r.err != nil || r.value.(map[string]any)["delivery"] != "delivered_unverified" {
		t.Fatal(r)
	}
}
