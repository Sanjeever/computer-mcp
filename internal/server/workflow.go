package server

import (
	"bytes"
	"context"
	"fmt"
	"image"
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
	case "window", "closed", "dialog", "stable", "changed", "color", "image":
		if !has {
			return nil
		}
	}
	return desktop.Fail("invalid_argument", "invalid wait condition or target")
}

func (a Step) waitFor(ctx context.Context, s *state, result *batchStepResult) (err error) {
	if a.Timeout == 0 {
		a.Timeout = 5000
	}
	waitCtx, cancel := context.WithTimeout(ctx, time.Duration(a.Timeout)*time.Millisecond)
	defer cancel()
	var frame visualWatch
	defer frame.close(&err)
	for {
		desktop.ReportStage(ctx, "wait_"+a.Until)
		matched, err := a.poll(waitCtx, s, result, &frame)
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

func (a *Step) poll(ctx context.Context, s *state, result *batchStepResult, frame *visualWatch) (bool, error) {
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
	if a.CaptureEngine != "" {
		a.CaptureEngine, err = selectCaptureEngine(s.backend, a.CaptureEngine, &w, false)
		if err != nil {
			return false, err
		}
		result.CaptureEngine = a.CaptureEngine
	}
	switch a.Until {
	case "image":
		err := a.inspectTemplate(ctx, s, w, result, frame)
		return err == nil && result.Template.Bounds != nil, err
	case "color":
		err := a.inspectColor(ctx, s, w, result, frame)
		return err == nil && result.Pixels.Count > 0, err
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
		region := w.Bounds
		if a.Region != nil {
			region = *a.Region
			if !rectWithin(region, w.Bounds) {
				return false, desktop.Fail("invalid_argument", "wait region outside window")
			}
		}
		if gpuCapture(a.CaptureEngine) {
			if err := frame.open(ctx, s.backend, a.CaptureEngine, w, region, 640); err != nil {
				return false, err
			}
		}
		return frame.poll(ctx, s.backend, w, region, a.Until)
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

type visualWatch struct {
	// Scaled images are reused across polls of the same wait step.
	variants []visualTemplate
	// Request-scoped GPU capture, released at the end of the wait.
	stream desktop.FrameStream
	// Window geometry used to choose the crop for this stream.
	windowBounds desktop.Rect
	// Owned, tightly packed baseline. Native buffers expire on return.
	data []byte
	// Dimensions distinguish equal byte counts after a resize.
	size image.Point
	// Time the current baseline was first seen.
	since time.Time
}

func (v *visualWatch) poll(ctx context.Context, b desktop.Backend, w desktop.Window, region desktop.Rect, until string) (bool, error) {
	first := v.data == nil
	changed := false
	if v.stream != nil {
		img, err := v.stream.Next(ctx)
		if err != nil {
			return false, err
		}
		changed = v.compare(img)
	} else if sampler, ok := b.(desktop.WindowSampler); ok {
		err := sampler.InspectWindow(ctx, w, region, 640, func(frame *image.RGBA) {
			changed = v.compare(frame)
		})
		if err != nil {
			return false, err
		}
	} else {
		capture, err := b.CaptureWindow(ctx, w, region, 640)
		if err != nil {
			return false, err
		}
		changed = !bytes.Equal(v.data, capture.Data)
		if changed {
			v.data = append(v.data[:0], capture.Data...)
		}
	}
	if first || changed {
		v.since = time.Now()
		return !first && until == "changed", nil
	}
	return until == "stable" && time.Since(v.since) >= 250*time.Millisecond, nil
}

func (v *visualWatch) compare(frame *image.RGBA) bool {
	size := frame.Bounds().Size()
	rowBytes := size.X * 4
	changed := size != v.size
	if changed {
		v.size = size
		v.data = make([]byte, rowBytes*size.Y)
	}
	for y := range size.Y {
		row := frame.Pix[y*frame.Stride:][:rowBytes]
		prev := v.data[y*rowBytes:][:rowBytes]
		if !bytes.Equal(row, prev) {
			changed = true
			copy(prev, row)
		}
	}
	return changed
}
