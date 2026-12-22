package engine

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/loader"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	"github.com/Dicklesworthstone/beads_viewer/pkg/workspace"
	"github.com/qjam/vbx/engine/correlation"
)

// The time-travel history of a multi-repository workspace (vbx-ym8e).
//
// bv v0.30.0 builds it from one correlation report per member, each walked in
// the member's own repository over the member's local ids and then qualified
// back to the workspace's namespaced ids (generateWorkspaceCorrelationReport),
// and detects orphan commits per repository the same way
// (detectWorkspaceOrphans). Both are unexported in cmd/bv and reproduced here,
// cut to what an unscoped history export reaches: no --repo filter, no
// --as-of, no per-bead or causality target. Every git read still goes through
// the correlator and objgit (ADR-027).

// workspaceHistorySource is bv's workspaceCorrelationSource: one loaded
// member, the git repository that holds it and the beads JSONL it follows.
type workspaceHistorySource struct {
	member    sourceLoad
	repoRoot  string
	beadsPath string
	repoLabel string
}

// sourceRepo is bv's RobotSourceReport.SourceRepo: the member's prefix,
// lower-cased and without its separator — the issue's SourceRepo key.
func (m sourceLoad) sourceRepo() string { return sourceRepoKeyFromPrefix(m.prefix) }

// loaded is bv's `Status == "loaded"`.
func (m sourceLoad) loaded() bool { return !m.disabled && !m.failed }

// cleanSourcePath is bv's cleanRobotSourcePath for a present-day source.
func (m sourceLoad) cleanSourcePath() string {
	sp := strings.TrimSpace(m.sourcePath)
	if sp == "" {
		return ""
	}
	if at := strings.LastIndex(sp, "@"); at > 0 {
		lower := strings.ToLower(sp[:at])
		if strings.HasSuffix(lower, ".jsonl") || strings.HasSuffix(lower, ".db") || strings.HasSuffix(lower, ".beads") {
			sp = sp[:at]
		}
	}
	if !filepath.IsAbs(sp) && strings.TrimSpace(m.repoRoot) != "" {
		sp = filepath.Join(m.repoRoot, filepath.FromSlash(sp))
	}
	return filepath.Clean(sp)
}

// beadsDir is bv's resolveSourceBeadsDir.
func (m sourceLoad) beadsDir() string {
	sp := m.cleanSourcePath()
	if sp != "" {
		if info, err := os.Stat(sp); err == nil {
			if info.IsDir() {
				return filepath.Clean(sp)
			}
			return filepath.Clean(filepath.Dir(sp))
		}
		lower := strings.ToLower(filepath.Base(sp))
		if strings.HasSuffix(lower, ".jsonl") || strings.HasSuffix(lower, ".db") {
			return filepath.Clean(filepath.Dir(sp))
		}
		return filepath.Clean(sp)
	}
	if strings.TrimSpace(m.repoRoot) != "" {
		return filepath.Clean(filepath.Join(m.repoRoot, ".beads"))
	}
	return ""
}

