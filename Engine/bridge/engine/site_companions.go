package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/drift"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// The data/*.json companions bv's --export-pages writes beside the database.
//
// Each is a port of one of bv v0.30.0's buildExport*Payload builders
// (cmd/bv/main.go), over the export's scope — the whole workspace, or its
// --label, --recipe and --graph-root. A companion with nothing to say is not written — and one left by an
// earlier export is removed — so the viewer's has_* flags, recorded in the
// database and data/meta.json, never point at a file that is not there.
// data/history.json is the time-travel history of site_history.go.

// exportScope is the part of bv's RobotContext a companion builder reads
// beyond the beads it is handed: the scope's candidates, a recipe's unblock
// targets, the set velocity is measured over, and the envelope's scope: the
// --label, --recipe and --graph-root of the agent brief (vbx-i8ak) and of the
// site export (vbx-3faz).
type exportScope struct {
	// candidates is bv's CandidateIDs: nil when the scope selects every bead.
	candidates map[string]bool
	// unblock is bv's RecipeUnblockIDs, nil without a recipe.
	unblock map[string]bool
	// velocity is bv's VelocityIssues; empty means the graph's beads.
	velocity []model.Issue
	// scope is what the envelope names and hashes.
	scope provenanceScope
}

// agentExportScope is the exportScope of a scoped context: g's graph and
// candidates, and v's envelope.
func agentExportScope(g graphScope, v robotView) exportScope {
	return exportScope{candidates: g.candidates, unblock: g.unblock, velocity: g.velocityOrIssues(), scope: v.scope}
}

// velocityIssues is bv's VelocityIssues with the builders' fallback: the
// graph when the scope names no set.
func (e exportScope) velocityIssues(graphIssues []model.Issue) []model.Issue {
	if len(e.velocity) == 0 {
		return graphIssues
	}
	return e.velocity
}

// siteCompanion is one data/*.json file: its name under data/ and its bytes,
// nil when bv would not write it.
type siteCompanion struct {
	name string
	data []byte
}

// siteCompanions is what one export writes under data/.
type siteCompanions struct {
	sprints, suggestions, labels, forecast, history, drift, diff siteCompanion
}

// all lists the companions in the order bv writes them.
func (c siteCompanions) all() []siteCompanion {
	return []siteCompanion{c.sprints, c.suggestions, c.labels, c.forecast, c.history, c.diff, c.drift}
}

// write puts each present companion under dir/data and removes each absent
// one, as bv's writeOrPruneBundleCompanion does.
func (c siteCompanions) write(dir string) error {
	data := filepath.Join(dir, "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		return err
	}
	for _, companion := range c.all() {
		path := filepath.Join(data, companion.name)
		if len(companion.data) == 0 {
			if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
				_ = os.Remove(path)
			}
			continue
		}
		if err := os.WriteFile(path, companion.data, 0o644); err != nil {
			return fmt.Errorf("writing data/%s: %w", companion.name, err)
		}
	}
	return nil
}

// buildSiteCompanions builds every companion bv writes for the export.
// issues are the beads the site carries — the scope's candidates, and only
// the open ones under --pages-include-closed=false — and graphIssues the
// scope's graph (bv's GraphIssues); allIssues are the session's whole
// analysis set, which the time-travel history correlates against. stats are
// graphIssues' statistics, bv's fullStats. sc and ctx are the scope bv's
// export context carries: its --label, --recipe and --graph-root (vbx-3faz).
// diffSince is bv's --diff-since; empty writes no diff. includeHistory is
// bv's --pages-include-history. A diff that cannot be computed is an error,
// as it is bv's; every other companion that fails is simply absent, which is
// bv's warning-and-carry-on.
func (s *Session) buildSiteCompanions(
	sc scopeRequest, ctx exportScope, issues, graphIssues, allIssues []model.Issue, stats *analysis.GraphStats,
	dataHash, diffSince string, includeHistory bool, now time.Time,
) (siteCompanions, error) {
	c := siteCompanions{
		sprints:     siteCompanion{name: "sprints.json"},
		suggestions: siteCompanion{name: "suggestions.json"},
		labels:      siteCompanion{name: "labels.json"},
		forecast:    siteCompanion{name: "forecast.json"},
		history:     siteCompanion{name: "history.json"},
		drift:       siteCompanion{name: "drift.json"},
		diff:        siteCompanion{name: "diff.json"},
	}
	c.sprints.data, _ = s.exportSprintsPayload(ctx, issues, graphIssues, stats, dataHash, now)
	c.suggestions.data, _ = s.exportSuggestionsPayload(ctx, issues, graphIssues, dataHash, now)
	c.labels.data, _ = s.exportLabelsPayload(ctx, issues, graphIssues, stats, dataHash, now)
	c.forecast.data, _ = s.exportForecastPayload(ctx, issues, graphIssues, stats, dataHash, false, now)
	if includeHistory {
		if history, err := s.timeTravelHistory(issues, allIssues, ctx.candidates, ctx.scope.repo); err == nil {
			c.history.data, _ = json.Marshal(history)
		}
	}
	if diffSince != "" {
		data, err := s.exportDiffPayload(diffSince, sc, ctx.scope, dataHash, now)
		if err != nil {
			return c, err
		}
		c.diff.data = data
	}
	c.drift.data, _ = s.exportDriftPayload(sc, dataHash, ctx.scope)
	return c, nil
}

