package server

import (
	"errors"
	"slices"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type imageInput struct {
	// Copy this space to a live point or drag step.
	Space string `json:"space"`
	// Pin the image owner even if a popup subsequently takes focus.
	WindowID string `json:"window_id,omitempty"`
}

func pathFailure(err error, index int) error {
	var native *desktop.Error
	if !errors.As(err, &native) {
		return err
	}
	copyErr := *native
	copyErr.PathIndex = &index
	return &copyErr
}

// Retain just the image transform for each window. Internal OCR captures and
// tree-only searches must not replace the coordinate frame the caller saw.
type imageHistory []Snapshot

func (h *imageHistory) remember(snap *Snapshot) {
	if snap.Window == nil || snap.Window.Menu {
		return
	}
	*h = slices.DeleteFunc(*h, func(old Snapshot) bool { return old.Window.ID == snap.Window.ID })
	if len(*h) == 8 {
		*h = slices.Delete(*h, 0, 1)
	}
	*h = append(*h, Snapshot{Window: snap.Window, Region: snap.Region, ImageWidth: snap.ImageWidth, ImageHeight: snap.ImageHeight, CaptureMode: snap.CaptureMode})
}

func (h imageHistory) point(w desktop.Window, p desktop.Point, physical bool) (desktop.Point, error) {
	for _, snap := range h {
		old := snap.Window
		if old.ID != w.ID {
			continue
		}
		if old.PID != w.PID || old.OwnerID != w.OwnerID || old.Bounds.Width != w.Bounds.Width || old.Bounds.Height != w.Bounds.Height ||
			snap.CaptureMode == "screen" && (!physical || old.Bounds != w.Bounds) {
			break
		}
		snap.Region.X += w.Bounds.X - old.Bounds.X
		snap.Region.Y += w.Bounds.Y - old.Bounds.Y
		return imagePoint(&snap, p)
	}
	return p, desktop.Fail("stale_snapshot", "obtain a fresh screenshot of this window")
}
