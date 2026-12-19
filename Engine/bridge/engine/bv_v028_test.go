package engine

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// What bv v0.28.0 changed on the robot surfaces vbx answers, each pinned to
// the behaviour the parity check found against a v0.28.0 bv.

// graphNodes is the adjacency export's nodes, with actionable left a pointer
// so an omitted mark is told apart from false.
type graphNodes struct {
	Adjacency struct {
		Nodes []struct {
			ID         string `json:"id"`
			Actionable *bool  `json:"actionable"`
		} `json:"nodes"`
	} `json:"adjacency"`
}

// bv v0.28.0 marks every exported node actionable or not from the full
// source's readiness at the pinned clock — a tombstoned blocker resolves, a
// missing one does not — exactly as the ready set reads it.
func TestGraphNodesCarryTheSourcesReadiness(t *testing.T) {
	s := openReadiness(t, readinessFixturePath(t))
	out := call[graphNodes](t, s, "graph_export", map[string]any{"format": "json"})
	if len(out.Adjacency.Nodes) == 0 {
		t.Fatal("graph has no nodes")
	}
	var ready []string
	for _, node := range out.Adjacency.Nodes {
		if node.Actionable == nil {
			t.Fatalf("node %s has no actionable mark", node.ID)
		}
		if *node.Actionable {
			ready = append(ready, node.ID)
		}
	}
	if got, want := sortedIDs(ready), sortedIDs(bvReady); !slices.Equal(got, want) {
		t.Errorf("actionable nodes %v, want bv's ready set %v", got, want)
	}
}

// bv v0.28.0 leaves the actionable mark out while the source's claims are
// unproven, rather than asserting readiness it cannot stand behind.
func TestGraphNodesOmitActionableWhileClaimsAreUnproven(t *testing.T) {
	s := openReadiness(t, readinessFixturePath(t))
	s.mu.Lock()
	s.complete = false
	s.mu.Unlock()
	out := call[graphNodes](t, s, "graph_export", map[string]any{"format": "json"})
	if len(out.Adjacency.Nodes) == 0 {
		t.Fatal("graph has no nodes")
	}
	for _, node := range out.Adjacency.Nodes {
		if node.Actionable != nil {
			t.Errorf("node %s is marked actionable=%v with unproven claims", node.ID, *node.Actionable)
		}
	}
}

// Insights' critical path and slack are the active subgraph's since bv
// v0.28.0, as betweenness and core numbers became in v0.27.0: no closed bead
// appears in them.
func TestInsightsCriticalPathAndSlackAreTheActiveSubgraphs(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	var payload struct {
		FullStats struct {
			CriticalPath map[string]float64 `json:"critical_path_score"`
			Slack        map[string]float64 `json:"slack"`
		} `json:"full_stats"`
	}
	out, err := s.Call("insights", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.FullStats.CriticalPath) == 0 {
		t.Fatal("insights has no critical path scores")
	}
	closed := map[string]bool{}
	issues, _, _ := s.snapshot()
	for _, issue := range issues {
		if issue.Status.IsClosed() {
			closed[issue.ID] = true
		}
	}
	if len(closed) == 0 {
		t.Fatal("the demo fixture has no closed bead, so this proves nothing")
	}
	for id := range payload.FullStats.CriticalPath {
		if closed[id] {
			t.Errorf("critical_path_score names closed bead %s", id)
		}
	}
	for id := range payload.FullStats.Slack {
		if closed[id] {
			t.Errorf("slack names closed bead %s", id)
		}
	}
}

// bv v0.28.0 gives every bead of a Markdown report that has work left an
// "ETA Forecast" row; other formats have none.
func TestMarkdownReportCarriesETAForecasts(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	markdown := call[reportShape](t, s, "export_report", map[string]any{})
	if markdown.Format != "markdown" {
		t.Fatalf("default report is %q, want markdown", markdown.Format)
	}
	if n := strings.Count(markdown.Content, "| **ETA Forecast** | ~"); n == 0 {
		t.Error("Markdown report has no ETA Forecast row")
	}
	labelled := call[reportShape](t, s, "export_report", map[string]any{"label": "engine"})
	if !strings.Contains(labelled.Content, "| **ETA Forecast** | ~") {
		t.Error("label-scoped Markdown report has no ETA Forecast row")
	}
	asJSON := call[reportShape](t, s, "export_report", map[string]any{"format": "json"})
	if strings.Contains(asJSON.Content, "ETA Forecast") {
		t.Error("JSON report carries an ETA Forecast")
	}
}
