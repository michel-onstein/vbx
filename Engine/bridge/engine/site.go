package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	bvcorrelation "github.com/Dicklesworthstone/beads_viewer/pkg/correlation"
	"github.com/Dicklesworthstone/beads_viewer/pkg/export"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	"github.com/qjam/vbx/engine/correlation"
)

// Static site export.
//
// Building the bundle is pure file writing, so it works anywhere. Deploying it
// is the part with a constraint: bv shells out to `gh` and `wrangler`, which
// the App Sandbox forbids exactly as it forbids `git`. GitHub deployment is
// therefore done in-process — the repository is created through the API, the
// bundle is pushed with go-git, and Pages is enabled through the API — with
// the token supplied by the caller from the Keychain.
//
// Cloudflare has no equivalent path here: its deployment is `wrangler`'s
// direct-upload protocol, and the honest answer is the command to run rather
// than a half-working reimplementation.

type siteRequest struct {
	// The scope is bv's --label, --recipe and --graph-root, which narrow the
	// export to the scope's candidates as they narrow every robot command.
	scopeRequest
	// OutputDir is where the bundle is written. Required.
	OutputDir string `json:"output_dir"`
	Title     string `json:"title"`
	// Subtitle is rendered beneath the viewer's heading (bv's
	// --pages-subtitle).
	Subtitle string `json:"subtitle"`
	// IncludeRobotOutputs writes the JSON robot payloads beside the database.
	IncludeRobotOutputs bool `json:"include_robot_outputs"`
	// InteractiveGraph adds the standalone HTML graph.
	InteractiveGraph bool `json:"interactive_graph"`
	// GitHubWorkflow adds the Actions workflow that redeploys on push.
	GitHubWorkflow bool `json:"github_workflow"`
	// DiffSince is bv's --diff-since: the revision data/diff.json compares
	// the workspace against. Empty writes no diff.
	DiffSince string `json:"diff_since"`
	// IncludeClosed is bv's --pages-include-closed, true when absent. False
	// exports only the beads still open: the database, triage and README
	// describe them alone, while the data companions keep the whole graph's
	// statistics, as bv's fullStats does.
	IncludeClosed *bool `json:"include_closed"`
	// IncludeHistory is bv's --pages-include-history, true when absent:
	// data/history.json, the time-travel history (site_history.go).
	IncludeHistory *bool `json:"include_history"`
}

