//go:build !windows

package desktop

func MatchesWindowsSession(bool) bool { return false }
