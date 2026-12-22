package engine

import (
	"fmt"
	"strings"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	"github.com/Dicklesworthstone/beads_viewer/pkg/recipe"
)

// bv 0.26.0's --label and --recipe are global scopes, not per-command
// filters. Its scopeLoadedIssues (cmd/bv/main.go) runs once, before any robot
// handler:
//
//   - --label swaps the loaded issues for the label subgraph's AllIssues — the
//     labelled beads plus their direct dependency neighbours — and makes the
//     labelled CoreIssues the candidates, the beads a command may recommend.
//     An unknown label is an empty selection that still carries its envelope.
//   - --recipe then runs recipe.Apply over the candidates (every issue when
//     there is no label), and the issues become exactly what it selected, in
//     its order, max_items cut included. The label's neighbours are dropped:
//     under both flags the analysis set is the recipe's selection of the
//     labelled beads. The recipe's metrics are taken over the whole source.
//
// Every handler then analyses that set afresh through RobotContext.Analyzer,
// while the envelope keeps the unscoped data hash, names the flags in `scope`
// — the recipe as it was given, a path included — and hashes the candidates
// into scope_hash.
//
// vbx ports that one step here, and every scope-aware method reads its issues,
// analyzer and provenance scope from it, so no command carries its own copy of
// the rule. bv exports no function doing the selection, which is why it is
// ported rather than called; the recipe itself is applied by bv's own
// recipe.Apply.

// scopeRequest is the scope every scope-aware method accepts: bv's --label
// and --recipe. Request structs embed it, so the JSON keys are the same
// everywhere.
type scopeRequest struct {
	Label string `json:"label"`
	// Recipe is a recipe name or a .yaml/.yml path, resolved as bv resolves
	// --recipe (resolveRecipe).
	Recipe string `json:"recipe"`
	// GraphRoot is bv v0.30.0's --graph-root, which scopes every robot command
	// to the descendant subgraph of one bead. triage, next and graph take it
	// through their own request fields, as they did before it was global.
	GraphRoot string `json:"graph_root"`
	// Repo is bv's --repo: before any label, root or recipe, the issues are
	// narrowed to those filterByRepo keeps — an id prefix, or a source_repo —
	// and the envelope's data hash becomes that set's own.
	Repo string `json:"repo"`
}

// rooted reports whether the request names a --graph-root.
func (sc scopeRequest) rooted() bool { return strings.TrimSpace(sc.GraphRoot) != "" }

// repo is the request's --repo, trimmed as bv trims it where it reaches the
// robot context.
func (sc scopeRequest) repo() string { return strings.TrimSpace(sc.Repo) }

// scopes reports whether the request names any scope at all.
func (sc scopeRequest) scopes() bool {
	return sc.Label != "" || sc.Recipe != "" || sc.rooted() || sc.repo() != ""
}

// robotView is the issue set a robot method answers over.
type robotView struct {
	// issues is the analysis set: the session's visible beads, or the scoped
	// selection.
	issues []model.Issue
	// analyzer and stats are the session's own when unscoped, and built
	// afresh over issues when scoped; scoped stats have finished Phase 2.
	analyzer *analysis.Analyzer
	stats    *analysis.GraphStats
	// candidates are the beads a command may recommend. Nil means all of
	// issues; an empty map — an unknown label — means none.
	candidates map[string]bool
	// dataHash is the unscoped data hash in both cases, as bv's envelope
	// carries it.
	dataHash string
	// scope is the provenance scope behind scope_hash and the envelope's
	// `scope`.
	scope provenanceScope
	// asOf is the revision the view was read at, nil for the present.
	asOf *asOfInfo
}

// scoped reports whether a label, a recipe, a --graph-root or a --repo
// narrowed the view.
func (v robotView) scoped() bool {
	return v.scope.label != "" || v.scope.recipe != "" || v.scope.graphRoot != "" || v.scope.repo != ""
}

