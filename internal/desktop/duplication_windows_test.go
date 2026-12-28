package desktop

import (
	"errors"
	"image"
	"runtime"
	"testing"
)

func TestDisplayCrop(t *testing.T) {
	bounds := Rect{X: -1920, Y: -50, Width: 1920, Height: 1080}
	crop, err := captureCrop(bounds, Rect{X: -1910, Y: -25, Width: 60, Height: 30})
	if err != nil || crop != image.Rect(10, 25, 70, 55) {
		t.Fatal(crop, err)
	}
	for _, bad := range []Rect{{X: -1, Width: 2, Height: 5}, {X: -20.5, Width: 1, Height: 1}} {
		if _, err := captureCrop(bounds, bad); err == nil {
			t.Fatal("invalid crop accepted")
		}
	}
}

// Enumerate output metadata only. An impossible origin must never start capture.
func TestDXGIOutputSelection(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var backend winBackend
	_, err := backend.OpenDisplay(t.Context(), Rect{X: 1 << 35, Width: 1, Height: 1}, 1)
	var e *Error
	if !errors.As(err, &e) || e.Code != "invalid_argument" {
		t.Fatalf("unexpected enumeration result: %v", err)
	}
}
