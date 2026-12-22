package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/export"
	"github.com/Dicklesworthstone/beads_viewer/pkg/hooks"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	"github.com/Dicklesworthstone/beads_viewer/pkg/recipe"
)

// Reports: bv 0.25's `--export` / `--export-md`.
//
// bv renders every report through two exported functions —
// export.ResolveReportOptions, which layers the explicit flags over a
// recipe's `export:` defaults, and export.GenerateReport, which renders the
// selected beads as markdown, json, csv or mermaid. vbx calls both; nothing
// here formats a report. What lives in `cmd/bv` and so has to be ported is
// the wiring around them: which beads are selected, which are context, and
// the provenance stamped on the result. Each step below names the bv code it
// follows.

// reportRequest is one export. The three pointer fields are bv's
// ReportOverrides: nil means "not given", so a recipe default applies, while
// a pointer to false or to "" deliberately overrides it.
type reportRequest struct {
	Format       *string `json:"format"`
	IncludeGraph *bool   `json:"include_graph"`
	Template     *string `json:"template"`
	// Recipe is a recipe name or a .yaml/.yml path, resolved as bv's
	// --recipe is. It selects and orders the beads and supplies export
	// defaults.
	Recipe string `json:"recipe"`
	// Label is bv's global --label scope: the report covers the label's own
	// beads, with the subgraph as dependency context.
	Label string `json:"label"`
	// GraphRoot is bv v0.30.0's global --graph-root: the report covers the
	// root's descendant subgraph, within the label or recipe if one is given.
	GraphRoot string `json:"graph_root"`
	// Repo is bv's global --repo: the report covers the beads filterByRepo
	// keeps, before any label, root or recipe narrows them.
	Repo string `json:"repo"`
	// Title replaces bv's fixed "Beads Export". bv has no flag for it, so
	// vbx-cli never sends one; the app names the report after the workspace.
	Title string `json:"title"`
	// Path, when set, writes the report to disk as well as returning it.
	Path string `json:"path"`
	// HooksDir is the project directory whose .bv/hooks.yaml is run around
	// the write. Empty is bv's choice, the working directory. Read only when
	// the session was opened with ExportHooks and Path is set.
	HooksDir string `json:"hooks_dir"`
	// TrustHooks is bv's --trust-hooks: the digest of the hook declarations
	// the invoking user reviewed. Hooks run only when it matches; HookEnv is
	// bv's --hook-env, the parent variables an approved hook may read.
	TrustHooks string   `json:"trust_hooks"`
	HookEnv    []string `json:"hook_env"`
	// DiffSince is bv v0.29.0's --diff-since beside an export: the revision
	// whose scoped snapshot diff the report renders as its "Changes since"
	// summary. Only the built-in markdown, html and json formats take it.
	DiffSince string `json:"diff_since"`
}

// scopeRequest is the report's scope as bv's global flags give it.
func (r reportRequest) scopeRequest() scopeRequest {
	return scopeRequest{Label: r.Label, Recipe: r.Recipe, GraphRoot: r.GraphRoot, Repo: r.Repo}
}

// reportPayload is what the engine returns. The content always comes back,
// so a sandboxed caller can write it wherever its save panel allows.
type reportPayload struct {
	Content      string `json:"content"`
	Format       string `json:"format"`
	IncludeGraph bool   `json:"include_graph"`
	Template     string `json:"template"`
	Title        string `json:"title"`
	IssueCount   int    `json:"issue_count"`
	Bytes        int    `json:"bytes"`
	Path         string `json:"path"`
	// LabelMatches is how many beads carry the requested label, present only
	// when one was requested: bv warns when it is zero.
	LabelMatches *int `json:"label_matches,omitempty"`
	// HookPreOutput is what bv prints to stdout while the pre-export hooks
	// run, before its "Exporting" line; HookPostOutput what it prints after
	// the write, the post-export hooks and their summary. Both are bv's text
	// byte for byte, for the caller to print around its own progress line.
	HookPreOutput  string `json:"hook_pre_output,omitempty"`
	HookPostOutput string `json:"hook_post_output,omitempty"`
	// HookError is bv's stderr line and exit 1: a pre-export hook failed (and
	// nothing was written) or an `on_error: fail` post-export hook did (after
	// the write, when Path is set).
	HookError string `json:"hook_error,omitempty"`
}

