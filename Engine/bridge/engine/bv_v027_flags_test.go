package engine

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// bv v0.27.0's three robot flags: --brief, --robot-include-inactive and
// --robot-history-timeout-ms (vbx-tk8c).

// openInactiveWorkspace holds one open task and one pinned one.
func openInactiveWorkspace(t *testing.T) *Session {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".beads"), 0o755); err != nil {
		t.Fatal(err)
	}
	const rows = `{"id":"in-1","title":"Open task","status":"open","issue_type":"task","priority":2,"created_at":"2026-05-01T09:00:00Z","updated_at":"2026-07-01T12:00:00Z"}
{"id":"in-2","title":"Pinned note","status":"open","issue_type":"task","priority":2,"pinned":true,"created_at":"2026-05-01T09:00:00Z","updated_at":"2026-07-01T12:00:00Z"}
`
	if err := os.WriteFile(filepath.Join(dir, ".beads", "issues.jsonl"), []byte(rows), 0o644); err != nil {
		t.Fatal(err)
	}
	return openReadiness(t, dir)
}

func TestBriefTriageKeepsOnlyDecisionFields(t *testing.T) {
	s := openReadiness(t, readinessFixturePath(t))
	got := call[map[string]any](t, s, "triage", map[string]any{"brief": true})
	if got["brief"] != true {
		t.Errorf("brief = %v, want true", got["brief"])
	}
	for _, gone := range []string{"project_health", "commands", "meta", "feedback", "alerts"} {
		if _, ok := got[gone]; ok {
			t.Errorf("a brief triage still carries %q", gone)
		}
	}
	recs, _ := got["recommendations"].([]any)
	if len(recs) == 0 {
		t.Fatal("a brief triage ranked nothing")
	}
	for _, kept := range []string{"quick_ref", "data_hash"} {
		if _, ok := got[kept]; !ok {
			t.Errorf("a brief triage lost %q", kept)
		}
	}
	rec, _ := recs[0].(map[string]any)
	for _, gone := range []string{"breakdown", "reasons", "action", "confidence"} {
		if _, ok := rec[gone]; ok {
			t.Errorf("a brief recommendation still carries %q", gone)
		}
	}
	if rec["id"] == nil || rec["claimable"] == nil || rec["actions"] == nil {
		t.Errorf("a brief recommendation lost a decision field: %v", rec)
	}
	full := call[map[string]any](t, s, "triage", nil)
	if full["brief"] != nil || full["project_health"] == nil {
		t.Errorf("a triage without brief must stay full, got brief=%v", full["brief"])
	}
}

func TestIncludeInactiveCountsPinnedBeads(t *testing.T) {
	s := openInactiveWorkspace(t)
	if got := call[capacityPayload](t, s, "capacity", nil); got.OpenIssueCount != 1 {
		t.Errorf("capacity open_issue_count = %d, want 1 without the flag", got.OpenIssueCount)
	}
	got := call[capacityPayload](t, s, "capacity", map[string]any{"include_inactive": true})
	if got.OpenIssueCount != 2 {
		t.Errorf("capacity open_issue_count = %d, want 2 with include_inactive", got.OpenIssueCount)
	}
	type forecasts struct {
		Count int `json:"forecast_count"`
	}
	if n := call[forecasts](t, s, "forecast", map[string]any{"target": "all"}).Count; n != 1 {
		t.Errorf("forecast_count = %d, want 1 without the flag", n)
	}
	if n := call[forecasts](t, s, "forecast", map[string]any{"target": "all", "include_inactive": true}).Count; n != 2 {
		t.Errorf("forecast_count = %d, want 2 with include_inactive", n)
	}
}

func TestHistoryTimeoutResolution(t *testing.T) {
	zero, five, negative := 0, 5, -1
	for _, c := range []struct {
		name string
		ms   *int
		want time.Duration
	}{
		{"absent is bv's default", nil, triageHistoryTimeout},
		{"unset is bv's default", &negative, triageHistoryTimeout},
		{"zero is unbounded", &zero, 0},
		{"a budget in milliseconds", &five, 5 * time.Millisecond},
	} {
		if got := historyTimeout(c.ms); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// --robot-triage-by-track and --robot-triage-by-label (vbx-hy5o): the same
// triage, with the recommendations also grouped.
func TestTriageGroupsByTrackAndByLabelOnRequest(t *testing.T) {
	s := openReadiness(t, readinessFixturePath(t))
	plain := call[map[string]any](t, s, "triage", nil)
	if plain["recommendations_by_track"] != nil || plain["recommendations_by_label"] != nil {
		t.Fatalf("an ungrouped triage carries groups: %v", plain["recommendations_by_track"])
	}
	byTrack := call[map[string]any](t, s, "triage", map[string]any{"group_by_track": true})
	if tracks, _ := byTrack["recommendations_by_track"].([]any); len(tracks) == 0 {
		t.Errorf("group_by_track returned no tracks: %v", byTrack["recommendations_by_track"])
	}
	if byTrack["recommendations_by_label"] != nil {
		t.Errorf("group_by_track also grouped by label")
	}
	byLabel := call[map[string]any](t, s, "triage", map[string]any{"group_by_label": true})
	if labels, _ := byLabel["recommendations_by_label"].([]any); len(labels) == 0 {
		t.Errorf("group_by_label returned no labels: %v", byLabel["recommendations_by_label"])
	}
	if byLabel["recommendations_by_track"] != nil {
		t.Errorf("group_by_label also grouped by track")
	}
}
