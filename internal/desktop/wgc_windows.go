//go:build windows && amd64

package desktop

import (
	"context"
	"errors"
	"fmt"
	"image"
	"time"
	"unsafe"

	"github.com/deploymenttheory/go-bindings-win32/bindings/runtime/win32"
	wf "github.com/deploymenttheory/go-bindings-win32/bindings/win32/foundation"
	"github.com/deploymenttheory/go-bindings-win32/bindings/win32/graphics/direct3d"
	d3d "github.com/deploymenttheory/go-bindings-win32/bindings/win32/graphics/direct3d11"
	"github.com/deploymenttheory/go-bindings-win32/bindings/win32/graphics/dxgi"
	wr "github.com/deploymenttheory/go-bindings-win32/bindings/win32/system/winrt"
	interop "github.com/deploymenttheory/go-bindings-win32/bindings/win32/system/winrt/direct3d11"
	access "github.com/deploymenttheory/go-bindings-win32/bindings/win32/system/winrt/graphics/capture"
	"github.com/deploymenttheory/go-bindings-winrt/bindings/runtime/winrt"
	"github.com/deploymenttheory/go-bindings-winrt/bindings/winrt/foundation"
	"github.com/deploymenttheory/go-bindings-winrt/bindings/winrt/graphics"
	"github.com/deploymenttheory/go-bindings-winrt/bindings/winrt/graphics/capture"
	"github.com/deploymenttheory/go-bindings-winrt/bindings/winrt/graphics/directx"
	rt3d "github.com/deploymenttheory/go-bindings-winrt/bindings/winrt/graphics/directx/direct3d11"
	w "github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/sys/windows"
)

type graphicsCapture struct {
	// Backend that can reuse the device after this capture session ends.
	owner *winBackend
	// D3D11 readback state for this request.
	reader *textureReader
	// Native producer, closed before releasing its pool.
	session *capture.IGraphicsCaptureSession
	// Free-threaded producer, polled only by the desktop worker.
	pool *capture.IDirect3D11CaptureFramePool
	// Expected native content size, independent of the crop.
	size graphics.SizeInt32
	// Exact window at session start.
	target Window
	// Returned desktop coordinates, excluding invisible frame margins.
	region Rect
	// Crop inside the WGC source texture.
	crop image.Rectangle
	// Requested maximum width.
	width int
	// Last completed readback. Static windows may stop producing frames.
	last *image.RGBA
}

func closeWinRT(obj win32.Unknown) error {
	closer, err := win32.QueryInterface[foundation.IClosable](obj, &foundation.IID_IClosable)
	if err != nil {
		return err
	}
	defer closer.Release()
	return closer.Close()
}

func (g *graphicsCapture) Close() error {
	var err error
	if g.session != nil {
		err = closeWinRT(g.session)
		g.session.Release()
	}
	if g.pool != nil {
		err = errors.Join(err, closeWinRT(g.pool))
		g.pool.Release()
	}
	if g.reader != nil && g.last != nil && err == nil {
		// Never retain captured pixels or a running session between tools.
		g.reader.staging.Release()
		g.reader.staging = nil
		g.owner.idleReader = g.reader
		g.owner.readerExpiry = time.After(10 * time.Second)
	} else if g.reader != nil {
		g.reader.close()
	}
	g.last = nil
	wr.RoUninitialize()
	return err
}

func capturePool(reader *textureReader, size graphics.SizeInt32) (*capture.IDirect3D11CaptureFramePool, error) {
	device, err := win32.QueryInterface[dxgi.IDXGIDevice](reader.device, &dxgi.IID_IDXGIDevice)
	if err != nil {
		return nil, err
	}
	defer device.Release()
	var inspectable *wr.IInspectable
	if err = interop.CreateDirect3D11DeviceFromDXGIDevice(device, &inspectable); err != nil {
		return nil, err
	}
	defer inspectable.Release()
	native, err := win32.QueryInterface[rt3d.IDirect3DDevice](inspectable, &rt3d.IID_IDirect3DDevice)
	if err != nil {
		return nil, err
	}
	defer native.Release()
	factory, err := capture.Direct3D11CaptureFramePoolStatics2()
	if err != nil {
		return nil, err
	}
	defer factory.Release()
	return factory.CreateFreeThreaded(native, directx.DirectXPixelFormatB8G8R8A8UIntNormalized, 2, size)
}

func captureItem(h w.HWND) (*capture.IGraphicsCaptureItem, error) {
	factory, err := winrt.GetActivationFactory("Windows.Graphics.Capture.GraphicsCaptureItem", &access.IID_IGraphicsCaptureItemInterop)
	if err != nil {
		return nil, err
	}
	defer factory.Release()
	var result *win32.IUnknown
	if err := win32.Cast[access.IGraphicsCaptureItemInterop](factory).CreateForWindow(wf.HWND(h), &capture.IID_IGraphicsCaptureItem, &result); err != nil {
		return nil, fmt.Errorf("CreateForWindow: %w", err)
	}
	return win32.Cast[capture.IGraphicsCaptureItem](result), nil
}

