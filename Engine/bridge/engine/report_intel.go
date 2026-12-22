package engine

import (
	"sort"
	"strings"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/drift"
	"github.com/Dicklesworthstone/beads_viewer/pkg/export"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// attachReportIntel fills the decision-intel fields bv v0.30.0's export branch
// (cmd/bv/main.go) sets on its report options for Markdown, HTML and JSON:
// global capacity (Graham bounds), the top suggestions, the scoped cross-repo
// flow, the active sprint, the label cascades and the baseline drift. Each is
// bv's own analysis called over the report's scope; only the assembly is
// reproduced, because bv keeps it in the unexported cmd/bv.
func (s *Session) attachReportIntel(
	options *export.ReportOptions, scope graphScope, selected, graphIssues, velocity []model.Issue,
	etaStats *analysis.GraphStats, candidates map[string]bool, sc scopeRequest,
) error {
	visible := options.VisibleIDs
	now := options.GeneratedAt.UTC()

	open := make([]model.Issue, 0, len(selected))
	for _, iss := range selected {
		if !iss.Status.IsClosed() && !iss.Status.IsTombstone() && !iss.IsTemplate &&
			!iss.Pinned && iss.Status != model.StatusPinned && !iss.Ephemeral {
			open = append(open, iss)
		}
	}
	if len(open) > 0 && etaStats != nil {
		g1 := analysis.ComputeGrahamBounds(open, velocity, etaStats, 1, now)
		if g1.TotalMinutes > 0 {
			g2 := analysis.ComputeGrahamBounds(open, velocity, etaStats, 2, now)
			g4 := analysis.ComputeGrahamBounds(open, velocity, etaStats, 4, now)
			parallel := float64(max(0, g1.TotalMinutes-g1.CriticalPathMinutes)) / float64(g1.TotalMinutes) * 100.0
			var critical []string
			for _, id := range g1.CriticalPathIDs {
				if visible[id] {
					critical = append(critical, id)
				}
			}
			options.GlobalCapacity = &export.PriorityBriefCapacity{
				OpenCount:           len(open),
				TotalMinutes:        g1.TotalMinutes,
				CriticalPathMinutes: g1.CriticalPathMinutes,
				ParallelizablePct:   parallel,
				Days1Agent:          g1.GrahamMinDays,
				Days2AgentsMin:      g2.GrahamMinDays,
				Days2AgentsMax:      g2.GrahamMaxDays,
				Days4AgentsMin:      g4.GrahamMinDays,
				Days4AgentsMax:      g4.GrahamMaxDays,
				CriticalPathIDs:     critical,
			}
		}
	}

	config := analysis.DefaultSuggestAllConfig()
	config.MinConfidence = 0.6
	config.MaxSuggestions = 20
	config.CandidateIDs = visible
	if set := generateSuggestions(graphIssues, config, options.DataHash, now); len(set.Suggestions) > 0 {
		strip := !s.claimsProven()
		for _, sug := range set.Suggestions {
			if visible[sug.TargetBead] && (sug.RelatedBead == "" || visible[sug.RelatedBead]) {
				if strip {
					sug = sug.WithAction(nil)
				}
				options.Suggestions = append(options.Suggestions, sug)
				if len(options.Suggestions) >= 5 {
					break
				}
			}
		}
	}

	options.CrossRepoFlow = analysis.ComputeCrossRepoFlow(selected, visible)
	options.ActiveSprint = s.reportActiveSprint(scope, selected, sc.repo(), now)
	options.LabelCascades = scopedLabelCascades(graphIssues, options.Readiness, candidates, visible, now, 5)

	run, err := s.computeDrift(sc, false)
	if err == nil && run != nil {
		options.BaselineDrift = reportBaselineDrift(run, visible, true)
	}
	return nil
}

// reportActiveSprint is bv's buildReportActiveSprintSummary: the first sprint
// active at now, over its beads that the report shows. repo is the export's
// --repo, which over a workspace narrows the sprints loaded.
func (s *Session) reportActiveSprint(scope graphScope, exportIssues []model.Issue, repo string, now time.Time) *export.ReportSprintSummary {
	if len(exportIssues) == 0 {
		return nil
	}
	sprints, err := s.loadSprints(repo)
	if err != nil || len(sprints) == 0 {
		return nil
	}
	thresholds := analysis.DefaultAtRiskThresholds()
	if dir := s.projectDir(); dir != "" {
		if cfg, cfgErr := drift.LoadConfig(dir); cfgErr == nil && cfg != nil {
			thresholds = cfg.AtRiskThresholds()
		}
	}
	byID := make(map[string]model.Issue, len(exportIssues))
	for _, iss := range exportIssues {
		byID[iss.ID] = iss
	}
	graphIssues := scope.issues
	if len(graphIssues) == 0 {
		graphIssues = exportIssues
	}
	readiness := s.readinessIndex()
	if readiness == nil {
		readiness = model.NewReadinessIndex(graphIssues)
	}
	for i := range sprints {
		sp := sprints[i]
		if !sp.IsActiveAt(now) {
			continue
		}
		var sprintIssues []model.Issue
		var scoped []string
		seen := make(map[string]bool, len(sp.BeadIDs))
		for _, id := range sp.BeadIDs {
			if seen[id] {
				continue
			}
			iss, ok := byID[id]
			if !ok {
				continue
			}
			seen[id] = true
			scoped = append(scoped, id)
			sprintIssues = append(sprintIssues, iss)
		}
		if len(sprintIssues) == 0 {
			continue
		}
		sprint := sp
		sprint.BeadIDs = scoped
		burndown := analysis.ComputeSprintBurndown(&sprint, sprintIssues, now)
		if burndown.TotalIssues == 0 {
			continue
		}
		atRisk := analysis.DetectAtRiskWithReadiness(graphIssues, &sprint, readiness, now, thresholds)
		atRiskIDs := make([]string, 0, len(atRisk))
		for _, ar := range atRisk {
			if _, ok := byID[ar.ID]; ok {
				atRiskIDs = append(atRiskIDs, ar.ID)
			}
		}
		date := func(t time.Time) string {
			if t.IsZero() {
				return ""
			}
			return t.UTC().Format("2006-01-02")
		}
		projected := ""
		if burndown.ProjectedComplete != nil {
			projected = date(*burndown.ProjectedComplete)
		}
		percent := 0.0
		if burndown.TotalIssues > 0 {
			percent = float64(burndown.CompletedIssues) / float64(burndown.TotalIssues) * 100.0
		}
		name := strings.TrimSpace(sp.Name)
		if name == "" {
			name = sp.ID
		}
		return &export.ReportSprintSummary{
			SprintID:        sp.ID,
			Name:            name,
			StartDate:       date(sp.StartDate),
			EndDate:         date(sp.EndDate),
			TotalIssues:     burndown.TotalIssues,
			CompletedIssues: burndown.CompletedIssues,
			RemainingIssues: burndown.RemainingIssues,
			PercentComplete: percent,
			DaysRemaining:   burndown.RemainingDays,
			OnTrack:         burndown.OnTrack,
			ProjectedDate:   projected,
			AtRiskCount:     len(atRiskIDs),
			AtRiskIssueIDs:  atRiskIDs,
		}
	}
	return nil
}

// reportBaselineDrift is bv's buildReportBaselineDriftSummary: the saved
// baseline's drift, and — only where allowProactive is set, as it is for a
// report and is not for a priority brief — the alerts alone without one.
func reportBaselineDrift(run *driftRun, visible map[string]bool, allowProactive bool) *export.ReportDriftSummary {
	res := run.result
	if res == nil {
		return nil
	}
	bl := run.saved
	if bl == nil && !allowProactive {
		return nil
	}
	rank := func(s drift.Severity) int {
		switch s {
		case drift.SeverityCritical:
			return 0
		case drift.SeverityWarning:
			return 1
		default:
			return 2
		}
	}
	filtered := make([]drift.Alert, 0, len(res.Alerts))
	for _, al := range res.Alerts {
		if visible != nil {
			if (al.IssueID != "" && !visible[al.IssueID]) ||
				(al.RelatedIssueID != "" && !visible[al.RelatedIssueID]) {
				continue
			}
		}
		filtered = append(filtered, al)
	}
	if bl == nil && len(filtered) == 0 {
		return nil
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		return rank(filtered[i].Severity) < rank(filtered[j].Severity)
	})
	critical, warning, info := 0, 0, 0
	top := make([]export.ReportDriftAlert, 0, min(len(filtered), 5))
	for _, al := range filtered {
		switch al.Severity {
		case drift.SeverityCritical:
			critical++
		case drift.SeverityWarning:
			warning++
		default:
			info++
		}
		if len(top) < 5 {
			top = append(top, export.ReportDriftAlert{
				Severity:       string(al.Severity),
				Type:           string(al.Type),
				IssueID:        al.IssueID,
				RelatedIssueID: al.RelatedIssueID,
				Message:        al.Message,
				ActionCommand:  al.ActionCommand,
			})
		}
	}
	if bl == nil {
		return &export.ReportDriftSummary{
			ProactiveOnly: true,
			HasDrift:      len(filtered) > 0,
			CriticalCount: critical,
			WarningCount:  warning,
			InfoCount:     info,
			TopAlerts:     top,
		}
	}
	created := ""
	if !bl.CreatedAt.IsZero() {
		created = bl.CreatedAt.UTC().Format("2006-01-02")
	}
	reasons := make([]string, 0, len(res.SkippedChecks))
	seen := make(map[string]bool, len(res.SkippedChecks))
	for _, sc := range res.SkippedChecks {
		reason := strings.TrimSpace(sc.Reason)
		if reason == "" {
			reason = string(sc.Type)
		}
		if reason != "" && !seen[reason] {
			seen[reason] = true
			reasons = append(reasons, reason)
		}
	}
	return &export.ReportDriftSummary{
		BaselineCommit:      bl.CommitSHA,
		BaselineCreatedAt:   created,
		HasDrift:            res.HasDrift && len(filtered) > 0,
		CriticalCount:       critical,
		WarningCount:        warning,
		InfoCount:           info,
		SkippedChecksCount:  len(res.SkippedChecks),
		SkippedCheckReasons: reasons,
		TopAlerts:           top,
	}
}

