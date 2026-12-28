package server

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type AppArgs struct {
	// Resource kind determines how the platform resolves it.
	Action string `json:"action"`
	// Executable, bundle identifier, absolute document path or web URL.
	Resource string `json:"resource"`
	// Explicit result selector, including already running applications.
	WaitFor *WindowSelector `json:"wait_for,omitempty"`
	// Window discovery budget.
	Timeout int `json:"timeout_ms,omitempty"`
	// Optional initial tree and screenshot.
	ObserveAfter *ActionObservation `json:"observe_after,omitempty"`
}

func app(ctx context.Context, s *state, a AppArgs) response {
	if a.Resource == "" || strings.ContainsRune(a.Resource, 0) || len(a.Resource) > 32768 {
		return invalid("resource required, up to 32768 bytes without NUL")
	}
	switch a.Action {
	case "launch":
		if !filepath.IsAbs(a.Resource) && (strings.ContainsAny(a.Resource, "/\\:") || strings.TrimSpace(a.Resource) == "") {
			return invalid("use an application identifier or absolute path")
		}
	case "open_file":
		if !filepath.IsAbs(a.Resource) {
			return invalid("open_file requires an absolute path")
		}
	case "open_url":
		u, err := url.Parse(a.Resource)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return invalid("open_url requires an HTTP or HTTPS URL")
		}
	default:
		return invalid("launch, open_file or open_url")
	}
	if a.WaitFor == nil {
		if a.Timeout != 0 || a.ObserveAfter != nil {
			return invalid("timeout_ms and observe_after require wait_for")
		}
	} else if *a.WaitFor == (WindowSelector{}) || a.WaitFor.WindowID != "" && (a.WaitFor.ByApp != "" || a.WaitFor.ByTitle != "") || a.Timeout < 0 || a.Timeout > 10000 {
		return invalid("wait_for requires a window selector and timeout_ms up to 10000")
	}
	b, ok := s.backend.(desktop.ResourceOpener)
	if !ok {
		return response{err: desktop.Fail("unsupported_operation", "open resource")}
	}
	result := actionResult{Delivery: "unknown"}
	s.publishAction(result)
	if err := ctx.Err(); err != nil {
		return response{err: err}
	}
	s.snapshot = nil
	desktop.ReportStage(ctx, "open_resource")
	if err := b.OpenResource(a.Action, a.Resource); err != nil {
		return response{value: result, err: err}
	}
	result.Delivery = "delivered_unverified"
	if a.WaitFor == nil {
		return response{value: result}
	}
	result.observing = true
	s.publishAction(result)
	step := Step{WindowSelector: *a.WaitFor, Action: "wait", Until: "window", Timeout: a.Timeout}
	var got batchStepResult
	if err := step.waitFor(ctx, s, &got); err != nil {
		result.observationErr = err
		return response{value: result}
	}
	result.WindowID = got.WindowID
	if a.ObserveAfter == nil {
		return response{value: result}
	}
	s.publishAction(result)
	next := observe(ctx, s, ObserveArgs{WindowID: got.WindowID, Screenshot: a.ObserveAfter.Screenshot})
	result.observationErr = next.err
	if next.err == nil {
		result.Observation = next.value.(*Snapshot)
	}
	return response{value: result, image: next.image}
}
