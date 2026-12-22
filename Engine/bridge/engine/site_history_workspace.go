package engine

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/loader"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	"github.com/Dicklesworthstone/beads_viewer/pkg/workspace"
	"github.com/qjam/vbx/engine/correlation"
)

// The history of a multi-repository workspace: the time-travel history of
// its export bundles (vbx-ym8e) and the report every history-correlation
// robot command reads (vbx-njl2).
//
// bv v0.30.0 builds it from one correlation report per member, each walked in
// the member's own repository over the member's local ids and then qualified
// back to the workspace's namespaced ids (generateWorkspaceCorrelationReport),
// and detects orphan commits per repository the same way
// (detectWorkspaceOrphans). Both are unexported in cmd/bv and reproduced here,
// --repo filter included: a member the filter does not match is not walked.
// Every git read still goes through the correlator and objgit (ADR-027).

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
	store, err := memberFeedbackStore(ws)
	if err != nil {
		return nil, err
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

// workspaceHistoryScope is the part of bv's RobotContext the workspace
// history reads: the scope's beads (ctx.Issues), the whole set
// (ctx.FullIssues), the scope's candidates (ctx.CandidateIDs, nil when
// nothing scopes the view) and the envelope's data hash (ctx.DataHash).
type workspaceHistoryScope struct {
	issues     []model.Issue
	full       []model.Issue
	candidates map[string]bool
	dataHash   string
	// asOf is the revision the view was answered at, whose members each
	// walk from their own commit for it. Nil for the present.
	asOf *asOfInfo
	// repo is bv's --repo: only the members it matches are walked.
	repo string
}

// all is bv's allWorkspaceIssues: the whole set where there is one.
func (sc workspaceHistoryScope) all() []model.Issue {
	if len(sc.full) > 0 {
		return sc.full
	}
	return sc.issues
}

// workspaceCorrelator is the member's correlator: with its feedback store,
// unless the report is raw (bv's generateRawCorrelationReport) or historical.
func (s *Session) workspaceCorrelator(ws workspaceHistorySource, raw bool) (*correlation.Correlator, error) {
	if raw {
		_, patterns := s.historyIDPatterns()
		return s.newCorrelator(historyPlace{workDir: ws.repoRoot, beadsPath: ws.beadsPath}, patterns), nil
	}
	return s.workspaceMemberCorrelator(ws)
}

// resolveLocalTarget is bv's closure of the same name in
// generateWorkspaceCorrelationReportWithContext: the member's own id for a
// target bead, the aliases it may also go by, and whether the member holds it.
func (m sourceLoad) resolveLocalTarget(targetID string, fullByID map[string]model.Issue) (string, []string, bool) {
	if target, ok := fullByID[targetID]; ok {
		if !strings.EqualFold(strings.TrimSpace(target.SourceRepo), m.sourceRepo()) {
			return "", nil, false
		}
		return m.localBeadID(target), nil, true
	}
	if prefix := m.prefix; prefix != "" {
		if len(targetID) > len(prefix) && strings.EqualFold(targetID[:len(prefix)], prefix) {
			stripped := targetID[len(prefix):]
			if !strings.EqualFold(stripped, targetID) {
				return stripped, []string{targetID}, true
			}
			return stripped, nil, true
		}
		return "", nil, false
	}
	return targetID, nil, true
}

// workspaceHistoryReport is bv's generateWorkspaceCorrelationReport: each
// member's report over its beads in scope, walked in the member's own
// repository, its ids qualified to the workspace's and its file paths written
// under the member's name when the members span repositories, then merged —
// histories, commit index, statistics, window and causal history. A target
// bead (opts.BeadID, opts.CausalityBeadID) is walked only in the member that
// holds it. Under --as-of each member walks from its own commit for the
// revision (workspaceSourceRevision, vbx-jaek). Under --repo only the members
// the filter matches are walked (vbx-3q2e).
func (s *Session) workspaceHistoryReport(
	sources []workspaceHistorySource, prefixFiles bool, sc workspaceHistoryScope,
	opts correlation.CorrelatorOptions, raw bool,
) (*correlation.HistoryReport, error) {
	if len(sources) == 0 {
		return nil, fmt.Errorf("no git repositories available in workspace")
	}
	all := sc.all()
	meta := buildWorkspaceSharedGitMeta(sources, all)
	known := make(map[string]bool, len(all))
	fullByID := make(map[string]model.Issue, len(all))
	for _, issue := range all {
		known[issue.ID] = true
		fullByID[issue.ID] = issue
	}
	byRepo := map[string][]model.Issue{}
	for _, issue := range sc.issues {
		k := strings.ToLower(strings.TrimSpace(issue.SourceRepo))
		byRepo[k] = append(byRepo[k], issue)
	}
	targetFilterID := strings.TrimSpace(opts.BeadID)
	targetCausalID := strings.TrimSpace(opts.CausalityBeadID)

	merged := map[string]correlation.BeadHistory{}
	var strategies []correlation.StrategyRun
	var feedback *correlation.FeedbackApplied
	var causal *correlation.CausalHistory
	var gitRange, latestSHA string
	var latestTime time.Time
	walked := 0
	countedRoots := map[string]bool{}

	for _, ws := range sources {
		m := ws.member
		if !m.matchesRepoFilter(sc.repo) {
			continue
		}
		repoIssues := byRepo[m.sourceRepo()]
		infos, l2q := m.memberLocals(repoIssues)
		root, key := filepath.Clean(ws.repoRoot), ws.identityKey()
		repoOpts := opts
		repoOpts.Revision = workspaceSourceRevision(sc.asOf, m, opts.Revision)
		repoOpts.ExplicitIDAliases = m.explicitAliases(repoIssues)
		repoOpts.AmbiguousUnprefixedIDs = meta.ambiguousByRoot[root]
		repoOpts.StoreSubtreePrefix = meta.subtreeByKey[key]
		repoOpts.SiblingSubtreePrefixes = meta.siblingsByKey[key]
		addLocal := func(local string) {
			if local == "" {
				return
			}
			if _, ok := l2q[local]; !ok {
				l2q[local] = workspace.QualifyID(local, m.prefix)
			}
		}
		if targetFilterID != "" {
			local, aliases, ok := m.resolveLocalTarget(targetFilterID, fullByID)
			if !ok {
				continue
			}
			repoOpts.BeadID = local
			repoOpts.TargetBeadAliases = append(append([]string(nil), repoOpts.TargetBeadAliases...), aliases...)
			addLocal(local)
			for _, al := range aliases {
				addLocal(al)
			}
		}
		if targetCausalID != "" {
			local, aliases, ok := m.resolveLocalTarget(targetCausalID, fullByID)
			if !ok {
				continue
			}
			repoOpts.CausalityBeadID = local
			for _, al := range aliases {
				repoOpts.TargetBeadAliases = append(repoOpts.TargetBeadAliases, al)
				addLocal(al)
			}
			addLocal(local)
		}

		c, err := s.workspaceCorrelator(ws, raw || opts.Revision != "" || sc.asOf != nil)
		if err != nil {
			return nil, err
		}
		part, err := c.GenerateReport(infos, repoOpts)
		if err != nil {
			return nil, fmt.Errorf("correlating workspace repository %q: %w", ws.repoLabel, err)
		}
		if gitRange == "" {
			gitRange = part.GitRange
		}
		if part.Window != nil && !countedRoots[root] {
			countedRoots[root] = true
			walked += part.Window.Commits
		}
		strategies = append(strategies, part.Stats.Strategies...)
		if fa := part.Stats.FeedbackApplied; fa != nil {
			if feedback == nil {
				feedback = &correlation.FeedbackApplied{}
			}
			feedback.Confirmed += fa.Confirmed
			feedback.Rejected += fa.Rejected
			feedback.Ignored += fa.Ignored
		}
		for local, hist := range part.Histories {
			qual := m.qualify(local, l2q, known)
			hist.BeadID = qual
			events := make([]correlation.BeadEvent, len(hist.Events))
			for i, ev := range hist.Events {
				events[i] = m.remapEvent(ev, l2q, known)
				if events[i].Timestamp.After(latestTime) {
					latestTime, latestSHA = events[i].Timestamp, events[i].CommitSHA
				}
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
				if cc.Timestamp.After(latestTime) {
					latestTime, latestSHA = cc.Timestamp, cc.SHA
				}
				commits[i] = cc
			}
			hist.Commits = commits
			merged[qual] = hist
		}
		if part.CausalHistory != nil {
			ch := *part.CausalHistory
			ch.BeadID = m.qualify(ch.BeadID, l2q, known)
			qualifyAll := func(ids []string) []string {
				if len(ids) == 0 {
					return ids
				}
				out := make([]string, len(ids))
				for j, id := range ids {
					out[j] = m.qualify(id, l2q, known)
				}
				return out
			}
			obs := make([]correlation.CausalObservation, len(ch.Observations))
			for i, o := range ch.Observations {
				o.Before.Issue = m.remapState(o.Before.Issue, l2q, known)
				o.Before.Blockers = qualifyAll(o.Before.Blockers)
				o.After.Issue = m.remapState(o.After.Issue, l2q, known)
				o.After.Blockers = qualifyAll(o.After.Blockers)
				if len(o.Changes) > 0 {
					changes := make([]correlation.BeadEvent, len(o.Changes))
					for j, ev := range o.Changes {
						changes[j] = m.remapEvent(ev, l2q, known)
					}
					o.Changes = changes
				}
				obs[i] = o
			}
			ch.Observations = obs
			causal = &ch
		}
		if latestSHA == "" && part.LatestCommitSHA != "" {
			latestSHA = part.LatestCommitSHA
		}
	}

	if opts.Revision != "" {
		latestSHA = opts.Revision
	}
	dataHash := sc.dataHash
	if dataHash == "" {
		dataHash = analysis.ComputeDataHash(sc.issues)
	}
	return &correlation.HistoryReport{
		GeneratedAt:     robotNow(),
		DataHash:        dataHash,
		GitRange:        gitRange,
		LatestCommitSHA: latestSHA,
		Window: &correlation.HistoryWindow{
			Revision: opts.Revision,
			Limit:    opts.Limit,
			Since:    opts.Since,
			Until:    opts.Until,
			Commits:  walked,
		},
		Stats:         recomputeHistoryStats(merged, strategies, feedback),
		Histories:     merged,
		CommitIndex:   correlation.BuildCommitIndex(merged),
		CausalHistory: causal,
	}, nil
}

// workspaceOrphanReport is bv's detectWorkspaceOrphans: per repository, the
// orphan detector over every member's report in it — each over the member's
// whole set of beads — its candidates kept to the scope, then merged across
// repositories and ordered by suspicion.
func (s *Session) workspaceOrphanReport(
	sources []workspaceHistorySource, prefixFiles bool, sc workspaceHistoryScope, limit int, now time.Time,
) (*correlation.OrphanReport, error) {
	if len(sources) == 0 {
		return nil, fmt.Errorf("no git repositories available in workspace")
	}
	all := sc.all()
	meta := buildWorkspaceSharedGitMeta(sources, all)
	known := make(map[string]bool, len(all))
	fullByRepo := map[string][]model.Issue{}
	for _, issue := range all {
		known[issue.ID] = true
		k := strings.ToLower(strings.TrimSpace(issue.SourceRepo))
		fullByRepo[k] = append(fullByRepo[k], issue)
	}
	var scoped map[string]bool
	if sc.candidates != nil {
		scoped = make(map[string]bool, len(sc.candidates))
		for id, ok := range sc.candidates {
			if ok {
				scoped[id] = true
			}
		}
	} else {
		scoped = make(map[string]bool, len(sc.issues))
		for _, issue := range sc.issues {
			scoped[issue.ID] = true
		}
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

	candidates := []correlation.OrphanCandidate{}
	byBead := map[string][]string{}
	var stats correlation.OrphanReportStats
	var window correlation.OrphanWindow
	var gitRange string
	var usageHints []string
	_, patterns := s.historyIDPatterns()
	for _, root := range rootOrder {
		group := byRoot[root]
		if sc.repo != "" && !anyMatchesRepoFilter(group, sc.repo) {
			continue
		}
		if sc.candidates != nil {
			anyScoped := false
			for _, ws := range group {
				for _, issue := range fullByRepo[ws.member.sourceRepo()] {
					if scoped[issue.ID] {
						anyScoped = true
						break
					}
				}
				if anyScoped {
					break
				}
			}
			if !anyScoped {
				continue
			}
		}
		primary := group[0]
		for _, ws := range group {
			if ws.member.matchesRepoFilter(sc.repo) {
				primary = ws
				break
			}
		}
		histories := map[string]correlation.BeadHistory{}
		// Under --repo, the store subtrees of the members it matches and of
		// those it does not, for a repository several members share.
		var matchedSubtrees, unmatchedSubtrees []string
		matchedRootStore := false
		var rootWindow *correlation.HistoryWindow
		var rootGitRange string
		var rootFeedback *correlation.FeedbackApplied
		type rejectSource struct {
			report  *correlation.HistoryReport
			qualify func(string) string
		}
		var rejects []rejectSource
		for _, ws := range group {
			m := ws.member
			key := ws.identityKey()
			if sub := meta.subtreeByKey[key]; sc.repo != "" {
				switch {
				case m.matchesRepoFilter(sc.repo) && sub == "":
					matchedRootStore = true
				case m.matchesRepoFilter(sc.repo):
					matchedSubtrees = append(matchedSubtrees, sub)
				case sub != "":
					unmatchedSubtrees = append(unmatchedSubtrees, sub)
				}
			}
			repoIssues := fullByRepo[m.sourceRepo()]
			infos, l2q := m.memberLocals(repoIssues)
			// bv builds a historical walk's correlator without the feedback
			// store, as the single-repository walk does.
			c, err := s.workspaceCorrelator(ws, sc.asOf != nil)
			if err != nil {
				return nil, err
			}
			part, err := c.GenerateReport(infos, correlation.CorrelatorOptions{
				Limit:                  limit,
				Revision:               workspaceSourceRevision(sc.asOf, m, sc.asOf.commitOrEmpty()),
				ExplicitIDAliases:      m.explicitAliases(repoIssues),
				AmbiguousUnprefixedIDs: meta.ambiguousByRoot[root],
				StoreSubtreePrefix:     meta.subtreeByKey[key],
				SiblingSubtreePrefixes: meta.siblingsByKey[key],
			})
			if err != nil {
				return nil, fmt.Errorf("correlating workspace repository %q: %w", ws.repoLabel, err)
			}
			if rootGitRange == "" {
				rootGitRange = part.GitRange
			}
			if rootWindow == nil && part.Window != nil {
				cp := *part.Window
				rootWindow = &cp
			}
			if fa := part.Stats.FeedbackApplied; fa != nil {
				if rootFeedback == nil {
					rootFeedback = &correlation.FeedbackApplied{}
				}
				rootFeedback.Confirmed += fa.Confirmed
				rootFeedback.Rejected += fa.Rejected
				rootFeedback.Ignored += fa.Ignored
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
			DataHash:    sc.dataHash,
			GitRange:    rootGitRange,
			Window:      rootWindow,
			Stats:       correlation.HistoryStats{FeedbackApplied: rootFeedback},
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
			if sc.repo != "" && len(group) > 1 {
				if matchedRootStore && len(unmatchedSubtrees) > 0 {
					detector.WithSubtreeScope(nil, unmatchedSubtrees)
				} else if !matchedRootStore && len(matchedSubtrees) > 0 {
					detector.WithSubtreeScope(matchedSubtrees, nil)
				}
			}
			part, err = detector.DetectOrphans(correlation.ExtractOptions{
				Limit: limit, Revision: workspaceSourceRevision(sc.asOf, primary.member, sc.asOf.commitOrEmpty()),
			})
		})
		if err != nil {
			return nil, fmt.Errorf("detecting orphans in %q: %w", primary.repoLabel, err)
		}
		if gitRange == "" {
			gitRange = part.GitRange
		}
		if len(usageHints) == 0 {
			usageHints = part.UsageHints
		}
		if window.Source == "" {
			window = part.Window
		} else {
			window.Commits += part.Window.Commits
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
			if sc.repo != "" && len(group) > 1 && len(cand.Files) > 0 &&
				!touchesRepoScope(cand.Files, matchedRootStore, matchedSubtrees, unmatchedSubtrees) {
				dropped++
				continue
			}
			if prefixFiles && len(group) == 1 && primary.repoLabel != "" && len(cand.Files) > 0 {
				files := make([]string, len(cand.Files))
				for i, f := range cand.Files {
					files[i] = path.Join(primary.repoLabel, strings.TrimPrefix(filepath.ToSlash(f), "./"))
				}
				cand.Files = files
			}
			for _, pb := range cand.ProbableBeads {
				byBead[pb.BeadID] = append(byBead[pb.BeadID], cand.ShortSHA)
			}
			candidates = append(candidates, cand)
		}
		stats.TotalCommits += max(0, part.Stats.TotalCommits-dropped)
		stats.CorrelatedCount += part.Stats.CorrelatedCount
		stats.OrphanCount += max(0, part.Stats.OrphanCount-dropped)
		stats.BeadsOnlyCommits += part.Stats.BeadsOnlyCommits
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].SuspicionScore != candidates[j].SuspicionScore {
			return candidates[i].SuspicionScore > candidates[j].SuspicionScore
		}
		if !candidates[i].Timestamp.Equal(candidates[j].Timestamp) {
			return candidates[i].Timestamp.After(candidates[j].Timestamp)
		}
		return candidates[i].SHA < candidates[j].SHA
	})
	stats.CandidateCount = len(candidates)
	if stats.TotalCommits > 0 {
		stats.OrphanRatio = float64(stats.OrphanCount) / float64(stats.TotalCommits)
	}
	if len(candidates) > 0 {
		total := 0
		for _, c := range candidates {
			total += c.SuspicionScore
		}
		stats.AvgSuspicion = float64(total) / float64(len(candidates))
	}
	dataHash := sc.dataHash
	if dataHash == "" {
		dataHash = analysis.ComputeDataHash(sc.issues)
	}
	return &correlation.OrphanReport{
		GeneratedAt: robotNow(),
		GitRange:    gitRange,
		DataHash:    dataHash,
		Window:      window,
		Stats:       stats,
		Candidates:  candidates,
		ByBead:      byBead,
		UsageHints:  usageHints,
	}, nil
}

