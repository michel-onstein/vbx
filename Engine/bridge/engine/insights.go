package engine

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	gojson "github.com/goccy/go-json"
)

// insightsRequest is --robot-insights' request.
type insightsRequest struct {
	// Limit is bv's BV_INSIGHTS_MAP_LIMIT: how many entries each full_stats
	// map keeps. Zero is bv's default of 200.
	Limit int `json:"limit"`
	// IncludeInactive is bv's --robot-include-inactive: closed beads stay
	// eligible for the insight lists.
	IncludeInactive bool `json:"include_inactive"`
	// MaxResults is bv's --robot-max-results: it cuts the insight lists, the
	// what-ifs and the risk watchlist, never the full_stats maps.
	MaxResults int `json:"max_results"`
	// NotReadyLabels is bv's opt-in not-ready label-class.
	NotReadyLabels string `json:"not_ready_labels"`
	// ForceFullAnalysis is bv's --force-full-analysis.
	ForceFullAnalysis bool `json:"force_full_analysis"`
	scopeRequest
}

// insightsFullStats is bv's full_stats, in bv's field order: the metric maps
// themselves, cut to the map limit.
type insightsFullStats struct {
	PageRank          map[string]float64 `json:"pagerank"`
	Betweenness       map[string]float64 `json:"betweenness"`
	Eigenvector       map[string]float64 `json:"eigenvector"`
	Hubs              map[string]float64 `json:"hubs"`
	Authorities       map[string]float64 `json:"authorities"`
	CriticalPathScore map[string]float64 `json:"critical_path_score"`
	CoreNumber        map[string]int     `json:"core_number"`
	Slack             map[string]float64 `json:"slack"`
	Articulation      []string           `json:"articulation_points"`
	RiskScore         map[string]float64 `json:"risk_score,omitempty"`
}

// insightsRiskItem is one entry of insights' high_risk: the bead, its
// readiness and actions (bv v0.30.0), and the signals behind its risk.
type insightsRiskItem struct {
	IssueID   string              `json:"issue_id"`
	Title     string              `json:"title"`
	Status    string              `json:"status"`
	Claimable bool                `json:"claimable"`
	NotReady  bool                `json:"not_ready,omitempty"`
	Actions   *model.IssueActions `json:"actions,omitempty"`
	analysis.RiskSignals
}

// insightsPayload is bv v0.30.0's --robot-insights output without its
// envelope, which s.envelope puts in front: the fields in bv's order, with
// Insights' own PascalCase fields inlined at the top level.
type insightsPayload struct {
	AnalysisConfig analysis.AnalysisConfig `json:"analysis_config"`
	Status         analysis.MetricStatus   `json:"status"`
	LabelScope     string                  `json:"label_scope,omitempty"`
	LabelContext   *analysis.LabelHealth   `json:"label_context,omitempty"`
	analysis.Insights
	FullStats        insightsFullStats          `json:"full_stats"`
	TopWhatIfs       []analysis.WhatIfEntry     `json:"top_what_ifs,omitempty"`
	HighRisk         []insightsRiskItem         `json:"high_risk,omitempty"`
	CrossRepoFlow    *analysis.CrossRepoFlow    `json:"cross_repo_flow,omitempty"`
	AdvancedInsights *analysis.AdvancedInsights `json:"advanced_insights,omitempty"`
	UsageHints       []string                   `json:"usage_hints"`
}

// insightsUsageHints are bv v0.30.0's, word for word: they name bv's own
// fields, which vbx carries under the same names.
var insightsUsageHints = []string{
	"jq '.Bottlenecks[:5] | map(.ID)' - Top 5 bottleneck IDs",
	"jq '.Keystones[:3]' - Top 3 critical path scores",
	"jq '.top_what_ifs[] | select(.delta.direct_unblocks > 2)' - High-impact items",
	"jq '.high_risk[:5] | map({issue_id, composite_risk, explanation})' - Top operational risk issues",
	"jq '.full_stats.pagerank | to_entries | sort_by(-.value)[:5]' - Top PageRank",
	"jq '.full_stats.core_number | to_entries | sort_by(-.value)[:5]' - Strongly embedded nodes (k-core)",
	"jq '.full_stats.articulation_points' - Structural cut points",
	"jq '.Slack[:5]' - Nodes with slack (good parallel work candidates)",
	"jq '.Cycles | length' - Count of detected cycles",
	"jq '.advanced_insights.cycle_break' - Cycle break suggestions (bv-181)",
	"BV_INSIGHTS_MAP_LIMIT=50 bv --robot-insights - Reduce map sizes",
}

