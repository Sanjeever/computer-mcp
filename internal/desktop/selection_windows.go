package desktop

import (
	"strings"
	"unicode/utf16"

	w "github.com/zzl/go-win32api/v2/win32"
)

// EM_GETSEL packs two UTF-16 offsets. For larger documents its return value
// may overflow. Keep these operations explicitly unverified rather than
// inferring a successful insertion from a matching substring.
func selectionReadback(h w.HWND, replacement string) (func() error, error) {
	const limit = 65535
	length, err := sendControlMessage(h, w.WM_GETTEXTLENGTH, 0, 0)
	if err != nil {
		return nil, err
	}
	if length > limit {
		return nil, nil
	}
	selection, err := sendControlMessage(h, w.EM_GETSEL, 0, 0)
	if err != nil {
		return nil, err
	}
	if uint32(selection) == 0xffffffff {
		return nil, nil
	}
	from, to := int(uint16(selection)), int(uint16(selection>>16))
	rich := richEditClass(messageClass(h))
	normalize := func(text string) string {
		lines := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
		if rich {
			return strings.ReplaceAll(lines, "\n", "\r")
		}
		return strings.ReplaceAll(lines, "\n", "\r\n")
	}
	// WM_GETTEXT can expand RichEdit paragraph marks to CRLF, while
	// EM_GETSEL counts each paragraph mark as a single character.
	before, err := controlText(h, int(length)*2+1)
	if err != nil {
		return nil, err
	}
	units := utf16.Encode([]rune(normalize(before)))
	if from > to || to > len(units) || len(units) > limit {
		return nil, nil
	}
	expected := string(utf16.Decode(units[:from])) + normalize(replacement) + string(utf16.Decode(units[to:]))
	maxUnits := len(utf16.Encode([]rune(expected)))*2 + 1
	return func() error {
		if err := writableEdit(h); err != nil {
			return err
		}
		after, err := controlText(h, maxUnits)
		if err != nil {
			return err
		}
		if normalize(after) != expected {
			return Fail("action_unverified", "edit contents do not match the requested selection replacement")
		}
		return nil
	}, nil
}