// findEnclosingGitRoot is bv's function of the same name: the nearest
// directory at or above startPath holding `.git`, never climbing out of a
// temp directory or past GIT_CEILING_DIRECTORIES.
func findEnclosingGitRoot(startPath string) (string, error) {
	if strings.TrimSpace(startPath) == "" {
		return "", fmt.Errorf("empty start path")
	}
	abs, err := filepath.Abs(startPath)
	if err != nil {
		return "", err
	}
	if info, statErr := os.Stat(abs); statErr == nil && !info.IsDir() {
		abs = filepath.Dir(abs)
	}
	dir := filepath.Clean(abs)
	if resolved, evalErr := filepath.EvalSymlinks(dir); evalErr == nil && resolved != "" {
		dir = filepath.Clean(resolved)
	}
	canonicalOrClean := func(p string) string {
		c := filepath.Clean(p)
		if resolved, evalErr := filepath.EvalSymlinks(c); evalErr == nil && resolved != "" {
			return filepath.Clean(resolved)
		}
		return c
	}
	ceilings := make(map[string]bool)
	for _, raw := range filepath.SplitList(os.Getenv("GIT_CEILING_DIRECTORIES")) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || !filepath.IsAbs(trimmed) {
			continue
		}
		ceilings[filepath.Clean(trimmed)] = true
		ceilings[canonicalOrClean(trimmed)] = true
	}
	temps := make(map[string]bool)
	for _, raw := range []string{os.TempDir(), "/tmp", "/var/tmp"} {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		temps[filepath.Clean(raw)] = true
		temps[canonicalOrClean(raw)] = true
	}
	crossed := func(cur, parent string, boundaries map[string]bool) bool {
		sep := string(filepath.Separator)
		for b := range boundaries {
			if b == "" || b == sep || b == "." {
				continue
			}
			prefix := b + sep
			if strings.HasPrefix(cur, prefix) && !strings.HasPrefix(parent, prefix) {
				return true
			}
		}
		return false
	}
	if temps[dir] || temps[canonicalOrClean(dir)] {
		return "", fmt.Errorf("not a git repository: %s", startPath)
	}
	for {
		curReal := canonicalOrClean(dir)
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir, nil
		}
		if ceilings[dir] || ceilings[curReal] {
			return "", fmt.Errorf("not a git repository (stopped at GIT_CEILING_DIRECTORIES): %s", startPath)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("not a git repository: %s", startPath)
		}
		parentReal := canonicalOrClean(parent)
		if temps[parent] || temps[parentReal] || crossed(curReal, parentReal, temps) {
			return "", fmt.Errorf("not a git repository: %s", startPath)
		}
		if ceilings[parent] || ceilings[parentReal] || crossed(curReal, parentReal, ceilings) {
			return "", fmt.Errorf("not a git repository (stopped at GIT_CEILING_DIRECTORIES): %s", startPath)
		}
		dir = parent
	}
}

// validateWorkspaceHistoryStore is bv's validateWorkspaceCorrelationStore.
func validateWorkspaceHistoryStore(gitRoot, beadsDir string) error {
	if strings.TrimSpace(gitRoot) == "" {
		return fmt.Errorf("empty git root")
	}
	if _, err := os.Stat(filepath.Join(gitRoot, ".git")); err != nil {
		return fmt.Errorf("missing .git at %s: %w", gitRoot, err)
	}
	if strings.TrimSpace(beadsDir) == "" {
		return fmt.Errorf("empty beads directory")
	}
	for _, marker := range []string{"issues.jsonl", "beads.jsonl", "beads.base.jsonl", "beads.db", "metadata.json"} {
		if _, err := os.Stat(filepath.Join(beadsDir, marker)); err == nil {
			return nil
		}
	}
	return fmt.Errorf("no tracker files found in %s", beadsDir)
}

// workspaceHistorySources is bv's resolveWorkspaceCorrelationSources over the
// members in configuration order: each loaded member whose repository and
// tracker files are found. prefixFiles is set when the members span more than
// one repository, and their file paths are then written under the member's
// name.
func workspaceHistorySources(members []sourceLoad) (sources []workspaceHistorySource, prefixFiles bool) {
	roots := map[string]bool{}
	for _, m := range members {
		if !m.loaded() {
			continue
		}
		beadsDir := m.beadsDir()
		start := strings.TrimSpace(m.repoRoot)
		if start == "" {
			start = beadsDir
		}
		gitRoot, err := findEnclosingGitRoot(start)
		if err != nil {
			continue
		}
		clean := m.cleanSourcePath()
		var beadsPath string
		if strings.HasSuffix(strings.ToLower(clean), ".jsonl") {
			beadsPath = clean
		} else if beadsDir != "" {
			beadsPath = sqliteStoreJSONLPath(beadsDir)
		} else if bp, err := resolveCorrelationBeadsPath(filepath.Join(gitRoot, ".beads")); err == nil {
			beadsPath, beadsDir = bp, filepath.Dir(bp)
		}
		if beadsPath == "" || validateWorkspaceHistoryStore(gitRoot, beadsDir) != nil {
			continue
		}
		label := strings.TrimSpace(m.name)
		if label == "" {
			label = m.sourceRepo()
		}
		roots[filepath.Clean(gitRoot)] = true
		sources = append(sources, workspaceHistorySource{member: m, repoRoot: gitRoot, beadsPath: beadsPath, repoLabel: label})
	}
	return sources, len(roots) > 1
}