// workspaceSprints is bv's loadSprintsForContext for a workspace: each loaded
// member's sprints, their bead ids qualified to the workspace's, then the
// workspace root's own `.beads` when it is not a member's; a sprint id two
// sources share is written `<member>:<id>`. Under a --repo (repo) only the
// members it matches are read, and never the root's own sprints — so a name
// two members share keeps no `[member]` mark once one of them is filtered out.
func (s *Session) workspaceSprints(members []sourceLoad, all []model.Issue, workDir, repo string) ([]model.Sprint, error) {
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
	cleanDir := func(beadsDir string) string {
		clean := filepath.Clean(beadsDir)
		if abs, err := filepath.Abs(clean); err == nil {
			clean = filepath.Clean(abs)
		}
		return clean
	}
	add := func(beadsDir string, member *sourceLoad) error {
		if strings.TrimSpace(beadsDir) == "" {
			return nil
		}
		clean := cleanDir(beadsDir)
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
		if !members[i].matchesRepoFilter(repo) {
			// bv marks a skipped member's store seen, so nothing later
			// reads it back in.
			if dir := members[i].beadsDir(); strings.TrimSpace(dir) != "" {
				seen[cleanDir(dir)] = true
			}
			continue
		}
		if err := add(members[i].beadsDir(), &members[i]); err != nil {
			return nil, err
		}
	}
	if workDir != "" && strings.TrimSpace(repo) == "" {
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

// isWorkspace reports whether the session is a multi-repository workspace,
// whose history bv builds from each member's repository rather than from one.
func (s *Session) isWorkspace() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.kind == "workspace"
}

// workspaceRobotHistory is the history report a robot command reads over a
// workspace: bv's generateCorrelationReportForContext taking its workspace
// branch, over the scope's beads, with the whole set's data hash. The place
// is the workspace's directory; there is no single beads file.
func (s *Session) workspaceRobotHistory(asOf *asOfInfo, repo string, issues []model.Issue, opts correlation.CorrelatorOptions, raw bool) (*correlation.HistoryReport, historyPlace, error) {
	members, full, dataHash := s.workspaceHistoryBase(asOf)
	sources, prefixFiles := workspaceHistorySources(members)
	report, err := s.workspaceHistoryReport(sources, prefixFiles,
		workspaceHistoryScope{issues: issues, full: full, dataHash: dataHash, asOf: asOf, repo: repo}, opts, raw)
	return report, historyPlace{workDir: s.projectDir()}, err
}

// viewHistoryReport is historyReport for a robot command's view. Over a
// workspace the report carries the view's data hash — bv's ctx.DataHash, the
// subgraph's under --graph-root — as bv's workspace report does.
func (s *Session) viewHistoryReport(v robotView, issues []model.Issue, opts correlation.CorrelatorOptions, refresh, raw bool) (*correlation.HistoryReport, historyPlace, error) {
	if !s.isWorkspace() {
		return s.historyReport(issues, opts, refresh, raw)
	}
	report, place, err := s.workspaceRobotHistory(v.asOf, v.scope.repo, issues, opts, raw)
	if err == nil {
		if hash := v.envelopeDataHash(); hash != "" {
			report.DataHash = hash
		}
	}
	return report, place, err
}

// workspaceRobotOrphans is --robot-orphans over a workspace: bv's
// detectWorkspaceOrphans over the scope's candidates (nil when unscoped).
func (s *Session) workspaceRobotOrphans(v robotView, limit int) (*correlation.OrphanReport, error) {
	members, full, _ := s.workspaceHistoryBase(v.asOf)
	sources, prefixFiles := workspaceHistorySources(members)
	return s.workspaceOrphanReport(sources, prefixFiles, workspaceHistoryScope{
		issues: v.issues, full: full, candidates: v.scopeCandidates(), dataHash: v.envelopeDataHash(), asOf: v.asOf,
		repo: v.scope.repo,
	}, limit, robotNow())
}

// workspaceHistoryBase is the members a workspace's history walks, the whole
// bead set it qualifies against and that set's data hash: the session's, or
// under --as-of the revision's (bv's ctx.FullIssues there is the historical
// set, and each source carries its own commit).
func (s *Session) workspaceHistoryBase(asOf *asOfInfo) ([]sourceLoad, []model.Issue, string) {
	if asOf.workspace() {
		return asOf.members, asOf.issues, analysis.ComputeDataHash(asOf.issues)
	}
	s.mu.RLock()
	members := s.sourceLoads
	s.mu.RUnlock()
	whole := s.wholeView()
	return members, whole.issues, whole.dataHash
}

// workspaceReportFilePaths is bv's resolveWorkspaceReportFilePaths: the
// report's files that a path is the tail of, one directory down — a member's
// file written under its name — sorted. Nil when the path is in the report as
// given, which the caller then looks up directly.
func workspaceReportFilePaths(report *correlation.HistoryReport, rawQuery string) []string {
	if report == nil {
		return nil
	}
	clean := strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(rawQuery), "\\", "/"), "./")
	if clean == "" {
		return nil
	}
	suffix := "/" + clean
	seen := map[string]bool{}
	var matches []string
	for _, hist := range report.Histories {
		for _, cc := range hist.Commits {
			for _, fc := range cc.Files {
				norm := strings.TrimPrefix(strings.ReplaceAll(fc.Path, "\\", "/"), "./")
				if norm == clean {
					return nil
				}
				if strings.HasSuffix(norm, suffix) && strings.Count(strings.TrimSuffix(norm, suffix), "/") == 0 && !seen[fc.Path] {
					seen[fc.Path] = true
					matches = append(matches, fc.Path)
				}
			}
		}
	}
	sort.Strings(matches)
	return matches
}