// scopedLabelCascades is bv's computeScopedLabelCascades: the blockage
// cascades across labels, restricted to the beads the report may show.
func scopedLabelCascades(
	graphIssues []model.Issue, readiness *model.ReadinessIndex,
	candidates, visible map[string]bool, now time.Time, limit int,
) []analysis.BlockageCascadeResult {
	if len(graphIssues) == 0 || limit <= 0 {
		return nil
	}
	flow := graphIssues
	if visible != nil || candidates != nil {
		scoped := make([]model.Issue, 0, len(graphIssues))
		for _, iss := range graphIssues {
			if visible != nil && !visible[iss.ID] {
				continue
			}
			if candidates != nil && !candidates[iss.ID] {
				continue
			}
			scoped = append(scoped, iss)
		}
		flow = scoped
	}
	if len(flow) == 0 {
		return nil
	}
	config := analysis.DefaultLabelHealthConfig()
	crossFlow := analysis.ComputeCrossLabelFlowWithScope(flow, config, nil)
	result := analysis.ComputeBlockageCascadeAtWithScope(flow, crossFlow, config, now.UTC(), readiness, nil)
	cascades := make([]analysis.BlockageCascadeResult, 0, len(result.Cascades))
	for _, cas := range result.Cascades {
		if cas.TotalImpact <= 0 || len(cas.AffectedLabels) == 0 {
			continue
		}
		if len(cas.Recommendations) > 0 && visible != nil {
			kept := make([]analysis.UnblockRecommendation, 0, len(cas.Recommendations))
			for _, u := range cas.Recommendations {
				if visible[u.IssueID] {
					kept = append(kept, u)
				}
			}
			cas.Recommendations = kept
		}
		cascades = append(cascades, cas)
	}
	sort.Slice(cascades, func(i, j int) bool {
		if cascades[i].TotalImpact != cascades[j].TotalImpact {
			return cascades[i].TotalImpact > cascades[j].TotalImpact
		}
		if cascades[i].BlockedCount != cascades[j].BlockedCount {
			return cascades[i].BlockedCount > cascades[j].BlockedCount
		}
		return cascades[i].SourceLabel < cascades[j].SourceLabel
	})
	if len(cascades) > limit {
		cascades = cascades[:limit]
	}
	return cascades
}
