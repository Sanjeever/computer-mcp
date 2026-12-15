package server

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type actionDesktop struct {
	*fakeDesktop
	dispatches               int
	dispatchErr              error
	ignore                   bool
	blockDispatch, blockRead chan struct{}
}

func (b *actionDesktop) ResolveAction(_ context.Context, w desktop.Window, id string) (desktop.Element, error) {
	if w.ID != "w1" {
		return desktop.Element{}, desktop.Fail("stale_snapshot", id)
	}
	if b.dispatches > 0 && b.blockRead != nil {
		<-b.blockRead
	}
	return b.Resolve(id)
}

func (b *actionDesktop) PerformAction(_ context.Context, id, op, value string) error {
	b.dispatches++
	if b.blockDispatch != nil {
		<-b.blockDispatch
	}
	if b.dispatchErr != nil || b.ignore {
		return b.dispatchErr
	}
	if id != "0" {
		return errors.New("wrong target")
	}
	switch op {
	case "check", "uncheck":
		next := !*b.nodes[0].Checked
		b.nodes[0].Checked = &next
	case "focus":
		b.nodes[0].Focused = true
	case "scroll_into_view":
		b.nodes[0].Offscreen = false
	case "set_value", "set_range", "legacy_set_value":
		b.nodes[0].Value = value
	case "select", "legacy_select":
		if value != "" {
			b.nodes[0].Value = value
			return nil
		}
		selected := true
		b.nodes[0].Selected = &selected
	case "expand", "collapse":
		expanded := op == "expand"
		b.nodes[0].Expanded = &expanded
	case "invoke", "legacy_invoke":
		b.nodes[0].Name = "Done"
	default:
		return errors.New("unexpected action")
	}
	return nil
}

func setupAction(t *testing.T, op string) (*state, *actionDesktop, ActionArgs) {
	t.Helper()
	s, fake := setup()
	b := &actionDesktop{fakeDesktop: fake}
	s.backend = b
	b.windows[0].Active = false
	b.windows = append(b.windows, desktop.Window{ID: "cover", Active: true})
	n := &b.nodes[0]
	n.AvailableActions = []string{op}
	a := ActionArgs{ElementID: n.ID, Action: op}
	switch op {
	case "select":
		selected := false
		n.Selected = &selected
	case "expand", "collapse":
		expanded := op == "collapse"
		n.Expanded = &expanded
	case "check", "uncheck":
		checked := op == "uncheck"
		n.Checked = &checked
	case "set_value":
		value := "你好 🌏"
		a.Value = &value
		n.Value = "old"
	}
	if r := observe(t.Context(), s, ObserveArgs{WindowID: "w1"}); r.err != nil {
		t.Fatal(r.err)
	}
	a.SnapshotID = s.snapshot.ID
	return s, b, a
}

func TestExtendedActions(t *testing.T) {
	for _, op := range []string{"focus", "scroll_into_view", "legacy_select", "legacy_set_value", "set_range"} {
		s, b, a := setupAction(t, op)
		if op == "set_range" || op == "legacy_set_value" {
			v := "23.5"
			a.Value = &v
		}
		want := "delivered_verified"
		if op == "scroll_into_view" {
			want = "delivered_unverified"
		}
		r := action(t.Context(), s, a)
		if r.err != nil || r.value.(actionResult).Delivery != want || b.dispatches != 1 {
			t.Fatalf("%s: %+v", op, r)
		}
	}
	for _, value := range []string{"NaN", "Infinity", "", "123abc"} {
		s, b, a := setupAction(t, "set_range")
		a.Value = &value
		requireCode(t, action(t.Context(), s, a), "invalid_argument")
		if b.dispatches != 0 {
			t.Fatal("sent invalid range")
		}
	}
}

func TestSelectionChangedAfterObservation(t *testing.T) {
	s, b, a := setupAction(t, "select")
	selected := true
	s.snapshot.Elements[0].Selected = &selected
	requireCode(t, action(t.Context(), s, a), "stale_snapshot")
	if b.dispatches != 0 {
		t.Fatal("overwrote a new selection")
	}
}

func TestSelectList(t *testing.T) {
	s, b, a := setupAction(t, "select")
	b.nodes[0].ControlType = "list"
	s.snapshot.Elements[0].ControlType = "list"
	requireCode(t, action(t.Context(), s, a), "invalid_argument")
	option := "Canada"
	a.Value = &option
	r := action(t.Context(), s, a)
	if r.err != nil || r.value.(actionResult).Delivery != "delivered_verified" || b.nodes[0].Value != option {
		t.Fatal(r)
	}
}