// insights reports the deep graph metrics: bv v0.30.0's
// buildRobotInsightsPayload (cmd/bv/robot_registry.go).
func (s *Session) insights(req []byte) ([]byte, error) {
	var r insightsRequest
	if err := decodeInto(req, &r); err != nil {
		return nil, err
	}
	payload, v, err := s.insightsPayload(r)
	if err != nil {
		return nil, err
	}
	return s.insightsEnvelope(payload, v)
}

// insightsEnvelope encodes the payload as bv does, with goccy/go-json, and
// puts the envelope in front. The encoder matters to the bytes: a tiny
// PageRank is 1e-09 from goccy and 1e-9 from encoding/json, and the agent
// brief's insights.json is compared with bv's byte for byte.
func (s *Session) insightsEnvelope(payload insightsPayload, v robotView) ([]byte, error) {
	raw, err := gojson.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return s.envelope(json.RawMessage(raw), v.dataHash, v.scope, envelopeFull)
}

// insightsPayload builds the payload and returns the view it was read from,
// whose hash and scope the envelope carries.
func (s *Session) insightsPayload(r insightsRequest) (insightsPayload, robotView, error) {
	mapLimit := r.Limit
	if mapLimit <= 0 {
		mapLimit = 200
	}

	// Under a scope the metrics are the scoped set's, analysed afresh.
	v, err := s.view(r.scopeRequest)
	if err != nil {
		return insightsPayload{}, v, err
	}
	// bv v0.27.0 analyses the graph the scope selected from (GraphIssues,
	// GraphAnalyzer), and under a recipe reports only the recipe's picks.
	g, err := s.graphScopeFor(r.scopeRequest)
	if err != nil {
		return insightsPayload{}, v, err
	}
	analyzer, stats := v.analyzer, v.stats
	labels := notReadyLabels(r.NotReadyLabels)
	switch {
	case len(labels) > 0 || r.ForceFullAnalysis:
		// bv's handler swaps the readiness for one with the label-class
		// before it builds the analyzer, and --force-full-analysis analyses
		// with the full configuration: either way, a fresh analysis.
		analyzer = g.analyzer(s.readinessWithLabels(r.NotReadyLabels))
		if r.ForceFullAnalysis {
			full := analysis.FullAnalysisConfig()
			analyzer.SetConfig(&full)
		}
		st := analyzer.Analyze()
		stats = &st
	case v.scoped():
		analyzer, stats = s.analyseGraph(g)
	}
	if analyzer == nil || stats == nil {
		return insightsPayload{}, v, fmt.Errorf("session has no analysis")
	}
	stats.WaitForPhase2()
	// What reads the session takes its locks before the clock is pinned.
	labelContext := s.labelContext(v)
	historical, claimsProven := v.asOf != nil, s.claimsProven()
	fallbackReadiness := s.readinessWithLabels(r.NotReadyLabels)
	defer s.pinClock(analyzer)()
	now := robotNow()

	insightLimit := 50
	if r.MaxResults > 0 {
		insightLimit = r.MaxResults
	}
	insights := analyzer.GenerateScopedInsights(stats, insightLimit, r.IncludeInactive)
	if velocity := analysis.ComputeProjectVelocity(g.velocityOrIssues(), now, 8); velocity != nil {
		snapshot := &analysis.VelocitySnapshot{
			Closed7:   velocity.ClosedLast7Days,
			Closed30:  velocity.ClosedLast30Days,
			AvgDays:   velocity.AvgDaysToClose,
			Estimated: velocity.Estimated,
		}
		if len(velocity.Weekly) > 0 {
			snapshot.Weekly = make([]int, len(velocity.Weekly))
			for i := range velocity.Weekly {
				snapshot.Weekly[i] = velocity.Weekly[i].Closed
			}
		}
		insights.Velocity = snapshot
	}
	// Under any scope Insights' Stats describe the candidates: their degrees,
	// their order, and the totals of the scoped graph.
	if g.candidates != nil && insights.Stats != nil {
		nodes, edges, density := scopedGraphTotals(g.issues, stats, g.candidates)
		insights.Stats = &analysis.GraphStats{
			OutDegree:        candidateInts(insights.Stats.OutDegree, g.candidates),
			InDegree:         candidateInts(insights.Stats.InDegree, g.candidates),
			TopologicalOrder: candidateIDs(insights.Stats.TopologicalOrder, g.candidates),
			Density:          density,
			NodeCount:        nodes,
			EdgeCount:        edges,
			Config:           insights.Stats.EffectiveConfig(),
		}
	}

	// The full_stats maps are cut to a recipe's picks; a label or a root
	// reports its whole graph.
	floats := func(m map[string]float64) map[string]float64 {
		if !g.recipe || g.candidates == nil {
			return m
		}
		return candidateFloats(m, g.candidates)
	}
	ints := func(m map[string]int) map[string]int {
		if !g.recipe || g.candidates == nil {
			return m
		}
		return candidateInts(m, g.candidates)
	}
	ids := func(in []string) []string {
		if !g.recipe || g.candidates == nil {
			return in
		}
		return candidateIDs(in, g.candidates)
	}

	// --robot-include-inactive reports these five over the whole graph, the
	// closed beads that only connect the open work included. Otherwise they
	// are the active subgraph's (bv v0.27.0, and v0.28.0 for critical path
	// and slack).
	betweenness, coreNumber := stats.ActiveBetweenness(), stats.ActiveCoreNumber()
	articulation := stats.ActiveArticulationPoints()
	criticalPath, slack := stats.ActiveCriticalPathScore(), stats.ActiveSlack()
	if r.IncludeInactive {
		betweenness, coreNumber = stats.Betweenness(), stats.CoreNumber()
		articulation = stats.ArticulationPoints()
		criticalPath, slack = stats.CriticalPathScore(), stats.Slack()
	}

	byID := make(map[string]model.Issue, len(g.issues))
	for _, issue := range g.issues {
		byID[issue.ID] = issue
	}
	readiness := analyzer.Readiness()
	if readiness == nil {
		readiness = fallbackReadiness
	}
	annotate := func(issue model.Issue) (bool, bool, *model.IssueActions) {
		return annotateReadiness(issue, readiness, now, historical, claimsProven)
	}

	riskLimit := 10
	if r.MaxResults > 0 && r.MaxResults < riskLimit {
		riskLimit = r.MaxResults
	}
	riskScore, highRisk := insightsRisk(g, byID, stats, readiness, now, riskLimit, annotate)

	whatIfLimit := 10
	if r.MaxResults > 0 && r.MaxResults < whatIfLimit {
		whatIfLimit = r.MaxResults
	}
	whatIfs := analyzer.TopWhatIfDeltasFromStats(stats, whatIfLimit)
	for i := range whatIfs {
		if issue, ok := byID[whatIfs[i].IssueID]; ok {
			whatIfs[i].Claimable, whatIfs[i].NotReady, whatIfs[i].Actions = annotate(issue)
		}
	}
	crossRepo := analysis.ComputeCrossRepoFlow(g.issues, g.candidates)
	if crossRepo != nil {
		for i := range crossRepo.TopHandoffBlockers {
			blocker := &crossRepo.TopHandoffBlockers[i]
			if issue, ok := byID[blocker.IssueID]; ok {
				blocker.Claimable, blocker.NotReady, blocker.Actions = annotate(issue)
			}
		}
	}

	payload := insightsPayload{
		AnalysisConfig: stats.EffectiveConfig(),
		Status:         pinnedMetricStatus(stats.Status()),
		LabelScope:     v.scope.label,
		LabelContext:   labelContext,
		Insights:       insights,
		FullStats: insightsFullStats{
			PageRank:          limitFloatMap(floats(stats.PageRank()), mapLimit),
			Betweenness:       limitFloatMap(floats(betweenness), mapLimit),
			Eigenvector:       limitFloatMap(floats(stats.Eigenvector()), mapLimit),
			Hubs:              limitFloatMap(floats(stats.Hubs()), mapLimit),
			Authorities:       limitFloatMap(floats(stats.Authorities()), mapLimit),
			CriticalPathScore: limitFloatMap(floats(criticalPath), mapLimit),
			CoreNumber:        limitIntMap(ints(coreNumber), mapLimit),
			Slack:             limitFloatMap(floats(slack), mapLimit),
			Articulation:      limitSlice(ids(articulation), mapLimit),
			RiskScore:         limitFloatMap(riskScore, mapLimit),
		},
		TopWhatIfs:       whatIfs,
		HighRisk:         highRisk,
		CrossRepoFlow:    crossRepo,
		AdvancedInsights: analyzer.GenerateAdvancedInsightsFromStats(stats, analysis.DefaultAdvancedInsightsConfig()),
		UsageHints:       insightsUsageHints,
	}
	if adv := payload.AdvancedInsights; adv != nil {
		if adv.ParallelGain != nil {
			if _, pinned := sourceDateEpoch(); pinned {
				// Measured wall time is not reproducible.
				adv.ParallelGain.Status.DurationMs = 0
			}
		}
		gateCycleBreakActions(adv.CycleBreak, historical, claimsProven)
	}
	return payload, v, nil
}