// wholeView is the session's whole analysis set, unscoped.
func (s *Session) wholeView() robotView {
	v, _ := s.view(scopeRequest{})
	return v
}

// view returns the session's analysis set under the request's scope, or the
// whole set when it names none. Only a recipe can fail: one that names no
// recipe, or a file that does not load, is bv's error.
func (s *Session) view(sc scopeRequest) (robotView, error) {
	issues, analyzer, stats := s.snapshot()
	v := robotView{issues: issues, analyzer: analyzer, stats: stats}
	if analyzer != nil {
		v.dataHash = analyzer.DataHash()
	}
	if !sc.scopes() {
		return v, nil
	}

	scoped, candidates, err := s.scopeSelection(issues, s.readinessIndex(), stats, sc)
	if err != nil {
		return robotView{}, err
	}
	v.dataHash = scopedDataHash(issues, sc, v.dataHash)

	// The scoped analyzer is this call's alone; the methods that read its
	// clock pin it through pinClock exactly as they pin the session's.
	an, st := s.analyse(scoped, s.readinessIndex(), candidates)
	st.WaitForPhase2()

	v.issues, v.analyzer, v.stats, v.candidates = scoped, an, st, candidates
	// scope_hash hashes the beads a command may pick from: the label's core,
	// narrowed to what the recipe selected.
	selected := make([]string, 0, len(scoped))
	for _, issue := range scoped {
		if candidates == nil || candidates[issue.ID] {
			selected = append(selected, issue.ID)
		}
	}
	v.scope = provenanceScope{
		label: sc.Label, recipe: sc.Recipe, graphRoot: strings.TrimSpace(sc.GraphRoot), repo: sc.repo(),
		candidates: selected,
	}
	return v, nil
}

// scopeSelection is the selection half of bv's scopeLoadedIssues, over any
// issue set: the label subgraph and its core candidates, then the recipe over
// those candidates. It is separate from view because bv 0.26 runs the same
// selection over a --diff-since revision's beads, with that revision's own
// readiness (vbx-hj1). stats may be nil, in which case a recipe that sorts on
// graph metrics analyses source afresh. The recipe is resolved once per call;
// an unknown recipe is bv's error.
func (s *Session) scopeSelection(
	source []model.Issue, readiness *model.ReadinessIndex, stats *analysis.GraphStats,
	sc scopeRequest,
) ([]model.Issue, map[string]bool, error) {
	scoped := source
	var candidates map[string]bool
	if repo := sc.repo(); repo != "" {
		// bv's --repo comes first, and its beads are the candidates until a
		// label or root narrows them.
		scoped = filterByRepo(source, repo)
		candidates = make(map[string]bool, len(scoped))
		for _, issue := range scoped {
			candidates[issue.ID] = true
		}
	}
	if sc.Label != "" {
		subgraph := analysis.ComputeLabelSubgraph(scoped, sc.Label)
		scoped = make([]model.Issue, 0, len(subgraph.AllIssues))
		for _, id := range subgraph.AllIssues {
			if issue, ok := subgraph.IssueMap[id]; ok {
				scoped = append(scoped, issue)
			}
		}
		candidates = make(map[string]bool, len(subgraph.CoreIssues))
		for _, id := range subgraph.CoreIssues {
			candidates[id] = true
		}
	}

	if sc.rooted() {
		sub, found := rootedSubgraph(scoped, candidates, sc.GraphRoot)
		if !found {
			return nil, nil, errRootNotFound(strings.TrimSpace(sc.GraphRoot))
		}
		inRoot := make(map[string]bool, len(sub))
		for _, issue := range sub {
			inRoot[issue.ID] = true
		}
		// bv narrows the candidates to the subgraph, whatever the label made
		// them.
		narrowed := make(map[string]bool, len(inRoot))
		for id := range inRoot {
			if candidates == nil || candidates[id] {
				narrowed[id] = true
			}
		}
		scoped, candidates = sub, narrowed
	}

	if sc.Recipe != "" {
		active, err := s.resolveRecipe(sc.Recipe)
		if err != nil {
			return nil, nil, err
		}
		selection := scoped
		if candidates != nil {
			selection = onlyCandidates(scoped, candidates)
		}
		metrics := s.recipeMetrics(source, active, stats)
		metrics.Readiness = readiness
		// Capped, unlike recipe_apply: bv hands the recipe to Apply as it is.
		applied, err := recipe.Apply(selection, metrics, active, robotNow())
		if err != nil {
			return nil, nil, fmt.Errorf("recipe %s: %w", active.Name, err)
		}
		if sc.rooted() && len(applied) == 0 {
			if err := recipeRootFallback(selection, active, strings.TrimSpace(sc.GraphRoot)); err != nil {
				return nil, nil, err
			}
		}
		scoped = applied
	}
	return scoped, candidates, nil
}

