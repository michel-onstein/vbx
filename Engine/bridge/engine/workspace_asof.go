package engine

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	"github.com/Dicklesworthstone/beads_viewer/pkg/workspace"
)

// --as-of over a multi-repository workspace (vbx-jaek).
//
// bv v0.30.0 resolves the revision in every member's own repository
// (loadWorkspaceHistoricalAsOf, then loadWorkspaceHistoricalFromAuthority):
// each member's beads as they stood at its own commit for the revision,
// qualified to the workspace's ids, in configuration order. The envelope's
// as_of_commit is the first member's commit, and its commit time the newest
// of them. A member that cannot resolve the revision fails the whole load.
//
// The history commands then walk each member from its own commit
// (workspaceSourceRevision), not from the first member's, which names nothing
// in the other repositories.
//
// --diff-since reads the same per-member bead set as its historical side
// (scopedDiff, vbx-q8hg), as bv's loadWorkspaceHistoricalDiffSource does. The
// session's refusal of time travel in a workspace (timetravel.go) still holds
// for the app's scrubber and snapshot_at: those ask for one list of commits
// and one bead set at one commit, which a workspace does not have.

// workspaceAsOf is bv's loadWorkspaceHistoricalFromAuthority over the
// session's members. Under a --repo filter every member still loads, but only
// one the filter matches fails the load, names the as_of_commit or dates it,
// and one of them has to resolve.
func (s *Session) workspaceAsOf(ref, repo string) (*asOfInfo, error) {
	s.mu.RLock()
	members := s.sourceLoads
	s.mu.RUnlock()

	known := map[string]bool{}
	for _, m := range members {
		if !m.disabled && m.prefix != "" {
			known[m.prefix] = true
		}
	}

	info := &asOfInfo{
		ref: ref, issues: []model.Issue{}, authority: []model.Issue{},
		members: make([]sourceLoad, 0, len(members)),
	}
	owner := map[string]string{}
	loaded, matched := 0, 0
	for _, m := range members {
		if m.disabled {
			info.members = append(info.members, m)
			continue
		}
		beadsDir := m.beadsDir()
		repoPath := strings.TrimSpace(m.repoRoot)
		if repoPath == "" && beadsDir != "" {
			repoPath = filepath.Dir(beadsDir)
		}
		if repoPath == "" {
			continue
		}
		name := m.name
		if name == "" {
			name = repoPath
		}
		matches := m.matchesRepoFilter(repo)
		records, commit, when, err := memberIssuesAsOf(filepath.Join(beadsDir, "issues.jsonl"), ref)
		if err != nil {
			if matches {
				return nil, fmt.Errorf("resolving %s in workspace repo %s: %w", ref, name, err)
			}
			m.failed = true
			info.members = append(info.members, m)
			continue
		}
		m.asOfCommit = commit
		info.members = append(info.members, m)
		loaded++
		if matches {
			matched++
			if info.commit == "" {
				info.commit = commit
			}
			if when.After(info.committed) {
				info.committed = when
			}
		}

		localIDs := make(map[string]bool, len(records))
		for _, issue := range records {
			localIDs[issue.ID] = true
		}
		visible := namespaceIssues(withoutTombstones(records), m.prefix, localIDs, known)
		for _, issue := range records {
			if !issue.Status.IsTombstone() {
				continue
			}
			visible = append(visible, model.Issue{ID: workspace.QualifyID(issue.ID, m.prefix), Status: model.StatusTombstone})
		}
		for _, issue := range visible {
			if prev, dup := owner[issue.ID]; dup && prev != name {
				return nil, fmt.Errorf("workspace namespacing produced duplicate issue ID %q (%s and %s)", issue.ID, prev, name)
			}
			owner[issue.ID] = name
			info.authority = append(info.authority, issue)
			if !issue.Status.IsTombstone() {
				info.issues = append(info.issues, issue)
			}
		}
	}
	if loaded == 0 || (repo != "" && matched == 0) {
		return nil, fmt.Errorf("no workspace repositories resolved %s", ref)
	}
	if info.commit == "" {
		// bv's firstRev falls back to the first member that resolved at all.
		for _, m := range info.members {
			if m.asOfCommit != "" {
				info.commit = m.asOfCommit
				break
			}
		}
	}
	return info, nil
}

// memberIssuesAsOf reads one member's beads file as of a revision resolved in
// the member's own repository, as bv's GitLoader.LoadAtWithReport does: the
// records, tombstones included, the commit and its committer time.
func memberIssuesAsOf(beadsFile, ref string) ([]model.Issue, string, time.Time, error) {
	extractor, err := openObjectStore(beadsFile)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	hash, err := extractor.resolveAsOf(ref)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	records, _, err := extractor.issuesAt(hash)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	var when time.Time
	if commit, err := extractor.repo.CommitObject(hash); err == nil {
		when = commit.Committer.When
	}
	return records, hash.String(), when, nil
}

// workspaceSourceRevision is bv's function of the same name: the revision a
// member is walked from. Under --as-of a member walks from its own commit for
// the revision wherever the caller asked for the view's — the first member's
// commit, the revision as given, or none.
func workspaceSourceRevision(asOf *asOfInfo, m sourceLoad, defaultRev string) string {
	if asOf == nil {
		return defaultRev
	}
	if m.asOfCommit != "" && (defaultRev == "" || defaultRev == asOf.commit || defaultRev == asOf.ref) {
		return m.asOfCommit
	}
	if asOf.ref != "" && defaultRev == asOf.commit && m.asOfCommit == "" {
		return asOf.ref
	}
	return defaultRev
}

// commitOrEmpty is the commit a view was answered at, or "" for the present.
// Safe on a nil receiver.
func (a *asOfInfo) commitOrEmpty() string {
	if a == nil {
		return ""
	}
	return a.commit
}

// matchesRepoFilter is bv's sourceMatchesRepoFilter for a member: the filter,
// lowercased and trimmed, against the member's name, source_repo and id
// prefix — equal, equal once trailing separators are dropped, or a prefix of
// either. An empty filter matches every member.
func (m sourceLoad) matchesRepoFilter(repoFilter string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(repoFilter))
	if trimmed == "" {
		return true
	}
	trimmedBase := strings.TrimRight(trimmed, "-:_")
	for _, raw := range []string{m.name, m.sourceRepo(), m.prefix} {
		candidate := strings.ToLower(strings.TrimSpace(raw))
		if candidate == "" {
			continue
		}
		candidateBase := strings.TrimRight(candidate, "-:_")
		if candidate == trimmed || candidateBase == trimmedBase {
			return true
		}
		if strings.HasPrefix(candidate, trimmed) || (trimmedBase != "" && strings.HasPrefix(candidateBase, trimmedBase)) {
			return true
		}
	}
	return false
}
