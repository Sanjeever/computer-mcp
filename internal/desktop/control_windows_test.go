package desktop

import (
	w "github.com/zzl/go-win32api/v2/win32"
	"testing"
)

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
