package server

import (
	"context"
	"errors"
	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

func openFrames(ctx context.Context, b desktop.Backend, engine string, w *desktop.Window, region desktop.Rect, width int) (desktop.FrameStream, error) {
	switch engine {
	case "dxgi":
		source, ok := b.(desktop.DisplayCapture)
		if !ok {
			return nil, desktop.Fail("unsupported_operation", "DXGI Desktop Duplication")
		}
		return source.OpenDisplay(ctx, region, width)
	default:
		return nil, desktop.Fail("invalid_argument", "unknown capture_engine")
	}
}

func captureFrame(ctx context.Context, b desktop.Backend, engine string, w *desktop.Window, region desktop.Rect, width int) (out desktop.Capture, bounds desktop.Rect, err error) {
	stream, err := openFrames(ctx, b, engine, w, region, width)
	if err != nil {
		return out, bounds, err
	}
	defer func() {
		if closeErr := stream.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	img, err := stream.Next(ctx)
	if err != nil {
		return out, bounds, err
	}
	desktop.ReportStage(ctx, "capture_encode")
	out, err = desktop.EncodeFrame(img)
	return out, stream.Region(), err
}
