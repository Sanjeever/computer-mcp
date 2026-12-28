package server

import (
	"context"
	"runtime"
	"slices"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
)

type WindowSelector struct {
	// Exact native window identity.
	WindowID string `json:"window_id,omitempty"`
	// Application name or identifier.
	ByApp string `json:"by_app,omitempty"`
	// Case-insensitive title fragment.
	ByTitle string `json:"by_title,omitempty"`
}

func (a WindowSelector) resolve(b desktop.Backend) (desktop.Window, error) {
	if a.ByApp == "" && a.ByTitle == "" {
		return findWindow(b, a.WindowID, false)
	}
	if a.WindowID != "" {
		return desktop.Window{}, desktop.Fail("invalid_argument", "choose window_id or window filters")
	}
	all, err := b.Windows()
	if err != nil {
		return desktop.Window{}, err
	}
	matches := selectWindows(all, a.ByApp, a.ByTitle)
	switch len(matches) {
	case 0:
		return desktop.Window{}, desktop.Fail("window_not_found", "no matching window")
	case 1:
		return matches[0], nil
	default:
		return desktop.Window{}, desktop.Fail("ambiguous_window", "narrow the window filters")
	}
}

type Target struct {
	// Number from a previous search in this session.
	Ref int `json:"ref,omitempty"`
	// Exact accessible name.
	Name string `json:"name,omitempty"`
	// Substring of name or readable value.
	Text string `json:"text,omitempty"`
	// Native role or normalized control type.
	Role string `json:"role,omitempty"`
	// Windows automation identifier.
	AutomationID string `json:"automation_id,omitempty"`
}

type FindArgs struct {
	WindowSelector
	// Short form for a substring search without nesting a target.
	Text string `json:"text,omitempty"`
	// Optional intersection of control filters.
	Target Target `json:"target,omitempty"`
	// Maximum number of matching controls.
	MaxElements int `json:"max_elements,omitempty"`
	// Overlay search numbers on an additional copy of the window image.
	Annotate bool `json:"annotate,omitempty"`
	// Window capture source for annotated searches.
	CaptureEngine string `json:"capture_engine,omitempty"`
}

type foundControl struct {
	desktop.Element
	// Session-local selector number.
	Ref int `json:"ref"`
	// Top-left badge position in the annotated image when placed.
	Badge *desktop.Point `json:"badge,omitempty"`
}

type searchResult struct {
	// Arguments for the original or annotated image coordinate frame.
	ImageInput *imageInput `json:"image_input,omitempty"`
	// Actual capture source when explicitly selected.
	CaptureEngine string `json:"capture_engine,omitempty"`
	// Desktop bounds represented by the numbered image.
	Region *desktop.Rect `json:"region,omitempty"`
	// Window that supplied the controls.
	Window desktop.Window `json:"window"`
	// Matching controls in native traversal order.
	Matches []foundControl `json:"matches"`
	// More controls may exist outside the traversal budget.
	Truncated bool `json:"truncated"`
	// Pixel dimensions of both returned images.
	ImageWidth  int `json:"image_width,omitempty"`
	ImageHeight int `json:"image_height,omitempty"`
	// Only retained until the two response images are assembled.
	image []byte
}

// Keep Go values only. A traversal invalidates the backend's retained AX/UIA objects.
type searchHistory struct {
	// Monotonic IDs prevent an evicted number from selecting another control.
	next int
	// Most recent numbered search per window, oldest first.
	windows []searchResult
}

func (h *searchHistory) remember(r searchResult) {
	h.windows = slices.DeleteFunc(h.windows, func(prev searchResult) bool { return prev.Window.ID == r.Window.ID })
	if len(h.windows) == 8 {
		h.windows = slices.Delete(h.windows, 0, 1)
	}
	for i := range r.Matches {
		h.next++
		r.Matches[i].Ref = h.next
	}
	h.windows = append(h.windows, r)
}