// sortedEnvelope is bv's withEnvelope followed by json.Marshal: the envelope
// and the payload merged into one map, so the keys come out sorted, with the
// envelope's generated_at and data_hash standing over the payload's own.
func (s *Session) sortedEnvelope(payload any, dataHash string) ([]byte, error) {
	return s.sortedEnvelopeIn(payload, dataHash, provenanceScope{})
}

// exportSuggestionsPayload is bv's buildExportSuggestionsPayload: the hygiene
// suggestions, as --robot-suggest's envelope carries them — detected over the
// whole graph, and kept to the exported beads when the site carries fewer.
func (s *Session) exportSuggestionsPayload(
	ctx exportScope, issues, graphIssues []model.Issue, dataHash string, now time.Time,
) ([]byte, error) {
	if len(graphIssues) == 0 {
		graphIssues = issues
	}
	if len(issues) == 0 {
		return nil, nil
	}
	config := analysis.DefaultSuggestAllConfig()
	if ctx.candidates != nil || len(issues) < len(graphIssues) {
		config.CandidateIDs = make(map[string]bool, len(issues))
		for _, iss := range issues {
			config.CandidateIDs[iss.ID] = true
		}
	}
	if dataHash == "" {
		dataHash = analysis.ComputeDataHash(issues)
	}
	set := generateSuggestions(graphIssues, config, dataHash, now.UTC())
	if len(set.Suggestions) == 0 {
		return nil, nil
	}
	if !s.claimsProven() {
		for i, suggestion := range set.Suggestions {
			set.Suggestions[i] = suggestion.WithAction(nil).
				WithMetadata("action_unavailable_reason", "source authority is incomplete or unknown")
		}
		set = analysis.NewSuggestionSetAt(set.Suggestions, set.DataHash, set.GeneratedAt)
	}
	return s.sortedEnvelopeIn(set, dataHash, ctx.scope)
}

// exportGlobalCapacity is bv's type of the same name.
type exportGlobalCapacity struct {
	OpenCount             int      `json:"open_count"`
	TotalMinutes          int      `json:"total_minutes"`
	CriticalPathMinutes   int      `json:"critical_path_minutes"`
	ParallelizablePct     float64  `json:"parallelizable_pct"`
	VelocityMinutesPerDay float64  `json:"velocity_minutes_per_day"`
	Days1Agent            float64  `json:"days_1_agent"`
	Days2AgentsMin        float64  `json:"days_2_agents_min"`
	Days2AgentsMax        float64  `json:"days_2_agents_max"`
	Days4AgentsMin        float64  `json:"days_4_agents_min"`
	Days4AgentsMax        float64  `json:"days_4_agents_max"`
	CriticalPathIDs       []string `json:"critical_path_ids,omitempty"`
}

// exportForecastDocument is bv's type of the same name.
type exportForecastDocument struct {
	GeneratedAt             time.Time                         `json:"generated_at"`
	GlobalCapacity          *exportGlobalCapacity             `json:"global_capacity,omitempty"`
	PriorityRecommendations []analysis.PriorityRecommendation `json:"priority_recommendations,omitempty"`
}

