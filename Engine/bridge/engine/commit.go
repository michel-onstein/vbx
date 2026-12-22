package engine

// commit is --robot-commit, bv v0.30.0's handleRobotCommit: the beads one
// commit is correlated with, or, for a commit no bead accounts for, the
// beads it probably belongs to. Each linked bead carries bv's readiness
// fields and, where claims are proven, the commands that reject or ignore
// the link (reject_command, ignore_command) — never on an orphan's
// candidates, which can only be confirmed.
//
// The handler is bv's, over vbx's copy of bv's correlator (ADR-027): the
// revision is resolved, and ancestry decided, from the object store.

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/qjam/vbx/engine/correlation"
)

func (s *Session) commit(req []byte) ([]byte, error) {
	r, v, err := s.historyView(req)
	if err != nil {
		return nil, err
	}
	ref := strings.TrimSpace(r.Ref)
	if ref == "" || strings.HasPrefix(ref, "-") {
		return nil, fmt.Errorf("--robot-commit requires a commit SHA or git revision")
	}
	var cp *commitPlace
	if s.isWorkspace() {
		cp, err = s.workspaceCommitPlace(ref, v)
	} else {
		cp, err = s.repositoryCommitPlace(ref, v, r.Refresh)
	}
	if err != nil {
		return nil, err
	}
	gitRoot, storeDirs, extractor, hash := cp.gitRoot, cp.storeDirs, cp.extractor, cp.hash
	resolvedSHA := strings.ToLower(hash.String())

	since, err := r.since()
	if err != nil {
		return nil, err
	}
	opts := correlation.CorrelatorOptions{Limit: r.historyLimit(), Since: since, Revision: cp.asOfCommit}

	// Correlate over the whole unscoped bead set first, so a commit's orphan
	// status is never corrupted by a display scope or confidence filter.
	report, err := cp.report(opts)
	if err != nil {
		return nil, err
	}
	_, patterns := s.historyIDPatterns()

	var result *correlation.CommitBeadResult
	withIDPatterns(patterns, func() {
		lookup := correlation.NewReverseLookupWithRepo(report, gitRoot).WithStoreDirs(storeDirs...)
		result, err = lookup.LookupByCommit(resolvedSHA)
	})
	if err != nil {
		return nil, err
	}

	asOfCommit := cp.asOfCommit
	inAsOfAncestry := asOfCommit == "" || extractor.isAncestor(hash, asOfCommit)

	// A commit outside the bounded walk — past --history-limit, or on a
	// branch HEAD does not reach — is correlated directly, against the full
	// record of the tracker's own history.
	if result.IsOrphan && len(result.RelatedBeads) == 0 && !result.BeadsOnly && inAsOfAncestry &&
		(since == nil || result.Timestamp.IsZero() || !result.Timestamp.Before(*since)) {
		windowTruncated := opts.Limit > 0 && (report.Window == nil || report.Window.Commits >= opts.Limit)
		runFallback := false
		fallbackRev := asOfCommit
		if asOfCommit != "" {
			runFallback = windowTruncated
		} else if !extractor.isAncestor(hash, "HEAD") {
			runFallback, fallbackRev = true, resolvedSHA
		} else if windowTruncated {
			runFallback = true
		}
		if runFallback {
			single, singleErr := cp.report(correlation.CorrelatorOptions{
				Limit: 0, Revision: fallbackRev, Since: since, TargetCommitSHA: resolvedSHA,
			})
			if singleErr == nil && single != nil {
				var singleRes *correlation.CommitBeadResult
				var lkErr error
				withIDPatterns(patterns, func() {
					singleLookup := correlation.NewReverseLookupWithRepo(single, gitRoot).WithStoreDirs(storeDirs...)
					singleRes, lkErr = singleLookup.LookupByCommit(resolvedSHA)
				})
				if lkErr == nil && (len(singleRes.RelatedBeads) > 0 || singleRes.BeadsOnly || !singleRes.IsOrphan) {
					result = singleRes
				}
			}
		}
	}

	minConfidence := r.MinConfidence
	unfilteredCount := len(result.RelatedBeads)
	trueIsOrphan := unfilteredCount == 0 && result.IsOrphan && !result.BeadsOnly && inAsOfAncestry

	scopeIDs := v.scopeCandidates()
	filtered := make([]correlation.RelatedBead, 0, unfilteredCount)
	for _, rb := range result.RelatedBeads {
		if scopeIDs != nil && !scopeIDs[rb.BeadID] {
			continue
		}
		if minConfidence > 0 && rb.Confidence < minConfidence {
			continue
		}
		filtered = append(filtered, rb)
	}
	result.FilteredOutCount = unfilteredCount - len(filtered)
	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].Confidence != filtered[j].Confidence {
			return filtered[i].Confidence > filtered[j].Confidence
		}
		return filtered[i].BeadID < filtered[j].BeadID
	})
	maxResults := intOr(r.MaxResults, 0)
	if maxResults > 0 && len(filtered) > maxResults {
		filtered = filtered[:maxResults]
	}
	result.RelatedBeads = filtered
	result.IsOrphan = trueIsOrphan

	if result.IsOrphan {
		orphanReport := report
		if scopeIDs != nil {
			scoped := *report
			scoped.Histories = make(map[string]correlation.BeadHistory, len(report.Histories))
			for id, h := range report.Histories {
				if scopeIDs[id] {
					scoped.Histories[id] = h
				}
			}
			orphanReport = &scoped
		}
		var cand *correlation.OrphanCandidate
		var beadsOnly bool
		var candErr error
		withIDPatterns(patterns, func() {
			detector := correlation.NewOrphanDetectorAt(orphanReport, gitRoot, robotNow()).WithStoreDirs(storeDirs...)
			cand, beadsOnly, candErr = detector.AnalyzeCommit(resolvedSHA)
		})
		if beadsOnly {
			result.BeadsOnly = true
			result.IsOrphan = false
		} else if candErr == nil && cand != nil {
			if scopeIDs != nil {
				kept := make([]correlation.ProbableBead, 0, len(cand.ProbableBeads))
				for _, pb := range cand.ProbableBeads {
					if scopeIDs[pb.BeadID] {
						kept = append(kept, pb)
					}
				}
				cand.ProbableBeads = kept
				if len(kept) == 0 {
					cand = nil
				}
			}
			if cand != nil {
				if maxResults > 0 && len(cand.ProbableBeads) > maxResults {
					cand.ProbableBeads = cand.ProbableBeads[:maxResults]
				}
				s.annotateOrphanProbableBeads(cand.SHA, cand.ProbableBeads, v.asOf != nil)
				result.OrphanCandidate = cand
				result.OrphanCandidates = cand.ProbableBeads
			}
		}
	}

	// Readiness, authority-gated actions and the commands that reject or
	// ignore a link, on the beads the commit is linked to.
	if len(result.RelatedBeads) > 0 {
		annotate := s.readinessAnnotator(v, r.NotReadyLabels)
		prefix, prefixOK := s.correlationWorkspacePrefix()
		canEmit := v.asOf == nil && s.claimsProven() && prefixOK && resolvedSHA != "" && isSafeDepCLIArg(resolvedSHA)
		for i := range result.RelatedBeads {
			rb := &result.RelatedBeads[i]
			id := strings.TrimSpace(rb.BeadID)
			if claimable, notReady, actions, ok := annotate(id); ok {
				rb.Claimable, rb.NotReady, rb.Actions = claimable, notReady, actions
			}
			if canEmit && id != "" && isSafeDepCLIArg(id) {
				pair := shellQuoteWord(resolvedSHA + ":" + id)
				rb.RejectCommand = fmt.Sprintf("bv %s--robot-reject-correlation %s", prefix, pair)
				rb.IgnoreCommand = fmt.Sprintf("bv %s--robot-ignore-correlation %s", prefix, pair)
			}
		}
	}

	dataHash := v.envelopeDataHash()
	if dataHash == "" {
		dataHash = report.DataHash
	}
	return s.envelope(result, dataHash, v.scope, envelopeFull)
}

