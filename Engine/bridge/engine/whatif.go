package engine

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// bv's --robot-whatif and --robot-check-dep: what completing beads would
// unblock, and whether proposed blocking edges are safe to add or remove.
// Both are bv v0.30.0's handlers (handleRobotWhatIf, handleRobotCheckDep in
// cmd/bv/robot_registry.go) over bv's own analysis; only the request parsing
// and the envelope are vbx's.

// whatIfRequest is what_if's request: bv's comma-separated ids (vbx-cli's
// --id), the scope, and the opt-in not-ready label-class.
type whatIfRequest struct {
	scopeRequest
	IDs            string `json:"ids"`
	NotReadyLabels string `json:"not_ready_labels"`
}

// whatIf simulates completing one bead or several. One id answers bv's
// single result; more answer its batch result, whose synergy lists the beads
// only the whole batch unblocks. vbx returns either at the payload's top
// level, where bv nests them under `result` and `batch_result`.
func (s *Session) whatIf(req []byte) ([]byte, error) {
	var r whatIfRequest
	if err := decodeInto(req, &r); err != nil {
		return nil, err
	}
	var targets []string
	seen := map[string]bool{}
	for _, part := range strings.Split(r.IDs, ",") {
		id := strings.TrimSpace(part)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		targets = append(targets, id)
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("Error handling --robot-whatif: --robot-whatif requires an issue ID (or comma-separated IDs)")
	}
	v, err := s.view(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	g, err := s.graphScopeFor(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	readiness := s.readinessWithLabels(r.NotReadyLabels)
	an := g.analyzer(readiness)
	// bv analyses synchronously here, Phase 2 included: the delta's depth
	// reads the critical path.
	stats := an.Analyze()
	now := an.Now()

	byID := make(map[string]model.Issue, len(g.issues))
	for _, issue := range g.issues {
		byID[issue.ID] = issue
	}
	historical, claimsProven := v.asOf != nil, s.claimsProven()
	annotate := func(id string) (bool, bool, *model.IssueActions) {
		issue, ok := byID[id]
		if !ok {
			return false, false, nil
		}
		return annotateReadiness(issue, readiness, now, historical, claimsProven)
	}

	if len(targets) == 1 {
		result := an.ComputeWhatIf(targets[0], &stats)
		if result == nil {
			return nil, fmt.Errorf("Issue not found: %s", targets[0])
		}
		result.Claimable, result.NotReady, result.Actions = annotate(targets[0])
		return s.envelope(result, v.dataHash, v.scope, envelopeFull)
	}
	batch := an.ComputeWhatIfBatch(targets, &stats)
	if batch == nil {
		return nil, fmt.Errorf("Issues not found: %s", strings.Join(targets, ", "))
	}
	if len(batch.MissingIDs) > 0 {
		return nil, fmt.Errorf("Issue(s) not found: %s", strings.Join(batch.MissingIDs, ", "))
	}
	for i := range batch.Issues {
		item := &batch.Issues[i]
		item.Claimable, item.NotReady, item.Actions = annotate(item.IssueID)
	}
	return s.envelope(batch, v.dataHash, v.scope, envelopeFull)
}

// checkDepRequest is check_dep's request: bv's edge list (vbx-cli's --id),
// `from:to` or `remove:from:to`, comma-separated, and the scope.
type checkDepRequest struct {
	scopeRequest
	Edges string `json:"edges"`
}

// checkDepEdge is bv v0.30.0's robotCheckDepEdgeResult.
type checkDepEdge struct {
	Operation            string   `json:"operation,omitempty"`
	FromID               string   `json:"from_id"`
	ToID                 string   `json:"to_id"`
	CanAdd               bool     `json:"can_add"`
	CanRemove            *bool    `json:"can_remove,omitempty"`
	Exists               *bool    `json:"exists,omitempty"`
	AlreadyExists        bool     `json:"already_exists"`
	WouldCycle           bool     `json:"would_cycle"`
	CyclePath            []string `json:"cycle_path,omitempty"`
	CyclesBefore         *int     `json:"cycles_before,omitempty"`
	CyclesAfter          *int     `json:"cycles_after,omitempty"`
	CyclesBroken         *int     `json:"cycles_broken,omitempty"`
	WouldBreakAllCycles  *bool    `json:"would_break_all_cycles,omitempty"`
	CyclesTruncated      *bool    `json:"cycles_truncated,omitempty"`
	NewlyUnblocked       []string `json:"newly_unblocked,omitempty"`
	WouldBlockActionable bool     `json:"would_block_actionable"`
	CrossRepo            bool     `json:"cross_repo"`
	MissingIDs           []string `json:"missing_ids,omitempty"`
	Warning              string   `json:"warning,omitempty"`
	Command              string   `json:"command,omitempty"`
}

// checkDepPayload is bv's output beside the envelope.
type checkDepPayload struct {
	AllSafe      bool           `json:"all_safe"`
	CheckedCount int            `json:"checked_count"`
	CycleCount   int            `json:"cycle_count"`
	Results      []checkDepEdge `json:"results"`
}

type depPair struct {
	from, to string
	remove   bool
}

// parseDepPairs is bv's edge-list grammar: blank entries are skipped, and a
// `remove:` prefix (any case) marks a removal when a `from:to` follows it.
// Its errors are bv's stderr lines, the handler's prefix included, since
// vbx-cli prints them bare.
func parseDepPairs(raw string) ([]depPair, error) {
	raw = strings.TrimSpace(raw)
	const missing = "Error handling --robot-check-dep: --robot-check-dep requires one or more fromID:toID or remove:fromID:toID pairs"
	if raw == "" {
		return nil, errors.New(missing)
	}
	var pairs []depPair
	for _, token := range strings.Split(raw, ",") {
		trimmed := strings.TrimSpace(token)
		if trimmed == "" {
			continue
		}
		remove, body := false, trimmed
		const prefix = "remove:"
		if len(trimmed) > len(prefix) && strings.EqualFold(trimmed[:len(prefix)], prefix) &&
			strings.Contains(trimmed[len(prefix):], ":") {
			remove, body = true, strings.TrimSpace(trimmed[len(prefix):])
		}
		from, to, ok := strings.Cut(body, ":")
		from, to = strings.TrimSpace(from), strings.TrimSpace(to)
		if !ok || from == "" || to == "" {
			return nil, fmt.Errorf("Error handling --robot-check-dep: invalid --robot-check-dep edge %q: expected fromID:toID or remove:fromID:toID", trimmed)
		}
		pairs = append(pairs, depPair{from: from, to: to, remove: remove})
	}
	if len(pairs) == 0 {
		return nil, errors.New(missing)
	}
	return pairs, nil
}

// checkDep validates proposed blocking edges against the whole graph, edge
// by edge, each one evaluated with the safe edges before it applied — so
// `a:b,b:c,c:a` finds the compound cycle. A `br dep add|remove` command is
// offered only where bv offers it: the present, proven claim authority (the
// live tracker, which only vbx-cli resolves — ADR-020), and both ends in one
// writable tracker.
func (s *Session) checkDep(req []byte) ([]byte, error) {
	var r checkDepRequest
	if err := decodeInto(req, &r); err != nil {
		return nil, err
	}
	pairs, err := parseDepPairs(r.Edges)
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
	candidates := g.candidates

	// bv validates against the full issue graph whatever the scope, so a
	// filter never hides an intermediate hop (P16A-2).
	baseIssues := s.wholeView().issues
	working := make([]model.Issue, len(baseIssues))
	indexOf := make(map[string]int, len(baseIssues))
	for i, issue := range baseIssues {
		cloned := issue
		if len(issue.Dependencies) > 0 {
			cloned.Dependencies = make([]*model.Dependency, len(issue.Dependencies))
			for j, dep := range issue.Dependencies {
				if dep != nil {
					copied := *dep
					cloned.Dependencies[j] = &copied
				}
			}
		}
		working[i] = cloned
		indexOf[issue.ID] = i
	}
	source := s.readinessIndex()
	readiness := source
	var resolvedStubs []model.Issue
	if source != nil {
		for _, id := range source.ResolvedIDs() {
			if _, ok := indexOf[id]; !ok {
				resolvedStubs = append(resolvedStubs, model.Issue{ID: id, Status: model.StatusTombstone})
			}
		}
	}
	if readiness == nil {
		readiness = model.NewReadinessIndex(working)
	}
	withStubs := func() []model.Issue {
		if len(resolvedStubs) == 0 {
			return working
		}
		combined := make([]model.Issue, 0, len(working)+len(resolvedStubs))
		combined = append(combined, working...)
		return append(combined, resolvedStubs...)
	}
	rebuildReadiness := func() { readiness = model.NewReadinessIndex(withStubs()) }
	now := robotNow()
	canEmitCommand := v.asOf == nil && s.claimsProven()
	workspace := s.kind == "workspace"

	parentChildren := map[string][]string{}
	for _, issue := range working {
		for _, dep := range issue.Dependencies {
			if dep != nil && dep.Type == model.DepParentChild && dep.DependsOnID != "" {
				parentChildren[dep.DependsOnID] = append(parentChildren[dep.DependsOnID], issue.ID)
			}
		}
	}
	readySelfOrDescendant := func(root string) bool {
		if readiness.Ready(root, now) {
			return true
		}
		visited := map[string]bool{root: true}
		queue := append([]string(nil), parentChildren[root]...)
		for len(queue) > 0 {
			current := queue[0]
			queue = queue[1:]
			if visited[current] {
				continue
			}
			visited[current] = true
			if i, ok := indexOf[current]; ok && (working[i].Status.IsClosed() || working[i].Status.IsTombstone()) {
				continue
			}
			if readiness.Ready(current, now) {
				return true
			}
			queue = append(queue, parentChildren[current]...)
		}
		return false
	}

	edgeCommand := func(verb string, from, to *model.Issue, rawFrom, rawTo string, crossRepo bool) string {
		if !canEmitCommand || (crossRepo && workspace) {
			return ""
		}
		cmdFrom, cmdTo, tracker := rawFrom, rawTo, "br"
		if from.Origin != nil || to.Origin != nil {
			a, b := from.Origin, to.Origin
			if a == nil || b == nil ||
				strings.TrimSpace(a.ReadOnlyReason) != "" || strings.TrimSpace(b.ReadOnlyReason) != "" {
				return ""
			}
			if a.Tracker != b.Tracker || a.Database != b.Database ||
				a.WorkingDirectory != b.WorkingDirectory || a.TrackerDirectory != b.TrackerDirectory ||
				a.Executable != b.Executable {
				return ""
			}
			if id := strings.TrimSpace(a.LocalID); id != "" {
				cmdFrom = id
			}
			if id := strings.TrimSpace(b.LocalID); id != "" {
				cmdTo = id
			}
			if verb == "add" && cmdFrom == cmdTo {
				return ""
			}
			if strings.EqualFold(strings.TrimSpace(a.Tracker), "bd") {
				tracker = "bd"
			}
		} else if workspace {
			return ""
		}
		if !isSafeDepCLIArg(cmdFrom) || !isSafeDepCLIArg(cmdTo) {
			return ""
		}
		if workspace {
			if from.Origin == nil || strings.TrimSpace(from.Origin.WorkingDirectory) == "" {
				return ""
			}
			return fmt.Sprintf("cd -- %s && %s dep %s %s %s", shellQuoteWord(from.Origin.WorkingDirectory),
				tracker, verb, shellQuoteWord(cmdFrom), shellQuoteWord(cmdTo))
		}
		return fmt.Sprintf("%s dep %s %s %s", tracker, verb, shellQuoteWord(cmdFrom), shellQuoteWord(cmdTo))
	}

	var scopedGraph map[string]bool
	if candidates != nil {
		scopedGraph = make(map[string]bool, len(g.issues)+len(candidates))
		for id := range candidates {
			scopedGraph[id] = true
		}
		for _, issue := range g.issues {
			scopedGraph[issue.ID] = true
		}
	}

	out := checkDepPayload{Results: make([]checkDepEdge, 0, len(pairs)), AllSafe: true}
	for _, p := range pairs {
		res := checkDepEdge{FromID: p.from, ToID: p.to}
		if p.remove {
			res.Operation = "remove"
		}
		fromIdx, fromOK := indexOf[p.from]
		toIdx, toOK := indexOf[p.to]
		var outOfScope []string
		if !fromOK {
			res.MissingIDs = append(res.MissingIDs, p.from)
		}
		if !toOK && p.to != p.from {
			res.MissingIDs = append(res.MissingIDs, p.to)
		}
		if len(res.MissingIDs) == 0 && candidates != nil {
			// One end must be a candidate and both inside the scoped graph,
			// which keeps a label's one-hop neighbours (bv's rule).
			if !scopedGraph[p.from] {
				outOfScope = append(outOfScope, p.from)
			}
			if p.to != p.from && !scopedGraph[p.to] {
				outOfScope = append(outOfScope, p.to)
			}
			if len(outOfScope) == 0 && !candidates[p.from] && !candidates[p.to] {
				outOfScope = append(outOfScope, p.from)
				if p.to != p.from {
					outOfScope = append(outOfScope, p.to)
				}
			}
		}
		if len(res.MissingIDs) > 0 || len(outOfScope) > 0 {
			if p.remove {
				f := false
				res.CanRemove, res.Exists = &f, &f
			}
			if len(res.MissingIDs) > 0 {
				res.Warning = fmt.Sprintf("Unknown issue ID(s): %s", strings.Join(res.MissingIDs, ", "))
			} else {
				res.MissingIDs = append(res.MissingIDs, outOfScope...)
				res.Warning = fmt.Sprintf("Issue ID(s) outside active scope: %s", strings.Join(outOfScope, ", "))
			}
			out.AllSafe = false
			out.Results = append(out.Results, res)
			continue
		}
		from, to := &working[fromIdx], &working[toIdx]
		fromRepo, toRepo := strings.TrimSpace(from.SourceRepo), strings.TrimSpace(to.SourceRepo)
		res.CrossRepo = fromRepo != "" && toRepo != "" && !strings.EqualFold(fromRepo, toRepo)

		if p.remove {
			check := analysis.CheckDependencyRemovalWithScope(withStubs(), p.from, p.to, candidates, now)
			exists := check.Exists
			canRemove := check.Exists
			res.Exists, res.CanRemove = &exists, &canRemove
			res.Warning = check.Warning
			if !check.Exists {
				out.AllSafe = false
				out.Results = append(out.Results, res)
				continue
			}
			before, after, broken, breakAll := check.CyclesBefore, check.CyclesAfter, check.CyclesBroken, check.WouldBreakAllCycles
			res.CyclesBefore, res.CyclesAfter, res.CyclesBroken, res.WouldBreakAllCycles = &before, &after, &broken, &breakAll
			if check.CyclesTruncated {
				truncated := true
				res.CyclesTruncated = &truncated
			}
			res.NewlyUnblocked = check.NewlyUnblocked
			res.Command = edgeCommand("remove", from, to, p.from, p.to, res.CrossRepo)
			kept := make([]*model.Dependency, 0, len(from.Dependencies))
			for _, dep := range from.Dependencies {
				if dep != nil && dep.Type.IsBlocking() && dep.DependsOnID == p.to {
					continue
				}
				kept = append(kept, dep)
			}
			from.Dependencies = kept
			rebuildReadiness()
			out.Results = append(out.Results, res)
			continue
		}

		if p.from == p.to {
			res.WouldCycle = true
			res.CyclePath = []string{p.from, p.to}
			res.Warning = fmt.Sprintf("Self-dependency %s → %s would create a 1-node cycle", p.from, p.to)
			out.AllSafe = false
			out.CycleCount++
			out.Results = append(out.Results, res)
			continue
		}
		for _, dep := range from.Dependencies {
			if dep != nil && dep.Type.IsBlocking() && dep.DependsOnID == p.to {
				res.AlreadyExists = true
				break
			}
		}
		if res.AlreadyExists {
			res.CanAdd = true
			res.Warning = fmt.Sprintf("Blocking dependency %s → %s already exists", p.from, p.to)
			out.Results = append(out.Results, res)
			continue
		}
		res.WouldBlockActionable = !from.Status.IsClosed() && !from.Status.IsTombstone() &&
			!to.Status.IsClosed() && !to.Status.IsTombstone() && readySelfOrDescendant(p.from)

		canAdd, cyclePath, warning := analysis.CheckDependencyAddition(working, p.from, p.to)
		res.CanAdd, res.WouldCycle, res.CyclePath, res.Warning = canAdd, !canAdd, cyclePath, warning
		if canAdd {
			res.Command = edgeCommand("add", from, to, p.from, p.to, res.CrossRepo)
			from.Dependencies = append(from.Dependencies, &model.Dependency{
				IssueID: p.from, DependsOnID: p.to, Type: model.DepBlocks,
			})
			if !to.Status.IsClosed() && !to.Status.IsTombstone() {
				rebuildReadiness()
			}
		} else {
			out.AllSafe = false
			out.CycleCount++
		}
		out.Results = append(out.Results, res)
	}
	out.CheckedCount = len(out.Results)
	return s.envelope(out, v.dataHash, v.scope, envelopeFull)
}
