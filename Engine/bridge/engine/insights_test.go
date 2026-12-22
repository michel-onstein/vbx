package engine

import (
	"bytes"
	"encoding/json"
	"testing"
)

// insightsTopLevel decodes the payload's top level as raw members, so a test
// can ask which keys are present.
func insightsTopLevel(t *testing.T, s *Session, req any) map[string]json.RawMessage {
	t.Helper()
	return call[map[string]json.RawMessage](t, s, "insights", req)
}

// bv v0.30.0 inlines Insights' PascalCase fields at the top level, beside
// analysis_config, the what-ifs and the usage hints; there is no `insights`
// member (vbx-t3b2).
func TestInsightsTakeBvsPayloadShape(t *testing.T) {
	s := openDemoFull(t)
	top := insightsTopLevel(t, s, nil)
	for _, key := range []string{
		"analysis_config", "status", "Bottlenecks", "Keystones", "Influencers", "Hubs",
		"Authorities", "Cores", "Articulation", "Slack", "Orphans", "Cycles",
		"ClusterDensity", "Velocity", "Stats", "full_stats", "top_what_ifs", "high_risk",
		"usage_hints",
	} {
		if _, ok := top[key]; !ok {
			t.Errorf("insights has no %s", key)
		}
	}
	for _, key := range []string{"insights", "label_scope", "label_context"} {
		if _, ok := top[key]; ok {
			t.Errorf("unscoped insights carries %s, which bv's does not", key)
		}
	}

	// Each watchlist entry carries its readiness, as bv v0.30.0's does.
	var high []map[string]json.RawMessage
	if err := json.Unmarshal(top["high_risk"], &high); err != nil {
		t.Fatal(err)
	}
	if len(high) == 0 {
		t.Fatal("no high_risk entry to check")
	}
	for _, entry := range high {
		if _, ok := entry["claimable"]; !ok {
			t.Errorf("high_risk entry %s has no claimable", entry["issue_id"])
		}
	}
}

// full_stats keeps bv's field order — pagerank first, articulation_points
// after slack — because the agent brief's insights.json is compared with bv's
// byte for byte.
func TestInsightsFullStatsKeepBvsFieldOrder(t *testing.T) {
	s := openDemoFull(t)
	top := insightsTopLevel(t, s, nil)
	order := []string{
		`"pagerank"`, `"betweenness"`, `"eigenvector"`, `"hubs"`, `"authorities"`,
		`"critical_path_score"`, `"core_number"`, `"slack"`, `"articulation_points"`,
	}
	full := top["full_stats"]
	last := -1
	for _, key := range order {
		at := bytes.Index(full, []byte(key+":"))
		if at < 0 {
			t.Fatalf("full_stats has no %s", key)
		}
		if at < last {
			t.Errorf("full_stats writes %s out of bv's order", key)
		}
		last = at
	}
}

// --robot-max-results cuts the insight lists, the what-ifs and the watchlist,
// and leaves the full_stats maps at the map limit.
func TestInsightsMaxResultsCutsTheListsNotTheMaps(t *testing.T) {
	s := openDemoFull(t)
	type shape struct {
		Bottlenecks []json.RawMessage `json:"Bottlenecks"`
		TopWhatIfs  []json.RawMessage `json:"top_what_ifs"`
		HighRisk    []json.RawMessage `json:"high_risk"`
		FullStats   struct {
			PageRank map[string]float64 `json:"pagerank"`
		} `json:"full_stats"`
	}
	whole := call[shape](t, s, "insights", nil)
	cut := call[shape](t, s, "insights", map[string]any{"max_results": 1})
	if len(whole.HighRisk) < 2 || len(whole.TopWhatIfs) < 2 || len(whole.Bottlenecks) < 2 {
		t.Fatalf("the demo needs two of each to show a cut: %d risks, %d what-ifs, %d bottlenecks",
			len(whole.HighRisk), len(whole.TopWhatIfs), len(whole.Bottlenecks))
	}
	if len(cut.HighRisk) != 1 || len(cut.TopWhatIfs) != 1 || len(cut.Bottlenecks) != 1 {
		t.Errorf("max_results 1 left %d risks, %d what-ifs, %d bottlenecks, want one each",
			len(cut.HighRisk), len(cut.TopWhatIfs), len(cut.Bottlenecks))
	}
	if len(cut.FullStats.PageRank) != len(whole.FullStats.PageRank) {
		t.Errorf("max_results cut pagerank to %d of %d", len(cut.FullStats.PageRank), len(whole.FullStats.PageRank))
	}
}

