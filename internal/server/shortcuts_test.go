package server

import (
	"slices"
	"testing"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

func TestEscapeSpellingAcrossRoutes(t *testing.T) {
	s, f := setup()
	original := []string{"ctrl", "esc"}
	check := func(r response, keys ...string) {
		t.Helper()
		if r.err != nil || !slices.Equal(f.input.Keys, keys) {
			t.Fatalf("keys=%v error=%v", f.input.Keys, r.err)
		}
		f.input = desktop.Input{}
	}
	check(run(t.Context(), s, RunArgs{Steps: []Step{{Action: "key", Keys: original}}}), "ctrl", "escape")
	if original[1] != "esc" {
		t.Fatal("mutated caller's keys")
	}
	check(key(t.Context(), s, KeyArgs{WindowID: "w1", Keys: []string{"Esc"}}), "escape")
	observe(t.Context(), s, ObserveArgs{})
	check(batch(t.Context(), s, BatchArgs{SnapshotID: s.snapshot.ID, Steps: []batchStepArgs{{Op: "key", Mode: "foreground", Keys: []string{"esc"}}}}), "escape")
	s.backend = &messageDesktop{fakeDesktop: f}
	f.windows[0].Active = false
	check(act(t.Context(), s, ActArgs{Step: Step{WindowSelector: WindowSelector{WindowID: "w1"}, Action: "key", Target: Target{Name: "Save"}, Keys: []string{"esc"}}}), "escape")
	if validateChord([]string{"esc", "escape"}) == nil {
		t.Fatal("duplicate accepted")
	}
}

func TestFindTextShortcutOverMCP(t *testing.T) {
	_, f := setup()
	f.nodes = append(f.nodes, desktop.Element{ID: "1", Name: "开始创作", Role: "button"})
	cs, _ := connectBatchTest(t, f)
	var got searchResult
	r := batchTestCall(t, cs, "computer_find", map[string]any{"text": "创作", "target": map[string]any{"role": "button"}}, &got)
	if r.IsError || len(got.Matches) != 1 || got.Matches[0].Name != "开始创作" {
		t.Fatal(got)
	}
	for _, target := range []Target{{Text: "Save"}, {Ref: 1}} {
		var failure toolFailure
		r = batchTestCall(t, cs, "computer_find", map[string]any{"text": "创作", "target": target}, &failure)
		if !r.IsError || failure.Code != "invalid_argument" {
			t.Fatal(failure)
		}
	}
}