// exportReport renders a report the way `bv --export` does.
func (s *Session) exportReport(req []byte) ([]byte, error) {
	var r reportRequest
	if err := decodeInto(req, &r); err != nil {
		return nil, err
	}

	var active *recipe.Recipe
	if r.Recipe != "" {
		var err error
		active, err = s.resolveRecipe(r.Recipe)
		if err != nil {
			return nil, err
		}
	}

	var defaults recipe.ExportConfig
	if active != nil {
		defaults = active.Export
	}
	options, err := export.ResolveReportOptions(defaults, export.ReportOverrides{
		Format: r.Format, IncludeGraph: r.IncludeGraph, Template: r.Template,
	})
	if err != nil {
		return nil, err
	}
	if r.Title != "" {
		options.Title = r.Title
	}
	// bv refuses the combination before anything runs — no hook, no write —
	// rather than render a report that silently drops the summary.
	if r.DiffSince != "" {
		if options.Template != "" {
			return nil, fmt.Errorf("--diff-since cannot be combined with custom --export-template; omit --diff-since or use built-in markdown, html, or json format")
		}
		if options.Format != "markdown" && options.Format != "html" && options.Format != "json" {
			return nil, fmt.Errorf("--diff-since is only supported with markdown, html, or json export formats (got %q)", options.Format)
		}
	}

	issues, analyzer, stats := s.snapshot()
	selected, labelMatches, err := s.reportSelection(issues, stats, r.scopeRequest(), active)
	if err != nil {
		return nil, err
	}

	// bv authorises and runs the pre-export hooks before any analysis or
	// rendering, so an unapproved hook fails fast and a pre-export step runs
	// before the output is generated.
	generatedAt := robotNow()
	var payload reportPayload
	var executor *hooks.Executor
	if r.Path != "" {
		hooksDir := ""
		if s.config.ExportHooks {
			hooksDir = r.HooksDir
			if hooksDir == "" {
				hooksDir, _ = os.Getwd()
			}
		}
		var pre strings.Builder
		executor, err = hooks.RunHooks(hooksDir, hooks.ExportContext{
			ExportPath:   r.Path,
			ExportFormat: options.Format,
			IssueCount:   len(selected),
			Timestamp:    generatedAt,
		}, !s.config.ExportHooks, hooks.ExecutionOptions{TrustDigest: r.TrustHooks, AllowEnv: r.HookEnv})
		if err != nil {
			return nil, err
		}
		if executor != nil {
			executor.SetLogger(func(msg string) { fmt.Fprintf(&pre, "  → %s\n", msg) })
			if err := executor.RunPreExport(); err != nil {
				payload.HookPreOutput = pre.String()
				payload.HookError = fmt.Sprintf("pre-export hook failed: %v", err)
				return json.Marshal(payload)
			}
			payload.HookPreOutput = pre.String()
		}
	}

	// bv's provenance, from its RobotContext envelope. The data hash is the
	// unscoped one, as bv's is under a label or recipe; source_authority and
	// authority_hash stay empty because vbx ranks no sources (ADR-023).
	// AuthorityComplete is bv's claimsProven — vbx never exports at a
	// revision, so bv's `&& asOf == ""` always holds.
	s.mu.RLock()
	source, kind := s.source, s.kind
	s.mu.RUnlock()
	options.GeneratedAt = generatedAt
	options.Readiness = s.readinessIndex()
	options.AuthorityComplete = s.claimsProven()
	if analyzer != nil {
		options.DataHash = analyzer.DataHash()
	}
	// Under a --graph-root bv hashes the subgraph instead, under a --repo the
	// repo's beads (scopeLoadedIssues).
	options.DataHash = scopedDataHash(issues, r.scopeRequest(), options.DataHash)
	options.SourcePath = source
	options.SourceKind = sourceKindForEnvelope(kind)

	if err := s.analyseReport(&options, issues, stats, selected, r.scopeRequest(), active != nil); err != nil {
		return nil, err
	}

	// bv computes the diff last, over the export's own scope, exactly as
	// --robot-diff computes its own (computeScopedDiffForCLI) — but without
	// --robot-diff's tracker annotation, which the report does not render.
	if r.DiffSince != "" {
		scoped, err := s.scopedDiff(r.DiffSince, r.scopeRequest())
		if err != nil {
			return nil, fmt.Errorf("Error computing diff since %s: %w", r.DiffSince, err)
		}
		options.Diff = scoped.diff
		options.DiffSince = r.DiffSince
	}

	// The whole visible set is the context — bv's issuesForSearch — so a
	// selected bead's blocker outside the selection still appears in the
	// graph.
	content, err := export.GenerateReport(selected, issues, options)
	if err != nil {
		return nil, fmt.Errorf("rendering report: %w", err)
	}

	payload.Content = string(content)
	payload.Format = options.Format
	payload.IncludeGraph = options.IncludeGraph
	payload.Template = options.Template
	payload.Title = options.Title
	payload.IssueCount = len(selected)
	payload.Bytes = len(content)
	payload.LabelMatches = labelMatches
	if r.Path != "" {
		if err := writeReport(&payload, r.Path, content, executor); err != nil {
			return nil, err
		}
	}
	return json.Marshal(payload)
}

