package desktop

import (
	"context"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	w "github.com/zzl/go-win32api/v2/win32"
)

func standardCombo(e *w.IUIAutomationElement) w.HWND {
	var h w.HWND
	if e.Get_CachedNativeWindowHandle(&h) < 0 || h == 0 {
		return 0
	}
	var class [128]uint16
	w.GetClassNameW(h, &class[0], int32(len(class)))
	name := strings.ToLower(syscall.UTF16ToString(class[:]))
	if name != "combobox" && !strings.HasPrefix(name, "windowsforms10.combobox.") {
		return 0
	}
	style, _ := w.GetWindowLongPtrW(h, w.GWL_STYLE)
	if style&uintptr(w.WS_CHILD) == 0 || int32(style)&3 != w.CBS_DROPDOWNLIST || int32(style)&(w.CBS_OWNERDRAWFIXED|w.CBS_OWNERDRAWVARIABLE) != 0 {
		return 0
	}
	return h
}

func selectCombo(ctx context.Context, e *w.IUIAutomationElement, value string) error {
	h := standardCombo(e)
	var current w.HWND
	if h == 0 || e.Get_CurrentNativeWindowHandle(&current) < 0 || current != h {
		return Fail("stale_snapshot", "combo box changed")
	}
	parent, _ := w.GetParent(h)
	id, _ := w.GetDlgCtrlID(h)
	text, err := syscall.UTF16PtrFromString(value)
	if err != nil {
		return err
	}
	defer runtime.KeepAlive(text)
	find := func(start w.WPARAM) (uintptr, error) {
		return sendControlMessage(h, w.CB_FINDSTRINGEXACT, start, w.LPARAM(uintptr(unsafe.Pointer(text))))
	}
	// 第二次从首个匹配项之后查找。唯一匹配时会回到同一项。
	index, err := find(^w.WPARAM(0))
	if err != nil {
		return err
	}
	if int32(index) == w.CB_ERR {
		return Fail("action_unavailable", "no matching option")
	}
	next, err := find(w.WPARAM(index))
	if err != nil {
		return err
	}
	if next != index {
		return Fail("action_unavailable", "ambiguous option")
	}
	if parent == 0 || w.IsWindowEnabled(parent) == 0 || w.IsWindowEnabled(h) == 0 {
		return Fail("action_unavailable", "disabled combo box")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	result, err := sendControlMessage(h, w.CB_SETCURSEL, w.WPARAM(index), 0)
	if err != nil {
		return err
	}
	if result != index {
		return Fail("action_unverified", "combo selection")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if now, _ := w.GetParent(h); now != parent {
		return Fail("stale_snapshot", "combo parent changed")
	}
	_, err = sendControlMessage(parent, w.WM_COMMAND, w.WPARAM(uint16(id))|w.WPARAM(w.CBN_SELCHANGE)<<16, w.LPARAM(h))
	return err
}
