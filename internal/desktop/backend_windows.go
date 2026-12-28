package desktop

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"github.com/kbinani/screenshot"
	w "github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/image/draw"
)

type winBackend struct {
	// Warm D3D11 device with no staging texture, capture item or frame pool.
	idleReader *textureReader
	// Deadline for releasing the warm device on the desktop worker.
	readerExpiry      <-chan time.Time
	ocrPath           string
	automation        *w.IUIAutomation
	walker            *w.IUIAutomationTreeWalker
	cache             *w.IUIAutomationCacheRequest
	idCache           *w.IUIAutomationCacheRequest
	roleCache         *w.IUIAutomationCacheRequest
	elements          map[string]*w.IUIAutomationElement
	logUIADiagnostics bool
}

func hr(code w.HRESULT) error {
	if code < 0 {
		return Fail("native_error", fmt.Sprintf("HRESULT 0x%08x", uint32(code)))
	}
	return nil
}
func New() (Backend, error) {
	if err := hr(w.CoInitializeEx(nil, w.COINIT_MULTITHREADED)); err != nil {
		return nil, err
	}
	b := &winBackend{logUIADiagnostics: os.Getenv("COMPUTER_MCP_UIA_DIAGNOSTICS") == "1"}
	fail := func(err error) (Backend, error) { b.Close(); return nil, err }
	b.ocrPath = os.Getenv("COMPUTER_MCP_TESSERACT")
	if b.ocrPath != "" {
		if !filepath.IsAbs(b.ocrPath) {
			return fail(Fail("invalid_argument", "COMPUTER_MCP_TESSERACT requires an absolute path"))
		}
		info, err := os.Stat(b.ocrPath)
		if err != nil {
			return fail(err)
		}
		if !info.Mode().IsRegular() {
			return fail(Fail("invalid_argument", "COMPUTER_MCP_TESSERACT must name a file"))
		}
	}
	w.SetProcessDpiAwarenessContext(w.DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2)
	clsid := syscall.GUID{Data1: 0xe22ad333, Data2: 0xb25f, Data3: 0x460c, Data4: [8]byte{0x83, 0xd0, 0x05, 0x81, 0x10, 0x73, 0x95, 0xc9}}
	if err := hr(w.CoCreateInstance(&clsid, nil, w.CLSCTX_INPROC_SERVER, &w.IID_IUIAutomation, unsafe.Pointer(&b.automation))); err != nil {
		return fail(err)
	}
	var a2 *w.IUIAutomation2
	if err := hr(b.automation.QueryInterface(&w.IID_IUIAutomation2, unsafe.Pointer(&a2))); err != nil {
		return fail(err)
	}
	// Pattern methods otherwise focus the element before invoking it.
	err := errors.Join(hr(a2.Put_ConnectionTimeout(500)), hr(a2.Put_TransactionTimeout(500)), hr(a2.Put_AutoSetFocus(0)))
	a2.Release()
	if err != nil {
		return fail(err)
	}
	if err = hr(b.automation.Get_ControlViewWalker(&b.walker)); err != nil {
		return fail(err)
	}
	if err = hr(b.automation.CreateCacheRequest(&b.cache)); err != nil {
		return fail(err)
	}
	for _, property := range []w.UIA_PROPERTY_ID{
		w.UIA_NamePropertyId, w.UIA_LocalizedControlTypePropertyId, w.UIA_BoundingRectanglePropertyId,
		w.UIA_AutomationIdPropertyId, w.UIA_FrameworkIdPropertyId, w.UIA_IsOffscreenPropertyId,
		w.UIA_IsEnabledPropertyId, w.UIA_HasKeyboardFocusPropertyId, w.UIA_IsPasswordPropertyId,
		w.UIA_ValueValuePropertyId, w.UIA_NativeWindowHandlePropertyId, w.UIA_ControlTypePropertyId,
		w.UIA_IsInvokePatternAvailablePropertyId, w.UIA_IsExpandCollapsePatternAvailablePropertyId,
		w.UIA_IsValuePatternAvailablePropertyId, w.UIA_ValueIsReadOnlyPropertyId,
		w.UIA_IsTogglePatternAvailablePropertyId, w.UIA_ToggleToggleStatePropertyId,
		w.UIA_IsSelectionItemPatternAvailablePropertyId, w.UIA_SelectionItemIsSelectedPropertyId,
		w.UIA_ExpandCollapseExpandCollapseStatePropertyId,
		w.UIA_IsLegacyIAccessiblePatternAvailablePropertyId, w.UIA_LegacyIAccessibleRolePropertyId,
		w.UIA_IsKeyboardFocusablePropertyId, w.UIA_IsScrollItemPatternAvailablePropertyId,
		w.UIA_RangeValueIsReadOnlyPropertyId, w.UIA_RangeValueValuePropertyId,
		w.UIA_LegacyIAccessibleStatePropertyId, w.UIA_LegacyIAccessibleValuePropertyId,
	} {
		if err = hr(b.cache.AddProperty(property)); err != nil {
			return fail(err)
		}
	}
	if err = hr(b.cache.Put_TreeScope(w.TreeScope_Element)); err != nil {
		return fail(err)
	}
	if err = hr(b.automation.CreateCacheRequest(&b.idCache)); err != nil {
		return fail(err)
	}
	if err = hr(b.idCache.AddProperty(w.UIA_AutomationIdPropertyId)); err != nil {
		return fail(err)
	}
	if err = hr(b.automation.CreateCacheRequest(&b.roleCache)); err != nil {
		return fail(err)
	}
	for _, property := range []w.UIA_PROPERTY_ID{w.UIA_ControlTypePropertyId, w.UIA_LocalizedControlTypePropertyId} {
		if err = hr(b.roleCache.AddProperty(property)); err != nil {
			return fail(err)
		}
	}
	return b, nil
}
func (b *winBackend) clear() {
	for _, e := range b.elements {
		e.Release()
	}
	b.elements = nil
}
func (b *winBackend) Close() {
	b.ReleaseCapture()
	b.clear()
	if b.idCache != nil {
		b.idCache.Release()
	}
	if b.roleCache != nil {
		b.roleCache.Release()
	}
	if b.cache != nil {
		b.cache.Release()
	}
	if b.walker != nil {
		b.walker.Release()
	}
	if b.automation != nil {
		b.automation.Release()
	}
	w.CoUninitialize()
}

