package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	"image/draw"
	"slices"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type visualDiff struct {
	// baseline, changed or unchanged.
	Status string `json:"status"`
	// Previous visual observation for the same source.
	BaseID string `json:"base_snapshot_id,omitempty"`
	// Full sampled rectangle in desktop coordinates.
	Region desktop.Rect `json:"full_region"`
	// Width of the full image before extracting a patch.
	Width int `json:"full_width"`
	// Height of the full image before extracting a patch.
	Height int `json:"full_height"`
	// Pixels whose RGB channels differ from the baseline.
	ChangedPixels int `json:"changed_pixels"`
	// Fraction of changed pixels in the sampled frame.
	ChangedRatio float64 `json:"changed_ratio"`
	// Tight bounding rectangle of changed pixels in the full image.
	Changes *desktop.Rect `json:"change_bounds,omitempty"`
	// Returned JPEG's placement in the full image, including context.
	Patch *desktop.Rect `json:"image_bounds,omitempty"`
}

type frameBase struct {
	// Last successful visual observation, without encoded or native buffers.
	id string
	// Window identity or empty for the desktop.
	window string
	// Process owning the captured window.
	pid int
	// Original window geometry, independent of the requested crop.
	bounds desktop.Rect
	// Desktop display layout when no window was selected.
	displays []desktop.Display
	// Screen or window source.
	mode string
	// Resolved native engine.
	engine string
	// Actual native capture bounds, including WGC frame adjustments.
	region desktop.Rect
	// Owned, tightly packed, pre-JPEG pixels.
	pixels *image.RGBA
	// Pending patch applied only after the native call completed successfully.
	update *image.RGBA
}

// Keep the active views only, never DIB or DXGI mappings.
type frameHistory []frameBase

func (h *frameHistory) remember(base frameBase) {
	if base.update != nil {
		draw.Draw(base.pixels, base.update.Rect, base.update, base.update.Rect.Min, draw.Src)
		base.update = nil
	}
	*h = slices.DeleteFunc(*h, func(old frameBase) bool { return old.window == base.window })
	*h = append(*h, base)
	size := 0
	for i := len(*h) - 1; i >= 0; i-- {
		size += len((*h)[i].pixels.Pix)
		if len(*h)-i > 4 || size > 32<<20 {
			*h = slices.Delete(*h, 0, i+1)
			return
		}
	}
}

func (h frameHistory) previous(b frameBase, size image.Point) *frameBase {
	for i := range h {
		p := &h[i]
		if p.window == b.window && p.pid == b.pid && p.bounds == b.bounds && p.mode == b.mode && p.engine == b.engine && p.region == b.region && p.pixels.Rect.Size() == size && slices.Equal(p.displays, b.displays) {
			return p
		}
	}
	return nil
}

func frameChanges(before, after *image.RGBA) (int, image.Rectangle) {
	size := after.Rect.Size()
	x0, y0, x1, y1 := size.X, size.Y, 0, 0
	changed := 0
	for y := range size.Y {
		a := before.Pix[y*before.Stride:][:4*size.X]
		b := after.Pix[y*after.Stride:][:4*size.X]
		if bytes.Equal(a, b) {
			continue
		}
		for i := 0; i < len(a); i += 4 {
			if (binary.LittleEndian.Uint32(a[i:])^binary.LittleEndian.Uint32(b[i:]))&0xffffff == 0 {
				continue
			}
			x := i / 4
			x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x+1), y+1
			changed++
		}
	}
	if changed == 0 {
		return 0, image.Rectangle{}
	}
	return changed, image.Rect(x0, y0, x1, y1)
}

func pixelRect(r image.Rectangle) *desktop.Rect {
	return &desktop.Rect{X: float64(r.Min.X), Y: float64(r.Min.Y), Width: float64(r.Dx()), Height: float64(r.Dy())}
}

