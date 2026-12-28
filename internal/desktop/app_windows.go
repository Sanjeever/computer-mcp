package desktop

import (
	"fmt"
	"unsafe"

	w "github.com/zzl/go-win32api/v2/win32"
)

// Pass one resource to its registered handler, without parsing a command line.
func (*winBackend) OpenResource(_ string, resource string) error {
	info := w.SHELLEXECUTEINFOW{
		FMask:  w.SEE_MASK_NOASYNC | w.SEE_MASK_FLAG_NO_UI,
		LpVerb: w.StrToPwstr("open"), LpFile: w.StrToPwstr(resource), NShow: int32(w.SW_SHOWNORMAL),
	}
	info.CbSize = uint32(unsafe.Sizeof(info))
	if ok, code := w.ShellExecuteExW(&info); ok == 0 {
		return Fail("native_error", fmt.Sprintf("ShellExecuteExW: %v (%d)", code, code))
	}
	return nil
}
