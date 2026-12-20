package engine

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// The bv v0.29.0 surfaces vbx-6e7q ported: label health's co-occurrence and
// subgraph keystones, batch what-if and the dependency check. The parity
// check compares each with bv; these pin the behaviour without a bv binary.

type labelHealthExtrasPayload struct {
	Labels               []struct{ Label string }  `json:"labels"`
	Cooccurrence         map[string]map[string]int `json:"cooccurrence"`
	SubgraphPageRank     *json.RawMessage          `json:"subgraph_pagerank"`
	SubgraphCriticalPath *json.RawMessage          `json:"subgraph_critical_path"`
}

func TestLabelHealthCarriesCooccurrence(t *testing.T) {
	s := openDemo(t)

	whole := call[labelHealthExtrasPayload](t, s, "label_health", nil)
	if len(whole.Cooccurrence) == 0 {
		t.Fatal("no cooccurrence over the demo, whose beads carry several labels each")
	}
	for label, peers := range whole.Cooccurrence {
		if _, self := peers[label]; self {
			t.Errorf("cooccurrence[%s] counts the label with itself", label)
		}
	}
	if whole.SubgraphPageRank != nil || whole.SubgraphCriticalPath != nil {
		t.Error("subgraph keystones without --label")
	}

	scoped := call[labelHealthExtrasPayload](t, s, "label_health", map[string]any{"label": "engine"})
	if len(scoped.Cooccurrence) != 1 || scoped.Cooccurrence["engine"] == nil {
		t.Errorf("--label engine: cooccurrence = %v, want the engine row alone", scoped.Cooccurrence)
	}
	if scoped.SubgraphPageRank == nil || scoped.SubgraphCriticalPath == nil {
		t.Error("--label engine: no subgraph_pagerank or subgraph_critical_path")
	}

	// --robot-max-results keeps the co-occurrence rows of the labels it kept.
	capped := call[labelHealthExtrasPayload](t, s, "label_health", map[string]any{"max_results": 1})
	if len(capped.Labels) != 1 {
		t.Fatalf("max_results 1: %d labels", len(capped.Labels))
	}
	for label := range capped.Cooccurrence {
		if label != capped.Labels[0].Label {
			t.Errorf("max_results 1: cooccurrence row %s for a label that was cut", label)
		}
	}
}

type whatIfBatchPayload struct {
	IssueIDs    []string `json:"issue_ids"`
	ActiveCount int      `json:"active_count"`
	Issues      []struct {
		IssueID string `json:"issue_id"`
	} `json:"issues"`
	Delta struct {
		DirectUnblocks    int      `json:"direct_unblocks"`
		UnblockedIssueIDs []string `json:"unblocked_issue_ids"`
	} `json:"delta"`
}

func TestWhatIfSingleAndBatch(t *testing.T) {
	s := openFixture(t)

	// Closing c unblocks b and e (the fixture's shared blocker).
	single := call[struct {
		IssueID string `json:"issue_id"`
		Delta   struct {
			UnblockedIssueIDs []string `json:"unblocked_issue_ids"`
		} `json:"delta"`
	}](t, s, "what_if", map[string]any{"ids": "c"})
	if single.IssueID != "c" || !slices.Equal(single.Delta.UnblockedIssueIDs, []string{"b", "e"}) {
		t.Errorf("what_if c = %+v, want b and e unblocked", single)
	}

	// A repeated id counts once, and several ids answer the batch result.
	batch := call[whatIfBatchPayload](t, s, "what_if", map[string]any{"ids": "c, d,c"})
	if !slices.Equal(batch.IssueIDs, []string{"c", "d"}) || batch.ActiveCount != 2 || len(batch.Issues) != 2 {
		t.Errorf("what_if c,d = %+v", batch)
	}

	for ids, want := range map[string]string{
		"zz":   "Issue not found: zz",
		"c,zz": "Issue(s) not found: zz",
		" , ":  "Error handling --robot-whatif: --robot-whatif requires an issue ID",
	} {
		raw, _ := json.Marshal(map[string]any{"ids": ids})
		if _, err := s.Call("what_if", raw); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("what_if %q: error %v, want %q", ids, err, want)
		}
	}
}

type checkDepPayloadView struct {
	AllSafe      bool `json:"all_safe"`
	CheckedCount int  `json:"checked_count"`
	CycleCount   int  `json:"cycle_count"`
	Results      []struct {
		FromID         string   `json:"from_id"`
		ToID           string   `json:"to_id"`
		Operation      string   `json:"operation"`
		CanAdd         bool     `json:"can_add"`
		CanRemove      *bool    `json:"can_remove"`
		AlreadyExists  bool     `json:"already_exists"`
		WouldCycle     bool     `json:"would_cycle"`
		NewlyUnblocked []string `json:"newly_unblocked"`
		MissingIDs     []string `json:"missing_ids"`
	} `json:"results"`
}

func TestCheckDepAccumulatesSafeEdges(t *testing.T) {
	s := openFixture(t)

	// c:d is safe on its own; with it applied, d:a closes a→b→c→d→a — the
	// compound cycle bv finds by evaluating each edge after the ones before.
	got := call[checkDepPayloadView](t, s, "check_dep", map[string]any{"edges": "c:d,d:a"})
	if got.AllSafe || got.CheckedCount != 2 || got.CycleCount != 1 {
		t.Fatalf("check_dep c:d,d:a = %+v", got)
	}
	if !got.Results[0].CanAdd || got.Results[1].CanAdd || !got.Results[1].WouldCycle {
		t.Errorf("c:d should be safe and d:a a cycle: %+v", got.Results)
	}

	got = call[checkDepPayloadView](t, s, "check_dep", map[string]any{"edges": "a:b,c:c,a:zz"})
	if !got.Results[0].AlreadyExists || !got.Results[0].CanAdd {
		t.Errorf("a:b exists: %+v", got.Results[0])
	}
	if !got.Results[1].WouldCycle {
		t.Errorf("c:c is a self-cycle: %+v", got.Results[1])
	}
	if !slices.Equal(got.Results[2].MissingIDs, []string{"zz"}) {
		t.Errorf("a:zz names zz missing: %+v", got.Results[2])
	}

	// Removing a's only blocker unblocks a; a second removal of the same
	// edge finds it gone.
	got = call[checkDepPayloadView](t, s, "check_dep", map[string]any{"edges": "Remove:a:b,remove:a:b"})
	first, second := got.Results[0], got.Results[1]
	if first.Operation != "remove" || first.CanRemove == nil || !*first.CanRemove ||
		!slices.Equal(first.NewlyUnblocked, []string{"a"}) {
		t.Errorf("remove:a:b = %+v", first)
	}
	if second.CanRemove == nil || *second.CanRemove || got.AllSafe {
		t.Errorf("second remove:a:b should find no edge: %+v", second)
	}

	for edges, want := range map[string]string{
		"":     "Error handling --robot-check-dep: --robot-check-dep requires one or more",
		"a":    `Error handling --robot-check-dep: invalid --robot-check-dep edge "a"`,
		"a:,b": `Error handling --robot-check-dep: invalid --robot-check-dep edge "a:"`,
	} {
		raw, _ := json.Marshal(map[string]any{"edges": edges})
		if _, err := s.Call("check_dep", raw); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("check_dep %q: error %v, want %q", edges, err, want)
		}
	}
}
