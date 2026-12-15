package desktop

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"syscall"
	"unicode/utf16"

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

func (b *winBackend) PrepareBackground(ctx context.Context, target Window, old *Element, op string, in Input) (func() error, error) {
	root, err := hwnd(target.ID)
	if err != nil {
		return nil, err
	}
	if w.IsWindowEnabled(root) == 0 {
		return nil, Fail("window_blocked", target.ID)
	}
	var h w.HWND
	var data w.LPARAM
	if old != nil {
		now, err := b.ResolveAction(ctx, target, old.ID)
		if err != nil {
			return nil, err
		}
		if now.Password || !now.Enabled || now.ControlType != old.ControlType || now.AutomationID != old.AutomationID || now.Bounds != old.Bounds || now.Name != old.Name || now.Value != old.Value {
			return nil, Fail("stale_snapshot", old.ID)
		}
		e := b.elements[old.ID]
		var original w.HWND
		if e.Get_CachedNativeWindowHandle(&original) < 0 || e.Get_CurrentNativeWindowHandle(&h) < 0 || h == 0 || h != original {
			return nil, Fail("action_unavailable", "native child required")
		}
		var class [64]uint16
		w.GetClassNameW(h, &class[0], int32(len(class)))
		name := strings.ToLower(syscall.UTF16ToString(class[:]))
		edit := now.ControlType == "edit" && slices.Contains(now.AvailableActions, "set_value") && (name == "edit" || strings.HasPrefix(name, "richedit") || strings.HasPrefix(name, "windowsforms10.edit."))
		if !edit && !(op == "key" && now.ControlType == "list" && name == "listbox") {
			return nil, Fail("action_unavailable", "expected a writable edit or list box")
		}
	} else {
		h, data, err = messageTarget(root, in.Point, op == "scroll")
		if err != nil {
			return nil, err
		}
	}
	var pid uint32
	thread := w.GetWindowThreadProcessId(h, &pid)
	if thread == 0 || int(pid) != target.PID || w.GetAncestor(h, w.GA_ROOT) != root || w.IsWindowEnabled(h) == 0 {
		return nil, Fail("stale_snapshot", "window membership")
	}
	return func() error {
		var rect w.RECT
		ok, _ := w.GetWindowRect(root, &rect)
		if ok == 0 || winRect(rect) != target.Bounds || w.IsWindowEnabled(root) == 0 || w.IsWindowEnabled(h) == 0 || w.GetAncestor(h, w.GA_ROOT) != root || w.GetWindowThreadProcessId(h, &pid) != thread || int(pid) != target.PID {
			return Fail("stale_snapshot", "message target changed")
		}
		send := func(msg uint32, param w.WPARAM, lp w.LPARAM) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if w.IsWindowEnabled(root) == 0 || w.IsWindowEnabled(h) == 0 || w.GetAncestor(h, w.GA_ROOT) != root || w.GetWindowThreadProcessId(h, &pid) != thread || int(pid) != target.PID {
				return Fail("stale_snapshot", "message recipient changed")
			}
			_, err := sendControlMessage(h, msg, param, lp)
			return err
		}
		switch op {
		case "click":
			if err := ctx.Err(); err != nil {
				return err
			}
			_, down := sendControlMessage(h, w.WM_LBUTTONDOWN, w.WPARAM(w.MK_LBUTTON), data)
			_, up := sendControlMessage(h, w.WM_LBUTTONUP, 0, data)
			return errors.Join(down, up)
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
			if err := ctx.Err(); err != nil {
				return err
			}
			_, down := sendControlMessage(h, w.WM_KEYDOWN, w.WPARAM(vk), flags)
			_, up := sendControlMessage(h, w.WM_KEYUP, w.WPARAM(vk), flags|3<<30)
			return errors.Join(down, up)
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
	}, nil
}
