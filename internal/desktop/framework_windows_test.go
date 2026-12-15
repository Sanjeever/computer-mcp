package desktop

import (
	"bufio"
	"context"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	w "github.com/zzl/go-win32api/v2/win32"
)

//go:embed testdata/windows-controls.ps1
var frameworkFixture string

func TestNativeWindowsFrameworks(t *testing.T) {
	if os.Getenv("COMPUTER_MCP_NATIVE_TEST") != "1" {
		t.Skip("interactive control fixtures disabled")
	}
	for _, framework := range []string{"winforms", "wpf"} {
		t.Run(framework, func(t *testing.T) {
			runtime.LockOSThread()
			t.Cleanup(runtime.UnlockOSThread)
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			t.Cleanup(cancel)
			app := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-Command", "-")
			app.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			app.Env = append(os.Environ(), "COMPUTER_MCP_FIXTURE_FRAMEWORK="+framework)
			app.Stdin = strings.NewReader(frameworkFixture + "\n\n")
			app.Stderr = os.Stderr
			out, err := app.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err = app.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = app.Process.Kill(); _ = app.Wait() })
			var handle uintptr
			if _, err := fmt.Fscan(bufio.NewReader(out), &handle); err != nil {
				t.Fatal(err)
			}
			b, cover := startWindowsFixture(t)
			checkFocus := watchFixtureFocus(t, cover)
			target, err := b.(WindowManager).LookupWindow(windowID(w.HWND(handle)), false)
			if err != nil || target.PID != app.Process.Pid || target.Title != "Computer MCP controls fixture" || target.Active {
				t.Fatalf("fixture identity: %v", err)
			}
			var cursor w.POINT
			if ok, err := w.GetCursorPos(&cursor); ok == 0 {
				t.Fatal(err)
			}
			start := time.Now()
			nodes, trunc, err := b.Observe(ctx, target, ObserveOptions{Limit: 100, MaxDepth: 64, InteractiveOnly: true})
			if err != nil || trunc != 0 {
				t.Fatalf("observe %v %v", trunc, err)
			}
			var edit, button Element
			for _, n := range nodes {
				if n.ControlType == "edit" && slices.Contains(n.AvailableActions, "set_value") {
					edit = n
				}
				if n.Name == "Commit..." && slices.Contains(n.AvailableActions, "invoke") {
					button = n
				}
			}
			if edit.ID == "" || button.ID == "" {
				t.Fatal("missing writable field or ellipsis command")
			}
			checkFocus()
			actions := b.(ActionBackend)
			for _, step := range []struct {
				target    Element
				op, value string
			}{{edit, "set_value", "fixture"}, {button, "invoke", ""}} {
				current, err := actions.ResolveAction(ctx, target, step.target.ID)
				if err != nil || !slices.Contains(current.AvailableActions, step.op) {
					t.Fatalf("resolve %s: %v", step.op, err)
				}
				if err := actions.PerformAction(ctx, current.ID, step.op, step.value); err != nil {
					t.Fatal(err)
				}
				checkFocus()
				want := step.value
				if step.op == "invoke" {
					want = "submitted"
				}
				deadline := time.Now().Add(time.Second)
				for {
					field, err := actions.ResolveAction(ctx, target, edit.ID)
					if err != nil {
						t.Fatal(err)
					}
					if field.Value == want {
						break
					}
					if time.Now().After(deadline) {
						t.Fatalf("unverified %s", step.op)
					}
					time.Sleep(25 * time.Millisecond)
				}
			}
			elapsed := time.Since(start)
			start = time.Now()
			matches, trunc, err := b.Observe(ctx, target, ObserveOptions{Limit: 100, MaxDepth: 64, Role: "edit"})
			if err != nil || trunc != 0 || !slices.ContainsFunc(matches, func(e Element) bool { return e.ID == edit.ID && e.Value == "submitted" }) {
				t.Fatalf("role lookup: %v %v", trunc, err)
			}
			t.Logf("role lookup=%v", time.Since(start))
			if edit.AutomationID != "" {
				start = time.Now()
				found, trunc, err := b.Observe(ctx, target, ObserveOptions{Limit: 100, MaxDepth: 64, AutomationID: edit.AutomationID})
				if err != nil || trunc != 0 || !slices.ContainsFunc(found, func(e Element) bool { return e.ID == edit.ID && e.Value == "submitted" }) {
					t.Fatalf("filtered read: %v %v", err, trunc)
				}
				t.Logf("automation_id lookup=%v", time.Since(start))
			}
			checkFocus()
			var after w.POINT
			if ok, _ := w.GetCursorPos(&after); ok == 0 || cursor != after {
				t.Fatal("cursor changed")
			}
			t.Logf("framework=%s controls=%d actions=2 images=0 elapsed=%v", framework, len(nodes), elapsed)
		})
	}
}
