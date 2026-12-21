package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/export"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// The remaining robot-protocol payloads.
//
// Some are a thin call into a public bv function; those are exact by
// construction. Others are assembled in `cmd/bv`, which is not importable, and
// are reproduced here — with the same thresholds, the same ordering and the
// same field names, because the parity harness compares them byte for byte
// against `bv` and a nearly-right payload is just a failing one.

// suggest reports hygiene problems: duplicates, missing dependencies, labels
// and cycles.
//
// The only robot command whose top-level payload *is* a `pkg/analysis` type,
// so this is exact rather than reproduced.
func (s *Session) suggest(req []byte) ([]byte, error) {
	var r struct {
		Type          string  `json:"type"`
		MinConfidence float64 `json:"min_confidence"`
		Bead          string  `json:"bead"`
		scopeRequest
	}
	if err := decodeInto(req, &r); err != nil {
		return nil, err
	}

	config := analysis.DefaultSuggestAllConfig()
	if r.MinConfidence > 0 {
		config.MinConfidence = r.MinConfidence
	}
	config.FilterBead = r.Bead

	switch strings.ToLower(r.Type) {
	case "":
		// No filter.
	case "duplicate", "duplicates":
		config.FilterType = analysis.SuggestionPotentialDuplicate
	case "dependency", "dependencies":
		config.FilterType = analysis.SuggestionMissingDependency
	case "label", "labels":
		config.FilterType = analysis.SuggestionLabelSuggestion
	case "cycle", "cycles":
		config.FilterType = analysis.SuggestionCycleWarning
	default:
		return nil, fmt.Errorf(
			"invalid suggest type %q (use: duplicate, dependency, label, cycle)", r.Type)
	}

	// Suggestions are drawn from the scoped set under a label or recipe, and
	// stamped with the unscoped data hash, as bv's are.
	v, err := s.view(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	hash := v.dataHash
	source := v.issues
	maxSuggestions := config.MaxSuggestions
	capped := false
	if v.scoped() {
		// bv v0.27.0 draws suggestions from the whole workspace and reports
		// only those whose target is one of the scope's candidates; capping
		// waits until after that, so out-of-scope context cannot crowd out
		// in-scope suggestions.
		g, err := s.graphScopeFor(r.scopeRequest)
		if err != nil {
			return nil, err
		}
		source, _, _ = s.snapshot()
		if g.candidates != nil {
			config.CandidateIDs = g.candidates
			config.MaxSuggestions = 0
			capped = true
		}
	}
	out := analysis.GenerateRobotSuggestOutputAt(source, config, hash, robotNow())
	if capped && maxSuggestions > 0 && len(out.Set.Suggestions) > maxSuggestions {
		out.Set = analysis.NewSuggestionSetAt(
			out.Set.Suggestions[:maxSuggestions], out.Set.DataHash, out.Set.GeneratedAt)
	}
	return s.envelope(out, hash, v.scope, envelopeProvenance)
}

// priority ranks beads whose priority looks wrong, with the reasoning.
func (s *Session) priority(req []byte) ([]byte, error) {
	var r struct {
		MinConfidence float64 `json:"min_confidence"`
		MaxResults    int     `json:"max_results"`
		ByLabel       string  `json:"by_label"`
		ByAssignee    string  `json:"by_assignee"`
		// IncludeInactive is bv's --robot-include-inactive: blocked and
		// parked beads are recommended too, as planning diagnostics.
		IncludeInactive bool `json:"include_inactive"`
		// The scope is bv's global --label and --recipe (scope.go), not
		// ByLabel's filter: it changes the graph the recommendations are
		// computed over.
		scopeRequest
	}
	if err := decodeInto(req, &r); err != nil {
		return nil, err
	}

	v, err := s.view(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	g, err := s.graphScopeFor(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	// bv 0.27 scores over the graph the scope selected from, with the scope's
	// candidates reporting and its unblock set crediting, not over the
	// selection alone.
	issues := g.issues
	analyzer, stats := v.analyzer, v.stats
	if v.scoped() {
		analyzer, stats = s.analyseGraph(g)
	}
	if analyzer == nil {
		return nil, fmt.Errorf("session has no analyzer")
	}
	if stats != nil {
		stats.WaitForPhase2()
	}

	byID := make(map[string]model.Issue, len(issues))
	for _, issue := range issues {
		byID[issue.ID] = issue
	}

	// bv's --robot-priority scores with the feedback weights too. The
	// analyzer is the session's, shared with every other call, and the
	// weights hold only for this computation: set under the clock lock, which
	// already serialises the analyzer's scoring state, and restored before it
	// is released. Without a feedback file nothing is set.
	release := s.pinClock(analyzer)
	scoring := analyzer.CaptureScoring()
	if w := s.feedbackWeights(); w != nil {
		analyzer.SetWeights(*w)
	}
	recommendations := analyzer.GenerateEnhancedRecommendationsFromStats(
		stats, analysis.DefaultThresholds(), 0, r.IncludeInactive)
	total := analyzer.CountStatusPartition().Total
	analyzer.RestoreScoring(scoring)
	release()

	// The filters are applied in bv's order, and each one drops a
	// recommendation whose issue is missing rather than keeping it — an
	// unresolvable recommendation cannot be acted on.
	// Allocated, never recommendations[:0]: with nothing to recommend that
	// slice is nil and encodes as null, where bv writes [].
	historical := v.asOf != nil
	claimsProven := s.claimsProven()
	filtered := make([]analysis.EnhancedPriorityRecommendation, 0, len(recommendations))
	for _, rec := range recommendations {
		if r.MinConfidence > 0 && rec.Confidence < r.MinConfidence {
			continue
		}
		issue, known := byID[rec.IssueID]
		if want := strings.TrimSpace(r.ByLabel); want != "" {
			if !known || !containsFold(issue.Labels, want) {
				continue
			}
		}
		if strings.TrimSpace(r.ByAssignee) != "" {
			if !known || issue.Assignee != r.ByAssignee {
				continue
			}
		}
		attachPriorityRecommendationAction(&rec.PriorityRecommendation, issue, known, historical, claimsProven)
		filtered = append(filtered, rec)
	}

	maxResults := 10
	if r.MaxResults > 0 {
		maxResults = r.MaxResults
	}
	if len(filtered) > maxResults {
		filtered = filtered[:maxResults]
	}

	// Counted after truncation, matching bv: the number describes what was
	// returned, not what was considered.
	highConfidence := 0
	for _, rec := range filtered {
		if rec.Confidence >= 0.7 {
			highConfidence++
		}
	}

	filters := map[string]any{"max_results": maxResults}
	if r.MinConfidence > 0 {
		filters["min_confidence"] = r.MinConfidence
	}
	if strings.TrimSpace(r.ByLabel) != "" {
		filters["by_label"] = r.ByLabel
	}
	if strings.TrimSpace(r.ByAssignee) != "" {
		filters["by_assignee"] = r.ByAssignee
	}

	return s.envelope(map[string]any{
		"recommendations":    filtered,
		"field_descriptions": analysis.DefaultFieldDescriptions(),
		"filters":            filters,
		"summary": map[string]any{
			"total_issues":    total,
			"recommendations": len(filtered),
			"high_confidence": highConfidence,
		},
	}, v.dataHash, v.scope, envelopeFull)
}

// containsFold reports whether a label equals want, ignoring case and the
// whitespace around it, as bv's --robot-by-label does.
func containsFold(values []string, want string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), want) {
			return true
		}
	}
	return false
}

