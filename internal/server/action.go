package server

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type ActionArgs struct {
	SnapshotID   string             `json:"snapshot_id"`
	ElementID    string             `json:"element_id"`
	Action       string             `json:"action"`
	Value        *string            `json:"value,omitempty"`
	ObserveAfter *ActionObservation `json:"observe_after,omitempty"`
}

type ActionObservation struct {
	Screenshot bool `json:"screenshot,omitempty"`
}

type actionResult struct {
	WindowID         string       `json:"window_id,omitempty"`
	Delivery         string       `json:"delivery"`
	AlreadySatisfied bool         `json:"already_satisfied,omitempty"`
	Observation      *Snapshot    `json:"observation,omitempty"`
	ObservationError *toolFailure `json:"observation_error,omitempty"`
	observing        bool
	observationErr   error
}

func (s *state) publishAction(result actionResult) {
	if s.actionProgress != nil {
		s.actionProgress.Store(&result)
	}
}

func (a ActionArgs) satisfied(e desktop.Element) bool {
	switch a.Action {
	case "focus":
		return e.Focused
	case "set_range":
		got, err := strconv.ParseFloat(e.Value, 64)
		want, _ := strconv.ParseFloat(*a.Value, 64)
		return err == nil && got == want && slices.Contains(e.AvailableActions, a.Action)
	case "set_value", "legacy_set_value":
		// An absent value must never verify a request to clear the field.
		return slices.Contains(e.AvailableActions, a.Action) && e.Value == *a.Value
	case "check", "uncheck":
		return e.Checked != nil && *e.Checked == (a.Action == "check")
	case "select", "legacy_select":
		if a.Value != nil {
			return (e.ControlType == "list" || e.ControlType == "combo_box") && slices.Contains(e.AvailableActions, "select") && strings.EqualFold(e.Value, *a.Value)
		}
		return e.Selected != nil && *e.Selected
	case "expand", "collapse":
		return e.Expanded != nil && *e.Expanded == (a.Action == "expand")
	}
	return false
}

func (a ActionArgs) validate() error {
	if a.ElementID == "" || a.SnapshotID == "" {
		return desktop.Fail("invalid_argument", "snapshot_id and element_id required")
	}
	return validateControlAction(a.Action, a.Value)
}

func validateControlAction(op string, value *string) error {
	a := ActionArgs{Action: op, Value: value}
	switch a.Action {
	case "set_range":
		if a.Value == nil || len(*a.Value) > 64 {
			return desktop.Fail("invalid_argument", "numeric value required")
		}
		v, err := strconv.ParseFloat(*a.Value, 64)
		if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
			return desktop.Fail("invalid_argument", "finite numeric value required")
		}
	case "set_value", "legacy_set_value", "select":
		if a.Action == "select" && a.Value == nil {
			return nil
		}
		if a.Action == "select" && *a.Value == "" {
			return desktop.Fail("invalid_argument", "empty option")
		}
		if a.Value == nil || strings.ContainsRune(*a.Value, 0) {
			return desktop.Fail("invalid_argument", "value without NUL required")
		}
		units := 0
		for _, r := range *a.Value {
			units += utf16.RuneLen(r)
			if units > 1024 {
				return desktop.Fail("invalid_argument", "value exceeds 1024 UTF-16 units")
			}
		}
	case "invoke", "legacy_invoke", "check", "uncheck", "expand", "collapse", "focus", "scroll_into_view", "legacy_select":
		if a.Value != nil {
			return desktop.Fail("invalid_argument", "unexpected value for "+a.Action)
		}
	default:
		return desktop.Fail("invalid_argument", "unknown accessibility action")
	}
	return nil
}

func action(ctx context.Context, s *state, a ActionArgs) response {
	if err := a.validate(); err != nil {
		return response{err: err}
	}
	snap, err := s.latestSnapshot(a.SnapshotID)
	if err != nil {
		return response{err: err}
	}
	return runAction(ctx, s, a, snap, s.publishAction)
}

func (a ActionArgs) target(snap *Snapshot) (desktop.Element, error) {
	if err := snap.checkExpiry(); err != nil {
		return desktop.Element{}, err
	}
	if snap.Window == nil || snap.Window.Menu || snap.ScreenshotOnly {
		return desktop.Element{}, desktop.Fail("invalid_argument", "computer_action requires a window accessibility snapshot")
	}
	i := slices.IndexFunc(snap.Elements, func(e desktop.Element) bool { return e.ID == a.ElementID })
	if i < 0 {
		return desktop.Element{}, desktop.Fail("stale_snapshot", a.ElementID)
	}
	old := snap.Elements[i]
	if a.Action == "select" && (a.Value != nil) != (old.ControlType == "combo_box" || old.ControlType == "list") {
		return desktop.Element{}, desktop.Fail("invalid_argument", "select requires value on combo_box or list only")
	}
	if !old.Enabled || old.Password || !slices.Contains(old.AvailableActions, a.Action) {
		return desktop.Element{}, desktop.Fail("action_unavailable", a.Action)
	}
	return old, nil
}