func (b *winBackend) CaptureExpiry() <-chan time.Time { return b.readerExpiry }

func (b *winBackend) ReleaseCapture() {
	if b.idleReader != nil {
		b.idleReader.close()
	}
	b.idleReader, b.readerExpiry = nil, nil
}
func (b *winBackend) Status() (Status, error) {
	s := Status{Platform: "windows", Accessibility: true, ScreenCapture: true, OCR: b.ocrPath != "", Displays: []Display{}}
	s.ProcessAccess = processAccess(w.GetCurrentProcess()).ProcessAccess
	for i := 0; i < screenshot.NumActiveDisplays(); i++ {
		r := screenshot.GetDisplayBounds(i)
		s.Displays = append(s.Displays, Display{strconv.Itoa(i), Rect{float64(r.Min.X), float64(r.Min.Y), float64(r.Dx()), float64(r.Dy())}})
	}
	return s, nil
}
func hwnd(id string) (w.HWND, error) {
	handle, _, _ := strings.Cut(id, ":")
	n, err := strconv.ParseUint(handle, 10, 64)
	if err != nil || n == 0 || windowID(w.HWND(n)) != id {
		return 0, Fail("window_not_found", id)
	}
	return w.HWND(n), nil
}

func identifyWindow(h w.HWND) (id string, pid uint32, process w.HANDLE) {
	thread := w.GetWindowThreadProcessId(h, &pid)
	if thread == 0 {
		return "", 0, 0
	}
	process, _ = w.OpenProcess(w.PROCESS_QUERY_LIMITED_INFORMATION, 0, pid)
	if process == 0 {
		return "", 0, 0
	}
	var born, exit, kernel, user w.FILETIME
	ok, _ := w.GetProcessTimes(process, &born, &exit, &kernel, &user)
	var currentPID uint32
	if ok == 0 || w.GetWindowThreadProcessId(h, &currentPID) != thread || currentPID != pid {
		w.CloseHandle(process)
		return "", 0, 0
	}
	// A handle alone can be reused after a window closes. Include its GUI thread
	// and process lifetime to avoid resolving an old reference in a new process.
	return fmt.Sprintf("%d:%d:%d:%d", h, pid, thread, uint64(born.DwHighDateTime)<<32|uint64(born.DwLowDateTime)), pid, process
}

func windowID(h w.HWND) string {
	id, _, process := identifyWindow(h)
	if process != 0 {
		w.CloseHandle(process)
	}
	return id
}
func winRect(r w.RECT) Rect {
	return Rect{float64(r.Left), float64(r.Top), float64(r.Right - r.Left), float64(r.Bottom - r.Top)}
}

type windowEnumeration struct {
	owner            w.HWND
	allowUntitled    bool
	includeMinimized bool
	self             windowsAccess
	access           map[uint32]windowsAccess
	windows          []Window
	active           w.HWND
}

var enumerationMu sync.Mutex
var activeEnumeration *windowEnumeration

var windowCallback = syscall.NewCallback(func(handle uintptr, _ uintptr) uintptr {
	return activeEnumeration.collect(w.HWND(handle))
})

func (result *windowEnumeration) collect(h w.HWND) uintptr {
	owner, _ := w.GetWindow(h, w.GW_OWNER)
	if result.owner != 0 && owner != result.owner {
		return 1
	}
	minimized := w.IsIconic(h) != 0
	if w.IsWindowVisible(h) == 0 || minimized && !result.includeMinimized {
		return 1
	}
	var r w.RECT
	if ok, _ := w.GetWindowRect(h, &r); ok == 0 || r.Right <= r.Left || r.Bottom <= r.Top {
		return 1
	}
	buf := make([]uint16, 1024)
	n, _ := w.GetWindowTextW(h, &buf[0], int32(len(buf)))
	if n == 0 && (!result.allowUntitled || owner == 0) {
		return 1
	}
	id, pid, process := identifyWindow(h)
	if id == "" {
		return 1
	}
	defer w.CloseHandle(process)
	app := ""
	path := make([]uint16, 32768)
	size := uint32(len(path))
	if ok, _ := w.QueryFullProcessImageNameW(process, 0, &path[0], &size); ok != 0 {
		app = filepath.Base(syscall.UTF16ToString(path[:size]))
	}
	window := Window{ID: id, PID: int(pid), App: app, Title: syscall.UTF16ToString(buf[:n]), Bounds: winRect(r), Active: h == result.active}
	var class [256]uint16
	w.GetClassNameW(h, &class[0], int32(len(class)))
	window.ClassName = syscall.UTF16ToString(class[:])
	window.Minimized = minimized
	window.Maximized = w.IsZoomed(h) != 0
	style, _ := w.GetWindowLongPtrW(h, w.GWL_EXSTYLE)
	window.Topmost = style&uintptr(w.WS_EX_TOPMOST) != 0
	access, known := result.access[pid]
	if !known {
		access = processAccess(process)
		result.access[pid] = access
	}
	window.ProcessAccess = access.ProcessAccess
	window.InputRestriction = result.self.restriction(access)
	window.Cloaked = windowCloaked(h)
	if owner != 0 {
		var ownerPID uint32
		if w.GetWindowThreadProcessId(owner, &ownerPID) != 0 && ownerPID == pid {
			window.OwnerID = windowID(owner)
		}
	}
	if n == 0 && (window.OwnerID == "" || window.ClassName == "#32768") {
		return 1
	}
	if w.IsWindowEnabled(h) == 0 {
		popup := w.GetLastActivePopup(h)
		if popup != 0 && popup != h {
			window.BlockedBy = windowID(popup)
		}
	}
	result.windows = append(result.windows, window)
	if len(result.windows) >= 512 {
		return 0
	}
	return 1
}

func newWindowEnumeration(includeMinimized bool) *windowEnumeration {
	return &windowEnumeration{includeMinimized: includeMinimized, windows: []Window{}, active: w.GetForegroundWindow(), self: processAccess(w.GetCurrentProcess()), access: make(map[uint32]windowsAccess)}
}

func (b *winBackend) LookupWindow(id string, includeMinimized bool) (Window, error) {
	h, err := hwnd(id)
	if err != nil {
		return Window{}, err
	}
	if w.GetAncestor(h, w.GA_ROOT) != h {
		return Window{}, Fail("window_not_found", id)
	}
	r := newWindowEnumeration(includeMinimized)
	r.allowUntitled = true
	r.collect(h)
	if len(r.windows) != 1 || r.windows[0].ID != id {
		return Window{}, Fail("window_not_found", id)
	}
	return r.windows[0], nil
}

