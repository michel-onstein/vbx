package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// Time travel: the bead set as of an arbitrary revision, and what changed
// since.
//
// bv reaches history through `loader.GitLoader`, which shells out to `git`
// exactly as `pkg/correlation` does, so the same constraint applies and the
// same answer: read the object store. The comparison itself is bv's —
// `analysis.NewSnapshotAt` and `analysis.CompareSnapshots` are pure.

type revisionRequest struct {
	// Revision is any expression git would accept: a SHA, `HEAD~3`, a branch
	// or a tag. Empty means HEAD.
	Revision string `json:"revision"`
	Limit    int    `json:"limit"`
	// NotReadyLabels is bv's opt-in not-ready label-class
	// (--robot-not-ready-labels), which the diff's readiness honours.
	NotReadyLabels string `json:"not_ready_labels"`
	// The scope is bv's --label and --recipe (scope.go), which only the diff
	// reads: bv compares the historical beads with its scoped current ones.
	scopeRequest
}

func (s *Session) decodeRevision(req []byte) (revisionRequest, error) {
	return decode[revisionRequest](req)
}

// errWorkspaceTimeTravel is why a multi-repository workspace offers no
// scrubber (ADR-028, vbx-bcq).
//
// The session's source is the workspace yaml, so the one object store
// `extractor` can open is the repository holding that file — not a member's.
// Its revisions are commits that changed the yaml. A member is normally a
// repository of its own, so a commit names a point in at most one of them,
// and there is no single list of "the workspace's revisions", nor one bead
// set at one commit. `revisions` and `snapshot_at` refuse.
//
// A revision *expression* does have a workspace meaning, and bv v0.30.0
// answers --as-of and --diff-since with it: resolved in each member's own
// repository, each member read at its own commit (workspace_asof.go,
// vbx-jaek). So `diff` answers a workspace that way (historicalSide,
// vbx-q8hg), and is not refused.
//
// HEAD alone has a workspace meaning — each member at its own HEAD — and
// `snapshot_at` answers it per member (workspace_head.go, vbx-d1c).
var errWorkspaceTimeTravel = errors.New(
	"time travel is not available in a multi-repository workspace: " +
		"each member is its own repository, so a revision names a commit in at most one of them")

// refuseWorkspaceTimeTravel is errWorkspaceTimeTravel for a workspace
// session, and nil for any other.
func (s *Session) refuseWorkspaceTimeTravel() error {
	s.mu.RLock()
	isWorkspace := s.kind == "workspace"
	s.mu.RUnlock()
	if isWorkspace {
		return errWorkspaceTimeTravel
	}
	return nil
}

// extractor opens the object store for the current source.
func (s *Session) extractor() (*objectStoreExtractor, error) {
	s.mu.RLock()
	source := s.source
	s.mu.RUnlock()
	if source == "" {
		return nil, fmt.Errorf("session has no source")
	}
	return openObjectStore(source)
}

// revisions lists the points the time-travel scrubber can jump to.
func (s *Session) revisions(req []byte) ([]byte, error) {
	r, err := s.decodeRevision(req)
	if err != nil {
		return nil, err
	}
	if err := s.refuseWorkspaceTimeTravel(); err != nil {
		return nil, err
	}
	extractor, err := s.extractor()
	if err != nil {
		return nil, err
	}
	list, err := extractor.revisions(context.Background(), r.Limit)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"revisions": list, "count": len(list)})
}

// snapshotAt returns the bead set as of a revision.
//
// The response echoes the *resolved* commit, never the user's expression:
// `HEAD~3` means something different tomorrow, and a UI that displayed the raw
// input would keep claiming to show a snapshot it is no longer showing.
func (s *Session) snapshotAt(req []byte) ([]byte, error) {
	r, err := s.decodeRevision(req)
	if err != nil {
		return nil, err
	}
	// A workspace's members are separate repositories with a HEAD each; the
	// session's source is the workspace yaml, whose repository holds none of
	// their beads (vbx-d1c). HEAD means each member's own; any other revision
	// means nothing across them (vbx-bcq).
	if err := s.refuseWorkspaceTimeTravel(); err != nil {
		if isHeadRevision(r.Revision) {
			return s.workspaceHeadSnapshot(r)
		}
		return nil, err
	}
	extractor, err := s.extractor()
	if err != nil {
		return nil, err
	}

	hash, err := extractor.resolve(r.Revision)
	if err != nil {
		return nil, err
	}
	issues, when, err := extractor.issuesAt(hash)
	if err != nil {
		return nil, err
	}

	return json.Marshal(map[string]any{
		"requested_revision": r.Revision,
		"resolved_revision":  hash.String(),
		"short_revision":     shortHash(hash.String()),
		"timestamp":          when,
		"issue_count":        len(issues),
		"data_hash":          analysis.ComputeDataHash(issues),
		"issues":             issues,
	})
}