func (h frameHistory) compare(ctx context.Context, base *frameBase, frame *image.RGBA, snap *Snapshot) ([]byte, error) {
	desktop.ReportStage(ctx, "visual_compare")
	size := frame.Rect.Size()
	full := image.Rectangle{Max: size}
	patch := full
	diff := &visualDiff{Status: "baseline", Region: base.region, Width: size.X, Height: size.Y}
	snap.VisualDiff = diff
	snap.Region = base.region
	if prev := h.previous(*base, size); prev != nil {
		diff.BaseID = prev.id
		count, changed := frameChanges(prev.pixels, frame)
		if count == 0 {
			diff.Status = "unchanged"
			base.pixels = prev.pixels
			return nil, nil
		}
		diff.Status = "changed"
		diff.ChangedPixels = count
		diff.ChangedRatio = float64(count) / float64(size.X*size.Y)
		diff.Changes = pixelRect(changed)
		patch = changed.Inset(-12).Intersect(full)
		base.pixels = prev.pixels
	}
	// Copy only the changed part of borrowed native storage. A full-sized
	// change replaces the old frame rather than copying it a second time.
	owned := image.NewRGBA(patch)
	draw.Draw(owned, patch, frame, frame.Rect.Min.Add(patch.Min), draw.Src)
	if patch == full {
		base.pixels = owned
	} else {
		base.update = owned
	}
	diff.Patch = pixelRect(patch)
	rx, ry := base.region.Width/float64(size.X), base.region.Height/float64(size.Y)
	snap.Region = desktop.Rect{X: base.region.X + float64(patch.Min.X)*rx, Y: base.region.Y + float64(patch.Min.Y)*ry, Width: float64(patch.Dx()) * rx, Height: float64(patch.Dy()) * ry}
	desktop.ReportStage(ctx, "capture_encode")
	encoded, err := desktop.EncodeFrame(owned)
	if err != nil {
		return nil, err
	}
	snap.ImageWidth, snap.ImageHeight = encoded.Width, encoded.Height
	return encoded.Data, nil
}

func (s *state) visualObservation(ctx context.Context, a ObserveArgs, w *desktop.Window, region desktop.Rect, displays []desktop.Display) response {
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return response{err: err}
	}
	snap := &Snapshot{ID: hex.EncodeToString(token[:]), Window: w, Displays: slices.Clone(displays), Elements: []desktop.Element{}, ScreenshotOnly: true, CaptureMode: a.CaptureMode, CaptureEngine: a.CaptureEngine, maxWidth: a.MaxWidth, Scope: desktop.ObserveOptions{Region: a.Region}}
	base := frameBase{id: snap.ID, displays: snap.Displays, mode: a.CaptureMode, engine: a.CaptureEngine, region: region}
	if w != nil {
		base.window, base.pid, base.bounds = w.ID, w.PID, w.Bounds
	}
	var data []byte
	var err error
	history := s.visuals
	if a.resetVisual {
		history = nil
	}
	desktop.ReportStage(ctx, "capture")
	switch {
	case gpuCapture(a.CaptureEngine):
		stream, openErr := openFrames(ctx, s.backend, a.CaptureEngine, w, region, a.MaxWidth)
		if openErr != nil {
			return response{err: openErr}
		}
		frame, readErr := stream.Next(ctx)
		base.region = stream.Region()
		if closeErr := stream.Close(); readErr != nil || closeErr != nil {
			return response{err: errors.Join(readErr, closeErr)}
		}
		data, err = history.compare(ctx, &base, frame, snap)
	case a.CaptureMode == "screen":
		sampler, ok := s.backend.(desktop.ScreenSampler)
		if !ok {
			return response{err: desktop.Fail("unsupported_operation", "screen visual diff")}
		}
		if region.Width*region.Height > 40_000_000 {
			return invalid("capture exceeds 40 million pixels")
		}
		frame, readErr := sampler.SampleScreen(ctx, region, a.MaxWidth, 2560)
		if readErr != nil {
			return response{err: readErr}
		}
		data, err = history.compare(ctx, &base, frame.Image, snap)
	default:
		sampler, ok := s.backend.(desktop.WindowSampler)
		if !ok {
			return response{err: desktop.Fail("unsupported_operation", "window visual diff")}
		}
		var encodeErr error
		err = sampler.InspectWindow(ctx, *w, region, a.MaxWidth, func(frame *image.RGBA) { data, encodeErr = history.compare(ctx, &base, frame, snap) })
		if err == nil {
			err = encodeErr
		}
	}
	if err != nil {
		return response{err: err}
	}
	if err := ctx.Err(); err != nil {
		return response{err: err}
	}
	snap.stamp()
	s.snapshot, s.previous = snap, snap
	if w == nil && len(data) > 0 {
		s.desktopImage = snap
	}
	return response{value: snap, image: data, pendingFrame: &base}
}
