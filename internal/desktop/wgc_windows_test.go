//go:build windows && amd64

package desktop

import (
	"runtime"
	"testing"

	"github.com/deploymenttheory/go-bindings-win32/bindings/win32/graphics/direct3d"
	wr "github.com/deploymenttheory/go-bindings-win32/bindings/win32/system/winrt"
	"github.com/deploymenttheory/go-bindings-winrt/bindings/winrt/graphics"
)

// Create and close the runtime frame pool without selecting a capture target.
func TestWGCFramePool(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := wr.RoInitialize(wr.RO_INIT_MULTITHREADED); err != nil {
		t.Fatal(err)
	}
	defer wr.RoUninitialize()
	reader, err := newTextureReader(nil, direct3d.D3D_DRIVER_TYPE_WARP)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.close()
	pool, err := capturePool(reader, graphics.SizeInt32{Width: 80, Height: 60})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Release()
	if frame, err := pool.TryGetNextFrame(); err != nil || frame != nil {
		t.Fatalf("empty pool: %v %v", frame, err)
	}
	if err := closeWinRT(pool); err != nil {
		t.Fatal(err)
	}
}
