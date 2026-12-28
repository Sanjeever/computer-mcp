package server

import (
	"context"
	"time"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type liveObservation struct {
	// Set by the visual profile, never accepted as a wire field.
	automatic bool
	// Suppress automatic visual feedback for this call.
	Off bool `json:"off,omitempty"`
	// Observe the visible desktop instead of the final window.
	Desktop bool `json:"desktop,omitempty"`
	// Include a JPEG alongside the final control tree.
	Screenshot bool `json:"screenshot,omitempty"`
	// Skip the accessibility traversal for visual controls.
	ScreenshotOnly bool `json:"screenshot_only,omitempty"`
	// Compare against the previous image-only diff for this window.
	VisualDiff bool `json:"visual_diff,omitempty"`
	// Optional desktop-coordinate rectangle inside the final window.
	Region *desktop.Rect `json:"region,omitempty"`
	// Width budget for the full sampled image.
	MaxWidth int `json:"max_width,omitempty"`
	// Window capture source. Never switch to desktop capture implicitly.
	CaptureEngine string `json:"capture_engine,omitempty"`
	// Follow a same-process owned popup or return to its owner.
	FollowPopup bool `json:"follow_popup,omitempty"`
}

func (o liveObservation) validate(last Step) error {
	if o.MaxWidth != 0 && (o.MaxWidth < 320 || o.MaxWidth > 2560) {
		return desktop.Fail("invalid_argument", "observe_after.max_width: 320..2560")
	}
	if o.Region != nil && !o.Region.Valid() {
		return desktop.Fail("invalid_argument", "invalid observe_after.region")
	}
	if o.Desktop {
		if o.FollowPopup || o.ScreenshotOnly || o.CaptureEngine != "" && o.CaptureEngine != "dxgi" && o.CaptureEngine != "gdi" && o.CaptureEngine != "auto" {
			return desktop.Fail("invalid_argument", "desktop follow-up requires a screen engine without follow_popup or screenshot_only")
		}
		return nil
	}
	if !o.Screenshot && !o.ScreenshotOnly && !o.VisualDiff && (o.MaxWidth != 0 || o.CaptureEngine != "") {
		return desktop.Fail("invalid_argument", "observe_after image settings require a screenshot or visual_diff")
	}
	switch o.CaptureEngine {
	case "", "auto", "print_window", "wgc":
	default:
		return desktop.Fail("invalid_argument", "observe_after requires a window capture engine")
	}
	if o.FollowPopup && (last.desktopPoint() || last.Action == "wait" || o.Region != nil) {
		return desktop.Fail("invalid_argument", "follow_popup requires a final window action without an observation crop")
	}
	return nil
}

func (o liveObservation) capture(ctx context.Context, s *state, id string, out batchResult) response {
	if o.automatic {
		if len(out.Steps) == 0 {
			return response{value: out}
		}
		last := out.Steps[len(out.Steps)-1]
		if last.Delivery == "not_delivered" {
			return response{value: out}
		}
		o = s.feedback(last)
	}
	args := ObserveArgs{WindowID: id, Screenshot: o.Screenshot, ScreenshotOnly: o.ScreenshotOnly, VisualDiff: o.VisualDiff, Region: o.Region, MaxWidth: o.MaxWidth, CaptureEngine: o.CaptureEngine}
	if o.Desktop {
		args.Desktop = true
		args.WindowID = ""
	}
	var source, target *desktop.Window
	if len(out.Steps) > 0 {
		last := out.Steps[len(out.Steps)-1]
		if last.Delivery == "delivered_unverified" && (o.FollowPopup || o.VisualDiff || o.ScreenshotOnly || o.Desktop) {
			desktop.ReportStage(ctx, "observation_delay")
			select {
			case <-ctx.Done():
				out.observationErr = ctx.Err()
				return response{value: out}
			case <-time.After(100 * time.Millisecond):
			}
		}
		if o.FollowPopup {
			source = last.source
		}
	}
	if source != nil {
		w, region, err := mouseObservationWindow(s.backend, *source)
		if err != nil {
			out.observationErr, out.suggestedRegion = err, region
			return response{value: out}
		}
		args.WindowID = w.ID
		target = &w
	}
	previous := s.previous
	r := observeTarget(ctx, s, args, target)
	if r.err != nil {
		out.observationErr = r.err
		return response{value: out}
	}
	if source != nil {
		now, _, err := mouseObservationWindow(s.backend, *source)
		if err != nil || now.ID != target.ID || now.Bounds != target.Bounds || now.OwnerID != target.OwnerID {
			if err == nil {
				err = desktop.Fail("stale_target", "popup changed during observation")
			}
			s.snapshot = nil
			s.previous = previous
			out.observationErr = err
			return response{value: out}
		}
	}
	out.Observation = r.value.(*Snapshot)
	s.commitObservation(&r)
	return response{value: out, image: r.image}
}
