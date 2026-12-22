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
// The session's own refusal of time travel in a workspace (timetravel.go)
// still holds for the app's scrubber and diff: those ask for one bead set at
// one commit, which a workspace does not have.

// workspaceAsOf is bv's loadWorkspaceHistoricalFromAuthority over the
// session's members, with no repository filter.
func (s *Session) workspaceAsOf(ref string) (*asOfInfo, error) {
	s.mu.RLock()
	members := s.sourceLoads
	s.mu.RUnlock()

	known := map[string]bool{}
	for _, m := range members {
		if !m.disabled && m.prefix != "" {
			known[m.prefix] = true
		}
	}

	info := &asOfInfo{ref: ref, issues: []model.Issue{}, members: make([]sourceLoad, 0, len(members))}
	owner := map[string]string{}
	loaded := 0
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
		records, commit, when, err := memberIssuesAsOf(filepath.Join(beadsDir, "issues.jsonl"), ref)
		if err != nil {
			return nil, fmt.Errorf("resolving %s in workspace repo %s: %w", ref, name, err)
		}
		m.asOfCommit = commit
		info.members = append(info.members, m)
		loaded++
		if info.commit == "" {
			info.commit = commit
		}
		if when.After(info.committed) {
			info.committed = when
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
			if !issue.Status.IsTombstone() {
				info.issues = append(info.issues, issue)
			}
		}
	}
	if loaded == 0 {
		return nil, fmt.Errorf("no workspace repositories resolved %s", ref)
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