func TestSelectCombo(t *testing.T) {
	s, b, a := setupAction(t, "select")
	b.nodes[0].ControlType = "combo_box"
	b.nodes[0].Selected = nil
	s.snapshot.Elements[0] = b.nodes[0]
	requireCode(t, action(t.Context(), s, a), "invalid_argument")
	value := "China"
	a.Value = &value
	b.nodes[0].Value = "changed"
	requireCode(t, action(t.Context(), s, a), "stale_snapshot")
	b.nodes[0].Value = ""
	r := action(t.Context(), s, a)
	if r.err != nil || r.value.(actionResult).Delivery != "delivered_verified" || b.nodes[0].Value != value || b.dispatches != 1 {
		t.Fatal(r)
	}
}

func TestActionProtocol(t *testing.T) {
	_, b, _ := setupAction(t, "set_value")
	cs, _ := connectBatchTest(t, b)
	var snap Snapshot
	r := batchTestCall(t, cs, "computer_observe", map[string]any{"window_id": "w1"}, &snap)
	if r.IsError || len(snap.Elements) != 1 || len(snap.Elements[0].AvailableActions) != 1 || snap.Elements[0].AvailableActions[0] != "set_value" {
		t.Fatal("missing action in MCP observation")
	}
	args := map[string]any{"snapshot_id": snap.ID, "element_id": "0", "action": "set_value", "value": "", "observe_after": map[string]any{"screenshot": true}}
	var result actionResult
	r = batchTestCall(t, cs, "computer_action", args, &result)
	if r.IsError || len(r.Content) != 2 || result.Delivery != "delivered_verified" || result.Observation == nil ||
		result.Observation.Window.ID != "w1" || result.Observation.Elements[0].Value != "" {
		t.Fatalf("clear result: %+v", result)
	}
	var failure toolFailure
	r = batchTestCall(t, cs, "computer_action", args, &failure)
	if !r.IsError || failure.Code != "stale_snapshot" || failure.Delivery != "not_delivered" {
		t.Fatalf("stale result: %+v", failure)
	}
	args["snapshot_id"], args["value"] = result.Observation.ID, "replacement"
	b.dispatchErr = errors.New("native diagnostic")
	r = batchTestCall(t, cs, "computer_action", args, &failure)
	if !r.IsError || failure.Delivery != "unknown" || failure.Detail != "native diagnostic" {
		t.Fatalf("native result: %+v", failure)
	}
}

type deniedActionCapture struct{ *actionDesktop }

func (deniedActionCapture) CaptureWindow(context.Context, desktop.Window, desktop.Rect, int) (desktop.Capture, error) {
	return desktop.Capture{}, desktop.Fail("permission_denied", "Screen Recording")
}

func TestActionFollowUpFailureKeepsReceipt(t *testing.T) {
	_, b, _ := setupAction(t, "check")
	cs, _ := connectBatchTest(t, deniedActionCapture{b})
	var snap Snapshot
	batchTestCall(t, cs, "computer_observe", map[string]any{"window_id": "w1"}, &snap)
	// The write is already verified when the requested window capture fails.
	args := map[string]any{"snapshot_id": snap.ID, "element_id": "0", "action": "check", "observe_after": map[string]any{"screenshot": true}}
	var result actionResult
	r := batchTestCall(t, cs, "computer_action", args, &result)
	if r.IsError || result.Delivery != "delivered_verified" || result.Observation != nil ||
		result.ObservationError == nil || result.ObservationError.Code != "permission_denied" || b.dispatches != 1 {
		t.Fatalf("lost receipt: %+v", result)
	}
}

func TestBackgroundActions(t *testing.T) {
	for _, op := range []string{"invoke", "check", "uncheck", "set_value", "select", "expand", "collapse", "legacy_invoke"} {
		t.Run(op, func(t *testing.T) {
			s, b, a := setupAction(t, op)
			a.ObserveAfter = &ActionObservation{}
			r := action(t.Context(), s, a)
			if r.err != nil {
				t.Fatal(r.err)
			}
			got := r.value.(actionResult)
			want := "delivered_verified"
			if op == "invoke" || op == "legacy_invoke" {
				want = "delivered_unverified"
			}
			if got.Delivery != want || got.Observation == nil || got.Observation.Window.ID != "w1" ||
				got.Observation.ID == a.SnapshotID || got.Observation.Window.Active || b.dispatches != 1 || b.inputs != 0 || len(b.pointChecks) != 0 {
				t.Fatalf("unexpected result: %+v", got)
			}
			requireCode(t, action(t.Context(), s, a), "stale_snapshot")
			if op != "invoke" && op != "legacy_invoke" {
				a.SnapshotID, a.ObserveAfter = s.snapshot.ID, nil
				r = action(t.Context(), s, a)
				if r.err != nil || !r.value.(actionResult).AlreadySatisfied || b.dispatches != 1 || s.snapshot == nil {
					t.Fatalf("repeated %s: %+v", op, r)
				}
			}
		})
	}
}

