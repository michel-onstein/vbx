package engine

import (
	"encoding/json"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/Dicklesworthstone/beads_viewer/pkg/baseline"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// vbx-9gl: --robot-forecast, --robot-diff and --robot-drift answer over bv
// 0.25.2's --label/--recipe scope, in bv's shapes. vbx-cli used to refuse
// either flag with them; before that it answered over every bead. Expected
// values are bv 0.25.2's over the same input at the pinned clock.

type forecastShape struct {
	scopeEnvelope
	Agents        int               `json:"agents"`
	ForecastCount int               `json:"forecast_count"`
	Filters       map[string]string `json:"filters"`
	Forecasts     []struct {
		IssueID          string  `json:"issue_id"`
		EstimatedMinutes int     `json:"estimated_minutes"`
		EstimatedDays    float64 `json:"estimated_days"`
		ETADate          string  `json:"eta_date"`
	} `json:"forecasts"`
	Summary *struct {
		TotalMinutes int `json:"total_minutes"`
	} `json:"summary"`
}

func forecastIDs(f forecastShape) string {
	ids := make([]string, 0, len(f.Forecasts))
	for _, forecast := range f.Forecasts {
		ids = append(ids, forecast.IssueID)
	}
	return strings.Join(ids, ",")
}

func TestForecastAnswersOverTheScope(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)

	// Every open bead, the closed ones skipped, with bv's summary.
	all := call[forecastShape](t, s, "forecast", map[string]any{"target": "all"})
	// bv v0.27.0 orders them by ETA, then id.
	if forecastIDs(all) != "vbx-14,vbx-10,vbx-13,vbx-8,vbx-16,vbx-9,vbx-17,vbx-4,vbx-3,"+
		"vbx-11,vbx-18,vbx-5,vbx-12,vbx-7,vbx-6" || all.ForecastCount != 15 ||
		all.Summary == nil || all.Summary.TotalMinutes != 15981 {
		t.Errorf("forecast all = %s (%d), summary %+v", forecastIDs(all), all.ForecastCount, all.Summary)
	}
	if all.Scope != nil || !strings.HasPrefix(all.DataHash, "0e588914e7e6") ||
		all.ScopeHash != "b842f61fdc87b64f9c2229511945c02e363ef6351ee6cc0fc7e9561421fa90ce" {
		t.Errorf("forecast all envelope = %+v", all.scopeEnvelope)
	}

	// Under a label, only its beads are forecast; the envelope carries the
	// unscoped data hash (bv v0.27.0) and a scope_hash naming the label.
	engine := call[forecastShape](t, s, "forecast", map[string]any{"target": "all", "label": "engine"})
	if forecastIDs(engine) != "vbx-10,vbx-16,vbx-3" || engine.Scope == nil ||
		engine.Scope.Label != "engine" ||
		engine.DataHash != "0e588914e7e68afcd509715ec5986f236be5660fb00a548b78093a178f97808f" ||
		engine.ScopeHash != "399101b8978514beb6c6736a28a4bbeb7483d3c1ae136afbdda02078caaa89f1" {
		t.Errorf("forecast all --label engine = %s, envelope %+v", forecastIDs(engine), engine.scopeEnvelope)
	}

	// --forecast-label filters the targets; it is not the scope.
	ui := call[forecastShape](t, s, "forecast", map[string]any{"target": "all", "forecast_label": "ui"})
	if forecastIDs(ui) != "vbx-13,vbx-8,vbx-9,vbx-17,vbx-4,vbx-18,vbx-5,vbx-7,vbx-6" ||
		ui.Filters["label"] != "ui" || ui.Scope != nil {
		t.Errorf("forecast all --forecast-label ui = %s, filters %v", forecastIDs(ui), ui.Filters)
	}
	none := call[forecastShape](t, s, "forecast",
		map[string]any{"target": "all", "label": "engine", "forecast_label": "ui"})
	if none.ForecastCount != 0 || none.Forecasts == nil || none.Summary != nil {
		t.Errorf("forecast with no targets = %+v", none)
	}

	// One bead, over three agents: no summary for a single forecast.
	one := call[forecastShape](t, s, "forecast", map[string]any{"target": "vbx-6", "agents": 3})
	if one.Agents != 3 || one.ForecastCount != 1 || one.Summary != nil ||
		one.Forecasts[0].EstimatedMinutes != 2629 || one.Forecasts[0].ETADate != "2026-09-08T16:02:24Z" {
		t.Errorf("forecast vbx-6 over three agents = %+v", one)
	}
}