// exportSite builds a deployable static bundle.
func (s *Session) exportSite(req []byte) ([]byte, error) {
	r, err := decodeRequired[siteRequest](req, fmt.Errorf("export_site requires an \"output_dir\""))
	if err != nil {
		return nil, err
	}
	if r.OutputDir == "" {
		return nil, fmt.Errorf("export_site requires a non-empty \"output_dir\"")
	}
	// bv's README, database and viewer read the title as given: without
	// --pages-title the viewer keeps its own heading.
	title := r.Title

	sc := r.scopeRequest
	v, err := s.view(sc)
	if err != nil {
		return nil, err
	}
	g, err := s.graphScopeFor(sc)
	if err != nil {
		return nil, err
	}
	plan, err := s.triagePlan(triageRequest{scopeRequest: sc}, v, g)
	if err != nil {
		return nil, err
	}
	allIssues, analyzer, fullStats := s.snapshot()
	if analyzer == nil {
		return nil, fmt.Errorf("session has no analyzer")
	}
	fullStats.WaitForPhase2()
	now := robotNow()
	readiness := s.readinessIndex()

	// bv's export context: the scope's beads, kept to its candidates, and
	// the open ones of those under --pages-include-closed=false.
	issues := v.issues
	if v.candidates != nil {
		issues = onlyCandidates(v.issues, v.candidates)
	}
	if r.IncludeClosed != nil && !*r.IncludeClosed {
		issues = openOnly(issues)
	}
	// The database and the README describe the exported beads, analysed
	// under the source's readiness and the scope's candidates; the
	// companions read bv's fullStats, the scope's whole graph. Unscoped and
	// carrying every bead, both are the session's own statistics.
	stats := fullStats
	if v.scoped() || len(issues) < len(allIssues) {
		stats = siteStats(issues, readiness, g.candidates, g.unblock, now)
	}
	if v.scoped() {
		an := g.analyzer(readiness)
		an.SetNow(now)
		analysed := an.Analyze()
		fullStats = &analysed
	}

	if err := os.MkdirAll(r.OutputDir, 0o755); err != nil {
		return nil, fmt.Errorf("creating %s: %w", r.OutputDir, err)
	}

	// The exporter wants pointers and a flat dependency list.
	pointers := make([]*model.Issue, 0, len(issues))
	deps := []*model.Dependency{}
	for i := range issues {
		pointers = append(pointers, &issues[i])
		for _, dep := range issues[i].Dependencies {
			if dep != nil {
				deps = append(deps, dep)
			}
		}
	}

	// bv's export triage: the actionable beads it exports, grouped by track
	// and by label, ranked with the bounded triage history, the feedback
	// weights and the full-source readiness — so a bead blocked only by a
	// tombstone is as ready in the export as it is everywhere else — with
	// unproven claims gated and the drift alerts merged in.
	// Its velocity is always the whole graph's, which bv's VelocityIssues
	// names outright: left unset, the ranking would measure the closure
	// rate of the open beads alone, and find none.
	// A scoped export ranks the scope's graph, picking only from the beads
	// it exports, as bv's triageCandidates do.
	plan.velocity = g.velocityOrIssues()
	triageIssues := issues
	if g.candidates != nil && len(issues) > 0 {
		triageIssues = g.issues
		picks := make(map[string]bool, len(issues))
		for _, issue := range issues {
			picks[issue.ID] = true
		}
		plan.scope.candidates = picks
	}
	triage, _ := s.fullTriageResult(
		priorityBriefRequest{triageRequest: triageRequest{scopeRequest: sc}}, g, plan, triageIssues, true, nil, now)

	// The interactive graph is the app's addition — bv's --export-pages
	// writes none. bv's --export-graph gives it the correlation history,
	// under a pinned clock too, read directly and not through triage's
	// bounded walk, so SOURCE_DATE_EPOCH skips nothing here.
	var history *bvcorrelation.HistoryReport
	if dir := s.projectDir(); r.InteractiveGraph && dir != "" && correlation.ValidateRepository(dir) == nil {
		history, _ = s.boundedHistory(issues, defaultHistoryLimit)
	}

	// bv's robot envelope, which the database's export_meta and every
	// data/*.json the exporter writes carry. vbx has no source-authority
	// report (ADR-023), so a complete load says the one thing the exporter
	// reads from it — without it every claim action is withheld.
	envelopeBytes, err := s.envelope(struct{}{}, v.dataHash, v.scope, envelopeFull)
	if err != nil {
		return nil, fmt.Errorf("encoding export source authority: %w", err)
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(envelopeBytes, &envelope); err != nil {
		return nil, err
	}
	if s.claimsProven() {
		envelope["source_authority"] = json.RawMessage(`{"claim_safe":true}`)
	}

	exporter := export.NewSQLiteExporter(pointers, deps, stats, &triage)
	config := export.DefaultSQLiteExportConfig()
	config.OutputDir = r.OutputDir
	config.Title = title
	config.IncludeRobotOutputs = r.IncludeRobotOutputs
	config.Readiness = s.readinessIndex()
	config.ReadinessAt = now
	config.RobotEnvelope = envelope
	config.Feedback = s.feedbackBlock()
	if v.asOf != nil && v.asOf.commit != "" {
		exporter.SetGitHash(v.asOf.commit)
	} else if commit, _, _ := workspaceGitInfo(s.projectDir()); commit != "" {
		exporter.SetGitHash(commit)
	}
	// The ETA context is the whole graph's, as bv's forecast builds it, so
	// an export of the open beads keeps the closed ones' velocity.
	if len(issues) > 0 {
		config.ETAContext = analysis.NewETAContext(g.velocityOrIssues(), fullStats, now.UTC())
	}

	// The data/*.json companions, built first so the database and
	// data/meta.json record which of them the viewer may fetch.
	companions, err := s.buildSiteCompanions(sc, agentExportScope(g, v), issues, g.issues, allIssues, fullStats,
		v.dataHash, r.DiffSince, r.IncludeHistory == nil || *r.IncludeHistory, now)
	if err != nil {
		return nil, fmt.Errorf("computing diff since %s: %w", r.DiffSince, err)
	}
	config.HasSprints = len(companions.sprints.data) > 0
	config.HasSuggestions = len(companions.suggestions.data) > 0
	config.HasLabels = len(companions.labels.data) > 0
	config.HasForecast = len(companions.forecast.data) > 0
	config.HasHistory = len(companions.history.data) > 0
	config.HasDiff = len(companions.diff.data) > 0
	config.HasDrift = len(companions.drift.data) > 0
	exporter.Config = config

	if err := exporter.Export(r.OutputDir); err != nil {
		return nil, fmt.Errorf("exporting the database: %w", err)
	}
	if err := companions.write(r.OutputDir); err != nil {
		return nil, err
	}

	warnings := []string{}
	if export.HasEmbeddedAssets() {
		if err := export.CopyEmbeddedAssetsWithSubtitle(r.OutputDir, title, r.Subtitle); err != nil {
			return nil, fmt.Errorf("copying viewer assets: %w", err)
		}
	} else {
		// The database is still useful on its own, so this is a warning
		// rather than a failure — but a bundle with no viewer is not a site,
		// and saying so beats letting the user deploy an empty page.
		warnings = append(warnings,
			"this build of the engine has no embedded viewer assets; "+
				"the bundle contains data but no page to render it")
	}

	// README.md, as bv writes it beside the viewer.
	if err := os.WriteFile(filepath.Join(r.OutputDir, "README.md"),
		[]byte(siteREADME(title, &triage, stats)), 0o644); err != nil {
		warnings = append(warnings, "README: "+err.Error())
	}

	if r.InteractiveGraph {
		_, err := export.GenerateInteractiveGraphHTML(export.InteractiveGraphOptions{
			Issues:      issues,
			Stats:       stats,
			Triage:      &triage,
			History:     history,
			Title:       viewerTitle(title),
			DataHash:    analyzer.DataHash(),
			Path:        filepath.Join(r.OutputDir, "graph.html"),
			ProjectName: viewerTitle(title),
		})
		if err != nil {
			warnings = append(warnings, "interactive graph: "+err.Error())
		}
	}

	if r.GitHubWorkflow {
		if err := export.AddGitHubWorkflowToBundle(r.OutputDir); err != nil {
			warnings = append(warnings, "github workflow: "+err.Error())
		}
		if err := export.GenerateHeadersFile(r.OutputDir); err != nil {
			warnings = append(warnings, "headers file: "+err.Error())
		}
	}

	files, total := bundleContents(r.OutputDir)
	return json.Marshal(map[string]any{
		"output_dir":        r.OutputDir,
		"title":             viewerTitle(title),
		"issue_count":       len(issues),
		"files":             files,
		"total_bytes":       total,
		"warnings":          warnings,
		"suggested_repo":    export.SuggestRepoName(r.OutputDir),
		"suggested_project": export.SuggestProjectName(r.OutputDir),
	})
}

// viewerTitle is the heading the viewer shows: the title given, or its
// template's own when none is.
func viewerTitle(title string) string {
	if title == "" {
		return "Beads Viewer"
	}
	return title
}

// openOnly is bv's --pages-include-closed=false: the beads neither closed
// nor tombstoned.
func openOnly(issues []model.Issue) []model.Issue {
	open := make([]model.Issue, 0, len(issues))
	for _, issue := range issues {
		if !issue.Status.IsClosed() && !issue.Status.IsTombstone() {
			open = append(open, issue)
		}
	}
	return open
}

// siteStats is bv's export analyzer: the exported beads' own graph
// statistics, under the full source's readiness, the scope's candidates and
// a recipe's unblock targets.
func siteStats(
	issues []model.Issue, readiness *model.ReadinessIndex, candidates, unblock map[string]bool, now time.Time,
) *analysis.GraphStats {
	analyzer := analysis.NewAnalyzer(issues)
	analyzer.SetNow(now)
	analyzer.SetReadinessScope(readiness, candidates)
	if unblock != nil {
		analyzer.SetUnblockScope(unblock)
	}
	stats := analyzer.AnalyzeAsync(context.Background())
	stats.WaitForPhase2()
	return stats
}

// bundleFile is one file in the built bundle.
type bundleFile struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

// bundleContents lists what was written, largest first.
//
// Size matters here in a way it usually does not: the bundle is going to be
// pushed to a host with limits, and a 200 MB database is worth seeing before
// the deploy fails rather than after.
func bundleContents(dir string) ([]bundleFile, int64) {
	files := []bundleFile{}
	var total int64

	_ = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		info, statErr := entry.Info()
		if statErr != nil {
			return nil
		}
		rel, relErr := filepath.Rel(dir, path)
		if relErr != nil {
			rel = path
		}
		files = append(files, bundleFile{Path: rel, Bytes: info.Size()})
		total += info.Size()
		return nil
	})

	sort.SliceStable(files, func(i, j int) bool {
		if files[i].Bytes != files[j].Bytes {
			return files[i].Bytes > files[j].Bytes
		}
		return files[i].Path < files[j].Path
	})
	return files, total
}
