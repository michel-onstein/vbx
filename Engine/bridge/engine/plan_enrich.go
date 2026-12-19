package engine

import (
	"context"
	"math"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// Plan enrichment, as bv v0.30.0's enrichExecutionPlan
// (cmd/bv/robot_registry.go) does it; the function is unexported.
//
// The plan bv builds in pkg/analysis names the items; the command then adds,
// from a Phase-2 analysis of the same graph, a top-level `capacity` block
// (Graham's bounds for 1, 2 and 4 agents) and, per item, the ETA, the risk,
// and what finishing it saves. Every number is the analysis package's: this
// file only gathers the inputs, rounds as bv rounds and decides what is
// omitted.

// planStats is the analysis bv runs to enrich a plan: the size-based
// configuration with the metrics a plan does not read switched off, so
// the risk signals and the ETA see the stats bv sees.
func planStats(an *analysis.Analyzer, graph []model.Issue) *analysis.GraphStats {
	edges := 0
	for _, issue := range graph {
		for _, dep := range issue.Dependencies {
			if dep != nil && dep.Type.IsBlocking() {
				edges++
			}
		}
	}
	config := analysis.ConfigForSize(len(graph), edges)
	const skipReason = "not computed for --robot-plan"
	config.ComputePageRank = false
	config.PageRankSkipReason = skipReason
	config.ComputeBetweenness = false
	config.BetweennessMode = analysis.BetweennessSkip
	config.BetweennessSkipReason = skipReason
	config.ComputeHITS = false
	config.HITSSkipReason = skipReason
	config.ComputeEigenvector = false
	config.ComputeCycles = false
	config.CyclesSkipReason = skipReason
	stats := an.AnalyzeAsyncWithConfig(context.Background(), config)
	stats.WaitForPhase2()
	return stats
}

// enrichExecutionPlan adds the capacity block and each item's ETA, risk and
// unblock figures. an is the analyzer over the plan's graph, candidates
// set; velocity is the set closure velocity is measured over.
func enrichExecutionPlan(
	plan *analysis.ExecutionPlan, an *analysis.Analyzer, stats *analysis.GraphStats,
	graph, velocity []model.Issue, visible map[string]bool, now time.Time,
) {
	if plan == nil || an == nil {
		return
	}
	now = now.UTC()
	byID := make(map[string]model.Issue, len(graph))
	open := make([]model.Issue, 0, len(graph))
	for _, issue := range graph {
		byID[issue.ID] = issue
		if an.IsCandidate(issue.ID) && isPlannable(issue) {
			open = append(open, issue)
		}
	}
	plan.Capacity = planCapacity(open, velocity, stats, visible, now)

	eta := analysis.NewETAContext(velocity, stats, now)
	weights := analysis.DefaultRiskWeights()
	readiness := an.Readiness()
	for ti := range plan.Tracks {
		for ii := range plan.Tracks[ti].Items {
			item := &plan.Tracks[ti].Items[ii]
			issue, ok := byID[item.ID]
			if !ok {
				continue
			}
			est := eta.EstimateForIssue(issue, 1)
			if est.EstimatedMinutes > 0 && !est.ETADate.IsZero() {
				days := math.Round(est.EstimatedDays*100) / 100
				item.ETADays = &days
				item.ETADate = est.ETADate.UTC().Format(time.RFC3339)
				confidence := math.Round(est.Confidence*100) / 100
				item.ETAConfidence = &confidence
			}
			risk := analysis.ComputeRiskSignalsWithReadiness(&issue, stats, byID, readiness, now, weights)
			if risk.CompositeRisk > 0 {
				item.RiskScore = math.Round(risk.CompositeRisk*1000) / 1000
				item.RiskExplanation = risk.Explanation
			}
			if delta, err := an.ComputeWhatIfDeltaFromStats(item.ID, stats); err == nil && delta != nil {
				if delta.TransitiveUnblocks > 0 {
					item.TransitiveUnblocks = delta.TransitiveUnblocks
				}
				if delta.EstimatedDaysSaved > 0 {
					item.EstimatedDaysSaved = math.Round(delta.EstimatedDaysSaved*100) / 100
				}
			}
		}
	}
}

// isPlannable is bv's rule for what counts as open work in a plan's capacity:
// not closed, not a tombstone, template, pinned or ephemeral bead.
func isPlannable(issue model.Issue) bool {
	return !issue.Status.IsClosed() && !issue.Status.IsTombstone() &&
		!issue.IsTemplate && !issue.Pinned && issue.Status != model.StatusPinned && !issue.Ephemeral
}

// planCapacity is bv's buildPlanCapacity: nil when there is no open work or
// none of it has an estimate.
func planCapacity(
	open, velocity []model.Issue, stats *analysis.GraphStats, visible map[string]bool, now time.Time,
) *analysis.PlanCapacity {
	active := make([]model.Issue, 0, len(open))
	for _, issue := range open {
		if isPlannable(issue) {
			active = append(active, issue)
		}
	}
	if len(active) == 0 {
		return nil
	}
	g1 := analysis.ComputeGrahamBounds(active, velocity, stats, 1, now)
	if g1.TotalMinutes <= 0 {
		return nil
	}
	g2 := analysis.ComputeGrahamBounds(active, velocity, stats, 2, now)
	g4 := analysis.ComputeGrahamBounds(active, velocity, stats, 4, now)
	parallel := float64(max(0, g1.TotalMinutes-g1.CriticalPathMinutes)) / float64(g1.TotalMinutes) * 100.0
	var critical []string
	for _, id := range g1.CriticalPathIDs {
		if visible == nil || visible[id] {
			critical = append(critical, id)
		}
	}
	return &analysis.PlanCapacity{
		OpenCount:           len(active),
		TotalMinutes:        g1.TotalMinutes,
		CriticalPathMinutes: g1.CriticalPathMinutes,
		ParallelizablePct:   math.Round(parallel*10) / 10,
		Days1Agent:          math.Round(g1.GrahamMinDays*100) / 100,
		Days2AgentsMin:      math.Round(g2.GrahamMinDays*100) / 100,
		Days2AgentsMax:      math.Round(g2.GrahamMaxDays*100) / 100,
		Days4AgentsMin:      math.Round(g4.GrahamMinDays*100) / 100,
		Days4AgentsMax:      math.Round(g4.GrahamMaxDays*100) / 100,
		CriticalPathIDs:     critical,
	}
}
