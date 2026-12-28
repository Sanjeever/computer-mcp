package server

import (
	"slices"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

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