func (b *winBackend) Windows() ([]Window, error) {
	return b.ListWindows(false)
}
func (b *winBackend) ListWindows(includeMinimized bool) ([]Window, error) {
	return enumerateWindows(newWindowEnumeration(includeMinimized))
}
func (b *winBackend) OwnedPopups(target Window) ([]Window, error) {
	h, err := hwnd(target.ID)
	if err != nil {
		return nil, err
	}
	r := newWindowEnumeration(false)
	r.owner = h
	r.allowUntitled = true
	return enumerateWindows(r)
}
func enumerateWindows(result *windowEnumeration) ([]Window, error) {
	enumerationMu.Lock()
	defer enumerationMu.Unlock()
	activeEnumeration = result
	defer func() { activeEnumeration = nil }()
	ok, err := w.EnumWindows(windowCallback, 0)
	if ok == 0 && len(result.windows) < 512 {
		return nil, Fail("native_error", fmt.Sprint(err))
	}
	return result.windows, nil
}
func (b *winBackend) Window(target Window, action string, r Rect) error {
	h, err := hwnd(target.ID)
	if err != nil {
		return err
	}
	if action == "activate" {
		if w.GetForegroundWindow() == h {
			return nil
		}
		if w.IsIconic(h) != 0 {
			w.ShowWindow(h, w.SW_RESTORE)
		}
		if w.SetForegroundWindow(h) == 0 && w.GetForegroundWindow() != h {
			return Fail("activation_failed", fmt.Sprintf("Windows denied foreground activation; target_window_id=%s; foreground_window_id=%s", target.ID, windowID(w.GetForegroundWindow())))
		}
		return nil
	}
	switch action {
	case "minimize", "maximize", "restore", "show_noactivate":
		cmd := map[string]w.SHOW_WINDOW_CMD{"minimize": w.SW_MINIMIZE, "maximize": w.SW_MAXIMIZE, "restore": w.SW_RESTORE, "show_noactivate": w.SW_SHOWNOACTIVATE}[action]
		w.ShowWindow(h, cmd)
		return nil
	case "close":
		if ok, code := w.PostMessageW(h, w.WM_CLOSE, 0, 0); ok == 0 {
			return Fail("native_error", "WM_CLOSE: "+code.Error())
		}
		return nil
	case "topmost", "not_topmost":
		order := w.HWND_TOPMOST
		if action == "not_topmost" {
			order = w.HWND_NOTOPMOST
		}
		if ok, code := w.SetWindowPos(h, order, 0, 0, 0, 0, w.SWP_NOMOVE|w.SWP_NOSIZE|w.SWP_NOACTIVATE); ok == 0 {
			return Fail("native_error", code.Error())
		}
		return nil
	case "move":
	default:
		return Fail("unsupported_operation", action)
	}
	ok, code := w.SetWindowPos(h, 0, int32(r.X), int32(r.Y), int32(r.Width), int32(r.Height), w.SWP_NOZORDER|w.SWP_NOACTIVATE)
	if ok == 0 {
		return Fail("native_error", fmt.Sprint(code))
	}
	return nil
}
func cachedNode(e *w.IUIAutomationElement, id, parent string) (Element, error) {
	n, err := filteredNode(e, id != "", parent, ObserveOptions{})
	n.ID = id
	return n, err
}

func filteredNode(e *w.IUIAutomationElement, actions bool, parent string, options ObserveOptions) (Element, error) {
	n := Element{Parent: parent}
	var r w.RECT
	var name, role w.BSTR
	var enabled, focused, password w.BOOL
	// 优先比较定向查询字段，未命中时仍遍历子控件，但跳过其余属性转换。
	if actions {
		var aid w.BSTR
		if err := hr(e.Get_CachedAutomationId(&aid)); err != nil {
			return n, err
		}
		n.AutomationID = w.BstrToStrAndFree(aid)
		if options.AutomationID != "" && n.AutomationID != options.AutomationID {
			return n, nil
		}
	}
	if err := hr(e.Get_CachedLocalizedControlType(&role)); err != nil {
		return n, err
	}
	n.Role = w.BstrToStrAndFree(role)
	var kind w.UIA_CONTROLTYPE_ID
	if err := hr(e.Get_CachedControlType(&kind)); err != nil {
		return n, err
	}
	n.ControlType = controlTypeName(kind)
	if options.Role != "" && !strings.EqualFold(n.Role, options.Role) && !strings.EqualFold(n.ControlType, options.Role) {
		return n, nil
	}
	if err := hr(e.Get_CachedBoundingRectangle(&r)); err != nil {
		return n, err
	}
	if err := hr(e.Get_CachedName(&name)); err != nil {
		return n, err
	}
	n.Name = w.BstrToStrAndFree(name)
	if err := hr(e.Get_CachedIsPassword(&password)); err != nil {
		return n, err
	}
	if err := hr(e.Get_CachedIsEnabled(&enabled)); err != nil {
		return n, err
	}
	if err := hr(e.Get_CachedHasKeyboardFocus(&focused)); err != nil {
		return n, err
	}
	n.Bounds = winRect(r)
	n.Enabled = enabled != 0
	n.Focused = focused != 0
	n.Password = password != 0
	n.Offscreen = cachedBool(e, w.UIA_IsOffscreenPropertyId, true)
	if !n.Password {
		var v w.VARIANT
		readable := false
		if e.GetCachedPropertyValueEx(w.UIA_ValueValuePropertyId, 1, &v) >= 0 {
			readable = v.Vt == w.VT_BSTR
			if readable {
				n.Value = w.BstrToStr(*v.BstrVal())
			}
			w.VariantClear(&v)
		}
		if actions {
			cachedActions(e, &n, readable, kind)
			extraActions(e, &n, readable, kind)
			if kind == w.UIA_ListControlTypeId && n.Enabled && standardList(e) != 0 {
				if name, ok := listSelection(e); ok && utf8.RuneCountInString(name) <= 1024 {
					n.Value = name
					n.AvailableActions = append(n.AvailableActions, "select")
				}
			}
			if kind == w.UIA_ComboBoxControlTypeId && n.Enabled {
				h := standardCombo(e)
				if h == 0 {
					return n, nil
				}
				text, err := controlText(h, 2049)
				if err != nil {
					return n, err
				}
				n.Value = text
				if utf8.RuneCountInString(text) <= 1024 {
					n.AvailableActions = append(n.AvailableActions, "select")
				}
			}
		}
	}
	return n, nil
}
func runtimeID(e *w.IUIAutomationElement) (string, error) {
	var array *w.SAFEARRAY
	if err := hr(e.GetRuntimeId(&array)); err != nil {
		return "", err
	}
	if array == nil {
		return "", Fail("native_error", "UIA runtime ID is unavailable")
	}
	defer w.SafeArrayDestroy(array)
	var lower, upper int32
	if err := hr(w.SafeArrayGetLBound(array, 1, &lower)); err != nil {
		return "", err
	}
	if err := hr(w.SafeArrayGetUBound(array, 1, &upper)); err != nil {
		return "", err
	}
	if upper < lower || upper-lower > 128 {
		var kind w.UIA_CONTROLTYPE_ID
		e.Get_CachedControlType(&kind)
		return "", Fail("native_error", fmt.Sprintf("invalid UIA runtime ID [%d,%d] for %s", lower, upper, controlTypeName(kind)))
	}
	var data *int32
	if err := hr(w.SafeArrayAccessData(array, unsafe.Pointer(&data))); err != nil {
		return "", err
	}
	id := fmt.Sprint(unsafe.Slice(data, int(upper-lower+1)))
	w.SafeArrayUnaccessData(array)
	return id, nil
}
func matchesQuery(e *w.IUIAutomationElement, o ObserveOptions) (bool, error) {
	if o.AutomationID != "" {
		var aid w.BSTR
		if err := hr(e.Get_CachedAutomationId(&aid)); err != nil {
			return false, err
		}
		return w.BstrToStrAndFree(aid) == o.AutomationID, nil
	}
	var kind w.UIA_CONTROLTYPE_ID
	if err := hr(e.Get_CachedControlType(&kind)); err != nil {
		return false, err
	}
	if strings.EqualFold(controlTypeName(kind), o.Role) {
		return true, nil
	}
	var role w.BSTR
	if err := hr(e.Get_CachedLocalizedControlType(&role)); err != nil {
		return false, err
	}
	return strings.EqualFold(w.BstrToStrAndFree(role), o.Role), nil
}