// localBeadID is bv's localBeadIDForWorkspaceIssue: the id the member's own
// tracker and commit messages know the bead by.
func (m sourceLoad) localBeadID(issue model.Issue) string {
	if issue.Origin != nil && strings.TrimSpace(issue.Origin.LocalID) != "" {
		return issue.Origin.LocalID
	}
	if m.prefix != "" && len(issue.ID) > len(m.prefix) && strings.EqualFold(issue.ID[:len(m.prefix)], m.prefix) {
		return issue.ID[len(m.prefix):]
	}
	return issue.ID
}

// qualify is bv's qualifyWorkspaceHistoricalID.
func (m sourceLoad) qualify(localID string, localToQualified map[string]string, known map[string]bool) string {
	if localID == "" {
		return ""
	}
	if q, ok := localToQualified[localID]; ok {
		return q
	}
	if known[localID] {
		return localID
	}
	return workspace.QualifyID(localID, m.prefix)
}

// remapState is bv's remapHistoricalIssueState.
func (m sourceLoad) remapState(state *correlation.HistoricalIssueState, l2q map[string]string, known map[string]bool) *correlation.HistoricalIssueState {
	if state == nil {
		return nil
	}
	cp := *state
	cp.ID = m.qualify(cp.ID, l2q, known)
	if len(state.Dependencies) > 0 {
		cp.Dependencies = make([]correlation.HistoricalDependency, len(state.Dependencies))
		for i, dep := range state.Dependencies {
			cp.Dependencies[i] = correlation.HistoricalDependency{
				DependsOnID: m.qualify(dep.DependsOnID, l2q, known),
				Type:        dep.Type,
			}
		}
	}
	return &cp
}

// remapEvent is bv's remapWorkspaceBeadEvent.
func (m sourceLoad) remapEvent(ev correlation.BeadEvent, l2q map[string]string, known map[string]bool) correlation.BeadEvent {
	ev.BeadID = m.qualify(ev.BeadID, l2q, known)
	ev.Before = m.remapState(ev.Before, l2q, known)
	ev.After = m.remapState(ev.After, l2q, known)
	return ev
}

// canonicalWorkspacePath is bv's function of the same name.
func canonicalWorkspacePath(p string) string {
	clean := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil && resolved != "" {
		return filepath.Clean(resolved)
	}
	if resolvedDir, err := filepath.EvalSymlinks(filepath.Dir(clean)); err == nil && resolvedDir != "" {
		return filepath.Clean(filepath.Join(resolvedDir, filepath.Base(clean)))
	}
	return clean
}

func (ws workspaceHistorySource) identityKey() string {
	return canonicalWorkspacePath(ws.repoRoot) + "|" + canonicalWorkspacePath(ws.beadsPath) + "|" + ws.member.sourceRepo()
}

// storeDirRel is bv's storeDirRelForWorkspaceSource.
func (ws workspaceHistorySource) storeDirRel() string {
	root := canonicalWorkspacePath(ws.repoRoot)
	store := canonicalWorkspacePath(filepath.Dir(ws.beadsPath))
	rel, err := filepath.Rel(root, store)
	if err != nil || rel == "." || rel == "" || strings.HasPrefix(rel, "..") {
		return ""
	}
	return strings.Trim(filepath.ToSlash(rel), "/")
}

// storeSubtreePrefix is bv's storeSubtreePrefixForWorkspaceSource.
func (ws workspaceHistorySource) storeSubtreePrefix() string {
	root := canonicalWorkspacePath(ws.repoRoot)
	container := filepath.Dir(canonicalWorkspacePath(filepath.Dir(ws.beadsPath)))
	if filepath.Base(container) == ".beads" {
		container = filepath.Dir(container)
	}
	rel, err := filepath.Rel(root, container)
	if err != nil || rel == "." || rel == "" || strings.HasPrefix(rel, "..") {
		return ""
	}
	return strings.Trim(filepath.ToSlash(rel), "/") + "/"
}

// workspaceSharedGitMeta is bv's type of the same name: what the members
// that share one repository need to know about each other.
type workspaceSharedGitMeta struct {
	ambiguousByRoot map[string]map[string]bool
	subtreeByKey    map[string]string
	siblingsByKey   map[string][]string
	storeDirsByRoot map[string][]string
}

