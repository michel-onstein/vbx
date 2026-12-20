package engine

import (
	"strings"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/baseline"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	"github.com/Dicklesworthstone/beads_viewer/pkg/recipe"
)

// The scope alerts, drift and diff answer over, as bv 0.27 builds it.
//
// bv 0.27 stopped analysing a recipe's selection alone. Its RobotContext keeps
// the topology the recipe selected from (PreRecipeIssues, what GraphIssues()
// returns) and narrows only who may be reported: CandidateIDs are the
// recipe's picks, RecipeUnblockIDs the wider set a pick may be credited with
// unblocking. Alerts, drift and a --diff-since snapshot are all computed over
// that graph with those candidates, so a blocked dependent the recipe filtered
// out still counts as blocked and a cycle through it is still a cycle.
//
// robotView, which most commands read, keeps the post-recipe issue set
// (scope.go); this is the second reading of the same selection.

// graphScope is the issue set and the candidates an analysis runs over.
type graphScope struct {
	// issues is bv's GraphIssues(): the topology to analyse.
	issues []model.Issue
	// candidates are the beads a command may report. Nil means every bead of
	// issues; an empty map means none.
	candidates map[string]bool
	// unblock is the recipe's wider downstream-unblock eligibility. Nil means
	// the candidates.
	unblock map[string]bool
	// velocity is bv's RobotContext.VelocityIssues: the beads closure velocity
	// and the historical baselines are measured over. Nil means the graph's
	// own candidates. A recipe that filtered closed beads out must not erase
	// the history they made, so it keeps its domain filters and drops its
	// status ones; a label keeps its core.
	velocity []model.Issue
	// rootSource is bv's GraphRootSourceIssues: the topology a --graph-root is
	// validated and extracted against. Under a recipe that is the topology it
	// selected from, even when every pick is blocked.
	rootSource []model.Issue
	// recipe is the recipe the scope applied, nil without one.
	recipe bool
}

// graphScopeOf is bv's scopeLoadedIssues followed by RobotContext.GraphIssues,
// over any bead set: the live beads, or a revision's. readiness is the
// authority for source, whose readiness a scoped analysis shares.
func (s *Session) graphScopeOf(
	source []model.Issue, readiness *model.ReadinessIndex, stats *analysis.GraphStats,
	sc scopeRequest,
) (graphScope, error) {
	if sc.Label == "" && sc.Recipe == "" && !sc.rooted() {
		return graphScope{issues: source, rootSource: source}, nil
	}

	// Label first, then the --graph-root: the subgraph and its core, with no
	// recipe applied.
	pre, labelCandidates, err := s.scopeSelection(source, readiness, stats, scopeRequest{Label: sc.Label, GraphRoot: sc.GraphRoot})
	if err != nil {
		return graphScope{}, err
	}
	if sc.Recipe == "" {
		return graphScope{
			issues: pre, candidates: labelCandidates, rootSource: pre,
			velocity: onlyCandidates(pre, labelCandidates),
		}, nil
	}

	applied, _, err := s.scopeSelection(source, readiness, stats, sc)
	if err != nil {
		return graphScope{}, err
	}
	candidates := make(map[string]bool, len(applied))
	for _, issue := range applied {
		if labelCandidates == nil || labelCandidates[issue.ID] {
			candidates[issue.ID] = true
		}
	}

	// GraphIssues: the recipe's own selection when it selected nothing, the
	// topology it selected from otherwise.
	graph := applied
	if len(candidates) > 0 && len(pre) > 0 {
		graph = pre
	}

	active, err := s.resolveRecipe(sc.Recipe)
	if err != nil {
		return graphScope{}, err
	}
	recipeIssues := pre
	if labelCandidates != nil {
		recipeIssues = onlyCandidates(pre, labelCandidates)
	}
	// What a pick may be credited with unblocking: whatever the recipe's type,
	// assignee, repo, tag and id-prefix filters admit, unless its status filter keeps only closed
	// beads, plus the picks themselves.
	unblockRecipe := recipe.Recipe{
		Name: active.Name,
		Filters: recipe.FilterConfig{
			Type:        active.Filters.Type,
			Assignee:    active.Filters.Assignee,
			Repo:        active.Filters.Repo,
			Tags:        active.Filters.Tags,
			ExcludeTags: active.Filters.ExcludeTags,
			IDPrefix:    active.Filters.IDPrefix,
		},
	}
	admitted, err := recipe.Apply(recipeIssues, recipe.Metrics{}, &unblockRecipe, robotNow())
	if err != nil {
		admitted = recipeIssues
	}
	unblock := make(map[string]bool, len(candidates))
	if statusListAllowsNonClosed(active.Filters.Status) {
		for _, issue := range admitted {
			if issue.Status.IsClosed() || issue.Status.IsTombstone() {
				continue
			}
			unblock[issue.ID] = true
		}
	}
	for id := range candidates {
		unblock[id] = true
	}

	// The velocity set keeps the recipe's domain filters and drops the ones
	// about state, so the closed beads a status filter hid still count.
	velocityFilters := active.Filters
	velocityFilters.Status = nil
	velocityFilters.Actionable = nil
	velocityFilters.HasBlockers = nil
	velocityFilters.UpdatedAfter = ""
	velocityFilters.UpdatedBefore = ""
	velocityRecipe := recipe.Recipe{Name: active.Name, Filters: velocityFilters}
	velocity, err := recipe.Apply(recipeIssues, recipe.Metrics{}, &velocityRecipe, robotNow())
	if err != nil {
		velocity = recipeIssues
	}
	if velocity == nil {
		velocity = []model.Issue{}
	}

	rootSource := graph
	if len(pre) > 0 {
		rootSource = pre
	}
	return graphScope{
		issues: graph, candidates: candidates, unblock: unblock,
		velocity: velocity, rootSource: rootSource, recipe: true,
	}, nil
}