// exportForecastPayload is bv's buildExportForecastPayload: the capacity of
// the open work and up to twenty priority recommendations, absent when there
// is neither.
func (s *Session) exportForecastPayload(
	ctx exportScope, issues, graphIssues []model.Issue, stats *analysis.GraphStats, dataHash string, includeInactive bool,
	now time.Time,
) ([]byte, error) {
	if len(issues) == 0 || stats == nil {
		return nil, nil
	}
	// Velocity and recommendations read the whole graph; the capacity is the
	// exported open work's.
	if len(graphIssues) == 0 {
		graphIssues = issues
	}
	velocityIssues := ctx.velocityIssues(graphIssues)
	now = now.UTC()
	readiness := s.readinessIndex()

	visible := make(map[string]bool, len(issues))
	open := make([]model.Issue, 0, len(issues))
	byID := make(map[string]model.Issue, len(graphIssues))
	for _, iss := range graphIssues {
		byID[iss.ID] = iss
	}
	for _, iss := range issues {
		visible[iss.ID] = true
		if !iss.Status.IsClosed() && !iss.Status.IsTombstone() && !iss.IsTemplate &&
			!iss.Pinned && iss.Status != model.StatusPinned && !iss.Ephemeral {
			open = append(open, iss)
		}
	}

	var global *exportGlobalCapacity
	if len(open) > 0 {
		g1 := analysis.ComputeGrahamBounds(open, velocityIssues, stats, 1, now)
		if g1.TotalMinutes > 0 {
			g2 := analysis.ComputeGrahamBounds(open, velocityIssues, stats, 2, now)
			g4 := analysis.ComputeGrahamBounds(open, velocityIssues, stats, 4, now)
			parallel := float64(max(0, g1.TotalMinutes-g1.CriticalPathMinutes)) / float64(g1.TotalMinutes) * 100.0
			critical := g1.CriticalPathIDs
			if len(critical) > 8 {
				critical = critical[:8]
			}
			global = &exportGlobalCapacity{
				OpenCount:             len(open),
				TotalMinutes:          g1.TotalMinutes,
				CriticalPathMinutes:   g1.CriticalPathMinutes,
				ParallelizablePct:     parallel,
				VelocityMinutesPerDay: g1.VelocityMinutesPerDay,
				Days1Agent:            g1.GrahamMinDays,
				Days2AgentsMin:        g2.GrahamMinDays,
				Days2AgentsMax:        g2.GrahamMaxDays,
				Days4AgentsMin:        g4.GrahamMinDays,
				Days4AgentsMax:        g4.GrahamMaxDays,
				CriticalPathIDs:       critical,
			}
		}
	}

	analyzer := analysis.NewAnalyzer(graphIssues)
	analyzer.SetNow(now)
	analyzer.SetReadinessScope(readiness, visible)
	if ctx.unblock != nil {
		analyzer.SetUnblockScope(ctx.unblock)
	}
	if w := s.feedbackWeights(); w != nil {
		analyzer.SetWeights(*w)
	}
	// bv's selection follows --robot-include-inactive, which the site export
	// does not take: ready leaves, unless --agent-brief was given it.
	mode := analysis.SelectionReadyLeaf
	if includeInactive {
		mode = analysis.SelectionAllScopedCandidates
	}
	eligible := analyzer.CandidateIssueSet(mode)
	claimsProven := s.claimsProven()
	recs := make([]analysis.PriorityRecommendation, 0, 20)
	for _, rec := range analyzer.GenerateRecommendationsFromStats(stats, analysis.DefaultThresholds()) {
		if !visible[rec.IssueID] || !eligible[rec.IssueID] || rec.CurrentPriority == rec.SuggestedPriority {
			continue
		}
		iss, ok := byID[rec.IssueID]
		attachPriorityRecommendationAction(&rec, iss, ok, false, claimsProven)
		recs = append(recs, rec)
		if len(recs) >= 20 {
			break
		}
	}
	if global == nil && len(recs) == 0 {
		return nil, nil
	}
	if dataHash == "" {
		dataHash = analysis.ComputeDataHash(issues)
	}
	return s.sortedEnvelopeIn(exportForecastDocument{
		GeneratedAt:             now,
		GlobalCapacity:          global,
		PriorityRecommendations: recs,
	}, dataHash, ctx.scope)
}

