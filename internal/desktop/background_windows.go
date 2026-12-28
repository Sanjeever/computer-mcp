package desktop

import (
	"context"
	"errors"
	"math"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	w "github.com/zzl/go-win32api/v2/win32"
)

func messagePoint(p w.POINT) (w.LPARAM, error) {
	if p.X < math.MinInt16 || p.X > math.MaxInt16 || p.Y < math.MinInt16 || p.Y > math.MaxInt16 {
		return 0, Fail("invalid_argument", "window message coordinates exceed signed 16-bit range")
	}
	return w.LPARAM(uint32(uint16(p.X)) | uint32(uint16(p.Y))<<16), nil
}

func messageTarget(root w.HWND, point Point, scroll bool) (w.HWND, w.LPARAM, error) {
	screen := w.POINT{X: int32(point.X), Y: int32(point.Y)}
	h := root
	for range 64 {
		p := screen
		var r w.RECT
		ok, _ := w.GetClientRect(h, &r)
		if ok == 0 || w.ScreenToClient(h, &p) == 0 || p.X < 0 || p.Y < 0 || p.X >= r.Right || p.Y >= r.Bottom {
			return 0, 0, Fail("invalid_argument", "point outside client area")
		}
		child := w.ChildWindowFromPointEx(h, p, w.CWP_SKIPINVISIBLE|w.CWP_SKIPTRANSPARENT)
		if child == 0 || w.IsWindowEnabled(child) == 0 {
			return 0, 0, Fail("action_unavailable", "disabled or missing child")
		}
		if child != h {
			h = child
			continue
		}
		// 消息的坐标系由接收窗口决定。滚轮使用屏幕坐标，点击使用客户区坐标。
		logical := screen
		if w.PhysicalToLogicalPointForPerMonitorDPI(h, &logical) == 0 {
			return 0, 0, Fail("native_error", "PhysicalToLogicalPointForPerMonitorDPI")
		}
		if !scroll {
			previous := w.SetThreadDpiAwarenessContext(w.GetWindowDpiAwarenessContext(h))
			if previous == 0 {
				return 0, 0, Fail("native_error", "SetThreadDpiAwarenessContext")
			}
			converted := w.ScreenToClient(h, &logical)
			w.SetThreadDpiAwarenessContext(previous)
			if converted == 0 {
				return 0, 0, Fail("native_error", "ScreenToClient")
			}
		}
		data, err := messagePoint(logical)
		return h, data, err
	}
	return 0, 0, Fail("action_unavailable", "child depth")
}

func editClass(name string) bool {
	return name == "edit" || richEditClass(name) || strings.HasPrefix(name, "windowsforms10.edit.")
}

func richEditClass(name string) bool {
	return strings.HasPrefix(name, "richedit") || strings.HasPrefix(name, "windowsforms10.richedit")
}

func writableEdit(h w.HWND) error {
	style, _ := w.GetWindowLongPtrW(h, w.GWL_STYLE)
	if style == 0 || style&uintptr(w.ES_PASSWORD|w.ES_READONLY) != 0 {
		return Fail("action_unavailable", "protected edit")
	}
	return nil
}

// EM_REPLACESEL requests a single undoable edit at the control's selection.
// The buffer must remain live until SendMessageTimeoutW returns.
func insertSelection(h w.HWND, text string) error {
	if !editClass(messageClass(h)) || w.IsWindowUnicode(h) == 0 {
		return Fail("action_unavailable", "Unicode edit control required")
	}
	if err := writableEdit(h); err != nil {
		return err
	}
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	units, err := syscall.UTF16FromString(strings.ReplaceAll(text, "\n", "\r\n"))
	if err != nil {
		return err
	}
	_, err = sendControlMessage(h, w.EM_REPLACESEL, 1, w.LPARAM(uintptr(unsafe.Pointer(&units[0]))))
	runtime.KeepAlive(units)
	return err
}

func messageClass(h w.HWND) string {
	var class [128]uint16
	w.GetClassNameW(h, &class[0], int32(len(class)))
	return strings.ToLower(syscall.UTF16ToString(class[:]))
}

// WinForms 数值框及可编辑组合框把字符输入交给内部 Edit。
func compositeEdit(parent w.HWND) (w.HWND, error) {
	var match w.HWND
	child, _ := w.GetWindow(parent, w.GW_CHILD)
	for range 64 {
		if child == 0 {
			if match == 0 {
				return 0, Fail("action_unavailable", "no writable edit child")
			}
			return match, nil
		}
		if editClass(messageClass(child)) && w.IsWindowVisible(child) != 0 {
			if match != 0 {
				return 0, Fail("action_unavailable", "ambiguous edit child")
			}
			match = child
		}
		child, _ = w.GetWindow(child, w.GW_HWNDNEXT)
	}
	return 0, Fail("action_unavailable", "edit child search limit")
}

