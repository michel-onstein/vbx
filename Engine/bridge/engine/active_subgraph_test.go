package engine

import (
	"encoding/json"
	"strings"
	"testing"
)

// bv v0.27.0 reports capacity with Graham's bounds: the critical path is the
// longest weighted chain, the velocity and the bounds are carried, and the
// estimate is clamped to them. The lists are always present, empty or not.
func TestCapacityCarriesGrahamBounds(t *testing.T) {
	setClock(t, readinessClock)
	s := openFixture(t)
	out, err := s.Call("capacity", nil)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal(out, &payload); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{
		"critical_path_minutes", "velocity_minutes_per_day", "graham_min_days", "graham_max_days",
		"critical_path", "actionable",
	} {
		if _, ok := payload[key]; !ok {
			t.Errorf("capacity lacks %s", key)
		}
	}
	days, min, max := payload["estimated_days"].(float64), payload["graham_min_days"].(float64), payload["graham_max_days"].(float64)
	if days < min || days > max {
		t.Errorf("estimated_days %v is outside Graham's bounds [%v, %v]", days, min, max)
	}
	if serial := payload["serial_minutes"].(float64); serial != payload["critical_path_minutes"].(float64) {
		t.Errorf("serial_minutes %v differs from critical_path_minutes %v", serial, payload["critical_path_minutes"])
	}
}

// bv v0.27.0 forecasts `all` in ETA order and honours --robot-max-results.
func TestForecastAllIsOrderedByETAAndCapped(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	all := call[forecastShape](t, s, "forecast", map[string]any{"target": "all"})
	for i := 1; i < len(all.Forecasts); i++ {
		prev, next := all.Forecasts[i-1], all.Forecasts[i]
		if prev.ETADate > next.ETADate {
			t.Errorf("%s (%s) precedes %s (%s)", prev.IssueID, prev.ETADate, next.IssueID, next.ETADate)
		}
	}
	capped := call[forecastShape](t, s, "forecast", map[string]any{"target": "all", "max_results": 3})
	if capped.ForecastCount != 3 || forecastIDs(capped) != strings.Join(strings.Split(forecastIDs(all), ",")[:3], ",") {
		t.Errorf("max_results 3 gave %s", forecastIDs(capped))
	}
	// --forecast-label ignores case, as --capacity-label does.
	lower := call[forecastShape](t, s, "forecast", map[string]any{"target": "all", "forecast_label": "ui"})
	upper := call[forecastShape](t, s, "forecast", map[string]any{"target": "all", "forecast_label": " UI "})
	if forecastIDs(lower) != forecastIDs(upper) || lower.ForecastCount == 0 {
		t.Errorf("label match is case-sensitive: %q vs %q", forecastIDs(lower), forecastIDs(upper))
	}
}

// Insights' betweenness, core numbers and articulation points are the active
// subgraph's since bv v0.27.0: no closed bead appears in them.
func TestInsightsMetricsAreTheActiveSubgraphs(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	var payload struct {
		FullStats struct {
			Betweenness  map[string]float64 `json:"betweenness"`
			CoreNumber   map[string]int     `json:"core_number"`
			Articulation []string           `json:"articulation_points"`
		} `json:"full_stats"`
	}
	out, err := s.Call("insights", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out, &payload); err != nil {
		t.Fatal(err)
	}
	closed := map[string]bool{}
	issues, _, _ := s.snapshot()
	for _, issue := range issues {
		if issue.Status.IsClosed() {
			closed[issue.ID] = true
		}
	}
	if len(closed) == 0 {
		t.Skip("fixture has no closed bead")
	}
	for id := range payload.FullStats.Betweenness {
		if closed[id] {
			t.Errorf("betweenness names closed bead %s", id)
		}
	}
	for id := range payload.FullStats.CoreNumber {
		if closed[id] {
			t.Errorf("core_number names closed bead %s", id)
		}
	}
	for _, id := range payload.FullStats.Articulation {
		if closed[id] {
			t.Errorf("articulation_points names closed bead %s", id)
		}
	}
}

// bv v0.27.0 analyses a report's context when it shows a graph, so every
// exported node carries its PageRank.
func TestReportGraphNodesCarryPageRank(t *testing.T) {
	setClock(t, readinessClock)
	s, _ := openReportFixture(t)
	out, err := s.Call("export_report", []byte(`{"format":"json","include_graph":true}`))
	if err != nil {
		t.Fatal(err)
	}
	var report reportShape
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatal(err)
	}
	var body struct {
		Graph struct {
			Adjacency struct {
				Nodes []map[string]any `json:"nodes"`
			} `json:"adjacency"`
		} `json:"graph"`
	}
	if err := json.Unmarshal([]byte(report.Content), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Graph.Adjacency.Nodes) == 0 {
		t.Fatal("report has no graph nodes")
	}
	for _, node := range body.Graph.Adjacency.Nodes {
		if _, ok := node["pagerank"]; !ok {
			t.Errorf("node %v has no pagerank", node["id"])
		}
	}
}
