package server

import (
	"image"
	"image/color"
	"testing"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

func TestTemplateSession(t *testing.T) {
	_, f := setup()
	b := &pixelDesktop{fakeDesktop: f, pixels: image.NewRGBA(image.Rect(0, 0, 1000, 500))}
	stamp := func(x, y int, r byte) {
		for i := range 4 {
			b.pixels.SetRGBA(x+i, y+i, color.RGBA{R: r, G: 100, B: byte(i * 50), A: 255})
		}
	}
	stamp(3, 5, 200)
	cs, _ := connectBatchTest(t, b)
	var got batchResult
	r := batchTestCall(t, cs, "computer_act", map[string]any{"action": "save_template", "template_id": "icon", "region": desktop.Rect{X: -97, Y: 105, Width: 4, Height: 4}}, &got)
	if r.IsError || len(got.Steps) != 1 || got.Steps[0].Template.Bounds.X != -97 {
		t.Fatal(got)
	}
	b.pixels = image.NewRGBA(b.pixels.Bounds())
	stamp(996, 496, 201)
	var out batchResult
	r = batchTestCall(t, cs, "computer_run", map[string]any{"steps": []any{
		map[string]any{"action": "find_image", "template_id": "icon"},
		map[string]any{"action": "wait", "until": "image", "template_id": "icon", "tolerance": 1},
		map[string]any{"action": "click", "template_id": "icon", "tolerance": 1},
	}}, &out)
	if r.IsError || len(out.Steps) != 3 || out.Steps[0].Template.Bounds != nil || out.Steps[1].Template.Bounds.X != 896 || f.input.Point != (desktop.Point{X: 898, Y: 598}) || f.inputs != 1 {
		t.Fatalf("%+v %+v", out, f.input)
	}
	stamp(40, 50, 200)
	var stop batchResult
	r = batchTestCall(t, cs, "computer_act", map[string]any{"action": "click", "template_id": "icon", "tolerance": 1}, &stop)
	if !r.IsError || stop.Failure.Code != "ambiguous_target" || !stop.Steps[0].Template.Multiple || f.inputs != 1 {
		t.Fatal(stop)
	}
}

func TestTemplateBoundsAndEviction(t *testing.T) {
	s, f := setup()
	s.backend = &pixelDesktop{fakeDesktop: f, pixels: image.NewRGBA(image.Rect(0, 0, 1000, 500))}
	a := ActArgs{Step: Step{Action: "save_template", Region: &desktop.Rect{X: 5, Y: 110, Width: 4, Height: 5}}}
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"} {
		a.TemplateID = id
		if r := act(t.Context(), s, a); r.err != nil {
			t.Fatal(r.err)
		}
	}
	a.TemplateID = "a"
	a.Action = "find_image"
	requireCode(t, act(t.Context(), s, a), "stale_target")
	a.Action = "save_template"
	a.Region.Width = 257
	requireCode(t, act(t.Context(), s, a), "invalid_argument")
	a.Action = "click"
	a.Target = Target{Name: "Save"}
	requireCode(t, act(t.Context(), s, a), "invalid_argument")
}

func TestTemplateMatchesAcrossScales(t *testing.T) {
	s, f := setup()
	frame := image.NewRGBA(image.Rect(0, 0, 1000, 500))
	s.backend = &pixelDesktop{fakeDesktop: f, pixels: frame}
	stamp := func(x, y int, levels []uint8) {
		for j, g := range levels {
			for i, r := range levels {
				frame.SetRGBA(x+i, y+j, color.RGBA{R: r, G: g, B: 90, A: 255})
			}
		}
	}
	stamp(10, 10, []uint8{0, 200})
	s.templates = []visualTemplate{newTemplate("icon", frame.SubImage(image.Rect(10, 10, 12, 12)).(*image.RGBA))}
	stamp(510, 220, []uint8{0, 50, 150, 200})
	step := Step{Action: "click", TemplateID: "icon", TemplateScales: []float64{1, 2}, Tolerance: 1}
	requireCode(t, act(t.Context(), s, ActArgs{Step: step}), "ambiguous_target")
	if f.inputs != 0 {
		t.Fatal("two different matches dispatched")
	}
	step.TemplateScales = []float64{2, 2.01}
	r := act(t.Context(), s, ActArgs{Step: step})
	if r.err != nil || f.inputs != 1 || f.input.Point != (desktop.Point{X: 412, Y: 322}) {
		t.Fatal(r.err, f.input)
	}
	match := r.value.(batchResult).Steps[0].Template
	if match.Scale != 2 || match.Bounds.Width != 4 || match.Multiple {
		t.Fatal(match)
	}
	for _, invalid := range [][]float64{{}, {0.25}, {3.1}, {1, 2, 3, 1, 2, 3, 1, 2, 3}} {
		step.TemplateScales = invalid
		requireCode(t, act(t.Context(), s, ActArgs{Step: step}), "invalid_argument")
	}
}

func TestVisualMatchPreservesBackgroundRoute(t *testing.T) {
	s, f := setup()
	w := &f.windows[0]
	w.Active = false
	w.ClassName = "WindowsForms10.Window.8.app"
	f.ocrSupported = true
	f.ocr = []desktop.RecognizedText{{Text: "Save", Bounds: desktop.Rect{X: 10, Y: 5, Width: 20, Height: 10}}}
	messages := &messageDesktop{fakeDesktop: f}
	frames := &frameDesktop{fakeDesktop: f, stream: &fixtureStream{}}
	s.backend = struct {
		*frameDesktop
		desktop.BackgroundBackend
	}{frames, messages}
	step := Step{WindowSelector: WindowSelector{WindowID: w.ID}, Action: "click", OCRText: "Save"}
	if r := act(t.Context(), s, ActArgs{Step: step}); r.err != nil || f.input.Point != (desktop.Point{X: -60, Y: 120}) {
		t.Fatal(r.err, f.input)
	}
	needle := image.NewRGBA(image.Rect(0, 0, 1, 1))
	needle.Pix[0] = 1
	s.templates = []visualTemplate{newTemplate("button", needle)}
	step.OCRText = ""
	step.TemplateID = "button"
	step.CaptureEngine = "wgc"
	if r := act(t.Context(), s, ActArgs{Step: step}); r.err != nil || f.input.Point != (desktop.Point{X: -92, Y: 100}) {
		t.Fatal(r.err, f.input)
	}
	step.CaptureEngine = "dxgi"
	frames.stream = &fixtureStream{}
	requireCode(t, act(t.Context(), s, ActArgs{Step: step}), "not_active")
	if messages.dispatched != 2 || f.inputs != 0 {
		t.Fatal("unexpected background or physical input")
	}
}

func BenchmarkFindTemplate(b *testing.B) {
	data := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	data.SetRGBA(1900, 1050, color.RGBA{R: 255, A: 255})
	template := newTemplate("icon", data.SubImage(image.Rect(1888, 1048, 1920, 1080)).(*image.RGBA))
	b.ReportAllocs()
	for b.Loop() {
		got := template.search(b.Context(), data, desktop.Rect{}, 0)
		if got.Bounds == nil || got.Bounds.X != 1888 || got.Multiple {
			b.Fatal(got)
		}
	}
}
