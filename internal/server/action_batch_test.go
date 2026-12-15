package server

import (
	"context"
	"testing"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type formDesktop struct {
	*actionDesktop
	change bool
}

func (b *formDesktop) PerformAction(ctx context.Context, id, op, value string) error {
	if id == "submit" && op == "invoke" {
		b.dispatches++
		return nil
	}
	err := b.actionDesktop.PerformAction(ctx, id, op, value)
	if b.change {
		b.nodes[1].Name = "Changed"
	}
	return err
}

func TestBatchForm(t *testing.T) {
	for _, change := range []bool{false, true} {
		_, b, _ := setupAction(t, "set_value")
		b.nodes = append(b.nodes, desktop.Element{ID: "submit", Enabled: true, Name: "Submit", AvailableActions: []string{"invoke"}})
		cs, _ := connectBatchTest(t, &formDesktop{b, change})
		var snap Snapshot
		batchTestCall(t, cs, "computer_observe", map[string]any{"window_id": "w1"}, &snap)
		write := map[string]any{"op": "set_value", "element_id": "0", "value": "new"}
		submit := map[string]any{"op": "invoke", "element_id": "submit"}
		args := map[string]any{"snapshot_id": snap.ID, "observe_after": map[string]any{}}
		for _, steps := range [][]any{{submit, map[string]any{"op": "wait_text", "element_id": "0"}}, {write, map[string]any{"op": "select", "element_id": "submit"}}, {write, batchTestStroke(0)}} {
			args["steps"] = steps
			var failure toolFailure
			if r := batchTestCall(t, cs, "computer_batch", args, &failure); !r.IsError || b.dispatches != 0 {
				t.Fatal("batch not validated before dispatch")
			}
		}
		args["steps"] = []any{write, submit}
		var result batchResult
		r := batchTestCall(t, cs, "computer_batch", args, &result)
		if len(result.Steps) != 2 || result.Steps[0].Delivery != "delivered_verified" || b.inputs != 0 {
			t.Fatalf("unexpected steps %+v", result)
		}
		if change {
			if !r.IsError || result.StoppedAt == nil || *result.StoppedAt != 1 || result.Steps[1].Delivery != "not_delivered" || b.dispatches != 1 {
				t.Fatalf("retargeted form %+v", result)
			}
		} else if r.IsError || result.Observation == nil || result.Observation.Window.ID != "w1" || result.Steps[1].Delivery != "delivered_unverified" || b.dispatches != 2 {
			t.Fatalf("form %+v", result)
		}
		var failure toolFailure
		if r := batchTestCall(t, cs, "computer_batch", args, &failure); !r.IsError || failure.Code != "stale_snapshot" {
			t.Fatal("batch replayed")
		}
	}
}

func (b *formDesktop) ReadText(_ context.Context, _ desktop.Window, e desktop.Element, _ int) (string, string, error) {
	return b.nodes[0].Value, "value", nil
}

func TestBatchCommandsAndRead(t *testing.T) {
	s, b, _ := setupAction(t, "set_value")
	s.backend = &formDesktop{actionDesktop: b}
	b.nodes = append(b.nodes, desktop.Element{ID: "submit", Enabled: true, Name: "Next", AvailableActions: []string{"invoke"}})
	observe(t.Context(), s, ObserveArgs{WindowID: "w1"})
	args := BatchArgs{SnapshotID: s.snapshot.ID}
	for range 30 {
		args.Steps = append(args.Steps, batchStepArgs{Op: "invoke", ElementID: "submit"})
	}
	args.Steps = append(args.Steps, batchStepArgs{Op: "wait_text", ElementID: "0", Text: "ol"}, batchStepArgs{Op: "read", ElementID: "0"})
	requireCode(t, batch(t.Context(), s, BatchArgs{SnapshotID: args.SnapshotID, Steps: append(args.Steps, args.Steps[0])}), "invalid_argument")
	r := batch(t.Context(), s, args)
	if r.err != nil || b.dispatches != 30 || r.value.(batchResult).Steps[31].Read.Text != "old" || s.snapshot != nil {
		t.Fatalf("commands: %+v", r)
	}
	observe(t.Context(), s, ObserveArgs{WindowID: "w1"})
	r = batch(t.Context(), s, BatchArgs{SnapshotID: s.snapshot.ID, Steps: []batchStepArgs{{Op: "wait_text", ElementID: "0", Text: "missing", Timeout: 1}, args.Steps[0]}})
	requireCode(t, r, "timeout")
	if b.dispatches != 30 || r.value.(batchResult).Steps[1].Status != "not_run" {
		t.Fatal("continued after timeout")
	}
}

func TestBatchFormInterrupted(t *testing.T) {
	j := new(job)
	s := state{batchProgress: &j.batchProgress}
	p := batchProgress{completed: 1, actions: []batchStepResult{{Status: "completed", Delivery: "delivered_verified"}, {Delivery: "unknown"}}}
	s.reportBatchProgress(p)
	p.actions[1].Delivery = "delivered_verified"
	interrupted := j.interrupted(context.Canceled)
	got := interrupted.value.(batchResult)
	if *got.StoppedAt != 1 || got.Steps[0].Delivery != "delivered_verified" || got.Steps[1].Delivery != "unknown" {
		t.Fatal("lost uncertainty")
	}
}

func TestBatchInputModes(t *testing.T) {
	s, b := setup()
	observe(t.Context(), s, ObserveArgs{WindowID: "w1", Screenshot: true})
	p := desktop.Point{X: 25, Y: 10}
	a := BatchArgs{SnapshotID: s.snapshot.ID, Steps: []batchStepArgs{
		{Op: "click", Mode: "auto", Point: &p},
		{Op: "type", Mode: "foreground", Text: "hello"},
		{Op: "key", Mode: "foreground", Keys: []string{"ctrl", "ctrl"}},
	}}
	requireCode(t, batch(t.Context(), s, a), "invalid_argument")
	if b.inputs != 0 {
		t.Fatal("malformed last step allowed dispatch")
	}
	a.Steps[2].Keys[1] = "s"
	r := batch(t.Context(), s, a)
	if r.err != nil || b.inputs != 3 || b.inputOp != "key" || len(b.pointChecks) != 1 || r.value.(batchResult).Steps[2].Delivery != "delivered_unverified" {
		t.Fatal(r, b)
	}
	b.windows[0].Active = false
	m := &messageDesktop{fakeDesktop: b}
	s.backend = m
	observe(t.Context(), s, ObserveArgs{WindowID: "w1", Screenshot: true})
	a.SnapshotID = s.snapshot.ID
	r = batch(t.Context(), s, a)
	requireCode(t, r, "not_active")
	got := r.value.(batchResult)
	if m.dispatched != 1 || b.inputs != 3 || got.Steps[0].Mode != "background" || *got.StoppedAt != 1 || got.Steps[2].Status != "not_run" {
		t.Fatal(got)
	}
	b.windows[0].ClassName = "Chrome_WidgetWin_1"
	observe(t.Context(), s, ObserveArgs{WindowID: "w1", Screenshot: true})
	a.SnapshotID = s.snapshot.ID
	r = batch(t.Context(), s, a)
	requireCode(t, r, "not_active")
	if m.dispatched != 1 || b.inputs != 3 || r.value.(batchResult).Steps[0].Mode != "foreground" {
		t.Fatal("unexpected fallback")
	}
}

func TestBatchWaitForControl(t *testing.T) {
	s, b, a := setupAction(t, "invoke")
	args := BatchArgs{SnapshotID: a.SnapshotID, Steps: []batchStepArgs{{Op: "invoke", ElementID: "0"}}, ObserveAfter: &batchObservation{WaitFor: &batchWait{}}}
	requireCode(t, batch(t.Context(), s, args), "invalid_argument")
	args.ObserveAfter.WaitFor.Text = "Done"
	r := batch(t.Context(), s, args)
	if r.err != nil || b.dispatches != 1 || r.value.(batchResult).Observation.Scope.Text != "Done" {
		t.Fatal(r)
	}
}