// velocityIssues is bv's RobotContext.VelocityIssues for the triage options:
// nil leaves the choice to the analysis, which then measures the candidates.
func (g graphScope) velocityIssues() []model.Issue {
	if g.candidates != nil && len(g.candidates) == 0 {
		return []model.Issue{}
	}
	return g.velocity
}

// velocityOrIssues is bv's RobotContext.VelocityIssues where the scope sets no
// velocity set of its own: the graph's issues.
func (g graphScope) velocityOrIssues() []model.Issue {
	if v := g.velocityIssues(); v != nil {
		return v
	}
	return g.issues
}

// graphScopeFor is graphScopeOf over the session's own beads.
func (s *Session) graphScopeFor(sc scopeRequest) (graphScope, error) {
	issues, _, stats := s.snapshot()
	return s.graphScopeOf(issues, s.readinessIndex(), stats, sc)
}

// rootInScope is bv's isGraphRootInActiveScope: under a recipe the root may be
// anything the recipe credits unblocks to, otherwise one of the candidates.
func (g graphScope) rootInScope(root string) bool {
	if root == "" {
		return true
	}
	if g.recipe && g.unblock != nil {
		return g.unblock[root]
	}
	if g.candidates != nil {
		return g.candidates[root]
	}
	return true
}

// statusListAllowsNonClosed is bv's recipeStatusListAllowsNonClosed: an empty
// list allows everything (the caller's len check), a list allows it when one
// status is neither closed nor a tombstone.
func statusListAllowsNonClosed(statuses []string) bool {
	if len(statuses) == 0 {
		return true
	}
	for _, status := range statuses {
		st := model.Status(strings.ToLower(strings.TrimSpace(status)))
		if !st.IsClosed() && !st.IsTombstone() {
			return true
		}
	}
	return false
}

// analyzer is bv's RobotContext.GraphAnalyzer: the graph, with the source's
// readiness, the candidates and the unblock scope, at the pinned clock.
func (g graphScope) analyzer(readiness *model.ReadinessIndex) *analysis.Analyzer {
	an := analysis.NewAnalyzer(g.issues)
	an.SetReadinessScope(readiness, g.candidates)
	if g.unblock != nil {
		an.SetUnblockScope(g.unblock)
	}
	an.SetNow(robotNow())
	return an
}

// scopedMeasures are what a baseline records about a scoped graph: the counts,
// the leaders of each metric and the cycles, all restricted to candidates.
type scopedMeasures struct {
	stats  baseline.GraphStats
	top    baseline.TopMetrics
	cycles [][]string
}

