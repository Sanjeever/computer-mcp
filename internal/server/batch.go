package server

import (
	"context"
	"fmt"
	"slices"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

const (
	maxBatchSteps      = 8
	maxBatchPoints     = 256
	maxBatchDurationMS = 6000
)

type BatchArgs struct {
	SnapshotID   string            `json:"snapshot_id"`
	Steps        []batchStepArgs   `json:"steps"`
	ObserveAfter *batchObservation `json:"observe_after,omitempty"`
}

type batchObservation struct {
	Screenshot bool `json:"screenshot,omitempty"`
}

type batchStepArgs struct {
	Op        string          `json:"op"`
	Path      []desktop.Point `json:"path,omitempty"`
	ElementID string          `json:"element_id,omitempty"`
	Value     *string         `json:"value,omitempty"`
	Duration  int             `json:"duration_ms,omitempty"`
}

type batchStepResult struct {
	Status           string `json:"status"`
	InputDelivery    string `json:"input_delivery,omitempty"`
	Delivery         string `json:"delivery,omitempty"`
	AlreadySatisfied bool   `json:"already_satisfied,omitempty"`
}

type batchResult struct {
	Steps            []batchStepResult `json:"steps"`
	StoppedAt        *int              `json:"stopped_at,omitempty"`
	Failure          *toolFailure      `json:"error,omitempty"`
	Observation      *Snapshot         `json:"observation,omitempty"`
	ObservationError *toolFailure      `json:"observation_error,omitempty"`
	observationErr   error
	suggestedRegion  *desktop.Rect
}

type batchProgress struct {
	actions      []batchStepResult
	total        int
	completed    int
	dispatching  bool
	observeAfter bool
}

func (p batchProgress) interrupted(err error) response {
	if p.actions != nil {
		r := batchResult{Steps: slices.Clone(p.actions)}
		if p.completed < len(r.Steps) {
			r.StoppedAt = &p.completed
			r.Steps[p.completed].Status = "failed"
			return response{value: r, err: err}
		}
		if p.observeAfter {
			r.observationErr = err
		}
		return response{value: r}
	}
	if p.completed < p.total {
		delivery := "not_sent"
		if p.dispatching {
			delivery = "unknown"
		}
		return batchStopped(p.total, p.completed, delivery, err)
	}
	result := batchResults(p.total, p.completed)
	if p.observeAfter {
		result.observationErr = err
	}
	return response{value: result}
}

func (s *state) reportBatchProgress(progress batchProgress) {
	if s.batchProgress != nil {
		progress.actions = slices.Clone(progress.actions)
		s.batchProgress.Store(&progress)
	}
}

func batchResults(total, completed int) batchResult {
	r := batchResult{Steps: make([]batchStepResult, total)}
	for i := range r.Steps {
		r.Steps[i] = batchStepResult{Status: "not_run", InputDelivery: "not_sent"}
	}
	for i := range completed {
		r.Steps[i] = batchStepResult{Status: "completed", InputDelivery: "sent"}
	}
	return r
}

func batchStopped(total, index int, delivery string, err error) response {
	r := batchResults(total, index)
	r.StoppedAt = &index
	r.Steps[index] = batchStepResult{Status: "failed", InputDelivery: delivery}
	return response{value: r, err: err}
}

func batch(ctx context.Context, s *state, a BatchArgs) response {
	if len(a.Steps) == 0 || len(a.Steps) > maxBatchSteps {
		return invalid(fmt.Sprintf("steps: 1..%d", maxBatchSteps))
	}
	if a.Steps[0].Op != "drag" {
		return actionBatch(ctx, s, a)
	}
	if a.ObserveAfter != nil && !a.ObserveAfter.Screenshot {
		return invalid("computer_batch observe_after requires screenshot=true")
	}
	snap, err := s.latestSnapshot(a.SnapshotID)
	if err != nil {
		return response{err: err}
	}
	if snap.Window == nil || snap.Window.Menu || snap.ImageWidth == 0 || snap.ImageHeight == 0 {
		return invalid("computer_batch requires a window screenshot; observe the drawing window with screenshot=true")
	}
	inputs, err := prepareBatch(ctx, snap, a.Steps)
	if err != nil {
		return response{err: err}
	}
	progress := batchProgress{total: len(inputs), observeAfter: a.ObserveAfter != nil}
	s.reportBatchProgress(progress)
	for i, input := range inputs {
		if err := checkBatchStroke(ctx, s, snap, input.Path); err != nil {
			return batchStopped(len(inputs), i, "not_sent", err)
		}
		desktop.ReportStage(ctx, "input")
		progress.dispatching = true
		s.reportBatchProgress(progress)
		// Publish uncertainty before the final cancellation check. A caller
		// that sees not_sent must be able to rely on it.
		if err := ctx.Err(); err != nil {
			return batchStopped(len(inputs), i, "not_sent", err)
		}
		s.snapshot = nil
		if err := s.backend.Input(ctx, "drag", input); err != nil {
			return batchStopped(len(inputs), i, "unknown", err)
		}
		progress.completed++
		progress.dispatching = false
		s.reportBatchProgress(progress)
	}
	result := batchResults(len(inputs), len(inputs))
	if a.ObserveAfter == nil {
		return response{value: result}
	}
	followUp, image := captureAfterMouseInput(ctx, s, snap, MouseObservation{Screenshot: true}, batchObservationWindow)
	result.Observation = followUp.Observation
	result.observationErr = followUp.err
	result.suggestedRegion = followUp.suggestedRegion
	return response{value: result, image: image}
}

func batchObservationWindow(b desktop.Backend, source desktop.Window) (desktop.Window, *desktop.Rect, error) {
	w, region, err := mouseObservationWindow(b, source)
	if err == nil && w.ID != source.ID {
		return desktop.Window{}, nil, desktop.Fail("stale_snapshot", "follow-up target changed; current_window_id="+w.ID)
	}
	return w, region, err
}

func checkBatchStroke(ctx context.Context, s *state, snap *Snapshot, path []desktop.Point) error {
	if err := snap.checkExpiry(); err != nil {
		return err
	}
	desktop.ReportStage(ctx, "hit_test")
	if err := checkDragPath(ctx, s.backend, snap.Window, path); err != nil {
		return err
	}
	// Hit tests can block in a native provider. Recheck the window before dispatch.
	desktop.ReportStage(ctx, "window_list")
	if err := s.validateSnapshotTarget(snap); err != nil {
		return err
	}
	if err := snap.checkExpiry(); err != nil {
		return err
	}
	return ctx.Err()
}

func prepareBatch(ctx context.Context, snap *Snapshot, steps []batchStepArgs) ([]desktop.Input, error) {
	inputs := make([]desktop.Input, len(steps))
	var totalPoints, totalDuration int
	for i, step := range steps {
		if step.Op != "drag" || step.ElementID != "" || step.Value != nil {
			return nil, desktop.Fail("invalid_argument", fmt.Sprintf("steps[%d].op must be drag", i))
		}
		duration, err := dragDuration(step.Path, step.Duration)
		if err != nil {
			return nil, batchArgumentError(i, err)
		}
		totalPoints += len(step.Path)
		totalDuration += duration
		if totalPoints > maxBatchPoints || totalDuration > maxBatchDurationMS {
			return nil, desktop.Fail("invalid_argument", fmt.Sprintf("batch permits at most %d path points and %d ms total duration", maxBatchPoints, maxBatchDurationMS))
		}
		points, err := mapDragPath(ctx, snap, step.Path)
		if err != nil {
			return nil, batchArgumentError(i, err)
		}
		inputs[i] = desktop.Input{Path: points, Duration: duration}
	}
	return inputs, nil
}

func batchArgumentError(index int, err error) error {
	code, detail := errorCode(err)
	if code == "invalid_argument" {
		return desktop.Fail(code, fmt.Sprintf("steps[%d]: %s", index, detail))
	}
	return err
}

func actionBatch(ctx context.Context, s *state, a BatchArgs) response {
	snap, err := s.latestSnapshot(a.SnapshotID)
	if err != nil {
		return response{err: err}
	}
	actions := make([]ActionArgs, len(a.Steps))
	progress := batchProgress{actions: make([]batchStepResult, len(actions)), observeAfter: a.ObserveAfter != nil}
	for i, step := range a.Steps {
		if step.Path != nil || step.Duration != 0 || step.Op == "drag" {
			return invalid("cannot mix strokes and control actions")
		}
		if (step.Op == "invoke" || step.Op == "legacy_invoke") && i != len(actions)-1 {
			return invalid("unverified command must be last")
		}
		op := ActionArgs{SnapshotID: a.SnapshotID, ElementID: step.ElementID, Action: step.Op, Value: step.Value}
		if err := op.validate(); err != nil {
			return response{err: batchArgumentError(i, err)}
		}
		if _, err := op.target(snap); err != nil {
			return response{err: batchArgumentError(i, err)}
		}
		actions[i] = op
		progress.actions[i] = batchStepResult{Status: "not_run", Delivery: "not_delivered"}
	}
	s.reportBatchProgress(progress)
	// 公开快照在首次派发时失效。批内保留原始引用，每步重新核对原生身份与状态。
	for i, op := range actions {
		step := &progress.actions[i]
		r := runAction(ctx, s, op, snap, func(receipt actionResult) {
			step.Delivery = receipt.Delivery
			s.reportBatchProgress(progress)
		})
		if receipt, ok := r.value.(actionResult); ok {
			step.Delivery = receipt.Delivery
			step.AlreadySatisfied = receipt.AlreadySatisfied
		}
		if r.err != nil {
			return progress.interrupted(r.err)
		}
		step.Status = "completed"
		progress.completed++
		s.reportBatchProgress(progress)
	}
	result := batchResult{Steps: progress.actions}
	if a.ObserveAfter == nil {
		return response{value: result}
	}
	next := observe(ctx, s, ObserveArgs{WindowID: snap.Window.ID, Screenshot: a.ObserveAfter.Screenshot})
	result.observationErr = next.err
	if next.err == nil {
		result.Observation = next.value.(*Snapshot)
	}
	return response{value: result, image: next.image}
}
