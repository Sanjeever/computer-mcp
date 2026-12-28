package desktop

import (
	"runtime"
	"strings"
	"syscall"
	"testing"

	w "github.com/zzl/go-win32api/v2/win32"
)

// Hidden, test-owned controls only. Do not take focus or touch the clipboard.
func TestHiddenEditSelection(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	library, err := syscall.LoadDLL("Msftedit.dll")
	if err != nil {
		t.Fatal(err)
	}
	defer library.Release()
	parent, code := w.CreateWindowExW(w.WS_EX_NOACTIVATE, w.StrToPwstr("STATIC"), nil, w.WS_POPUP, 0, 0, 320, 200, 0, 0, 0, nil)
	if parent == 0 {
		t.Fatal(code)
	}
	defer w.DestroyWindow(parent)
	for _, class := range []string{"EDIT", "RICHEDIT50W"} {
		h, code := w.CreateWindowExW(0, w.StrToPwstr(class), nil, w.WS_CHILD|w.WINDOW_STYLE(w.ES_MULTILINE|w.ES_AUTOVSCROLL), 0, 0, 300, 180, parent, 0, 0, nil)
		if h == 0 {
			t.Fatal(code)
		}
		initial := "left old right"
		if ok, code := w.SetWindowTextW(h, w.StrToPwstr(initial)); ok == 0 {
			t.Fatal(code)
		}
		if _, err := sendControlMessage(h, w.EM_SETSEL, 5, 8); err != nil {
			t.Fatal(err)
		}
		value := "新消息 🌍\n" + strings.Repeat("中文", 1200)
		verify, err := selectionReadback(h, value)
		if err != nil || verify == nil {
			t.Fatal(class, err)
		}
		if err := insertSelection(h, value); err != nil {
			t.Fatal(class, err)
		}
		if err := verify(); err != nil {
			t.Fatal(class, err)
		}
		got, err := controlText(h, 8192)
		if err != nil || strings.ReplaceAll(got, "\r\n", "\n") != "left "+value+" right" {
			t.Fatalf("%s selection replacement: len=%d err=%v", class, len(got), err)
		}
		if _, err := sendControlMessage(h, w.EM_UNDO, 0, 0); err != nil {
			t.Fatal(err)
		}
		got, err = controlText(h, 50)
		if err != nil || got != initial {
			t.Fatalf("%s undo: %q %v", class, got, err)
		}
		if err := verify(); err == nil {
			t.Fatal("undone edit verified as inserted")
		}
		if _, err := sendControlMessage(h, w.EM_SETSEL, 0, 0); err != nil {
			t.Fatal(err)
		}
		verify, err = selectionReadback(h, "left")
		if err != nil || verify == nil {
			t.Fatal(err)
		}
		if err := verify(); err == nil {
			t.Fatal("pre-existing substring accepted without insertion")
		}
		if err := insertSelection(h, "left"); err != nil {
			t.Fatal(err)
		}
		if err := verify(); err != nil {
			t.Fatal(err)
		}
		if class == "EDIT" {
			if _, err := sendControlMessage(h, w.EM_SETLIMITTEXT, 20, 0); err != nil {
				t.Fatal(err)
			}
			verify, err = selectionReadback(h, "larger than the remaining space")
			if err != nil || verify == nil {
				t.Fatal(err)
			}
			if err := insertSelection(h, "larger than the remaining space"); err != nil {
				t.Fatal(err)
			}
			if err := verify(); err == nil {
				t.Fatal("edit length limit was not detected")
			}
		}
		if _, err := sendControlMessage(h, w.EM_SETREADONLY, 1, 0); err != nil {
			t.Fatal(err)
		}
		if err := insertSelection(h, "x"); err == nil {
			t.Fatal(class, "read-only edit accepted input")
		}
		if w.IsWindowVisible(parent) != 0 || w.IsWindowVisible(h) != 0 {
			t.Fatal("fixture became visible")
		}
		w.DestroyWindow(h)
	}
}
