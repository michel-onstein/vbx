package engine

import (
	"slices"
	"testing"
)

// The app's not-ready labels setting reaches `actionable` as
// `not_ready_labels` and comes back as the beads that label-class withholds
// (vbx-v71u.7). Without labels nothing is listed, so a workspace that never
// opted in draws no badge.
func TestActionableReportsNotReadyLabels(t *testing.T) {
	s, err := Open(OpenConfig{Path: demoFixturePath(t)})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(s.Close)

	type payload struct {
		NotReady []string `json:"not_ready"`
	}
	none := call[payload](t, s, "actionable", nil)
	if len(none.NotReady) != 0 {
		t.Errorf("not_ready without labels = %v, want none", none.NotReady)
	}

	got := call[payload](t, s, "actionable", map[string]string{"not_ready_labels": " UI , nonesuch "})
	for _, id := range []string{"vbx-4", "vbx-5"} {
		if !slices.Contains(got.NotReady, id) {
			t.Errorf("not_ready = %v, want it to hold %s (label ui, case-insensitive)", got.NotReady, id)
		}
	}
	if slices.Contains(got.NotReady, "vbx-10") {
		t.Errorf("not_ready = %v holds vbx-10, which has no such label", got.NotReady)
	}
	if slices.Contains(got.NotReady, "vbx-1") {
		t.Errorf("not_ready = %v holds the closed vbx-1", got.NotReady)
	}
}