// writeReport writes a rendered report to path and runs the post-export hooks
// the pre-export step already authorised — bv's export branch in cmd/bv, from
// the write to the post-export summary. The hooks themselves are bv's
// pkg/hooks: its loader, its trust check, its executor (environment,
// credential scrubbing, timeouts, on_error) and its summary. Only the
// printing is redirected, into the payload, because the engine has no stdout
// of its own; the text is bv's, line for line.
func writeReport(payload *reportPayload, path string, content []byte, executor *hooks.Executor) error {
	if err := os.WriteFile(path, content, 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	payload.Path = path

	if executor != nil {
		var post strings.Builder
		executor.SetLogger(func(msg string) { fmt.Fprintf(&post, "  → %s\n", msg) })
		postErr := executor.RunPostExport()
		if len(executor.Results()) > 0 {
			fmt.Fprintln(&post, executor.Summary())
		}
		payload.HookPostOutput = post.String()
		if postErr != nil {
			payload.HookError = fmt.Sprintf("Error: %v (export written to %s)", postErr, path)
		}
	}
	return nil
}

// reportSelection is the beads a report renders, in the order it renders
// them: bv's scopeLoadedIssues followed by its candidate filter in the export
// branch. A label narrows to the label's subgraph with its own beads as the
// candidates; a recipe then filters and orders those candidates, max_items
// cap included (unlike recipe_apply, which reports the uncapped count), with
// its metrics taken over the whole source, as bv's are.
func (s *Session) reportSelection(
	issues []model.Issue, stats *analysis.GraphStats, sc scopeRequest, active *recipe.Recipe,
) (selected []model.Issue, labelMatches *int, err error) {
	label := sc.Label
	if sc.rooted() || sc.repo() != "" {
		// bv's scopeLoadedIssues narrows to the repo's beads first, then to the
		// root's descendants after the label and before the recipe, and a
		// report renders its candidates.
		scoped, candidates, err := s.scopeSelection(issues, s.readinessIndex(), stats, sc)
		if err != nil {
			return nil, nil, err
		}
		if candidates != nil {
			scoped = onlyCandidates(scoped, candidates)
		}
		if label != "" {
			matches := len(analysis.ComputeLabelSubgraph(filterByRepo(issues, sc.repo()), label).CoreIssues)
			labelMatches = &matches
		}
		return scoped, labelMatches, nil
	}
	selected = issues
	var candidates map[string]bool
	if label != "" {
		subgraph := analysis.ComputeLabelSubgraph(issues, label)
		candidates = make(map[string]bool, len(subgraph.CoreIssues))
		for _, id := range subgraph.CoreIssues {
			candidates[id] = true
		}
		matches := len(subgraph.CoreIssues)
		labelMatches = &matches
		selected = make([]model.Issue, 0, len(subgraph.AllIssues))
		for _, id := range subgraph.AllIssues {
			if issue, ok := subgraph.IssueMap[id]; ok {
				selected = append(selected, issue)
			}
		}
	}
	if candidates != nil {
		selected = onlyCandidates(selected, candidates)
	}
	if active != nil {
		applied, err := recipe.Apply(selected, s.recipeMetrics(issues, active, stats), active, robotNow())
		if err != nil {
			return nil, nil, fmt.Errorf("recipe %s: %w", active.Name, err)
		}
		selected = applied
	}
	return selected, labelMatches, nil
}

// analyseReport is the analysis bv's export branch runs before rendering.
//
// bv v0.27.0 analyses the report whenever it shows a graph or metrics, so each
// exported node carries its PageRank. Since v0.28.0 the analysis runs over
// GraphIssues — the label's subgraph, or the topology a recipe selected from —
// with the recipe's unblock scope, and a markdown report always gets one: the
// renderer is handed the analyzer, the ids it shows and an ETA context, and
// adds a root-blocker and an "ETA Forecast" row to each bead. The candidates
// are the beads the label or recipe selected.
func (s *Session) analyseReport(
	options *export.ReportOptions, issues []model.Issue, stats *analysis.GraphStats,
	selected []model.Issue, sc scopeRequest, scoped bool,
) error {
	needsStats := options.IncludeGraph || len(options.Metrics) > 0 || options.View.ShowMetrics ||
		reportColumnsNeedStats(options.View.Columns)
	// bv v0.29.0 analyses an HTML report as it does a Markdown one: both
	// carry the decision intel, which needs the analyzer and the stats.
	// bv v0.30.0 adds the JSON report to them, with the same intel.
	markdown := options.Format == "markdown" || options.Format == "html" || options.Format == "json"
	if !needsStats && !markdown {
		return nil
	}
	scope, err := s.graphScopeOf(issues, options.Readiness, stats, sc)
	if err != nil {
		return err
	}
	graphIssues := scope.issues
	if len(graphIssues) == 0 {
		graphIssues = issues
	}
	if len(graphIssues) == 0 {
		return nil
	}
	var candidates map[string]bool
	if scoped || sc.Label != "" || sc.rooted() {
		candidates = make(map[string]bool, len(selected))
		for _, issue := range selected {
			candidates[issue.ID] = true
		}
	}
	reportAnalyzer := analysis.NewAnalyzer(graphIssues)
	reportAnalyzer.SetNow(options.GeneratedAt)
	reportAnalyzer.SetReadinessScope(options.Readiness, candidates)
	// bv v0.29.0 ranks the report's priority hints with the feedback weights.
	if w := s.feedbackWeights(); w != nil {
		reportAnalyzer.SetWeights(*w)
	}
	if scope.unblock != nil {
		reportAnalyzer.SetUnblockScope(scope.unblock)
	}
	if needsStats {
		reportStats := reportAnalyzer.AnalyzeAsync(context.Background())
		reportStats.WaitForPhase2()
		options.GraphStats = reportStats
	}
	if !markdown {
		return nil
	}

	options.Analyzer = reportAnalyzer
	visible := make(map[string]bool, len(selected))
	for _, issue := range selected {
		visible[issue.ID] = true
	}
	options.VisibleIDs = visible
	velocity := scope.velocityOrIssues()
	if len(velocity) == 0 {
		velocity = graphIssues
	}
	// bv's resolveExportFullGraphStats: the ETA is measured against the
	// whole graph's analysis whenever the report's own does not cover it.
	etaStats := options.GraphStats
	if etaStats == nil || len(graphIssues) < len(velocity) {
		full := scope.analyzer(options.Readiness)
		if len(scope.issues) == 0 {
			full = analysis.NewAnalyzer(graphIssues)
			full.SetReadinessScope(options.Readiness, scope.candidates)
			full.SetNow(robotNow())
		}
		fullStats := full.Analyze()
		etaStats = &fullStats
	}
	// Without stats of its own the report's decision intel — risk, what-if,
	// cycle breaks — reads the ETA's (bv v0.29.0).
	if options.GraphStats == nil {
		options.GraphStats = etaStats
	}
	options.ETAContext = analysis.NewETAContext(velocity, etaStats, options.GeneratedAt.UTC())
	return s.attachReportIntel(options, scope, selected, graphIssues, velocity, etaStats, candidates, sc)
}

// onlyCandidates keeps the issues a candidate set names, in their order.
func onlyCandidates(issues []model.Issue, candidates map[string]bool) []model.Issue {
	kept := make([]model.Issue, 0, len(candidates))
	for _, issue := range issues {
		if candidates[issue.ID] {
			kept = append(kept, issue)
		}
	}
	return kept
}

// reportColumnsNeedStats is bv's check for a column that shows a graph metric:
// those reports are analysed before they are rendered.
func reportColumnsNeedStats(columns []string) bool {
	for _, col := range columns {
		switch strings.ToLower(strings.TrimSpace(col)) {
		case "pagerank", "page_rank", "pr", "betweenness", "bw", "eigenvector", "eigen",
			"hubs", "hub", "authorities", "authority", "auth",
			"critical_path", "critical_path_score", "criticalpath", "critical",
			"in_degree", "indegree", "out_degree", "outdegree",
			"slack", "kcore", "core_number", "k_core", "impact", "triage", "triage_score",
			"risk", "risk_score", "eta", "eta_days":
			return true
		}
	}
	return false
}
