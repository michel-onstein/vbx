package engine

import (
	"testing"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// list_signals is bv v0.29/v0.30's list risk and ETA (vbx-v71u.5): every
// figure is bv's own function's answer, a bead bv sorts out of graph orders
// has neither, and a bead without a figure is absent rather than zero.
func TestListSignalsAreBVsRiskAndETA(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1782000000") // 2026-06-21, after the demo's closures
	s := openDemoFull(t)
	got := call[listSignalsPayload](t, s, "list_signals", nil)

	issues, an, stats := s.snapshot()
	now := robotNow().UTC()
	an.SetNow(now)
	readiness := an.Readiness()
	byID := make(map[string]model.Issue, len(issues))
	for _, issue := range issues {
		byID[issue.ID] = issue
	}
	eta := analysis.NewETAContext(issues, stats, now)

	if len(got.Risk) == 0 || len(got.ETADays) == 0 {
		t.Fatalf("no figures over the demo: risk %v, eta %v", got.Risk, got.ETADays)
	}
	for _, issue := range issues {
		risk, hasRisk := got.Risk[issue.ID]
		days, hasETA := got.ETADays[issue.ID]
		if listSortIneligible(issue) {
			if hasRisk || hasETA {
				t.Errorf("%s (%s) is ineligible but has risk %v / eta %v", issue.ID, issue.Status, risk, days)
			}
			continue
		}
		issue := issue
		want := analysis.ComputeRiskSignalsWithReadiness(
			&issue, stats, byID, readiness, now, analysis.DefaultRiskWeights()).CompositeRisk
		if want > 0 != hasRisk || (hasRisk && risk != want) {
			t.Errorf("%s risk = %v (present %v), bv says %v", issue.ID, risk, hasRisk, want)
		}
		est := eta.EstimateForIssue(issue, 1)
		wantETA := est.EstimatedDays > 0 && !est.ETADate.IsZero()
		if wantETA != hasETA || (hasETA && days != est.EstimatedDays) {
			t.Errorf("%s eta = %v (present %v), bv says %v", issue.ID, days, hasETA, est.EstimatedDays)
		}
	}
	for id, risk := range got.Risk {
		if risk <= 0 {
			t.Errorf("%s carries a risk of %v; absent, never zero", id, risk)
		}
	}
}

// The ineligible set is bv's isGraphSortIneligible.
func TestListSortIneligibleIsBVs(t *testing.T) {
	for _, c := range []struct {
		issue model.Issue
		want  bool
	}{
		{model.Issue{Status: model.StatusOpen}, false},
		{model.Issue{Status: model.StatusBlocked}, false},
		{model.Issue{Status: model.StatusClosed}, true},
		{model.Issue{Status: model.StatusTombstone}, true},
		{model.Issue{Status: model.StatusPinned}, true},
		{model.Issue{Status: model.StatusOpen, Pinned: true}, true},
		{model.Issue{Status: model.StatusOpen, IsTemplate: true}, true},
		{model.Issue{Status: model.StatusOpen, Ephemeral: true}, true},
	} {
		if got := listSortIneligible(c.issue); got != c.want {
			t.Errorf("%+v: ineligible = %v, want %v", c.issue, got, c.want)
		}
	}
}
