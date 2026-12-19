package engine

import (
	"strings"
	"testing"
)

// What bv v0.29.0 changed on the robot surfaces vbx answers, each pinned to
// the behaviour the parity check found against a v0.29.1 bv.

// planItems is the plan's items across its tracks, in order.
type planItems struct {
	Tracks []struct {
		Items []struct {
			ID        string `json:"id"`
			Claimable bool   `json:"claimable"`
			NotReady  bool   `json:"not_ready"`
			Actions   *struct {
				Claim             any    `json:"claim"`
				UnavailableReason string `json:"unavailable_reason"`
			} `json:"actions"`
		} `json:"items"`
	} `json:"tracks"`
}

func (p planItems) byID() map[string]struct {
	claimable, notReady bool
	hasActions          bool
	reason              string
} {
	out := map[string]struct {
		claimable, notReady bool
		hasActions          bool
		reason              string
	}{}
	for _, track := range p.Tracks {
		for _, item := range track.Items {
			entry := out[item.ID]
			entry.claimable, entry.notReady = item.Claimable, item.NotReady
			if item.Actions != nil {
				entry.hasActions, entry.reason = true, item.Actions.UnavailableReason
			}
			out[item.ID] = entry
		}
	}
	return out
}

// bv v0.29.0 marks each plan item claimable or not and attaches the bead's
// actions: a ready, unassigned task is claimable; an epic and an assigned
// bead are not.
func TestPlanItemsCarryClaimabilityAndActions(t *testing.T) {
	s := openReadiness(t, readinessFixturePath(t))
	items := call[planItems](t, s, "plan", nil).byID()
	if len(items) == 0 {
		t.Fatal("plan has no items")
	}
	for id, item := range items {
		if !item.hasActions {
			t.Errorf("plan item %s has no actions", id)
		}
	}
	if !items["rdy-1"].claimable {
		t.Error("rdy-1, a ready unassigned task, is not claimable")
	}
	for _, id := range []string{"rdy-12", "rdy-20"} {
		if item, ok := items[id]; ok && item.claimable {
			t.Errorf("%s (an epic, or assigned) is claimable", id)
		}
	}
}

// The not-ready label-class marks a plan item not_ready and never claimable,
// and leaves it in its track.
func TestPlanMarksNotReadyLabelledItems(t *testing.T) {
	s := openReadiness(t, readinessFixturePath(t))
	items := call[planItems](t, s, "plan", map[string]any{"not_ready_labels": "control"}).byID()
	item, ok := items["rdy-1"]
	if !ok {
		t.Fatal("rdy-1 left the plan under a not-ready label")
	}
	if !item.notReady || item.claimable {
		t.Errorf("rdy-1 under not-ready label control: not_ready=%v claimable=%v, want true, false",
			item.notReady, item.claimable)
	}
	if other := items["rdy-13"]; other.notReady {
		t.Error("rdy-13, which lacks the label, is marked not_ready")
	}
}

// While the source's claims are unproven nothing in the plan is claimable,
// and each item says why.
func TestPlanClaimsNothingWhileClaimsAreUnproven(t *testing.T) {
	s := openReadiness(t, readinessFixturePath(t))
	s.mu.Lock()
	s.complete = false
	s.mu.Unlock()
	for id, item := range call[planItems](t, s, "plan", nil).byID() {
		if item.claimable {
			t.Errorf("%s is claimable with unproven claims", id)
		}
		if item.reason != incompleteAuthority {
			t.Errorf("%s: unavailable_reason %q, want %q", id, item.reason, incompleteAuthority)
		}
	}
}

// --robot-max-results caps the plan's items across its tracks.
func TestPlanMaxResultsCapsItemsAcrossTracks(t *testing.T) {
	s := openReadiness(t, readinessFixturePath(t))
	if n := len(call[planItems](t, s, "plan", nil).byID()); n <= 2 {
		t.Fatalf("plan has %d items, too few to show a cap of 2", n)
	}
	capped := call[planItems](t, s, "plan", map[string]any{"max_results": 2})
	total := 0
	for _, track := range capped.Tracks {
		if len(track.Items) == 0 {
			t.Error("a capped plan kept an empty track")
		}
		total += len(track.Items)
	}
	if total != 2 {
		t.Errorf("plan capped at 2 has %d items", total)
	}
}

// insightsRiskPayload is the part of insights bv v0.29.0 added.
type insightsRiskPayload struct {
	FullStats struct {
		RiskScore map[string]float64 `json:"risk_score"`
	} `json:"full_stats"`
	HighRisk []struct {
		IssueID       string  `json:"issue_id"`
		CompositeRisk float64 `json:"composite_risk"`
	} `json:"high_risk"`
}

// bv v0.29.0 reports each open candidate's operational risk in insights'
// full_stats, and the riskiest in high_risk; no closed bead is scored.
func TestInsightsReportOperationalRisk(t *testing.T) {
	s := openReadiness(t, readinessFixturePath(t))
	payload := call[insightsRiskPayload](t, s, "insights", nil)
	if len(payload.FullStats.RiskScore) == 0 {
		t.Fatal("insights has no risk_score")
	}
	for _, closed := range []string{"rdy-10", "rdy-18"} {
		if _, ok := payload.FullStats.RiskScore[closed]; ok {
			t.Errorf("risk_score names %s, which is not open", closed)
		}
	}
	if len(payload.HighRisk) == 0 || len(payload.HighRisk) > 10 {
		t.Fatalf("high_risk has %d entries, want 1–10", len(payload.HighRisk))
	}
	for i := 1; i < len(payload.HighRisk); i++ {
		if payload.HighRisk[i].CompositeRisk > payload.HighRisk[i-1].CompositeRisk {
			t.Errorf("high_risk is not ordered by risk at %d", i)
		}
	}

	scoped := call[insightsRiskPayload](t, s, "insights", map[string]any{"label": "edges"})
	if len(scoped.FullStats.RiskScore) == 0 {
		t.Error("label-scoped insights has no risk_score")
	}
	edges := map[string]bool{"rdy-7": true, "rdy-8": true, "rdy-9": true, "rdy-11": true}
	for id := range scoped.FullStats.RiskScore {
		if !edges[id] {
			t.Errorf("label-scoped risk_score names %s, outside the label", id)
		}
	}
}

// bv v0.29.0 analyses every Markdown and HTML report, so the decision intel —
// what-if unblocks, operational risk — appears even without the graph, and
// an HTML report opens with it.
func TestReportsCarryDecisionIntel(t *testing.T) {
	s := openReadiness(t, readinessFixturePath(t))
	markdown := call[reportShape](t, s, "export_report", map[string]any{"include_graph": false})
	if !strings.Contains(markdown.Content, "| **What-If Unblocks** |") {
		t.Error("Markdown report without the graph has no What-If Unblocks row")
	}
	html := call[reportShape](t, s, "export_report", map[string]any{"format": "html"})
	if !strings.Contains(html.Content, `<section class="decision-intelligence">`) {
		t.Error("HTML report has no decision-intelligence section")
	}
}