func TestActionPreconditions(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		change     func(*state, *actionDesktop, *ActionArgs)
	}{
		{"value missing", "invalid_argument", func(_ *state, _ *actionDesktop, a *ActionArgs) { a.Value = nil }},
		{"extra value", "invalid_argument", func(_ *state, _ *actionDesktop, a *ActionArgs) { a.Action = "invoke" }},
		{"bad value", "invalid_argument", func(_ *state, _ *actionDesktop, a *ActionArgs) { *a.Value = "x\x00y" }},
		{"expired", "stale_snapshot", func(s *state, _ *actionDesktop, _ *ActionArgs) { s.snapshot.ExpiresAt = time.Time{} }},
		{"missing element", "stale_snapshot", func(_ *state, _ *actionDesktop, a *ActionArgs) { a.ElementID = "missing" }},
		{"password", "action_unavailable", func(s *state, _ *actionDesktop, _ *ActionArgs) { s.snapshot.Elements[0].Password = true }},
		{"not advertised", "action_unavailable", func(s *state, _ *actionDesktop, _ *ActionArgs) { s.snapshot.Elements[0].AvailableActions = nil }},
		{"blocked", "window_blocked", func(_ *state, b *actionDesktop, _ *ActionArgs) { b.windows[0].BlockedBy = "modal" }},
		{"different process", "stale_snapshot", func(_ *state, b *actionDesktop, _ *ActionArgs) { b.windows[0].PID++ }},
		{"edited", "stale_snapshot", func(_ *state, b *actionDesktop, _ *ActionArgs) { b.nodes[0].Value = "external change" }},
		{"renamed", "stale_snapshot", func(_ *state, b *actionDesktop, _ *ActionArgs) { b.nodes[0].Name = "new" }},
		{"disabled", "stale_snapshot", func(_ *state, b *actionDesktop, _ *ActionArgs) { b.nodes[0].Enabled = false }},
		{"lost capability", "stale_snapshot", func(_ *state, b *actionDesktop, _ *ActionArgs) { b.nodes[0].AvailableActions = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, b, a := setupAction(t, "set_value")
			tc.change(s, b, &a)
			requireCode(t, action(t.Context(), s, a), tc.code)
			if b.dispatches != 0 || b.inputs != 0 || s.snapshot == nil {
				t.Fatal("validation dispatched input or consumed snapshot")
			}
		})
	}
}

func TestActionFailureNeverRetries(t *testing.T) {
	for _, ignored := range []bool{false, true} {
		s, b, a := setupAction(t, "check")
		want, code := "unknown", "native_error"
		if ignored {
			b.ignore = true
			want, code = "delivered_unverified", "action_unverified"
		} else {
			b.dispatchErr = errors.New("native failure")
		}
		r := action(t.Context(), s, a)
		requireCode(t, r, code)
		if r.value.(actionResult).Delivery != want || b.dispatches != 1 || b.inputs != 0 || s.snapshot != nil {
			t.Fatalf("uncertain action: %+v", r)
		}
	}
}

func TestInterruptedActionReceipts(t *testing.T) {
	for _, stage := range []string{"action_dispatch", "action_verify"} {
		t.Run(stage, func(t *testing.T) {
			initial, b, a := setupAction(t, "set_value")
			release := make(chan struct{})
			want := "unknown"
			if stage == "action_dispatch" {
				b.blockDispatch = release
			} else {
				b.blockRead = release
				want = "delivered_unverified"
			}
			e := newEngine(t.Context(), func() (desktop.Backend, error) { return b, nil })
			defer e.Close()
			defer close(release)
			ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
			defer cancel()
			r := e.call(ctx, "computer_action", func(ctx context.Context, s *state) response {
				s.snapshot = initial.snapshot
				return action(ctx, s, a)
			})
			requireCode(t, r, "timeout")
			if r.timing == nil || r.timing.Stage != stage || r.value.(actionResult).Delivery != want {
				t.Fatalf("missing %s receipt: %+v", stage, r)
			}
		})
	}
}