// buildWorkspaceSharedGitMeta is bv's function of the same name.
func buildWorkspaceSharedGitMeta(sources []workspaceHistorySource, all []model.Issue) workspaceSharedGitMeta {
	meta := workspaceSharedGitMeta{
		ambiguousByRoot: map[string]map[string]bool{},
		subtreeByKey:    map[string]string{},
		siblingsByKey:   map[string][]string{},
		storeDirsByRoot: map[string][]string{},
	}
	byRepo := map[string][]model.Issue{}
	for _, issue := range all {
		k := strings.ToLower(strings.TrimSpace(issue.SourceRepo))
		byRepo[k] = append(byRepo[k], issue)
	}
	byRoot := map[string][]workspaceHistorySource{}
	for _, ws := range sources {
		root := filepath.Clean(ws.repoRoot)
		byRoot[root] = append(byRoot[root], ws)
		meta.subtreeByKey[ws.identityKey()] = ws.storeSubtreePrefix()
		if rel := ws.storeDirRel(); rel != "" {
			meta.storeDirsByRoot[root] = append(meta.storeDirsByRoot[root], rel)
		}
	}
	for root, group := range byRoot {
		if len(group) <= 1 {
			continue
		}
		counts := map[string]int{}
		var subtrees []string
		seenSub := map[string]bool{}
		for _, ws := range group {
			if sub := meta.subtreeByKey[ws.identityKey()]; sub != "" && !seenSub[sub] {
				seenSub[sub] = true
				subtrees = append(subtrees, sub)
			}
			seen := map[string]bool{}
			for _, issue := range byRepo[ws.member.sourceRepo()] {
				local := strings.ToLower(strings.TrimSpace(ws.member.localBeadID(issue)))
				if local != "" && !seen[local] {
					seen[local] = true
					counts[local]++
				}
			}
		}
		sort.Strings(subtrees)
		amb := map[string]bool{}
		for id, n := range counts {
			if n > 1 {
				amb[id] = true
			}
		}
		if len(amb) > 0 {
			meta.ambiguousByRoot[root] = amb
		}
		for _, ws := range group {
			if key := ws.identityKey(); meta.subtreeByKey[key] == "" && len(subtrees) > 0 {
				meta.siblingsByKey[key] = subtrees
			}
		}
	}
	return meta
}

// explicitAliases is bv's buildExplicitAliasesForWorkspaceBeads.
func (m sourceLoad) explicitAliases(issues []model.Issue) map[string]string {
	var aliases map[string]string
	for _, issue := range issues {
		local := m.localBeadID(issue)
		if issue.ID != "" && local != "" && !strings.EqualFold(issue.ID, local) {
			if aliases == nil {
				aliases = make(map[string]string, len(issues))
			}
			aliases[issue.ID] = local
		}
	}
	return aliases
}

// workspaceMemberCorrelator is bv's newCorrelatorWithFeedback for one
// member, with the session's id patterns in its explicit matcher.
func (s *Session) workspaceMemberCorrelator(ws workspaceHistorySource) (*correlation.Correlator, error) {
	beadsDir := ""
	if candidate := filepath.Dir(ws.beadsPath); candidate != "" {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			beadsDir = candidate
		}
	}
	if beadsDir == "" {
		var err error
		if beadsDir, err = loader.GetBeadsDir(ws.repoRoot); err != nil {
			return nil, fmt.Errorf("getting beads directory: %w", err)
		}
	}
	store := correlation.NewFeedbackStore(beadsDir)
	if err := store.Load(); err != nil {
		return nil, fmt.Errorf("loading feedback: %w", err)
	}
	_, patterns := s.historyIDPatterns()
	c := s.newCorrelator(historyPlace{workDir: ws.repoRoot, beadsPath: ws.beadsPath}, patterns)
	return c.WithFeedbackStore(store), nil
}

// memberLocals is one member's beads by local id, and the map back to the
// workspace's ids.
func (m sourceLoad) memberLocals(issues []model.Issue) ([]correlation.BeadInfo, map[string]string) {
	l2q := make(map[string]string, len(issues))
	infos := make([]correlation.BeadInfo, 0, len(issues))
	for _, issue := range issues {
		local := m.localBeadID(issue)
		l2q[local] = issue.ID
		infos = append(infos, correlation.BeadInfo{ID: local, Title: issue.Title, Status: string(issue.Status)})
	}
	return infos, l2q
}