func graphicsBounds(h w.HWND, target Rect, size graphics.SizeInt32) (Rect, error) {
	if size.Width <= 0 || size.Height <= 0 {
		return Rect{}, Fail("native_error", fmt.Sprintf("WGC returned an empty frame size (%dx%d)", size.Width, size.Height))
	}
	if int64(size.Width)*int64(size.Height) > 40_000_000 {
		return Rect{}, Fail("invalid_argument", "WGC frame exceeds 40 million pixels")
	}
	if target.Width == float64(size.Width) && target.Height == float64(size.Height) {
		return target, nil
	}
	var rect w.RECT
	if err := windows.DwmGetWindowAttribute(windows.HWND(h), windows.DWMWA_EXTENDED_FRAME_BOUNDS, unsafe.Pointer(&rect), uint32(unsafe.Sizeof(rect))); err != nil {
		return Rect{}, err
	}
	bounds := winRect(rect)
	if bounds.Width != float64(size.Width) || bounds.Height != float64(size.Height) {
		return Rect{}, Fail("stale_target", "WGC frame does not match window or DWM bounds")
	}
	return bounds, nil
}

func (b *winBackend) OpenWindowCapture(ctx context.Context, target Window, region Rect, width int) (stream FrameStream, err error) {
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	h, err := hwnd(target.ID)
	if err != nil {
		return nil, err
	}
	if err = wr.RoInitialize(wr.RO_INIT_MULTITHREADED); err != nil {
		return nil, err
	}
	g := &graphicsCapture{owner: b, target: target, region: region, width: width}
	defer func() {
		if err != nil {
			err = errors.Join(err, g.Close())
		}
	}()
	item, err := captureItem(h)
	if err != nil {
		return nil, err
	}
	defer item.Release()
	g.size, err = item.Size()
	if err != nil {
		return nil, err
	}
	bounds, err := graphicsBounds(h, target.Bounds, g.size)
	if err != nil {
		return nil, err
	}
	if region == target.Bounds {
		g.region = bounds
	}
	g.crop, err = captureCrop(bounds, g.region)
	if err != nil {
		return nil, err
	}
	if b.idleReader != nil {
		g.reader = b.idleReader
		b.idleReader, b.readerExpiry = nil, nil
	} else {
		g.reader, err = newTextureReader(nil, direct3d.D3D_DRIVER_TYPE_HARDWARE)
		if err != nil {
			return nil, err
		}
	}
	g.pool, err = capturePool(g.reader, g.size)
	if err != nil {
		return nil, fmt.Errorf("CreateFreeThreaded: %w", err)
	}
	g.session, err = g.pool.CreateCaptureSession(item)
	if err != nil {
		return nil, fmt.Errorf("CreateCaptureSession: %w", err)
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = g.session.StartCapture(); err != nil {
		return nil, fmt.Errorf("StartCapture: %w", err)
	}
	return g, nil
}

func (g *graphicsCapture) Region() Rect { return g.region }
func (g *graphicsCapture) validateWindow() error {
	h, err := hwnd(g.target.ID)
	if err != nil {
		return err
	}
	var rect w.RECT
	if ok, _ := w.GetWindowRect(h, &rect); ok == 0 || winRect(rect) != g.target.Bounds || w.IsIconic(h) != 0 || w.IsWindowVisible(h) == 0 {
		return Fail("stale_target", "window changed during WGC capture")
	}
	return nil
}

func (g *graphicsCapture) Next(ctx context.Context) (img *image.RGBA, err error) {
	defer func() {
		if err != nil {
			g.last = nil
		}
	}()
	ReportStage(ctx, "wgc_frame")
	deadline := time.Now().Add(2 * time.Second)
	var frame *capture.IDirect3D11CaptureFrame
	for {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		frame, err = g.pool.TryGetNextFrame()
		if err != nil {
			return nil, fmt.Errorf("TryGetNextFrame: %w", err)
		}
		if frame != nil {
			break
		}
		// A wait already throttles polling. Only the first frame requires
		// blocking here. Never reuse prior pixels across capture requests.
		if g.last != nil {
			if err := g.validateWindow(); err != nil {
				return nil, err
			}
			return g.last, ctx.Err()
		}
		if time.Now().After(deadline) {
			return nil, Fail("native_error", "WGC frame unavailable after 2 seconds")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
	defer frame.Release()
	defer func() {
		if e := closeWinRT(frame); e != nil {
			err = errors.Join(err, e)
		}
	}()
	size, err := frame.ContentSize()
	if err != nil {
		return nil, err
	}
	if err := g.validateWindow(); err != nil {
		return nil, err
	}
	if size != g.size {
		return nil, Fail("stale_target", "window changed during WGC capture")
	}
	surface, err := frame.Surface()
	if err != nil {
		return nil, err
	}
	defer surface.Release()
	native, err := win32.QueryInterface[interop.IDirect3DDxgiInterfaceAccess](surface, &interop.IID_IDirect3DDxgiInterfaceAccess)
	if err != nil {
		return nil, err
	}
	defer native.Release()
	var raw *win32.IUnknown
	if err = native.GetInterface(&d3d.IID_ID3D11Texture2D, &raw); err != nil {
		return nil, err
	}
	defer raw.Release()
	ReportStage(ctx, "wgc_readback")
	img, err = g.reader.read(ctx, win32.Cast[d3d.ID3D11Texture2D](raw), g.crop, g.width)
	if err == nil {
		g.last = img
	}
	return img, err
}
