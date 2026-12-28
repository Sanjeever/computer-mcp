package server

import "testing"

type appDesktop struct {
	*fakeDesktop
	resources []string
}

func (b *appDesktop) OpenResource(action, resource string) error {
	b.resources = append(b.resources, action+" "+resource)
	return b.err
}

func TestAppOpenAndWait(t *testing.T) {
	_, f := setup()
	f.windows[0].Title = "Fixture"
	b := &appDesktop{fakeDesktop: f}
	cs, _ := connectBatchTest(t, b)
	var got actionResult
	args := map[string]any{"action": "open_url", "resource": "https://example.org/a?b=1&c=2", "wait_for": map[string]any{"by_title": "fixture"}, "observe_after": map[string]any{}}
	r := batchTestCall(t, cs, "computer_app", args, &got)
	if r.IsError || got.WindowID != "w1" || got.Observation == nil || len(b.resources) != 1 || b.resources[0] != "open_url https://example.org/a?b=1&c=2" {
		t.Fatal(got, b.resources)
	}
	args["wait_for"] = map[string]any{"by_title": "missing"}
	args["timeout_ms"] = 10
	got = actionResult{}
	r = batchTestCall(t, cs, "computer_app", args, &got)
	if r.IsError || got.Delivery != "delivered_unverified" || got.ObservationError == nil || got.ObservationError.Code != "condition_timeout" || len(b.resources) != 2 {
		t.Fatal(got)
	}
	args["resource"] = "relative.docx"
	r = batchTestCall(t, cs, "computer_app", args, &got)
	if !r.IsError || len(b.resources) != 2 {
		t.Fatal("invalid URL dispatched")
	}
}
