package server

import (
	"context"
	"encoding/hex"
	"fmt"
	"image"
	"math"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type pixelResult struct {
	// Number of matching pixels, or one for a single sample.
	Count int `json:"count"`
	// Topmost, leftmost matching pixel in desktop coordinates.
	Point *desktop.Point `json:"point,omitempty"`
	// Actual color of the first matching pixel.
	Color string `json:"color,omitempty"`
}

func (a Step) windowPoint(s *state, w desktop.Window, p desktop.Point, physical bool) (desktop.Point, error) {
	original := p
	switch a.Space {
	case "image":
		return s.images.point(w, p, physical)
	case "normalized":
		p.X *= w.Bounds.Width
		p.Y *= w.Bounds.Height
		fallthrough
	case "", "window":
		p.X += w.Bounds.X
		p.Y += w.Bounds.Y
	}
	if !w.Bounds.Contains(p) {
		space := a.Space
		if space == "" {
			space = "window"
		}
		info := &desktop.PointContext{Space: space, Point: original, WindowBounds: w.Bounds}
		if space == "window" && w.Bounds.Contains(original) {
			info.IfScreenUseWindowPoint = &desktop.Point{X: original.X - w.Bounds.X, Y: original.Y - w.Bounds.Y}
		}
		return p, &desktop.Error{Code: "invalid_argument", Detail: "point outside window", PointContext: info}
	}
	return p, nil
}

type rgbRange struct {
	// Minimum inclusive red, green and blue values.
	low [3]byte
	// Maximum inclusive red, green and blue values.
	high [3]byte
}

func (a Step) colorRange() (rgbRange, error) {
	var bounds rgbRange
	if len(a.Color) != 7 || a.Color[0] != '#' || a.Tolerance < 0 || a.Tolerance > 255 {
		return bounds, desktop.Fail("invalid_argument", "use #RRGGBB and tolerance 0..255")
	}
	rgb, err := hex.DecodeString(a.Color[1:])
	if err != nil {
		return bounds, desktop.Fail("invalid_argument", "invalid RGB color")
	}
	for i, c := range rgb {
		bounds.low[i] = byte(max(0, int(c)-a.Tolerance))
		bounds.high[i] = byte(min(255, int(c)+a.Tolerance))
	}
	return bounds, nil
}

func (a Step) inspectColor(ctx context.Context, s *state, w desktop.Window, result *batchStepResult, watch *visualWatch) error {
	region := w.Bounds
	var colors rgbRange
	if a.Action == "pixel" {
		p, err := a.windowPoint(s, w, *a.Point, a.CaptureEngine == "dxgi")
		if err != nil {
			return err
		}
		region = desktop.Rect{X: math.Floor(p.X), Y: math.Floor(p.Y), Width: 1, Height: 1}
		colors.high = [3]byte{255, 255, 255}
	} else {
		var err error
		colors, err = a.colorRange()
		if err != nil {
			return err
		}
		if a.Region != nil {
			region = *a.Region
		}
	}
	if !rectWithin(region, w.Bounds) || region.X != math.Trunc(region.X) || region.Y != math.Trunc(region.Y) || region.Width != math.Trunc(region.Width) || region.Height != math.Trunc(region.Height) {
		return desktop.Fail("invalid_argument", "use whole pixels inside the window")
	}
	var match pixelResult
	err := a.inspectPixels(ctx, s.backend, w, region, watch, func(img *image.RGBA, bounds desktop.Rect) {
		desktop.ReportStage(ctx, "pixel_scan")
		match = colors.scan(ctx, img, bounds)
	})
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	result.Pixels = &match
	return nil
}

func (c rgbRange) scan(ctx context.Context, img *image.RGBA, region desktop.Rect) pixelResult {
	var match pixelResult
	for y := range img.Rect.Dy() {
		if ctx.Err() != nil {
			break
		}
		row := img.Pix[y*img.Stride:][:img.Rect.Dx()*4]
		for x := 0; x < len(row); x += 4 {
			r, g, b := row[x], row[x+1], row[x+2]
			if r < c.low[0] || r > c.high[0] || g < c.low[1] || g > c.high[1] || b < c.low[2] || b > c.high[2] {
				continue
			}
			if match.Count == 0 {
				match.Point = &desktop.Point{X: region.X + float64(x/4), Y: region.Y + float64(y)}
				match.Color = fmt.Sprintf("#%02X%02X%02X", r, g, b)
			}
			match.Count++
		}
	}
	return match
}
