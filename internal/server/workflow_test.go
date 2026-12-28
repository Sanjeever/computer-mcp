package server

import (
	"context"
	"errors"
	"testing"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestRunFollowsNewDialog(t *testing.T) {
	_, f := setup()
	b := &batchTestDesktop{fakeDesktop: f}
	b.afterInput = func(ctx context.Context, n int) error {
		if n == 1 {
			f.windows[0].Active = false
			f.windows[0].BlockedBy = "dialog"
			f.windows = append(f.windows, desktop.Window{ID: "dialog", OwnerID: "w1", PID: 10, Active: true, Bounds: f.windows[0].Bounds})
			f.nodes[0].Name = "Export"
		}
		return nil
	}
	cs, _ := connectBatchTest(t, b)
	var out batchResult
	r := batchTestCall(t, cs, "computer_run", map[string]any{"window_id": "w1", "steps": []any{
		map[string]any{"action": "key", "keys": []string{"ctrl", "s"}},
		map[string]any{"action": "wait", "until": "dialog"},
		map[string]any{"action": "wait", "until": "enabled", "target": map[string]any{"name": "Export"}},
		map[string]any{"action": "screenshot"},
		map[string]any{"action": "click", "target": map[string]any{"name": "Export"}},
	}, "observe_after": map[string]any{"screenshot": true}}, &out)
	if r.IsError || len(r.Content) != 3 || len(out.Steps) != 5 || out.Observation.Window.ID != "dialog" || f.inputs != 2 || f.inputOp != "click" {
		t.Fatalf("%+v %+v", r, out)
	}
	if _, ok := r.Content[1].(*mcp.ImageContent); !ok || out.Steps[3].ImageWidth != 500 || out.Steps[4].WindowID != "dialog" {
		t.Fatal(out)
	}
}

func TestRunStopsAndPreservesReceipts(t *testing.T) {
	s, b := setup()
	key := Step{Action: "key", Keys: []string{"enter"}}
	a := RunArgs{Steps: []Step{key, {Action: "wait", Until: "absent", Target: Target{Name: "Other"}, Timeout: 15}, key}}
	b.truncation = desktop.TruncatedNodeLimit
	r := run(t.Context(), s, a)
	requireCode(t, r, "condition_timeout")
	result := r.value.(batchResult)
	if *result.StoppedAt != 1 || result.Steps[0].Delivery != "delivered_unverified" || result.Steps[2].Status != "not_run" || b.inputs != 1 {
		t.Fatal(result)
	}
	a.Steps[1] = Step{Action: "drag"}
	requireCode(t, run(t.Context(), s, a), "invalid_argument")
	if b.inputs != 1 {
		t.Fatal("malformed later step dispatched earlier input")
	}
	b.inputErr = errors.New("partial")
	a.Steps[1] = key
	r = run(t.Context(), s, a)
	if r.err == nil || r.value.(batchResult).Steps[0].Delivery != "unknown" || b.inputs != 2 {
		t.Fatal(r)
	}
}

func TestRepeatChecksBeforeAndAfterEachPass(t *testing.T) {
	_, f := setup()
	b := &batchTestDesktop{fakeDesktop: f, afterInput: func(_ context.Context, n int) error {
		if n == 2 {
			f.nodes[0].Name = "Advanced"
		}
		return nil
	}}
	cs, _ := connectBatchTest(t, b)
	filter := map[string]any{"name": "Advanced"}
	args := map[string]any{
		"repeat":        map[string]any{"max": 2, "until": filter},
		"steps":         []any{map[string]any{"action": "scroll", "point": map[string]any{"x": 100, "y": 100}, "delta_y": -3}},
		"observe_after": map[string]any{},
	}
	for _, count := range []int{2, 0} {
		var out batchResult
		r := batchTestCall(t, cs, "computer_run", args, &out)
		if r.IsError || len(out.Steps) != count || out.Observation == nil || f.inputs != 2 {
			t.Fatalf("%+v %+v", r, out)
		}
	}
	filter["name"] = "Missing"
	var out batchResult
	r := batchTestCall(t, cs, "computer_run", args, &out)
	if !r.IsError || out.Failure == nil || out.Failure.Code != "repeat_limit" || len(out.Steps) != 2 || out.Steps[1].Status != "completed" || f.inputs != 4 {
		t.Fatal(out)
	}
}