// exportDriftPayload is bv's buildExportDriftPayload: the drift against the
// saved baseline with the baseline's identity and a one-line summary, absent
// without a saved baseline.
func (s *Session) exportDriftPayload(sc scopeRequest, dataHash string, scope provenanceScope) ([]byte, error) {
	run, err := s.computeDrift(sc, false)
	if err != nil || run == nil || run.result == nil || !run.hasBaseline || run.saved == nil {
		return nil, err
	}
	res := run.result
	createdAt := ""
	if !run.saved.CreatedAt.IsZero() {
		createdAt = run.saved.CreatedAt.UTC().Format(time.RFC3339)
	}
	summary := "No baseline drift detected"
	if len(res.Alerts) > 0 {
		parts := make([]string, 0, 3)
		if res.CriticalCount > 0 {
			parts = append(parts, fmt.Sprintf("%d critical", res.CriticalCount))
		}
		if res.WarningCount > 0 {
			parts = append(parts, fmt.Sprintf("%d warning", res.WarningCount))
		}
		if res.InfoCount > 0 {
			parts = append(parts, fmt.Sprintf("%d info", res.InfoCount))
		}
		if len(parts) > 0 {
			summary = fmt.Sprintf("%d drift alert(s) (%s)", len(res.Alerts), strings.Join(parts, ", "))
		} else {
			summary = fmt.Sprintf("%d drift alert(s) detected", len(res.Alerts))
		}
	} else if res.HasDrift {
		summary = "Baseline drift detected"
	}
	// bv embeds the envelope in a struct, so its keys lead in the envelope's
	// order and the result's follow in the struct's.
	return s.envelope(struct {
		*drift.Result
		BaselineCommit      string `json:"baseline_commit,omitempty"`
		BaselineCreatedAt   string `json:"baseline_created_at,omitempty"`
		BaselineDescription string `json:"baseline_description,omitempty"`
		Summary             string `json:"summary,omitempty"`
	}{
		Result:              res,
		BaselineCommit:      run.saved.CommitSHA,
		BaselineCreatedAt:   createdAt,
		BaselineDescription: run.saved.Description,
		Summary:             summary,
	}, dataHash, scope, envelopeFull)
}

// exportDiffPayload is bv's buildExportDiffPayload: --robot-diff's scoped
// diff against the revision, stamped with the export's clock.
func (s *Session) exportDiffPayload(
	diffSince string, scope scopeRequest, envelopeScope provenanceScope, dataHash string, now time.Time,
) ([]byte, error) {
	scoped, err := s.scopedDiff(diffSince, scope)
	if err != nil {
		return nil, err
	}
	if scoped == nil || scoped.diff == nil {
		return nil, nil
	}
	diff := *scoped.diff
	diff.ToTimestamp = now
	return s.envelope(struct {
		DiffSince        string                 `json:"diff_since,omitempty"`
		ResolvedRevision string                 `json:"resolved_revision"`
		FromRevision     string                 `json:"from_revision,omitempty"`
		ToRevision       string                 `json:"to_revision,omitempty"`
		FromDataHash     string                 `json:"from_data_hash"`
		ToDataHash       string                 `json:"to_data_hash"`
		Diff             *analysis.SnapshotDiff `json:"diff"`
	}{
		DiffSince:        diffSince,
		ResolvedRevision: scoped.revision,
		FromRevision:     scoped.revision,
		ToRevision:       "HEAD",
		FromDataHash:     scoped.fromHash,
		ToDataHash:       dataHash,
		Diff:             &diff,
	}, dataHash, envelopeScope, envelopeFull)
}

// exportSprintBead is bv's type of the same name: a sprint's bead with its
// readiness and, while it is open, its ETA and risk.
type exportSprintBead struct {
	ID               string              `json:"id"`
	Title            string              `json:"title"`
	Status           string              `json:"status"`
	Priority         int                 `json:"priority"`
	IssueType        string              `json:"issue_type"`
	Assignee         string              `json:"assignee,omitempty"`
	EstimatedMinutes *int                `json:"estimated_minutes,omitempty"`
	IsBlocked        bool                `json:"is_blocked"`
	Claimable        bool                `json:"claimable"`
	NotReady         bool                `json:"not_ready,omitempty"`
	ETADays          *float64            `json:"eta_days,omitempty"`
	RiskScore        float64             `json:"risk_score,omitempty"`
	Actions          *model.IssueActions `json:"actions,omitempty"`
}

