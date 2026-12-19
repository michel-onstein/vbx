package engine

import (
	"path/filepath"
	"testing"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/drift"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// The alerts, capacity and per-item estimates bv v0.30.0 adds to
// --robot-triage, --robot-plan and --robot-burndown. The numbers are bv
// v0.30.0's over the fixtures, at the parity harness's pinned clock.

func TestTriageCarriesTheProactiveDriftAlerts(t *testing.T) {
	setClock(t, readinessClock)
	s, err := Open(OpenConfig{Path: demoFixturePath(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	got := call[struct {
		Alerts []analysis.Alert `json:"alerts"`
	}](t, s, "triage", nil)
	counts := map[string]int{}
	for _, alert := range got.Alerts {
		counts[alert.Type]++
	}
	// bv v0.30.0 over the demo: 18 alerts, of which vbx used to carry two.
	want := map[string]int{
		"stale": 1, "stale_issue": 14, "abandoned_claim": 1, "blocking_cascade": 1, "high_impact_unblock": 1,
	}
	if len(got.Alerts) != 18 {
		t.Errorf("triage carries %d alerts, want bv's 18: %v", len(got.Alerts), counts)
	}
	for typ, n := range want {
		if counts[typ] != n {
			t.Errorf("triage alerts of type %s = %d, want %d", typ, counts[typ], n)
		}
	}
}

func TestMergeDriftAlertsDeduplicatesAsBVDoes(t *testing.T) {
	triage := analysis.TriageResult{Alerts: []analysis.Alert{
		{Type: "velocity_drop", Message: "slow"},
		{Type: "abandoned_claim", IssueID: "a", Message: "claimed"},
		{Type: "stale_issue", IssueID: "b", Message: "old"},
	}}
	mergeDriftAlerts(&triage, []drift.Alert{
		{Type: drift.AlertVelocityDrop, Message: "slower"},                          // triage has one
		{Type: drift.AlertAbandonedClaim, IssueID: "a", Message: "claimed again"},   // same bead
		{Type: drift.AlertStaleIssue, IssueID: "b", Message: "old"},                 // word for word
		{Type: drift.AlertStaleIssue, IssueID: "c", Message: "older"},               // new
		{Type: drift.AlertPotentialDuplicate, IssueID: "d", RelatedIssueID: "e"},    // a pair
		{Type: drift.AlertBlockingCascade, RelatedIssueID: "f", Message: "cascade"}, // related alone
	})
	if len(triage.Alerts) != 6 {
		t.Fatalf("alerts = %+v, want the 3 it had and 3 new", triage.Alerts)
	}
	if got := triage.Alerts[4].IssueIDs; len(got) != 2 || got[0] != "d" || got[1] != "e" {
		t.Errorf("a pair's issue_ids = %v, want [d e]", got)
	}
	if got := triage.Alerts[5].IssueIDs; len(got) != 1 || got[0] != "f" {
		t.Errorf("a related-only alert's issue_ids = %v, want [f]", got)
	}
}

func TestPlanCarriesCapacityAndItemEstimates(t *testing.T) {
	setClock(t, readinessClock)
	s, err := Open(OpenConfig{Path: demoFixturePath(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	plan := call[analysis.ExecutionPlan](t, s, "plan", nil)
	// bv v0.30.0 over the demo.
	c := plan.Capacity
	if c == nil || c.OpenCount != 15 || c.TotalMinutes != 15981 || c.CriticalPathMinutes != 4473 ||
		c.ParallelizablePct != 72 || c.Days1Agent != 186.45 || c.Days4AgentsMax != 85.75 ||
		len(c.CriticalPathIDs) != 2 || c.CriticalPathIDs[0] != "vbx-12" {
		t.Fatalf("capacity = %+v, want bv's", c)
	}
	var first *analysis.PlanItem
	for ti := range plan.Tracks {
		for ii := range plan.Tracks[ti].Items {
			if plan.Tracks[ti].Items[ii].ID == "vbx-12" {
				first = &plan.Tracks[ti].Items[ii]
			}
		}
	}
	if first == nil || first.ETADays == nil || *first.ETADays != 21.51 ||
		first.ETADate != "2026-09-19T22:59:12Z" || *first.ETAConfidence != 0.45 ||
		first.RiskScore != 0.161 || first.RiskExplanation != "Low risk - stable dependency structure" {
		t.Errorf("vbx-12 = %+v, want bv's 21.51 days, 0.45 confidence, 0.161 risk", first)
	}
}

func TestBurndownCarriesCapacityOverTheSprintsOpenBeads(t *testing.T) {
	setClock(t, readinessClock)
	path, err := filepath.Abs(filepath.Join("..", "..", "..", "Fixtures", "sprints"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(OpenConfig{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	burned := call[struct {
		Capacity *analysis.PlanCapacity `json:"capacity"`
	}](t, s, "burndown", map[string]any{"id": "spr-sprint-2"})
	c := burned.Capacity
	if c == nil || c.OpenCount != 7 || c.TotalMinutes != 484 || c.CriticalPathMinutes != 142 ||
		c.ParallelizablePct != 70.7 || c.Days1Agent != 42.58 ||
		len(c.CriticalPathIDs) != 2 || c.CriticalPathIDs[0] != "spr-6" {
		t.Errorf("burndown capacity = %+v, want bv v0.30.0's", c)
	}

	// No open bead of the sprint in scope: the block is absent, not zero.
	none := call[map[string]any](t, s, "burndown",
		map[string]any{"id": "spr-sprint-2", "label": "no-such-label"})
	if _, present := none["capacity"]; present {
		t.Errorf("an empty scope carries capacity %v, want it absent", none["capacity"])
	}
}

// A workspace load that dropped a record is not claim-safe, and bv v0.30.0
// then says so on every bead, so a drift alert read from one says "source
// authority is incomplete or stale" rather than the binding's own reason.
func TestPartialWorkspaceAlertsSayTheAuthorityIsIncomplete(t *testing.T) {
	setClock(t, readinessClock)
	saved := attachLiveOrigins
	t.Cleanup(func() { attachLiveOrigins = saved })
	attachLiveOrigins = func(issues []model.Issue, _ string, _ bool) {
		for i := range issues {
			issues[i].Origin = &model.IssueOrigin{LocalID: issues[i].ID, ReadOnlyReason: "no tracker"}
		}
	}
	old := `{"id":"1","title":"Serve","status":"open","issue_type":"task","priority":1,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}` + "\n"
	dir := writeWorkspace(t, feedbackWorkspaceConfig, map[string]string{
		"api": old + "{not json\n",
		"web": old,
	})
	s, err := Open(OpenConfig{Path: filepath.Join(dir, ".bv", "workspace.yaml"), LiveTrackerActions: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	got := call[struct {
		Alerts []analysis.Alert `json:"alerts"`
	}](t, s, "triage", nil)
	stale := 0
	for _, alert := range got.Alerts {
		if alert.Type != "stale_issue" {
			continue
		}
		stale++
		if alert.ActionUnavailableReason != incompleteAuthority {
			t.Errorf("stale_issue %s: reason %q, want %q", alert.IssueID, alert.ActionUnavailableReason, incompleteAuthority)
		}
	}
	if stale == 0 {
		t.Fatalf("no stale_issue alert to check in %+v", got.Alerts)
	}
}
