package desktop

import (
	"context"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	w "github.com/zzl/go-win32api/v2/win32"
)

func controlText(h w.HWND, limit int) (string, error) {
	buf := make([]uint16, limit+1)
	n, err := sendControlMessage(h, w.WM_GETTEXT, w.WPARAM(len(buf)), w.LPARAM(uintptr(unsafe.Pointer(&buf[0]))))
	runtime.KeepAlive(buf)
	if err != nil {
		return "", err
	}
	if n >= uintptr(len(buf)) {
		return "", Fail("native_error", "invalid WM_GETTEXT length")
	}
	return syscall.UTF16ToString(buf[:n]), nil
}

// UIA 和 WM_GETTEXT 按 UTF-16 计数，给非 BMP 字符留足空间。
func (b *winBackend) ReadText(ctx context.Context, target Window, old Element, limit int) (string, string, error) {
	now, err := b.ResolveAction(ctx, target, old.ID)
	if err != nil {
		return "", "", err
	}
	if now.Password || now.ControlType != old.ControlType || now.Role != old.Role || old.AutomationID != "" && now.AutomationID != old.AutomationID || now.Bounds != old.Bounds {
		return "", "", Fail("stale_snapshot", old.ID)
	}
	e := b.elements[old.ID]
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	if now.ControlType == "text" {
		var h w.HWND
		if err := hr(e.Get_CurrentNativeWindowHandle(&h)); err != nil {
			return "", "", err
		}
		var class [128]uint16
		if h != 0 {
			w.GetClassNameW(h, &class[0], int32(len(class)))
		}
		name := strings.ToLower(syscall.UTF16ToString(class[:]))
		if name == "static" || strings.HasPrefix(name, "windowsforms10.static.") {
			text, err := controlText(h, limit*2)
			return text, "win32", err
		}
	}
	var available w.VARIANT
	if err := hr(e.GetCurrentPropertyValue(w.UIA_IsTextPatternAvailablePropertyId, &available)); err != nil {
		return "", "", err
	}
	defer w.VariantClear(&available)
	if available.Vt == w.VT_BOOL && *available.BoolVal() != 0 {
		var p *w.IUIAutomationTextPattern
		if err := hr(e.GetCurrentPatternAs(w.UIA_TextPatternId, &w.IID_IUIAutomationTextPattern, unsafe.Pointer(&p))); err != nil {
			return "", "", err
		}
		if p == nil {
			return "", "", Fail("action_unavailable", "TextPattern")
		}
		defer p.Release()
		var doc *w.IUIAutomationTextRange
		if err := hr(p.Get_DocumentRange(&doc)); err != nil {
			return "", "", err
		}
		if doc == nil {
			return "", "", Fail("action_unavailable", "DocumentRange")
		}
		defer doc.Release()
		if err := ctx.Err(); err != nil {
			return "", "", err
		}
		var text w.BSTR
		if err := hr(doc.GetText(int32(limit*2), &text)); err != nil {
			return "", "", err
		}
		return w.BstrToStrAndFree(text), "text_pattern", nil
	}
	if now.Value != "" || now.ControlType == "edit" {
		return now.Value, "value", nil
	}
	if now.ControlType == "text" {
		return now.Name, "name", nil
	}
	return "", "", Fail("action_unavailable", "text")
}
