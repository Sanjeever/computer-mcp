package desktop

import (
	"context"
	"strings"
	"syscall"
	"unicode/utf8"
	"unsafe"

	w "github.com/zzl/go-win32api/v2/win32"
)

// Ignore UIA defaults so absent or unreadable properties cannot authorize a write.
func cachedBool(e *w.IUIAutomationElement, property w.UIA_PROPERTY_ID, want bool) bool {
	var v w.VARIANT
	if e.GetCachedPropertyValueEx(property, 1, &v) < 0 {
		return false
	}
	defer w.VariantClear(&v)
	return v.Vt == w.VT_BOOL && (*v.BoolVal() != 0) == want
}

// UIA 标准控件类型从 Button 开始连续编号。保留原生 role 供显示。
func controlTypeName(kind w.UIA_CONTROLTYPE_ID) string {
	names := [...]string{
		"button", "calendar", "check_box", "combo_box", "edit", "hyperlink", "image", "list_item",
		"list", "menu", "menu_bar", "menu_item", "progress_bar", "radio_button", "scroll_bar", "slider",
		"spinner", "status_bar", "tab", "tab_item", "text", "tool_bar", "tool_tip", "tree", "tree_item",
		"custom", "group", "thumb", "data_grid", "data_item", "document", "split_button", "window",
		"pane", "header", "header_item", "table", "title_bar", "separator", "semantic_zoom", "app_bar",
	}
	i := int(kind) - int(w.UIA_ButtonControlTypeId)
	if i < 0 || i >= len(names) {
		return ""
	}
	return names[i]
}

func cachedInt(e *w.IUIAutomationElement, property w.UIA_PROPERTY_ID) (int32, bool) {
	var v w.VARIANT
	if e.GetCachedPropertyValueEx(property, 1, &v) < 0 {
		return 0, false
	}
	defer w.VariantClear(&v)
	if v.Vt != w.VT_I4 {
		return 0, false
	}
	return *v.LVal(), true
}

func cachedActions(e *w.IUIAutomationElement, n *Element, readable bool, kind w.UIA_CONTROLTYPE_ID) {
	if kind == w.UIA_EditControlTypeId {
		if n.Enabled && readable && utf8.RuneCountInString(n.Value) <= 1024 &&
			cachedBool(e, w.UIA_IsValuePatternAvailablePropertyId, true) &&
			cachedBool(e, w.UIA_ValueIsReadOnlyPropertyId, false) {
			n.AvailableActions = []string{"set_value"}
		}
		return
	}
	if kind == w.UIA_CheckBoxControlTypeId && cachedBool(e, w.UIA_IsTogglePatternAvailablePropertyId, true) {
		var v w.VARIANT
		if e.GetCachedPropertyValueEx(w.UIA_ToggleToggleStatePropertyId, 1, &v) >= 0 {
			defer w.VariantClear(&v)
			if v.Vt == w.VT_I4 && (*v.LVal() == 0 || *v.LVal() == 1) {
				checked := *v.LVal() == 1
				n.Checked = &checked
			}
		}
	}
	name := strings.TrimSpace(n.Name)
	if !n.Enabled || name == "" || strings.HasSuffix(name, "…") || strings.HasSuffix(name, "...") {
		return
	}
	if n.Checked != nil {
		n.AvailableActions = []string{"check", "uncheck"}
	} else if kind == w.UIA_ButtonControlTypeId {
		var h w.HWND
		if e.Get_CachedNativeWindowHandle(&h) >= 0 && standardButton(h, "invoke") ||
			cachedBool(e, w.UIA_IsInvokePatternAvailablePropertyId, true) && cachedBool(e, w.UIA_IsExpandCollapsePatternAvailablePropertyId, false) {
			n.AvailableActions = []string{"invoke"}
		} else if cachedBool(e, w.UIA_IsLegacyIAccessiblePatternAvailablePropertyId, true) && cachedBool(e, w.UIA_IsExpandCollapsePatternAvailablePropertyId, false) {
			if role, ok := cachedInt(e, w.UIA_LegacyIAccessibleRolePropertyId); ok && uint32(role) == w.ROLE_SYSTEM_PUSHBUTTON {
				n.AvailableActions = []string{"legacy_invoke"}
			}
		}
	}
	switch kind {
	case w.UIA_ListItemControlTypeId, w.UIA_TabItemControlTypeId, w.UIA_TreeItemControlTypeId, w.UIA_RadioButtonControlTypeId:
		if cachedBool(e, w.UIA_IsSelectionItemPatternAvailablePropertyId, true) {
			var v w.VARIANT
			if e.GetCachedPropertyValueEx(w.UIA_SelectionItemIsSelectedPropertyId, 1, &v) >= 0 {
				defer w.VariantClear(&v)
				if v.Vt == w.VT_BOOL {
					selected := *v.BoolVal() != 0
					n.Selected = &selected
					n.AvailableActions = append(n.AvailableActions, "select")
				}
			}
		}
	}
	if (kind == w.UIA_ComboBoxControlTypeId || kind == w.UIA_TreeItemControlTypeId) && cachedBool(e, w.UIA_IsExpandCollapsePatternAvailablePropertyId, true) {
		if state, ok := cachedInt(e, w.UIA_ExpandCollapseExpandCollapseStatePropertyId); ok && (state == 0 || state == 1) {
			expanded := state == 1
			n.Expanded = &expanded
			n.AvailableActions = append(n.AvailableActions, "expand", "collapse")
		}
	}
}