func (b *winBackend) Observe(ctx context.Context, target Window, options ObserveOptions) ([]Element, Truncation, error) {
	h, err := hwnd(target.ID)
	if err != nil {
		return nil, 0, err
	}
	var root *w.IUIAutomationElement
	if options.RootID != "" {
		previous := b.elements[options.RootID]
		if previous == nil {
			return nil, 0, Fail("stale_snapshot", "subtree root")
		}
		err = hr(previous.BuildUpdatedCache(b.cache, &root))
	} else {
		err = hr(b.automation.ElementFromHandleBuildCache(h, b.cache, &root))
	}
	if err != nil {
		return nil, 0, err
	}
	if root == nil {
		return nil, 0, Fail("native_error", "UIA reported no root element")
	}
	defer root.Release()
	b.clear()
	b.elements = map[string]*w.IUIAutomationElement{}
	out := []Element{}
	var truncated Truncation
	providerError := func(operation string, err error) {
		if b.logUIADiagnostics && truncated&TruncatedProviderError == 0 {
			fmt.Fprintf(os.Stderr, "computer-mcp uia_traversal operation=%s error=%q\n", operation, err.Error())
		}
		truncated |= TruncatedProviderError
	}
	deadline := time.Now().Add(3 * time.Second)
	scanned := 0
	full := func() bool {
		switch {
		case ctx.Err() != nil:
		case len(out) >= options.Limit:
			truncated |= TruncatedElementLimit
		case scanned >= 5000:
			truncated |= TruncatedNodeLimit
		case time.Now().After(deadline):
			truncated |= TruncatedTimeLimit
		default:
			return false
		}
		return true
	}
	var visit func(*w.IUIAutomationElement, string, int)
	cache := b.cache
	if options.AutomationID != "" {
		cache = b.idCache
	} else if options.Role != "" {
		cache = b.roleCache
	}
	var framework w.BSTR
	rootFramework := ""
	if root.Get_CachedFrameworkId(&framework) >= 0 {
		rootFramework = w.BstrToStrAndFree(framework)
	}
	visit = func(e *w.IUIAutomationElement, parent string, depth int) {
		scanned++
		var err error
		// 定向查询仍按原预算遍历。只有命中节点才跨进程获取完整属性。
		node := e
		match := true
		if cache != b.cache && depth > 0 {
			match, err = matchesQuery(e, options)
			if err != nil {
				providerError("query", err)
			}
			if match {
				node = nil
				if err := hr(e.BuildUpdatedCache(b.cache, &node)); err != nil {
					providerError("refresh", err)
					match = false
				} else if node == nil {
					providerError("refresh", Fail("native_error", "empty UIA cache"))
					match = false
				} else {
					defer node.Release()
				}
			}
		}
		if match {
			n, err := filteredNode(node, true, parent, options)
			if err != nil {
				providerError("cached_properties", err)
			} else if options.Includes(n) {
				// Some system menu items have empty IDs. Their identity is
				// irrelevant to a filtered lookup of another control. Keep the
				// scan, time and depth limits on all nodes, including nonmatches.
				id, err := runtimeID(node)
				if err != nil {
					providerError("runtime_id", err)
					return
				}
				if b.elements[id] != nil {
					return
				}
				n.ID = id
				n.Framework = rootFramework
				node.AddRef()
				b.elements[id] = node
				out = append(out, n)
				parent = id
			}
		}
		var child *w.IUIAutomationElement
		if err := hr(b.walker.GetFirstChildElementBuildCache(e, cache, &child)); err != nil {
			providerError("first_child", err)
			return
		}
		for child != nil {
			if full() {
				child.Release()
				return
			}
			if depth >= options.MaxDepth {
				child.Release()
				truncated |= TruncatedDepthLimit
				return
			}
			visit(child, parent, depth+1)
			var next *w.IUIAutomationElement
			code := b.walker.GetNextSiblingElementBuildCache(child, cache, &next)
			child.Release()
			if err := hr(code); err != nil {
				providerError("next_sibling", err)
				return
			}
			child = next
		}
	}
	if !full() {
		visit(root, "", 0)
	}
	if err := ctx.Err(); err != nil {
		return nil, truncated, err
	}
	return out, truncated, nil
}
func (b *winBackend) Resolve(id string) (Element, error) {
	e := b.elements[id]
	if e == nil {
		return Element{}, Fail("stale_snapshot", id)
	}
	// The Windows 10 UIA proxy can refresh a cache after its HWND is destroyed.
	var handle w.HWND
	if err := hr(e.Get_CachedNativeWindowHandle(&handle)); err != nil {
		return Element{}, err
	}
	if handle != 0 && w.IsWindow(handle) == 0 {
		return Element{}, Fail("stale_snapshot", id)
	}
	var updated *w.IUIAutomationElement
	if e.BuildUpdatedCache(b.cache, &updated) < 0 {
		return Element{}, Fail("stale_snapshot", id)
	}
	defer updated.Release()
	return cachedNode(updated, id, "")
}
func (b *winBackend) Focus(target Window) (Element, error) {
	h, err := hwnd(target.ID)
	if err != nil {
		return Element{}, err
	}
	if w.GetForegroundWindow() != h {
		return Element{}, nil
	}
	var e *w.IUIAutomationElement
	if err := hr(b.automation.GetFocusedElementBuildCache(b.cache, &e)); err != nil {
		return Element{}, err
	}
	if e == nil {
		return Element{}, nil
	}
	defer e.Release()
	var pid int32
	if err := hr(e.Get_CurrentProcessId(&pid)); err != nil {
		return Element{}, err
	}
	if int(pid) != target.PID {
		return Element{}, nil
	}
	return cachedNode(e, "", "")
}
func (b *winBackend) Capture(ctx context.Context, r Rect, width int) (Capture, error) {
	if err := ctx.Err(); err != nil {
		return Capture{}, err
	}
	if r.Width*r.Height > 40_000_000 {
		return Capture{}, Fail("invalid_argument", "capture region exceeds 40 million pixels; provide a smaller region")
	}
	ReportStage(ctx, "capture_image")
	source, err := captureWindowsScreen(r)
	if err != nil {
		return Capture{}, err
	}
	ReportStage(ctx, "capture_encode")
	return encodeCapture(source, width)
}