// memberFeedbackStore is bv's loadCorrelationFeedbackStoreForBeadsPath for
// one member: the correlation feedback beside the member's beads file, or in
// the beads directory of its repository when that is not a directory.
func memberFeedbackStore(ws workspaceHistorySource) (*correlation.FeedbackStore, error) {
	beadsDir := ""
	if strings.TrimSpace(ws.beadsPath) != "" {
		candidate := filepath.Dir(ws.beadsPath)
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
	return store, nil
}

// workspaceFeedbackTarget is where a verdict on a link to one bead lives over a
// workspace (vbx-0o1z): the member's own feedback store, the id that member
// knows the bead by — what the store is keyed on, and what its own report
// reads back — and the repository a confirmed commit is resolved in. bv's
// resolveWorkspaceFeedbackStoreAndRepoForBead: the member whose SourceRepo the
// bead carries, else, for a bead no member holds (deleted), the member whose
// prefix is the longest that begins its id. There the id is the stripped one
// unless the member's own history names the bead by its workspace id. --repo is
// not ported.
func (s *Session) workspaceFeedbackTarget(beadID string) (*correlation.FeedbackStore, string, string, error) {
	members, all, _ := s.workspaceHistoryBase(nil)
	sources, _ := workspaceHistorySources(members)
	for _, issue := range all {
		if issue.ID != beadID {
			continue
		}
		for _, ws := range sources {
			if strings.EqualFold(strings.TrimSpace(issue.SourceRepo), strings.TrimSpace(ws.member.sourceRepo())) {
				store, err := memberFeedbackStore(ws)
				if err != nil {
					return nil, "", "", err
				}
				return store, ws.member.localBeadID(issue), ws.repoRoot, nil
			}
		}
	}
	var best *workspaceHistorySource
	for i := range sources {
		prefix := sources[i].member.prefix
		if prefix != "" && len(beadID) > len(prefix) && strings.EqualFold(beadID[:len(prefix)], prefix) &&
			(best == nil || len(prefix) > len(best.member.prefix)) {
			best = &sources[i]
		}
	}
	if best == nil {
		return nil, "", "", fmt.Errorf("workspace repository not found for bead %q", beadID)
	}
	store, err := memberFeedbackStore(*best)
	if err != nil {
		return nil, "", "", err
	}
	stripped := beadID[len(best.member.prefix):]
	if !strings.EqualFold(stripped, beadID) {
		_, patterns := s.historyIDPatterns()
		c := s.newCorrelator(historyPlace{workDir: best.repoRoot, beadsPath: best.beadsPath}, patterns)
		if part, err := c.GenerateReport(nil, correlation.CorrelatorOptions{
			BeadID: stripped, TargetBeadAliases: []string{beadID},
		}); err == nil {
			if _, ok := part.Histories[beadID]; ok {
				return store, beadID, best.repoRoot, nil
			}
		}
	}
	return store, stripped, best.repoRoot, nil
}

// workspaceFeedback is every member's correlation feedback over a workspace,
// each verdict's bead under the workspace's id, and the stats bv's
// loadWorkspaceCorrelationFeedbackStats aggregates from them: counts summed,
// the averages weighted by each member's counts, a beads directory two members
// share read once.
func (s *Session) workspaceFeedback() ([]correlation.CorrelationFeedback, correlation.FeedbackStats, error) {
	members, all, _ := s.workspaceHistoryBase(nil)
	sources, _ := workspaceHistorySources(members)
	if len(sources) == 0 {
		return nil, correlation.FeedbackStats{}, fmt.Errorf("no git repositories available in workspace")
	}
	known := make(map[string]bool, len(all))
	byRepo := make(map[string][]model.Issue)
	for _, issue := range all {
		known[issue.ID] = true
		key := strings.ToLower(strings.TrimSpace(issue.SourceRepo))
		byRepo[key] = append(byRepo[key], issue)
	}
	var agg correlation.FeedbackStats
	var confirmSum, rejectSum float64
	feedback := []correlation.CorrelationFeedback{}
	seen := map[string]bool{}
	for _, ws := range sources {
		beadsDir := ""
		if strings.TrimSpace(ws.beadsPath) != "" {
			beadsDir = filepath.Dir(ws.beadsPath)
		} else {
			var err error
			if beadsDir, err = loader.GetBeadsDir(ws.repoRoot); err != nil {
				continue
			}
		}
		beadsDir = filepath.Clean(beadsDir)
		if seen[beadsDir] {
			continue
		}
		seen[beadsDir] = true
		store := correlation.NewFeedbackStore(beadsDir)
		if err := store.Load(); err != nil {
			return nil, correlation.FeedbackStats{}, fmt.Errorf("loading feedback for %s: %w", ws.repoLabel, err)
		}
		_, l2q := ws.member.memberLocals(byRepo[ws.member.sourceRepo()])
		for _, fb := range store.GetAll() {
			fb.BeadID = ws.member.qualify(fb.BeadID, l2q, known)
			feedback = append(feedback, fb)
		}
		st := store.GetStats()
		agg.TotalFeedback += st.TotalFeedback
		agg.Confirmed += st.Confirmed
		agg.Rejected += st.Rejected
		agg.Ignored += st.Ignored
		confirmSum += st.AvgConfirmConf * float64(st.Confirmed)
		rejectSum += st.AvgRejectConf * float64(st.Rejected)
	}
	if denom := agg.Confirmed + agg.Rejected; denom > 0 {
		agg.AccuracyRate = float64(agg.Confirmed) / float64(denom)
	}
	if agg.Confirmed > 0 {
		agg.AvgConfirmConf = confirmSum / float64(agg.Confirmed)
	}
	if agg.Rejected > 0 {
		agg.AvgRejectConf = rejectSum / float64(agg.Rejected)
	}
	return feedback, agg, nil
}

// anyMatchesRepoFilter reports whether a --repo filter matches any member
// of a repository's group.
func anyMatchesRepoFilter(group []workspaceHistorySource, repo string) bool {
	for _, ws := range group {
		if ws.member.matchesRepoFilter(repo) {
			return true
		}
	}
	return false
}

// touchesRepoScope is bv's test, in detectWorkspaceOrphans, of whether an
// orphan commit in a repository several members share touches a member the
// --repo filter matched: when the matched store is the repository's root, a
// file outside every unmatched member's subtree; otherwise a file inside a
// matched member's subtree. With no subtree to go by, every commit does.
func touchesRepoScope(files []string, matchedRootStore bool, matched, unmatched []string) bool {
	normalise := func(f string) string { return strings.TrimPrefix(filepath.ToSlash(f), "./") }
	switch {
	case matchedRootStore:
		for _, f := range files {
			inSibling := false
			for _, sib := range unmatched {
				if strings.HasPrefix(normalise(f), sib) {
					inSibling = true
					break
				}
			}
			if !inSibling {
				return true
			}
		}
		return false
	case len(matched) > 0:
		for _, f := range files {
			for _, sub := range matched {
				if strings.HasPrefix(normalise(f), sub) {
					return true
				}
			}
		}
		return false
	}
	return true
}
