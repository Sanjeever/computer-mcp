package server

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"testing"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type visualDesktop struct {
	*fakeDesktop
	capture desktop.Capture
}

func (v *visualDesktop) CaptureWindow(context.Context, desktop.Window, desktop.Rect, int) (desktop.Capture, error) {
	return v.capture, nil
}

func TestAnnotatedSearchAndZoom(t *testing.T) {
	s, b := setup()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 500, 250)), nil); err != nil {
		t.Fatal(err)
	}
	v := &visualDesktop{b, desktop.Capture{Data: buf.Bytes(), Width: 500, Height: 250}}
	s.backend = v
	cs, _ := connectBatchTest(t, v)
	var out searchResult
	r := batchTestCall(t, cs, "computer_find", map[string]any{"annotate": true}, &out)
	if r.IsError || len(r.Content) != 3 || len(out.Matches) != 1 || out.Matches[0].Badge == nil {
		t.Fatal(out)
	}
	original := r.Content[2].(*mcp.ImageContent).Data
	marked := r.Content[1].(*mcp.ImageContent).Data
	if !bytes.Equal(original, buf.Bytes()) || bytes.Equal(marked, original) {
		t.Fatal("expected both marked and original images")
	}
	decoded, err := jpeg.Decode(bytes.NewReader(marked))
	if err != nil {
		t.Fatal(err)
	}
	badge := out.Matches[0].Badge
	_, _, blue, _ := decoded.At(int(badge.X)+2, int(badge.Y)+3).RGBA()
	if blue < 10000 {
		t.Fatal("missing blue badge")
	}
	region := desktop.Rect{X: 100, Y: 120, Width: 500, Height: 250}
	got := observe(t.Context(), s, ObserveArgs{ScreenshotOnly: true, Region: &region, Scale: 3})
	if got.err != nil || s.snapshot.ImageWidth != 1500 {
		t.Fatal(got.err)
	}
	pt, err := imagePoint(s.snapshot, desktop.Point{X: 300, Y: 60})
	if err != nil || pt.X != 200 || pt.Y != 140 {
		t.Fatal(pt, err)
	}
	requireCode(t, observe(t.Context(), s, ObserveArgs{Scale: 3}), "invalid_argument")
}