func (h *searchHistory) lookup(ref int) (desktop.Window, desktop.Element, error) {
	for _, r := range h.windows {
		if len(r.Matches) == 0 {
			continue
		}
		i := ref - r.Matches[0].Ref
		if i >= 0 && i < len(r.Matches) {
			return r.Window, r.Matches[i].Element, nil
		}
	}
	return desktop.Window{}, desktop.Element{}, desktop.Fail("stale_target", "unknown or replaced ref")
}

func (t Target) validate() error {
	if t.Ref < 0 || t.Ref != 0 && t != (Target{Ref: t.Ref}) || len(t.Name) > 512 || len(t.Text) > 1024 || len(t.Role) > 128 || len(t.AutomationID) > 512 {
		return desktop.Fail("invalid_argument", "use ref alone or bounded name, text, role and automation_id")
	}
	return nil
}

func search(ctx context.Context, s *state, a FindArgs) (searchResult, error) {
	if err := a.Target.validate(); err != nil {
		return searchResult{}, err
	}
	t := a.Target
	var old desktop.Element
	var owner desktop.Window
	if t.Ref != 0 {
		var err error
		owner, old, err = s.searches.lookup(t.Ref)
		if err != nil {
			return searchResult{}, err
		}
		if a.WindowSelector == (WindowSelector{}) {
			a.WindowID = owner.ID
		}
		t.Name, t.Role, t.AutomationID = old.Name, old.Role, old.AutomationID
	}
	w, err := a.resolve(s.backend)
	if err != nil {
		return searchResult{}, err
	}
	if t.Ref != 0 && (owner.ID != w.ID || owner.PID != w.PID) {
		return searchResult{}, desktop.Fail("stale_target", "window changed")
	}
	filter := t.Text
	if filter == "" {
		filter = t.Name
	}
	r := observeTarget(ctx, s, ObserveArgs{WindowID: w.ID, Role: t.Role, Text: filter, AutomationID: t.AutomationID, MaxElements: a.MaxElements, Screenshot: a.Annotate, CaptureEngine: a.CaptureEngine}, &w)
	if r.err != nil {
		return searchResult{}, r.err
	}
	snap := r.value.(*Snapshot)
	out := searchResult{Window: w, Matches: []foundControl{}, Truncated: snap.Truncated, image: r.image, ImageWidth: snap.ImageWidth, ImageHeight: snap.ImageHeight}
	if a.Annotate {
		out.ImageInput = snap.ImageInput
		region := snap.Region
		out.Region = &region
		out.CaptureEngine = snap.CaptureEngine
	}
	for _, e := range snap.Elements {
		if !snap.Scope.Includes(e) || t.Name != "" && e.Name != t.Name {
			continue
		}
		// AX IDs can change after observing another window. Rebind named selectors
		// only when unique. UIA runtime IDs survive traversal of unrelated windows.
		if t.Ref != 0 && (e.Name != old.Name || e.ControlType != old.ControlType || (runtime.GOOS != "darwin" || old.Name == "") && old.ID != e.ID) {
			continue
		}
		out.Matches = append(out.Matches, foundControl{Element: e, Ref: t.Ref})
	}
	if t.Ref != 0 && (len(out.Matches) != 1 || runtime.GOOS == "darwin" && out.Truncated) {
		return searchResult{}, desktop.Fail("stale_target", "control changed or no longer unique")
	}
	return out, nil
}

func find(ctx context.Context, s *state, a FindArgs) response {
	if a.Text != "" {
		if a.Target.Text != "" && a.Target.Text != a.Text {
			return invalid("text conflicts with target.text")
		}
		a.Target.Text = a.Text
	}
	r, err := search(ctx, s, a)
	if err != nil {
		return response{err: err}
	}
	original := r.image
	r.image = nil
	if a.Target.Ref == 0 {
		s.searches.remember(r)
	}
	if !a.Annotate {
		return response{value: r}
	}
	marked, err := annotate(original, r)
	if err == nil {
		s.images.remember(s.snapshot)
	}
	return response{value: r, image: marked, original: original, err: err}
}
