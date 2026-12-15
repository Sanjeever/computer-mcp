package desktop

import (
	w "github.com/zzl/go-win32api/v2/win32"
	"testing"
)

func TestAutomationFilter(t *testing.T) {
	o := ObserveOptions{InteractiveOnly: true, VisibleOnly: true}
	target := Element{AvailableActions: []string{"invoke"}}
	if !o.Includes(target) || o.Includes(Element{}) {
		t.Fatal("action filter")
	}
	target.Offscreen = true
	if o.Includes(target) {
		t.Fatal("offscreen action included")
	}
	e := Element{AutomationID: "Save"}
	if !(ObserveOptions{AutomationID: "Save"}).Includes(e) || (ObserveOptions{AutomationID: "save"}).Includes(e) {
		t.Fatal("automation id must be exact")
	}
}

func TestMessagePoint(t *testing.T) {
	down, double, up, mask := buttonMessages("middle")
	if down != w.WM_MBUTTONDOWN || double != w.WM_MBUTTONDBLCLK || up != w.WM_MBUTTONUP || mask != w.WPARAM(w.MK_MBUTTON) {
		t.Fatal("middle click sequence")
	}
	data, err := messagePoint(w.POINT{X: -32768, Y: 32767})
	if err != nil || data != 0x7fff8000 {
		t.Fatalf("%x %v", data, err)
	}
	if _, err := messagePoint(w.POINT{X: 32768}); err == nil {
		t.Fatal("coordinate wrapped")
	}
}

func TestEditClasses(t *testing.T) {
	for name, want := range map[string]bool{"edit": true, "richedit50w": true, "windowsforms10.edit.app.0.378734a": true, "windowsforms10.button.app.0": false, "static": false} {
		if editClass(name) != want {
			t.Errorf("edit class %q", name)
		}
	}
}

func TestProcessAccess(t *testing.T) {
	a := processAccess(w.GetCurrentProcess())
	unknown := processAccess(0)
	if a.IntegrityLevel == "unknown" || a.Elevated == nil || a.restriction(a) != "" || a.restriction(unknown) != "unknown" || unknown.Elevated != nil || windowCloaked(0) != nil {
		t.Fatalf("self=%+v unknown=%+v", a, unknown)
	}
	higher := a
	higher.rid++
	if a.restriction(higher) != "higher_integrity" {
		t.Fatal("missing integrity diagnostic")
	}
}

func TestWindowsSessionRequirement(t *testing.T) {
	for _, elevated := range []bool{false, true} {
		a := windowsAccess{ProcessAccess: ProcessAccess{IntegrityLevel: "medium", Elevated: &elevated}, rid: uint32(w.SECURITY_MANDATORY_MEDIUM_RID)}
		if elevated {
			a.rid = uint32(w.SECURITY_MANDATORY_HIGH_RID)
			a.IntegrityLevel = "high"
		}
		if !a.matches(elevated) || a.matches(!elevated) {
			t.Fatal("wrong privilege accepted")
		}
		a.IntegrityLevel = "unknown"
		if a.matches(elevated) {
			t.Fatal("unknown privilege accepted")
		}
	}
}

func TestWindowsControlTypes(t *testing.T) {
	for id, want := range map[w.UIA_CONTROLTYPE_ID]string{
		w.UIA_ButtonControlTypeId: "button", w.UIA_CheckBoxControlTypeId: "check_box", w.UIA_GroupControlTypeId: "group", w.UIA_PaneControlTypeId: "pane", w.UIA_DocumentControlTypeId: "document", w.UIA_AppBarControlTypeId: "app_bar", 0: "",
	} {
		if got := controlTypeName(id); got != want {
			t.Errorf("%d: %q, want %q", id, got, want)
		}
	}
	e := Element{Role: "组", ControlType: "group"}
	if !(ObserveOptions{Role: "组"}).Includes(e) || !(ObserveOptions{Role: "GROUP"}).Includes(e) || (ObserveOptions{Role: "button"}).Includes(e) || (ObserveOptions{Compact: true}).Includes(e) {
		t.Fatal("localized filtering")
	}
	e.Focused = true
	if !(ObserveOptions{Compact: true}).Includes(e) {
		t.Fatal("focused group hidden")
	}
}
