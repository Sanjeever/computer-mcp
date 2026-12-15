package server

import (
	"reflect"
	"strings"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type observationCapabilities struct {
	AppKind              string `json:"app_kind,omitempty"`
	PreferredPointerMode string `json:"preferred_pointer_mode,omitempty"`
	BackgroundInput      string `json:"background_input,omitempty"`
	Framework            string `json:"framework,omitempty"`
	Actionable           int    `json:"actionable_elements"`
	Partial              bool   `json:"partial,omitempty"`
	Method               string `json:"recommended_method,omitempty"`
}

func describeCapabilities(snap *Snapshot) *observationCapabilities {
	o := snap.Scope
	c := &observationCapabilities{Partial: snap.Truncated || o.RootID != "" || o.Text != "" || o.Role != "" || o.AutomationID != "" || o.Region != nil || o.Compact || o.MaxDepth < 64}
	c.Partial = c.Partial || o.InteractiveOnly || o.VisibleOnly
	readable := false
	for _, e := range snap.Elements {
		if e.Framework != "" {
			c.Framework = clip(e.Framework, 64)
		}
		if len(e.AvailableActions) > 0 {
			c.Actionable++
		}
		if e.ControlType != "window" && e.Role != "AXWindow" && (e.Name != "" || e.Value != "" || e.ControlType == "document") {
			readable = true
		}
	}
	if snap.Window.ClassName != "" || c.Framework != "" {
		c.AppKind, c.PreferredPointerMode = pointerStrategy(snap.Window.ClassName, c.Framework)
		if c.PreferredPointerMode == "foreground" {
			c.BackgroundInput = "limited"
		}
	}
	switch {
	case snap.Window.BlockedBy != "":
		c.Method = "inspect_dialog"
	case snap.Window.InputRestriction == "higher_integrity":
		c.Method = "check_permissions"
	case snap.Window.Cloaked != nil && *snap.Window.Cloaked:
		c.Method = "check_visibility"
	case c.AppKind == "tk" && c.Actionable == 0 && !c.Partial:
		c.Method = "screenshot"
	case c.Actionable > 0 || readable:
		c.Method = "accessibility"
	case !c.Partial:
		c.Method = "screenshot"
	}
	return c
}

func pointerStrategy(class, framework string) (kind, mode string) {
	class = strings.ToLower(class)
	fw := strings.ToLower(framework)
	switch {
	case strings.HasPrefix(class, "chrome_widgetwin") || fw == "chrome":
		return "chromium", "foreground"
	case class == "tktoplevel" || class == "tkchild":
		return "tk", "foreground"
	case strings.HasPrefix(class, "qt") || fw == "qt":
		return "qt", "foreground"
	case strings.HasPrefix(class, "windowsforms10.") || fw == "winform":
		return "winforms", "background"
	case strings.HasPrefix(class, "hwndwrapper") || fw == "wpf":
		return "wpf", "foreground"
	case fw == "xaml" || fw == "winui":
		return "xaml", "foreground"
	case class == "unitywndclass" || class == "unrealwindow" || class == "sdl_app":
		return "game", "foreground"
	case fw == "win32" || class == "#32770":
		return "win32", "background"
	}
	return "", ""
}

type popupSummary struct {
	ID    string `json:"window_id"`
	Title string `json:"title,omitempty"`
	Modal bool   `json:"modal,omitempty"`
}

func (s *Snapshot) describePopups(windows []desktop.Window) {
	for _, w := range windows {
		if w.OwnerID != s.Window.ID || w.PID != s.Window.PID || w.Minimized || w.Cloaked != nil && *w.Cloaked {
			continue
		}
		modal := w.ID == s.Window.BlockedBy
		if modal {
			s.RecommendedWindowID = w.ID
		}
		entry := popupSummary{w.ID, clip(w.Title, 256), modal}
		if len(s.Popups) < 8 {
			s.Popups = append(s.Popups, entry)
		} else {
			s.PopupsTruncated = true
			if modal {
				s.Popups[7] = entry
			}
		}
	}
}

type SnapshotDiff struct {
	Snapshot
	BaseID   string   `json:"base_snapshot_id"`
	Removed  []string `json:"removed_element_ids"`
	Order    []string `json:"element_order"`
	Complete bool     `json:"diff_complete"`
}

func sameScope(a, b desktop.ObserveOptions) bool {
	if (a.Region == nil) != (b.Region == nil) {
		return false
	}
	if a.Region != nil && *a.Region != *b.Region {
		return false
	}
	a.Region, b.Region = nil, nil
	return a == b
}

func diffSnapshots(old, current *Snapshot) SnapshotDiff {
	d := SnapshotDiff{Snapshot: *current, BaseID: old.ID, Removed: []string{}, Order: []string{}, Complete: !old.Truncated && !current.Truncated}
	d.Elements = []desktop.Element{}
	previous := make(map[string]desktop.Element, len(old.Elements))
	for _, e := range old.Elements {
		previous[e.ID] = e
	}
	for _, e := range current.Elements {
		d.Order = append(d.Order, e.ID)
		if p, ok := previous[e.ID]; !ok || !reflect.DeepEqual(p, e) {
			d.Elements = append(d.Elements, e)
		}
		delete(previous, e.ID)
	}
	for _, e := range old.Elements {
		if _, ok := previous[e.ID]; ok {
			d.Removed = append(d.Removed, e.ID)
		}
	}
	return d
}
