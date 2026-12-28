package desktop

import (
	"context"
	"image"
	"image/color"
	"math"
	"time"
	"unsafe"

	w "github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/image/vector"
)

// The ring is centered on the target. Offset the arrow tip so that the
// target remains visible even when pointing at a one-pixel feature.
func guidePixels(size int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	blue := color.RGBA{R: 18, G: 99, B: 242, A: 255}
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	scale := float64(size) / 80
	for y := range size {
		for x := range size {
			d := math.Hypot((float64(x)+.5)/scale-32, (float64(y)+.5)/scale-32)
			switch {
			case d > 12 && d < 16:
				img.SetRGBA(x, y, blue)
			case d > 10 && d < 18:
				img.SetRGBA(x, y, white)
			}
		}
	}
	arrow := func(c color.RGBA, points ...image.Point) {
		path := vector.NewRasterizer(size, size)
		for i, p := range points {
			x, y := float32(float64(p.X)*scale), float32(float64(p.Y)*scale)
			if i == 0 {
				path.MoveTo(x, y)
			} else {
				path.LineTo(x, y)
			}
		}
		path.ClosePath()
		path.Draw(img, img.Rect, image.NewUniform(c), image.Point{})
	}
	arrow(white, image.Pt(33, 33), image.Pt(71, 48), image.Pt(57, 53), image.Pt(70, 66), image.Pt(62, 74), image.Pt(49, 60), image.Pt(44, 72))
	arrow(blue, image.Pt(37, 37), image.Pt(65, 48), image.Pt(53, 52), image.Pt(67, 66), image.Pt(62, 71), image.Pt(48, 56), image.Pt(44, 66))
	return img
}

func (*winBackend) ShowPointer(ctx context.Context, p Point, duration time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	flags := w.WS_EX_NOACTIVATE | w.WS_EX_LAYERED | w.WS_EX_TRANSPARENT | w.WS_EX_TOOLWINDOW | w.WS_EX_TOPMOST
	h, code := w.CreateWindowExW(flags, w.StrToPwstr("STATIC"), nil, w.WS_POPUP, int32(p.X), int32(p.Y), 1, 1, 0, 0, 0, nil)
	if h == 0 {
		return Fail("native_error", "CreateWindowExW: "+code.Error())
	}
	defer w.DestroyWindow(h)
	dpi := w.GetDpiForWindow(h)
	if dpi == 0 {
		return Fail("native_error", "GetDpiForWindow")
	}
	size := int32(80 * dpi / 96)
	dc := w.CreateCompatibleDC(0)
	if dc == 0 {
		return Fail("native_error", "CreateCompatibleDC")
	}
	defer w.DeleteDC(dc)
	info := w.BITMAPINFO{BmiHeader: w.BITMAPINFOHEADER{BiSize: uint32(unsafe.Sizeof(w.BITMAPINFOHEADER{})), BiWidth: size, BiHeight: -size, BiPlanes: 1, BiBitCount: 32}}
	var bits unsafe.Pointer
	bitmap, code := w.CreateDIBSection(dc, &info, w.DIB_RGB_COLORS, unsafe.Pointer(&bits), 0, 0)
	if bitmap == 0 {
		return Fail("native_error", "CreateDIBSection: "+code.Error())
	}
	defer w.DeleteObject(w.HGDIOBJ(bitmap))
	old := w.SelectObject(dc, w.HGDIOBJ(bitmap))
	if old == 0 {
		return Fail("native_error", "SelectObject")
	}
	defer w.SelectObject(dc, old)
	rgba := guidePixels(int(size)).Pix
	dib := unsafe.Slice((*byte)(bits), len(rgba))
	for i := 0; i < len(dib); i += 4 {
		dib[i], dib[i+1], dib[i+2], dib[i+3] = rgba[i+2], rgba[i+1], rgba[i], rgba[i+3]
	}
	blend := w.BLENDFUNCTION{SourceConstantAlpha: 255, AlphaFormat: byte(w.AC_SRC_ALPHA)}
	center := size * 32 / 80
	at := w.POINT{X: int32(math.Floor(p.X)) - center, Y: int32(math.Floor(p.Y)) - center}
	if ok, code := w.UpdateLayeredWindow(h, 0, &at, &w.SIZE{Cx: size, Cy: size}, dc, &w.POINT{}, 0, &blend, w.ULW_ALPHA); ok == 0 {
		return Fail("native_error", "UpdateLayeredWindow: "+code.Error())
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	w.ShowWindow(h, w.SW_SHOWNOACTIVATE)
	defer w.ShowWindow(h, w.SW_HIDE)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(duration):
		return nil
	}
}
