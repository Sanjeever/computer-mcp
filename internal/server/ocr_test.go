package server

import (
	"context"
	"testing"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

func TestOCRCoordinatesAndNativeNames(t *testing.T) {
	s, b := setup()
	b.ocrSupported = true
	b.nodes = []desktop.Element{
		{ID: "row", Role: "AXRow", Bounds: desktop.Rect{X: 100, Y: 120, Width: 200, Height: 80}, Enabled: true},
		{ID: "named", Role: "AXButton", Name: "Native", Bounds: desktop.Rect{X: 100, Y: 220, Width: 200, Height: 80}},
		{ID: "secret", Role: "AXTextField", Password: true, Bounds: desktop.Rect{X: 100, Y: 320, Width: 200, Height: 80}},
	}
	b.ocr = []desktop.RecognizedText{
		{Text: "Visual label", Bounds: desktop.Rect{X: 110, Y: 15, Width: 50, Height: 15}, Confidence: .9},
		{Text: "Different", Bounds: desktop.Rect{X: 110, Y: 65, Width: 50, Height: 15}},
		{Text: "Secret", Bounds: desktop.Rect{X: 110, Y: 115, Width: 50, Height: 15}},
	}
	r := observe(context.Background(), s, ObserveArgs{Screenshot: true, OCR: true})
	if r.err != nil {
		t.Fatal(r.err)
	}
	if s.snapshot.Elements[0].OCRText != "Visual label" || s.snapshot.Elements[0].Name != "" {
		t.Fatalf("OCR did not augment row: %+v", s.snapshot.Elements[0])
	}
	if s.snapshot.Elements[1].Name != "Native" || s.snapshot.Elements[1].OCRText != "" || len(s.snapshot.OCR) != 2 {
		t.Fatal("native name replaced or password leaked")
	}
	if r := click(context.Background(), s, ClickArgs{SnapshotID: s.snapshot.ID, ElementID: "row"}); r.err != nil {
		t.Fatalf("OCR corrupted native identity validation: %v", r.err)
	}
	r = observe(context.Background(), s, ObserveArgs{Screenshot: true, OCR: true, CaptureMode: "screen"})
	if r.err != nil {
		t.Fatal(r.err)
	}
	if len(s.snapshot.OCR) == 0 || s.snapshot.Elements[0].OCRText != "" {
		t.Fatal("screen text was attributed to a potentially covered AX element")
	}
}

func TestOCRRequiresCapabilityAndImage(t *testing.T) {
	s, _ := setup()
	ctx := context.Background()
	requireCode(t, observe(ctx, s, ObserveArgs{OCR: true}), "invalid_argument")
	requireCode(t, observe(ctx, s, ObserveArgs{Screenshot: true, OCR: true}), "unsupported_operation")
}

func TestActOnOCRRegion(t *testing.T) {
	s, b := setup()
	b.ocrSupported = true
	word := desktop.RecognizedText{Text: "导出", Bounds: desktop.Rect{X: 100, Y: 10, Width: 40, Height: 20}}
	b.ocr = []desktop.RecognizedText{word}
	a := ActArgs{Step: Step{Action: "click", OCRText: "导出"}}
	r := act(t.Context(), s, a)
	if r.err != nil || b.input.Point != (desktop.Point{X: 140, Y: 140}) {
		t.Fatal(r, b.input)
	}
	b.ocr = append(b.ocr, word)
	requireCode(t, act(t.Context(), s, a), "ambiguous_target")
	if b.inputs != 1 {
		t.Fatal("ambiguous OCR click")
	}
}
