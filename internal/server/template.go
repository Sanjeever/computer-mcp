package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/draw"
	"math"
	"slices"
	"strings"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type visualTemplate struct {
	// Caller-chosen session name.
	id string
	// Owned native-resolution RGBA copy, never a borrowed DIB.
	pixels *image.RGBA
	// A contrasting second pixel for rejecting common background colors.
	anchor image.Point
}

type templateResult struct {
	// Saved or searched name.
	ID string `json:"template_id"`
	// Saved crop or first matching rectangle in desktop coordinates.
	Bounds *desktop.Rect `json:"bounds,omitempty"`
	// Search stopped when a second match made the target ambiguous.
	Multiple bool `json:"multiple,omitempty"`
}

func (a Step) validateTemplate() error {
	if len(a.TemplateID) > 64 || strings.TrimSpace(a.TemplateID) == "" || a.Target != (Target{}) || a.OCRText != "" || a.Point != nil || a.Tolerance < 0 || a.Tolerance > 255 {
		return desktop.Fail("invalid_argument", "use a template_id up to 64 bytes as the only target and tolerance 0..255")
	}
	if r := a.Region; r != nil && (r.X != math.Trunc(r.X) || r.Y != math.Trunc(r.Y) || r.Width != math.Trunc(r.Width) || r.Height != math.Trunc(r.Height)) {
		return desktop.Fail("invalid_argument", "template region requires whole desktop pixels")
	}
	switch a.Action {
	case "save_template":
		if a.Region == nil || a.Region.Width > 256 || a.Region.Height > 256 || a.Tolerance != 0 {
			return desktop.Fail("invalid_argument", "save_template requires a region up to 256x256 without tolerance")
		}
	case "find_image":
	case "wait":
		if a.Until != "image" {
			return desktop.Fail("invalid_argument", "template wait requires until=image")
		}
	case "click", "move", "scroll":
		if a.Mode == "semantic" || a.Mode == "background" && a.CaptureEngine == "dxgi" {
			return desktop.Fail("invalid_argument", "invalid route for image input")
		}
	default:
		return desktop.Fail("invalid_argument", "unexpected template_id")
	}
	return nil
}

func (a Step) inspectTemplate(ctx context.Context, s *state, w desktop.Window, result *batchStepResult, watch *visualWatch) error {
	region := w.Bounds
	if a.Region != nil {
		region = *a.Region
	}
	if !rectWithin(region, w.Bounds) {
		return desktop.Fail("invalid_argument", "template region outside window")
	}
	index := slices.IndexFunc(s.templates, func(t visualTemplate) bool { return t.id == a.TemplateID })
	saving := a.Action == "save_template"
	if !saving && index < 0 {
		return desktop.Fail("stale_target", "unknown template_id")
	}
	var saved visualTemplate
	out := templateResult{ID: a.TemplateID}
	err := a.inspectPixels(ctx, s.backend, w, region, watch, func(img *image.RGBA, bounds desktop.Rect) {
		if saving {
			saved = newTemplate(a.TemplateID, img)
			out.Bounds = &bounds
			return
		}
		desktop.ReportStage(ctx, "template_search")
		out = s.templates[index].search(ctx, img, bounds, a.Tolerance)
	})
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if saving {
		if index >= 0 {
			s.templates = slices.Delete(s.templates, index, index+1)
		}
		if len(s.templates) == 8 {
			s.templates = slices.Delete(s.templates, 0, 1)
		}
		s.templates = append(s.templates, saved)
	}
	result.Template = &out
	return nil
}

func newTemplate(id string, src *image.RGBA) visualTemplate {
	dst := image.NewRGBA(image.Rectangle{Max: src.Rect.Size()})
	draw.Draw(dst, dst.Rect, src, src.Rect.Min, draw.Src)
	t := visualTemplate{id: id, pixels: dst}
	best := 0
	for i := 0; i < len(dst.Pix); i += 4 {
		diff := 0
		for c := range 3 {
			delta := int(dst.Pix[i+c]) - int(dst.Pix[c])
			diff += delta * delta
		}
		if diff > best {
			best = diff
			t.anchor = image.Pt(i%dst.Stride/4, i/dst.Stride)
		}
	}
	return t
}

func similarRGB(p, q []byte, tol int) bool {
	for i := range 3 {
		if d := int(p[i]) - int(q[i]); d > tol || d < -tol {
			return false
		}
	}
	return true
}

func (t visualTemplate) matches(src *image.RGBA, start, tolerance int) bool {
	tw := t.pixels.Stride
	for row := range t.pixels.Rect.Dy() {
		a := src.Pix[start+row*src.Stride:][:tw]
		b := t.pixels.Pix[row*tw:][:tw]
		if tolerance == 0 {
			if !bytes.Equal(a, b) {
				return false
			}
		} else {
			for i := 0; i < tw; i += 4 {
				if !similarRGB(a[i:], b[i:], tolerance) {
					return false
				}
			}
		}
	}
	return true
}

func (t visualTemplate) search(ctx context.Context, img *image.RGBA, region desktop.Rect, tolerance int) templateResult {
	result := templateResult{ID: t.id}
	size := t.pixels.Rect.Size()
	offset := t.anchor.Y*img.Stride + t.anchor.X*4
	ref := t.pixels.Pix[t.anchor.Y*t.pixels.Stride+t.anchor.X*4:]
	// Native samples have opaque alpha. Check the contrasting pixel as one
	// word before comparing whole rows in the common exact-match case.
	key := binary.LittleEndian.Uint32(ref)
	for y := 0; y <= img.Rect.Dy()-size.Y; y++ {
		for x := 0; x <= img.Rect.Dx()-size.X; x++ {
			if x%256 == 0 && ctx.Err() != nil {
				return result
			}
			start := y*img.Stride + x*4
			if tolerance == 0 {
				if binary.LittleEndian.Uint32(img.Pix[start+offset:]) != key {
					continue
				}
			} else if !similarRGB(img.Pix[start+offset:], ref, tolerance) || !similarRGB(img.Pix[start:], t.pixels.Pix, tolerance) {
				continue
			}
			if !t.matches(img, start, tolerance) {
				continue
			}
			if result.Bounds != nil {
				result.Multiple = true
				return result
			}
			result.Bounds = &desktop.Rect{X: region.X + float64(x), Y: region.Y + float64(y), Width: float64(size.X), Height: float64(size.Y)}
		}
	}
	return result
}