// recipeRootFallback is the end of bv's recipe step under a --graph-root, for
// a recipe that selected nothing: bv keeps the root only where it is one the
// recipe may credit unblocks to (a non-closed bead its domain filters admit,
// unless its status list keeps only closed ones), or where the root matches
// the recipe's status and domain filters (P29-2), which is how a closed-only
// or domain-filtered recipe still answers, empty, on an epic root. Otherwise
// bv's "Root issue not found". selection is the rooted subgraph the recipe ran
// over.
func recipeRootFallback(selection []model.Issue, active *recipe.Recipe, root string) error {
	domain := recipe.FilterConfig{
		Type: active.Filters.Type, Assignee: active.Filters.Assignee, Repo: active.Filters.Repo,
		Tags: active.Filters.Tags, ExcludeTags: active.Filters.ExcludeTags, IDPrefix: active.Filters.IDPrefix,
	}
	admitted, err := recipe.Apply(selection, recipe.Metrics{}, &recipe.Recipe{Name: active.Name, Filters: domain}, robotNow())
	if err != nil {
		admitted = selection
	}
	if statusListAllowsNonClosed(active.Filters.Status) {
		for _, issue := range admitted {
			if issue.ID == root && !issue.Status.IsClosed() && !issue.Status.IsTombstone() {
				return nil
			}
		}
	}
	domain.Status = active.Filters.Status
	matched, err := recipe.Apply(selection, recipe.Metrics{}, &recipe.Recipe{Name: active.Name, Filters: domain}, robotNow())
	if err == nil {
		for _, issue := range matched {
			if issue.ID == root {
				return nil
			}
		}
	}
	return errRootNotFound(root)
}

// seedHash is the data hash a triage may seed its analyzer with: only the
// unscoped one describes the issues it analyses, so a scoped view seeds
// nothing — bv's DataHashMatchesIssues.
func (v robotView) seedHash() string {
	if v.scoped() {
		return ""
	}
	return v.dataHash
}

// scopedView is view for a request whose scope is its only use of the
// request's label and recipe keys; any other key is the method's own.
func (s *Session) scopedView(req []byte) (robotView, error) {
	sc, err := parseScopeRequest(req)
	if err != nil {
		return robotView{}, err
	}
	return s.view(sc)
}

// parseScopeRequest decodes the scope of a method that takes nothing else. A
// request that is absent or names no scope is the unscoped view.
func parseScopeRequest(req []byte) (scopeRequest, error) {
	return decode[scopeRequest](req)
}

// rootedSubgraph is the half of bv's scopeLoadedIssues that extracts a
// --graph-root: the descendants of the root among the issues, found only when
// the root is one of the candidates the label left (nil means all).
func rootedSubgraph(issues []model.Issue, candidates map[string]bool, root string) ([]model.Issue, bool) {
	root = strings.TrimSpace(root)
	if candidates != nil && !candidates[root] {
		return nil, false
	}
	return descendantSubgraph(issues, root)
}