func captureWindowsScreen(r Rect) (*image.RGBA, error) {
	img, err := screenshot.Capture(int(r.X), int(r.Y), int(r.Width), int(r.Height))
	if err != nil {
		return nil, Fail("native_error", err.Error())
	}
	return img, nil
}

func (b *winBackend) SampleScreen(ctx context.Context, region Rect, maxWidth, maxHeight int) (ScreenSample, error) {
	if err := ctx.Err(); err != nil {
		return ScreenSample{}, err
	}
	img, err := captureWindowsScreen(region)
	capturedAt := time.Now()
	if err != nil {
		return ScreenSample{}, err
	}
	if err := ctx.Err(); err != nil {
		return ScreenSample{}, err
	}
	if img.Bounds().Dx() > maxWidth || img.Bounds().Dy() > maxHeight {
		img = scaleCapture(img, maxWidth, maxHeight)
	}
	return ScreenSample{Image: img, CapturedAt: capturedAt}, nil
}

func scaleCapture(source image.Image, maxWidth, maxHeight int) *image.RGBA {
	w, h := float64(source.Bounds().Dx()), float64(source.Bounds().Dy())
	scale := math.Min(1, math.Min(float64(maxWidth)/w, float64(maxHeight)/h))
	resized := image.NewRGBA(image.Rect(0, 0, max(1, int(w*scale)), max(1, int(h*scale))))
	draw.ApproxBiLinear.Scale(resized, resized.Bounds(), source, source.Bounds(), draw.Src, nil)
	return resized
}

func encodeCapture(source image.Image, width int) (Capture, error) {
	img := source
	if img.Bounds().Dx() > width || img.Bounds().Dy() > 2560 {
		img = scaleCapture(source, width, 2560)
	}
	return EncodeFrame(img)
}
func (b *winBackend) CheckPoint(target Window, p Point, _ bool) error {
	_, err := checkWindowsPoint(&target, w.POINT{X: int32(p.X), Y: int32(p.Y)})
	return err
}

func checkWindowsPoint(target *Window, point w.POINT) (w.HWND, error) {
	var h w.HWND
	if target != nil {
		var err error
		h, err = hwnd(target.ID)
		if err != nil {
			return 0, err
		}
	}
	hit := w.WindowFromPoint(point)
	root := w.GetAncestor(hit, w.GA_ROOT)
	if target == nil || root == h {
		return root, nil
	}
	return 0, windowsPointFailure(*target, point, hit, root, "other_window_at_point", nil)
}

func (b *winBackend) ClickWindowHit(target *Window, p Point) (ClickHit, error) {
	point := w.POINT{X: int32(p.X), Y: int32(p.Y)}
	root, err := checkWindowsPoint(target, point)
	if err != nil {
		return ClickHit{}, err
	}
	result := ClickHit{DesktopPoint: Point{X: float64(point.X), Y: float64(point.Y)}}
	if target != nil {
		result.WindowID = target.ID
	} else if root != 0 {
		result.WindowID = windowID(root)
	}
	return result, nil
}

func (b *winBackend) ClickHit(ctx context.Context, p Point) ClickHit {
	point := w.POINT{X: int32(p.X), Y: int32(p.Y)}
	hit := w.WindowFromPoint(point)
	result := ClickHit{
		DesktopPoint: Point{X: float64(point.X), Y: float64(point.Y)},
		WindowID:     windowID(w.GetAncestor(hit, w.GA_ROOT)),
	}
	if hit == 0 {
		result.ControlError = "no window at point"
		return result
	}
	var element *w.IUIAutomationElement
	if err := hr(b.automation.ElementFromPointBuildCache(point, b.cache, &element)); err != nil {
		result.ControlError = err.Error()
		return result
	}
	if element == nil {
		result.ControlError = "UIA reported no element at point"
		return result
	}
	defer element.Release()
	if ctx.Err() != nil {
		return result
	}
	node, err := cachedNode(element, "", "")
	if err != nil {
		result.ControlError = err.Error()
		return result
	}
	if w.WindowFromPoint(point) != hit || !node.Bounds.Contains(result.DesktopPoint) {
		result.ControlError = "UIA element bounds or window hit could not be verified"
		return result
	}
	result.Control = &ControlSummary{Role: node.Role, Bounds: node.Bounds}
	if !node.Password {
		result.Control.Name = node.Name
	}
	return result
}