// labelContext is bv's RobotContext.LabelContext: under --label, that
// label's health over the whole (repo-filtered) source, with the source's
// readiness and the scope's candidates — nil when the label has none, or
// when no label scopes the view.
func (s *Session) labelContext(v robotView) *analysis.LabelHealth {
	if v.scope.label == "" {
		return nil
	}
	all := analysis.ComputeAllLabelHealthWithScope(
		s.labelAnalysisIssues(v), analysis.DefaultLabelHealthConfig(), robotNow(), nil,
		s.readinessIndex(), v.scopeCandidates())
	for i := range all.Labels {
		if all.Labels[i].Label == v.scope.label {
			return &all.Labels[i]
		}
	}
	return nil
}

// pinnedMetricStatus is bv's stabilizeRobotMetricStatusForPinnedClock: under
// SOURCE_DATE_EPOCH each metric's measured time is zeroed, because it is not
// reproducible.
func pinnedMetricStatus(status analysis.MetricStatus) analysis.MetricStatus {
	if _, pinned := sourceDateEpoch(); !pinned {
		return status
	}
	status.PageRank.Elapsed = 0
	status.Betweenness.Elapsed = 0
	status.Eigenvector.Elapsed = 0
	status.HITS.Elapsed = 0
	status.Critical.Elapsed = 0
	status.Cycles.Elapsed = 0
	status.KCore.Elapsed = 0
	status.Articulation.Elapsed = 0
	status.Slack.Elapsed = 0
	return status
}

