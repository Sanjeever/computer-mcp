package desktop

import (
	"bytes"
	"image"
	"testing"
)

// Synthetic top-down Windows pixels with sharp edges, gradients and arbitrary
// alpha. Keep conversion benchmarks independent of the user's desktop.
func patternDIB(w, h int) []byte {
	pixels := make([]byte, w*h*4)
	for y := range h {
		for x := range w {
			i := (y*w + x) * 4
			pixels[i], pixels[i+1], pixels[i+2], pixels[i+3] = byte(x/4), byte(y/3), byte((x/37+y/21)*71), byte(x^y)
		}
	}
	return pixels
}

func TestWindowPixelEncoding(t *testing.T) {
	for _, tc := range []struct {
		crop  image.Rectangle
		width int
	}{
		{image.Rect(0, 0, 803, 457), 803},
		{image.Rect(13, 11, 773, 451), 320},
		{image.Rect(35, 12, 802, 455), 1024},
		{image.Rect(802, 456, 803, 457), 320},
		{image.Rect(0, 0, 1, 450), 320},
	} {
		pixels := patternDIB(803, 457)
		src := image.NewRGBA(image.Rect(0, 0, tc.crop.Dx(), tc.crop.Dy()))
		for y := range tc.crop.Dy() {
			for x := range tc.crop.Dx() {
				i := ((y+tc.crop.Min.Y)*803 + x + tc.crop.Min.X) * 4
				j := y*src.Stride + x*4
				src.Pix[j], src.Pix[j+1], src.Pix[j+2], src.Pix[j+3] = pixels[i+2], pixels[i+1], pixels[i], 255
			}
		}
		want, err := encodeCapture(src, tc.width)
		if err != nil {
			t.Fatal(err)
		}
		got, err := encodeCapture(windowPixels(pixels, 803, tc.crop, tc.width), tc.width)
		if err != nil || got.Width != want.Width || got.Height != want.Height || !bytes.Equal(got.Data, want.Data) {
			t.Fatalf("JPEG mismatch crop=%v width=%d error=%v", tc.crop, tc.width, err)
		}
	}
}

func BenchmarkWindowPixels(b *testing.B) {
	for _, tc := range []struct {
		name  string
		crop  image.Rectangle
		width int
	}{
		{"full", image.Rect(0, 0, 1920, 1080), 1920},
		{"scaled", image.Rect(0, 0, 1920, 1080), 640},
		{"sample", image.Rect(0, 0, 1920, 1080), 640},
		{"crop", image.Rect(101, 35, 421, 215), 320},
	} {
		b.Run(tc.name, func(b *testing.B) {
			pixels := patternDIB(1920, 1080)
			original := bytes.Clone(pixels)
			b.ReportAllocs()
			for b.Loop() {
				b.StopTimer()
				copy(pixels, original)
				b.StartTimer()
				frame := windowPixels(pixels, 1920, tc.crop, tc.width)
				if tc.name == "sample" {
					continue
				}
				if _, err := encodeCapture(frame, tc.width); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
