package server

import (
	"testing"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

func TestFindAcrossWindows(t *testing.T) {
	s, b := setup()
	b.windows[0].App = "Editor"
	b.windows = append(b.windows, desktop.Window{ID: "w2", PID: 20, App: "Other", Bounds: b.windows[0].Bounds})
	a := FindArgs{WindowSelector: WindowSelector{ByApp: "editor"}, Target: Target{Name: "Save", Role: "button"}}
	b.nodes = append(b.nodes, desktop.Element{ID: "1", Name: "Save As", Role: "button"})
	got := find(t.Context(), s, a)
	if got.err != nil {
		t.Fatal(got.err)
	}
	r := got.value.(searchResult)
	if len(r.Matches) != 1 || r.Matches[0].Ref == 0 {
		t.Fatal(r)
	}
	byRef := FindArgs{Target: Target{Ref: r.Matches[0].Ref}}
	if err := find(t.Context(), s, FindArgs{WindowSelector: WindowSelector{WindowID: "w2"}}).err; err != nil {
		t.Fatal(err)
	}
	b.windows[0].Bounds.X += 10
	b.nodes[0].Bounds.X += 10
	refreshed := find(t.Context(), s, byRef)
	if refreshed.err != nil || refreshed.value.(searchResult).Matches[0].Bounds.X != 110 {
		t.Fatal(refreshed)
	}
	wrong := byRef
	wrong.WindowID = "w2"
	requireCode(t, find(t.Context(), s, wrong), "stale_target")
	b.nodes[0].Name = "Delete"
	requireCode(t, find(t.Context(), s, byRef), "stale_target")
	b.nodes[0].Name = "Save"
	find(t.Context(), s, a)
	requireCode(t, find(t.Context(), s, byRef), "stale_target")
}
