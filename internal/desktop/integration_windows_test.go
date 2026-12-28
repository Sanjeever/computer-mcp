package desktop

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	w "github.com/zzl/go-win32api/v2/win32"
)

const fixtureDialogTitle = "Computer MCP owned fixture dialog"
const fixtureMenuItem = "Select fixture menu item"

type windowsFixture struct {
	Window      Window
	Editor      w.HWND
	Canvas      w.HWND
	InactiveID  string
	Popup       w.HWND
	PopupCover  w.HWND
	WindowCover w.HWND
	ActionEdit  w.HWND
	ActionBox   w.HWND
	ActionCombo w.HWND
	ActionList  w.HWND
}

func TestWindowsFixtureProcess(t *testing.T) {
	if os.Getenv("COMPUTER_MCP_WINDOWS_FIXTURE") != "1" {
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	w.SetProcessDpiAwarenessContext(w.DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2)
	editorClass := "EDIT"
	if os.Getenv("COMPUTER_MCP_WINDOWS_RICHEDIT") == "1" {
		library, err := syscall.LoadDLL("Msftedit.dll")
		if err != nil {
			t.Fatal(err)
		}
		defer library.Release()
		editorClass = "RICHEDIT50W"
	}
	root, code := w.CreateWindowExW(0, w.StrToPwstr("STATIC"), w.StrToPwstr("Computer MCP Windows fixture"), w.WS_OVERLAPPEDWINDOW|w.WS_VISIBLE, 100, 100, 1155, 700, 0, 0, 0, nil)
	if root == 0 {
		t.Fatal(code)
	}
	defer w.DestroyWindow(root)
	dialogTest := os.Getenv("COMPUTER_MCP_WINDOWS_DIALOG_TEST") == "1"
	editorTop, editorHeight := int32(12), int32(500)
	if dialogTest {
		editorTop, editorHeight = 72, 440
	}
	editor, code := w.CreateWindowExW(w.WS_EX_CLIENTEDGE, w.StrToPwstr(editorClass), w.StrToPwstr(""), w.WS_CHILD|w.WS_VISIBLE|w.WS_VSCROLL|w.WINDOW_STYLE(w.ES_MULTILINE|w.ES_AUTOVSCROLL|w.ES_WANTRETURN), 12, editorTop, 1100, editorHeight, root, 0, 0, nil)
	if editor == 0 {
		t.Fatal(code)
	}
	canvas, code := w.CreateWindowExW(0, w.StrToPwstr("STATIC"), w.StrToPwstr(""), w.WS_CHILD|w.WS_VISIBLE|w.WINDOW_STYLE(w.SS_NOTIFY), 12, 530, 1100, 100, root, 0, 0, nil)
	if canvas == 0 {
		t.Fatal(code)
	}
	var openDialog w.HWND
	if dialogTest {
		openDialog, code = w.CreateWindowExW(0, w.StrToPwstr("BUTTON"), w.StrToPwstr("Open fixture dialog"), w.WS_CHILD|w.WS_VISIBLE|w.WS_TABSTOP, 20, 20, 160, 36, root, 0, 0, nil)
		if openDialog == 0 {
			t.Fatal(code)
		}
	}
	fixture := windowsFixture{Editor: editor, Canvas: canvas}
	targets := []w.HWND{canvas, root, editor}
	var actionButton w.HWND
	if os.Getenv("COMPUTER_MCP_ACTION_TARGET") == "1" {
		other, code := w.CreateWindowExW(0, w.StrToPwstr("STATIC"), w.StrToPwstr("Background actions"), w.WS_OVERLAPPEDWINDOW, 200, 200, 450, 280, 0, 0, 0, nil)
		if other == 0 {
			t.Fatal(code)
		}
		defer w.DestroyWindow(other)
		control := func(class, name string, style w.WINDOW_STYLE, y int32) w.HWND {
			child, code := w.CreateWindowExW(0, w.StrToPwstr(class), w.StrToPwstr(name), w.WS_CHILD|w.WS_VISIBLE|style, 10, y, 300, 32, other, 0, 0, nil)
			if child == 0 {
				t.Fatal(code)
			}
			return child
		}
		fixture.ActionEdit = control("EDIT", "", 0, 10)
		fixture.ActionBox = control("BUTTON", "Fixture checkbox", w.WINDOW_STYLE(w.BS_AUTOCHECKBOX), 60)
		actionButton = control("BUTTON", "Fixture submit", 0, 110)
		if os.Getenv("COMPUTER_MCP_LIST_FIXTURE") == "1" {
			w.SetWindowTextW(actionButton, w.StrToPwstr("Fixture submit…"))
			fixture.ActionList = control("LISTBOX", "", w.WINDOW_STYLE(w.LBS_NOTIFY), 160)
			for _, name := range []string{"Canada", "China", "Chile"} {
				text := w.StrToPwstr(name)
				index, _ := w.SendMessageW(fixture.ActionList, w.LB_ADDSTRING, 0, w.LPARAM(uintptr(unsafe.Pointer(text))))
				runtime.KeepAlive(text)
				if int32(index) < 0 {
					t.Fatal("fixture list initialization failed")
				}
			}
		}
		if os.Getenv("COMPUTER_MCP_FORM") == "1" {
			fixture.ActionCombo = control("COMBOBOX", "", w.WINDOW_STYLE(w.CBS_DROPDOWNLIST), 160)
			for _, name := range []string{"Canada", "China", "Chile"} {
				text := w.StrToPwstr(name)
				added, _ := w.SendMessageW(fixture.ActionCombo, w.CB_ADDSTRING, 0, w.LPARAM(uintptr(unsafe.Pointer(text))))
				runtime.KeepAlive(text)
				if int32(added) < 0 {
					t.Fatal("failed to initialize options")
				}
			}
			w.SendMessageW(fixture.ActionCombo, w.CB_SETCURSEL, 0, 0)
		}
		fixture.InactiveID = windowID(other)
		targets = append(targets, other)
		if ok, code := w.SetWindowPos(other, w.HWND_BOTTOM, 0, 0, 0, 0, w.SWP_NOSIZE|w.SWP_NOMOVE|w.SWP_NOACTIVATE|w.SWP_SHOWWINDOW); ok == 0 {
			t.Fatal(code)
		}
	}
	var titlelessMenu w.HWND
	if os.Getenv("COMPUTER_MCP_WINDOWS_TITLELESS_MENU") == "1" {
		titlelessMenu, code = w.CreateWindowExW(0, w.StrToPwstr("STATIC"), nil, w.WS_POPUP|w.WS_BORDER|w.WINDOW_STYLE(w.SS_NOTIFY), 0, 0, 140, 42, root, 0, 0, nil)
		if titlelessMenu == 0 {
			t.Fatal(code)
		}
		targets = append(targets, titlelessMenu)
	}
	var popupButton w.HWND
	if os.Getenv("COMPUTER_MCP_WINDOWS_POPUP_TEST") == "1" {
		popupButton = createWindowsPopupFixture(t, root, &fixture)
		targets = append(targets, fixture.Popup)
	}
	var mouseEvents []string
	var deactivations uintptr
	var comboChanged bool
	var submissions int
	for _, target := range targets {
		var original uintptr
		procedure := syscall.NewCallback(func(h w.HWND, message uint32, param w.WPARAM, data w.LPARAM) w.LRESULT {
			if h == root && message == w.WM_ACTIVATE && uint32(param)&0xffff == w.WA_INACTIVE {
				deactivations++
			}
			if h == root && message == w.WM_APP+1 {
				return w.LRESULT(deactivations)
			}
			if (h == root || h == editor) && message == w.WM_APP+2 {
				return w.LRESULT(submissions)
			}
			if fixture.ActionCombo != 0 && message == w.WM_COMMAND && w.HWND(data) == fixture.ActionCombo && uint32(param)>>16 == w.CBN_SELCHANGE {
				comboChanged = true
			}
			if fixture.ActionList != 0 && message == w.WM_COMMAND && w.HWND(data) == fixture.ActionList && uint32(param)>>16 == w.LBN_SELCHANGE {
				comboChanged = true
			}
			if actionButton != 0 && message == w.WM_COMMAND && w.HWND(data) == actionButton && uint32(param)>>16 == w.BN_CLICKED {
				if fixture.ActionList != 0 {
					idx, _ := w.SendMessageW(fixture.ActionList, w.LB_GETCURSEL, 0, 0)
					if !comboChanged || idx != 1 {
						w.SetWindowTextW(fixture.ActionEdit, w.StrToPwstr("rejected"))
						return 0
					}
				}
				if fixture.ActionCombo != 0 {
					var text [32]uint16
					w.GetWindowTextW(fixture.ActionEdit, &text[0], int32(len(text)))
					idx, _ := w.SendMessageW(fixture.ActionCombo, w.CB_GETCURSEL, 0, 0)
					checked, _ := w.SendMessageW(fixture.ActionBox, w.BM_GETCHECK, 0, 0)
					if syscall.UTF16ToString(text[:]) != "fixture" || idx != 1 || checked != 1 || !comboChanged {
						w.SetWindowTextW(fixture.ActionEdit, w.StrToPwstr("rejected"))
						return 0
					}
				}
				submissions++
				w.SetWindowTextW(fixture.ActionEdit, w.StrToPwstr("submitted"))
				return 0
			}
			if openDialog != 0 && h == root && message == w.WM_COMMAND && w.HWND(data) == openDialog && uint32(param)>>16 == w.BN_CLICKED {
				w.MessageBoxW(root, w.StrToPwstr("Close this fixture dialog to return to the main window."), w.StrToPwstr(fixtureDialogTitle), w.MB_OK)
				return 0
			}
			if dialogTest && h == editor && message == w.WM_CONTEXTMENU {
				x, y := int32(int16(data)), int32(int16(data>>16))
				if titlelessMenu != 0 {
					w.SetWindowPos(titlelessMenu, w.HWND_TOP, x, y, 0, 0, w.SWP_NOSIZE|w.SWP_SHOWWINDOW)
					w.SetForegroundWindow(titlelessMenu)
					return 0
				}
				menu, _ := w.CreatePopupMenu()
				if menu == 0 {
					return 0
				}
				defer w.DestroyMenu(menu)
				w.AppendMenuW(menu, w.MF_STRING, 1, w.StrToPwstr(fixtureMenuItem))
				if selected, _ := w.TrackPopupMenu(menu, w.TPM_RETURNCMD|w.TPM_NONOTIFY, x, y, 0, root, nil); selected == 1 {
					w.SetWindowTextW(editor, w.StrToPwstr("menu clicked"))
				}
				return 0
			}
			if h == titlelessMenu {
				switch message {
				case w.WM_MOUSEACTIVATE:
					return w.LRESULT(w.MA_NOACTIVATE)
				case w.WM_LBUTTONUP:
					w.SetWindowTextW(editor, w.StrToPwstr("menu clicked"))
					w.ShowWindow(h, w.SW_HIDE)
					w.SetForegroundWindow(root)
					return 0
				}
			}
			if popupButton != 0 && h == fixture.Popup && message == w.WM_COMMAND && w.HWND(data) == popupButton && uint32(param)>>16 == w.BN_CLICKED {
				w.SetWindowTextW(editor, w.StrToPwstr("popup clicked"))
				w.DestroyWindow(h)
				return 0
			}
			if h == canvas && message == w.WM_APP {
				mouseEvents = nil
				w.SetWindowTextW(canvas, w.StrToPwstr(""))
				return 0
			}
			kind := ""
			switch message {
			case w.WM_MOUSEMOVE:
				kind = "move"
			case w.WM_LBUTTONDOWN:
				w.SetFocus(h)
				kind = "down"
			case w.WM_LBUTTONUP:
				kind = "up"
			case w.WM_MOUSEWHEEL, w.WM_MOUSEHWHEEL:
				kind = "scroll"
			}
			if kind != "" {
				mouseEvents = append(mouseEvents, fmt.Sprintf("%s:%d:%t", kind, uint32(param)&0xffff, w.GetKeyState(int32(w.VK_SPACE)) < 0))
				w.SetWindowTextW(canvas, w.StrToPwstr(strings.Join(mouseEvents, "|")))
			}
			return w.CallWindowProcW(original, h, message, param, data)
		})
		original, code = w.SetWindowLongPtrW(target, w.GWLP_WNDPROC, procedure)
		if original == 0 {
			t.Fatal(code)
		}
	}
	w.SetForegroundWindow(root)
	w.SetFocus(editor)
	deadline := time.Now().Add(2 * time.Second)
	var message w.MSG
	for w.GetForegroundWindow() != root && time.Now().Before(deadline) {
		for w.PeekMessageW(&message, 0, 0, 0, w.PM_REMOVE) != 0 {
			w.TranslateMessage(&message)
			w.DispatchMessageW(&message)
		}
		w.SetForegroundWindow(root)
		time.Sleep(20 * time.Millisecond)
	}
	if w.GetForegroundWindow() == root {
		w.SetFocus(editor)
		w.AllowSetForegroundWindow(uint32(os.Getppid()))
	}
	var rect w.RECT
	w.GetWindowRect(root, &rect)
	fixture.Window = Window{ID: windowID(root), PID: os.Getpid(), Title: "Computer MCP Windows fixture", Bounds: winRect(rect)}
	if fixture.Popup != 0 {
		w.ShowWindow(fixture.Popup, w.SW_SHOWNOACTIVATE)
	}
	if os.Getenv("COMPUTER_MCP_WINDOWS_ACTIVATION_TEST") == "1" && w.GetForegroundWindow() == root {
		other, code := w.CreateWindowExW(0, w.StrToPwstr("STATIC"), w.StrToPwstr("Computer MCP inactive fixture"), w.WS_OVERLAPPEDWINDOW, 300, 300, 400, 200, 0, 0, 0, nil)
		if other == 0 {
			t.Fatal(code)
		}
		defer w.DestroyWindow(other)
		w.ShowWindow(other, w.SW_SHOWNOACTIVATE)
		fixture.InactiveID = windowID(other)
		if ok, code := w.LockSetForegroundWindow(w.LSFW_LOCK); ok == 0 {
			t.Fatal(code)
		}
		defer w.LockSetForegroundWindow(w.LSFW_UNLOCK)
	}
	if err := json.NewEncoder(os.Stdout).Encode(fixture); err != nil {
		t.Fatal(err)
	}
	for {
		ok, err := w.GetMessageW(&message, 0, 0, 0)
		if ok == -1 {
			t.Fatal(err)
		}
		if ok == 0 {
			return
		}
		w.TranslateMessage(&message)
		w.DispatchMessageW(&message)
	}
}

func startWindowsFixture(t *testing.T) (Backend, windowsFixture) {
	t.Helper()
	if os.Getenv("COMPUTER_MCP_NATIVE_TEST") != "1" {
		t.Skip("set COMPUTER_MCP_NATIVE_TEST=1 in an interactive desktop session")
	}
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	b, err := New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	timeout := 30 * time.Second
	if os.Getenv("COMPUTER_MCP_AGENT_FORM") == "1" {
		timeout = 4 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	t.Cleanup(cancel)
	app := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWindowsFixtureProcess$")
	app.Env = append(os.Environ(), "COMPUTER_MCP_WINDOWS_FIXTURE=1")
	app.Stderr = os.Stderr
	stdout, err := app.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Process.Kill(); _ = app.Wait() })
	var fixture windowsFixture
	if err = json.NewDecoder(bufio.NewReader(stdout)).Decode(&fixture); err != nil {
		t.Fatal(err)
	}
	t.Logf("fixture=%s foreground=%d", fixture.Window.ID, w.GetForegroundWindow())
	root, err := hwnd(fixture.Window.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("fixture_dpi=%d", w.GetDpiForWindow(root))
	if w.GetForegroundWindow() != root {
		if ok, code := w.SetWindowPos(root, w.HWND_TOPMOST, 0, 0, 0, 0, w.SWP_NOMOVE|w.SWP_NOSIZE|w.SWP_NOACTIVATE); ok == 0 {
			t.Fatal(code)
		}
		var rect w.RECT
		if ok, code := w.GetWindowRect(fixture.Editor, &rect); ok == 0 {
			t.Fatal(code)
		}
		point := winRect(rect).Center()
		if err := b.CheckPoint(fixture.Window, point, false); err != nil {
			t.Fatalf("fixture setup click rejected: %v", err)
		}
		// Explicit test setup touches only the verified fixture, never another application.
		if err := b.Input(ctx, "click", Input{Point: point, Button: "left", Count: 1}); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(time.Second)
		for w.GetForegroundWindow() != root && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		requireFixtureActive(t, fixture)
	}
	if err = b.Window(fixture.Window, "activate", Rect{}); err != nil {
		t.Fatal(err)
	}
	return b, fixture
}

func fixtureMessage(t *testing.T, editor w.HWND, message uint32, param w.WPARAM, data w.LPARAM) uintptr {
	t.Helper()
	var result uintptr
	if ok, code := w.SendMessageTimeoutW(editor, message, param, data, w.SMTO_ABORTIFHUNG, 1000, &result); ok == 0 {
		t.Fatal(code)
	}
	return result
}

func fixtureText(t *testing.T, editor w.HWND) string {
	t.Helper()
	buf := make([]uint16, 8192)
	n := fixtureMessage(t, editor, w.WM_GETTEXT, w.WPARAM(len(buf)), w.LPARAM(uintptr(unsafe.Pointer(&buf[0]))))
	return syscall.UTF16ToString(buf[:n])
}

func requireFixtureActive(t *testing.T, fixture windowsFixture) {
	t.Helper()
	root, err := hwnd(fixture.Window.ID)
	if err != nil || w.GetForegroundWindow() != root {
		t.Fatal("dedicated fixture is not active; refusing to send input")
	}
}

// 在测试窗口内记录所有失活事件，捕捉前后台瞬间切换。
func watchFixtureFocus(t *testing.T, f windowsFixture) func() {
	t.Helper()
	requireFixtureActive(t, f)
	root, err := hwnd(f.Window.ID)
	if err != nil {
		t.Fatal(err)
	}
	count := fixtureMessage(t, root, w.WM_APP+1, 0, 0)
	return func() {
		t.Helper()
		if other, err := hwnd(f.InactiveID); err == nil && w.GetForegroundWindow() == other {
			t.Fatal("background target took foreground")
		}
		requireFixtureActive(t, f)
		if fixtureMessage(t, root, w.WM_APP+1, 0, 0) != count {
			t.Fatal("fixture lost foreground during background operation")
		}
	}
}

func TestNativeWindowsBackgroundActions(t *testing.T) {
	t.Setenv("COMPUTER_MCP_ACTION_TARGET", "1")
	b, f := startWindowsFixture(t)
	actions := b.(ActionBackend)
	ctx := t.Context()
	target := Window{ID: f.InactiveID, PID: f.Window.PID}
	checkFocus := watchFixtureFocus(t, f)
	var before w.POINT
	if ok, code := w.GetCursorPos(&before); ok == 0 {
		t.Fatal(code)
	}
	for _, action := range []string{"set_value", "check", "uncheck", "invoke"} {
		nodes, _, err := b.Observe(ctx, target, ObserveOptions{Limit: 100, MaxDepth: 64})
		if err != nil {
			t.Fatal(err)
		}
		id := ""
		for _, n := range nodes {
			if slices.Contains(n.AvailableActions, action) && (action != "invoke" || n.Name == "Fixture submit") {
				id = n.ID
				break
			}
		}
		if id == "" {
			t.Fatalf("missing %s", action)
		}
		if _, err := actions.ResolveAction(ctx, f.Window, id); err == nil {
			t.Fatal("accepted wrong window")
		}
		if _, err := actions.ResolveAction(ctx, target, id); err != nil {
			t.Fatal(err)
		}
		if err := actions.PerformAction(ctx, id, action, "你好 🌏"); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		var matched bool
		for range 20 {
			switch action {
			case "set_value":
				matched = fixtureText(t, f.ActionEdit) == "你好 🌏"
			case "invoke":
				matched = fixtureText(t, f.ActionEdit) == "submitted"
			default:
				checked := fixtureMessage(t, f.ActionBox, w.BM_GETCHECK, 0, 0)
				matched = action == "check" && checked == 1 || action == "uncheck" && checked == 0
			}
			if matched {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if !matched {
			t.Fatalf("%s did not produce expected fixture state", action)
		}
		checkFocus()
		var after w.POINT
		if ok, _ := w.GetCursorPos(&after); ok == 0 || after != before {
			t.Fatalf("%s moved pointer", action)
		}
		focus, err := b.Focus(f.Window)
		if err != nil || !focus.Focused || focus.Value != "" {
			t.Fatalf("%s disturbed foreground edit: focused=%v type=%s text_length=%d err=%v", action, focus.Focused, focus.ControlType, len(focus.Value), err)
		}
	}
}

func TestNativeWindowsText(t *testing.T) {
	testWindowsText(t)
}

func TestNativeWindowsRichText(t *testing.T) {
	t.Setenv("COMPUTER_MCP_WINDOWS_RICHEDIT", "1")
	testWindowsText(t)
}

func TestNativeWindowsActivation(t *testing.T) {
	t.Setenv("COMPUTER_MCP_WINDOWS_ACTIVATION_TEST", "1")
	b, fixture := startWindowsFixture(t)
	requireFixtureActive(t, fixture)
	if err := b.Window(fixture.Window, "activate", Rect{}); err != nil {
		t.Fatalf("already active target: %v", err)
	}
	if fixture.InactiveID == "" {
		t.Fatal("missing inactive fixture window")
	}
	err := b.Window(Window{ID: fixture.InactiveID}, "activate", Rect{})
	if err != nil {
		native, ok := err.(*Error)
		if !ok || native.Code != "activation_failed" || !strings.Contains(native.Detail, "target_window_id="+fixture.InactiveID) || !strings.Contains(native.Detail, "foreground_window_id="+fixture.Window.ID) {
			t.Fatalf("foreground denial: %v", err)
		}
		requireFixtureActive(t, fixture)
	} else {
		target, err := hwnd(fixture.InactiveID)
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(time.Second)
		for w.GetForegroundWindow() != target && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		if w.GetForegroundWindow() == target {
			t.Log("Windows permitted activation despite the fixture's foreground lock; native denial was not exercised")
		} else {
			requireFixtureActive(t, fixture)
			t.Log("Windows accepted the native activation request without transferring foreground; the server must confirm activation")
		}
	}
	if got := fixtureText(t, fixture.Editor); got != "" {
		t.Fatalf("activation sent text: %q", got)
	}
}

type windowsObservation struct {
	SnapshotID        string          `json:"snapshot_id"`
	Window            Window          `json:"window"`
	Elements          []Element       `json:"elements"`
	Focused           *ControlSummary `json:"focused"`
	Region            Rect            `json:"region"`
	CaptureMode       string          `json:"capture_mode"`
	ImageWidth        int             `json:"image_width"`
	ImageHeight       int             `json:"image_height"`
	ScreenshotOnly    bool            `json:"screenshot_only"`
	CreatedAt         time.Time       `json:"created_at"`
	ExpiresAt         time.Time       `json:"expires_at"`
	Truncated         bool            `json:"truncated"`
	TruncationReasons []string        `json:"truncation_reasons"`
}

type windowsClickResult struct {
	InputDelivered   bool               `json:"input_delivered"`
	Hit              *ClickHit          `json:"hit"`
	Observation      windowsObservation `json:"observation"`
	ObservationError json.RawMessage    `json:"observation_error"`
}

func startWindowsObservationFixture(t *testing.T) (windowsFixture, func(string, map[string]any, any) bool) {
	t.Helper()
	if os.Getenv("COMPUTER_MCP_NATIVE_TEST") != "1" {
		t.Skip("set COMPUTER_MCP_NATIVE_TEST=1 in an interactive desktop session")
	}
	t.Setenv("COMPUTER_MCP_WINDOWS_DIALOG_TEST", "1")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	binary := os.Getenv("COMPUTER_MCP_TEST_BINARY")
	if binary == "" {
		binary = filepath.Join(t.TempDir(), "computer-mcp.exe")
		if output, err := exec.CommandContext(ctx, "go", "build", "-o", binary, "../../cmd/computer-mcp").CombinedOutput(); err != nil {
			t.Fatalf("build computer-mcp: %v\n%s", err, output)
		}
	}
	_, fixture := startWindowsFixture(t)
	client := mcp.NewClient(&mcp.Implementation{Name: "windows-click-fixture", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: exec.CommandContext(ctx, binary, "--tools", "all")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	call := func(name string, args map[string]any, result any) bool {
		t.Helper()
		r, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		text := r.Content[0].(*mcp.TextContent).Text
		if r.IsError {
			t.Fatalf("%s: %s", name, text)
		}
		if err := json.Unmarshal([]byte(text), result); err != nil {
			t.Fatal(err)
		}
		if len(r.Content) == 2 {
			image, ok := r.Content[1].(*mcp.ImageContent)
			return ok && image.MIMEType == "image/jpeg" && len(image.Data) > 0
		}
		return false
	}
	return fixture, call
}

func TestNativeWindowsFormWorkflow(t *testing.T) {
	t.Run("individual", func(t *testing.T) { runWindowsForm(t, false) })
	t.Run("batch", func(t *testing.T) { runWindowsForm(t, true) })
}

func TestNativeWindowsListWorkflow(t *testing.T) {
	t.Setenv("COMPUTER_MCP_LIST_FIXTURE", "1")
	t.Setenv("COMPUTER_MCP_ACTION_TARGET", "1")
	f, call := startWindowsObservationFixture(t)
	checkFocus := watchFixtureFocus(t, f)
	var snap windowsObservation
	start := time.Now()
	call("computer_observe", map[string]any{"window_id": f.InactiveID, "interactive_only": true}, &snap)
	var list, button, edit string
	for _, e := range snap.Elements {
		switch {
		case e.ControlType == "list" && slices.Contains(e.AvailableActions, "select"):
			list = e.ID
		case e.Name == "Fixture submit…" && slices.Contains(e.AvailableActions, "invoke"):
			button = e.ID
		case e.ControlType == "edit":
			edit = e.ID
		}
	}
	if list == "" || button == "" || edit == "" {
		t.Fatal("missing list, command or status field")
	}
	checkFocus()
	steps := []map[string]any{
		{"op": "select", "element_id": list, "value": "China"},
		{"op": "invoke", "element_id": button},
		{"op": "invoke", "element_id": button},
		{"op": "wait_text", "element_id": edit, "text": "submitted"},
		{"op": "read", "element_id": edit},
	}
	var result struct {
		Steps []struct {
			Status, Delivery string
			Read             struct{ Text string }
		}
	}
	if call("computer_batch", map[string]any{"snapshot_id": snap.SnapshotID, "steps": steps}, &result) {
		t.Fatal("unexpected image")
	}
	checkFocus()
	if len(result.Steps) != 5 || result.Steps[0].Delivery != "delivered_verified" || result.Steps[4].Read.Text != "submitted" || fixtureMessage(t, f.Editor, w.WM_APP+2, 0, 0) != 2 {
		t.Fatalf("unexpected batch: %+v", result)
	}
	t.Logf("list workflow calls=2 images=0 elapsed=%v", time.Since(start))
}

func TestNativeWindowsAgentForm(t *testing.T) {
	if os.Getenv("COMPUTER_MCP_AGENT_FORM") != "1" {
		t.Skip("manual agent benchmark")
	}
	t.Setenv("COMPUTER_MCP_FORM", "1")
	t.Setenv("COMPUTER_MCP_ACTION_TARGET", "1")
	_, f := startWindowsFixture(t)
	checkFocus := watchFixtureFocus(t, f)
	t.Logf("ready: background fixture window_id=%s", f.InactiveID)
	start := time.Now()
	for time.Since(start) < 3*time.Minute {
		time.Sleep(100 * time.Millisecond)
		checkFocus()
		switch fixtureText(t, f.ActionEdit) {
		case "rejected":
			t.Fatal("incorrect submission")
		case "submitted":
			root, err := hwnd(f.Window.ID)
			if err != nil || fixtureMessage(t, root, w.WM_APP+2, 0, 0) != 1 {
				t.Fatal("expected one verified submission")
			}
			t.Logf("elapsed since ready=%v", time.Since(start))
			return
		}
	}
	t.Fatal("form timed out")
}

func runWindowsForm(t *testing.T, batched bool) {
	t.Setenv("COMPUTER_MCP_FORM", "1")
	t.Setenv("COMPUTER_MCP_ACTION_TARGET", "1")
	f, call := startWindowsObservationFixture(t)
	checkFocus := watchFixtureFocus(t, f)
	start := time.Now()
	calls, size := 0, 0
	var snap windowsObservation
	run := func(tool string, args map[string]any, out any) {
		t.Helper()
		var raw json.RawMessage
		if call(tool, args, &raw) {
			t.Fatal("unexpected screenshot")
		}
		size += len(raw)
		calls++
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatal(err)
		}
		checkFocus()
	}
	run("computer_observe", map[string]any{"window_id": f.InactiveID}, &snap)
	var steps []map[string]any
	for _, op := range []string{"set_value", "select", "check", "invoke"} {
		var id string
		for _, e := range snap.Elements {
			if slices.Contains(e.AvailableActions, op) && (op != "invoke" || e.Name == "Fixture submit") && (op != "select" || e.ControlType == "combo_box") {
				id = e.ID
				break
			}
		}
		if id == "" {
			t.Fatalf("missing %s", op)
		}
		args := map[string]any{"element_id": id}
		if op == "set_value" {
			args["value"] = "fixture"
		}
		if op == "select" {
			args["value"] = "China"
		}
		if batched {
			args["op"] = op
			steps = append(steps, args)
			continue
		}
		args["snapshot_id"], args["action"], args["observe_after"] = snap.SnapshotID, op, map[string]any{}
		var receipt struct {
			Delivery    string
			Observation windowsObservation
		}
		run("computer_action", args, &receipt)
		want := "delivered_verified"
		if op == "invoke" {
			want = "delivered_unverified"
		}
		if receipt.Delivery != want || receipt.Observation.Window.ID != f.InactiveID {
			t.Fatalf("%s: invalid receipt %s", op, receipt.Delivery)
		}
		snap = receipt.Observation
	}
	if batched {
		var result struct {
			Steps       []struct{ Delivery string }
			Observation windowsObservation
		}
		run("computer_batch", map[string]any{"snapshot_id": snap.SnapshotID, "steps": steps, "observe_after": map[string]any{}}, &result)
		if len(result.Steps) != 4 || result.Observation.Window.ID != f.InactiveID {
			t.Fatal("incomplete form batch")
		}
		for i, r := range result.Steps {
			want := "delivered_verified"
			if i == 3 {
				want = "delivered_unverified"
			}
			if r.Delivery != want {
				t.Fatalf("step %d: %s", i, r.Delivery)
			}
		}
	}
	if fixtureMessage(t, f.ActionBox, w.BM_GETCHECK, 0, 0) != 1 || fixtureText(t, f.ActionEdit) != "submitted" || fixtureMessage(t, f.Editor, w.WM_APP+2, 0, 0) != 1 {
		t.Fatal("form did not complete")
	}
	t.Logf("form calls=%d images=0 response_bytes=%d elapsed=%v", calls, size, time.Since(start))
}

func TestNativeWindowsClickObservation(t *testing.T) {
	fixture, call := startWindowsObservationFixture(t)
	clickAfter := func(s windowsObservation, elementID string) windowsObservation {
		t.Helper()
		var result windowsClickResult
		call("computer_click", map[string]any{"snapshot_id": s.SnapshotID, "element_id": elementID, "observe_after": map[string]any{}}, &result)
		if !result.InputDelivered || result.Observation.SnapshotID == "" || result.Observation.SnapshotID == s.SnapshotID {
			t.Fatalf("click did not return a new observation: %s", result.ObservationError)
		}
		return result.Observation
	}

	requireFixtureActive(t, fixture)
	var main windowsObservation
	call("computer_observe", map[string]any{"window_id": fixture.Window.ID}, &main)
	var openID string
	for _, el := range main.Elements {
		if el.Name == "Open fixture dialog" && el.Enabled {
			openID = el.ID
			break
		}
	}
	if openID == "" {
		t.Fatal("fixture open button missing from observation")
	}
	dialog := clickAfter(main, openID)
	if dialog.Window.Title != fixtureDialogTitle || dialog.Window.PID != fixture.Window.PID || dialog.Window.ID == main.Window.ID {
		t.Fatalf("expected owned dialog, got %+v", dialog.Window)
	}
	dialogHandle, err := hwnd(dialog.Window.ID)
	if err != nil || dialogHandle != w.GetForegroundWindow() {
		t.Fatal("fixture dialog is not in the foreground")
	}
	// MessageBoxW assigns the sole push button a system-dependent control ID.
	buttonClass := w.StrToPwstr("Button")
	button, code := w.FindWindowExW(dialogHandle, 0, buttonClass, nil)
	if button == 0 {
		t.Fatalf("resolve fixture dialog button: %v", code)
	}
	if other, _ := w.FindWindowExW(dialogHandle, button, buttonClass, nil); other != 0 {
		t.Fatal("expected exactly one native push button in the fixture dialog")
	}
	var buttonBounds w.RECT
	if ok, code := w.GetWindowRect(button, &buttonBounds); ok == 0 {
		t.Fatalf("resolve fixture dialog button: %v", code)
	}
	var closeID string
	for _, el := range dialog.Elements {
		if el.Enabled && el.Bounds == winRect(buttonBounds) {
			closeID = el.ID
			break
		}
	}
	if closeID == "" {
		t.Fatal("fixture close button missing from observation")
	}
	returned := clickAfter(dialog, closeID)
	if returned.Window.ID != main.Window.ID || !returned.Window.Active {
		t.Fatalf("expected main window after closing the dialog, got %+v", returned.Window)
	}
}

func TestNativeWindowsMenuObservation(t *testing.T) {
	testNativeWindowsMenuObservation(t)
}

func TestNativeWindowsTitlelessMenuObservation(t *testing.T) {
	t.Setenv("COMPUTER_MCP_WINDOWS_TITLELESS_MENU", "1")
	testNativeWindowsMenuObservation(t)
}

func testNativeWindowsMenuObservation(t *testing.T) {
	t.Helper()
	fixture, call := startWindowsObservationFixture(t)
	requireFixtureActive(t, fixture)
	var limited windowsObservation
	call("computer_observe", map[string]any{"window_id": fixture.Window.ID, "max_elements": 1}, &limited)
	if !limited.Truncated || len(limited.Elements) != 1 || len(limited.TruncationReasons) != 1 || limited.TruncationReasons[0] != "element_limit" {
		t.Fatalf("expected a reported element limit, got %+v", limited)
	}
	var image windowsObservation
	if !call("computer_observe", map[string]any{"window_id": fixture.Window.ID, "screenshot_only": true}, &image) ||
		!image.ScreenshotOnly || len(image.Elements) != 0 || image.ExpiresAt.Sub(image.CreatedAt) != time.Minute {
		t.Fatalf("expected an actionable window JPEG without UIA elements, got %+v", image)
	}
	var editorBounds w.RECT
	if ok, code := w.GetWindowRect(fixture.Editor, &editorBounds); ok == 0 {
		t.Fatal(code)
	}
	center := winRect(editorBounds).Center()
	point := Point{X: (center.X - image.Region.X) * float64(image.ImageWidth) / image.Region.Width, Y: (center.Y - image.Region.Y) * float64(image.ImageHeight) / image.Region.Height}
	var focused windowsClickResult
	hasFocusImage := call("computer_click", map[string]any{"snapshot_id": image.SnapshotID, "point": point, "observe_after": map[string]any{"screenshot": true, "focused": true}}, &focused)
	focus := focused.Observation.Focused
	if !focused.InputDelivered || !hasFocusImage || !focused.Observation.ScreenshotOnly ||
		len(focused.Observation.Elements) != 0 || focus == nil || focus.Role == "" || focus.Bounds != winRect(editorBounds) {
		t.Fatalf("expected the focused editor with a screenshot: %+v (%s)", focused.Observation, focused.ObservationError)
	}
	if focused.Hit == nil || focused.Hit.WindowID != fixture.Window.ID || !winRect(editorBounds).Contains(focused.Hit.DesktopPoint) ||
		focused.Hit.Control != nil || focused.Hit.ControlError != "" {
		t.Fatalf("expected basic hit on the fixture editor: %+v", focused.Hit)
	}
	image = focused.Observation
	var opened windowsClickResult
	hasMenuImage := call("computer_click", map[string]any{"snapshot_id": image.SnapshotID, "button": "right", "point": point, "report_hit": true, "observe_after": map[string]any{"screenshot": true}}, &opened)
	if opened.Hit == nil || opened.Hit.WindowID != fixture.Window.ID || opened.Hit.Control == nil || opened.Hit.Control.Role == "" || opened.Hit.Control.Bounds != winRect(editorBounds) || !opened.Hit.Control.Bounds.Contains(opened.Hit.DesktopPoint) {
		t.Fatalf("expected a pre-dispatch hit on the fixture editor: %+v", opened.Hit)
	}
	menu := opened.Observation
	if !opened.InputDelivered || !hasMenuImage || !menu.Window.Menu || menu.Window.PID != fixture.Window.PID || menu.CaptureMode != "screen" || menu.Region != menu.Window.Bounds || menu.ImageWidth == 0 || menu.ImageHeight == 0 {
		t.Fatalf("expected a scoped menu screenshot, got %+v (%s)", menu, opened.ObservationError)
	}
	previousMenu := menu.SnapshotID
	if !call("computer_observe", map[string]any{"window_id": menu.Window.ID, "screenshot": true}, &menu) || menu.SnapshotID == previousMenu {
		t.Fatal("could not refresh the menu screenshot")
	}
	var closed windowsClickResult
	call("computer_click", map[string]any{"snapshot_id": menu.SnapshotID, "point": Point{X: float64(menu.ImageWidth) / 2, Y: float64(menu.ImageHeight) / 2}, "report_hit": false, "observe_after": map[string]any{}}, &closed)
	if got := fixtureText(t, fixture.Editor); !closed.InputDelivered || closed.Hit != nil || closed.Observation.Window.ID != fixture.Window.ID || got != "menu clicked" {
		t.Fatalf("menu item selection did not return to the fixture: window=%s editor=%q error=%s", closed.Observation.Window.ID, got, closed.ObservationError)
	}
}

func TestNativeWindowsMouse(t *testing.T) {
	b, fixture := startWindowsFixture(t)
	ctx := context.Background()
	var rect w.RECT
	if ok, code := w.GetWindowRect(fixture.Canvas, &rect); ok == 0 {
		t.Fatal(code)
	}
	p := winRect(rect).Center()
	if err := b.CheckPoint(fixture.Window, p, false); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		var got string
		for time.Now().Before(deadline) {
			got = fixtureText(t, fixture.Canvas)
			if strings.Contains(got, want) {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("mouse event: got %q, want %q", got, want)
	}
	for _, test := range []struct {
		op   string
		in   Input
		want string
	}{
		{"move", Input{Point: p}, "move:0:false"},
		{"click", Input{Point: p, Button: "left", Count: 1, HoldKeys: []string{"ctrl", "shift"}}, "up:12:false"},
		{"scroll", Input{Point: p, DY: 1, HoldKeys: []string{"ctrl"}}, "scroll:8:false"},
		{"drag", Input{Path: []Point{p, {X: p.X + 50, Y: p.Y}}, Duration: 100, HoldKeys: []string{"space", "shift"}}, "up:4:true"},
	} {
		requireFixtureActive(t, fixture)
		fixtureMessage(t, fixture.Canvas, w.WM_APP, 0, 0)
		if err := b.Input(ctx, test.op, test.in); err != nil {
			t.Fatal(err)
		}
		check(test.want)
		for _, key := range []w.VIRTUAL_KEY{w.VK_CONTROL, w.VK_SHIFT, w.VK_SPACE, w.VK_LBUTTON} {
			if w.GetAsyncKeyState(int32(key)) < 0 {
				t.Fatalf("key %d held after %s", key, test.op)
			}
		}
	}
	requireFixtureActive(t, fixture)
	fixtureMessage(t, fixture.Canvas, w.WM_APP, 0, 0)
	cancelCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	err := b.Input(cancelCtx, "drag", Input{Path: []Point{p, {X: p.X + 100, Y: p.Y}}, Duration: 1000, HoldKeys: []string{"space", "shift"}})
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("drag cancellation: %v", err)
	}
	check("up:4:true")
	for _, key := range []w.VIRTUAL_KEY{w.VK_SHIFT, w.VK_SPACE, w.VK_LBUTTON} {
		if w.GetAsyncKeyState(int32(key)) < 0 {
			t.Fatalf("key %d held after cancellation", key)
		}
	}
}

func TestNativeWindowsDrawingBatch(t *testing.T) {
	for _, mode := range []string{"window", "screen"} {
		t.Run(mode, func(t *testing.T) { testNativeWindowsDrawingBatch(t, mode) })
	}
}

func TestNativeWindowsClickTransition(t *testing.T) {
	testNativeWindowsTransition(t, "computer_click")
}

func TestNativeWindowsMoveTransition(t *testing.T) {
	testNativeWindowsTransition(t, "computer_move")
}

func testNativeWindowsTransition(t *testing.T, name string) {
	t.Helper()
	fixture, call := startWindowsObservationFixture(t)
	requireFixtureActive(t, fixture)
	var rect w.RECT
	if ok, code := w.GetWindowRect(fixture.Canvas, &rect); ok == 0 {
		t.Fatal(code)
	}
	region := winRect(rect)
	region.Width = min(region.Width, 450)
	fixtureMessage(t, fixture.Canvas, w.WM_APP, 0, 0)
	var source windowsObservation
	observeArgs := map[string]any{
		"window_id": fixture.Window.ID, "screenshot_only": true, "capture_mode": "screen", "region": region,
	}
	if !call("computer_observe", observeArgs, &source) {
		t.Fatal("fixture screenshot missing")
	}
	if name == "computer_move" {
		var moved struct {
			InputDelivered bool `json:"input_delivered"`
		}
		call("computer_move", map[string]any{
			"snapshot_id": source.SnapshotID, "point": Point{X: float64(source.ImageWidth) / 4, Y: float64(source.ImageHeight) / 2}, "hover_ms": 100,
		}, &moved)
		if !moved.InputDelivered || !call("computer_observe", observeArgs, &source) {
			t.Fatal("could not establish a starting mouse position in the fixture")
		}
	}
	type frameSample struct {
		TimeMS        float64 `json:"time_ms"`
		ChangedPixels int     `json:"changed_pixels"`
	}
	var result struct {
		InputDelivered  bool            `json:"input_delivered"`
		TransitionError json.RawMessage `json:"transition_error"`
		Transition      struct {
			Frames []frameSample `json:"frames"`
		} `json:"transition"`
	}
	args := map[string]any{
		"snapshot_id": source.SnapshotID, "point": Point{X: float64(source.ImageWidth) / 2, Y: float64(source.ImageHeight) / 2},
		"capture_transition": map[string]any{"duration_ms": 300},
	}
	if name == "computer_move" {
		args["hover_ms"] = 350
	}
	if !call(name, args, &result) || !result.InputDelivered || len(result.TransitionError) != 0 {
		t.Fatalf("%s transition: %+v", name, result)
	}
	frames := result.Transition.Frames
	if len(frames) < 2 || frames[0].TimeMS > 0 || !slices.ContainsFunc(frames[1:], func(frame frameSample) bool {
		return frame.TimeMS >= 0 && frame.ChangedPixels > 0
	}) {
		t.Fatalf("did not capture the fixture update: %+v", frames)
	}
	t.Logf("sampled %d frames over %.1f ms", len(frames), frames[len(frames)-1].TimeMS-frames[0].TimeMS)
}

func testNativeWindowsDrawingBatch(t *testing.T, mode string) {
	fixture, call := startWindowsObservationFixture(t)
	requireFixtureActive(t, fixture)
	var rect w.RECT
	if ok, code := w.GetWindowRect(fixture.Canvas, &rect); ok == 0 {
		t.Fatal(code)
	}
	center := winRect(rect).Center()
	region := Rect{X: center.X - 320, Y: center.Y - 24, Width: 640, Height: 48}
	var source windowsObservation
	if !call("computer_observe", map[string]any{
		"window_id": fixture.Window.ID, "screenshot_only": true, "capture_mode": mode, "region": region, "max_width": 320,
	}, &source) || source.SnapshotID == "" || source.Region != region || source.CaptureMode != mode ||
		source.ImageWidth != 320 || source.ImageHeight != 24 {
		t.Fatalf("drawing observation: %+v", source)
	}
	left, right := float64(source.ImageWidth)/4, 3*float64(source.ImageWidth)/4
	top, bottom := float64(source.ImageHeight)/4, 3*float64(source.ImageHeight)/4
	steps := []map[string]any{
		{"op": "drag", "path": []Point{{X: left, Y: top}, {X: right, Y: top}}, "duration_ms": 200},
		{"op": "drag", "path": []Point{{X: right, Y: bottom}, {X: left, Y: bottom}}, "duration_ms": 200},
	}
	fixtureMessage(t, fixture.Canvas, w.WM_APP, 0, 0)
	var result struct {
		Steps []struct {
			Status        string `json:"status"`
			InputDelivery string `json:"input_delivery"`
		} `json:"steps"`
		Observation      windowsObservation `json:"observation"`
		ObservationError json.RawMessage    `json:"observation_error"`
	}
	if !call("computer_batch", map[string]any{
		"snapshot_id": source.SnapshotID, "steps": steps, "observe_after": map[string]any{"screenshot": true},
	}, &result) || len(result.Steps) != len(steps) || result.Observation.SnapshotID == "" || result.Observation.SnapshotID == source.SnapshotID ||
		result.Observation.Window.ID != fixture.Window.ID || result.Observation.Region != region || !result.Observation.ScreenshotOnly ||
		result.Observation.CaptureMode != mode || result.Observation.ImageWidth != 320 || result.Observation.ImageHeight != 24 {
		t.Fatalf("drawing batch result: %+v", result)
	}
	for i, step := range result.Steps {
		if step.Status != "completed" || step.InputDelivery != "sent" {
			t.Fatalf("stroke %d: %+v", i, step)
		}
	}
	var events string
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		events = fixtureText(t, fixture.Canvas)
		if strings.Count(events, "up:") >= len(steps) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	var transitions []string
	for event := range strings.SplitSeq(events, "|") {
		kind, _, _ := strings.Cut(event, ":")
		if kind == "down" || kind == "up" {
			transitions = append(transitions, kind)
		} else if event == "move:1:false" && len(transitions) > 0 && transitions[len(transitions)-1] == "down" {
			transitions = append(transitions, "drag")
		}
	}
	if want := []string{"down", "drag", "up", "down", "drag", "up"}; !slices.Equal(transitions, want) {
		t.Fatalf("fixture event sequence: got %v, want %v; raw events %q", transitions, want, events)
	}
	if w.GetAsyncKeyState(int32(w.VK_LBUTTON)) < 0 {
		t.Fatal("left mouse button still held after the batch")
	}
	var cursor w.POINT
	if ok, code := w.GetCursorPos(&cursor); ok == 0 {
		t.Fatal(code)
	}
	want := w.POINT{X: int32(center.X) - 160, Y: int32(center.Y) + 12}
	if cursor != want {
		t.Fatalf("final desktop point: got %+v, want %+v", cursor, want)
	}
}

func testWindowsText(t *testing.T) {
	b, fixture := startWindowsFixture(t)
	ctx := context.Background()
	for _, test := range []struct{ name, text, want string }{
		{"unicode", "Hello 你好 🌍 ± § © ® ™ ✓", "Hello 你好 🌍 ± § © ® ™ ✓"},
		{"lf", "A\nB", "A\r\nB"},
		{"crlf", "A\r\nB", "A\r\nB"},
		{"cr", "A\rB", "A\r\nB"},
		{"batch_boundary", strings.Repeat("x", 63) + "\r\n🌍end", strings.Repeat("x", 63) + "\r\n🌍end"},
		{"surrogate_boundary", strings.Repeat("x", 63) + "🌍end", strings.Repeat("x", 63) + "🌍end"},
		{"mixed", strings.Repeat("中文 English 0123 !@#$%^&*() ± ✓\n", 6), strings.Repeat("中文 English 0123 !@#$%^&*() ± ✓\r\n", 6)},
		{"reported_mixed", "替换后的第二版内容\nREPLACED v2: abc XYZ 987\n符号混排 {[(<&$#>)]} ~ ^ | \\ / @ % *\n中文标点：你好，世界！「测试」\n保存并重开验证。\nend of test.", "替换后的第二版内容\r\nREPLACED v2: abc XYZ 987\r\n符号混排 {[(<&$#>)]} ~ ^ | \\ / @ % *\r\n中文标点：你好，世界！「测试」\r\n保存并重开验证。\r\nend of test."},
	} {
		t.Log(test.name)
		requireFixtureActive(t, fixture)
		empty := w.StrToPwstr("")
		fixtureMessage(t, fixture.Editor, w.WM_SETTEXT, 0, w.LPARAM(uintptr(unsafe.Pointer(empty))))
		runtime.KeepAlive(empty)
		if err := b.Input(ctx, "type", Input{Text: test.text}); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(2 * time.Second)
		var got string
		for time.Now().Before(deadline) {
			got = fixtureText(t, fixture.Editor)
			if got == test.want {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if got != test.want {
			t.Errorf("%s text mismatch: got %q, want %q", test.name, got, test.want)
		}
		if test.name == "reported_mixed" {
			wantValue := test.want
			if os.Getenv("COMPUTER_MCP_WINDOWS_RICHEDIT") == "1" {
				// RichEdit's UIA value uses CR paragraphs and includes the final paragraph mark.
				wantValue = strings.ReplaceAll(test.want, "\r\n", "\r") + "\r"
			}
			nodes, truncated, err := b.Observe(ctx, fixture.Window, ObserveOptions{Limit: 100, MaxDepth: 64})
			if err != nil || truncated != 0 {
				t.Fatalf("fixture observation: truncated=%v, %v", truncated, err)
			}
			found := false
			for _, node := range nodes {
				if node.Value == wantValue {
					found = true
				}
			}
			if !found {
				t.Fatalf("typed text missing from UIA values: %+v", nodes)
			}
			focus, err := b.Focus(fixture.Window)
			if err != nil || !focus.Focused {
				t.Fatalf("fixture focus: %+v, %v", focus, err)
			}
		}
	}
}
