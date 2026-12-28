//go:build windows && amd64

package desktop

import (
	"os"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/deploymenttheory/go-bindings-win32/bindings/win32/graphics/direct3d"
	wr "github.com/deploymenttheory/go-bindings-win32/bindings/win32/system/winrt"
	"github.com/deploymenttheory/go-bindings-winrt/bindings/winrt/graphics"
	w "github.com/zzl/go-win32api/v2/win32"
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

// WGC needs a composited desktop. Create only our own nonactivating tool
// window beyond the virtual screen. No display capture or physical input.
func TestOffscreenWGC(t *testing.T) {
	if os.Getenv("COMPUTER_MCP_OFFSCREEN_WGC") != "1" {
		t.Skip("offscreen WGC fixture disabled")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	backend, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Close()
	type fixture struct {
		win Window
		err error
	}
	ready := make(chan fixture)
	repaint := make(chan bool)
	painted := make(chan error)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		left := w.GetSystemMetrics(w.SM_XVIRTUALSCREEN)
		h, code := w.CreateWindowExW(w.WS_EX_TOOLWINDOW|w.WS_EX_NOACTIVATE|w.WS_EX_LAYERED, w.StrToPwstr("STATIC"), nil, w.WS_POPUP, left-640, 0, 320, 180, 0, 0, 0, nil)
		if h == 0 {
			ready <- fixture{err: code}
			return
		}
		defer w.DestroyWindow(h)
		dc := w.CreateCompatibleDC(0)
		defer w.DeleteDC(dc)
		info := w.BITMAPINFO{BmiHeader: w.BITMAPINFOHEADER{BiSize: uint32(unsafe.Sizeof(w.BITMAPINFOHEADER{})), BiWidth: 320, BiHeight: -180, BiPlanes: 1, BiBitCount: 32}}
		var ptr unsafe.Pointer
		bitmap, code := w.CreateDIBSection(dc, &info, w.DIB_RGB_COLORS, unsafe.Pointer(&ptr), 0, 0)
		if bitmap == 0 {
			ready <- fixture{err: code}
			return
		}
		defer w.DeleteObject(w.HGDIOBJ(bitmap))
		old := w.SelectObject(dc, w.HGDIOBJ(bitmap))
		defer w.SelectObject(dc, old)
		data := unsafe.Slice((*uint32)(ptr), 320*180)
		for i := range data {
			data[i] = 0xffff1000
			if i%320 < 160 {
				data[i] = 0xff0010ff
			}
		}
		if ok, code := w.UpdateLayeredWindow(h, 0, &w.POINT{X: left - 640}, &w.SIZE{Cx: 320, Cy: 180}, dc, &w.POINT{}, 0, nil, w.ULW_OPAQUE); ok == 0 {
			ready <- fixture{err: code}
			return
		}
		var r w.RECT
		if ok, _ := w.GetWindowRect(h, &r); ok == 0 || r.Right >= left {
			ready <- fixture{err: Fail("native_error", "fixture placement")}
			return
		}
		w.ShowWindow(h, w.SW_SHOWNOACTIVATE)
		ready <- fixture{win: Window{ID: windowID(h), PID: os.Getpid(), Bounds: winRect(r)}}
		var msg w.MSG
		ticker := time.NewTicker(time.Millisecond * 10)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case green := <-repaint:
				for i := range data {
					if i%320 < 160 {
						if green {
							data[i] = 0xff00ff00
						} else {
							data[i] = 0xff0010ff
						}
					}
				}
				if ok, code := w.UpdateLayeredWindow(h, 0, nil, &w.SIZE{Cx: 320, Cy: 180}, dc, &w.POINT{}, 0, nil, w.ULW_OPAQUE); ok == 0 {
					painted <- code
				} else {
					painted <- nil
				}
			case <-ticker.C:
				for w.PeekMessageW(&msg, 0, 0, 0, w.PM_REMOVE) != 0 {
					w.DispatchMessageW(&msg)
				}
			}
		}
	}()
	defer func() { close(stop); <-done }()
	f := <-ready
	if f.err != nil {
		t.Fatal(f.err)
	}
	for _, tc := range []struct {
		region               Rect
		limit, width, height int
	}{
		{f.win.Bounds, 0, 320, 180},
		{Rect{X: f.win.Bounds.X + 112, Y: 22, Width: 96, Height: 48}, 48, 48, 24},
	} {
		started := time.Now()
		stream, err := backend.(WindowCapture).OpenWindowCapture(t.Context(), f.win, tc.region, tc.limit)
		if err != nil {
			t.Fatal(err)
		}
		func() {
			defer func() {
				if err := stream.Close(); err != nil {
					t.Error(err)
				}
			}()
			var first time.Time
			const samples = 6
			for i := range samples {
				img, err := stream.Next(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					first = time.Now()
				}
				left, right := img.RGBAAt(tc.width/4, tc.height/2), img.RGBAAt(tc.width*3/4, tc.height/2)
				if img.Rect.Dx() != tc.width || img.Rect.Dy() != tc.height || left.R > 50 || left.B < 200 || right.R < 200 || right.B > 50 {
					t.Fatalf("unexpected WGC image: %v left=%v right=%v", img.Rect, left, right)
				}
			}
			t.Logf("%dx%d open + first frame=%s", tc.width, tc.height, first.Sub(started))
			for _, green := range []bool{true, false} {
				repaint <- green
				if err := <-painted; err != nil {
					t.Fatal(err)
				}
				end := time.Now().Add(2 * time.Second)
				for {
					img, err := stream.Next(t.Context())
					if err != nil {
						t.Fatal(err)
					}
					left := img.RGBAAt(tc.width/4, tc.height/2)
					if green && left.G > 200 && left.B < 50 || !green && left.B > 200 && left.G < 50 {
						break
					}
					if time.Now().After(end) {
						t.Fatalf("missing WGC update, green=%v color=%v", green, left)
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
		}()
		b := backend.(*winBackend)
		if b.idleReader == nil || b.idleReader.staging != nil || b.CaptureExpiry() == nil {
			t.Fatal("capture retained pixels or lost idle device")
		}
	}
	backend.(IdleCapture).ReleaseCapture()
	if backend.(*winBackend).idleReader != nil || backend.(IdleCapture).CaptureExpiry() != nil {
		t.Fatal("device not released")
	}
}
