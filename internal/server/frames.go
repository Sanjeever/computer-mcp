package server

import (
	"context"
	"errors"
	"image"
	"strings"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

// Select the source before capture. Screen requests must never turn into
// window captures (or vice versa), even when a driver rejects the request.
func selectCaptureEngine(b desktop.Backend, requested string, w *desktop.Window, screen bool) (string, error) {
	if requested == "" || requested == "wgc" || requested == "dxgi" {
		return requested, nil
	}
	if screen {
		if _, ok := b.(desktop.ScreenSampler); !ok {
			return "", desktop.Fail("unsupported_operation", "Windows screen capture")
		}
		return "gdi", nil
	}
	if _, ok := b.(desktop.WindowSampler); !ok {
		if _, gpu := b.(desktop.WindowCapture); !gpu {
			return "", desktop.Fail("unsupported_operation", "Windows window capture")
		}
	}
	if requested == "auto" && w != nil {
		kind, _ := pointerStrategy(w.ClassName, "")
		switch kind {
		case "chromium", "qt", "wpf", "game":
			return "wgc", nil
		}
		switch strings.ToLower(w.ClassName) {
		case "applicationframewindow", "windows.ui.core.corewindow", "winuidesktopwin32windowclass":
			return "wgc", nil
		}
	}
	return "print_window", nil
}

func gpuCapture(engine string) bool { return engine == "wgc" || engine == "dxgi" }

func openFrames(ctx context.Context, b desktop.Backend, engine string, w *desktop.Window, region desktop.Rect, width int) (desktop.FrameStream, error) {
	switch engine {
	case "wgc":
		if w == nil || w.Menu {
			return nil, desktop.Fail("invalid_argument", "wgc requires an application window")
		}
		source, ok := b.(desktop.WindowCapture)
		if !ok {
			return nil, desktop.Fail("unsupported_operation", "Windows Graphics Capture")
		}
		return source.OpenWindowCapture(ctx, *w, region, width)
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

// Visual waits keep the native session only until the condition settles.
func (v *visualWatch) open(ctx context.Context, b desktop.Backend, engine string, w desktop.Window, region desktop.Rect, width int) error {
	if v.stream != nil {
		if v.windowBounds != w.Bounds {
			return desktop.Fail("stale_target", "window moved during capture")
		}
		return nil
	}
	stream, err := openFrames(ctx, b, engine, &w, region, width)
	if err != nil {
		return err
	}
	v.stream = stream
	v.windowBounds = w.Bounds
	return nil
}

func (v *visualWatch) close(err *error) {
	if v.stream != nil {
		if closeErr := v.stream.Close(); closeErr != nil {
			*err = errors.Join(*err, closeErr)
		}
	}
}

func (a Step) inspectPixels(ctx context.Context, b desktop.Backend, w desktop.Window, region desktop.Rect, watch *visualWatch, visit func(*image.RGBA, desktop.Rect)) (err error) {
	if !gpuCapture(a.CaptureEngine) {
		sampler, ok := b.(desktop.WindowSampler)
		if !ok {
			return desktop.Fail("unsupported_operation", "native Windows pixel sampling")
		}
		return sampler.InspectWindow(ctx, w, region, 0, func(frame *image.RGBA) { visit(frame, region) })
	}
	if watch == nil {
		watch = &visualWatch{}
		defer watch.close(&err)
	}
	if err = watch.open(ctx, b, a.CaptureEngine, w, region, 0); err != nil {
		return err
	}
	frame, err := watch.stream.Next(ctx)
	if err != nil {
		return err
	}
	visit(frame, watch.stream.Region())
	return ctx.Err()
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
