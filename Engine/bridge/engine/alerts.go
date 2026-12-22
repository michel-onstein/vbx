package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/baseline"
	"github.com/Dicklesworthstone/beads_viewer/pkg/drift"
)

// Alerts and drift.
//
// bv has no alert engine in `pkg/analysis` — `analysis.Alert` is declared and
// never populated. Alerts are drift alerts: `pkg/drift` compares two baselines
// and emits them. What `cmd/bv` adds is the assembly, reproduced here.
//
// The one part worth naming is what happens with no saved baseline. bv builds
// the current stats and compares them *against themselves*, which sounds
// pointless but is not: the checks that read the issue list rather than the
// baseline delta — staleness, blocking cascades — still fire. Without a
// baseline you get the issue-derived alerts; with one, you also get the deltas.

// errNoProjectDir is why a report or write that lives under the project
// directory is unavailable: the session has no such directory.
var errNoProjectDir = errors.New(
	"the opened data file is not inside a .beads directory, so it has no project directory")

// projectDir is the directory the workspace's `.bv` configuration lives in.
//
// The source is the beads file, so the project root is its grandparent:
// `<project>/.beads/issues.jsonl`. A workspace's source is
// `<root>/.bv/workspace.yaml`, whose grandparent is the root as well. A data
// file opened from anywhere else — `exports/issues.jsonl` — has no project
// directory: its grandparent is somebody else's directory, and recipes, a
// baseline, a search index or sprints read from or written there would belong
// to another workspace. "" means none; callers report errNoProjectDir.
func (s *Session) projectDir() string {
	s.mu.RLock()
	source, kind := s.source, s.kind
	s.mu.RUnlock()
	return projectDirOf(source, kind)
}

func projectDirOf(source, kind string) string {
	if source == "" {
		return ""
	}
	parent := filepath.Dir(source)
	want := ".beads"
	if kind == "workspace" {
		want = ".bv"
	}
	if filepath.Base(parent) != want {
		return ""
	}
	return filepath.Dir(parent)
}

// topMetricItems takes the highest-scoring entries of a metric map.
//
// Ties break on id so a saved baseline is reproducible; bv sorts by value
// alone, which leaves equal values in map order and makes two baselines of
// identical data differ.
func topMetricItems(m map[string]float64, limit int) []baseline.MetricItem {
	if len(m) == 0 {
		return nil
	}
	items := make([]baseline.MetricItem, 0, len(m))
	for id, value := range m {
		items = append(items, baseline.MetricItem{ID: id, Value: value})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Value != items[j].Value {
			return items[i].Value > items[j].Value
		}
		return items[i].ID < items[j].ID
	})
	if len(items) > limit {
		items = items[:limit]
	}
	return items
}

type alertsRequest struct {
	Severity string `json:"severity"`
	Type     string `json:"type"`
	// AlertLabel is bv's --alert-label: a filter on the alerts computed.
	AlertLabel string `json:"alert_label"`
	// MaxResults is bv's --robot-max-results: the alerts kept, after the
	// filters. Zero keeps them all.
	MaxResults int `json:"max_results"`
	// The scope is bv's global --label and --recipe (scope.go): it changes
	// the issue set the alerts are computed over. bv applies the scope and
	// --alert-label both when both are given.
	scopeRequest
}

