package server

import (
	"testing"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

func TestPopupCoordinatesAndImageHintOverMCP(t *testing.T) {
	_, b := setup()
	b.windows[0].Bounds = desktop.Rect{X: 1369, Y: 82, Width: 311, Height: 520}
	cs, _ := connectBatchTest(t, b)
	var failure batchResult
	r := batchTestCall(t, cs, "computer_act", map[string]any{"action": "click", "point": desktop.Point{X: 1469, Y: 451}}, &failure)
	if !r.IsError || failure.Failure == nil || failure.Failure.PointContext == nil || b.inputs != 0 {
		t.Fatal(failure)
	}
	hint := failure.Failure.PointContext
	if hint.Space != "window" || hint.WindowBounds != b.windows[0].Bounds || hint.IfScreenUseWindowPoint == nil || *hint.IfScreenUseWindowPoint != (desktop.Point{X: 100, Y: 369}) {
		t.Fatal(hint)
	}
	b.windows[0].Bounds = desktop.Rect{X: -8, Y: -8, Width: 1696, Height: 854}
	var snap Snapshot
	r = batchTestCall(t, cs, "computer_observe", map[string]any{"screenshot_only": true}, &snap)
	if r.IsError || snap.ImageInput == nil || snap.ImageInput.Space != "image" || snap.ImageInput.WindowID != "w1" {
		t.Fatal(snap)
	}
	var out batchResult
	r = batchTestCall(t, cs, "computer_act", map[string]any{"action": "click", "point": desktop.Point{X: 250, Y: 125}, "space": snap.ImageInput.Space, "window_id": snap.ImageInput.WindowID}, &out)
	if r.IsError || b.inputs != 1 || b.input.Point != (desktop.Point{X: 840, Y: 419}) {
		t.Fatal(out, b.input)
	}
}

func TestObscuredDragIncludesVertexAndCrop(t *testing.T) {
	_, b := setup()
	area := desktop.Rect{X: 100, Y: 110, Width: 320, Height: 200}
	b.pointErr = &desktop.Error{Code: "target_obscured", Detail: "native hit", SuggestedRegion: &area, PointContext: &desktop.PointContext{Space: "screen", Point: desktop.Point{X: 140, Y: 120}, HitRelation: "owned_popup", HitRootWindowID: "popup"}}
	cs, _ := connectBatchTest(t, b)
	var out batchResult
	r := batchTestCall(t, cs, "computer_act", map[string]any{"action": "drag", "path": []desktop.Point{{X: 240, Y: 20}, {X: 250, Y: 30}}}, &out)
	if !r.IsError || out.Failure == nil || out.Failure.PathIndex == nil || *out.Failure.PathIndex != 0 || out.Failure.PointContext.HitRelation != "owned_popup" || *out.Failure.SuggestedRegion != area || b.inputs != 0 {
		t.Fatal(out)
	}
	b.pointErr = nil
	var bad batchResult
	r = batchTestCall(t, cs, "computer_act", map[string]any{"action": "drag", "path": []desktop.Point{{X: 240, Y: 20}, {X: 1250, Y: 30}}}, &bad)
	if !r.IsError || *bad.Failure.PathIndex != 1 || b.inputs != 0 {
		t.Fatal(bad)
	}
}
