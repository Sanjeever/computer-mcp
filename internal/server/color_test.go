package server

import (
	"context"
	"image"
	"image/color"
	"testing"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type pixelDesktop struct {
	*fakeDesktop
	pixels *image.RGBA
	calls  int
}

func (b *pixelDesktop) InspectWindow(_ context.Context, w desktop.Window, r desktop.Rect, width int, visit func(*image.RGBA)) error {
	if width != 0 {
		return desktop.Fail("invalid_argument", "expected native resolution")
	}
	b.calls++
	x, y := int(r.X-w.Bounds.X), int(r.Y-w.Bounds.Y)
	visit(b.pixels.SubImage(image.Rect(x, y, x+int(r.Width), y+int(r.Height))).(*image.RGBA))
	return nil
}

func TestBackgroundPixelProtocol(t *testing.T) {
	_, f := setup()
	f.windows[0].Active = false
	b := &pixelDesktop{fakeDesktop: f, pixels: image.NewRGBA(image.Rect(0, 0, 1000, 500))}
	b.pixels.SetRGBA(12, 15, color.RGBA{255, 121, 10, 255})
	b.pixels.SetRGBA(14, 17, color.RGBA{253, 120, 11, 255})
	b.pixels.SetRGBA(9, 16, color.RGBA{255, 121, 10, 255})
	cs, _ := connectBatchTest(t, b)
	crop := desktop.Rect{X: -90, Y: 110, Width: 20, Height: 12}
	var got batchResult
	r := batchTestCall(t, cs, "computer_run", map[string]any{"window_id": "w1", "steps": []any{
		map[string]any{"action": "pixel", "point": desktop.Point{X: 12, Y: 15}},
		map[string]any{"action": "find_color", "region": crop, "color": "#FF790A", "tolerance": 2},
		map[string]any{"action": "wait", "until": "color", "region": crop, "color": "#fd780b"},
		map[string]any{"action": "find_color", "color": "#ffffff"},
	}}, &got)
	if r.IsError || len(got.Steps) != 4 || len(r.Content) != 1 {
		t.Fatalf("%+v", got)
	}
	for i, want := range []int{1, 2, 1, 0} {
		hit := got.Steps[i].Pixels
		if hit == nil || hit.Count != want {
			t.Fatalf("step %d: %+v", i, hit)
		}
	}
	if p := got.Steps[1].Pixels; p.Color != "#FF790A" || *p.Point != (desktop.Point{X: -88, Y: 115}) {
		t.Fatal(p)
	}
	if got.Steps[0].Pixels.Color != "#FF790A" || got.Steps[3].Pixels.Point != nil || b.calls != 4 || f.inputs != 0 || f.captureMode != "" {
		t.Fatal(got)
	}
}

func TestColorValidation(t *testing.T) {
	s, _ := setup()
	for _, step := range []Step{
		{Action: "pixel"}, {Action: "pixel", Space: "desktop", Point: &desktop.Point{}},
		{Action: "find_color", Color: "#ZZ00AA"}, {Action: "find_color", Color: "#123456", Tolerance: 256},
		{Action: "click", Color: "#010203", Point: &desktop.Point{}},
	} {
		requireCode(t, act(t.Context(), s, ActArgs{Step: step}), "invalid_argument")
	}
	requireCode(t, act(t.Context(), s, ActArgs{Step: Step{Action: "pixel", Point: &desktop.Point{}}}), "unsupported_operation")
}
