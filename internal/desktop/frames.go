package desktop

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"time"
)

// A FrameStream is scoped to one observation or wait. A quiet source may
// supply its last complete frame again. All calls stay on the desktop worker.
type FrameStream interface {
	Region() Rect
	Next(context.Context) (*image.RGBA, error)
	Close() error
}

type DisplayCapture interface {
	OpenDisplay(context.Context, Rect, int) (FrameStream, error)
}

type WindowCapture interface {
	OpenWindowCapture(context.Context, Window, Rect, int) (FrameStream, error)
}

// IdleCapture lets the engine release cached native devices on the same
// locked thread as acquisition. A nil channel means there is nothing to free.
type IdleCapture interface {
	CaptureExpiry() <-chan time.Time
	ReleaseCapture()
}

func EncodeFrame(img image.Image) (Capture, error) {
	var output bytes.Buffer
	if err := jpeg.Encode(&output, img, &jpeg.Options{Quality: 80}); err != nil {
		return Capture{}, err
	}
	return Capture{Data: output.Bytes(), Width: img.Bounds().Dx(), Height: img.Bounds().Dy()}, nil
}