// exportSprintCapacity is bv's type of the same name.
type exportSprintCapacity struct {
	TotalMinutes        int     `json:"total_minutes"`
	CriticalPathMinutes int     `json:"critical_path_minutes"`
	Days1Agent          float64 `json:"days_1_agent"`
	Days2AgentsMin      float64 `json:"days_2_agents_min"`
	Days2AgentsMax      float64 `json:"days_2_agents_max"`
	Days4AgentsMin      float64 `json:"days_4_agents_min"`
	Days4AgentsMax      float64 `json:"days_4_agents_max"`
}

// exportSprintEntry is bv's type of the same name.
type exportSprintEntry struct {
	ID           string                  `json:"id"`
	Name         string                  `json:"name"`
	StartDate    time.Time               `json:"start_date"`
	EndDate      time.Time               `json:"end_date"`
	Status       string                  `json:"status"`
	IsActive     bool                    `json:"is_active"`
	Burndown     analysis.SprintBurndown `json:"burndown"`
	ScopeChanges []scopeChange           `json:"scope_changes,omitempty"`
	AtRisk       []analysis.AtRiskItem   `json:"at_risk"`
	Capacity     *exportSprintCapacity   `json:"capacity,omitempty"`
	Beads        []exportSprintBead      `json:"beads"`
}

// exportSprintsDocument is bv's type of the same name.
type exportSprintsDocument struct {
	GeneratedAt    time.Time           `json:"generated_at"`
	ActiveSprintID string              `json:"active_sprint_id,omitempty"`
	SprintCount    int                 `json:"sprint_count"`
	Sprints        []exportSprintEntry `json:"sprints"`
}

