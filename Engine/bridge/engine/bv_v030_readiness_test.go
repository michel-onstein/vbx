package engine

import (
	"os"
	"path/filepath"
	"testing"
)

// What bv v0.30.0 added to --robot-search, --robot-capacity and
// --robot-forecast: each row carries its bead's readiness, and the forecast's
// summary carries the schedule's Graham bounds. Pinned to the readiness
// fixture, whose rdy-1 is a ready task blocking rdy-7 and rdy-8.

// openReadinessCopy opens the readiness fixture from a copy, because a search
// writes its index into the workspace it runs in.
func openReadinessCopy(t *testing.T) *Session {
	t.Helper()
	src := filepath.Join(readinessFixturePath(t), ".beads")
	dir := t.TempDir()
	if err := os.CopyFS(filepath.Join(dir, ".beads"), os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	return openReadiness(t, dir)
}

type capacityReadiness struct {
	ClaimableCount  int `json:"claimable_count"`
	ActionableCount int `json:"actionable_count"`
	Bottlenecks     []struct {
		ID        string `json:"id"`
		Claimable bool   `json:"claimable"`
		NotReady  bool   `json:"not_ready"`
		Actions   *struct {
			UnavailableReason string `json:"unavailable_reason"`
		} `json:"actions"`
	} `json:"bottlenecks"`
}

// Capacity counts the beads that can be claimed, and a bottleneck says whether
// it is one of them and why not.
func TestCapacityCarriesClaimability(t *testing.T) {
	s := openReadiness(t, readinessFixturePath(t))
	got := call[capacityReadiness](t, s, "capacity", nil)
	if got.ClaimableCount == 0 || got.ClaimableCount > got.ActionableCount {
		t.Errorf("claimable_count %d, want between 1 and actionable_count %d", got.ClaimableCount, got.ActionableCount)
	}
	var found bool
	for _, b := range got.Bottlenecks {
		if b.ID != "rdy-1" {
			continue
		}
		found = true
		if !b.Claimable || b.NotReady {
			t.Errorf("rdy-1: claimable=%v not_ready=%v, want claimable and ready", b.Claimable, b.NotReady)
		}
	}
	if !found {
		t.Fatalf("rdy-1 is not a bottleneck: %+v", got.Bottlenecks)
	}
}

// A not-ready label withholds the bead from the claimable count and marks its
// bottleneck row; unproven claims leave nothing claimable.
func TestCapacityClaimabilityHonoursLabelsAndAuthority(t *testing.T) {
	s := openReadiness(t, readinessFixturePath(t))
	base := call[capacityReadiness](t, s, "capacity", nil)
	marked := call[capacityReadiness](t, s, "capacity", map[string]any{"not_ready_labels": "control"})
	if marked.ClaimableCount >= base.ClaimableCount {
		t.Errorf("claimable_count %d under a not-ready label, want fewer than %d", marked.ClaimableCount, base.ClaimableCount)
	}
	for _, b := range marked.Bottlenecks {
		if b.ID == "rdy-1" && (b.Claimable || !b.NotReady) {
			t.Errorf("rdy-1 under label control: claimable=%v not_ready=%v", b.Claimable, b.NotReady)
		}
	}

	s.mu.Lock()
	s.complete = false
	s.mu.Unlock()
	unproven := call[capacityReadiness](t, s, "capacity", nil)
	if unproven.ClaimableCount != 0 {
		t.Errorf("claimable_count %d with unproven claims, want 0", unproven.ClaimableCount)
	}
	for _, b := range unproven.Bottlenecks {
		if b.Claimable {
			t.Errorf("%s is claimable with unproven claims", b.ID)
		}
	}
}

type forecastReadiness struct {
	Forecasts []struct {
		IssueID   string `json:"issue_id"`
		Status    string `json:"status"`
		Priority  *int   `json:"priority"`
		Claimable bool   `json:"claimable"`
		NotReady  bool   `json:"not_ready"`
		Actions   *struct {
			UnavailableReason string `json:"unavailable_reason"`
		} `json:"actions"`
	} `json:"forecasts"`
	Summary *struct {
		CriticalPathMinutes int      `json:"critical_path_minutes"`
		CriticalPathIDs     []string `json:"critical_path_ids"`
		ParallelizablePct   *float64 `json:"parallelizable_pct"`
		GrahamMinDays       float64  `json:"graham_min_days"`
		GrahamMaxDays       float64  `json:"graham_max_days"`
		EstimatedDays       float64  `json:"estimated_days"`
	} `json:"summary"`
}

// Each forecast names its bead's status and priority and says whether it can
// be claimed; the summary carries the Graham bounds of what was forecast.
func TestForecastCarriesReadinessAndGrahamBounds(t *testing.T) {
	s := openReadiness(t, readinessFixturePath(t))
	got := call[forecastReadiness](t, s, "forecast", map[string]any{"target": "all"})
	if len(got.Forecasts) < 2 {
		t.Fatalf("%d forecasts, want several", len(got.Forecasts))
	}
	for _, f := range got.Forecasts {
		if f.Status == "" || f.Priority == nil {
			t.Errorf("%s: status %q priority %v, want both", f.IssueID, f.Status, f.Priority)
		}
		switch f.IssueID {
		case "rdy-1":
			if !f.Claimable {
				t.Error("rdy-1, a ready unassigned task, is not claimable")
			}
		case "rdy-12", "rdy-20":
			if f.Claimable {
				t.Errorf("%s (an epic, or assigned) is claimable", f.IssueID)
			}
		}
	}
	sum := got.Summary
	if sum == nil || sum.ParallelizablePct == nil || sum.CriticalPathMinutes <= 0 || len(sum.CriticalPathIDs) == 0 {
		t.Fatalf("summary has no Graham bounds: %+v", sum)
	}
	if sum.GrahamMinDays > sum.GrahamMaxDays || sum.EstimatedDays != sum.GrahamMaxDays {
		t.Errorf("bounds min %v max %v estimated %v", sum.GrahamMinDays, sum.GrahamMaxDays, sum.EstimatedDays)
	}

	one := call[forecastReadiness](t, s, "forecast", map[string]any{"target": "rdy-1"})
	if len(one.Forecasts) != 1 || one.Forecasts[0].Priority == nil || one.Summary != nil {
		t.Errorf("a single forecast carries its bead's fields and no summary: %+v", one)
	}
}

// A not-ready label marks the forecast and withholds the claim.
func TestForecastNotReadyLabelWithholdsClaim(t *testing.T) {
	s := openReadiness(t, readinessFixturePath(t))
	got := call[forecastReadiness](t, s, "forecast", map[string]any{"target": "rdy-1", "not_ready_labels": "control"})
	f := got.Forecasts[0]
	if f.Claimable || !f.NotReady {
		t.Errorf("rdy-1 under label control: claimable=%v not_ready=%v", f.Claimable, f.NotReady)
	}
}

type searchReadiness struct {
	Results []struct {
		IssueID      string   `json:"issue_id"`
		Status       string   `json:"status"`
		Priority     int      `json:"priority"`
		IssueType    string   `json:"issue_type"`
		Labels       []string `json:"labels"`
		Assignee     string   `json:"assignee"`
		IsActionable bool     `json:"is_actionable"`
		Claimable    bool     `json:"claimable"`
		NotReady     bool     `json:"not_ready"`
		Actions      *struct {
			UnavailableReason string `json:"unavailable_reason"`
		} `json:"actions"`
	} `json:"results"`
}

func (s searchReadiness) find(t *testing.T, id string) (r struct {
	status, kind, assignee         string
	actionable, claimable, notRead bool
	hasActions                     bool
	reason                         string
	labels                         []string
}) {
	t.Helper()
	for _, x := range s.Results {
		if x.IssueID != id {
			continue
		}
		r.status, r.kind, r.assignee = x.Status, x.IssueType, x.Assignee
		r.actionable, r.claimable, r.notRead, r.labels = x.IsActionable, x.Claimable, x.NotReady, x.Labels
		if x.Actions != nil {
			r.hasActions, r.reason = true, x.Actions.UnavailableReason
		}
		return r
	}
	t.Fatalf("%s is not among the results", id)
	return r
}

// A search hit carries its bead's fields and readiness, in text and hybrid
// mode alike: a ready task is claimable, an epic and an assigned bead are not.
func TestSearchResultsCarryReadiness(t *testing.T) {
	for _, mode := range []string{"text", "hybrid"} {
		s := openReadinessCopy(t)
		got := call[searchReadiness](t, s, "search", map[string]any{"query": "rdy", "limit": 30, "mode": mode})

		task := got.find(t, "rdy-1")
		if task.status != "open" || task.kind != "task" || len(task.labels) == 0 {
			t.Errorf("%s: rdy-1 fields %+v", mode, task)
		}
		if !task.actionable || !task.claimable || !task.hasActions {
			t.Errorf("%s: rdy-1 actionable=%v claimable=%v actions=%v", mode, task.actionable, task.claimable, task.hasActions)
		}
		if epic := got.find(t, "rdy-12"); epic.claimable {
			t.Errorf("%s: the epic rdy-12 is claimable", mode)
		}
		if held := got.find(t, "rdy-20"); held.claimable || held.assignee == "" {
			t.Errorf("%s: rdy-20 claimable=%v assignee=%q", mode, held.claimable, held.assignee)
		}
		if blocked := got.find(t, "rdy-3"); blocked.claimable || blocked.actionable {
			t.Errorf("%s: the blocked rdy-3 is actionable or claimable", mode)
		}
	}
}

// A not-ready label marks the hit and withholds the claim; unproven
// claims leave nothing claimable.
func TestSearchNotReadyLabelAndAuthority(t *testing.T) {
	s := openReadinessCopy(t)
	got := call[searchReadiness](t, s, "search", map[string]any{"query": "rdy", "limit": 30, "not_ready_labels": "control"})
	held := got.find(t, "rdy-1")
	if held.claimable || !held.notRead {
		t.Errorf("rdy-1 under label control: %+v", held)
	}

	s.mu.Lock()
	s.complete = false
	s.mu.Unlock()
	for _, x := range call[searchReadiness](t, s, "search", map[string]any{"query": "rdy", "limit": 30}).Results {
		if x.Claimable {
			t.Errorf("%s is claimable with unproven claims", x.IssueID)
		}
		if x.Actions == nil || x.Actions.UnavailableReason != incompleteAuthority {
			t.Errorf("%s: actions %+v, want the incomplete-authority reason", x.IssueID, x.Actions)
		}
	}
}

// bv v0.30.0 lets --robot-not-ready-labels modify the graph export and the
// blocker chain too (vbx-987b.4.4): the labelled bead stops being claimable.
type graphClaimable struct {
	Adjacency struct {
		Nodes []struct {
			ID        string `json:"id"`
			Claimable bool   `json:"claimable"`
		} `json:"nodes"`
	} `json:"adjacency"`
}

func TestGraphNotReadyLabelWithholdsClaim(t *testing.T) {
	s := openReadiness(t, readinessFixturePath(t))
	claimable := func(labels string) bool {
		got := call[graphClaimable](t, s, "graph_export", map[string]any{"not_ready_labels": labels})
		for _, n := range got.Adjacency.Nodes {
			if n.ID == "rdy-1" {
				return n.Claimable
			}
		}
		t.Fatal("rdy-1 is not in the graph")
		return false
	}
	if !claimable("") {
		t.Fatal("rdy-1 is not claimable without a label: the test proves nothing")
	}
	if claimable("control") {
		t.Error("rdy-1 is still claimable under label control")
	}
}

func TestBlockerChainNotReadyLabelWithholdsClaim(t *testing.T) {
	s := openReadiness(t, readinessFixturePath(t))
	type chain struct {
		RootBlockers []struct {
			ID        string `json:"id"`
			Claimable bool   `json:"claimable"`
			NotReady  bool   `json:"not_ready"`
		} `json:"root_blockers"`
	}
	plain := call[chain](t, s, "blocker_chain", map[string]any{"id": "rdy-7"})
	if len(plain.RootBlockers) != 1 || !plain.RootBlockers[0].Claimable || plain.RootBlockers[0].NotReady {
		t.Fatalf("rdy-1 without a label: %+v, want claimable and ready", plain.RootBlockers)
	}
	got := call[chain](t, s, "blocker_chain", map[string]any{"id": "rdy-7", "not_ready_labels": "control"})
	if len(got.RootBlockers) != 1 || got.RootBlockers[0].Claimable || !got.RootBlockers[0].NotReady {
		t.Errorf("rdy-1 under label control: %+v, want not claimable and not ready", got.RootBlockers)
	}
}