// diffSince compares the current bead set against an earlier revision, as
// bv 0.27.0's --diff-since --robot-diff does (cmd/bv/main.go and the
// robot-diff handler in robot_registry.go):
//
//   - Both sides are the visible beads. bv's history loader drops tombstones
//     from a historical read exactly as its live load does, so a bead deleted
//     since the revision is removed rather than modified, and one deleted
//     before it is on neither side.
//   - Both sides are scoped the same way (bv 0.26; vbx-hj1), and since 0.27
//     each is analysed over the scope's whole graph with only its candidates
//     reported (graphscope.go): under --recipe the topology the recipe
//     selected from, under --label the label's beads and their neighbours,
//     counted and listed for the labelled beads alone. Cycles are filtered to
//     those touching a candidate and the cycle delta follows.
//   - The from-snapshot is stamped with the revision's committer time and the
//     to-snapshot with the pinned clock; the to-revision is "HEAD".
//   - from_data_hash hashes the whole revision, as to_data_hash and the
//     envelope's data_hash hash the whole current set; the envelope names
//     the scope and hashes it.
//
// requested_revision, short_revision and badges are vbx's own additions for
// the time-travel view; bv has no counterpart.
func (s *Session) diffSince(req []byte) ([]byte, error) {
	r, err := s.decodeRevision(req)
	if err != nil {
		return nil, err
	}
	if r.Revision == "" {
		return nil, fmt.Errorf("diff requires a \"revision\"")
	}
	v, err := s.view(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	scoped, err := s.scopedDiff(r.Revision, r.scopeRequest)
	if err != nil {
		return nil, err
	}
	diff := scoped.diff
	s.annotateDiffActions(diff, scoped.toScope.issues, scoped.liveReadiness.AddNotReadyLabels(notReadyLabels(r.NotReadyLabels)))

	return s.envelope(map[string]any{
		"requested_revision": r.Revision,
		"resolved_revision":  scoped.revision,
		"short_revision":     shortHash(scoped.revision),
		"from_data_hash":     scoped.fromHash,
		"to_data_hash":       v.dataHash,
		"diff":               diff,
		"badges":             diffBadges(diff),
	}, v.dataHash, v.scope, envelopeFull)
}

// scopedDiffResult is one scoped comparison against a revision: bv's
// cliScopedDiffResult, with the current scope and readiness the robot-diff
// annotation reads.
type scopedDiffResult struct {
	diff          *analysis.SnapshotDiff
	revision      string
	fromHash      string
	toScope       graphScope
	liveReadiness *model.ReadinessIndex
}

// scopedDiff is bv v0.30.0's computeScopedDiffForCLI (cmd/bv/main.go): the
// scoped snapshot diff that --robot-diff answers with and that --export /
// --export-md render as their "Changes since" summary. Unannotated: the
// tracker actions are --robot-diff's alone.
func (s *Session) scopedDiff(revision string, scope scopeRequest) (*scopedDiffResult, error) {
	past, err := s.historicalSide(revision, scope)
	if err != nil {
		return nil, err
	}
	historical := past.issues

	// Both sides are scoped alike: the revision's beads go through the same
	// selection as the current ones, with readiness built from that revision
	// as bv builds it from its history load — its beads and a stub for each
	// tombstone, so a deleted blocker counts as resolved. The snapshot is
	// then taken over the scope's whole graph, and reports only its
	// candidates (graphscope.go). Under --repo the from hash is the matching
	// beads' alone, as bv's scopeLoadedIssues rehashes them.
	fromReadiness := model.NewReadinessIndex(past.authority)
	fromHash := scopedDataHash(historical, scopeRequest{Repo: scope.Repo}, analysis.ComputeDataHash(historical))
	fromScope, err := s.graphScopeOf(historical, fromReadiness, nil, scope)
	switch {
	case err == nil && scope.rooted():
		fromHash = rootedDataHash(historical, scope)
	case scope.rooted() && isRootNotFound(err):
		// A root that did not exist yet, or was out of scope, at the revision
		// is an empty historical subgraph, so the current beads report as new.
		fromScope, err, fromHash = graphScope{candidates: map[string]bool{}}, nil, ""
	case err != nil:
		return nil, err
	}
	liveIssues, _, liveStats := s.snapshot()
	liveReadiness := s.readinessIndex()
	toScope, err := s.graphScopeOf(liveIssues, liveReadiness, liveStats, scope)
	if err != nil {
		return nil, err
	}

	// bv stamps the from side with the revision's committer time (`git show
	// -s --format=%cI`, in UTC) and the current clock only when that is zero.
	fromTime := past.committed.UTC()
	if past.committed.IsZero() {
		fromTime = robotNow()
	}
	from := scopedSnapshot(fromScope, fromReadiness, fromTime, past.commit)
	to := scopedSnapshot(toScope, liveReadiness, robotNow(), "HEAD")
	diff := analysis.CompareSnapshots(from, to)
	if fromScope.candidates != nil || toScope.candidates != nil {
		if toScope.candidates != nil {
			diff.NewCycles = filterCyclesForCandidates(diff.NewCycles, toScope.candidates)
			if diff.NewCycles == nil {
				diff.NewCycles = [][]string{}
			}
		}
		if fromScope.candidates != nil {
			diff.ResolvedCycles = filterCyclesForCandidates(diff.ResolvedCycles, fromScope.candidates)
			if diff.ResolvedCycles == nil {
				diff.ResolvedCycles = [][]string{}
			}
		}
		fromCycles := len(filterCyclesForCandidates(from.Stats.Cycles(), fromScope.candidates))
		toCycles := len(filterCyclesForCandidates(to.Stats.Cycles(), toScope.candidates))
		diff.MetricDeltas.CycleCount = toCycles - fromCycles
		diff.Summary.CyclesIntroduced = len(diff.NewCycles)
		diff.Summary.CyclesResolved = len(diff.ResolvedCycles)
	}
	return &scopedDiffResult{
		diff: diff, revision: past.commit, fromHash: fromHash,
		toScope: toScope, liveReadiness: liveReadiness,
	}, nil
}

// historicalSide is the from side of a --diff-since: the visible beads at the
// revision, the readiness authority (those beads and a stub per tombstone),
// the commit and its committer time.
//
// In a multi-repository workspace it is bv v0.30.0's
// loadWorkspaceHistoricalDiffSource: the revision resolved in each member's
// own repository and each member's beads read at its own commit, as --as-of
// reads them (workspaceAsOf). The commit is the first member --repo matches,
// the time the newest of theirs; a matching member that cannot resolve the
// revision fails the comparison (vbx-q8hg, ADR-028).
func (s *Session) historicalSide(revision string, scope scopeRequest) (*asOfInfo, error) {
	s.mu.RLock()
	isWorkspace := s.kind == "workspace"
	s.mu.RUnlock()
	if isWorkspace {
		info, err := s.workspaceAsOf(revision, scope.repo())
		if err != nil {
			return nil, fmt.Errorf("loading workspace issues at %s: %w", revision, err)
		}
		return info, nil
	}

	extractor, err := s.extractor()
	if err != nil {
		return nil, err
	}
	// bv names the revision it failed to load, as computeScopedDiffForCLI's
	// "loading issues at" does; the cause after it is vbx's object store.
	// bv's GitLoader reads a date where no revision resolves, for
	// --diff-since as for --as-of, so the resolution is --as-of's.
	hash, err := extractor.resolveAsOf(revision)
	if err != nil {
		return nil, fmt.Errorf("loading issues at %s: %w", revision, err)
	}
	records, _, err := extractor.issuesAt(hash)
	if err != nil {
		return nil, fmt.Errorf("loading issues at %s: %w", revision, err)
	}
	info := &asOfInfo{ref: revision, commit: hash.String(), issues: withoutTombstones(records)}
	info.authority = make([]model.Issue, 0, len(records))
	info.authority = append(info.authority, info.issues...)
	for _, record := range records {
		if record.Status.IsTombstone() {
			info.authority = append(info.authority, model.Issue{ID: record.ID, Status: model.StatusTombstone})
		}
	}
	if commit, cerr := extractor.repo.CommitObject(hash); cerr == nil {
		info.committed = commit.Committer.When
	}
	return info, nil
}

// withoutTombstones is the visible part of a record set, as bv's loaders
// return it.
func withoutTombstones(records []model.Issue) []model.Issue {
	visible := make([]model.Issue, 0, len(records))
	for _, issue := range records {
		if !issue.Status.IsTombstone() {
			visible = append(visible, issue)
		}
	}
	return visible
}

// diffBadges reduces a snapshot diff to one label per changed bead.
//
// The view needs "what happened to this bead" keyed by id; the diff carries
// parallel lists instead. Reopened is applied last on purpose: a bead can
// appear in both the reopened and the modified list, and "reopened" is the
// more informative of the two.
func diffBadges(diff *analysis.SnapshotDiff) map[string]string {
	badges := map[string]string{}
	if diff == nil {
		return badges
	}
	for _, issue := range diff.NewIssues {
		badges[issue.ID] = "new"
	}
	for _, issue := range diff.RemovedIssues {
		badges[issue.ID] = "removed"
	}
	for _, modified := range diff.ModifiedIssues {
		badges[modified.IssueID] = "modified"
	}
	for _, issue := range diff.ClosedIssues {
		badges[issue.ID] = "closed"
	}
	for _, issue := range diff.ReopenedIssues {
		badges[issue.ID] = "reopened"
	}
	return badges
}

// scopedSnapshot is bv's newScopedSnapshotForCLI: a snapshot of a scope's
// graph, analysed at ts with the source's readiness, that lists only the
// candidates. The counts and the graph totals are the candidates' alone.
func scopedSnapshot(g graphScope, readiness *model.ReadinessIndex, ts time.Time, revision string) *analysis.Snapshot {
	if readiness == nil {
		readiness = model.NewReadinessIndex(g.issues)
	}
	an := analysis.NewAnalyzer(g.issues)
	an.SetReadinessScope(readiness, g.candidates)
	if ts.IsZero() {
		ts = robotNow()
	}
	an.SetNow(ts)
	stats := an.Analyze()
	listed := g.issues
	if g.candidates != nil {
		listed = make([]model.Issue, 0, len(g.candidates))
		for _, issue := range g.issues {
			if g.candidates[issue.ID] {
				listed = append(listed, issue)
			}
		}
		stats.NodeCount, stats.EdgeCount, stats.Density = scopedGraphTotals(g.issues, &stats, g.candidates)
	}
	snap := &analysis.Snapshot{Timestamp: ts, Revision: revision, Issues: listed, Stats: &stats}
	snap.ComputeScopedCounts(readiness, ts, an.IsCandidate)
	return snap
}

// annotateDiffActions is bv v0.30.0's --robot-diff annotation
// (cmd/bv/robot_registry.go): each new, reopened and modified bead carries its
// live readiness and its authority-gated tracker actions, in the diff's
// issue_actions map and on the modified entries. A bead still in the current
// graph is read from there, the diff's own copy otherwise. The diff is
// against the present, so nothing here is historical.
func (s *Session) annotateDiffActions(
	diff *analysis.SnapshotDiff, graph []model.Issue, readiness *model.ReadinessIndex,
) {
	if len(diff.NewIssues) == 0 && len(diff.ReopenedIssues) == 0 && len(diff.ModifiedIssues) == 0 {
		return
	}
	live := make(map[string]model.Issue, len(graph))
	for _, issue := range graph {
		live[issue.ID] = issue
	}
	now := robotNow()
	claimsProven := s.claimsProven()
	actions := make(map[string]analysis.DiffIssueAction,
		len(diff.NewIssues)+len(diff.ReopenedIssues)+len(diff.ModifiedIssues))
	annotate := func(id string, fallback model.Issue) analysis.DiffIssueAction {
		issue := fallback
		if current, ok := live[id]; ok {
			issue = current
		}
		claimable, notReady, offered := annotateReadiness(issue, readiness, now, false, claimsProven)
		entry := analysis.DiffIssueAction{
			Status: string(issue.Status), Claimable: claimable, NotReady: notReady, Actions: offered,
		}
		actions[id] = entry
		return entry
	}
	for _, issue := range diff.NewIssues {
		annotate(issue.ID, issue)
	}
	for _, issue := range diff.ReopenedIssues {
		annotate(issue.ID, issue)
	}
	for i := range diff.ModifiedIssues {
		entry := annotate(diff.ModifiedIssues[i].IssueID, diff.ModifiedIssues[i].NewIssue)
		diff.ModifiedIssues[i].Status = entry.Status
		diff.ModifiedIssues[i].Claimable = entry.Claimable
		diff.ModifiedIssues[i].NotReady = entry.NotReady
		diff.ModifiedIssues[i].Actions = entry.Actions
	}
	diff.IssueActions = actions
}