// commitPlace is where --robot-commit looks a commit up: the repository it
// resolved in and the directories of the beads stores tracked there (relative
// to it), the commit, the revision the history is walked from, and the report
// over the whole unscoped bead set.
type commitPlace struct {
	gitRoot    string
	storeDirs  []string
	extractor  *objectStoreExtractor
	hash       plumbing.Hash
	asOfCommit string
	report     func(correlation.CorrelatorOptions) (*correlation.HistoryReport, error)
}

// relStoreDir is a beads directory relative to the repository holding it, or
// "" when it is the root itself or outside it.
func relStoreDir(gitRoot, storeDir string) string {
	rel, err := filepath.Rel(filepath.Clean(gitRoot), filepath.Clean(storeDir))
	if err != nil || rel == "." || rel == "" || strings.HasPrefix(rel, "..") {
		return ""
	}
	return filepath.ToSlash(rel)
}

// repositoryCommitPlace is handleRobotCommit's single-repository branch: the
// repository holding the workspace's directory, and its beads store.
func (s *Session) repositoryCommitPlace(ref string, v robotView, refresh bool) (*commitPlace, error) {
	place, err := s.historyPlace()
	if err != nil {
		return nil, err
	}
	gitRoot := place.workDir
	if found, rootErr := correlation.FindGitRoot(place.workDir); rootErr == nil {
		gitRoot = found
	}
	var storeDirs []string
	storeDir := filepath.Clean(filepath.Dir(place.beadsPath))
	if !filepath.IsAbs(storeDir) {
		storeDir = filepath.Clean(filepath.Join(place.workDir, storeDir))
	}
	if rel := relStoreDir(gitRoot, storeDir); rel != "" {
		storeDirs = append(storeDirs, rel)
	}

	extractor, err := s.extractor()
	if err != nil {
		return nil, err
	}
	hash, err := extractor.resolveAsOf(ref)
	if err != nil {
		return nil, fmt.Errorf("Commit not found: %s", ref)
	}

	// bv's ctx.FullIssues, the analysis set, then the deleted beads by id
	// alone — a deleted bead's commits still name it, and its title is not
	// kept.
	baseIssues := s.wholeView().issues
	if v.asOf != nil {
		baseIssues = v.asOf.issues
	}
	baseIssues = withTombstoneIDs(baseIssues, s.deletedIDs(), nil)
	return &commitPlace{
		gitRoot: gitRoot, storeDirs: storeDirs, extractor: extractor, hash: hash,
		asOfCommit: v.asOfCommit(),
		report: func(opts correlation.CorrelatorOptions) (*correlation.HistoryReport, error) {
			report, _, err := s.historyReport(baseIssues, opts, refresh, false)
			return report, err
		},
	}, nil
}