// workspaceHistoryReport is bv's generateWorkspaceCorrelationReport for an
// export: each member's report over its exported beads, qualified and merged.
// Only the histories and the commit index are filled — what the time-travel
// history reads.
func (s *Session) workspaceHistoryReport(
	sources []workspaceHistorySource, prefixFiles bool, issues, fullIssues []model.Issue, limit int,
) (*correlation.HistoryReport, error) {
	if len(sources) == 0 {
		return nil, fmt.Errorf("no git repositories available in workspace")
	}
	all := issues
	if len(fullIssues) > 0 {
		all = fullIssues
	}
	meta := buildWorkspaceSharedGitMeta(sources, all)
	known := make(map[string]bool, len(all))
	for _, issue := range all {
		known[issue.ID] = true
	}
	byRepo := map[string][]model.Issue{}
	for _, issue := range issues {
		k := strings.ToLower(strings.TrimSpace(issue.SourceRepo))
		byRepo[k] = append(byRepo[k], issue)
	}

	merged := map[string]correlation.BeadHistory{}
	for _, ws := range sources {
		m := ws.member
		repoIssues := byRepo[m.sourceRepo()]
		infos, l2q := m.memberLocals(repoIssues)
		root, key := filepath.Clean(ws.repoRoot), ws.identityKey()
		opts := correlation.CorrelatorOptions{
			Limit:                  limit,
			ExplicitIDAliases:      m.explicitAliases(repoIssues),
			AmbiguousUnprefixedIDs: meta.ambiguousByRoot[root],
			StoreSubtreePrefix:     meta.subtreeByKey[key],
			SiblingSubtreePrefixes: meta.siblingsByKey[key],
		}
		c, err := s.workspaceMemberCorrelator(ws)
		if err != nil {
			return nil, err
		}
		part, err := c.GenerateReport(infos, opts)
		if err != nil {
			return nil, fmt.Errorf("correlating workspace repository %q: %w", ws.repoLabel, err)
		}
		for local, hist := range part.Histories {
			qual := m.qualify(local, l2q, known)
			hist.BeadID = qual
			events := make([]correlation.BeadEvent, len(hist.Events))
			for i, ev := range hist.Events {
				events[i] = m.remapEvent(ev, l2q, known)
			}
			hist.Events = events
			hist.Milestones = correlation.GetBeadMilestones(hist.Events)
			commits := make([]correlation.CorrelatedCommit, len(hist.Commits))
			for i, cc := range hist.Commits {
				cc.BeadID = qual
				if prefixFiles && ws.repoLabel != "" && len(cc.Files) > 0 {
					files := make([]correlation.FileChange, len(cc.Files))
					for j, f := range cc.Files {
						f.Path = path.Join(ws.repoLabel, strings.TrimPrefix(filepath.ToSlash(f.Path), "./"))
						files[j] = f
					}
					cc.Files = files
				}
				commits[i] = cc
			}
			hist.Commits = commits
			merged[qual] = hist
		}
	}
	return &correlation.HistoryReport{
		GeneratedAt: robotNow(),
		Histories:   merged,
		CommitIndex: correlation.BuildCommitIndex(merged),
	}, nil
}