// alerts compares the workspace against its saved baseline, if any.
func (s *Session) alerts(req []byte) ([]byte, error) {
	var r alertsRequest
	if err := decodeInto(req, &r); err != nil {
		return nil, err
	}

	v, err := s.view(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	run, err := s.computeDrift(r.scopeRequest, false)
	if err != nil {
		return nil, err
	}

	filtered := filterAlerts(run.result.Alerts, r)
	if r.MaxResults > 0 && len(filtered) > r.MaxResults {
		filtered = filtered[:r.MaxResults]
	}
	critical, warning, info := countSeverities(filtered)

	// bv's robot envelope sits at the top level beside the alerts, as it does
	// in bv's own payload (vbx-6su).
	payload := map[string]any{
		"alerts":       filtered,
		"has_baseline": run.hasBaseline,
		"baseline":     run.info,
		"summary": map[string]any{
			"total":    len(filtered),
			"critical": critical,
			"warning":  warning,
			"info":     info,
		},
	}
	if len(run.result.SkippedChecks) > 0 {
		payload["skipped_checks"] = run.result.SkippedChecks
	}
	return s.envelope(payload, v.dataHash, v.scope, envelopeFull)
}

// driftRun is a drift calculation and what it was measured against.
type driftRun struct {
	result      *drift.Result
	hasBaseline bool
	// saved is the baseline compared against, nil without one.
	saved *baseline.Baseline
	// info is the alerts payload's description of it.
	info map[string]any
}

// noBaselineScopeSkip is the check bv records when the saved baseline was
// taken under another scope than the one asked for.
var noBaselineScopeSkip = drift.SkippedCheck{
	Type:   drift.AlertType("baseline_scope_mismatch"),
	Reason: "saved baseline scope does not match active CLI scope; aggregate baseline deltas skipped",
}

// computeDrift runs the drift calculator over a scope against the saved
// baseline, as bv 0.27's --robot-alerts and --check-drift do.
//
// The scope is bv's graph and candidates (graphscope.go): the topology the
// label and recipe selected from, with only the selection reportable. Without
// a baseline the current stats are compared with themselves, and the
// issue-derived checks still fire. strict is --check-drift's rule: no baseline
// is an error, where alerts carries on.
//
// bv 0.27 also compares the beads file with a beads.db beside it
// (source_inconsistency) and attaches those findings to the calculator
// (attachSourceDiffsForContext). That reads `internal/datasource`, which a
// dependent module cannot import, and vbx reads exactly one source; the alert
// is therefore never raised. See BUGS.md, 2026-12-19.
func (s *Session) computeDrift(sc scopeRequest, strict bool) (*driftRun, error) {
	return s.computeDriftNarrowed(sc, strict, nil, nil)
}

// computeDriftNarrowed is computeDrift with one more step: narrow, when
// non-nil, adjusts the graph scope before the drift is measured. Triage's
// --graph-root uses it to narrow the candidates to the root's subtree, as
// bv's handleRobotTriage narrows ctx.CandidateIDs before it attaches alerts.
// weights, when non-nil, are the factor weights the analyzer ranks with:
// --agent-brief hands bv's drift an analyzer that carries the feedback's.
func (s *Session) computeDriftNarrowed(
	sc scopeRequest, strict bool, narrow func(graphScope) graphScope, weights *analysis.Weights,
) (*driftRun, error) {
	dir := s.projectDir()
	if dir == "" {
		return nil, errNoProjectDir
	}

	config, err := drift.LoadConfig(dir)
	if err != nil || config == nil {
		// A missing or unreadable drift.yaml means defaults, not failure.
		config = drift.DefaultConfig()
	}

	issues, _, stats := s.snapshot()
	readiness := s.readinessIndex()
	g, err := s.graphScopeOf(issues, readiness, stats, sc)
	if err != nil {
		return nil, err
	}
	if narrow != nil {
		g = narrow(g)
	}
	analyzer := g.analyzer(readiness)
	if weights != nil {
		analyzer.SetWeights(*weights)
	}
	graphStats := analyzer.Analyze()
	measures := measureScope(g, analyzer, &graphStats)

	scope := s.baselineScope(sc)
	current := &baseline.Baseline{Stats: measures.stats, Cycles: measures.cycles, Scope: scope}
	previous := &baseline.Baseline{Stats: measures.stats, Scope: scope}
	run := &driftRun{}
	scopeMismatch := false

	path := baseline.DefaultPath(dir)
	if baseline.Exists(path) {
		saved, lerr := baseline.Load(path)
		if lerr != nil || saved == nil {
			if strict {
				return nil, fmt.Errorf("Error loading baseline: %v", lerr)
			}
		} else {
			previous = saved
			run.saved = saved
			run.hasBaseline = true
			current.TopMetrics = measures.top
			run.info = map[string]any{
				"created_at":     saved.CreatedAt,
				"commit_sha":     saved.CommitSHA,
				"commit_message": saved.CommitMessage,
				"branch":         saved.Branch,
				"description":    saved.Description,
			}
			scopeMismatch = !saved.MatchesScope(valueOr(scope))
		}
	} else if strict {
		return nil, fmt.Errorf("%s", noBaselineError)
	}

	calculator := drift.NewCalculator(previous, current, config)
	calculator.SetNow(analyzer.Now())
	calculator.SetIssues(g.issues)
	if !calculator.ReuseAnalyzer(analyzer) {
		return nil, fmt.Errorf("preparing drift: issue rows do not match the scoped analyzer")
	}
	run.result = calculator.Calculate()
	if view, err := s.view(sc); err == nil {
		gateDriftAlertActions(run.result, view.asOf != nil, s.claimsProven())
	}
	if scopeMismatch {
		run.result.SkippedChecks = append(run.result.SkippedChecks, noBaselineScopeSkip)
	}
	return run, nil
}

// gateDriftAlertActions is bv v0.30.0's function of the same name
// (cmd/bv/robot_registry.go): it withholds the verified tracker commands
// attached to drift alerts, with the reason, when the data is a historical
// snapshot or its claim authority is unproven. A snapshot is read-only for
// every alert that carries or implies a command; unproven authority withholds
// the mutating alert types only.
func gateDriftAlertActions(res *drift.Result, historical, claimsProven bool) {
	if res == nil || len(res.Alerts) == 0 || (!historical && claimsProven) {
		return
	}
	for i := range res.Alerts {
		al := &res.Alerts[i]
		if historical {
			if al.Action != nil || al.ActionCommand != "" || drift.IsMutatingAlertType(al.Type) ||
				al.Type == drift.AlertStaleIssue || al.Type == drift.AlertAbandonedClaim {
				al.Action = nil
				al.ActionCommand = ""
				al.ActionUnavailableReason = "historical snapshot is read-only"
			}
			continue
		}
		if drift.IsMutatingAlertType(al.Type) {
			al.Action = nil
			al.ActionCommand = ""
			al.ActionUnavailableReason = "source authority is incomplete or stale"
		}
	}
}

// valueOr dereferences a baseline scope, the zero scope when nil.
func valueOr(scope *baseline.BaselineScope) baseline.BaselineScope {
	if scope == nil {
		return baseline.BaselineScope{}
	}
	return *scope
}

// filterAlerts applies the severity, type and label filters.
func filterAlerts(alerts []drift.Alert, r alertsRequest) []drift.Alert {
	out := make([]drift.Alert, 0, len(alerts))
	for _, alert := range alerts {
		if r.Severity != "" && string(alert.Severity) != r.Severity {
			continue
		}
		if r.Type != "" && string(alert.Type) != r.Type {
			continue
		}
		if !alertMatchesLabel(alert, r.AlertLabel) {
			continue
		}
		out = append(out, alert)
	}
	return out
}

// alertMatchesLabel is bv 0.26.0's --alert-label rule, from the robot-alerts
// handler in cmd/bv/robot_registry.go, which exports no function for it.
//
// A blank label keeps everything. Otherwise, case-insensitively and after
// trimming, an alert matches when one of its issue's labels equals the label,
// when its own label equals it, or when a detail line contains it. An alert
// naming no label and no matching detail — a workspace-wide one, a new cycle or
// a density jump — is dropped, so an unknown label returns no alerts at all.
func alertMatchesLabel(alert drift.Alert, label string) bool {
	want := strings.ToLower(strings.TrimSpace(label))
	if want == "" {
		return true
	}
	for _, l := range alert.Labels {
		if strings.ToLower(l) == want {
			return true
		}
	}
	if alert.Label != "" && strings.ToLower(alert.Label) == want {
		return true
	}
	for _, detail := range alert.Details {
		if strings.Contains(strings.ToLower(detail), want) {
			return true
		}
	}
	return false
}

func countSeverities(alerts []drift.Alert) (critical, warning, info int) {
	for _, alert := range alerts {
		switch alert.Severity {
		case drift.SeverityCritical:
			critical++
		case drift.SeverityWarning:
			warning++
		default:
			info++
		}
	}
	return
}

// noBaselineError is bv's stderr when --check-drift finds no baseline, both
// lines of it.
const noBaselineError = "Error: No baseline found.\n" +
	"Create one with: bv --save-baseline \"description\""

// driftPayload is bv 0.27's --check-drift --robot-drift (the robot-drift
// handler in cmd/bv/robot_registry.go), over the request's scope.
//
// It is the alerts computation (computeDrift) with three differences that are
// bv's:
//
//   - A missing baseline is an error, bv's text, which vbx-cli prints as bv
//     does; --robot-alerts carries on without one.
//   - The filters --severity, --alert-type, --alert-label and
//     --robot-max-results act on the alerts together, and the counts and the
//     verdict (has_drift, exit_code) are recomputed from what is left.
//   - The payload is the robot envelope, the verdict, the exit code bv exits
//     with, and the baseline's creation time and commit.
func (s *Session) driftPayload(req []byte) ([]byte, error) {
	var r alertsRequest
	if err := decodeInto(req, &r); err != nil {
		return nil, err
	}
	v, err := s.view(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	run, err := s.computeDrift(r.scopeRequest, true)
	if err != nil {
		return nil, err
	}
	result := run.result

	if r.Severity != "" || r.Type != "" || strings.TrimSpace(r.AlertLabel) != "" || r.MaxResults > 0 {
		filtered := filterAlerts(result.Alerts, r)
		if r.MaxResults > 0 && len(filtered) > r.MaxResults {
			filtered = filtered[:r.MaxResults]
		}
		result.Alerts = filtered
		result.CriticalCount, result.WarningCount, result.InfoCount = countSeverities(filtered)
		result.HasDrift = result.CriticalCount > 0 || result.WarningCount > 0
	}
	alerts := result.Alerts
	if alerts == nil {
		alerts = []drift.Alert{}
	}

	baselineInfo := map[string]any{"created_at": run.saved.CreatedAt.Format(time.RFC3339)}
	if run.saved.CommitSHA != "" {
		baselineInfo["commit_sha"] = run.saved.CommitSHA
	}
	payload := map[string]any{
		"has_drift": result.HasDrift,
		"exit_code": result.ExitCode(),
		"summary": map[string]any{
			"total":    len(alerts),
			"critical": result.CriticalCount,
			"warning":  result.WarningCount,
			"info":     result.InfoCount,
		},
		"alerts":   alerts,
		"baseline": baselineInfo,
	}
	if len(result.SkippedChecks) > 0 {
		payload["skipped_checks"] = result.SkippedChecks
	}
	return s.envelope(payload, v.dataHash, v.scope, envelopeFull)
}

type baselineRequest struct {
	Description string `json:"description"`
}

// saveBaseline records the current graph as the point future drift is measured
// from.
func (s *Session) saveBaseline(req []byte) ([]byte, error) {
	var r baselineRequest
	if err := decodeInto(req, &r); err != nil {
		return nil, err
	}

	dir := s.projectDir()
	if dir == "" {
		return nil, errNoProjectDir
	}

	// bv 0.27 saves what its drift check later measures: the scope's graph
	// analysed synchronously (the top metrics are Phase 2's, and a baseline
	// saved before it finished would record none, so every later drift check
	// would report each bead as having entered the PageRank top), the status
	// counts from the analyzer's dependency-aware partition, and the
	// betweenness of the active subgraph. vbx saves the whole workspace.
	issues, _, stats := s.snapshot()
	readiness := s.readinessIndex()
	g, err := s.graphScopeOf(issues, readiness, stats, scopeRequest{})
	if err != nil {
		return nil, err
	}
	analyzer := g.analyzer(readiness)
	analysed := analyzer.Analyze()
	measures := measureScope(g, analyzer, &analysed)

	// Not baseline.New: it runs `git` in the process's working directory,
	// which is neither the workspace nor allowed in the app (vbx-6s8).
	saved := newWorkspaceBaseline(dir, measures.stats, measures.top, measures.cycles, r.Description)
	saved.Scope = s.baselineScope(scopeRequest{})
	path := baseline.DefaultPath(dir)
	if err := saved.Save(path); err != nil {
		return nil, fmt.Errorf("saving baseline to %s: %w", path, err)
	}

	// `exists` is stated rather than implied: the response shares its shape
	// with baseline_info, and a caller decoding it would otherwise read the
	// baseline it just wrote as absent.
	return json.Marshal(map[string]any{
		"exists":         true,
		"path":           path,
		"created_at":     saved.CreatedAt,
		"description":    saved.Description,
		"commit_sha":     saved.CommitSHA,
		"commit_message": saved.CommitMessage,
		"branch":         saved.Branch,
		"summary":        saved.Summary(),
		"stats":          saved.Stats,
		// bv's --save-baseline output, word for word, which vbx-cli prints —
		// less the final newline, which its print adds back.
		"message": strings.TrimSuffix(
			fmt.Sprintf("Baseline saved to %s\n", path)+saved.Summary(), "\n"),
	})
}

// baselineInfo describes the saved baseline, if there is one.
func (s *Session) baselineInfo() ([]byte, error) {
	dir := s.projectDir()
	if dir == "" {
		return nil, errNoProjectDir
	}
	path := baseline.DefaultPath(dir)

	if !baseline.Exists(path) {
		// Not an error: having no baseline yet is the normal starting state,
		// and the UI offers to create one.
		return json.Marshal(map[string]any{"exists": false, "path": path})
	}
	saved, err := baseline.Load(path)
	if err != nil {
		return nil, fmt.Errorf("reading baseline at %s: %w", path, err)
	}
	return json.Marshal(map[string]any{
		"exists":         true,
		"path":           path,
		"created_at":     saved.CreatedAt,
		"commit_sha":     saved.CommitSHA,
		"commit_message": saved.CommitMessage,
		"branch":         saved.Branch,
		"description":    saved.Description,
		"summary":        saved.Summary(),
		"stats":          saved.Stats,
	})
}

// mergeDriftAlerts is bv v0.30.0's attachDriftAlertsToTriage
// (cmd/bv/robot_registry.go): it appends the full drift alerts — stale_issue,
// blocking_cascade, high_impact_unblock and the rest — to the alerts triage
// already carries, skipping a velocity_drop triage has, an abandoned_claim it
// already names, and any alert it holds word for word.
func mergeDriftAlerts(triage *analysis.TriageResult, drifted []drift.Alert) {
	if len(drifted) == 0 {
		return
	}
	seenExact := make(map[string]bool, len(triage.Alerts))
	seenTypeIssue := make(map[string]bool, len(triage.Alerts))
	hasType := make(map[string]bool, len(triage.Alerts))
	exactKey := func(a analysis.Alert) string {
		return a.Type + "\x00" + a.IssueID + "\x00" + strings.Join(a.IssueIDs, ",") + "\x00" + a.Message
	}
	for _, existing := range triage.Alerts {
		hasType[existing.Type] = true
		if existing.IssueID != "" {
			seenTypeIssue[existing.Type+"\x00"+existing.IssueID] = true
		}
		for _, id := range existing.IssueIDs {
			if id != "" {
				seenTypeIssue[existing.Type+"\x00"+id] = true
			}
		}
		seenExact[exactKey(existing)] = true
	}
	for _, da := range drifted {
		alertType := string(da.Type)
		if da.Type == drift.AlertVelocityDrop && hasType["velocity_drop"] {
			continue
		}
		if da.Type == drift.AlertAbandonedClaim && seenTypeIssue[alertType+"\x00"+da.IssueID] {
			continue
		}
		mapped := analysis.Alert{
			Type:                    alertType,
			Severity:                string(da.Severity),
			Message:                 da.Message,
			IssueID:                 da.IssueID,
			SuggestedAction:         da.SuggestedAction,
			Action:                  da.Action,
			ActionCommand:           da.ActionCommand,
			ActionUnavailableReason: da.ActionUnavailableReason,
		}
		if da.RelatedIssueID != "" {
			if da.IssueID != "" {
				mapped.IssueIDs = []string{da.IssueID, da.RelatedIssueID}
			} else {
				mapped.IssueIDs = []string{da.RelatedIssueID}
			}
		}
		key := exactKey(mapped)
		if seenExact[key] {
			continue
		}
		seenExact[key] = true
		if da.IssueID != "" {
			seenTypeIssue[alertType+"\x00"+da.IssueID] = true
		}
		for _, id := range mapped.IssueIDs {
			if id != "" {
				seenTypeIssue[alertType+"\x00"+id] = true
			}
		}
		hasType[alertType] = true
		triage.Alerts = append(triage.Alerts, mapped)
	}
}
