package engine

import (
	"fmt"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	"github.com/qjam/vbx/engine/correlation"
)

// bv 0.26's --as-of replaces the loaded issue set with the bead source as it
// stood at a revision (cmd/bv/main.go, the `*asOf != ""` branch), and hands the
// resolved commit to the nine history commands as the correlator's Revision
// (robot_registry.go, `ctx.AsOfCommit`). Its envelope then names the revision
// as given (`as_of`, and `source_path` as `.beads@<revision>`), the commit it
// resolved to (`as_of_commit`) and a `git` source kind.
//
// The revision is resolved through objgit, like every other git question the
// engine answers (ADR-027), and the bead set is read from the same historical
// source `snapshot_at` and `--diff-since` read: tombstones dropped, as bv's
// historical loader drops them.

// asOfInfo is the revision a history request was answered at.
type asOfInfo struct {
	// ref is the revision as the caller gave it.
	ref string
	// commit is the commit it resolved to.
	commit string
	// issues are the visible beads at that commit — what the envelope's
	// scope_hash is computed over, as bv's ctx.Issues is.
	issues []model.Issue
	// unsupported is the envelope's scope.unsupported: bv names `as_of` there
	// for the history commands, though it answers them at the commit.
	unsupported []string
	// committed is the commit's committer time, bv's AsOfCommitTime.
	committed time.Time
	// members is a multi-repository workspace's members as they resolved the
	// revision, each carrying its own commit (bv's RobotSourceReport
	// AsOfCommit), for the per-member walks of workspaceSourceRevision. Nil
	// outside a workspace.
	members []sourceLoad
	// authority is a workspace's beads at the revision with a stub for each
	// tombstone — bv's authIssues, which the readiness of --diff-since's
	// historical side is built from, so a deleted blocker counts as
	// resolved. Nil outside a workspace.
	authority []model.Issue
}

// workspace reports whether the view is a workspace's, answered member by
// member. Safe on a nil receiver.
func (a *asOfInfo) workspace() bool { return a != nil && a.members != nil }

// asOfTime is the resolved commit's committer time, or the zero time for the
// present.
func (v robotView) asOfTime() time.Time {
	if v.asOf == nil {
		return time.Time{}
	}
	return v.asOf.committed
}

// clearUnsupported drops the envelope's unsupported list, for the one
// command bv answers without it. Safe on a nil receiver.
func (a *asOfInfo) clearUnsupported() {
	if a != nil {
		a.unsupported = nil
	}
}

// asOfCommit is the resolved commit a view was answered at, or "" for the
// present.
func (v robotView) asOfCommit() string {
	if v.asOf == nil {
		return ""
	}
	return v.asOf.commit
}

// options sets the correlator's revision for a view answered as of one.
func (v robotView) options(opts correlation.CorrelatorOptions) correlation.CorrelatorOptions {
	if v.asOf != nil {
		opts.Revision = v.asOf.commit
	}
	return opts
}

// viewAsOf is view over the beads as they stood at a revision: bv's scope
// selection applied to the historical set, with that revision's own readiness
// (as --diff-since does, vbx-hj1).
func (s *Session) viewAsOf(ref string, sc scopeRequest) (robotView, error) {
	var info *asOfInfo
	if s.isWorkspace() {
		var err error
		if info, err = s.workspaceAsOf(ref, sc.repo()); err != nil {
			return robotView{}, err
		}
	} else {
		extractor, err := s.extractor()
		if err != nil {
			return robotView{}, err
		}
		hash, err := extractor.resolveAsOf(ref)
		if err != nil {
			return robotView{}, err
		}
		records, _, err := extractor.issuesAt(hash)
		if err != nil {
			return robotView{}, err
		}
		info = &asOfInfo{ref: ref, commit: hash.String(), issues: withoutTombstones(records)}
		if commit, err := extractor.repo.CommitObject(hash); err == nil {
			info.committed = commit.Committer.When
		}
	}
	info.unsupported = []string{"as_of"}
	historical := info.issues

	// bv's as-of context carries the revision's own unscoped hash, which every
	// envelope then reports, whatever label or recipe cut the beads.
	v := robotView{issues: historical, asOf: info, dataHash: analysis.ComputeDataHash(historical)}
	v.scope = provenanceScope{
		label: sc.Label, recipe: sc.Recipe, graphRoot: strings.TrimSpace(sc.GraphRoot), repo: sc.repo(), asOf: info,
	}
	if !sc.scopes() {
		return v, nil
	}
	scoped, candidates, err := s.scopeSelection(
		historical, model.NewReadinessIndex(historical), nil, sc)
	if err != nil {
		return robotView{}, fmt.Errorf("%w", err)
	}
	v.issues, v.candidates = scoped, candidates
	// Under a root bv's envelope hashes the rooted subgraph, under a repo
	// the repo's beads.
	v.dataHash = scopedDataHash(historical, sc, v.dataHash)
	selected := make([]string, 0, len(scoped))
	for _, issue := range scoped {
		if candidates == nil || candidates[issue.ID] {
			selected = append(selected, issue.ID)
		}
	}
	v.scope.candidates = selected
	return v, nil
}

// resolveAsOf is bv's GitLoader.resolveRevision: the commit a revision
// expression names, and failing that the newest commit at or before a date —
// `--as-of 2026-08-05` — as bv's `rev-list -1 --before=<date> HEAD` finds it.
// The revision's own failure is the answer when the text is no date either.
func (e *objectStoreExtractor) resolveAsOf(ref string) (plumbing.Hash, error) {
	hash, err := e.resolve(ref)
	if err == nil {
		return hash, nil
	}
	when, ok := parseAsOfDate(ref)
	if !ok {
		return plumbing.ZeroHash, err
	}
	return newestCommitAtOrBefore(e.repo, when)
}

// asOfDateLayouts are bv's parseDateString layouts. Those without a zone are
// read in the local zone, as git reads HEAD@{<date>}.
var asOfDateLayouts = []string{time.RFC3339, "2006-01-02", "2006-01-02 15:04", "2006-01-02 15:04:05"}

// parseAsOfDate is bv's parseDateString.
func parseAsOfDate(text string) (time.Time, bool) {
	for _, layout := range asOfDateLayouts {
		var when time.Time
		var err error
		if layout == time.RFC3339 {
			when, err = time.Parse(layout, text)
		} else {
			when, err = time.ParseInLocation(layout, text, time.Local)
		}
		if err == nil {
			return when, true
		}
	}
	return time.Time{}, false
}

// newestCommitAtOrBefore is `git rev-list -1 --before=<when> HEAD`: the first
// commit reachable from HEAD, newest committer date first, committed at or
// before when (git compares whole seconds).
func newestCommitAtOrBefore(repo *git.Repository, when time.Time) (plumbing.Hash, error) {
	stamp := when.Format(time.RFC3339)
	head, err := repo.Head()
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("git rev-list before %s failed: %w", stamp, err)
	}
	log, err := repo.Log(&git.LogOptions{From: head.Hash(), Order: git.LogOrderCommitterTime})
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("git rev-list before %s failed: %w", stamp, err)
	}
	defer log.Close()
	var found plumbing.Hash
	err = log.ForEach(func(commit *object.Commit) error {
		if commit.Committer.When.Unix() <= when.Unix() {
			found = commit.Hash
			return errStopWalk
		}
		return nil
	})
	if err != nil && err != errStopWalk {
		return plumbing.ZeroHash, err
	}
	if found.IsZero() {
		return plumbing.ZeroHash, fmt.Errorf("no commit found at or before %s", stamp)
	}
	return found, nil
}

var errStopWalk = fmt.Errorf("stop walking")
