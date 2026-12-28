package desktop

import (
	"context"
	"fmt"
	"syscall"
	"unsafe"

	w "github.com/zzl/go-win32api/v2/win32"
)

func clipboardFailure(op string, code w.WIN32_ERROR) error {
	return Fail("native_error", fmt.Sprintf("%s: %v (%d)", op, code, code))
}

// Keep ownership on a message-only window. EmptyClipboard with a null owner
// prevents SetClipboardData from transferring the new memory to Windows.
func withClipboard(fn func() error) (err error) {
	owner, code := w.CreateWindowExW(0, w.StrToPwstr("STATIC"), nil, 0, 0, 0, 0, 0, w.HWND_MESSAGE, 0, 0, nil)
	if owner == 0 {
		return clipboardFailure("CreateWindowExW", code)
	}
	defer w.DestroyWindow(owner)
	if ok, code := w.OpenClipboard(owner); ok == 0 {
		return clipboardFailure("OpenClipboard", code)
	}
	defer func() {
		if ok, code := w.CloseClipboard(); ok == 0 && err == nil {
			err = clipboardFailure("CloseClipboard", code)
		}
	}()
	return fn()
}

func (*winBackend) ReadClipboard() (string, error) {
	var text string
	err := withClipboard(func() error {
		if ok, _ := w.IsClipboardFormatAvailable(uint32(w.CF_UNICODETEXT)); ok == 0 {
			return Fail("clipboard_no_text", "CF_UNICODETEXT")
		}
		handle, code := w.GetClipboardData(uint32(w.CF_UNICODETEXT))
		if handle == 0 {
			return clipboardFailure("GetClipboardData", code)
		}
		mem := w.HGLOBAL(handle)
		size, code := w.GlobalSize(mem)
		if size < 2 {
			return clipboardFailure("GlobalSize", code)
		}
		ptr, code := w.GlobalLock(mem)
		if ptr == nil {
			return clipboardFailure("GlobalLock", code)
		}
		defer w.GlobalUnlock(mem)
		units := unsafe.Slice((*uint16)(ptr), min(size/2, MaxClipboardBytes+1))
		text = syscall.UTF16ToString(units)
		if len(text) > MaxClipboardBytes {
			return Fail("clipboard_too_large", "CF_UNICODETEXT")
		}
		return nil
	})
	return text, err
}

func (*winBackend) WriteClipboard(ctx context.Context, text string) error {
	units, err := syscall.UTF16FromString(text)
	if err != nil {
		return err
	}
	mem, code := w.GlobalAlloc(w.GMEM_MOVEABLE, uintptr(len(units))*2)
	if mem == 0 {
		return clipboardFailure("GlobalAlloc", code)
	}
	defer func() {
		if mem != 0 {
			w.GlobalFree(mem)
		}
	}()
	ptr, code := w.GlobalLock(mem)
	if ptr == nil {
		return clipboardFailure("GlobalLock", code)
	}
	copy(unsafe.Slice((*uint16)(ptr), len(units)), units)
	if ok, code := w.GlobalUnlock(mem); ok == 0 && code != 0 {
		return clipboardFailure("GlobalUnlock", code)
	}
	return withClipboard(func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if ok, code := w.EmptyClipboard(); ok == 0 {
			return clipboardFailure("EmptyClipboard", code)
		}
		if h, code := w.SetClipboardData(uint32(w.CF_UNICODETEXT), w.HANDLE(mem)); h == 0 {
			return clipboardFailure("SetClipboardData after EmptyClipboard", code)
		}
		mem = 0
		return nil
	})
}