// measureScope is the body --robot-alerts, --check-drift and --diff-since share
// in bv: analyse the graph, then count over the candidates alone. The
// partition is the analyzer's own (CountStatusPartition) rather than a count of
// statuses, so a bead waiting on a blocker is blocked and a deferred one is
// neither.
func measureScope(g graphScope, an *analysis.Analyzer, stats *analysis.GraphStats) scopedMeasures {
	partition := an.CountStatusPartition()
	open := 0
	for _, issue := range g.issues {
		if !an.IsCandidate(issue.ID) {
			continue
		}
		if issue.Status == model.StatusOpen || issue.Status == model.StatusInProgress {
			open++
		}
	}
	cycles := filterCyclesForCandidates(stats.Cycles(), g.candidates)
	nodes, edges, density := scopedGraphTotals(g.issues, stats, g.candidates)
	return scopedMeasures{
		stats: baseline.GraphStats{
			NodeCount:       nodes,
			EdgeCount:       edges,
			Density:         density,
			OpenCount:       open,
			ClosedCount:     partition.Closed,
			BlockedCount:    partition.Blocked,
			CycleCount:      len(cycles),
			ActionableCount: partition.Actionable,
		},
		top: baseline.TopMetrics{
			PageRank:     scopedMetricItems(stats.PageRank(), 10, g.candidates),
			Betweenness:  scopedMetricItems(stats.ActiveBetweenness(), 10, g.candidates),
			CriticalPath: scopedMetricItems(stats.CriticalPathScore(), 10, g.candidates),
			Hubs:         scopedMetricItems(stats.Hubs(), 10, g.candidates),
			Authorities:  scopedMetricItems(stats.Authorities(), 10, g.candidates),
		},
		cycles: cycles,
	}
}

// scopedMetricItems is bv's buildScopedMetricItems: the leaders among the
// candidates.
func scopedMetricItems(metrics map[string]float64, limit int, candidates map[string]bool) []baseline.MetricItem {
	if candidates == nil {
		return topMetricItems(metrics, limit)
	}
	kept := make(map[string]float64, len(metrics))
	for id, value := range metrics {
		if candidates[id] {
			kept[id] = value
		}
	}
	return topMetricItems(kept, limit)
}

// filterCyclesForCandidates is bv's: a cycle is kept when any member is a
// candidate. Nil candidates keep every cycle.
func filterCyclesForCandidates(cycles [][]string, candidates map[string]bool) [][]string {
	if candidates == nil || len(cycles) == 0 {
		return cycles
	}
	kept := make([][]string, 0, len(cycles))
	for _, cycle := range cycles {
		for _, id := range cycle {
			if candidates[id] {
				kept = append(kept, cycle)
				break
			}
		}
	}
	return kept
}

// scopedGraphTotals is bv's scopedGraphTotalsForCLI: the nodes, blocking edges
// and density among the candidates alone. Without candidates it is the
// analysis's own.
func scopedGraphTotals(issues []model.Issue, stats *analysis.GraphStats, candidates map[string]bool) (int, int, float64) {
	if candidates == nil {
		return stats.NodeCount, stats.EdgeCount, stats.Density
	}
	present := make(map[string]bool, len(candidates))
	for _, issue := range issues {
		if issue.ID != "" && candidates[issue.ID] {
			present[issue.ID] = true
		}
	}
	nodes := len(present)
	edges := 0
	for _, issue := range issues {
		if !present[issue.ID] {
			continue
		}
		seen := make(map[string]bool)
		for _, dep := range issue.Dependencies {
			if dep == nil || !dep.Type.IsBlocking() || dep.DependsOnID == issue.ID || seen[dep.DependsOnID] {
				continue
			}
			if present[dep.DependsOnID] {
				seen[dep.DependsOnID] = true
				edges++
			}
		}
	}
	density := 0.0
	if nodes > 1 {
		density = float64(edges) / float64(nodes*(nodes-1))
	}
	return nodes, edges, density
}

// baselineScope is bv's baselineScopeForContext: the label and recipe a
// baseline was taken under, nil when it was the whole workspace.
func (s *Session) baselineScope(sc scopeRequest) *baseline.BaselineScope {
	s.mu.RLock()
	kind := s.kind
	s.mu.RUnlock()
	scope := baseline.BaselineScope{
		Label:     strings.TrimSpace(sc.Label),
		Recipe:    strings.TrimSpace(sc.Recipe),
		GraphRoot: strings.TrimSpace(sc.GraphRoot),
		Workspace: kind == "workspace",
	}
	if scope == (baseline.BaselineScope{}) {
		return nil
	}
	return &scope
}
