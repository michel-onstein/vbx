package objgit

import (
	"context"
	"sort"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// walkOptions are the revision-walk flags git log takes here.
type walkOptions struct {
	starts      []plumbing.Hash
	noWalk      bool // --no-walk[=unsorted]: exactly the given commits
	noWalkSort  bool // --no-walk (sorted): ... by committer date, newest first
	firstParent bool
	noMerges    bool
	since       *time.Time // --since: stop descending past an older commit
	until       *time.Time // --until: skip newer commits, keep descending
	topoOrder   bool       // --topo-order: no parent before its children
}

// walk visits commits in git log's default order and calls visit for each
// one the walk returns. visit reports whether the commit was shown, which is
// what -n counts, and false from more stops the walk.
//
// The order is revision.c's for an unlimited walk: a list kept sorted by
// committer date, newest first, a newly queued commit going after every
// queued commit at least as new — so commits with equal dates leave in the
// order they arrived. A commit is queued once, when first reached.
//
// --since compares committer dates, as git's does, and a commit older than it
// is dropped *with its parents never queued*: git stops descending there,
// which is why `--since` is not a filter (git has --since-as-filter for that).
// --until and --no-merges skip a commit but keep walking past it.
func (r *repo) walk(ctx context.Context, opts walkOptions, visit func(*object.Commit) (more bool, err error)) error {
	if opts.topoOrder {
		return r.topoWalk(ctx, opts, visit)
	}
	if opts.noWalk {
		seen := map[plumbing.Hash]bool{}
		var commits []*object.Commit
		for _, h := range opts.starts {
			if seen[h] {
				continue
			}
			seen[h] = true
			c, err := r.git.CommitObject(h)
			if err != nil {
				return fatal("bad object %s", h)
			}
			commits = append(commits, c)
		}
		if opts.noWalkSort {
			// The same queue the walk keeps: newest first, a commit with an
			// equal date after those already queued.
			sort.SliceStable(commits, func(i, j int) bool {
				return commits[i].Committer.When.Unix() > commits[j].Committer.When.Unix()
			})
		}
		for _, c := range commits {
			// --no-merges prunes a merge here as it does in a walk.
			if opts.noMerges && len(c.ParentHashes) > 1 {
				continue
			}
			if more, err := visit(c); err != nil || !more {
				return err
			}
		}
		return nil
	}

	var queue []*object.Commit
	seen := map[plumbing.Hash]bool{}
	insert := func(c *object.Commit) {
		at := len(queue)
		for i, q := range queue {
			if q.Committer.When.Unix() < c.Committer.When.Unix() {
				at = i
				break
			}
		}
		queue = append(queue, nil)
		copy(queue[at+1:], queue[at:])
		queue[at] = c
	}
	for _, h := range opts.starts {
		if seen[h] {
			continue
		}
		seen[h] = true
		c, err := r.git.CommitObject(h)
		if err != nil {
			return fatal("bad object %s", h)
		}
		insert(c)
	}

	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		c := queue[0]
		queue = queue[1:]

		if opts.since != nil && c.Committer.When.Unix() < opts.since.Unix() {
			continue
		}
		for i, h := range c.ParentHashes {
			if opts.firstParent && i > 0 {
				break
			}
			if seen[h] {
				continue
			}
			seen[h] = true
			parent, err := r.git.CommitObject(h)
			if err != nil {
				// A shallow clone's boundary: git walks no further either.
				continue
			}
			insert(parent)
		}

		if opts.noMerges && len(c.ParentHashes) > 1 {
			continue
		}
		if opts.until != nil && c.Committer.When.Unix() > opts.until.Unix() {
			continue
		}
		more, err := visit(c)
		if err != nil || !more {
			return err
		}
	}
	return nil
}

// topoWalk is --topo-order: git's sort_in_topological_order in graph order
// over the list the date-ordered walk produces. Every commit's in-degree
// counts its children in the list; the tips go on a stack in list order,
// reversed so the first is emitted first; and a parent is pushed once its
// last child is emitted — so after a merge, the line of its last-listed
// parent comes out first, as git prints it. git's incremental topo walk,
// used where a commit-graph exists, is specified to print the same order.
//
// Only the plain form is emulated: parseLog refuses --topo-order beside any
// option that limits or simplifies the walk.
func (r *repo) topoWalk(ctx context.Context, opts walkOptions, visit func(*object.Commit) (bool, error)) error {
	plain := opts
	plain.topoOrder = false
	var list []*object.Commit
	if err := r.walk(ctx, plain, func(c *object.Commit) (bool, error) {
		list = append(list, c)
		return true, nil
	}); err != nil {
		return err
	}
	indegree := make(map[plumbing.Hash]int, len(list))
	for _, c := range list {
		indegree[c.Hash] = 1
	}
	for _, c := range list {
		for _, p := range c.ParentHashes {
			if indegree[p] > 0 {
				indegree[p]++
			}
		}
	}
	byHash := make(map[plumbing.Hash]*object.Commit, len(list))
	var stack []*object.Commit
	for _, c := range list {
		byHash[c.Hash] = c
		if indegree[c.Hash] == 1 {
			stack = append(stack, c)
		}
	}
	for i, j := 0, len(stack)-1; i < j; i, j = i+1, j-1 {
		stack[i], stack[j] = stack[j], stack[i]
	}
	for len(stack) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		c := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, p := range c.ParentHashes {
			if indegree[p] == 0 {
				continue
			}
			indegree[p]--
			if indegree[p] == 1 {
				stack = append(stack, byHash[p])
			}
		}
		indegree[c.Hash] = 0
		if more, err := visit(c); err != nil || !more {
			return err
		}
	}
	return nil
}
