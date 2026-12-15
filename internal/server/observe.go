package server

import (
	"reflect"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type observationCapabilities struct {
	Framework  string `json:"framework,omitempty"`
	Actionable int    `json:"actionable_elements"`
	Partial    bool   `json:"partial,omitempty"`
	Method     string `json:"recommended_method,omitempty"`
}

func describeCapabilities(snap *Snapshot) *observationCapabilities {
	o := snap.Scope
	c := &observationCapabilities{Partial: snap.Truncated || o.RootID != "" || o.Text != "" || o.Role != "" || o.AutomationID != "" || o.Region != nil || o.Compact || o.MaxDepth < 64}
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
	switch {
	case snap.Window.BlockedBy != "":
		c.Method = "inspect_dialog"
	case snap.Window.InputRestriction == "higher_integrity":
		c.Method = "check_permissions"
	case snap.Window.Cloaked != nil && *snap.Window.Cloaked:
		c.Method = "check_visibility"
	case c.Actionable > 0 || readable:
		c.Method = "accessibility"
	case !c.Partial:
		c.Method = "screenshot"
	}
	return c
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