func TestForecastRefusesWhatItCannotTarget(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	for _, tc := range []struct {
		req  map[string]any
		want string
	}{
		// vbx-12 neighbours the ui label without carrying it: in the
		// scope's issues, not among its candidates.
		{map[string]any{"target": "vbx-12", "label": "ui"},
			"Issue not found in selected forecast scope: vbx-12"},
		{map[string]any{"target": "no-such-bead"},
			"Issue not found in selected forecast scope: no-such-bead"},
		{map[string]any{"target": "all", "forecast_sprint": "no-such-sprint"},
			"Sprint not found: no-such-sprint"},
		{map[string]any{}, "forecast requires a \"target\""},
	} {
		raw, _ := json.Marshal(tc.req)
		_, err := s.Call("forecast", raw)
		if err == nil || !strings.HasPrefix(err.Error(), tc.want) {
			t.Errorf("forecast %s: error %v, want %q", raw, err, tc.want)
		}
	}
}

// scopedHistoryRepo is a repository whose beads carry labels and a
// tombstone: two parser beads, a ui bead blocked by one of them, and a spike
// deleted after the first commit.
func scopedHistoryRepo(t *testing.T) string {
	t.Helper()
	b := newRepo(t)
	record := func(id, status, label, extra string) string {
		return `{"id":"` + id + `","title":"` + id + `","status":"` + status +
			`","issue_type":"task","priority":1,"created_at":"2026-01-01T00:00:00Z",` +
			`"updated_at":"2026-01-02T00:00:00Z","labels":["` + label + `"]` + extra + `}`
	}
	blocked := `,"dependencies":[{"issue_id":"ui-1","depends_on_id":"p-2","type":"blocks",` +
		`"created_at":"2026-01-01T00:00:00Z"}]`
	b.write(".beads/issues.jsonl", strings.Join([]string{
		record("p-1", "open", "parser", ""),
		record("p-2", "open", "parser", ""),
		record("ui-1", "open", "ui", blocked),
		record("spike-1", "open", "spike", ""),
	}, "\n")+"\n")
	b.commit("Add the beads", "ada")

	b.write(".beads/issues.jsonl", strings.Join([]string{
		record("p-1", "closed", "parser", `,"closed_at":"2026-01-02T00:00:00Z"`),
		record("p-2", "in_progress", "parser", ""),
		record("ui-1", "open", "ui", blocked),
		record("spike-1", "tombstone", "spike", `,"deleted_at":"2026-01-02T00:00:00Z"`),
		record("ui-2", "open", "ui", ""),
	}, "\n")+"\n")
	b.commit("Close p-1, drop the spike, add ui-2", "ada")
	return b.dir
}

type robotDiffShape struct {
	scopeEnvelope
	ResolvedRevision string `json:"resolved_revision"`
	FromDataHash     string `json:"from_data_hash"`
	ToDataHash       string `json:"to_data_hash"`
	Diff             struct {
		FromTimestamp string `json:"from_timestamp"`
		ToTimestamp   string `json:"to_timestamp"`
		FromRevision  string `json:"from_revision"`
		ToRevision    string `json:"to_revision"`
		NewIssues     []struct {
			ID string `json:"id"`
		} `json:"new_issues"`
		RemovedIssues []struct {
			ID string `json:"id"`
		} `json:"removed_issues"`
		ClosedIssues []struct {
			ID string `json:"id"`
		} `json:"closed_issues"`
		ModifiedIssues []struct {
			IssueID string `json:"issue_id"`
		} `json:"modified_issues"`
	} `json:"diff"`
	Badges map[string]string `json:"badges"`
}