// nextDegradation is one reason robot-next answered without a claim.
type nextDegradation struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Repair   string `json:"repair,omitempty"`
}

// nextDiagnosticPick is the top pick robot-next declined, for inspection.
type nextDiagnosticPick struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Score    float64  `json:"score"`
	Reasons  []string `json:"reasons"`
	Unblocks int      `json:"unblocks"`
}

// nextOutput is bv 0.25's robot-next payload, field for field, under vbx's
// envelope; next() adds the provenance vbx ports (provenance.go, ADR-023).
type nextOutput struct {
	GeneratedAt       string                `json:"generated_at"`
	DataHash          string                `json:"data_hash"`
	Actionable        bool                  `json:"actionable"`
	Phase2Ready       bool                  `json:"phase2_ready"`
	Status            analysis.MetricStatus `json:"status"`
	Message           string                `json:"message,omitempty"`
	ID                string                `json:"id,omitempty"`
	Title             string                `json:"title,omitempty"`
	Score             float64               `json:"score,omitempty"`
	Reasons           []string              `json:"reasons,omitempty"`
	Unblocks          int                   `json:"unblocks,omitempty"`
	DiagnosticTopPick *nextDiagnosticPick   `json:"diagnostic_top_pick,omitempty"`
	ClaimCmd          string                `json:"claim_command,omitempty"`
	ShowCmd           string                `json:"show_command,omitempty"`
	Actions           *model.IssueActions   `json:"actions,omitempty"`
	Degraded          []nextDegradation     `json:"degraded,omitempty"`
	UsageHints        []string              `json:"usage_hints,omitempty"`
}

