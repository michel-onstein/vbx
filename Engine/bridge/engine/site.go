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
	// bv's README is headed by the title as given, so keep it before the
	// viewer's default is applied.
	readmeTitle := r.Title
	if r.Title == "" {
		r.Title = "Beads"
	}

	graphIssues, analyzer, fullStats := s.snapshot()
	if analyzer == nil {
		return nil, fmt.Errorf("session has no analyzer")
	}
	fullStats.WaitForPhase2()
	issues, stats := graphIssues, fullStats
	if r.IncludeClosed != nil && !*r.IncludeClosed {
		issues, stats = openSiteIssues(graphIssues, s.readinessIndex(), robotNow())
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

	// The full-source readiness authority, so a bead blocked only by a
	// tombstone is as ready in the export as it is everywhere else.
	//
	// Like bv's --export-graph, triage waits for Phase 2, reads the pinned
	// clock, and is given the git history where bv would have one (vbx-q83).
	release := s.pinClock(analyzer)
	release()
	var history *bvcorrelation.HistoryReport
	//
	// bv v0.30.0 gives the graph its history under a pinned clock too: the
	// export reads the correlation report directly and not through triage's
	// bounded walk, so SOURCE_DATE_EPOCH skips nothing here.
	if dir := s.projectDir(); r.InteractiveGraph && dir != "" && correlation.ValidateRepository(dir) == nil {
		history, _ = s.boundedHistory(issues, defaultHistoryLimit)
	}
	triage := analysis.ComputeTriageWithOptionsAndTime(
		issues, analysis.TriageOptions{
			WaitForPhase2: true,
			Readiness:     s.readinessIndex(),
			History:       history,
		}, robotNow())
	exporter := export.NewSQLiteExporter(pointers, deps, stats, &triage)
	config := export.DefaultSQLiteExportConfig()
	config.OutputDir = r.OutputDir
	config.Title = r.Title
	config.IncludeRobotOutputs = r.IncludeRobotOutputs

	// The data/*.json companions, built first so the database and
	// data/meta.json record which of them the viewer may fetch.
	companions, err := s.buildSiteCompanions(issues, graphIssues, fullStats, analyzer.DataHash(), r.DiffSince,
		r.IncludeHistory == nil || *r.IncludeHistory, robotNow())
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
		if err := export.CopyEmbeddedAssetsWithSubtitle(r.OutputDir, r.Title, r.Subtitle); err != nil {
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
		[]byte(siteREADME(readmeTitle, &triage, stats)), 0o644); err != nil {
		warnings = append(warnings, "README: "+err.Error())
	}

	if r.InteractiveGraph {
		_, err := export.GenerateInteractiveGraphHTML(export.InteractiveGraphOptions{
			Issues:      issues,
			Stats:       stats,
			Triage:      &triage,
			History:     history,
			Title:       r.Title,
			DataHash:    analyzer.DataHash(),
			Path:        filepath.Join(r.OutputDir, "graph.html"),
			ProjectName: r.Title,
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
		"title":             r.Title,
		"issue_count":       len(issues),
		"files":             files,
		"total_bytes":       total,
		"warnings":          warnings,
		"suggested_repo":    export.SuggestRepoName(r.OutputDir),
		"suggested_project": export.SuggestProjectName(r.OutputDir),
	})
}

// openSiteIssues is bv's --pages-include-closed=false: the beads neither
// closed nor tombstoned, and the graph statistics of those alone, analysed
// under the full source's readiness as bv's export analyzer is.
func openSiteIssues(
	issues []model.Issue, readiness *model.ReadinessIndex, now time.Time,
) ([]model.Issue, *analysis.GraphStats) {
	open := make([]model.Issue, 0, len(issues))
	for _, issue := range issues {
		if !issue.Status.IsClosed() && !issue.Status.IsTombstone() {
			open = append(open, issue)
		}
	}
	analyzer := analysis.NewAnalyzer(open)
	analyzer.SetNow(now)
	analyzer.SetReadinessScope(readiness, nil)
	stats := analyzer.AnalyzeAsync(context.Background())
	stats.WaitForPhase2()
	return open, stats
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
