package server

import (
	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

func (s *state) rememberImage(snap *Snapshot) {
	s.images.remember(snap)
	if !s.visual {
		return
	}
	if snap.ImageInput == nil {
		s.view = nil
		return
	}
	// No screenshot bytes or accessibility text are retained here.
	s.view = &Snapshot{Window: snap.Window, Region: snap.Region, ImageWidth: snap.ImageWidth, ImageHeight: snap.ImageHeight, Displays: snap.Displays, CaptureMode: snap.CaptureMode, CaptureEngine: snap.CaptureEngine, maxWidth: snap.maxWidth, VisualDiff: snap.VisualDiff}
}

func needsFeedback(step Step) bool {
	switch step.Action {
	case "wait", "point", "read", "screenshot", "find_color", "pixel", "save_template", "find_image":
		return false
	}
	return true
}

// Only omitted coordinates are affected. A bound desktop-image point must
// still hit its selected window, even when the screen contains a popup.
func (s *state) applyView(step *Step) error {
	v := s.view
	if v == nil || step.Space != "" || step.Point == nil && step.Path == nil {
		return nil
	}
	if v.Window != nil {
		if step.WindowSelector == (WindowSelector{}) {
			step.WindowID = v.Window.ID
		}
		step.Space = "image"
		return nil
	}
	if step.Mode == "background" {
		return desktop.Fail("invalid_argument", "use a window image or space=window for background input")
	}
	if step.WindowSelector == (WindowSelector{}) && len(step.HoldKeys) == 0 && step.Action != "pixel" {
		step.Space = "desktop_image"
		return nil
	}
	if err := checkDisplayLayout(s.backend, v.Displays); err != nil {
		return err
	}
	if step.Point != nil {
		p, err := imagePoint(v, *step.Point)
		if err != nil {
			return err
		}
		step.Point = &p
	} else {
		path := make([]desktop.Point, len(step.Path))
		for i, point := range step.Path {
			p, err := imagePoint(v, point)
			if err != nil {
				return pathFailure(err, i)
			}
			path[i] = p
		}
		step.Path = path
	}
	step.Space = "screen"
	return nil
}

func (s *state) feedback(last batchStepResult) liveObservation {
	o := liveObservation{VisualDiff: true}
	v := s.view
	if v != nil && v.Window == nil && (last.Mode == "physical" || last.Mode == "shared") {
		// A tiny returned patch must not shrink the next comparison area.
		region := v.Region
		if v.VisualDiff != nil {
			region = v.VisualDiff.Region
		}
		o.Desktop, o.Region, o.MaxWidth, o.CaptureEngine = true, &region, v.maxWidth, v.CaptureEngine
		return o
	}
	if last.WindowID == "" {
		o.Desktop = true
		return o
	}
	if v != nil && v.Window != nil && v.Window.ID == last.WindowID && v.CaptureMode == "window" {
		o.MaxWidth, o.CaptureEngine = v.maxWidth, v.CaptureEngine
	}
	o.FollowPopup = last.source != nil && last.source.Active && (last.Mode == "physical" || last.Mode == "shared")
	return o
}