// workspaceOrphanReport is bv's detectWorkspaceOrphans for an export: per
// repository, the orphan detector over every member's report in it, its
// candidates kept to the exported beads, then merged across repositories.
func (s *Session) workspaceOrphanReport(
	sources []workspaceHistorySource, prefixFiles bool, issues, fullIssues []model.Issue, limit int, now time.Time,
) (*correlation.OrphanReport, error) {
	if len(sources) == 0 {
		return nil, fmt.Errorf("no git repositories available in workspace")
	}
	all := issues
	if len(fullIssues) > 0 {
		all = fullIssues
	}
	meta := buildWorkspaceSharedGitMeta(sources, all)
	known := make(map[string]bool, len(all))
	fullByRepo := map[string][]model.Issue{}
	for _, issue := range all {
		known[issue.ID] = true
		k := strings.ToLower(strings.TrimSpace(issue.SourceRepo))
		fullByRepo[k] = append(fullByRepo[k], issue)
	}
	scoped := make(map[string]bool, len(issues))
	for _, issue := range issues {
		scoped[issue.ID] = true
	}
	isScoped := len(scoped) < len(all)

	var rootOrder []string
	byRoot := map[string][]workspaceHistorySource{}
	for _, ws := range sources {
		root := filepath.Clean(ws.repoRoot)
		if _, ok := byRoot[root]; !ok {
			rootOrder = append(rootOrder, root)
		}
		byRoot[root] = append(byRoot[root], ws)
	}

	var candidates []correlation.OrphanCandidate
	var stats correlation.OrphanReportStats
	_, patterns := s.historyIDPatterns()
	for _, root := range rootOrder {
		group := byRoot[root]
		primary := group[0]
		histories := map[string]correlation.BeadHistory{}
		type rejectSource struct {
			report  *correlation.HistoryReport
			qualify func(string) string
		}
		var rejects []rejectSource
		for _, ws := range group {
			m := ws.member
			key := ws.identityKey()
			repoIssues := fullByRepo[m.sourceRepo()]
			infos, l2q := m.memberLocals(repoIssues)
			c, err := s.workspaceMemberCorrelator(ws)
			if err != nil {
				return nil, err
			}
			part, err := c.GenerateReport(infos, correlation.CorrelatorOptions{
				Limit:                  limit,
				ExplicitIDAliases:      m.explicitAliases(repoIssues),
				AmbiguousUnprefixedIDs: meta.ambiguousByRoot[root],
				StoreSubtreePrefix:     meta.subtreeByKey[key],
				SiblingSubtreePrefixes: meta.siblingsByKey[key],
			})
			if err != nil {
				return nil, fmt.Errorf("correlating workspace repository %q: %w", ws.repoLabel, err)
			}
			rejects = append(rejects, rejectSource{report: part, qualify: func(local string) string {
				return m.qualify(local, l2q, known)
			}})
			for local, hist := range part.Histories {
				qual := m.qualify(local, l2q, known)
				hist.BeadID = qual
				events := make([]correlation.BeadEvent, len(hist.Events))
				for i, ev := range hist.Events {
					events[i] = m.remapEvent(ev, l2q, known)
				}
				hist.Events = events
				hist.Milestones = correlation.GetBeadMilestones(hist.Events)
				commits := make([]correlation.CorrelatedCommit, len(hist.Commits))
				for i, cc := range hist.Commits {
					cc.BeadID = qual
					commits[i] = cc
				}
				hist.Commits = commits
				histories[qual] = hist
			}
		}
		rootReport := &correlation.HistoryReport{
			GeneratedAt: robotNow(),
			Histories:   histories,
			CommitIndex: correlation.BuildCommitIndex(histories),
		}
		for _, r := range rejects {
			rootReport.MergeRejectedPairs(r.report, r.qualify)
		}
		var part *correlation.OrphanReport
		var err error
		withIDPatterns(patterns, func() {
			detector := correlation.NewOrphanDetectorAt(rootReport, root, now).WithStoreDirs(meta.storeDirsByRoot[root]...)
			if isScoped {
				detector.WithScopeFilter(scoped)
			}
			part, err = detector.DetectOrphans(correlation.ExtractOptions{Limit: limit})
		})
		if err != nil {
			return nil, fmt.Errorf("detecting orphans in %q: %w", primary.repoLabel, err)
		}

		dropped := 0
		for _, cand := range part.Candidates {
			if isScoped {
				if cand.ExcludedByScope {
					dropped++
					continue
				}
				kept := make([]correlation.ProbableBead, 0, len(cand.ProbableBeads))
				for _, pb := range cand.ProbableBeads {
					if scoped[pb.BeadID] {
						kept = append(kept, pb)
					}
				}
				if len(cand.ProbableBeads) > 0 && len(kept) == 0 {
					dropped++
					continue
				}
				cand.ProbableBeads = kept
				if len(cand.Signals) > 0 {
					signals := make([]correlation.OrphanSignalHit, 0, len(cand.Signals))
					for _, sig := range cand.Signals {
						if sig.BeadID != "" && !scoped[sig.BeadID] {
							continue
						}
						signals = append(signals, sig)
					}
					cand.Signals = signals
					cand.SuspicionScore = correlation.ComputeOrphanSuspicionScore(signals)
				}
			}
			if prefixFiles && len(group) == 1 && primary.repoLabel != "" && len(cand.Files) > 0 {
				files := make([]string, len(cand.Files))
				for i, f := range cand.Files {
					files[i] = path.Join(primary.repoLabel, strings.TrimPrefix(filepath.ToSlash(f), "./"))
				}
				cand.Files = files
			}
			candidates = append(candidates, cand)
		}
		stats.TotalCommits += max(0, part.Stats.TotalCommits-dropped)
		stats.CorrelatedCount += part.Stats.CorrelatedCount
		stats.OrphanCount += max(0, part.Stats.OrphanCount-dropped)
		stats.BeadsOnlyCommits += part.Stats.BeadsOnlyCommits
	}
	stats.CandidateCount = len(candidates)
	if stats.TotalCommits > 0 {
		stats.OrphanRatio = float64(stats.OrphanCount) / float64(stats.TotalCommits)
	}
	return &correlation.OrphanReport{GeneratedAt: robotNow(), Stats: stats, Candidates: candidates}, nil
}

