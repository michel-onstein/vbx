package engine

import (
	"fmt"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// --graph-root, as bv v0.27.0 handles it, scopes a payload to a subgraph and
// then hashes that subgraph: data_hash is ComputeDataHash of its beads,
// scope_hash carries the root, and the envelope's `scope` names it. The two
// extractions below are bv's own (cmd/bv/robot_registry.go), which lives in
// package main and so cannot be imported.

// descendantSubgraph is bv's extractDescendantSubgraphIssues: the root and
// every bead that transitively depends on it through a blocking or
// parent-child edge, in the source's order. False when the root is not there.
func descendantSubgraph(issues []model.Issue, rootID string) ([]model.Issue, bool) {
	if rootID == "" {
		return issues, true
	}
	known := make(map[string]bool, len(issues))
	children := make(map[string][]string, len(issues))
	for _, issue := range issues {
		known[issue.ID] = true
		for _, dep := range issue.Dependencies {
			if dep != nil && (dep.Type.IsBlocking() || dep.Type == model.DepParentChild) {
				children[dep.DependsOnID] = append(children[dep.DependsOnID], issue.ID)
			}
		}
	}
	if !known[rootID] {
		return nil, false
	}
	visited := map[string]bool{rootID: true}
	queue := []string{rootID}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, child := range children[current] {
			if !visited[child] && known[child] {
				visited[child] = true
				queue = append(queue, child)
			}
		}
	}
	return pickVisited(issues, visited), true
}

// neighbourhoodSubgraph is bv's extractBidirectionalSubgraphIssues, which the
// graph export uses: the root, what it depends on and what depends on it, to
// maxDepth hops either way (0 is unlimited).
func neighbourhoodSubgraph(issues []model.Issue, rootID string, maxDepth int) []model.Issue {
	if rootID == "" {
		return issues
	}
	byID := make(map[string]model.Issue, len(issues))
	for _, issue := range issues {
		byID[issue.ID] = issue
	}
	dependents := make(map[string][]string, len(issues))
	for _, issue := range issues {
		for _, dep := range issue.Dependencies {
			if dep == nil {
				continue
			}
			if _, ok := byID[dep.DependsOnID]; ok {
				dependents[dep.DependsOnID] = append(dependents[dep.DependsOnID], issue.ID)
			}
		}
	}
	type step struct {
		id    string
		depth int
	}
	visited := map[string]bool{}
	queue := []step{{rootID, 0}}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if visited[current.id] || (maxDepth > 0 && current.depth > maxDepth) {
			continue
		}
		visited[current.id] = true
		issue, ok := byID[current.id]
		if !ok {
			continue
		}
		for _, dep := range issue.Dependencies {
			if dep != nil && !visited[dep.DependsOnID] {
				queue = append(queue, step{dep.DependsOnID, current.depth + 1})
			}
		}
		for _, id := range dependents[current.id] {
			if !visited[id] {
				queue = append(queue, step{id, current.depth + 1})
			}
		}
	}
	return pickVisited(issues, visited)
}

func pickVisited(issues []model.Issue, visited map[string]bool) []model.Issue {
	out := make([]model.Issue, 0, len(visited))
	for _, issue := range issues {
		if visited[issue.ID] {
			out = append(out, issue)
		}
	}
	return out
}

// graphRootInScope is bv's isGraphRootInActiveScope: under a label or recipe
// the root must be one of the beads that scope selects.
func (v robotView) graphRootInScope(root string) bool {
	return v.candidates == nil || v.candidates[root]
}

// errRootNotFound is bv's message for a --graph-root outside the scope; bv
// prints it and exits 1.
func errRootNotFound(root string) error {
	return fmt.Errorf("Root issue not found: %s", root)
}

// withGraphRoot returns the view with its envelope describing the subgraph
// rooted at root: the subgraph's own data hash, the root in scope_hash and
// `scope`, and the subgraph's beads as the ones the payload selects from.
func (v robotView) withGraphRoot(root string, subgraph []model.Issue) robotView {
	ids := make([]string, 0, len(subgraph))
	for _, issue := range subgraph {
		if v.candidates == nil || v.candidates[issue.ID] {
			ids = append(ids, issue.ID)
		}
	}
	v.dataHash = analysis.ComputeDataHash(subgraph)
	v.scope.graphRoot = root
	v.scope.candidates = ids
	return v
}

func hasIssue(issues []model.Issue, id string) bool {
	for _, issue := range issues {
		if issue.ID == id {
			return true
		}
	}
	return false
}
