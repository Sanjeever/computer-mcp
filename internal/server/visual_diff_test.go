package server

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestVisualDiffPatchOverMCP(t *testing.T) {
	_, f := setup()
	parent := image.NewRGBA(image.Rect(0, 0, 540, 300))
	b := &sampledWindow{fakeDesktop: f, frame: parent.SubImage(image.Rect(8, 5, 508, 255)).(*image.RGBA)}
	cs, _ := connectBatchTest(t, b)
	args := map[string]any{"visual_diff": true}
	var first, still, patch Snapshot
	r := batchTestCall(t, cs, "computer_observe", args, &first)
	if r.IsError || len(r.Content) != 2 || first.VisualDiff.Status != "baseline" || first.ImageWidth != 500 || f.calls != 0 {
		t.Fatal(first)
	}
	parent.SetRGBA(2, 20, color.RGBA{R: 1, A: 255})
	r = batchTestCall(t, cs, "computer_observe", args, &still)
	if r.IsError || len(r.Content) != 1 || still.ImageWidth != 0 || still.VisualDiff.Status != "unchanged" || still.VisualDiff.BaseID != first.ID {
		t.Fatal(still)
	}
	parent.SetRGBA(48, 25, color.RGBA{G: 1, A: 255})
	r = batchTestCall(t, cs, "computer_observe", args, &patch)
	if r.IsError || len(r.Content) != 2 {
		t.Fatal(r)
	}
	d := patch.VisualDiff
	if d.Status != "changed" || d.BaseID != still.ID || d.ChangedPixels != 1 || d.ChangedRatio != 1.0/125000 || *d.Changes != (desktop.Rect{X: 40, Y: 20, Width: 1, Height: 1}) || d.Patch.X != 28 || d.Patch.Y != 8 {
		t.Fatal(d)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(r.Content[1].(*mcp.ImageContent).Data))
	if err != nil || cfg.Width != 25 || cfg.Height != 25 {
		t.Fatal(cfg, err)
	}
	var out batchResult
	r = batchTestCall(t, cs, "computer_act", map[string]any{"action": "click", "point": desktop.Point{X: 12, Y: 12}, "space": "image"}, &out)
	if r.IsError || b.input.Point != (desktop.Point{X: -20, Y: 140}) {
		t.Fatal(out, b.input)
	}
	var same Snapshot
	r = batchTestCall(t, cs, "computer_observe", args, &same)
	if r.IsError || same.VisualDiff.Status != "unchanged" {
		t.Fatal(same)
	}
}

func TestVisualDiffIndependentViewsAndFailure(t *testing.T) {
	s, f := setup()
	b := &sampledWindow{fakeDesktop: f, frame: image.NewRGBA(image.Rect(0, 0, 80, 60))}
	s.backend = b
	f.windows = append(f.windows, desktop.Window{ID: "other", Bounds: f.windows[0].Bounds})
	a := ObserveArgs{WindowID: "w1", VisualDiff: true}
	get := func(status string) *Snapshot {
		t.Helper()
		r := observe(t.Context(), s, a)
		if r.err != nil || s.snapshot.VisualDiff.Status != status {
			t.Fatal(status, r.err, s.snapshot)
		}
		return s.snapshot
	}
	first := get("baseline")
	a.WindowID = "other"
	get("baseline")
	a.WindowID = "w1"
	b.failure = errors.New("device lost")
	if r := observe(t.Context(), s, a); !errors.Is(r.err, b.failure) {
		t.Fatal(r)
	}
	b.failure = nil
	if got := get("unchanged"); got.VisualDiff.BaseID != first.ID {
		t.Fatal(got.VisualDiff)
	}
	f.windows[0].Bounds.X += 7
	get("baseline")
	a.OCR = true
	requireCode(t, observe(t.Context(), s, a), "invalid_argument")
}

func TestDesktopVisualDiffCoordinates(t *testing.T) {
	s, f := setup()
	f.displays = []desktop.Display{{ID: "left", Bounds: desktop.Rect{X: -1280, Width: 1280, Height: 720}}}
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	s.backend = &transitionDesktop{fakeDesktop: f, sample: func() (*image.RGBA, error) { return img, nil }}
	a := ObserveArgs{Desktop: true, VisualDiff: true}
	if r := observe(t.Context(), s, a); r.err != nil {
		t.Fatal(r.err)
	}
	img.SetRGBA(639, 359, color.RGBA{R: 200, A: 255})
	if r := observe(t.Context(), s, a); r.err != nil || s.snapshot.ImageWidth != 13 {
		t.Fatal(r)
	}
	point, err := imagePoint(s.desktopImage, desktop.Point{X: 12, Y: 12})
	if err != nil || point.X != -2 || point.Y != 718 {
		t.Fatal(point, err)
	}
	f.displays[0].ID = "replaced"
	if r := observe(t.Context(), s, a); r.err != nil || s.snapshot.VisualDiff.Status != "baseline" {
		t.Fatal(r)
	}
}

func BenchmarkVisualDiff(b *testing.B) {
	for _, kind := range []string{"full", "unchanged", "small_patch"} {
		b.Run(kind, func(b *testing.B) {
			img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
			for i := range img.Pix {
				img.Pix[i] = byte(i / 17)
			}
			var history frameHistory
			source := frameBase{region: desktop.Rect{Width: 1920, Height: 1080}}
			base := source
			if _, err := history.compare(context.Background(), &base, img, &Snapshot{}); err != nil {
				b.Fatal(err)
			}
			history.remember(base)
			b.ReportAllocs()
			var size int
			for b.Loop() {
				if kind == "full" {
					history = nil
				}
				if kind == "small_patch" {
					img.Pix[100*img.Stride+400] ^= 255
				}
				next := source
				data, err := history.compare(b.Context(), &next, img, &Snapshot{})
				if err != nil {
					b.Fatal(err)
				}
				history.remember(next)
				size = len(data)
			}
			b.ReportMetric(float64(size), "JPEG-bytes/op")
		})
	}
}
