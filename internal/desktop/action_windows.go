package desktop

import (
	"context"
	"strconv"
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
	if kind == w.UIA_EditControlTypeId || kind == w.UIA_ComboBoxControlTypeId {
		if n.Enabled && readable && utf8.RuneCountInString(n.Value) <= 1024 &&
			cachedBool(e, w.UIA_IsValuePatternAvailablePropertyId, true) &&
			cachedBool(e, w.UIA_ValueIsReadOnlyPropertyId, false) {
			n.AvailableActions = []string{"set_value"}
		}
		if kind == w.UIA_EditControlTypeId {
			return
		}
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
	if !n.Enabled || name == "" {
		return
	}
	if n.Checked != nil {
		n.AvailableActions = []string{"check", "uncheck"}
	} else if commandRole(kind) != 0 {
		var h w.HWND
		if kind == w.UIA_ButtonControlTypeId && e.Get_CachedNativeWindowHandle(&h) >= 0 && standardButton(h, "invoke") ||
			cachedBool(e, w.UIA_IsInvokePatternAvailablePropertyId, true) {
			n.AvailableActions = []string{"invoke"}
		} else if cachedBool(e, w.UIA_IsLegacyIAccessiblePatternAvailablePropertyId, true) && cachedBool(e, w.UIA_IsExpandCollapsePatternAvailablePropertyId, false) {
			if role, ok := cachedInt(e, w.UIA_LegacyIAccessibleRolePropertyId); ok && uint32(role) == commandRole(kind) {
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
	if (kind == w.UIA_ComboBoxControlTypeId || kind == w.UIA_TreeItemControlTypeId || kind == w.UIA_MenuItemControlTypeId || kind == w.UIA_SplitButtonControlTypeId) && cachedBool(e, w.UIA_IsExpandCollapsePatternAvailablePropertyId, true) {
		if state, ok := cachedInt(e, w.UIA_ExpandCollapseExpandCollapseStatePropertyId); ok && (state == 0 || state == 1) {
			expanded := state == 1
			n.Expanded = &expanded
			n.AvailableActions = append(n.AvailableActions, "expand", "collapse")
		}
	}
}

func commandRole(kind w.UIA_CONTROLTYPE_ID) uint32 {
	switch kind {
	case w.UIA_ButtonControlTypeId, w.UIA_SplitButtonControlTypeId:
		return w.ROLE_SYSTEM_PUSHBUTTON
	case w.UIA_HyperlinkControlTypeId:
		return w.ROLE_SYSTEM_LINK
	case w.UIA_MenuItemControlTypeId:
		return w.ROLE_SYSTEM_MENUITEM
	}
	return 0
}

func extraActions(e *w.IUIAutomationElement, n *Element, readable bool, kind w.UIA_CONTROLTYPE_ID) {
	if !n.Enabled {
		return
	}
	if cachedBool(e, w.UIA_IsKeyboardFocusablePropertyId, true) {
		n.AvailableActions = append(n.AvailableActions, "focus")
	}
	if cachedBool(e, w.UIA_IsScrollItemPatternAvailablePropertyId, true) {
		n.AvailableActions = append(n.AvailableActions, "scroll_into_view")
	}
	if kind == w.UIA_SpinnerControlTypeId || kind == w.UIA_SliderControlTypeId {
		var v w.VARIANT
		if e.GetCachedPropertyValueEx(w.UIA_RangeValueValuePropertyId, 1, &v) >= 0 {
			defer w.VariantClear(&v)
			if v.Vt == w.VT_R8 && finite(*v.DblVal()) {
				n.Value = strconv.FormatFloat(*v.DblVal(), 'g', -1, 64)
				if cachedBool(e, w.UIA_RangeValueIsReadOnlyPropertyId, false) {
					n.AvailableActions = append(n.AvailableActions, "set_range")
				}
			}
		}
	}
	if kind != w.UIA_EditControlTypeId && kind != w.UIA_TabItemControlTypeId && kind != w.UIA_ListItemControlTypeId {
		return
	}
	if !cachedBool(e, w.UIA_IsLegacyIAccessiblePatternAvailablePropertyId, true) {
		return
	}
	state, ok := cachedInt(e, w.UIA_LegacyIAccessibleStatePropertyId)
	role, known := cachedInt(e, w.UIA_LegacyIAccessibleRolePropertyId)
	if !ok || !known || uint32(state)&(uint32(w.STATE_SYSTEM_UNAVAILABLE)|w.STATE_SYSTEM_PROTECTED) != 0 {
		return
	}
	if kind == w.UIA_EditControlTypeId && uint32(role) == w.ROLE_SYSTEM_TEXT && uint32(state)&w.STATE_SYSTEM_READONLY == 0 && !cachedBool(e, w.UIA_ValueIsReadOnlyPropertyId, true) {
		var v w.VARIANT
		if e.GetCachedPropertyValueEx(w.UIA_LegacyIAccessibleValuePropertyId, 1, &v) >= 0 {
			defer w.VariantClear(&v)
			if v.Vt == w.VT_BSTR {
				value := w.BstrToStr(*v.BstrVal())
				if (!readable || value == n.Value) && utf8.RuneCountInString(value) <= 1024 {
					n.Value = value
					n.AvailableActions = append(n.AvailableActions, "legacy_set_value")
				}
			}
		}
	}
	if (kind == w.UIA_TabItemControlTypeId && uint32(role) == w.ROLE_SYSTEM_PAGETAB || kind == w.UIA_ListItemControlTypeId && uint32(role) == w.ROLE_SYSTEM_LISTITEM) && uint32(state)&w.STATE_SYSTEM_SELECTABLE != 0 {
		if n.Selected == nil {
			selected := uint32(state)&w.STATE_SYSTEM_SELECTED != 0
			n.Selected = &selected
		}
		n.AvailableActions = append(n.AvailableActions, "legacy_select")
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
	case "focus":
		return hr(e.SetFocus())
	case "scroll_into_view":
		var p *w.IUIAutomationScrollItemPattern
		if err := hr(e.GetCurrentPatternAs(w.UIA_ScrollItemPatternId, &w.IID_IUIAutomationScrollItemPattern, unsafe.Pointer(&p))); err != nil {
			return err
		}
		if p != nil {
			defer p.Release()
			if err := ctx.Err(); err != nil {
				return err
			}
			return hr(p.ScrollIntoView())
		}
	case "set_range":
		v, err := strconv.ParseFloat(value, 64)
		if err != nil || !finite(v) {
			return Fail("invalid_argument", "finite numeric value required")
		}
		var p *w.IUIAutomationRangeValuePattern
		if err := hr(e.GetCurrentPatternAs(w.UIA_RangeValuePatternId, &w.IID_IUIAutomationRangeValuePattern, unsafe.Pointer(&p))); err != nil {
			return err
		}
		if p != nil {
			defer p.Release()
			if err := ctx.Err(); err != nil {
				return err
			}
			return hr(p.SetValue(v))
		}
	case "select":
		if value != "" {
			return selectOption(ctx, e, value)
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
	case "legacy_invoke", "legacy_set_value", "legacy_select":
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
			var kind w.UIA_CONTROLTYPE_ID
			if err := hr(e.Get_CachedControlType(&kind)); err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if action == "legacy_set_value" && role == w.ROLE_SYSTEM_TEXT && kind == w.UIA_EditControlTypeId {
				return hr(p.SetValue(w.StrToPwstr(value)))
			}
			if action == "legacy_select" && (role == w.ROLE_SYSTEM_PAGETAB && kind == w.UIA_TabItemControlTypeId || role == w.ROLE_SYSTEM_LISTITEM && kind == w.UIA_ListItemControlTypeId) {
				if role == w.ROLE_SYSTEM_PAGETAB {
					return hr(p.DoDefaultAction())
				}
				return hr(p.Select(int32(w.SELFLAG_TAKESELECTION)))
			}
			if action != "legacy_invoke" || role == 0 || role != commandRole(kind) {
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