func windowsPointFailure(target Window, point w.POINT, hit, root w.HWND, reason string, cause error) error {
	info := &PointContext{Space: "screen", Point: Point{X: float64(point.X), Y: float64(point.Y)}, WindowBounds: target.Bounds}
	failure := &Error{Code: "target_obscured", PointContext: info}
	detail := fmt.Sprintf("target_window_id=%s; desktop_point=(%d,%d)", target.ID, point.X, point.Y)
	if hit == 0 || root == 0 {
		info.HitRelation = "no_window"
		failure.Detail = "reason=no_window_at_point; " + detail
		return failure
	}
	owner, _ := w.GetWindow(root, w.GW_OWNER)
	info.HitRootWindowID = windowID(root)
	var pid uint32
	if w.GetWindowThreadProcessId(root, &pid) != 0 && pid != 0 {
		info.HitRelation = "other_process"
		if int(pid) == target.PID {
			info.HitRelation = "same_process"
			if h, err := hwnd(target.ID); err == nil && root != h && ownedByWindow(root, h, pid) {
				info.HitRelation = "owned_popup"
			}
			var rect w.RECT
			if ok, _ := w.GetWindowRect(root, &rect); ok != 0 {
				failure.SuggestedRegion = overlayRegion(winRect(rect), info.Point)
			}
		}
	}
	detail = fmt.Sprintf("reason=%s; %s; hit_window_id=%s; hit_root_window_id=%s; hit_owner_window_id=%s", reason, detail, windowID(hit), info.HitRootWindowID, windowID(owner))
	if cause != nil {
		detail += "; " + cause.Error()
	}
	failure.Detail = detail
	return failure
}

// Offer a bounded observation, never redirect input to a covering window.
func overlayRegion(bounds Rect, point Point) *Rect {
	if !bounds.Valid() || !bounds.Contains(point) {
		return nil
	}
	width, height := min(bounds.Width, 480), min(bounds.Height, 320)
	x := max(bounds.X, min(point.X-240, bounds.X+bounds.Width-width))
	y := max(bounds.Y, min(point.Y-160, bounds.Y+bounds.Height-height))
	return &Rect{X: x, Y: y, Width: width, Height: height}
}

func ownedByWindow(popup, target w.HWND, targetPID uint32) bool {
	for h, depth := popup, 0; h != 0 && depth < 64; depth++ {
		var pid uint32
		if w.GetWindowThreadProcessId(h, &pid) == 0 || pid != targetPID {
			return false
		}
		if h == target {
			return true
		}
		h, _ = w.GetWindow(h, w.GW_OWNER)
	}
	return false
}

func (b *winBackend) ElementClickPoint(ctx context.Context, target Window, e Element) (Point, error) {
	p := e.Bounds.Center()
	h, err := hwnd(target.ID)
	if err != nil {
		return Point{}, err
	}
	point := w.POINT{X: int32(p.X), Y: int32(p.Y)}
	hit := w.WindowFromPoint(point)
	root := w.GetAncestor(hit, w.GA_ROOT)
	if root == h {
		if !target.Bounds.Contains(p) {
			return Point{}, Fail("stale_snapshot", "element is outside window")
		}
		return p, nil
	}
	if !ownedByWindow(root, h, uint32(target.PID)) {
		return Point{}, windowsPointFailure(target, point, hit, root, "other_window_at_point", nil)
	}
	var rect w.RECT
	if ok, code := w.GetWindowRect(root, &rect); ok == 0 {
		return Point{}, windowsPointFailure(target, point, hit, root, "popup_bounds_unverified", code)
	}
	if e.Bounds.X < float64(rect.Left) || e.Bounds.Y < float64(rect.Top) || e.Bounds.X+e.Bounds.Width > float64(rect.Right) || e.Bounds.Y+e.Bounds.Height > float64(rect.Bottom) {
		return Point{}, windowsPointFailure(target, point, hit, root, "element_outside_popup", nil)
	}
	matched, err := b.popupElementAtPoint(ctx, point, b.elements[e.ID])
	if contextErr := ctx.Err(); contextErr != nil {
		return Point{}, contextErr
	}
	if err != nil {
		return Point{}, windowsPointFailure(target, point, hit, root, "popup_element_unverified", err)
	}
	if !matched {
		return Point{}, windowsPointFailure(target, point, hit, root, "popup_element_mismatch", nil)
	}
	// UIA calls can block while the popup moves, closes, or loses foreground.
	current := w.WindowFromPoint(point)
	currentRoot := w.GetAncestor(current, w.GA_ROOT)
	if current != hit || currentRoot != root || !ownedByWindow(root, h, uint32(target.PID)) {
		return Point{}, windowsPointFailure(target, point, current, currentRoot, "popup_hit_changed", nil)
	}
	if foreground := w.GetForegroundWindow(); foreground != h {
		return Point{}, Fail("not_active", fmt.Sprintf("target_window_id=%s; foreground_window_id=%s", target.ID, windowID(foreground)))
	}
	return p, nil
}

func (b *winBackend) popupElementAtPoint(ctx context.Context, point w.POINT, expected *w.IUIAutomationElement) (bool, error) {
	var hit *w.IUIAutomationElement
	if err := hr(b.automation.ElementFromPoint(point, &hit)); err != nil {
		return false, err
	}
	if hit == nil {
		return false, errors.New("UIA reported no element at the popup point")
	}
	defer hit.Release()
	// Hit testing can return a decorative child omitted by the observed control view.
	var control *w.IUIAutomationElement
	if err := hr(b.walker.NormalizeElement(hit, &control)); err != nil {
		return false, err
	}
	if control == nil {
		return false, errors.New("UIA reported no control at the popup point")
	}
	for depth := 0; control != nil; depth++ {
		defer control.Release()
		if err := ctx.Err(); err != nil {
			return false, err
		}
		var same w.BOOL
		if err := hr(b.automation.CompareElements(expected, control, &same)); err != nil || same != 0 {
			return same != 0, err
		}
		// A button can expose its icon or text as a separate UIA element.
		// Stop at the first control that could handle the action itself.
		var kind w.UIA_CONTROLTYPE_ID
		if err := hr(control.Get_CurrentControlType(&kind)); err != nil {
			return false, err
		}
		if (kind != w.UIA_ImageControlTypeId && kind != w.UIA_TextControlTypeId) || depth == 63 {
			break
		}
		var parent *w.IUIAutomationElement
		if err := hr(b.walker.GetParentElement(control, &parent)); err != nil {
			return false, err
		}
		control = parent
	}
	return false, nil
}
func (b *winBackend) CaptureWindow(ctx context.Context, target Window, region Rect, width int) (Capture, error) {
	var capture Capture
	var encodeErr error
	err := b.InspectWindow(ctx, target, region, width, func(img *image.RGBA) {
		ReportStage(ctx, "capture_encode")
		capture, encodeErr = encodeCapture(img, width)
	})
	if err != nil {
		return Capture{}, err
	}
	return capture, encodeErr
}

