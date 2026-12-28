package desktop

import (
	"context"
	"fmt"
	"image"
	"unsafe"

	"github.com/deploymenttheory/go-bindings-win32/bindings/win32/graphics/direct3d"
	d3d "github.com/deploymenttheory/go-bindings-win32/bindings/win32/graphics/direct3d11"
	"github.com/deploymenttheory/go-bindings-win32/bindings/win32/graphics/dxgi"
	"github.com/deploymenttheory/go-bindings-win32/bindings/win32/graphics/dxgi/common"
)

// All COM references belong to the locked desktop worker. One staging texture
// is sufficient because frame acquisition and CPU readback are serialized.
type textureReader struct {
	// D3D11 device for the source adapter.
	device *d3d.ID3D11Device
	// Immediate context used for copies and maps.
	commands *d3d.ID3D11DeviceContext
	// CPU-readable crop, independent of the producer's frame lifetime.
	staging *d3d.ID3D11Texture2D
	// Dimensions of the current staging texture.
	size image.Point
}

func newTextureReader(adapter *dxgi.IDXGIAdapter, driver direct3d.D3D_DRIVER_TYPE) (*textureReader, error) {
	r := new(textureReader)
	err := d3d.D3D11CreateDevice(adapter, driver, 0, d3d.D3D11_CREATE_DEVICE_BGRA_SUPPORT, nil, d3d.D3D11_SDK_VERSION, &r.device, nil, &r.commands)
	if err != nil {
		return nil, fmt.Errorf("D3D11CreateDevice: %w", err)
	}
	return r, nil
}

func (r *textureReader) close() {
	if r.staging != nil {
		r.staging.Release()
	}
	r.commands.Release()
	r.device.Release()
}

func (r *textureReader) stage(size image.Point) error {
	if r.staging != nil && r.size == size {
		return nil
	}
	desc := d3d.D3D11_TEXTURE2D_DESC{
		Width: uint32(size.X), Height: uint32(size.Y), MipLevels: 1, ArraySize: 1, Format: common.DXGI_FORMAT_B8G8R8A8_UNORM,
		SampleDesc: common.DXGI_SAMPLE_DESC{Count: 1}, Usage: d3d.D3D11_USAGE_STAGING, CPUAccessFlags: uint32(d3d.D3D11_CPU_ACCESS_READ),
	}
	var texture *d3d.ID3D11Texture2D
	if err := r.device.CreateTexture2D(&desc, nil, &texture); err != nil {
		return fmt.Errorf("CreateTexture2D staging: %w", err)
	}
	if r.staging != nil {
		r.staging.Release()
	}
	r.staging, r.size = texture, size
	return nil
}

func (r *textureReader) read(ctx context.Context, src *d3d.ID3D11Texture2D, crop image.Rectangle, width int) (*image.RGBA, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var desc d3d.D3D11_TEXTURE2D_DESC
	src.GetDesc(&desc)
	if desc.Format != common.DXGI_FORMAT_B8G8R8A8_UNORM || desc.SampleDesc.Count != 1 {
		return nil, Fail("unsupported_operation", fmt.Sprintf("D3D11 format %d samples %d", desc.Format, desc.SampleDesc.Count))
	}
	if crop.Empty() || !crop.In(image.Rect(0, 0, int(desc.Width), int(desc.Height))) || crop.Dx()*crop.Dy() > 40_000_000 {
		return nil, Fail("invalid_argument", "invalid GPU crop or more than 40 million pixels")
	}
	if err := r.stage(crop.Size()); err != nil {
		return nil, err
	}
	box := d3d.D3D11_BOX{Left: uint32(crop.Min.X), Top: uint32(crop.Min.Y), Right: uint32(crop.Max.X), Bottom: uint32(crop.Max.Y), Back: 1}
	dst := &r.staging.ID3D11Resource
	r.commands.CopySubresourceRegion(dst, 0, 0, 0, 0, &src.ID3D11Resource, 0, &box)
	var mapped d3d.D3D11_MAPPED_SUBRESOURCE
	if err := r.commands.Map(dst, 0, d3d.D3D11_MAP_READ, 0, &mapped); err != nil {
		return nil, fmt.Errorf("Map staging texture: %w", err)
	}
	defer r.commands.Unmap(dst, 0)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pitch := int(mapped.RowPitch)
	if mapped.PData == nil || pitch < crop.Dx()*4 {
		return nil, Fail("native_error", "invalid mapped texture stride")
	}
	// A read-only mapping may have row padding. Never modify it or let it
	// escape Unmap. Downsample first when returning a smaller image.
	data := unsafe.Slice((*byte)(mapped.PData), pitch*(crop.Dy()-1)+crop.Dx()*4)
	rect := image.Rectangle{Max: crop.Size()}
	if width > 0 && (crop.Dx() > width || crop.Dy() > 2560) {
		return windowPixels(data, pitch/4, rect, width), nil
	}
	out := image.NewRGBA(rect)
	for y := range crop.Dy() {
		row := data[y*pitch:][:out.Stride]
		target := out.Pix[y*out.Stride:][:out.Stride]
		for i := 0; i < len(row); i += 4 {
			target[i], target[i+1], target[i+2], target[i+3] = row[i+2], row[i+1], row[i], 255
		}
	}
	return out, nil
}
