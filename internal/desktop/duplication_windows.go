package desktop

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"time"

	"github.com/deploymenttheory/go-bindings-win32/bindings/runtime/win32"
	"github.com/deploymenttheory/go-bindings-win32/bindings/win32/graphics/direct3d"
	d3d "github.com/deploymenttheory/go-bindings-win32/bindings/win32/graphics/direct3d11"
	"github.com/deploymenttheory/go-bindings-win32/bindings/win32/graphics/dxgi"
	"github.com/deploymenttheory/go-bindings-win32/bindings/win32/graphics/dxgi/common"
)

type duplication struct {
	// Adapter-bound device and reusable staging texture.
	reader *textureReader
	// Desktop Duplication instance for exactly one output.
	output *dxgi.IDXGIOutputDuplication
	// Requested desktop coordinates.
	region Rect
	// Coordinates within the output texture.
	crop image.Rectangle
	// Maximum image width, zero for native resolution.
	width int
	// Latest owned frame for unchanged desktops.
	last *image.RGBA
}

func captureCrop(bounds, region Rect) (image.Rectangle, error) {
	if !region.Valid() || region.X != math.Trunc(region.X) || region.Y != math.Trunc(region.Y) || region.Width != math.Trunc(region.Width) || region.Height != math.Trunc(region.Height) || region.Width*region.Height > 40_000_000 {
		return image.Rectangle{}, Fail("invalid_argument", "GPU capture requires whole pixels and at most 40 million pixels")
	}
	min := image.Pt(int(region.X-bounds.X), int(region.Y-bounds.Y))
	crop := image.Rectangle{Min: min, Max: min.Add(image.Pt(int(region.Width), int(region.Height)))}
	if !crop.In(image.Rect(0, 0, int(bounds.Width), int(bounds.Height))) {
		return image.Rectangle{}, Fail("invalid_argument", "capture region exceeds source bounds")
	}
	return crop, nil
}

func (b *winBackend) OpenDisplay(ctx context.Context, region Rect, width int) (FrameStream, error) {
	var raw *win32.IUnknown
	if err := dxgi.CreateDXGIFactory1(&dxgi.IID_IDXGIFactory1, &raw); err != nil {
		return nil, fmt.Errorf("CreateDXGIFactory1: %w", err)
	}
	factory := win32.Cast[dxgi.IDXGIFactory1](raw)
	defer factory.Release()
	for i := uint32(0); ; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var adapter *dxgi.IDXGIAdapter1
		err := factory.EnumAdapters1(i, &adapter)
		if errors.Is(err, win32.HRESULT(dxgi.DXGI_ERROR_NOT_FOUND)) {
			return nil, Fail("invalid_argument", "DXGI requires a crop on one attached display")
		}
		if err != nil {
			return nil, fmt.Errorf("EnumAdapters1: %w", err)
		}
		stream, err := duplicateAdapter(ctx, &adapter.IDXGIAdapter, region, width)
		adapter.Release()
		if err != nil {
			return nil, err
		}
		if stream != nil {
			return stream, nil
		}
	}
}

func duplicateAdapter(ctx context.Context, adapter *dxgi.IDXGIAdapter, region Rect, width int) (*duplication, error) {
	for i := uint32(0); ; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var output *dxgi.IDXGIOutput
		err := adapter.EnumOutputs(i, &output)
		if errors.Is(err, win32.HRESULT(dxgi.DXGI_ERROR_NOT_FOUND)) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("EnumOutputs: %w", err)
		}
		desc, err := output.GetDesc()
		if err != nil {
			output.Release()
			return nil, fmt.Errorf("GetDesc: %w", err)
		}
		r := desc.DesktopCoordinates
		bounds := Rect{X: float64(r.Left), Y: float64(r.Top), Width: float64(r.Right - r.Left), Height: float64(r.Bottom - r.Top)}
		if desc.AttachedToDesktop == 0 || !bounds.Contains(Point{X: region.X, Y: region.Y}) {
			output.Release()
			continue
		}
		defer output.Release()
		if desc.Rotation != common.DXGI_MODE_ROTATION_IDENTITY && desc.Rotation != common.DXGI_MODE_ROTATION_UNSPECIFIED {
			return nil, Fail("unsupported_operation", "DXGI capture requires an unrotated display")
		}
		crop, err := captureCrop(bounds, region)
		if err != nil {
			return nil, err
		}
		out, err := win32.QueryInterface[dxgi.IDXGIOutput1](output, &dxgi.IID_IDXGIOutput1)
		if err != nil {
			return nil, fmt.Errorf("IDXGIOutput1: %w", err)
		}
		defer out.Release()
		reader, err := newTextureReader(adapter, direct3d.D3D_DRIVER_TYPE_UNKNOWN)
		if err != nil {
			return nil, err
		}
		stream := &duplication{reader: reader, region: region, crop: crop, width: width}
		if err := out.DuplicateOutput(&reader.device.IUnknown, &stream.output); err != nil {
			reader.close()
			return nil, fmt.Errorf("DuplicateOutput: %w", err)
		}
		return stream, nil
	}
}

func (d *duplication) Region() Rect { return d.region }
func (d *duplication) Close() error {
	d.output.Release()
	d.reader.close()
	return nil
}

func (d *duplication) Next(ctx context.Context) (frame *image.RGBA, err error) {
	ReportStage(ctx, "dxgi_acquire")
	deadline := time.Now().Add(2 * time.Second)
	var info dxgi.DXGI_OUTDUPL_FRAME_INFO
	var resource *dxgi.IDXGIResource
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		err = d.output.AcquireNextFrame(20, &info, &resource)
		if !errors.Is(err, win32.HRESULT(dxgi.DXGI_ERROR_WAIT_TIMEOUT)) {
			break
		}
		if d.last != nil {
			return d.last, ctx.Err()
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("AcquireNextFrame: %w", err)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("AcquireNextFrame: %w", err)
	}
	defer func() {
		if release := d.output.ReleaseFrame(); release != nil {
			err = errors.Join(err, fmt.Errorf("ReleaseFrame: %w", release))
		}
	}()
	defer resource.Release()
	texture, err := win32.QueryInterface[d3d.ID3D11Texture2D](resource, &d3d.IID_ID3D11Texture2D)
	if err != nil {
		return nil, fmt.Errorf("DXGI texture: %w", err)
	}
	defer texture.Release()
	ReportStage(ctx, "dxgi_readback")
	d.last, err = d.reader.read(ctx, texture, d.crop, d.width)
	return d.last, err
}