// workspaceCommitPlace is handleRobotCommit's workspace branch (vbx-0o1z): the
// revision is resolved in every member's repository, and must name a commit in
// exactly one — HEAD, in two repositories, is ambiguous. The commit is then
// looked up over the members that repository holds alone, each walked from
// its own commit under --as-of, with every member's beads store tracked there
// and the deleted beads attributed to a member by their prefix. A --repo
// resolves the revision only in the members it matches, which is how it
// settles an ambiguous HEAD; the lookup still spans every member of the
// matched repository, and the scope narrows only what is reported.
func (s *Session) workspaceCommitPlace(ref string, v robotView) (*commitPlace, error) {
	members, full, dataHash := s.workspaceHistoryBase(v.asOf)
	sources, _ := workspaceHistorySources(members)
	if len(sources) == 0 {
		return nil, fmt.Errorf("no git repositories available in workspace")
	}
	type found struct {
		root      string
		extractor *objectStoreExtractor
		hash      plumbing.Hash
	}
	var matches []found
	seenRoots := map[string]bool{}
	seenSHAs := map[plumbing.Hash]bool{}
	for _, ws := range sources {
		if !ws.member.matchesRepoFilter(v.scope.repo) {
			continue
		}
		root := filepath.Clean(ws.repoRoot)
		if seenRoots[root] {
			continue
		}
		seenRoots[root] = true
		extractor, err := openObjectStore(filepath.Join(root, ".git"))
		if err != nil {
			continue
		}
		hash, err := extractor.resolveAsOf(ref)
		if err != nil || seenSHAs[hash] {
			continue
		}
		seenSHAs[hash] = true
		matches = append(matches, found{root: root, extractor: extractor, hash: hash})
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("Commit not found: %s", ref)
	case 1:
	default:
		return nil, fmt.Errorf("Ambiguous commit revision %q matches %d workspace repositories; pass --repo <prefix> or an unambiguous commit SHA", ref, len(matches))
	}
	match := matches[0]

	var matched []sourceLoad
	var storeDirs []string
	for _, ws := range sources {
		if filepath.Clean(ws.repoRoot) != match.root {
			continue
		}
		matched = append(matched, ws.member)
		if storeDir := ws.member.beadsDir(); storeDir != "" {
			if rel := relStoreDir(match.root, storeDir); rel != "" {
				storeDirs = append(storeDirs, rel)
			}
		}
	}
	asOfCommit := workspaceSourceRevision(v.asOf, matched[0], v.asOfCommit())
	matchedSources, prefixFiles := workspaceHistorySources(matched)

	s.mu.RLock()
	all := s.sourceLoads
	s.mu.RUnlock()
	baseIssues := withTombstoneIDs(full, s.deletedIDs(), func(id string) string {
		return inferSourceRepoForTombstone(id, all)
	})
	sc := workspaceHistoryScope{issues: baseIssues, full: baseIssues, dataHash: dataHash, asOf: v.asOf}
	return &commitPlace{
		gitRoot: match.root, storeDirs: storeDirs, extractor: match.extractor, hash: match.hash,
		asOfCommit: asOfCommit,
		report: func(opts correlation.CorrelatorOptions) (*correlation.HistoryReport, error) {
			return s.workspaceHistoryReport(matchedSources, prefixFiles, sc, opts, false)
		},
	}, nil
}

