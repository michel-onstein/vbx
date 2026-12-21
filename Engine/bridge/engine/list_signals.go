package engine

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// listSignalsPayload is each bead's operational risk and ETA, the two figures
// bv v0.29/v0.30's list draws as badges and sorts by (`Risk ↓`, `ETA ↑`).
//
// A bead is absent from a map when bv would draw no badge for it: a bead bv
// leaves out of graph sorts, a risk of zero, or no ETA. Absent is not zero,
// and the app shows a dash for it.
type listSignalsPayload struct {
	Risk    map[string]float64 `json:"risk"`
	ETADays map[string]float64 `json:"eta_days"`
}

// listSignals is bv's activeScopeRiskMap and buildSortDerivedMaps over the
// session's analysis set: risk from ComputeRiskSignalsWithReadiness with the
// analyzer's readiness, ETA from one ETAContext estimated for a single agent.
//
// It waits for Phase 2 first, because the ETA's complexity reads the critical
// path score, which Phase 2 computes; read earlier, every ETA would be
// estimated at depth zero and then move.
func (s *Session) listSignals() ([]byte, error) {
	s.waitForCurrentPhase2()
	issues, an, stats := s.snapshot()
	if an == nil || stats == nil {
		return nil, fmt.Errorf("session has no analyzer")
	}
	release := s.pinClock(an)
	readiness := an.Readiness()
	release()
	return json.Marshal(computeListSignals(issues, stats, readiness, robotNow().UTC()))
}

// computeListSignals is the computation behind listSignals, separated so a
// test can hold it to bv's own functions without a session.
func computeListSignals(
	issues []model.Issue, stats *analysis.GraphStats, readiness *model.ReadinessIndex, now time.Time,
) listSignalsPayload {
	byID := make(map[string]model.Issue, len(issues))
	for _, issue := range issues {
		byID[issue.ID] = issue
	}
	weights := analysis.DefaultRiskWeights()
	eta := analysis.NewETAContext(issues, stats, now)
	payload := listSignalsPayload{
		Risk:    make(map[string]float64),
		ETADays: make(map[string]float64),
	}
	for _, issue := range issues {
		if listSortIneligible(issue) {
			continue
		}
		issue := issue
		risk := analysis.ComputeRiskSignalsWithReadiness(&issue, stats, byID, readiness, now, weights)
		if risk.CompositeRisk > 0 {
			payload.Risk[issue.ID] = risk.CompositeRisk
		}
		est := eta.EstimateForIssue(issue, 1)
		if est.EstimatedDays > 0 && !est.ETADate.IsZero() {
			payload.ETADays[issue.ID] = est.EstimatedDays
		}
	}
	return payload
}

// listSortIneligible is bv's isGraphSortIneligible (pkg/ui): closed-like,
// template, pinned or ephemeral beads carry no risk or ETA in its list.
func listSortIneligible(issue model.Issue) bool {
	return issue.Status == model.StatusClosed || issue.Status.IsTombstone() ||
		issue.IsTemplate || issue.Pinned || issue.Status == model.StatusPinned || issue.Ephemeral
}
