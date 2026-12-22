package engine

import (
	"sort"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// data/labels.json: bv v0.30.0's buildExportLabelsPayload (cmd/bv/main.go),
// the label intelligence the static viewer's Labels page draws — each
// exported label's health, attention, flow and co-occurrence, the
// cross-label flow narrowed to exported labels and beads, and the blockage
// cascades with the beads that would unblock them.
//
// The site export takes no scope, so bv's graph issues, velocity issues and
// candidate set are the session's analysis set and nil.

// exportLabelCooccurrence is bv's type of the same name.
type exportLabelCooccurrence struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

// exportLabelUnblock is bv's type of the same name.
type exportLabelUnblock struct {
	IssueID       string              `json:"issue_id"`
	IssueTitle    string              `json:"issue_title,omitempty"`
	Label         string              `json:"label"`
	UnblocksCount int                 `json:"unblocks_count"`
	CascadeDepth  int                 `json:"cascade_depth"`
	Reason        string              `json:"reason,omitempty"`
	Claimable     bool                `json:"claimable"`
	NotReady      bool                `json:"not_ready,omitempty"`
	Actions       *model.IssueActions `json:"actions,omitempty"`
}

// exportLabelIntelEntry is bv's type of the same name.
type exportLabelIntelEntry struct {
	Label             string                      `json:"label"`
	IssueCount        int                         `json:"issue_count"`
	OpenCount         int                         `json:"open_count"`
	ClosedCount       int                         `json:"closed_count"`
	BlockedCount      int                         `json:"blocked_count"`
	Health            int                         `json:"health"`
	HealthLevel       string                      `json:"health_level"`
	AttentionScore    float64                     `json:"attention_score"`
	NormalizedScore   float64                     `json:"normalized_score"`
	AttentionRank     int                         `json:"attention_rank"`
	ClosedLast7Days   int                         `json:"closed_last_7_days"`
	ClosedLast30Days  int                         `json:"closed_last_30_days"`
	TrendDirection    string                      `json:"trend_direction"`
	WeeklyClosed      []int                       `json:"weekly_closed,omitempty"`
	StaleCount        int                         `json:"stale_count"`
	IncomingDeps      int                         `json:"incoming_deps"`
	OutgoingDeps      int                         `json:"outgoing_deps"`
	IncomingLabels    []string                    `json:"incoming_labels,omitempty"`
	OutgoingLabels    []string                    `json:"outgoing_labels,omitempty"`
	CooccurringLabels []exportLabelCooccurrence   `json:"cooccurring_labels,omitempty"`
	TopCoreIssueID    string                      `json:"top_core_issue_id,omitempty"`
	CriticalPathCount int                         `json:"critical_path_count"`
	Velocity          analysis.VelocityMetrics    `json:"velocity"`
	Freshness         analysis.FreshnessMetrics   `json:"freshness"`
	Flow              analysis.FlowMetrics        `json:"flow"`
	Criticality       analysis.CriticalityMetrics `json:"criticality"`
}

// exportLabelCascade is bv's type of the same name.
type exportLabelCascade struct {
	SourceLabel     string               `json:"source_label"`
	BlockedCount    int                  `json:"blocked_count"`
	TotalImpact     int                  `json:"total_impact"`
	MaxDepth        int                  `json:"max_depth"`
	AffectedLabels  []string             `json:"affected_labels,omitempty"`
	Recommendations []exportLabelUnblock `json:"recommendations,omitempty"`
}

// exportLabelsDocument is bv's type of the same name.
type exportLabelsDocument struct {
	GeneratedAt   time.Time               `json:"generated_at"`
	TotalLabels   int                     `json:"total_labels"`
	HealthyCount  int                     `json:"healthy_count"`
	WarningCount  int                     `json:"warning_count"`
	CriticalCount int                     `json:"critical_count"`
	Labels        []exportLabelIntelEntry `json:"labels"`
	Flow          analysis.CrossLabelFlow `json:"flow"`
	Cascades      []exportLabelCascade    `json:"cascades,omitempty"`
	TopUnblocks   []exportLabelUnblock    `json:"top_unblocks,omitempty"`
}

// exportLabelsPayload is bv's buildExportLabelsPayload. exportIssues are the
// beads the site carries (the open ones under --pages-include-closed=false);
// graphIssues the whole analysis set, which the label analyses read; stats
// the graph statistics of graphIssues. Absent when no exported bead carries
// a label.
func (s *Session) exportLabelsPayload(
	ctx exportScope, exportIssues, graphIssues []model.Issue, stats *analysis.GraphStats, dataHash string, now time.Time,
) ([]byte, error) {
	if len(exportIssues) == 0 {
		return nil, nil
	}
	visibleIDs := make(map[string]bool, len(exportIssues))
	exportedLabels := make(map[string]bool)
	for _, iss := range exportIssues {
		visibleIDs[iss.ID] = true
		for _, lbl := range iss.Labels {
			if lbl != "" {
				exportedLabels[lbl] = true
			}
		}
	}
	if len(exportedLabels) == 0 {
		return nil, nil
	}
	if len(graphIssues) == 0 {
		graphIssues = exportIssues
	}
	velocityIssues := ctx.velocityIssues(graphIssues)
	readiness := s.readinessIndex()
	if readiness == nil {
		readiness = model.NewReadinessIndex(graphIssues)
	}
	labelStats := stats
	if labelStats == nil {
		full := analysis.NewAnalyzer(graphIssues)
		full.SetReadinessScope(readiness, ctx.candidates)
		if ctx.unblock != nil {
			full.SetUnblockScope(ctx.unblock)
		}
		full.SetNow(now)
		analysed := full.Analyze()
		labelStats = &analysed
	}
	now = now.UTC()
	claimsProven := s.claimsProven()

	cfg := analysis.DefaultLabelHealthConfig()
	healthRes := analysis.ComputeAllLabelHealthWithScope(graphIssues, cfg, now, labelStats, readiness, ctx.candidates)
	flowRes := analysis.ComputeCrossLabelFlowWithScope(graphIssues, cfg, ctx.candidates)
	attentionRes := analysis.ComputeLabelAttentionScoresWithScope(graphIssues, cfg, now, readiness, ctx.candidates)
	histVelocity := analysis.ComputeAllHistoricalVelocity(velocityIssues, 4, now)

	attByLabel := make(map[string]analysis.LabelAttentionScore, len(attentionRes.Labels))
	for _, att := range attentionRes.Labels {
		attByLabel[att.Label] = att
	}

	// The cross-label flow, narrowed to exported labels and exported beads, so
	// no excluded bead leaks into the file and every flow and health figure
	// agrees with the edges written.
	filteredDeps := make([]analysis.LabelDependency, 0, len(flowRes.Dependencies))
	totalCross := 0
	outgoingByLabel := make(map[string]int)
	incomingByLabel := make(map[string]int)
	outgoingTargets := make(map[string]map[string]bool)
	incomingSources := make(map[string]map[string]bool)
	blockedExtIssues := make(map[string]map[string]bool)
	blockingExtIssues := make(map[string]map[string]bool)
	mark := func(m map[string]map[string]bool, label, id string) {
		if m[label] == nil {
			m[label] = make(map[string]bool)
		}
		m[label][id] = true
	}
	for _, dep := range flowRes.Dependencies {
		if !exportedLabels[dep.FromLabel] || !exportedLabels[dep.ToLabel] {
			continue
		}
		var keptPairs []analysis.BlockingPair
		keptBlockedSet := make(map[string]bool)
		if len(dep.BlockingPairs) > 0 {
			for _, pair := range dep.BlockingPairs {
				if !visibleIDs[pair.BlockerID] || !visibleIDs[pair.BlockedID] {
					continue
				}
				keptPairs = append(keptPairs, pair)
				keptBlockedSet[pair.BlockedID] = true
				mark(blockedExtIssues, dep.ToLabel, pair.BlockedID)
				// BlockingExternal counts distinct external blocked beads.
				mark(blockingExtIssues, dep.FromLabel, pair.BlockedID)
			}
		} else {
			for _, id := range dep.IssueIDs {
				if visibleIDs[id] {
					keptBlockedSet[id] = true
					mark(blockedExtIssues, dep.ToLabel, id)
					mark(blockingExtIssues, dep.FromLabel, id)
				}
			}
		}
		if len(keptBlockedSet) == 0 {
			continue
		}
		keptIDs := make([]string, 0, len(keptBlockedSet))
		for id := range keptBlockedSet {
			keptIDs = append(keptIDs, id)
		}
		sort.Strings(keptIDs)
		scopedDep := dep
		scopedDep.IssueIDs = keptIDs
		scopedDep.BlockingPairs = keptPairs
		if len(dep.BlockingPairs) > 0 {
			scopedDep.IssueCount = len(keptPairs)
		} else {
			scopedDep.IssueCount = len(keptIDs)
		}
		filteredDeps = append(filteredDeps, scopedDep)
		totalCross += scopedDep.IssueCount
		outgoingByLabel[scopedDep.FromLabel] += scopedDep.IssueCount
		incomingByLabel[scopedDep.ToLabel] += scopedDep.IssueCount
		mark(outgoingTargets, scopedDep.FromLabel, scopedDep.ToLabel)
		mark(incomingSources, scopedDep.ToLabel, scopedDep.FromLabel)
	}
	maxOut := 0
	for _, cnt := range outgoingByLabel {
		maxOut = max(maxOut, cnt)
	}
	filteredBottlenecks := make([]string, 0)
	if maxOut > 0 {
		for lbl, cnt := range outgoingByLabel {
			if cnt == maxOut {
				filteredBottlenecks = append(filteredBottlenecks, lbl)
			}
		}
		sort.Strings(filteredBottlenecks)
	}
	filteredFlowLabels := make([]string, 0, len(flowRes.Labels))
	for _, l := range flowRes.Labels {
		if exportedLabels[l] {
			filteredFlowLabels = append(filteredFlowLabels, l)
		}
	}
	flowLabelIndex := make(map[string]int, len(filteredFlowLabels))
	for idx, l := range filteredFlowLabels {
		flowLabelIndex[l] = idx
	}
	flowMatrix := make([][]int, len(filteredFlowLabels))
	for i := range flowMatrix {
		flowMatrix[i] = make([]int, len(filteredFlowLabels))
	}
	for _, dep := range filteredDeps {
		fromIdx, okFrom := flowLabelIndex[dep.FromLabel]
		toIdx, okTo := flowLabelIndex[dep.ToLabel]
		if okFrom && okTo {
			flowMatrix[fromIdx][toIdx] = dep.IssueCount
		}
	}
	flowOut := analysis.CrossLabelFlow{
		Labels:              filteredFlowLabels,
		FlowMatrix:          flowMatrix,
		Dependencies:        filteredDeps,
		BottleneckLabels:    filteredBottlenecks,
		TotalCrossLabelDeps: totalCross,
	}

	graphIssueByID := make(map[string]model.Issue, len(graphIssues))
	for _, iss := range graphIssues {
		graphIssueByID[iss.ID] = iss
	}
	unblock := func(rec analysis.UnblockRecommendation) exportLabelUnblock {
		out := exportLabelUnblock{
			IssueID:       rec.IssueID,
			IssueTitle:    rec.IssueTitle,
			Label:         rec.Label,
			UnblocksCount: rec.UnblocksCount,
			CascadeDepth:  rec.CascadeDepth,
			Reason:        rec.Reason,
		}
		if iss, ok := graphIssueByID[rec.IssueID]; ok {
			out.Claimable, out.NotReady, out.Actions = annotateReadiness(iss, readiness, now, false, claimsProven)
		}
		return out
	}
	exportable := func(rec analysis.UnblockRecommendation) bool {
		return visibleIDs[rec.IssueID] && (rec.Label == "" || exportedLabels[rec.Label])
	}

	cascadeRes := analysis.ComputeBlockageCascadeAtWithScope(graphIssues, flowOut, cfg, now, readiness, ctx.candidates)
	var exportCascades []exportLabelCascade
	for _, c := range cascadeRes.Cascades {
		if !exportedLabels[c.SourceLabel] || c.TotalImpact <= 0 {
			continue
		}
		affectedSet := make(map[string]bool)
		for _, lvl := range c.CascadeLevels {
			for _, le := range lvl.Labels {
				if exportedLabels[le.Label] && le.Label != c.SourceLabel {
					affectedSet[le.Label] = true
				}
			}
		}
		if len(affectedSet) == 0 {
			continue
		}
		affected := sortedLabelKeys(affectedSet)
		var recs []exportLabelUnblock
		for _, rec := range c.Recommendations {
			if !exportable(rec) {
				continue
			}
			recs = append(recs, unblock(rec))
			if len(recs) >= 3 {
				break
			}
		}
		exportCascades = append(exportCascades, exportLabelCascade{
			SourceLabel:     c.SourceLabel,
			BlockedCount:    c.BlockedCount,
			TotalImpact:     c.TotalImpact,
			MaxDepth:        len(c.CascadeLevels),
			AffectedLabels:  affected,
			Recommendations: recs,
		})
		if len(exportCascades) >= 6 {
			break
		}
	}
	var exportTopUnblocks []exportLabelUnblock
	seenTopUnblock := make(map[string]bool)
	for _, rec := range cascadeRes.TopUnblocks {
		if !exportable(rec) || seenTopUnblock[rec.IssueID] {
			continue
		}
		seenTopUnblock[rec.IssueID] = true
		exportTopUnblocks = append(exportTopUnblocks, unblock(rec))
		if len(exportTopUnblocks) >= 6 {
			break
		}
	}

	cooccurrence := analysis.GetLabelCooccurrence(exportIssues)

	entries := make([]exportLabelIntelEntry, 0, len(healthRes.Labels))
	healthyCount, warningCount, criticalCount := 0, 0, 0
	for _, lh := range healthRes.Labels {
		if !exportedLabels[lh.Label] {
			continue
		}
		att := attByLabel[lh.Label]
		inLabels := sortedLabelKeys(incomingSources[lh.Label])
		outLabels := sortedLabelKeys(outgoingTargets[lh.Label])
		inDeps := incomingByLabel[lh.Label]
		outDeps := outgoingByLabel[lh.Label]
		scopedFlow := lh.Flow
		scopedFlow.IncomingDeps = inDeps
		scopedFlow.OutgoingDeps = outDeps
		scopedFlow.IncomingLabels = inLabels
		scopedFlow.OutgoingLabels = outLabels
		scopedFlow.BlockedByExternal = len(blockedExtIssues[lh.Label])
		scopedFlow.BlockingExternal = len(blockingExtIssues[lh.Label])
		scopedFlow.FlowScore = min(max(100-inDeps*5, 0), 100)
		healthScore := analysis.ComputeCompositeHealth(
			lh.Velocity.VelocityScore, lh.Freshness.FreshnessScore, scopedFlow.FlowScore,
			lh.Criticality.CriticalityScore, cfg)
		healthLevel := analysis.HealthLevelFromScore(healthScore)
		switch healthLevel {
		case analysis.HealthLevelHealthy:
			healthyCount++
		case analysis.HealthLevelWarning:
			warningCount++
		case analysis.HealthLevelCritical:
			criticalCount++
		}
		var weeklyClosed []int
		if hv, ok := histVelocity[lh.Label]; ok && len(hv.WeeklyVelocity) > 0 {
			// Newest first in the analysis; chronological in the file.
			weeklyClosed = make([]int, len(hv.WeeklyVelocity))
			for idx := range hv.WeeklyVelocity {
				weeklyClosed[len(hv.WeeklyVelocity)-1-idx] = hv.WeeklyVelocity[idx].Closed
			}
		}
		var coocList []exportLabelCooccurrence
		if peers := cooccurrence[lh.Label]; len(peers) > 0 {
			for peerLbl, cnt := range peers {
				if peerLbl == lh.Label || cnt <= 0 || !exportedLabels[peerLbl] {
					continue
				}
				coocList = append(coocList, exportLabelCooccurrence{Label: peerLbl, Count: cnt})
			}
			sort.Slice(coocList, func(i, j int) bool {
				if coocList[i].Count != coocList[j].Count {
					return coocList[i].Count > coocList[j].Count
				}
				return coocList[i].Label < coocList[j].Label
			})
			if len(coocList) > 5 {
				coocList = coocList[:5]
			}
		}
		topCoreID := ""
		if sg := analysis.ComputeLabelSubgraph(exportIssues, lh.Label); !sg.IsEmpty() {
			for _, ri := range analysis.ComputeLabelPageRank(sg).TopIssues {
				if ri.IsCore && visibleIDs[ri.ID] {
					topCoreID = ri.ID
					break
				}
			}
		}
		exportVel := lh.Velocity
		exportVel.Historical = nil
		entries = append(entries, exportLabelIntelEntry{
			Label:             lh.Label,
			IssueCount:        lh.IssueCount,
			OpenCount:         lh.OpenCount,
			ClosedCount:       lh.ClosedCount,
			BlockedCount:      lh.Blocked,
			Health:            healthScore,
			HealthLevel:       healthLevel,
			AttentionScore:    att.AttentionScore,
			NormalizedScore:   att.NormalizedScore,
			AttentionRank:     att.Rank,
			ClosedLast7Days:   lh.Velocity.ClosedLast7Days,
			ClosedLast30Days:  lh.Velocity.ClosedLast30Days,
			TrendDirection:    lh.Velocity.TrendDirection,
			WeeklyClosed:      weeklyClosed,
			StaleCount:        lh.Freshness.StaleCount,
			IncomingDeps:      inDeps,
			OutgoingDeps:      outDeps,
			IncomingLabels:    inLabels,
			OutgoingLabels:    outLabels,
			CooccurringLabels: coocList,
			TopCoreIssueID:    topCoreID,
			CriticalPathCount: lh.Criticality.CriticalPathCount,
			Velocity:          exportVel,
			Freshness:         lh.Freshness,
			Flow:              scopedFlow,
			Criticality:       lh.Criticality,
		})
	}
	if len(entries) == 0 {
		return nil, nil
	}
	sort.Slice(entries, func(i, j int) bool {
		ri, rj := entries[i].AttentionRank, entries[j].AttentionRank
		if ri > 0 && rj > 0 && ri != rj {
			return ri < rj
		}
		if entries[i].Health != entries[j].Health {
			return entries[i].Health < entries[j].Health
		}
		return entries[i].Label < entries[j].Label
	})
	// Contiguous 1..N ranks once filtered to the exported labels.
	for i := range entries {
		entries[i].AttentionRank = i + 1
	}

	if dataHash == "" {
		dataHash = analysis.ComputeDataHash(exportIssues)
	}
	return s.sortedEnvelopeIn(exportLabelsDocument{
		GeneratedAt:   now,
		TotalLabels:   len(entries),
		HealthyCount:  healthyCount,
		WarningCount:  warningCount,
		CriticalCount: criticalCount,
		Labels:        entries,
		Flow:          flowOut,
		Cascades:      exportCascades,
		TopUnblocks:   exportTopUnblocks,
	}, dataHash, ctx.scope)
}

// sortedLabelKeys is the set's members in order, nil for an empty set — so
// an omitempty list is left out rather than written empty.
func sortedLabelKeys(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
