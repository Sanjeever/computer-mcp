package server

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type RunArgs struct {
	WindowSelector
	// Steps execute in order under the desktop lock.
	Steps []Step `json:"steps"`
	// Recheck a live target before each pass and after the final pass.
	Repeat *Repeat `json:"repeat,omitempty"`
	// Optional observation after successful completion.
	ObserveAfter *ActionObservation `json:"observe_after,omitempty"`
}

type Repeat struct {
	// Upper bound on complete passes.
	Max int `json:"max"`
	// Stop when a matching control is in the original window's viewport.
	Until Target `json:"until"`
}

func run(ctx context.Context, s *state, a RunArgs) response {
	if len(a.Steps) == 0 || len(a.Steps) > maxControlSteps {
		return invalid("steps: 1..32")
	}
	if a.WindowID != "" && (a.ByApp != "" || a.ByTitle != "") {
		return invalid("use window_id or window filters")
	}
	images := 0
	for i, step := range a.Steps {
		if err := step.validate(); err != nil {
			return invalid(fmt.Sprintf("steps[%d]: %v", i, err))
		}
		if step.Action == "screenshot" {
			images++
		}
	}
	passes := 1
	if a.Repeat != nil {
		passes = a.Repeat.Max
		if passes < 1 || passes > maxControlSteps/len(a.Steps) || a.Repeat.Until == (Target{}) || a.Repeat.Until.Ref != 0 {
			return invalid("repeat requires live filters and at most 32 total steps")
		}
		if err := a.Repeat.Until.validate(); err != nil {
			return response{err: err}
		}
	}
	if images*passes > 3 {
		return invalid("at most three screenshot steps")
	}
	return a.execute(ctx, s)
}

func (a RunArgs) reached(ctx context.Context, s *state, windowID string) (bool, error) {
	result, err := search(ctx, s, FindArgs{WindowSelector: WindowSelector{WindowID: windowID}, Target: a.Repeat.Until})
	if err != nil {
		return false, err
	}
	for _, e := range result.Matches {
		if !e.Offscreen && e.Bounds.Valid() && e.Bounds.Intersects(result.Window.Bounds) {
			return true, nil
		}
	}
	if result.Truncated {
		return false, desktop.Fail("incomplete_search", "repeat.until")
	}
	return false, nil
}

func (a Step) validateWait() error {
	has := a.Target != (Target{})
	if a.Timeout < 0 || a.Timeout > 10000 {
		return desktop.Fail("invalid_argument", "timeout_ms: 1..10000")
	}
	switch a.Until {
	case "present", "absent", "enabled", "focused":
		if has && a.Target.Ref == 0 {
			return nil
		}
		return desktop.Fail("invalid_argument", "control waits require live filters, not a ref")
	case "window", "closed", "dialog", "stable", "changed":
		if !has {
			return nil
		}
	}
	return desktop.Fail("invalid_argument", "invalid wait condition or target")
}

func (a Step) waitFor(ctx context.Context, s *state, result *batchStepResult) error {
	if a.Timeout == 0 {
		a.Timeout = 5000
	}
	waitCtx, cancel := context.WithTimeout(ctx, time.Duration(a.Timeout)*time.Millisecond)
	defer cancel()
	var frame []byte
	var unchanged time.Time
	for {
		desktop.ReportStage(ctx, "wait_"+a.Until)
		matched, err := a.poll(waitCtx, s, result, &frame, &unchanged)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if waitCtx.Err() != nil {
			return desktop.Fail("condition_timeout", a.Until)
		}
		if err != nil || matched {
			return err
		}
		select {
		case <-waitCtx.Done():
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return desktop.Fail("condition_timeout", a.Until)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (a *Step) poll(ctx context.Context, s *state, result *batchStepResult, frame *[]byte, unchanged *time.Time) (bool, error) {
	w, err := a.resolve(s.backend)
	if err != nil {
		if code, _ := errorCode(err); code == "window_not_found" {
			if a.Until == "closed" && a.WindowID != "" {
				result.WindowID = a.WindowID
				return true, nil
			}
			if a.Until == "window" {
				return false, nil
			}
		}
		return false, err
	}
	// Once found, keep polling this exact window even if focus or title changes.
	a.WindowSelector = WindowSelector{WindowID: w.ID}
	result.WindowID = w.ID
	switch a.Until {
	case "window":
		return true, nil
	case "closed":
		return false, nil
	case "dialog":
		windows, err := s.backend.Windows()
		if err != nil {
			return false, err
		}
		for _, candidate := range windows {
			if candidate.PID == w.PID && candidate.ID != w.ID && (candidate.ID == w.BlockedBy || candidate.Active && candidate.OwnerID == w.ID) {
				result.WindowID = candidate.ID
				return true, nil
			}
		}
		return false, nil
	case "stable", "changed":
		capture, err := s.backend.CaptureWindow(ctx, w, w.Bounds, 640)
		if err != nil {
			return false, err
		}
		if *frame == nil || !bytes.Equal(*frame, capture.Data) {
			if *frame != nil && a.Until == "changed" {
				return true, nil
			}
			*frame = append((*frame)[:0], capture.Data...)
			*unchanged = time.Now()
			return false, nil
		}
		return a.Until == "stable" && time.Since(*unchanged) >= 250*time.Millisecond, nil
	default:
		r, err := search(ctx, s, FindArgs{WindowSelector: a.WindowSelector, Target: a.Target})
		if err != nil {
			return false, err
		}
		if a.Until == "absent" {
			return !r.Truncated && len(r.Matches) == 0, nil
		}
		for _, e := range r.Matches {
			if a.Until == "present" || a.Until == "enabled" && e.Enabled || a.Until == "focused" && w.Active && e.Focused {
				return true, nil
			}
		}
		return false, nil
	}
}
