package desktop

import (
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/deploymenttheory/go-bindings-win32/bindings/win32/foundation"
	"github.com/deploymenttheory/go-bindings-win32/bindings/win32/system/jobobjects"
	w "github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/sys/windows"
)

// The fixture process and UIA worker share a separate desktop. Never switch
// the interactive desktop or use SendInput. Check both job and desktop ownership.
func TestPrivateDesktopControls(t *testing.T) {
	if os.Getenv("COMPUTER_MCP_PRIVATE_TEST") != "1" {
		t.Skip("isolated Windows fixtures disabled")
	}
	frameworks := []string{"winforms", "wpf"}
	if os.Getenv("COMPUTER_MCP_ELECTRON") != "" {
		frameworks = append(frameworks, "electron")
	}
	if os.Getenv("COMPUTER_MCP_QT_TEST") == "1" {
		frameworks = append(frameworks, "qt")
	}
	for _, framework := range frameworks {
		t.Run(framework, func(t *testing.T) {
			runtime.LockOSThread()
			previous, code := w.GetThreadDesktop(w.GetCurrentThreadId())
			if previous == 0 {
				t.Fatal(code)
			}
			name := "computer-mcp-" + rand.Text()
			d, code := w.CreateDesktopW(w.StrToPwstr(name), nil, nil, 0, uint32(w.DESKTOP_CREATEWINDOW|w.DESKTOP_READOBJECTS|w.DESKTOP_WRITEOBJECTS|w.DESKTOP_ENUMERATE), nil)
			if d == 0 {
				t.Fatal(code)
			}
			defer w.CloseDesktop(d)
			if ok, code := w.SetThreadDesktop(d); ok == 0 {
				t.Fatal(code)
			}
			defer func() {
				if ok, code := w.SetThreadDesktop(previous); ok == 0 {
					t.Error("restore test thread", code)
					// Retire this thread rather than return it to the runtime
					// attached to the fixture desktop.
					return
				}
				runtime.UnlockOSThread()
			}()

			args := fixtureCommand(t, framework)
			job, err := windows.CreateJobObject(nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer windows.CloseHandle(job)
			var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
			limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
			if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
				t.Fatal(err)
			}
			command := windows.ComposeCommandLine(args)
			si := windows.StartupInfo{Desktop: w.StrToPwstr(name)}
			si.Cb = uint32(unsafe.Sizeof(si))
			var pi windows.ProcessInformation
			if err := windows.CreateProcess(w.StrToPwstr(args[0]), w.StrToPwstr(command), nil, nil, false, windows.CREATE_NO_WINDOW|windows.CREATE_SUSPENDED, nil, nil, &si, &pi); err != nil {
				t.Fatal(err)
			}
			defer windows.CloseHandle(pi.Process)
			defer windows.CloseHandle(pi.Thread)
			defer func() {
				if state, _ := windows.WaitForSingleObject(pi.Process, 500); state != windows.WAIT_OBJECT_0 {
					windows.TerminateProcess(pi.Process, 0)
				}
				if state, err := windows.WaitForSingleObject(pi.Process, 3000); err != nil || state != windows.WAIT_OBJECT_0 {
					t.Errorf("fixture cleanup: state=%d err=%v", state, err)
				}
			}()

			if err := windows.AssignProcessToJobObject(job, pi.Process); err != nil {
				t.Fatal(err)
			}
			if _, err := windows.ResumeThread(pi.Thread); err != nil {
				t.Fatal(err)
			}
			var h w.HWND
			deadline := time.Now().Add(25 * time.Second)
			for time.Now().Before(deadline) {
				h, _ = w.FindWindowW(nil, w.StrToPwstr("Computer MCP controls fixture"))
				if h != 0 && w.IsWindowVisible(h) != 0 {
					break
				}
				if state, err := windows.WaitForSingleObject(pi.Process, 50); err != nil || state != uint32(windows.WAIT_TIMEOUT) {
					t.Fatalf("fixture process ended during setup: %d, %v", state, err)
				}
			}
			var pid uint32
			thread := w.GetWindowThreadProcessId(h, &pid)
			member := false
			check := syscall.NewCallback(func(handle uintptr, _ uintptr) uintptr {
				if w.HWND(handle) == h {
					member = true
				}
				return 1
			})
			if ok, code := w.EnumDesktopWindows(d, check, 0); ok == 0 {
				t.Fatal(code)
			}
			if h == 0 || thread == 0 || !member {
				t.Fatalf("private desktop fixture identity: handle=%d pid=%d member=%t", h, pid, member)
			}
			process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
			if err != nil {
				t.Fatal(err)
			}
			defer windows.CloseHandle(process)
			var owned foundation.BOOL
			if err := jobobjects.IsProcessInJob(foundation.HANDLE(process), foundation.HANDLE(job), &owned); err != nil || owned == 0 {
				t.Fatalf("window outside fixture job: %v", err)
			}
			defer w.PostMessageW(h, w.WM_CLOSE, 0, 0)
			b, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer b.Close()
			var rect w.RECT
			if ok, code := w.GetWindowRect(h, &rect); ok == 0 {
				t.Fatal(code)
			}
			target := Window{ID: windowID(h), PID: int(pid), Bounds: winRect(rect)}
			var edit, button Element
			for time.Now().Before(deadline) {
				nodes, truncated, err := b.Observe(t.Context(), target, ObserveOptions{Limit: 100, MaxDepth: 64})
				if err != nil {
					t.Fatal(err)
				}
				edit, button = Element{}, Element{}
				for _, e := range nodes {
					if e.ControlType == "edit" && slices.Contains(e.AvailableActions, "set_value") {
						edit = e
					}
					if e.Name == "Commit..." && slices.Contains(e.AvailableActions, "invoke") {
						button = e
					}
				}
				if edit.ID != "" && button.ID != "" {
					t.Logf("UIA controls=%d truncation=%v", len(nodes), truncated.Reasons())
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			if edit.ID == "" || button.ID == "" {
				t.Fatal("missing input or command")
			}
			actions := b.(ActionBackend)
			if framework == "winforms" {
				dispatch, err := b.(BackgroundBackend).PrepareBackground(t.Context(), target, &edit, "insert", Input{Text: "中文 🌍"})
				if err != nil {
					t.Fatal(err)
				}
				if err = dispatch.Send(); err != nil {
					t.Fatal(err)
				}
				if dispatch.Verify == nil {
					t.Fatal("native edit lacks readback")
				}
				if err = dispatch.Verify(); err != nil {
					t.Fatal(err)
				}
			}
			for _, step := range []struct {
				e               Element
				op, value, want string
			}{{edit, "set_value", "fixture", "fixture"}, {button, "invoke", "", "submitted"}} {
				if _, err := actions.ResolveAction(t.Context(), target, step.e.ID); err != nil {
					t.Fatal(err)
				}
				if err := actions.PerformAction(t.Context(), step.e.ID, step.op, step.value); err != nil {
					t.Fatal(err)
				}
				until := time.Now().Add(time.Second)
				for {
					field, err := actions.ResolveAction(t.Context(), target, edit.ID)
					if err != nil {
						t.Fatal(err)
					}
					if field.Value == step.want {
						break
					}
					if time.Now().After(until) {
						t.Fatalf("%s postcondition failed", step.op)
					}
					time.Sleep(25 * time.Millisecond)
				}
			}
			for _, query := range []ObserveOptions{
				{Role: "edit", Limit: 100, MaxDepth: 64},
				{Text: "submitted", Limit: 100, MaxDepth: 64},
				{AutomationID: "fixture_input", Limit: 100, MaxDepth: 64},
			} {
				nodes, trunc, err := b.Observe(t.Context(), target, query)
				if err != nil || trunc != 0 || len(nodes) != 1 || nodes[0].ID != edit.ID || nodes[0].Value != "submitted" {
					t.Errorf("lookup role=%q text=%q id=%q count=%d truncated=%v error=%v", query.Role, query.Text, query.AutomationID, len(nodes), trunc.Reasons(), err)
				}
			}
		})
	}
}

func fixtureCommand(t *testing.T, framework string) []string {
	t.Helper()
	if framework == "qt" {
		uv, err := exec.LookPath("uv")
		if err != nil {
			t.Fatal(err)
		}
		return []string{uv, "run", "--isolated", "--no-project", "--script", filepath.Join("testdata", "windows-controls.py")}
	}
	if framework == "electron" {
		binary := os.Getenv("COMPUTER_MCP_ELECTRON")
		if !filepath.IsAbs(binary) {
			t.Fatal("COMPUTER_MCP_ELECTRON must be an absolute path")
		}
		file, err := filepath.Abs(filepath.Join("testdata", "windows-controls.html"))
		if err != nil {
			t.Fatal(err)
		}
		return []string{binary, "--user-data-dir=" + t.TempDir(), "--force-renderer-accessibility", file}
	}
	shell, err := exec.LookPath("powershell.exe")
	if err != nil {
		t.Fatal(err)
	}
	script := "$env:COMPUTER_MCP_FIXTURE_FRAMEWORK='" + framework + "'\n" + frameworkFixture
	return []string{shell, "-NoProfile", "-NonInteractive", "-STA", "-Command", script}
}
