package server

import (
	"errors"
	"testing"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

func TestActUsesLiveNumberOverMCP(t *testing.T) {
	_, b, a := setupAction(t, "set_value")
	cs, _ := connectBatchTest(t, b)
	var hits searchResult
	r := batchTestCall(t, cs, "computer_find", map[string]any{"window_id": "w1", "target": map[string]any{"name": "Save"}}, &hits)
	if r.IsError || len(hits.Matches) != 1 {
		t.Fatal(r.Content)
	}
	for _, value := range []string{*a.Value, "changed"} {
		var result batchResult
		r = batchTestCall(t, cs, "computer_act", map[string]any{"action": "fill", "target": map[string]any{"ref": hits.Matches[0].Ref}, "value": value, "observe_after": map[string]any{}}, &result)
		if r.IsError || result.Observation == nil || result.Observation.Elements[0].Value != value || result.Steps[0].Mode != "semantic" || result.Steps[0].Delivery != "delivered_verified" {
			t.Fatalf("%+v", result)
		}
	}
	if b.dispatches != 2 || b.inputs != 0 || b.windows[0].Active {
		t.Fatal("unexpected dispatch or activation")
	}
}

func TestActSelectsOneRoute(t *testing.T) {
	s, b, _ := setupAction(t, "invoke")
	a := ActArgs{Step: Step{WindowSelector: WindowSelector{WindowID: "w1"}, Action: "click", Target: Target{Name: "Save"}}}
	b.nodes = append(b.nodes, b.nodes[0])
	requireCode(t, act(t.Context(), s, a), "ambiguous_target")
	b.nodes = b.nodes[:1]
	b.dispatchErr = errors.New("uncertain")
	r := act(t.Context(), s, a)
	if r.err == nil || b.inputs != 0 || b.dispatches != 1 || r.value.(batchResult).Steps[0].Delivery != "unknown" {
		t.Fatal(r)
	}
}

func TestActPointsAndDrag(t *testing.T) {
	s, b := setup()
	a := ActArgs{Step: Step{Action: "click", Point: &desktop.Point{X: 0.5, Y: 0.5}, Space: "normalized"}}
	if r := act(t.Context(), s, a); r.err != nil || b.input.Point != (desktop.Point{X: 400, Y: 350}) {
		t.Fatal(r, b.input)
	}
	a.Point.X = 1
	requireCode(t, act(t.Context(), s, a), "invalid_argument")
	a.Step = Step{Action: "drag", Path: []desktop.Point{{X: 10, Y: 5}, {X: 20, Y: 5}}}
	if r := act(t.Context(), s, a); r.err != nil || b.input.Path[0].X != -90 || b.input.Duration != 500 {
		t.Fatal(r, b.input)
	}
	b.windows[0].Active = false
	mb := &messageDesktop{fakeDesktop: b}
	s.backend = mb
	a.WindowID = "w1"
	a.Mode = "background"
	if r := act(t.Context(), s, a); r.err != nil || mb.dispatched != 1 || b.inputs != 2 {
		t.Fatal(r)
	}
}