func (b *winBackend) InspectWindow(ctx context.Context, target Window, region Rect, width int, visit func(*image.RGBA)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	h, err := hwnd(target.ID)
	if err != nil {
		return err
	}
	var rect w.RECT
	if ok, _ := w.GetWindowRect(h, &rect); ok == 0 {
		return Fail("native_error", "GetWindowRect failed")
	}
	bounds := winRect(rect)
	if bounds != target.Bounds {
		return Fail("stale_snapshot", "window geometry changed")
	}
	wid, height := int(rect.Right-rect.Left), int(rect.Bottom-rect.Top)
	if wid <= 0 || height <= 0 || int64(wid)*int64(height) > 40_000_000 {
		return Fail("invalid_argument", "window exceeds 40 million source pixels")
	}
	crop := image.Rect(int(region.X-bounds.X), int(region.Y-bounds.Y), int(region.X-bounds.X+region.Width), int(region.Y-bounds.Y+region.Height))
	if crop.Empty() || !crop.In(image.Rect(0, 0, wid, height)) {
		return Fail("invalid_argument", "capture region is outside window")
	}
	dc := w.CreateCompatibleDC(0)
	if dc == 0 {
		return Fail("native_error", "CreateCompatibleDC failed")
	}
	defer w.DeleteDC(dc)
	info := w.BITMAPINFO{BmiHeader: w.BITMAPINFOHEADER{BiSize: uint32(unsafe.Sizeof(w.BITMAPINFOHEADER{})), BiWidth: int32(wid), BiHeight: -int32(height), BiPlanes: 1, BiBitCount: 32, BiCompression: w.BI_RGB}}
	var bits unsafe.Pointer
	bitmap, code := w.CreateDIBSection(dc, &info, w.DIB_RGB_COLORS, unsafe.Pointer(&bits), 0, 0)
	if bitmap == 0 {
		return Fail("native_error", fmt.Sprint(code))
	}
	defer w.DeleteObject(w.HGDIOBJ(bitmap))
	previous := w.SelectObject(dc, w.HGDIOBJ(bitmap))
	if previous == 0 {
		return Fail("native_error", "SelectObject failed")
	}
	defer w.SelectObject(dc, previous)
	ReportStage(ctx, "capture_image")
	if w.PrintWindow(h, dc, w.PRINT_WINDOW_FLAGS(w.PW_RENDERFULLCONTENT)) == 0 {
		return Fail("native_error", "PrintWindow failed; no screen fallback was used")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if w.GdiFlush() == 0 {
		return Fail("native_error", "GdiFlush")
	}
	pixels := unsafe.Slice((*byte)(bits), wid*height*4)
	visit(windowPixels(pixels, wid, crop, width))
	return ctx.Err()
}

// The view borrows the DIB until the caller releases the bitmap. The scaler
// interpolates each channel independently, so swap B/R only on output pixels.
func windowPixels(pixels []byte, wid int, crop image.Rectangle, width int) *image.RGBA {
	start := (crop.Min.Y*wid + crop.Min.X) * 4
	src := &image.RGBA{Pix: pixels[start:], Stride: wid * 4, Rect: image.Rect(0, 0, crop.Dx(), crop.Dy())}
	if width > 0 && (crop.Dx() > width || crop.Dy() > 2560) {
		src = scaleCapture(src, width, 2560)
	}
	for y := range src.Rect.Dy() {
		row := src.Pix[y*src.Stride : y*src.Stride+src.Rect.Dx()*4]
		for len(row) >= 4 {
			row[0], row[2], row[3] = row[2], row[0], 255
			row = row[4:]
		}
	}
	return src
}
func send(events []w.INPUT) error {
	if len(events) == 0 {
		return nil
	}
	sent, code := w.SendInput(uint32(len(events)), &events[0], int32(unsafe.Sizeof(w.INPUT{})))
	if int(sent) != len(events) {
		return Fail("native_error", fmt.Sprintf("SendInput sent %d/%d events (error %v); UIPI or desktop restrictions may apply", sent, len(events), code))
	}
	return nil
}
func mouse(flags w.MOUSE_EVENT_FLAGS, data uint32) w.INPUT {
	v := w.INPUT{Type_: w.INPUT_MOUSE}
	v.Mi().DwFlags = flags
	v.Mi().MouseData = data
	return v
}
func keyboard(key w.VIRTUAL_KEY, scan uint16, flags w.KEYBD_EVENT_FLAGS) w.INPUT {
	v := w.INPUT{Type_: w.INPUT_KEYBOARD}
	v.Ki().WVk = key
	v.Ki().WScan = scan
	v.Ki().DwFlags = flags
	return v
}
func move(p Point) error {
	if ok, code := w.SetCursorPos(int32(p.X), int32(p.Y)); ok == 0 {
		return Fail("native_error", fmt.Sprint(code))
	}
	return nil
}

func (*winBackend) PointerState() (PointerState, error) {
	for _, key := range []w.VIRTUAL_KEY{w.VK_LBUTTON, w.VK_RBUTTON, w.VK_MBUTTON, w.VK_XBUTTON1, w.VK_XBUTTON2, w.VK_CONTROL, w.VK_SHIFT, w.VK_MENU, w.VK_LWIN, w.VK_RWIN, w.VK_ESCAPE} {
		if w.GetAsyncKeyState(int32(key)) < 0 {
			return PointerState{}, Fail("user_takeover", "mouse button, modifier or Escape down")
		}
	}
	var p w.POINT
	if ok, code := w.GetCursorPos(&p); ok == 0 {
		return PointerState{}, Fail("native_error", "GetCursorPos: "+code.Error())
	}
	var last w.LASTINPUTINFO
	last.CbSize = uint32(unsafe.Sizeof(last))
	if w.GetLastInputInfo(&last) == 0 {
		return PointerState{}, Fail("native_error", "GetLastInputInfo")
	}
	return PointerState{Position: Point{X: float64(p.X), Y: float64(p.Y)}, LastInput: last.DwTime}, nil
}
func keyCode(k string) w.VIRTUAL_KEY {
	if len(k) == 1 {
		if k[0] >= 'a' && k[0] <= 'z' {
			return w.VIRTUAL_KEY(k[0] - 32)
		}
		return w.VIRTUAL_KEY(k[0])
	}
	if k[0] == 'f' {
		n, _ := strconv.Atoi(k[1:])
		return w.VIRTUAL_KEY(int(w.VK_F1) + n - 1)
	}
	return map[string]w.VIRTUAL_KEY{"ctrl": w.VK_CONTROL, "alt": w.VK_MENU, "shift": w.VK_SHIFT, "meta": w.VK_LWIN, "enter": w.VK_RETURN, "tab": w.VK_TAB, "escape": w.VK_ESCAPE, "space": w.VK_SPACE, "backspace": w.VK_BACK, "delete": w.VK_DELETE, "home": w.VK_HOME, "end": w.VK_END, "pageup": w.VK_PRIOR, "pagedown": w.VK_NEXT, "left": w.VK_LEFT, "right": w.VK_RIGHT, "up": w.VK_UP, "down": w.VK_DOWN}[k]
}
func (b *winBackend) Input(ctx context.Context, op string, in Input) (result error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(in.HoldKeys) > 0 {
		downs, ups := []w.INPUT{}, []w.INPUT{}
		for _, k := range in.HoldKeys {
			flags := w.KEYBD_EVENT_FLAGS(0)
			if k == "meta" {
				flags = w.KEYEVENTF_EXTENDEDKEY
			}
			downs = append(downs, keyboard(keyCode(k), 0, flags))
			ups = append([]w.INPUT{keyboard(keyCode(k), 0, flags|w.KEYEVENTF_KEYUP)}, ups...)
		}
		defer func() { result = errors.Join(result, send(ups)) }()
		if err := send(downs); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	switch op {
	case "move":
		return move(in.Point)
	case "type":
		chars := utf16.Encode([]rune(in.Text))
		for start := 0; start < len(chars); {
			if err := ctx.Err(); err != nil {
				return err
			}
			events := make([]w.INPUT, 0, 128)
			for start < len(chars) && len(events) < 128 {
				c := chars[start]
				// 保持 UTF-16 代理对在同一批次，避免在两个码元之间取消。
				if len(events) == 126 && c >= 0xd800 && c <= 0xdbff {
					break
				}
				start++
				if c == '\r' || c == '\n' {
					if c == '\r' && start < len(chars) && chars[start] == '\n' {
						start++
					}
					// VK_PACKET control characters are not Enter key events in all editors.
					events = append(events, keyboard(w.VK_RETURN, 0, 0), keyboard(w.VK_RETURN, 0, w.KEYEVENTF_KEYUP))
				} else {
					events = append(events, keyboard(0, c, w.KEYEVENTF_UNICODE), keyboard(0, c, w.KEYEVENTF_UNICODE|w.KEYEVENTF_KEYUP))
				}
			}
			if err := send(events); err != nil {
				ups := make([]w.INPUT, 0, len(events)/2)
				for i := len(events) - 1; i >= 0; i -= 2 {
					ups = append(ups, events[i])
				}
				return errors.Join(err, send(ups))
			}
		}
		return nil
	case "key":
		downs, ups := []w.INPUT{}, []w.INPUT{}
		for _, k := range in.Keys {
			code := keyCode(k)
			flags := w.KEYBD_EVENT_FLAGS(0)
			switch k {
			case "meta", "delete", "home", "end", "pageup", "pagedown", "left", "right", "up", "down":
				flags = w.KEYEVENTF_EXTENDEDKEY
			}
			downs = append(downs, keyboard(code, 0, flags))
			ups = append([]w.INPUT{keyboard(code, 0, flags|w.KEYEVENTF_KEYUP)}, ups...)
		}
		err := send(append(downs, ups...))
		if err != nil {
			return errors.Join(err, send(ups))
		}
		return nil
	case "click":
		if err := move(in.Point); err != nil {
			return err
		}
		down, up := w.MOUSEEVENTF_LEFTDOWN, w.MOUSEEVENTF_LEFTUP
		if in.Button == "right" {
			down, up = w.MOUSEEVENTF_RIGHTDOWN, w.MOUSEEVENTF_RIGHTUP
		}
		if in.Button == "middle" {
			down, up = w.MOUSEEVENTF_MIDDLEDOWN, w.MOUSEEVENTF_MIDDLEUP
		}
		events := []w.INPUT{}
		for i := 0; i < in.Count; i++ {
			events = append(events, mouse(down, 0), mouse(up, 0))
		}
		err := send(events)
		if err != nil {
			return errors.Join(err, send([]w.INPUT{mouse(up, 0)}))
		}
		return nil
	case "scroll":
		if err := move(in.Point); err != nil {
			return err
		}
		events := []w.INPUT{}
		if in.DY != 0 {
			events = append(events, mouse(w.MOUSEEVENTF_WHEEL, uint32(int32(-in.DY*120))))
		}
		if in.DX != 0 {
			events = append(events, mouse(w.MOUSEEVENTF_HWHEEL, uint32(int32(in.DX*120))))
		}
		return send(events)
	case "drag":
		if err := move(in.Path[0]); err != nil {
			return err
		}
		if err := send([]w.INPUT{mouse(w.MOUSEEVENTF_LEFTDOWN, 0)}); err != nil {
			return errors.Join(err, send([]w.INPUT{mouse(w.MOUSEEVENTF_LEFTUP, 0)}))
		}
		_, result := moveDrag(ctx, in, move)
		return errors.Join(result, send([]w.INPUT{mouse(w.MOUSEEVENTF_LEFTUP, 0)}))
	}
	return Fail("invalid_argument", op)
}
