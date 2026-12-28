package desktop

import (
	"bytes"
	"image"
	"runtime"
	"testing"
	"unsafe"

	"github.com/deploymenttheory/go-bindings-win32/bindings/win32/graphics/direct3d"
	d3d "github.com/deploymenttheory/go-bindings-win32/bindings/win32/graphics/direct3d11"
	"github.com/deploymenttheory/go-bindings-win32/bindings/win32/graphics/dxgi/common"
)

// WARP exercises actual D3D11 copies and padded row pitches without opening
// a display, capturing personal windows or requiring a physical GPU.
func TestTextureReadback(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	r, err := newTextureReader(nil, direct3d.D3D_DRIVER_TYPE_WARP)
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	const width, height = 373, 251
	data := patternDIB(width, height)
	desc := d3d.D3D11_TEXTURE2D_DESC{Width: width, Height: height, MipLevels: 1, ArraySize: 1, Format: common.DXGI_FORMAT_B8G8R8A8_UNORM, SampleDesc: common.DXGI_SAMPLE_DESC{Count: 1}}
	init := d3d.D3D11_SUBRESOURCE_DATA{PSysMem: unsafe.Pointer(&data[0]), SysMemPitch: width * 4}
	var src *d3d.ID3D11Texture2D
	if err := r.device.CreateTexture2D(&desc, &init, &src); err != nil {
		t.Fatal(err)
	}
	defer src.Release()
	for _, tc := range []struct {
		crop  image.Rectangle
		limit int
	}{
		{image.Rect(3, 7, 244, 157), 0}, {image.Rect(3, 7, 244, 157), 70}, {image.Rect(372, 250, 373, 251), 0},
	} {
		got, err := r.read(t.Context(), src, tc.crop, tc.limit)
		if err != nil {
			t.Fatal(err)
		}
		want := windowPixels(bytes.Clone(data), width, tc.crop, tc.limit)
		if got.Bounds() != want.Bounds() {
			t.Fatal(got.Bounds(), want.Bounds())
		}
		for y := range got.Rect.Dy() {
			for x := range got.Rect.Dx() {
				if got.RGBAAt(x, y) != want.RGBAAt(x, y) {
					t.Fatalf("pixel mismatch at %d,%d", x, y)
				}
			}
		}
	}
	if _, err := r.read(t.Context(), src, image.Rect(-1, 0, 1, 1), 10); err == nil {
		t.Fatal("accepted out of bounds crop")
	}
}
