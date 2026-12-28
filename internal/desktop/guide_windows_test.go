package desktop

import (
	"context"
	"errors"
	"os"
	"runtime"
	"testing"
	"time"

	w "github.com/zzl/go-win32api/v2/win32"
)

func TestGuideShape(t *testing.T) {
	for _, size := range []int{80, 120, 160} {
		img := guidePixels(size)
		center := size * 32 / 80
		if img.RGBAAt(center, center).A != 0 || img.RGBAAt(0, 0).A != 0 {
			t.Fatal("obscured target")
		}
		ring := img.RGBAAt(center-size*14/80, center)
		if ring.B < 200 || ring.R > 40 || ring.A != 255 {
			t.Fatal("missing ring", ring)
		}
		arrow := img.RGBAAt(size*44/80, size*45/80)
		if arrow.B < 200 || arrow.R > 40 || arrow.A != 255 {
			t.Fatal("missing pointer", arrow)
		}
	}
}

func TestOffscreenPointerGuide(t *testing.T) {
	if os.Getenv("COMPUTER_MCP_OFFSCREEN_WGC") != "1" {
		t.Skip("offscreen fixture disabled")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var backend winBackend
	p := Point{X: float64(w.GetSystemMetrics(w.SM_XVIRTUALSCREEN)) - 2048, Y: 10}
	if err := backend.ShowPointer(t.Context(), p, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := backend.ShowPointer(ctx, p, 3*time.Second); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