// Under --label the payload names the label and carries its health, as bv's
// RobotContext.LabelContext does.
func TestLabelScopedInsightsCarryTheLabelsHealth(t *testing.T) {
	s := openDemoFull(t)
	got := call[struct {
		LabelScope   string `json:"label_scope"`
		LabelContext *struct {
			Label string `json:"label"`
		} `json:"label_context"`
	}](t, s, "insights", map[string]any{"label": "engine"})
	if got.LabelScope != "engine" {
		t.Errorf("label_scope = %q, want engine", got.LabelScope)
	}
	if got.LabelContext == nil || got.LabelContext.Label != "engine" {
		t.Errorf("label_context = %+v, want the engine label's health", got.LabelContext)
	}

	// A label nothing carries has no health to report.
	unknown := insightsTopLevel(t, s, map[string]any{"label": "no-such-label"})
	if _, ok := unknown["label_context"]; ok {
		t.Error("an unknown label carries a label_context")
	}
}

// The not-ready label-class marks a bead on the watchlist and takes its
// claim away.
func TestInsightsMarkNotReadyLabels(t *testing.T) {
	setClock(t, readinessClock)
	s := openReadiness(t, readinessFixturePath(t))
	type entry struct {
		IssueID   string `json:"issue_id"`
		Claimable bool   `json:"claimable"`
		NotReady  bool   `json:"not_ready"`
	}
	type shape struct {
		HighRisk []entry `json:"high_risk"`
	}
	find := func(p shape, id string) *entry {
		for i := range p.HighRisk {
			if p.HighRisk[i].IssueID == id {
				return &p.HighRisk[i]
			}
		}
		return nil
	}
	plain := find(call[shape](t, s, "insights", nil), "rdy-1")
	if plain == nil || !plain.Claimable || plain.NotReady {
		t.Fatalf("rdy-1 unlabelled: %+v, want claimable and ready", plain)
	}
	marked := find(call[shape](t, s, "insights", map[string]any{"not_ready_labels": "control"}), "rdy-1")
	if marked == nil || marked.Claimable || !marked.NotReady {
		t.Errorf("rdy-1 under not-ready control: %+v, want not ready and not claimable", marked)
	}
}

// Across repositories the payload carries bv's cross_repo_flow, its handoff
// blockers annotated with their readiness.
func TestInsightsReportCrossRepositoryFlow(t *testing.T) {
	s := openWorkspace(t)
	got := call[struct {
		CrossRepoFlow *struct {
			Repos              []string `json:"repos"`
			TotalCrossRepoDeps int      `json:"total_cross_repo_deps"`
			TopHandoffBlockers []struct {
				IssueID string          `json:"issue_id"`
				Claim   json.RawMessage `json:"claimable"`
			} `json:"top_handoff_blockers"`
		} `json:"cross_repo_flow"`
	}](t, s, "insights", nil)
	flow := got.CrossRepoFlow
	if flow == nil {
		t.Fatal("no cross_repo_flow over a workspace with a cross-repository edge")
	}
	if len(flow.Repos) < 2 || flow.TotalCrossRepoDeps == 0 {
		t.Errorf("cross_repo_flow = %+v, want two repositories and the edge", flow)
	}
	if len(flow.TopHandoffBlockers) == 0 {
		t.Fatal("no handoff blocker to check")
	}
	for _, blocker := range flow.TopHandoffBlockers {
		if blocker.Claim == nil {
			t.Errorf("handoff blocker %s has no claimable", blocker.IssueID)
		}
	}
}

// Under SOURCE_DATE_EPOCH each metric's measured time is zeroed, as bv's
// stabilizeRobotMetricStatusForPinnedClock does: the agent brief writes the
// status into insights.json, and a timing is not reproducible.
func TestInsightsStatusTimingsAreZeroUnderAPinnedClock(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	got := call[struct {
		Status map[string]struct {
			Elapsed json.RawMessage `json:"ms"`
		} `json:"status"`
	}](t, s, "insights", nil)
	if len(got.Status) == 0 {
		t.Fatal("no status")
	}
	for metric, status := range got.Status {
		if status.Elapsed != nil && string(status.Elapsed) != "0" {
			t.Errorf("%s took %s ms under a pinned clock, want no timing", metric, status.Elapsed)
		}
	}
}
