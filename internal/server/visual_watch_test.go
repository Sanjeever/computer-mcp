package server

import (
	"context"
	"errors"
	"image"
	"testing"
	"time"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type sampledWindow struct {
	*fakeDesktop
	frame   *image.RGBA
	crop    desktop.Rect
	failure error
}

func (b *sampledWindow) InspectWindow(_ context.Context, _ desktop.Window, r desktop.Rect, _ int, visit func(*image.RGBA)) error {
	if b.failure != nil {
		return b.failure
	}
	b.crop = r
	visit(b.frame)
	return nil
}

func TestWatchBorrowedPixels(t *testing.T) {
	s, f := setup()
	whole := image.NewRGBA(image.Rect(0, 0, 90, 40))
	b := &sampledWindow{fakeDesktop: f, frame: whole.SubImage(image.Rect(4, 2, 10, 8)).(*image.RGBA)}
	s.backend = b
	area := desktop.Rect{X: -10, Y: 130, Width: 6, Height: 6}
	a := Step{Action: "wait", Until: "changed", Region: &area}
	var watch visualWatch
	var result batchStepResult
	poll := func(want bool) {
		t.Helper()
		ok, err := a.poll(t.Context(), s, &result, &watch)
		if err != nil || ok != want || b.crop != area || f.captureMode != "" {
			t.Fatalf("match=%t region=%+v capture=%s err=%v", ok, b.crop, f.captureMode, err)
		}
	}
	poll(false)
	// Row padding can contain other controls. It must not change this watch.
	whole.Pix[whole.PixOffset(11, 2)] = 77
	poll(false)
	whole.Pix[whole.PixOffset(6, 4)] = 1
	poll(true)
	a.Until = "stable"
	watch.since = time.Now().Add(-time.Second)
	poll(true)
	b.frame = image.NewRGBA(image.Rect(0, 0, 4, 9))
	poll(false)
	b.failure = errors.New("capture interrupted")
	if _, err := a.poll(t.Context(), s, &result, &watch); !errors.Is(err, b.failure) {
		t.Fatal(err)
	}
}

func TestWorkflowCroppedCheckpoint(t *testing.T) {
	s, f := setup()
	a := Step{Action: "screenshot", Region: &desktop.Rect{X: 1, Y: 123, Width: 250, Height: 100}}
	r := act(t.Context(), s, ActArgs{Step: a})
	if r.err != nil || s.snapshot.Region != *a.Region || f.calls != 0 {
		t.Fatal(r)
	}
	a.Region.Y = 0
	requireCode(t, act(t.Context(), s, ActArgs{Step: a}), "invalid_argument")
	a.Action = "wait"
	a.Until = "changed"
	requireCode(t, act(t.Context(), s, ActArgs{Step: a}), "invalid_argument")
}

func BenchmarkVisualCompare(b *testing.B) {
	frame := image.NewRGBA(image.Rect(0, 0, 640, 360))
	var watch visualWatch
	watch.compare(frame)
	b.ReportAllocs()
	for b.Loop() {
		if watch.compare(frame) {
			b.Fatal("identical frame changed")
		}
	}
}
