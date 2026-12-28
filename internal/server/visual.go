package server

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"strconv"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

func magnify(c desktop.Capture, scale int) (desktop.Capture, error) {
	width, height := c.Width*scale, c.Height*scale
	if width > 2560 || height > 2560 {
		return desktop.Capture{}, desktop.Fail("invalid_argument", "scaled image exceeds 2560 pixels per side; use a smaller region")
	}
	src, err := jpeg.Decode(bytes.NewReader(c.Data))
	if err != nil {
		return desktop.Capture{}, err
	}
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.NearestNeighbor.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 94}); err != nil {
		return desktop.Capture{}, err
	}
	return desktop.Capture{Data: out.Bytes(), Width: width, Height: height}, nil
}

// Badge placement never changes input geometry. The original image follows
// the numbered copy so small controls remain inspectable.
func annotate(data []byte, r searchResult) ([]byte, error) {
	src, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	img := image.NewRGBA(src.Bounds())
	draw.Draw(img, img.Bounds(), src, image.Point{}, draw.Src)
	label := font.Drawer{Dst: img, Src: image.White, Face: basicfont.Face7x13}
	fill := image.NewUniform(color.RGBA{15, 55, 170, 255})
	var occupied []image.Rectangle
	w := r.Window.Bounds
	sx, sy := float64(r.ImageWidth)/w.Width, float64(r.ImageHeight)/w.Height
	for i := range r.Matches {
		e := &r.Matches[i]
		if len(occupied) == 64 {
			break
		}
		if !e.Enabled || e.Offscreen || !e.Bounds.Valid() || !e.Bounds.Intersects(w) || e.Password || e.Name == "" && len(e.AvailableActions) == 0 {
			continue
		}
		x := int((e.Bounds.X - w.X) * sx)
		y := int((e.Bounds.Y - w.Y) * sy)
		right := int((e.Bounds.X + e.Bounds.Width - w.X) * sx)
		text := strconv.Itoa(e.Ref)
		width := label.MeasureString(text).Ceil() + 8
		for _, pt := range []image.Point{{X: x - width, Y: y}, {X: x, Y: y - 18}, {X: right, Y: y}, {X: x, Y: y}} {
			badge := image.Rectangle{Min: pt, Max: pt.Add(image.Pt(width, 18))}
			if !badge.In(img.Bounds()) {
				continue
			}
			overlap := false
			for _, other := range occupied {
				if badge.Overlaps(other) {
					overlap = true
					break
				}
			}
			if overlap {
				continue
			}
			occupied = append(occupied, badge)
			draw.Draw(img, badge, image.White, image.Point{}, draw.Src)
			draw.Draw(img, badge.Inset(1), fill, image.Point{}, draw.Src)
			label.Dot = fixed.P(pt.X+4, pt.Y+13)
			label.DrawString(text)
			e.Badge = &desktop.Point{X: float64(pt.X), Y: float64(pt.Y)}
			break
		}
	}
	var buf bytes.Buffer
	err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90})
	return buf.Bytes(), err
}