// rootedDataHash is the data hash bv's envelope carries under a --graph-root:
// the rooted subgraph's own, taken before any recipe narrows it further.
func rootedDataHash(source []model.Issue, sc scopeRequest) string {
	source, candidates := repoIssues(source, sc.repo())
	if sc.Label != "" {
		candidates = candidatesAfterLabel(source, sc.Label)
	}
	subgraph, _ := rootedSubgraph(scopedLabelIssues(source, sc.Label), candidates, sc.GraphRoot)
	return analysis.ComputeDataHash(subgraph)
}

// scopedDataHash is the data hash bv's envelope carries under a scope:
// the rooted subgraph's under a --graph-root, the repo-filtered source's
// under a --repo, and otherwise whole, the source's own — given, since the
// session's analyzer already holds it.
func scopedDataHash(source []model.Issue, sc scopeRequest, whole string) string {
	switch {
	case sc.rooted():
		return rootedDataHash(source, sc)
	case sc.repo() != "":
		return analysis.ComputeDataHash(filterByRepo(source, sc.repo()))
	}
	return whole
}

// repoIssues is the source after bv's --repo, with the candidates it makes:
// the source itself and nil without one.
func repoIssues(source []model.Issue, repo string) ([]model.Issue, map[string]bool) {
	if repo == "" {
		return source, nil
	}
	kept := filterByRepo(source, repo)
	candidates := make(map[string]bool, len(kept))
	for _, issue := range kept {
		candidates[issue.ID] = true
	}
	return kept, candidates
}

// filterByRepo is bv's filterByRepo (cmd/bv/main.go): the issues whose id
// starts with the filter, case-insensitively — or, for a filter that does not
// end in a separator, with the filter and a "-", ":" or "_" — plus those
// whose source_repo starts with it. bv does not export it.
func filterByRepo(issues []model.Issue, repoFilter string) []model.Issue {
	if repoFilter == "" {
		return issues
	}
	filterLower := strings.ToLower(repoFilter)
	flexible := !strings.HasSuffix(repoFilter, "-") &&
		!strings.HasSuffix(repoFilter, ":") &&
		!strings.HasSuffix(repoFilter, "_")
	var result []model.Issue
	for _, issue := range issues {
		idLower := strings.ToLower(issue.ID)
		if strings.HasPrefix(idLower, filterLower) {
			result = append(result, issue)
			continue
		}
		if flexible && (strings.HasPrefix(idLower, filterLower+"-") ||
			strings.HasPrefix(idLower, filterLower+":") ||
			strings.HasPrefix(idLower, filterLower+"_")) {
			result = append(result, issue)
			continue
		}
		if issue.SourceRepo != "" && issue.SourceRepo != "." &&
			strings.HasPrefix(strings.ToLower(issue.SourceRepo), filterLower) {
			result = append(result, issue)
		}
	}
	return result
}

// isRootNotFound reports whether err is bv's "Root issue not found".
func isRootNotFound(err error) bool {
	return err != nil && strings.HasPrefix(err.Error(), "Root issue not found")
}

// scopedLabelIssues is the issue set after the label step alone: the label's
// subgraph, or the whole source without one.
func scopedLabelIssues(source []model.Issue, label string) []model.Issue {
	if label == "" {
		return source
	}
	subgraph := analysis.ComputeLabelSubgraph(source, label)
	out := make([]model.Issue, 0, len(subgraph.AllIssues))
	for _, id := range subgraph.AllIssues {
		if issue, ok := subgraph.IssueMap[id]; ok {
			out = append(out, issue)
		}
	}
	return out
}

// candidatesAfterLabel is the label's core beads, nil without a label.
func candidatesAfterLabel(source []model.Issue, label string) map[string]bool {
	if label == "" {
		return nil
	}
	subgraph := analysis.ComputeLabelSubgraph(source, label)
	out := make(map[string]bool, len(subgraph.CoreIssues))
	for _, id := range subgraph.CoreIssues {
		out[id] = true
	}
	return out
}