func standardButton(h w.HWND, action string) bool {
	if h == 0 {
		return false
	}
	var class [64]uint16
	w.GetClassNameW(h, &class[0], int32(len(class)))
	if !strings.EqualFold(syscall.UTF16ToString(class[:]), "Button") {
		return false
	}
	style, _ := w.GetWindowLongPtrW(h, w.GWL_STYLE)
	if style&uintptr(w.WS_CHILD) == 0 {
		return false
	}
	kind := int32(style) & w.BS_TYPEMASK
	if action == "invoke" {
		return kind == w.BS_PUSHBUTTON || kind == w.BS_DEFPUSHBUTTON
	}
	return kind == w.BS_AUTOCHECKBOX
}

func (b *winBackend) ResolveAction(ctx context.Context, target Window, id string) (Element, error) {
	h, err := hwnd(target.ID)
	if err != nil {
		return Element{}, err
	}
	if w.IsWindowEnabled(h) == 0 {
		return Element{}, Fail("window_blocked", target.ID)
	}
	e := b.elements[id]
	if e == nil {
		return Element{}, Fail("stale_snapshot", id)
	}
	current, err := runtimeID(e)
	if err != nil || current != id {
		return Element{}, Fail("stale_snapshot", "UIA runtime ID changed")
	}
	// A virtual child may have no HWND. Walk only as far as its nearest HWND
	// and require that HWND's root to be the exact observed top-level window.
	e.AddRef()
	defer func() { e.Release() }()
	for range 64 {
		if err := ctx.Err(); err != nil {
			return Element{}, err
		}
		var handle w.HWND
		if err := hr(e.Get_CurrentNativeWindowHandle(&handle)); err != nil {
			return Element{}, err
		}
		if handle != 0 {
			if w.GetAncestor(handle, w.GA_ROOT) != h {
				break
			}
			return b.Resolve(id)
		}
		var parent *w.IUIAutomationElement
		if err := hr(b.walker.GetParentElement(e, &parent)); err != nil {
			return Element{}, err
		}
		if parent == nil {
			break
		}
		e.Release()
		e = parent
	}
	return Element{}, Fail("stale_snapshot", "UIA window membership unverified")
}

func sendControlMessage(h w.HWND, msg uint32, param w.WPARAM, data w.LPARAM) (uintptr, error) {
	var result uintptr
	if ok, code := w.SendMessageTimeoutW(h, msg, param, data, w.SMTO_ABORTIFHUNG|w.SMTO_ERRORONEXIT, 500, &result); ok == 0 {
		return 0, Fail("native_error", "SendMessageTimeoutW: "+code.Error())
	}
	return result, nil
}