// exportSprintsPayload is bv's buildExportSprintsPayload: every sprint with
// its burndown, scope changes, at-risk beads, capacity and beads, absent
// without a sprint that holds a bead.
func (s *Session) exportSprintsPayload(
	ctx exportScope, issues, graphIssues []model.Issue, stats *analysis.GraphStats, dataHash string, now time.Time,
) ([]byte, error) {
	sprints, err := s.loadSprints(ctx.scope.repo)
	if err != nil || len(sprints) == 0 {
		return nil, err
	}
	thresholds := s.atRiskThresholds()
	readiness := s.readinessIndex()
	claimsProven := s.claimsProven()
	byID := make(map[string]model.Issue, len(issues))
	for _, iss := range issues {
		byID[iss.ID] = iss
	}
	// The sprint reads the whole graph — its at-risk beads, velocity, ETAs
	// and risk — and reports the exported beads (bv's scopeFiltered).
	if len(graphIssues) == 0 {
		graphIssues = issues
	}
	graphByID := make(map[string]model.Issue, len(graphIssues))
	for _, iss := range graphIssues {
		graphByID[iss.ID] = iss
	}
	velocityIssues := ctx.velocityIssues(graphIssues)
	scopeFiltered := ctx.candidates != nil || len(issues) < len(graphIssues)
	inactive := func(iss model.Issue) bool {
		return iss.Status.IsClosed() || iss.Status.IsTombstone() || iss.IsTemplate ||
			iss.Pinned || iss.Status == model.StatusPinned || iss.Ephemeral
	}

	entries := make([]exportSprintEntry, 0, len(sprints))
	activeID := ""
	var etaCtx *analysis.ETAContext
	var risks map[string]analysis.RiskSignals
	for i := range sprints {
		sp := sprints[i]
		var sprintIssues, openIssues []model.Issue
		ids := make([]string, 0, len(sp.BeadIDs))
		beads := make([]exportSprintBead, 0, len(sp.BeadIDs))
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
			ids = append(ids, id)
			sprintIssues = append(sprintIssues, iss)
			closed := iss.Status.IsClosed() || iss.Status.IsTombstone()
			if !inactive(iss) {
				openIssues = append(openIssues, iss)
			}
			claimable, notReady, actions := annotateReadiness(iss, readiness, now, false, claimsProven)
			beads = append(beads, exportSprintBead{
				ID: iss.ID, Title: iss.Title, Status: string(iss.Status),
				Priority: iss.Priority, IssueType: string(iss.IssueType),
				Assignee: iss.Assignee, EstimatedMinutes: iss.EstimatedMinutes,
				IsBlocked: !closed && (iss.Status == model.StatusBlocked || len(readiness.Blockers(iss.ID)) > 0),
				Claimable: claimable, NotReady: notReady, Actions: actions,
			})
		}
		if len(sprintIssues) == 0 && (len(sp.BeadIDs) > 0 || scopeFiltered) {
			continue
		}
		scoped := sp
		scoped.BeadIDs = ids
		burndown := analysis.ComputeSprintBurndown(&scoped, sprintIssues, now)
		var changes []scopeChange
		if found, err := sprintScopeChanges(s.workspaceRoot(), &sp, graphByID, now); err == nil && len(found) > 0 {
			for _, change := range found {
				if ctx.candidates != nil && !ctx.candidates[change.IssueID] {
					continue
				}
				if _, visible := byID[change.IssueID]; visible || !scopeFiltered {
					changes = append(changes, change)
				}
			}
			if len(changes) > 0 {
				burndown.IdealLine = idealLineScoped(&scoped, burndown.TotalIssues, changes)
			}
		}
		atRisk := analysis.DetectAtRiskWithReadiness(graphIssues, &scoped, readiness, now, thresholds)
		if atRisk == nil {
			atRisk = []analysis.AtRiskItem{}
		}
		for j := range atRisk {
			if iss, ok := byID[atRisk[j].ID]; ok {
				atRisk[j].Claimable, atRisk[j].NotReady, atRisk[j].Actions =
					annotateReadiness(iss, readiness, now, false, claimsProven)
			}
		}
		var capacity *exportSprintCapacity
		if len(openIssues) > 0 && stats != nil {
			g1 := analysis.ComputeGrahamBounds(openIssues, velocityIssues, stats, 1, now)
			if g1.TotalMinutes > 0 {
				g2 := analysis.ComputeGrahamBounds(openIssues, velocityIssues, stats, 2, now)
				g4 := analysis.ComputeGrahamBounds(openIssues, velocityIssues, stats, 4, now)
				capacity = &exportSprintCapacity{
					TotalMinutes:        g1.TotalMinutes,
					CriticalPathMinutes: g1.CriticalPathMinutes,
					Days1Agent:          g1.GrahamMinDays,
					Days2AgentsMin:      g2.GrahamMinDays,
					Days2AgentsMax:      g2.GrahamMaxDays,
					Days4AgentsMin:      g4.GrahamMinDays,
					Days4AgentsMax:      g4.GrahamMaxDays,
				}
			}
			if etaCtx == nil {
				etaCtx = analysis.NewETAContext(velocityIssues, stats, now)
				risks = analysis.ComputeAllRiskSignalsWithReadiness(graphByID, stats, readiness, now)
			}
			for j := range beads {
				iss, ok := byID[beads[j].ID]
				if !ok || inactive(iss) {
					continue
				}
				if est := etaCtx.EstimateForIssue(iss, 1); !est.ETADate.IsZero() && est.EstimatedDays > 0 {
					days := math.Round(est.EstimatedDays*10) / 10
					beads[j].ETADays = &days
				}
				if sig, ok := risks[iss.ID]; ok && sig.CompositeRisk > 0 {
					beads[j].RiskScore = math.Round(sig.CompositeRisk*1000) / 1000
				}
			}
		}
		active := sp.IsActiveAt(now)
		if activeID == "" && active {
			activeID = sp.ID
		}
		entries = append(entries, exportSprintEntry{
			ID: sp.ID, Name: sp.Name, StartDate: sp.StartDate, EndDate: sp.EndDate,
			Status: sprintStatus(&sp, now), IsActive: active,
			Burndown: burndown, ScopeChanges: changes, AtRisk: atRisk,
			Capacity: capacity, Beads: beads,
		})
	}
	if len(entries) == 0 {
		return nil, nil
	}
	if activeID == "" {
		activeID = entries[0].ID
	}
	return s.sortedEnvelopeIn(exportSprintsDocument{
		GeneratedAt:    now.UTC(),
		ActiveSprintID: activeID,
		SprintCount:    len(entries),
		Sprints:        entries,
	}, dataHash, ctx.scope)
}