func runAction(ctx context.Context, s *state, a ActionArgs, snap *Snapshot, publish func(actionResult)) response {
	old, err := a.target(snap)
	if err != nil {
		return response{err: err}
	}
	b, ok := s.backend.(desktop.ActionBackend)
	if !ok {
		return response{err: desktop.Fail("action_unavailable", a.Action)}
	}
	desktop.ReportStage(ctx, "window_list")
	w, err := findWindow(s.backend, snap.Window.ID, false)
	if err != nil {
		return response{err: err}
	}
	if w.PID != snap.Window.PID || w.OwnerID != snap.Window.OwnerID || w.Bounds != snap.Window.Bounds {
		return response{err: desktop.Fail("stale_snapshot", "window changed")}
	}
	if w.BlockedBy != "" {
		return response{err: desktop.Fail("window_blocked", w.BlockedBy)}
	}
	desktop.ReportStage(ctx, "action_resolve")
	now, err := b.ResolveAction(ctx, w, old.ID)
	if err != nil {
		return response{err: err}
	}
	if now.ID != old.ID || now.Role != old.Role || now.ControlType != old.ControlType || old.AutomationID != "" && now.AutomationID != old.AutomationID || clip(now.Name, 512) != old.Name || now.Bounds != old.Bounds ||
		now.Password || !now.Enabled || !slices.Contains(now.AvailableActions, a.Action) {
		return response{err: desktop.Fail("stale_snapshot", old.ID)}
	}
	if err := snap.checkExpiry(); err != nil {
		return response{err: err}
	}
	if err := ctx.Err(); err != nil {
		return response{err: err}
	}
	result := actionResult{Delivery: "not_delivered", AlreadySatisfied: a.satisfied(now)}
	if !result.AlreadySatisfied {
		// Do not overwrite edits made since observation or toggle an unknown state.
		if a.satisfied(old) || a.Value != nil && old.Value != now.Value ||
			(a.Action == "check" || a.Action == "uncheck") && (old.Checked == nil || now.Checked == nil || *old.Checked != *now.Checked) {
			return response{err: desktop.Fail("stale_snapshot", old.ID)}
		}
		// Publish before the final cancellation check so a timeout cannot report
		// not_delivered while the worker is about to enter a native mutation.
		result.Delivery = "unknown"
		publish(result)
		if err := ctx.Err(); err != nil {
			return response{err: err}
		}
		s.snapshot = nil
		desktop.ReportStage(ctx, "action_dispatch")
		var value string
		if a.Value != nil {
			value = *a.Value
		}
		if err := b.PerformAction(ctx, old.ID, a.Action, value); err != nil {
			return response{value: result, err: err}
		}
		result.Delivery = "delivered_unverified"
		publish(result)
		if a.Action != "invoke" && a.Action != "legacy_invoke" && a.Action != "scroll_into_view" {
			desktop.ReportStage(ctx, "action_verify")
			if err := a.verify(ctx, b, w, old); err != nil {
				return response{value: result, err: err}
			}
			result.Delivery = "delivered_verified"
		}
	}
	if a.ObserveAfter == nil {
		return response{value: result}
	}
	// Follow the original window, never the user's foreground window.
	result.observing = true
	publish(result)
	next := observe(ctx, s, ObserveArgs{WindowID: w.ID, Screenshot: a.ObserveAfter.Screenshot})
	if next.err != nil {
		result.observationErr = next.err
	} else {
		result.Observation = next.value.(*Snapshot)
	}
	return response{value: result, image: next.image}
}

func (a ActionArgs) verify(ctx context.Context, b desktop.ActionBackend, w desktop.Window, old desktop.Element) error {
	// Some providers update asynchronously. Only the read is repeated.
	until := time.Now().Add(250 * time.Millisecond)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		now, err := b.ResolveAction(ctx, w, old.ID)
		if err != nil {
			return err
		}
		if now.ID != old.ID || now.Role != old.Role || now.ControlType != old.ControlType || now.Password {
			return desktop.Fail("stale_snapshot", old.ID)
		}
		if a.satisfied(now) {
			return nil
		}
		if !time.Now().Before(until) {
			return desktop.Fail("action_unverified", a.Action)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}
