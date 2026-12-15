package desktop

import (
	"unsafe"

	w "github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/sys/windows"
)

type windowsAccess struct {
	ProcessAccess
	rid uint32
}

// 启动检查仅读取本进程令牌，不初始化 UIA 或请求提升权限。
func MatchesWindowsSession(elevated bool) bool {
	return processAccess(w.GetCurrentProcess()).matches(elevated)
}

func (a windowsAccess) matches(elevated bool) bool {
	return a.Elevated != nil && *a.Elevated == elevated && a.IntegrityLevel != "unknown" && (a.rid >= uint32(w.SECURITY_MANDATORY_HIGH_RID)) == elevated
}

func (a windowsAccess) restriction(target windowsAccess) string {
	if a.IntegrityLevel == "unknown" || target.IntegrityLevel == "unknown" {
		return "unknown"
	}
	if target.rid > a.rid {
		return "higher_integrity"
	}
	return ""
}

func processAccess(process w.HANDLE) windowsAccess {
	a := windowsAccess{ProcessAccess: ProcessAccess{IntegrityLevel: "unknown"}}
	var token w.HANDLE
	if ok, _ := w.OpenProcessToken(process, w.TOKEN_QUERY, &token); ok == 0 {
		return a
	}
	defer w.CloseHandle(token)
	var elevation w.TOKEN_ELEVATION
	var size uint32
	if ok, _ := w.GetTokenInformation(token, w.TokenElevation, unsafe.Pointer(&elevation), uint32(unsafe.Sizeof(elevation)), &size); ok != 0 {
		elevated := elevation.TokenIsElevated != 0
		a.Elevated = &elevated
	}
	var label struct {
		w.TOKEN_MANDATORY_LABEL
		sid [w.SECURITY_MAX_SID_SIZE]byte
	}
	if ok, _ := w.GetTokenInformation(token, w.TokenIntegrityLevel, unsafe.Pointer(&label), uint32(unsafe.Sizeof(label)), &size); ok == 0 {
		return a
	}
	count, _ := w.GetSidSubAuthorityCount(label.Label.Sid)
	if count == nil || *count == 0 {
		return a
	}
	rid, _ := w.GetSidSubAuthority(label.Label.Sid, uint32(*count)-1)
	if rid == nil {
		return a
	}
	a.rid = *rid
	switch {
	case *rid >= uint32(w.SECURITY_MANDATORY_PROTECTED_PROCESS_RID):
		a.IntegrityLevel = "protected"
	case *rid >= uint32(w.SECURITY_MANDATORY_SYSTEM_RID):
		a.IntegrityLevel = "system"
	case *rid >= uint32(w.SECURITY_MANDATORY_HIGH_RID):
		a.IntegrityLevel = "high"
	case *rid >= w.SECURITY_MANDATORY_MEDIUM_PLUS_RID:
		a.IntegrityLevel = "medium_plus"
	case *rid >= uint32(w.SECURITY_MANDATORY_MEDIUM_RID):
		a.IntegrityLevel = "medium"
	case *rid >= uint32(w.SECURITY_MANDATORY_LOW_RID):
		a.IntegrityLevel = "low"
	default:
		a.IntegrityLevel = "untrusted"
	}
	return a
}

func windowCloaked(h w.HWND) *bool {
	var flags uint32
	if windows.DwmGetWindowAttribute(windows.HWND(h), windows.DWMWA_CLOAKED, unsafe.Pointer(&flags), uint32(unsafe.Sizeof(flags))) != nil {
		return nil
	}
	cloaked := flags != 0
	return &cloaked
}