func (b *winBackend) PrepareBackground(ctx context.Context, target Window, old *Element, op string, in Input) (*BackgroundDispatch, error) {
	root, err := hwnd(target.ID)
	if err != nil {
		return nil, err
	}
	if w.IsWindowEnabled(root) == 0 {
		return nil, Fail("window_blocked", target.ID)
	}
	var h w.HWND
	var container w.HWND
	var data w.LPARAM
	if old != nil {
		now, err := b.ResolveAction(ctx, target, old.ID)
		if err != nil {
			return nil, err
		}
		if now.Password || !now.Enabled || now.ControlType != old.ControlType || now.AutomationID != old.AutomationID || now.Bounds != old.Bounds || now.Name != old.Name {
			return nil, Fail("stale_snapshot", old.ID)
		}
		e := b.elements[old.ID]
		if now.Value != old.Value {
			// The public snapshot clips long values. Compare the retained UIA
			// value, including its tail, before inserting into a long document.
			if op != "insert" || !strings.HasSuffix(old.Value, "…") {
				return nil, Fail("stale_snapshot", old.ID)
			}
			before, err := cachedNode(e, old.ID, "")
			if err != nil {
				return nil, err
			}
			if before.Value != now.Value {
				return nil, Fail("stale_snapshot", old.ID)
			}
		}
		var original w.HWND
		if e.Get_CachedNativeWindowHandle(&original) < 0 || e.Get_CurrentNativeWindowHandle(&h) < 0 || h == 0 || h != original {
			return nil, Fail("action_unavailable", "native child required")
		}
		name := messageClass(h)
		edit := (now.ControlType == "edit" || now.ControlType == "combo_box") && (slices.Contains(now.AvailableActions, "set_value") || slices.Contains(now.AvailableActions, "legacy_set_value"))
		if h != root && (now.ControlType == "spinner" || now.ControlType == "combo_box" && (op == "type" || op == "insert")) {
			container = h
			h, err = compositeEdit(container)
			if err != nil {
				return nil, err
			}
			name = messageClass(h)
			edit = true
		}
		keyTarget := op == "key" && slices.Contains([]string{"list", "tree", "combo_box", "tab", "data_grid", "document"}, now.ControlType)
		document := now.ControlType == "document" && richEditClass(name)
		if op == "insert" {
			if !editClass(name) || w.IsWindowUnicode(h) == 0 {
				return nil, Fail("action_unavailable", "Unicode edit control required")
			}
			edit = edit || now.ControlType == "edit"
		}
		if h == root || !edit && !keyTarget && !document {
			return nil, Fail("action_unavailable", "expected a writable field or native keyboard control")
		}
		if editClass(name) {
			if err := writableEdit(h); err != nil {
				return nil, err
			}
		}
	} else {
		h, data, err = messageTarget(root, in.Point, op == "scroll")
		if err != nil {
			return nil, err
		}
	}
	var pid uint32
	for _, p := range in.Path {
		child, _, err := messageTarget(root, p, false)
		if err != nil {
			return nil, err
		}
		if child != h {
			return nil, Fail("action_unavailable", "background drag must stay in one child")
		}
	}
	thread := w.GetWindowThreadProcessId(h, &pid)
	if thread == 0 || int(pid) != target.PID || w.GetAncestor(h, w.GA_ROOT) != root || w.IsWindowEnabled(h) == 0 {
		return nil, Fail("stale_snapshot", "window membership")
	}
	plan := &BackgroundDispatch{}
	if op == "insert" {
		verify, err := selectionReadback(h, in.Text)
		if err != nil {
			return nil, err
		}
		if verify != nil {
			plan.Verify = func() error {
				if err := ctx.Err(); err != nil {
					return err
				}
				if w.GetWindowThreadProcessId(h, &pid) != thread || int(pid) != target.PID || w.GetAncestor(h, w.GA_ROOT) != root {
					return Fail("stale_target", "edit recipient changed after insertion")
				}
				return verify()
			}
		}
	}
	plan.Send = func() error {
		var rect w.RECT
		ok, _ := w.GetWindowRect(root, &rect)
		if ok == 0 || winRect(rect) != target.Bounds || w.IsWindowEnabled(root) == 0 || w.IsWindowEnabled(h) == 0 || w.GetAncestor(h, w.GA_ROOT) != root || w.GetWindowThreadProcessId(h, &pid) != thread || int(pid) != target.PID {
			return Fail("stale_snapshot", "message target changed")
		}
		checkRecipient := func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if w.IsWindowEnabled(root) == 0 || w.IsWindowEnabled(h) == 0 || w.GetAncestor(h, w.GA_ROOT) != root || w.GetWindowThreadProcessId(h, &pid) != thread || int(pid) != target.PID {
				return Fail("stale_snapshot", "message recipient changed")
			}
			if container != 0 {
				if parent, _ := w.GetParent(h); parent != container || w.IsWindowEnabled(container) == 0 {
					return Fail("stale_snapshot", "edit parent changed")
				}
			}
			return nil
		}
		send := func(msg uint32, param w.WPARAM, lp w.LPARAM) error {
			if err := checkRecipient(); err != nil {
				return err
			}
			_, err := sendControlMessage(h, msg, param, lp)
			return err
		}
		switch op {
		case "move":
			return send(w.WM_MOUSEMOVE, 0, data)
		case "click", "drag":
			down, double, up, mask := buttonMessages(in.Button)
			for i := 0; i < max(1, in.Count); i++ {
				if err := checkRecipient(); err != nil {
					return err
				}
				if i == 1 {
					down = double
				}
				_, err := sendControlMessage(h, down, mask, data)
				if err == nil && op == "drag" {
					_, err = moveDrag(ctx, in, func(p Point) error {
						child, lp, err := messageTarget(root, p, false)
						if err != nil {
							return err
						}
						if child != h {
							return Fail("stale_snapshot", "drag recipient changed")
						}
						data = lp
						return send(w.WM_MOUSEMOVE, mask, data)
					})
				}
				// 即使取消，也向原接收控件发送释放消息。
				if w.GetWindowThreadProcessId(h, &pid) != thread || int(pid) != target.PID || w.GetAncestor(h, w.GA_ROOT) != root {
					return errors.Join(err, Fail("stale_snapshot", "button recipient changed"))
				}
				_, release := sendControlMessage(h, up, 0, data)
				if err != nil || release != nil {
					return errors.Join(err, release)
				}
			}
			return nil
		case "scroll":
			if in.DY != 0 {
				if err := send(w.WM_MOUSEWHEEL, w.WPARAM(uint16(-120*in.DY))<<16, data); err != nil {
					return err
				}
			}
			if in.DX != 0 {
				return send(w.WM_MOUSEHWHEEL, w.WPARAM(uint16(120*in.DX))<<16, data)
			}
			return nil
		case "key":
			k := in.Keys[0]
			vk := keyCode(k)
			scan := w.MapVirtualKeyExW(uint32(vk), w.MAPVK_VK_TO_VSC, w.GetKeyboardLayout(thread))
			flags := w.LPARAM(1 | scan<<16)
			switch k {
			case "delete", "home", "end", "pageup", "pagedown", "left", "right", "up", "down":
				flags |= 1 << 24
			}
			if err := checkRecipient(); err != nil {
				return err
			}
			_, down := sendControlMessage(h, w.WM_KEYDOWN, w.WPARAM(vk), flags)
			if w.GetWindowThreadProcessId(h, &pid) != thread || int(pid) != target.PID || w.GetAncestor(h, w.GA_ROOT) != root {
				return errors.Join(down, Fail("stale_snapshot", "key recipient changed"))
			}
			_, up := sendControlMessage(h, w.WM_KEYUP, w.WPARAM(vk), flags|3<<30)
			return errors.Join(down, up)
		case "insert":
			if err := checkRecipient(); err != nil {
				return err
			}
			return insertSelection(h, in.Text)
		case "type":
			text := strings.ReplaceAll(strings.ReplaceAll(in.Text, "\r\n", "\r"), "\n", "\r")
			for _, unit := range utf16.Encode([]rune(text)) {
				if err := send(w.WM_CHAR, w.WPARAM(unit), 1); err != nil {
					return err
				}
			}
			return nil
		}
		return Fail("invalid_argument", "background operation")
	}
	return plan, nil
}

func buttonMessages(button string) (uint32, uint32, uint32, w.WPARAM) {
	switch button {
	case "right":
		return w.WM_RBUTTONDOWN, w.WM_RBUTTONDBLCLK, w.WM_RBUTTONUP, w.WPARAM(w.MK_RBUTTON)
	case "middle":
		return w.WM_MBUTTONDOWN, w.WM_MBUTTONDBLCLK, w.WM_MBUTTONUP, w.WPARAM(w.MK_MBUTTON)
	default:
		return w.WM_LBUTTONDOWN, w.WM_LBUTTONDBLCLK, w.WM_LBUTTONUP, w.WPARAM(w.MK_LBUTTON)
	}
}