func diffIDs(items []struct {
	ID string `json:"id"`
}) string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return strings.Join(ids, ",")
}

func TestDiffScopesBothSidesAlike(t *testing.T) {
	setClock(t, readinessClock)
	s, err := Open(OpenConfig{Path: scopedHistoryRepo(t), SkipPhase2: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	whole := call[robotDiffShape](t, s, "diff", map[string]any{"revision": "HEAD~1"})
	// A bead tombstoned since the revision is removed, as bv's loaders drop
	// tombstones on both sides; it used to read as modified.
	if diffIDs(whole.Diff.RemovedIssues) != "spike-1" || diffIDs(whole.Diff.NewIssues) != "ui-2" ||
		diffIDs(whole.Diff.ClosedIssues) != "p-1" || whole.Badges["spike-1"] != "removed" {
		t.Errorf("unscoped diff: removed %s, new %s, closed %s, badges %v",
			diffIDs(whole.Diff.RemovedIssues), diffIDs(whole.Diff.NewIssues),
			diffIDs(whole.Diff.ClosedIssues), whole.Badges)
	}
	// bv 0.27's snapshots: the revision's committer time as the from-time
	// (bv 0.26 stamped none, so it read 0001-01-01), the pinned clock as the
	// to-time (vbx-987b.1.7).
	if whole.Diff.FromTimestamp != "2026-01-01T10:00:00Z" ||
		whole.Diff.ToTimestamp != "2026-08-29T10:40:00Z" {
		t.Errorf("diff timestamps %s -> %s", whole.Diff.FromTimestamp, whole.Diff.ToTimestamp)
	}
	if whole.Diff.ToRevision != "HEAD" || whole.Diff.FromRevision != whole.ResolvedRevision {
		t.Errorf("diff revisions %s -> %s, want %s -> HEAD",
			whole.Diff.FromRevision, whole.Diff.ToRevision, whole.ResolvedRevision)
	}
	if whole.Scope != nil || whole.ScopeHash == "" || whole.DataHash != whole.ToDataHash {
		t.Errorf("unscoped diff envelope = %+v, to_data_hash %s", whole.scopeEnvelope, whole.ToDataHash)
	}

	// bv 0.26 scopes both sides alike (vbx-hj1). Under --label parser each
	// side is cut to its parser beads, so the closed p-1 is the only change:
	// the spike and the ui beads are outside the scope on both sides, where
	// under bv 0.25 the whole revision made them read as removed.
	parser := call[robotDiffShape](t, s, "diff", map[string]any{"revision": "HEAD~1", "label": "parser"})
	if diffIDs(parser.Diff.NewIssues) != "" || diffIDs(parser.Diff.RemovedIssues) != "" ||
		diffIDs(parser.Diff.ClosedIssues) != "p-1" {
		t.Errorf("diff --label parser: new %s, removed %s, closed %s",
			diffIDs(parser.Diff.NewIssues), diffIDs(parser.Diff.RemovedIssues),
			diffIDs(parser.Diff.ClosedIssues))
	}
	// bv 0.27 hashes the revision before any selection, as it does the
	// current beads: from_data_hash is the unscoped one under every scope,
	// and the scope is named and hashed.
	if parser.FromDataHash != whole.FromDataHash {
		t.Errorf("diff --label parser hashed the scoped revision: %s, want %s",
			parser.FromDataHash, whole.FromDataHash)
	}
	if parser.Scope == nil || parser.Scope.Label != "parser" || parser.ToDataHash != whole.ToDataHash ||
		parser.DataHash != whole.DataHash || parser.ScopeHash == whole.ScopeHash {
		t.Errorf("diff --label parser envelope = %+v", parser.scopeEnvelope)
	}

	// An unknown label is empty on both sides: nothing changed, where it
	// used to read as everything removed.
	unknown := call[robotDiffShape](t, s, "diff", map[string]any{"revision": "HEAD~1", "label": "no-such-label"})
	if diffIDs(unknown.Diff.RemovedIssues) != "" || diffIDs(unknown.Diff.NewIssues) != "" {
		t.Errorf("diff --label no-such-label: removed %s, new %s",
			diffIDs(unknown.Diff.RemovedIssues), diffIDs(unknown.Diff.NewIssues))
	}

	// Under a recipe each side is that recipe's selection of its own beads:
	// ui-1, blocked by p-2 in both revisions, is selected by neither, so it is
	// not removed.
	actionable := call[robotDiffShape](t, s, "diff", map[string]any{"revision": "HEAD~1", "recipe": "actionable"})
	if strings.Contains(","+diffIDs(actionable.Diff.RemovedIssues)+",", ",ui-1,") {
		t.Errorf("diff --recipe actionable removed ui-1, which neither side selects: %s",
			diffIDs(actionable.Diff.RemovedIssues))
	}

	// A recipe that does not resolve fails, as every scoped command does.
	if _, err := s.Call("diff", []byte(`{"revision":"HEAD~1","recipe":"no-such-recipe"}`)); err == nil {
		t.Error("diff accepted a recipe that does not resolve")
	}
}

type robotDriftShape struct {
	HasDrift bool `json:"has_drift"`
	ExitCode int  `json:"exit_code"`
	Summary  struct {
		Total    int `json:"total"`
		Critical int `json:"critical"`
		Warning  int `json:"warning"`
		Info     int `json:"info"`
	} `json:"summary"`
	Alerts []struct {
		Type string `json:"type"`
	} `json:"alerts"`
	Baseline      map[string]any `json:"baseline"`
	SkippedChecks []struct {
		Type string `json:"type"`
	} `json:"skipped_checks"`
	DataHash  *string `json:"data_hash"`
	ScopeHash *string `json:"scope_hash"`
}

// baselineDeltaTypes are the alerts compared against a saved baseline, which
// bv skips when the baseline's scope is not the one asked for.
var baselineDeltaTypes = map[string]bool{
	"new_cycle": true, "density_growth": true, "node_count_change": true, "edge_count_change": true,
	"scope_creep": true, "blocked_increase": true, "actionable_change": true, "pagerank_change": true,
}

func TestDriftIsBvsCheckDrift(t *testing.T) {
	setClock(t, readinessClock)
	dir := newFixtureWorkspace(t)
	s, err := Open(OpenConfig{Path: dir})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(s.Close)

	// Without a baseline, bv's error text, first line first.
	if _, err := s.Call("drift", nil); err == nil ||
		!strings.HasPrefix(err.Error(), "Error: No baseline found.\n") {
		t.Errorf("drift without a baseline: %v", err)
	}

	call[baselineShape](t, s, "baseline_save", map[string]any{"description": "now"})
	same := call[robotDriftShape](t, s, "drift", nil)
	// Against an identical baseline no baseline delta fires. bv 0.27's
	// --check-drift attaches the issues, so the issue-derived checks run as
	// they do for --robot-alerts: this fixture's beads are months stale, and
	// those alerts are all there is.
	for _, alert := range same.Alerts {
		if baselineDeltaTypes[alert.Type] {
			t.Errorf("drift against itself raised %s", alert.Type)
		}
	}
	if same.Summary.Total != len(same.Alerts) {
		t.Errorf("drift summary total %d for %d alerts", same.Summary.Total, len(same.Alerts))
	}
	if same.DataHash == nil || same.ScopeHash == nil {
		t.Error("drift carries no robot envelope; bv 0.27's does")
	}
	if _, ok := same.Baseline["created_at"]; !ok {
		t.Errorf("drift baseline = %v, want its created_at", same.Baseline)
	}

	// The baseline was saved over the whole workspace, so under a label its
	// aggregate deltas are skipped, and the skip is named (bv 0.27).
	scoped := call[robotDriftShape](t, s, "drift", map[string]any{"label": "no-such-label"})
	for _, alert := range scoped.Alerts {
		if baselineDeltaTypes[alert.Type] {
			t.Errorf("drift --label no-such-label compared a whole-workspace baseline: %s", alert.Type)
		}
	}
	if len(scoped.SkippedChecks) != 1 || scoped.SkippedChecks[0].Type != "baseline_scope_mismatch" {
		t.Errorf("drift --label no-such-label skipped %+v, want baseline_scope_mismatch", scoped.SkippedChecks)
	}
	if len(same.SkippedChecks) != 0 {
		t.Errorf("drift over the baseline's own scope skipped %+v", same.SkippedChecks)
	}
	// bv's exit code: 1 for critical drift, 2 for a warning, else 0.
	want := 0
	switch {
	case scoped.Summary.Critical > 0:
		want = 1
	case scoped.Summary.Warning > 0:
		want = 2
	}
	if scoped.ExitCode != want {
		t.Errorf("drift exit code %d for %+v, want %d", scoped.ExitCode, scoped.Summary, want)
	}
}

// Regression (vbx-e9j, vbx-987b.1.7): bv's drift analyses the scope's graph
// with the source's readiness and the scope's candidates, so under --label only
// the labelled beads count as actionable. vbx's port kept bv 0.25's bare
// analyzer, where the label's neighbours counted too. Here --label ui pulls in
// p-2, which blocks ui-1: actionable is ui-2 alone, not ui-2 and p-2.
//
// bv 0.27 compares a baseline only with the scope it was saved under; the
// counts are checked where they are measured.
func TestDriftCountsOnlyTheScopesCandidatesAsActionable(t *testing.T) {
	setClock(t, readinessClock)
	s, err := Open(OpenConfig{Path: scopedHistoryRepo(t), SkipPhase2: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	issues, _, stats := s.snapshot()
	readiness := s.readinessIndex()
	whole, err := s.graphScopeOf(issues, readiness, stats, scopeRequest{})
	if err != nil {
		t.Fatal(err)
	}
	ui, err := s.graphScopeOf(issues, readiness, stats, scopeRequest{Label: "ui"})
	if err != nil {
		t.Fatal(err)
	}
	measure := func(g graphScope) baselineStatsShape {
		an := g.analyzer(readiness)
		st := an.Analyze()
		m := measureScope(g, an, &st)
		return baselineStatsShape{m.stats.ActionableCount, m.stats.NodeCount, m.stats.BlockedCount}
	}
	if got := measure(whole); got.actionable != 2 {
		t.Errorf("whole workspace: actionable %d, want 2 (p-2 and ui-2)", got.actionable)
	}
	got := measure(ui)
	if got.actionable != 1 || got.nodes != 2 || got.blocked != 1 {
		t.Errorf("--label ui: actionable %d, nodes %d, blocked %d; want 1, 2, 1 (ui-2 alone, ui-1 blocked, p-2 only context)",
			got.actionable, got.nodes, got.blocked)
	}
}

type baselineStatsShape struct{ actionable, nodes, blocked int }

// Regression (vbx-987b.1.7): bv 0.27 analyses a recipe's selection over the
// topology it selected from and lets only the selection be reported. vbx
// analysed the selection alone, so a blocked dependent the recipe filtered out
// vanished from the graph: --recipe actionable over ui-1 (blocked by p-2) lost
// the blocker's edge, and every count and the diff's metric deltas moved.
func TestRecipeScopeKeepsTheGraphAndNarrowsTheCandidates(t *testing.T) {
	setClock(t, readinessClock)
	s, err := Open(OpenConfig{Path: scopedHistoryRepo(t), SkipPhase2: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	issues, _, stats := s.snapshot()
	g, err := s.graphScopeOf(issues, s.readinessIndex(), stats, scopeRequest{Recipe: "actionable"})
	if err != nil {
		t.Fatal(err)
	}
	ids := func(list []model.Issue) string {
		out := make([]string, 0, len(list))
		for _, issue := range list {
			out = append(out, issue.ID)
		}
		sort.Strings(out)
		return strings.Join(out, ",")
	}
	if got := ids(g.issues); got != "p-1,p-2,ui-1,ui-2" {
		t.Errorf("graph = %s, want the topology the recipe selected from", got)
	}
	picked := make([]string, 0, len(g.candidates))
	for id := range g.candidates {
		picked = append(picked, id)
	}
	sort.Strings(picked)
	if strings.Contains(strings.Join(picked, ","), "ui-1") || len(picked) == 0 {
		t.Errorf("candidates = %v, want the actionable beads without blocked ui-1", picked)
	}
	if !g.unblock["ui-1"] {
		t.Errorf("unblock scope %v does not admit the blocked dependent ui-1", g.unblock)
	}
}

// Regression (vbx-987b.1.7): the alerts and drift filters take --robot-max-results
// after the other filters, and drift recomputes its verdict from what is left.
func TestAlertAndDriftFiltersAndMaxResults(t *testing.T) {
	setClock(t, readinessClock)
	dir := newFixtureWorkspace(t)
	s, err := Open(OpenConfig{Path: dir})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(s.Close)
	call[baselineShape](t, s, "baseline_save", map[string]any{"description": "now"})

	all := call[robotDriftShape](t, s, "alerts", nil)
	if len(all.Alerts) < 2 {
		t.Skipf("fixture raises %d alerts; need two to cut", len(all.Alerts))
	}
	cut := call[robotDriftShape](t, s, "alerts", map[string]any{"max_results": 1})
	if len(cut.Alerts) != 1 || cut.Summary.Total != 1 {
		t.Errorf("alerts --robot-max-results 1: %d alerts, total %d", len(cut.Alerts), cut.Summary.Total)
	}

	drifted := call[robotDriftShape](t, s, "drift", map[string]any{"max_results": 1})
	if len(drifted.Alerts) != 1 || drifted.Summary.Total != 1 {
		t.Fatalf("drift --robot-max-results 1: %d alerts, total %d", len(drifted.Alerts), drifted.Summary.Total)
	}
	if drifted.Summary.Critical+drifted.Summary.Warning+drifted.Summary.Info != 1 {
		t.Errorf("drift counts %+v do not follow the one alert kept", drifted.Summary)
	}
	none := call[robotDriftShape](t, s, "drift", map[string]any{"type": "no_such_type"})
	if len(none.Alerts) != 0 || none.HasDrift || none.ExitCode != 0 {
		t.Errorf("drift --alert-type no_such_type = %+v, want a clean verdict", none)
	}
}

// Regression: baseline_save read the session's top metrics without waiting
// for Phase 2, so a baseline saved while it ran recorded none, and every later
// drift check reported each bead as having entered the PageRank top. The race
// is the scheduler's: it showed when other sessions' Phase 2 kept every CPU
// busy. So every CPU is kept busy here, and the save is repeated on fresh
// sessions. Without the fix this fails some runs, not every one — mostly the
// first save in a cold process — and with it never; TestDriftIsBvsCheckDrift
// and TestDriftAgainstAnUnchangedBaselineIsClean flaked on it too.
func TestBaselineSaveWaitsForPhase2(t *testing.T) {
	done := make(chan struct{})
	defer close(done)
	for i := 0; i < 4*runtime.GOMAXPROCS(0); i++ {
		go func() {
			for {
				select {
				case <-done:
					return
				default:
				}
			}
		}()
	}
	for attempt := 0; attempt < 10; attempt++ {
		dir := newFixtureWorkspace(t)
		s, err := Open(OpenConfig{Path: dir})
		if err != nil {
			t.Fatal(err)
		}
		call[baselineShape](t, s, "baseline_save", map[string]any{"description": "early"})
		s.Close()
		saved, err := baseline.Load(baseline.DefaultPath(dir))
		if err != nil {
			t.Fatal(err)
		}
		if len(saved.TopMetrics.PageRank) == 0 {
			t.Fatalf("attempt %d: the baseline recorded no PageRank leaders", attempt)
		}
	}
}