// workspaceSprints is bv's loadSprintsForContext for a workspace: each loaded
// member's sprints, their bead ids qualified to the workspace's, then the
// workspace root's own `.beads` when it is not a member's; a sprint id two
// sources share is written `<member>:<id>`.
func (s *Session) workspaceSprints(members []sourceLoad, all []model.Issue, workDir string) ([]model.Sprint, error) {
	known := make(map[string]bool, len(all))
	byRepo := map[string][]model.Issue{}
	for _, issue := range all {
		known[issue.ID] = true
		k := strings.ToLower(strings.TrimSpace(issue.SourceRepo))
		byRepo[k] = append(byRepo[k], issue)
	}
	type entry struct {
		sprint model.Sprint
		repo   string
	}
	var entries []entry
	seen := map[string]bool{}
	add := func(beadsDir string, member *sourceLoad) error {
		if strings.TrimSpace(beadsDir) == "" {
			return nil
		}
		clean := filepath.Clean(beadsDir)
		if abs, err := filepath.Abs(clean); err == nil {
			clean = filepath.Clean(abs)
		}
		if seen[clean] {
			return nil
		}
		seen[clean] = true
		loaded, err := loader.LoadSprintsFromFile(filepath.Join(clean, loader.SprintsFileName))
		if err != nil {
			return err
		}
		var qualify func(string) string
		label := ""
		if member != nil {
			m := *member
			label = strings.TrimSpace(m.name)
			if label == "" {
				label = m.sourceRepo()
			}
			if label == "" && m.prefix != "" {
				label = strings.TrimRight(m.prefix, "-:_")
			}
			_, l2q := m.memberLocals(byRepo[m.sourceRepo()])
			qualify = func(id string) string { return m.qualify(id, l2q, known) }
		}
		for _, sp := range loaded {
			if qualify != nil && len(sp.BeadIDs) > 0 {
				ids := make([]string, len(sp.BeadIDs))
				for i, id := range sp.BeadIDs {
					ids[i] = qualify(id)
				}
				sp.BeadIDs = ids
			}
			entries = append(entries, entry{sprint: sp, repo: label})
		}
		return nil
	}
	for i := range members {
		if !members[i].loaded() {
			continue
		}
		if err := add(members[i].beadsDir(), &members[i]); err != nil {
			return nil, err
		}
	}
	if workDir != "" {
		if rootBeads, err := loader.GetBeadsDir(workDir); err == nil {
			if err := add(rootBeads, nil); err != nil {
				return nil, err
			}
		}
	}
	counts := map[string]int{}
	for _, e := range entries {
		counts[e.sprint.ID]++
	}
	sprints := make([]model.Sprint, len(entries))
	for i, e := range entries {
		if counts[e.sprint.ID] > 1 && e.repo != "" {
			e.sprint.ID = e.repo + ":" + e.sprint.ID
			if e.sprint.Name != "" && !strings.HasPrefix(e.sprint.Name, "["+e.repo+"]") {
				e.sprint.Name = "[" + e.repo + "] " + e.sprint.Name
			}
		}
		sprints[i] = e.sprint
	}
	return sprints, nil
}