func (b *winBackend) PerformAction(ctx context.Context, id, action, value string) error {
	e := b.elements[id]
	if e == nil {
		return Fail("stale_snapshot", id)
	}
	// 标准 Button 的 UIA 代理可能在 Toggle 时激活窗口。
	if action == "invoke" || action == "check" || action == "uncheck" {
		var h w.HWND
		if err := hr(e.Get_CurrentNativeWindowHandle(&h)); err != nil {
			return err
		}
		if standardButton(h, action) {
			var original w.HWND
			if e.Get_CachedNativeWindowHandle(&original) < 0 || original != h {
				return Fail("stale_snapshot", id)
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			parent, _ := w.GetParent(h)
			id, _ := w.GetDlgCtrlID(h)
			if parent == 0 || w.IsWindowEnabled(h) == 0 || w.IsWindowEnabled(parent) == 0 {
				return Fail("action_unavailable", action)
			}
			if action != "invoke" {
				var state w.WPARAM
				if action == "check" {
					state = 1
				}
				if _, err := sendControlMessage(h, w.BM_SETCHECK, state, 0); err != nil {
					return err
				}
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if current, _ := w.GetParent(h); current != parent {
				return Fail("stale_snapshot", "button parent changed")
			}
			_, err := sendControlMessage(parent, w.WM_COMMAND, w.WPARAM(uint16(id))|w.WPARAM(w.BN_CLICKED)<<16, w.LPARAM(h))
			return err
		}
	}
	switch action {
	case "select":
		if value != "" {
			return selectCombo(ctx, e, value)
		}
		var p *w.IUIAutomationSelectionItemPattern
		if err := hr(e.GetCurrentPatternAs(w.UIA_SelectionItemPatternId, &w.IID_IUIAutomationSelectionItemPattern, unsafe.Pointer(&p))); err != nil {
			return err
		}
		if p != nil {
			defer p.Release()
			if err := ctx.Err(); err != nil {
				return err
			}
			return hr(p.Select())
		}
	case "expand", "collapse":
		var p *w.IUIAutomationExpandCollapsePattern
		if err := hr(e.GetCurrentPatternAs(w.UIA_ExpandCollapsePatternId, &w.IID_IUIAutomationExpandCollapsePattern, unsafe.Pointer(&p))); err != nil {
			return err
		}
		if p != nil {
			defer p.Release()
			if err := ctx.Err(); err != nil {
				return err
			}
			if action == "expand" {
				return hr(p.Expand())
			}
			return hr(p.Collapse())
		}
	case "legacy_invoke":
		var p *w.IUIAutomationLegacyIAccessiblePattern
		if err := hr(e.GetCurrentPatternAs(w.UIA_LegacyIAccessiblePatternId, &w.IID_IUIAutomationLegacyIAccessiblePattern, unsafe.Pointer(&p))); err != nil {
			return err
		}
		if p != nil {
			defer p.Release()
			var role uint32
			if err := hr(p.Get_CurrentRole(&role)); err != nil {
				return err
			}
			if role != w.ROLE_SYSTEM_PUSHBUTTON {
				return Fail("stale_snapshot", id)
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			return hr(p.DoDefaultAction())
		}
	case "invoke":
		var p *w.IUIAutomationInvokePattern
		if err := hr(e.GetCurrentPatternAs(w.UIA_InvokePatternId, &w.IID_IUIAutomationInvokePattern, unsafe.Pointer(&p))); err != nil {
			return err
		}
		if p != nil {
			defer p.Release()
			if err := ctx.Err(); err != nil {
				return err
			}
			return hr(p.Invoke())
		}
	case "set_value":
		var p *w.IUIAutomationValuePattern
		if err := hr(e.GetCurrentPatternAs(w.UIA_ValuePatternId, &w.IID_IUIAutomationValuePattern, unsafe.Pointer(&p))); err != nil {
			return err
		}
		if p != nil {
			defer p.Release()
			text := w.StrToBstr(value)
			if text == nil {
				return Fail("native_error", "SysAllocString")
			}
			defer w.SysFreeString(text)
			if err := ctx.Err(); err != nil {
				return err
			}
			return hr(p.SetValue(text))
		}
	case "check", "uncheck":
		var p *w.IUIAutomationTogglePattern
		if err := hr(e.GetCurrentPatternAs(w.UIA_TogglePatternId, &w.IID_IUIAutomationTogglePattern, unsafe.Pointer(&p))); err != nil {
			return err
		}
		if p != nil {
			defer p.Release()
			if err := ctx.Err(); err != nil {
				return err
			}
			return hr(p.Toggle())
		}
	}
	return Fail("unsupported_operation", action)
}