// gateCycleBreakActions is bv v0.30.0's function of the same name: a cycle
// cut keeps its command only in the present with proven claim authority;
// otherwise the command goes and the reason takes its place.
func gateCycleBreakActions(cb *analysis.CycleBreakResult, historical, claimsProven bool) {
	if cb == nil || len(cb.Suggestions) == 0 {
		return
	}
	if !historical && claimsProven {
		return
	}
	reason := "source authority is incomplete or stale"
	if historical {
		reason = "historical snapshot is read-only"
	}
	for i := range cb.Suggestions {
		cb.Suggestions[i].Action = nil
		cb.Suggestions[i].ActionCommand = ""
		cb.Suggestions[i].ActionUnavailableReason = reason
	}
}

// insightsRisk is bv v0.30.0's operational risk for --robot-insights: the
// composite risk of every open, active candidate of the scope's graph, and
// the riskiest — limit of them — with their readiness and signals. Risk is
// computed over the whole graph, with its readiness, and only reported for
// the candidates.
func insightsRisk(
	g graphScope, byID map[string]model.Issue, stats *analysis.GraphStats,
	readiness *model.ReadinessIndex, now time.Time, limit int,
	annotate func(model.Issue) (bool, bool, *model.IssueActions),
) (map[string]float64, []insightsRiskItem) {
	raw := analysis.ComputeAllRiskSignalsWithReadiness(byID, stats, readiness, now)
	scores := make(map[string]float64, len(raw))
	high := make([]insightsRiskItem, 0, len(raw))
	for _, issue := range g.issues {
		if g.candidates != nil && !g.candidates[issue.ID] {
			continue
		}
		if issue.Status.IsClosed() || issue.Status.IsTombstone() || issue.IsTemplate ||
			issue.Pinned || issue.Status == model.StatusPinned || issue.Ephemeral {
			continue
		}
		signals, ok := raw[issue.ID]
		if !ok {
			continue
		}
		scores[issue.ID] = signals.CompositeRisk
		if signals.CompositeRisk > 0 {
			claimable, notReady, actions := annotate(issue)
			high = append(high, insightsRiskItem{
				IssueID: issue.ID, Title: issue.Title, Status: string(issue.Status),
				Claimable: claimable, NotReady: notReady, Actions: actions,
				RiskSignals: signals,
			})
		}
	}
	sort.Slice(high, func(i, j int) bool {
		if high[i].CompositeRisk != high[j].CompositeRisk {
			return high[i].CompositeRisk > high[j].CompositeRisk
		}
		return high[i].IssueID < high[j].IssueID
	})
	if len(high) > limit {
		high = high[:limit]
	}
	return scores, high
}

// candidateFloats keeps the entries of m the candidates name.
func candidateFloats(m map[string]float64, candidates map[string]bool) map[string]float64 {
	kept := make(map[string]float64, len(candidates))
	for id, value := range m {
		if candidates[id] {
			kept[id] = value
		}
	}
	return kept
}

// candidateInts keeps the entries of m the candidates name.
func candidateInts(m map[string]int, candidates map[string]bool) map[string]int {
	kept := make(map[string]int, len(candidates))
	for id, value := range m {
		if candidates[id] {
			kept[id] = value
		}
	}
	return kept
}

// candidateIDs keeps the ids the candidates name, in order.
func candidateIDs(in []string, candidates map[string]bool) []string {
	kept := make([]string, 0, len(in))
	for _, id := range in {
		if candidates[id] {
			kept = append(kept, id)
		}
	}
	return kept
}
