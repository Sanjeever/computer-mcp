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

func standardList(e *w.IUIAutomationElement) w.HWND {
	var h w.HWND
	if e.Get_CachedNativeWindowHandle(&h) < 0 || h == 0 {
		return 0
	}
	var class [128]uint16
	w.GetClassNameW(h, &class[0], int32(len(class)))
	name := strings.ToLower(syscall.UTF16ToString(class[:]))
	if name != "listbox" && !strings.HasPrefix(name, "windowsforms10.listbox.") {
		return 0
	}
	style, _ := w.GetWindowLongPtrW(h, w.GWL_STYLE)
	if style&uintptr(w.WS_CHILD) == 0 || style&uintptr(w.LBS_MULTIPLESEL|w.LBS_EXTENDEDSEL|w.LBS_OWNERDRAWFIXED|w.LBS_OWNERDRAWVARIABLE|w.LBS_NOSEL|w.LBS_NODATA) != 0 {
		return 0
	}
	return h
}

// 使用 UIA 获取选中项名称，避免 LB_GETTEXT 在列表内容变化时写入无界缓冲区。
func listSelection(e *w.IUIAutomationElement) (string, bool) {
	var p *w.IUIAutomationSelectionPattern
	if e.GetCurrentPatternAs(w.UIA_SelectionPatternId, &w.IID_IUIAutomationSelectionPattern, unsafe.Pointer(&p)) < 0 || p == nil {
		return "", false
	}
	defer p.Release()
	var items *w.IUIAutomationElementArray
	if p.GetCurrentSelection(&items) < 0 || items == nil {
		return "", false
	}
	defer items.Release()
	var count int32
	if items.Get_Length(&count) < 0 || count > 1 {
		return "", false
	}
	if count == 0 {
		return "", true
	}
	var item *w.IUIAutomationElement
	if items.GetElement(0, &item) < 0 || item == nil {
		return "", false
	}
	defer item.Release()
	var name w.BSTR
	if item.Get_CurrentName(&name) < 0 {
		return "", false
	}
	return w.BstrToStrAndFree(name), true
}

func selectOption(ctx context.Context, e *w.IUIAutomationElement, value string) error {
	h := standardCombo(e)
	findMsg, setMsg, notify := uint32(w.CB_FINDSTRINGEXACT), uint32(w.CB_SETCURSEL), uint32(w.CBN_SELCHANGE)
	if h == 0 {
		h = standardList(e)
		findMsg, setMsg, notify = w.LB_FINDSTRINGEXACT, w.LB_SETCURSEL, w.LBN_SELCHANGE
	}
	var current w.HWND
	if h == 0 || e.Get_CurrentNativeWindowHandle(&current) < 0 || current != h {
		return Fail("stale_snapshot", "option control changed")
	}
	parent, _ := w.GetParent(h)
	id, _ := w.GetDlgCtrlID(h)
	text, err := syscall.UTF16PtrFromString(value)
	if err != nil {
		return err
	}
	defer runtime.KeepAlive(text)
	find := func(start w.WPARAM) (uintptr, error) {
		return sendControlMessage(h, findMsg, start, w.LPARAM(uintptr(unsafe.Pointer(text))))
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
		return Fail("action_unavailable", "disabled option control")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	result, err := sendControlMessage(h, setMsg, w.WPARAM(index), 0)
	if err != nil {
		return err
	}
	if result != index {
		return Fail("action_unverified", "option selection")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if now, _ := w.GetParent(h); now != parent {
		return Fail("stale_snapshot", "option parent changed")
	}
	_, err = sendControlMessage(parent, w.WM_COMMAND, w.WPARAM(uint16(id))|w.WPARAM(notify)<<16, w.LPARAM(h))
	return err
}
