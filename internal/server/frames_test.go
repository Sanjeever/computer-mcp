package server

import (
	"context"
	"errors"
	"image"
	"testing"
	"time"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type idleDesktop struct {
	*fakeDesktop
	expire   chan time.Time
	released chan struct{}
}

func (b *idleDesktop) CaptureExpiry() <-chan time.Time { return b.expire }
func (b *idleDesktop) ReleaseCapture()                 { b.expire = nil; close(b.released) }

func TestCaptureReleaseWhileIdle(t *testing.T) {
	_, f := setup()
	expire := make(chan time.Time, 1)
	b := &idleDesktop{fakeDesktop: f, expire: expire, released: make(chan struct{})}
	engine := newEngine(t.Context(), func() (desktop.Backend, error) { return b, nil })
	defer engine.Close()
	r := engine.call(t.Context(), "probe", func(context.Context, *state) response { return response{} })
	if r.err != nil {
		t.Fatal(r.err)
	}
	expire <- time.Now()
	select {
	case <-b.released:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not release idle device")
	}
}

type fixtureStream struct {
	rect           desktop.Rect
	frames, closes int
	err            error
}

func (f *fixtureStream) Region() desktop.Rect { return f.rect }
func (f *fixtureStream) Close() error         { f.closes++; return nil }
func (f *fixtureStream) Next(ctx context.Context) (*image.RGBA, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.frames++
	img := image.NewRGBA(image.Rect(0, 0, 80, 60))
	img.Pix[0] = byte(f.frames)
	return img, ctx.Err()
}

type frameDesktop struct {
	*fakeDesktop
	stream *fixtureStream
	opens  int
}

func (f *frameDesktop) OpenDisplay(_ context.Context, r desktop.Rect, width int) (desktop.FrameStream, error) {
	f.opens++
	f.stream.rect = r
	return f.stream, nil
}

func (f *frameDesktop) OpenWindowCapture(_ context.Context, w desktop.Window, r desktop.Rect, width int) (desktop.FrameStream, error) {
	f.opens++
	if r == w.Bounds {
		r.X += 8
		r.Width -= 16
		r.Height -= 8
	}
	f.stream.rect = r
	return f.stream, nil
}

func TestWindowEnginePreservesFrameOrigin(t *testing.T) {
	s, f := setup()
	b := &frameDesktop{fakeDesktop: f, stream: &fixtureStream{}}
	s.backend = b
	r := observe(t.Context(), s, ObserveArgs{CaptureEngine: "wgc", ScreenshotOnly: true})
	if r.err != nil || b.stream.closes != 1 || s.snapshot.CaptureMode != "window" || s.snapshot.CaptureEngine != "wgc" {
		t.Fatal(r.err)
	}
	pt, err := s.images.point(f.windows[0], desktop.Point{}, false)
	if err != nil || pt.X != -92 || pt.Y != 100 {
		t.Fatalf("wrong window origin: %+v %v", pt, err)
	}
	requireCode(t, observe(t.Context(), s, ObserveArgs{Desktop: true, CaptureEngine: "wgc"}), "invalid_argument")
	b.stream = &fixtureStream{}
	r = act(t.Context(), s, ActArgs{Step: Step{Action: "find_color", Color: "#010000", CaptureEngine: "wgc"}})
	if r.err != nil || b.stream.closes != 1 || r.value.(batchResult).Steps[0].Pixels.Point.X != -92 {
		t.Fatal(r.err)
	}
}

func TestDisplayEngineScope(t *testing.T) {
	s, f := setup()
	f.displays = []desktop.Display{{ID: "d", Bounds: f.windows[0].Bounds}}
	b := &frameDesktop{fakeDesktop: f, stream: &fixtureStream{}}
	s.backend = b
	args := ObserveArgs{Desktop: true, CaptureEngine: "dxgi"}
	r := observe(t.Context(), s, args)
	if r.err != nil || len(r.image) == 0 || s.snapshot.CaptureMode != "screen" || s.snapshot.CaptureEngine != "dxgi" || b.stream.closes != 1 {
		t.Fatal(r.err)
	}
	requireCode(t, observe(t.Context(), s, ObserveArgs{Screenshot: true, CaptureEngine: "dxgi"}), "invalid_argument")
	b.stream = &fixtureStream{}
	step := Step{Action: "wait", Until: "changed", CaptureEngine: "dxgi", Timeout: 1000}
	r = act(t.Context(), s, ActArgs{Step: step})
	if r.err != nil || b.opens != 2 || b.stream.frames != 2 || b.stream.closes != 1 {
		t.Fatal(r.err, b.opens, b.stream)
	}
	b.stream = &fixtureStream{err: errors.New("device removed")}
	if r := observe(t.Context(), s, args); !errors.Is(r.err, b.stream.err) || b.stream.closes != 1 || f.captureMode != "" {
		t.Fatal("unexpected fallback", r.err)
	}
}

func TestAutomaticCaptureSelection(t *testing.T) {
	s, f := setup()
	b := &frameDesktop{fakeDesktop: f, stream: &fixtureStream{}}
	s.backend = b
	for _, tc := range []struct{ class, engine string }{
		{"Chrome_WidgetWin_1", "wgc"}, {"Qt69QWindowIcon", "wgc"}, {"HwndWrapper[test]", "wgc"}, {"ApplicationFrameWindow", "wgc"},
		{"WindowsForms10.Window.8.app", "print_window"}, {"#32770", "print_window"}, {"Other", "print_window"},
	} {
		f.windows[0].ClassName = tc.class
		r := observe(t.Context(), s, ObserveArgs{ScreenshotOnly: true, CaptureEngine: "auto"})
		if r.err != nil || s.snapshot.CaptureEngine != tc.engine || s.snapshot.CaptureMode != "window" {
			t.Fatalf("%s: %+v %v", tc.class, s.snapshot, r.err)
		}
	}
	f.windows[0].ClassName = "Chrome_WidgetWin_1"
	r := find(t.Context(), s, FindArgs{Annotate: true, CaptureEngine: "auto"})
	if r.err != nil || r.value.(searchResult).Region.X != -92 || r.value.(searchResult).CaptureEngine != "wgc" {
		t.Fatal(r.err)
	}
	b.stream.err = errors.New("no GPU")
	f.captureMode = ""
	r = observe(t.Context(), s, ObserveArgs{VisualDiff: true, CaptureEngine: "auto"})
	if !errors.Is(r.err, b.stream.err) || f.captureMode != "" {
		t.Fatal("silent fallback", r.err)
	}
	s.backend = &transitionDesktop{fakeDesktop: f}
	r = observe(t.Context(), s, ObserveArgs{ScreenshotOnly: true, CaptureMode: "screen", CaptureEngine: "auto"})
	if r.err != nil || s.snapshot.CaptureEngine != "gdi" || f.captureMode != "screen" {
		t.Fatal(r.err)
	}
}