func diagnosticFromPick(pick analysis.TopPick) *nextDiagnosticPick {
	return &nextDiagnosticPick{
		ID: pick.ID, Title: pick.Title, Score: pick.Score,
		Reasons: pick.Reasons, Unblocks: pick.Unblocks,
	}
}

// next returns the single bead that is safe to claim, with the command that
// claims it.
//
// This is `cmd/bv`'s handleRobotNext, which cannot be imported. Its gates run
// in bv's order, and each one that fails names itself in `degraded` with the
// pick it declined, because the repair differs:
//
//  1. the load is partial (source_authority_incomplete);
//  2. triage has no top pick at all (no_actionable_recommendation);
//  3. no top pick passes the claim gate (robot_next_claim_unsafe);
//  4. the metrics the score depends on are incomplete
//     (robot_next_metric_incomplete);
//  5. the bead has no live tracker route (live_action_route_unavailable) —
//     always the outcome in the app, which never resolves one (ADR-020).
//
// The claim command is the tracker's own `br update --claim`, from the bead's
// origin, never a string assembled here: bv 0.25 replaced the old
// `--status=in_progress` form with the atomic claim, and only a bead whose
// tracker advertises it gets one.
//
// A `label` in the request picks from the label's subgraph (scope.go), and
// only a labelled bead can be the pick. `not_ready_labels` and the
// workspace's triage feedback reach the ranking exactly as in triage
// (feedback.go).
func (s *Session) next(req []byte) ([]byte, error) {
	r, err := parseTriageRequest(req)
	if err != nil {
		return nil, err
	}
	v, err := s.view(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	g, err := s.graphScopeFor(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	plan, err := s.triagePlan(r, v, g)
	if err != nil {
		return nil, err
	}
	v = plan.view
	issues := plan.graph

	now := robotNow()
	// The full-source authority, not one rebuilt from the visible set: a
	// tombstoned blocker is resolved, and without its record it would read
	// as missing and withhold its dependents.
	readiness := s.readinessIndex()
	opts := plan.options(s, r)
	triage := analysis.ComputeTriageWithOptionsAndTime(issues, opts, now)

	// bv names the project's own retry wrapper in its hints only when it is
	// there to be run.
	actionableHint := "Use br ready --json plus the claim gate before mutating Beads state in crowded swarms."
	noActionableRepair := "Use br ready --json for authoritative claim candidates."
	if dir := s.projectDir(); dir != "" {
		if info, err := os.Stat(filepath.Join(dir, "scripts", "br_retry.sh")); err == nil && !info.IsDir() {
			actionableHint = "Use scripts/br_retry.sh actionable --json plus the claim gate before mutating Beads state in crowded swarms."
			noActionableRepair = "Use br ready --json or scripts/br_retry.sh actionable --json for authoritative claim candidates."
		}
	}

	hash := v.dataHash
	output := nextOutput{
		GeneratedAt: robotNow().UTC().Format(time.RFC3339),
		DataHash:    hash,
		Phase2Ready: triage.Meta.Phase2Ready,
		Status:      triage.Status,
		UsageHints: []string{
			actionableHint,
			"No claim_command is emitted unless the item is open, unblocked, unassigned, and triage metrics are ready.",
			"Inspect .status for skipped, timeout, or pending graph phases.",
		},
	}
	picks := triage.QuickRef.TopPicks

	// The top candidate robot-next declined: the first pick, or — when every
	// recommendation was withheld and there is no pick — the first
	// recommendation itself.
	topDiagnostic := func() *nextDiagnosticPick {
		if len(picks) > 0 {
			return diagnosticFromPick(picks[0])
		}
		if len(triage.Recommendations) > 0 {
			rec := triage.Recommendations[0]
			return &nextDiagnosticPick{
				ID: rec.ID, Title: rec.Title, Score: rec.Score,
				Reasons: rec.Reasons, Unblocks: len(rec.UnblocksIDs),
			}
		}
		return nil
	}

	if !s.claimsProven() {
		output.Message = "No claim command emitted because source authority is incomplete or stale"
		output.DiagnosticTopPick = topDiagnostic()
		output.Degraded = []nextDegradation{{
			Code: "source_authority_incomplete", Severity: "warning",
			Message: "Readiness is provisional; inspect source_authority for failed sources, dropped records, or stale fallback.",
			Repair:  "Restore or refresh the affected sources and rerun the command before claiming work.",
		}}
		return s.envelope(output, hash, v.scope, envelopeProvenance)
	}

	if len(picks) == 0 {
		output.Message = "No proven actionable item available"
		diag := topDiagnostic()
		output.DiagnosticTopPick = diag
		message := "No open, unblocked, unassigned non-epic recommendation passed the robot-next claimability filter."
		if diag != nil {
			byID := make(map[string]model.Issue, len(issues))
			for _, issue := range issues {
				byID[issue.ID] = issue
			}
			reasons := claimabilityReasons(diag.ID, byID, readiness, now)
			if issue, known := byID[diag.ID]; known {
				for _, notReady := range opts.NotReadyLabels {
					for _, label := range issue.Labels {
						if strings.EqualFold(strings.TrimSpace(label), notReady) {
							reasons = append(reasons, fmt.Sprintf("%s carries not-ready label %q", diag.ID, label))
						}
					}
				}
			}
			if len(reasons) > 0 {
				message = fmt.Sprintf("%s Top candidate %s withheld: %s.", message, diag.ID, strings.Join(reasons, "; "))
			}
		}
		output.Degraded = []nextDegradation{{
			Code:     "no_actionable_recommendation",
			Severity: "info",
			Message:  message,
			Repair:   noActionableRepair,
		}}
		return s.envelope(output, hash, v.scope, envelopeProvenance)
	}

	byID := make(map[string]model.Issue, len(issues))
	for _, issue := range issues {
		byID[issue.ID] = issue
	}

	diagnostic := diagnosticFromPick(picks[0])
	var top *analysis.TopPick
	var unsafeReasons []string
	for i := range picks {
		reasons := claimabilityReasons(picks[i].ID, byID, readiness, now)
		if len(reasons) == 0 {
			top = &picks[i]
			break
		}
		if len(unsafeReasons) == 0 {
			unsafeReasons = reasons
		}
	}
	if top == nil {
		output.Message = "No claim command emitted because the top recommendation was not claim-safe"
		output.DiagnosticTopPick = diagnostic
		output.Degraded = []nextDegradation{{
			Code:     "robot_next_claim_unsafe",
			Severity: "warning",
			Message:  strings.Join(unsafeReasons, "; "),
			Repair:   "Use the authoritative Beads actionable queue plus claim gate before claiming work.",
		}}
		return s.envelope(output, hash, v.scope, envelopeProvenance)
	}

	if reasons := triage.Status.ClaimUnsafeReasons(); len(reasons) > 0 {
		output.Message = "No claim command emitted because triage metrics were incomplete"
		output.DiagnosticTopPick = diagnostic
		output.Degraded = []nextDegradation{{
			Code:     "robot_next_metric_incomplete",
			Severity: "warning",
			Message:  strings.Join(reasons, "; "),
			Repair:   "Retry bv --robot-next after graph metrics are available, or use the authoritative Beads actionable queue plus claim gate.",
		}}
		return s.envelope(output, hash, v.scope, envelopeProvenance)
	}

	actions := byID[top.ID].Actions(true)
	output.Actions = &actions
	if actions.Show != nil {
		output.ShowCmd = actions.Show.Shell
	}
	if actions.Claim == nil {
		output.Message = "No claim command emitted: " + actions.UnavailableReason
		output.DiagnosticTopPick = diagnostic
		output.Degraded = []nextDegradation{{
			Code: "live_action_route_unavailable", Severity: "info",
			Message: actions.UnavailableReason,
		}}
		return s.envelope(output, hash, v.scope, envelopeProvenance)
	}

	output.Actionable = true
	output.ID = top.ID
	output.Title = top.Title
	output.Score = top.Score
	output.Reasons = top.Reasons
	output.Unblocks = top.Unblocks
	output.ClaimCmd = actions.Claim.Shell
	return s.envelope(output, hash, v.scope, envelopeProvenance)
}

// claimabilityReasons lists why a bead cannot be claimed, in bv's order — an
// empty list means it can.
func claimabilityReasons(
	id string, byID map[string]model.Issue, readiness *model.ReadinessIndex, now time.Time,
) []string {
	issue, known := byID[id]
	if !known {
		return []string{fmt.Sprintf("%s is absent from loaded Beads records", id)}
	}

	var reasons []string
	if !strings.EqualFold(strings.TrimSpace(string(issue.Status)), string(model.StatusOpen)) {
		reasons = append(reasons, fmt.Sprintf("%s status is %q", id, issue.Status))
	}
	if strings.EqualFold(strings.TrimSpace(string(issue.IssueType)), string(model.TypeEpic)) {
		reasons = append(reasons, fmt.Sprintf("%s is an epic", id))
	}
	if assignee := strings.TrimSpace(issue.Assignee); assignee != "" {
		reasons = append(reasons, fmt.Sprintf("%s is already assigned to %s", id, assignee))
	}
	if issue.Ephemeral {
		reasons = append(reasons, fmt.Sprintf("%s is ephemeral", id))
	}
	if issue.Pinned {
		reasons = append(reasons, fmt.Sprintf("%s is pinned", id))
	}
	if issue.IsTemplate {
		reasons = append(reasons, fmt.Sprintf("%s is a template", id))
	}
	// A future defer_until withholds the bead, exactly as `br ready` hides it.
	if issue.IsDeferredAt(now) {
		reasons = append(reasons, fmt.Sprintf("%s is deferred until %s",
			id, issue.DeferUntil.UTC().Format(time.RFC3339)))
	}
	if blockers := readiness.Blockers(issue.ID); len(blockers) > 0 {
		reasons = append(reasons,
			fmt.Sprintf("%s is blocked by %s", id, strings.Join(blockers, ", ")))
	}
	if readiness.DependencyState(issue.ID) == model.DependenciesUnknown {
		reasons = append(reasons, "dependency authority is missing or unresolved")
	}
	if readiness.HasOpenChildren(issue.ID) {
		reasons = append(reasons, "parent still has open children")
	}
	return reasons
}

// insights reports the deep graph metrics.
func (s *Session) insights(req []byte) ([]byte, error) {
	var r struct {
		Limit int `json:"limit"`
		// IncludeInactive is bv's --robot-include-inactive: closed beads
		// stay eligible for the insight lists.
		IncludeInactive bool `json:"include_inactive"`
		scopeRequest
	}
	if err := decodeInto(req, &r); err != nil {
		return nil, err
	}
	limit := r.Limit
	if limit <= 0 {
		limit = 200
	}

	// Under a scope the metrics are the scoped set's, analysed afresh.
	v, err := s.view(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	// bv v0.27.0 analyses the graph the scope selected from (GraphIssues,
	// GraphAnalyzer), and under a recipe reports only the recipe's picks.
	g, err := s.graphScopeFor(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	analyzer, stats := v.analyzer, v.stats
	if v.scoped() {
		analyzer, stats = s.analyseGraph(g)
	}
	if analyzer == nil || stats == nil {
		return nil, fmt.Errorf("session has no analysis")
	}
	stats.WaitForPhase2()

	floats := func(m map[string]float64) map[string]float64 {
		if !g.recipe || g.candidates == nil {
			return m
		}
		kept := make(map[string]float64, len(g.candidates))
		for id, value := range m {
			if g.candidates[id] {
				kept[id] = value
			}
		}
		return kept
	}
	ints := func(m map[string]int) map[string]int {
		if !g.recipe || g.candidates == nil {
			return m
		}
		kept := make(map[string]int, len(g.candidates))
		for id, value := range m {
			if g.candidates[id] {
				kept[id] = value
			}
		}
		return kept
	}
	ids := func(in []string) []string {
		if !g.recipe || g.candidates == nil {
			return in
		}
		kept := make([]string, 0, len(in))
		for _, id := range in {
			if g.candidates[id] {
				kept = append(kept, id)
			}
		}
		return kept
	}

	riskScore, highRisk := insightsRisk(g, analyzer, stats)

	// --robot-include-inactive reports these five over the whole graph, the
	// closed beads that only connect the open work included.
	betweenness, coreNumber := stats.ActiveBetweenness(), stats.ActiveCoreNumber()
	articulation := stats.ActiveArticulationPoints()
	criticalPath, slack := stats.ActiveCriticalPathScore(), stats.ActiveSlack()
	if r.IncludeInactive {
		betweenness, coreNumber = stats.Betweenness(), stats.CoreNumber()
		articulation = stats.ArticulationPoints()
		criticalPath, slack = stats.CriticalPathScore(), stats.Slack()
	}

	fullStats := map[string]any{
		// The key names differ from the accessor names, which is bv's
		// choice and therefore ours. Betweenness, core number and
		// articulation points are the active subgraph's (bv v0.27.0), and
		// so are critical path and slack (v0.28.0): the open work, without
		// the closed beads that only connect it.
		"pagerank":            limitFloatMap(floats(stats.PageRank()), limit),
		"betweenness":         limitFloatMap(floats(betweenness), limit),
		"eigenvector":         limitFloatMap(floats(stats.Eigenvector()), limit),
		"hubs":                limitFloatMap(floats(stats.Hubs()), limit),
		"authorities":         limitFloatMap(floats(stats.Authorities()), limit),
		"critical_path_score": limitFloatMap(floats(criticalPath), limit),
		"core_number":         limitIntMap(ints(coreNumber), limit),
		"slack":               limitFloatMap(floats(slack), limit),
		"articulation_points": limitSlice(ids(articulation), limit),
	}
	// bv v0.29.0 adds each open candidate's operational risk; bv omits the
	// map when it is empty.
	if len(riskScore) > 0 {
		fullStats["risk_score"] = limitFloatMap(riskScore, limit)
	}
	payload := map[string]any{
		"insights":   analyzer.GenerateScopedInsights(stats, 50, r.IncludeInactive),
		"status":     stats.Status(),
		"full_stats": fullStats,
	}
	if len(highRisk) > 0 {
		payload["high_risk"] = highRisk
	}
	// bv's advanced_insights carries the collateral-ranked cycle cuts
	// (cycle_break). Its live-tracker actions are only ever attached by
	// bv's own gate, which vbx does not run: the app shows the cut, never a
	// command to run (ADR-020).
	if adv := analyzer.GenerateAdvancedInsightsFromStats(stats, analysis.DefaultAdvancedInsightsConfig()); adv != nil {
		if adv.ParallelGain != nil {
			// Measured wall time is not reproducible.
			adv.ParallelGain.Status.DurationMs = 0
		}
		payload["advanced_insights"] = adv
	}
	return s.envelope(payload, v.dataHash, v.scope, envelopeFull)
}

// insightsRiskItem is one entry of insights' high_risk, as bv v0.29.0 lists it.
type insightsRiskItem struct {
	IssueID string `json:"issue_id"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	analysis.RiskSignals
}

// insightsRisk is bv v0.29.0's operational risk for --robot-insights: the
// composite risk of every open, active candidate of the scope's graph, and
// the ten riskiest with their signals. Risk is computed over the whole graph,
// with its readiness, and only reported for the candidates.
func insightsRisk(g graphScope, analyzer *analysis.Analyzer, stats *analysis.GraphStats) (map[string]float64, []insightsRiskItem) {
	byID := make(map[string]model.Issue, len(g.issues))
	for _, issue := range g.issues {
		byID[issue.ID] = issue
	}
	raw := analysis.ComputeAllRiskSignalsWithReadiness(byID, stats, analyzer.Readiness(), robotNow())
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
			high = append(high, insightsRiskItem{
				IssueID: issue.ID, Title: issue.Title, Status: string(issue.Status),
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
	if len(high) > 10 {
		high = high[:10]
	}
	return scores, high
}

// limitFloatMap keeps the highest-valued entries.
//
// Ties break on key, so two runs over identical data produce identical output
// — which the parity harness depends on.
func limitFloatMap(values map[string]float64, limit int) map[string]float64 {
	if len(values) <= limit {
		return values
	}
	type entry struct {
		key   string
		value float64
	}
	entries := make([]entry, 0, len(values))
	for key, value := range values {
		entries = append(entries, entry{key, value})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].value != entries[j].value {
			return entries[i].value > entries[j].value
		}
		return entries[i].key < entries[j].key
	})
	out := make(map[string]float64, limit)
	for _, e := range entries[:limit] {
		out[e.key] = e.value
	}
	return out
}

func limitIntMap(values map[string]int, limit int) map[string]int {
	if len(values) <= limit {
		return values
	}
	type entry struct {
		key   string
		value int
	}
	entries := make([]entry, 0, len(values))
	for key, value := range values {
		entries = append(entries, entry{key, value})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].value != entries[j].value {
			return entries[i].value > entries[j].value
		}
		return entries[i].key < entries[j].key
	})
	out := make(map[string]int, limit)
	for _, e := range entries[:limit] {
		out[e.key] = e.value
	}
	return out
}

// limitSlice keeps the first limit values. A graph with no articulation
// points stays null rather than becoming [], because bv's insights writes it
// that way — the empty selection of an unknown label is where it shows.
func limitSlice(values []string, limit int) []string {
	if len(values) <= limit {
		return values
	}
	return values[:limit]
}

// graphExport renders the dependency graph in bv's export formats.
func (s *Session) graphExport(req []byte) ([]byte, error) {
	var r struct {
		Format string `json:"format"`
		Root   string `json:"root"`
		Depth  int    `json:"depth"`
		// NotReadyLabels is bv's opt-in not-ready label-class
		// (--robot-not-ready-labels): a labelled bead is no longer claimable.
		NotReadyLabels string `json:"not_ready_labels"`
		scopeRequest
	}
	if err := decodeInto(req, &r); err != nil {
		return nil, err
	}

	// The label is a scope (scope.go), never passed to the exporter: the view
	// already selected the label subgraph, and ExportGraph's own label filter
	// keeps only the labelled beads, which erases their dependency context.
	// A recipe is a scope too, and bv names only the label in
	// filters_applied.
	v, err := s.view(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	if v.analyzer == nil {
		return nil, fmt.Errorf("session has no analyzer")
	}
	// bv computes the graph's statistics synchronously, so every node carries
	// its PageRank. Phase 2 runs in the background here: exported before it
	// finishes, a node has none (vbx-h61l).
	if v.stats != nil {
		v.stats.WaitForPhase2()
	}

	format := export.GraphExportFormat(strings.ToLower(strings.TrimSpace(r.Format)))
	switch format {
	case "dot", "mermaid":
		// Kept as given.
	default:
		// Anything unrecognised falls back to JSON, as bv does.
		format = "json"
	}

	issues, stats := v.issues, v.stats
	if r.Root != "" {
		// bv exports the root's neighbourhood and analyses that, so every
		// node's metrics are the subgraph's own, and hashes it.
		if !v.graphRootInScope(r.Root) || !hasIssue(issues, r.Root) {
			return nil, errRootNotFound(r.Root)
		}
		issues = neighbourhoodSubgraph(issues, r.Root, r.Depth)
		v = v.withGraphRoot(r.Root, issues)
		_, stats = s.analyse(issues, s.readinessIndex(), v.candidates)
		stats.WaitForPhase2()
	}

	dataHash := v.dataHash
	result, err := export.ExportGraph(issues, stats, export.GraphExportConfig{
		Format:   format,
		Root:     r.Root,
		Depth:    r.Depth,
		DataHash: dataHash,
		// bv v0.28.0 marks each node actionable from the full source's
		// readiness at the pinned clock, and leaves the mark out while the
		// source's claims are unproven.
		Readiness:          s.readinessWithLabels(r.NotReadyLabels),
		ReferenceNow:       robotNow(),
		SuppressActionable: !s.claimsProven(),
	})
	if err != nil {
		return nil, fmt.Errorf("exporting the graph: %w", err)
	}
	if r.Label != "" {
		if result.FiltersApplied == nil {
			result.FiltersApplied = make(map[string]string)
		}
		result.FiltersApplied["label"] = r.Label
	}
	// bv writes data_hash from its envelope, so it is there even when the
	// exporter returns an empty graph — an unknown label — and leaves it unset.
	result.DataHash = dataHash
	return s.envelope(result, dataHash, v.scope, envelopeFull)
}