// inferSourceRepoForTombstone is bv's function of the same name: the member a
// deleted bead belongs to, by the longest prefix that begins its id, or the
// first member without a prefix when none does.
func inferSourceRepoForTombstone(id string, members []sourceLoad) string {
	best, bestLen := "", -1
	lower := strings.ToLower(strings.TrimSpace(id))
	for _, m := range members {
		if m.prefix != "" {
			prefix := strings.ToLower(m.prefix)
			if len(lower) > len(prefix) && strings.HasPrefix(lower, prefix) && len(prefix) > bestLen {
				best, bestLen = m.sourceRepo(), len(prefix)
			}
		} else if bestLen < 0 && m.sourceRepo() != "" {
			best, bestLen = m.sourceRepo(), 0
		}
	}
	return best
}

// isAncestor is `git merge-base --is-ancestor <commit> <rev>`: whether the
// commit is reachable from the revision. A revision that does not resolve,
// as a commit not in the repository, is no ancestor.
func (e *objectStoreExtractor) isAncestor(commit plumbing.Hash, rev string) bool {
	target, err := e.resolve(rev)
	if err != nil {
		return false
	}
	ancestor, err := e.repo.CommitObject(commit)
	if err != nil {
		return false
	}
	descendant, err := e.repo.CommitObject(target)
	if err != nil {
		return false
	}
	ok, err := ancestor.IsAncestor(descendant)
	return err == nil && ok
}

// deletedIDs are the ids of every tombstoned record, and of the deleted beads
// a workspace loader reported by id alone.
func (s *Session) deletedIDs() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := append([]string(nil), s.tombstoneIDs...)
	for _, record := range s.records {
		if record.Status.IsTombstone() {
			ids = append(ids, record.ID)
		}
	}
	return ids
}

// withTombstoneIDs is bv's merge of ctx.TombstoneIDs into the beads a commit
// is correlated against: each id not already there, as a bead titled
// "(tombstoned)", in the member sourceRepo names, when given.
func withTombstoneIDs(issues []model.Issue, ids []string, sourceRepo func(string) string) []model.Issue {
	if len(ids) == 0 {
		return issues
	}
	seen := make(map[string]bool, len(issues))
	for _, issue := range issues {
		seen[issue.ID] = true
	}
	merged := make([]model.Issue, len(issues), len(issues)+len(ids))
	copy(merged, issues)
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			tomb := model.Issue{ID: id, Title: "(tombstoned)", Status: model.StatusTombstone}
			if sourceRepo != nil {
				tomb.SourceRepo = sourceRepo(id)
			}
			merged = append(merged, tomb)
		}
	}
	return merged
}
