package engine

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/loader"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	"github.com/qjam/vbx/engine/correlation"
	"github.com/qjam/vbx/engine/objgit"
)

// The time-travel history: bv v0.30.0's generateHistoryForExportContext
// (cmd/bv/main.go), which --export-pages writes as data/history.json and
// --agent-brief as history.json, and whose file hotspots and orphan count
// --agent-brief's brief.md reports. It is the correlation report over the
// exported beads, reshaped: the commits that changed a bead's record in
// git's topological order, each bead's correlated commits and related work,
// the file hotspots, the impact clusters and the suspicious orphan commits.
//
// Every git read goes through the correlator and objgit (ADR-027) — the
// timeline's order too, which bv takes from `git log --topo-order`.
//
// A multi-repository workspace's is built from each member's report, walked
// in the member's own repository and merged (site_history_workspace.go,
// vbx-ym8e).

// timeTravelCommitLimit is bv's: how many commits the history walks.
const timeTravelCommitLimit = 500

// TimeTravelCatalogCommit is bv's type of the same name: a commit's metadata,
// once per SHA.
type TimeTravelCatalogCommit struct {
	ShortSHA  string `json:"short_sha,omitempty"`
	Message   string `json:"message,omitempty"`
	Author    string `json:"author,omitempty"`
	Timestamp string `json:"timestamp,omitempty"`
}

// TimeTravelBeadCommit is bv's type of the same name: one of a bead's
// commits, with the catalog's metadata left out unless it differs.
type TimeTravelBeadCommit struct {
	SHA        string  `json:"sha"`
	ShortSHA   string  `json:"short_sha,omitempty"`
	Message    string  `json:"message,omitempty"`
	Author     string  `json:"author,omitempty"`
	Timestamp  string  `json:"timestamp,omitempty"`
	Method     string  `json:"method,omitempty"`
	Confidence float64 `json:"confidence,omitempty"`
}

// TimeTravelCatalogBead is bv's type of the same name.
type TimeTravelCatalogBead struct {
	Title  string `json:"title,omitempty"`
	Status string `json:"status,omitempty"`
}

// TimeTravelRelatedBead is bv's type of the same name.
type TimeTravelRelatedBead struct {
	BeadID        string   `json:"bead_id"`
	Title         string   `json:"title,omitempty"`
	Status        string   `json:"status,omitempty"`
	RelationType  string   `json:"relation_type"`
	Relevance     int      `json:"relevance"`
	SharedFiles   []string `json:"shared_files,omitempty"`
	SharedCommits int      `json:"shared_commits,omitempty"`
}

// TimeTravelFileHotspot is bv's type of the same name.
type TimeTravelFileHotspot struct {
	Path        string   `json:"path"`
	TotalBeads  int      `json:"total_beads"`
	OpenBeads   int      `json:"open_beads"`
	ClosedBeads int      `json:"closed_beads"`
	OpenBeadIDs []string `json:"open_bead_ids,omitempty"`
	CoChanged   []string `json:"co_changed,omitempty"`
}

// TimeTravelCluster is bv's type of the same name.
type TimeTravelCluster struct {
	ClusterID     int      `json:"cluster_id"`
	Label         string   `json:"label"`
	CentralBead   string   `json:"central_bead,omitempty"`
	BeadIDs       []string `json:"bead_ids"`
	InternalEdges int      `json:"internal_edges"`
	Connectivity  float64  `json:"connectivity"`
	SharedFiles   []string `json:"shared_files,omitempty"`
}

// TimeTravelOrphan is bv's type of the same name.
type TimeTravelOrphan struct {
	SHA                string `json:"sha"`
	ShortSHA           string `json:"short_sha"`
	Message            string `json:"message"`
	Author             string `json:"author,omitempty"`
	Timestamp          string `json:"timestamp,omitempty"`
	SuspicionScore     int    `json:"suspicion_score"`
	ProbableBeadID     string `json:"probable_bead_id,omitempty"`
	ProbableBeadTitle  string `json:"probable_bead_title,omitempty"`
	ProbableConfidence int    `json:"probable_confidence,omitempty"`
	ConfirmCommand     string `json:"confirm_command,omitempty"`
}

// TimeTravelCycleTime is bv's type of the same name, in hours.
type TimeTravelCycleTime struct {
	CreateToClaimHours *float64 `json:"create_to_claim_hours,omitempty"`
	ClaimToCloseHours  *float64 `json:"claim_to_close_hours,omitempty"`
	TotalHours         *float64 `json:"total_hours,omitempty"`
	BlockedHours       *float64 `json:"blocked_hours,omitempty"`
	BlockedTransitions int      `json:"blocked_transitions,omitempty"`
}

// TimeTravelMilestones is bv's type of the same name: YYYY-MM-DD, UTC.
type TimeTravelMilestones struct {
	Created  string `json:"created,omitempty"`
	Claimed  string `json:"claimed,omitempty"`
	Closed   string `json:"closed,omitempty"`
	Reopened string `json:"reopened,omitempty"`
}

// TimeTravelBeadHistory is bv's type of the same name.
type TimeTravelBeadHistory struct {
	Commits    []TimeTravelBeadCommit  `json:"commits,omitempty"`
	Related    []TimeTravelRelatedBead `json:"related,omitempty"`
	CycleTime  *TimeTravelCycleTime    `json:"cycle_time,omitempty"`
	Milestones *TimeTravelMilestones   `json:"milestones,omitempty"`
}

// TimeTravelCommit is bv's type of the same name: one commit of the
// timeline and the beads it added, closed and removed.
type TimeTravelCommit struct {
	SHA          string   `json:"sha"`
	Date         string   `json:"date"`
	Message      string   `json:"message,omitempty"`
	BeadsAdded   []string `json:"beads_added,omitempty"`
	BeadsClosed  []string `json:"beads_closed,omitempty"`
	BeadsRemoved []string `json:"beads_removed,omitempty"`
}

// timeTravelSprint is model.Sprint as bv writes it into history.json. bv
// encodes the file with goccy/go-json, which ignores the `omitzero` on
// Sprint's dates, so an unset date is written as Go's zero time rather than
// left out as encoding/json would leave it.
type timeTravelSprint struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	StartDate      time.Time `json:"start_date"`
	EndDate        time.Time `json:"end_date"`
	BeadIDs        []string  `json:"bead_ids,omitempty"`
	VelocityTarget float64   `json:"velocity_target,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// TimeTravelHistory is bv's type of the same name: history.json.
type TimeTravelHistory struct {
	GeneratedAt   string                             `json:"generated_at"`
	Commits       []TimeTravelCommit                 `json:"commits"`
	InitialBeads  []string                           `json:"initial_beads,omitempty"`
	Sprints       []timeTravelSprint                 `json:"sprints,omitempty"`
	CommitCatalog map[string]TimeTravelCatalogCommit `json:"commit_catalog,omitempty"`
	BeadCatalog   map[string]TimeTravelCatalogBead   `json:"bead_catalog,omitempty"`
	Histories     map[string]*TimeTravelBeadHistory  `json:"histories,omitempty"`
	FileHotspots  []TimeTravelFileHotspot            `json:"file_hotspots,omitempty"`
	Clusters      []TimeTravelCluster                `json:"clusters,omitempty"`
	Orphans       []TimeTravelOrphan                 `json:"orphans,omitempty"`
	OrphanRatio   float64                            `json:"orphan_ratio,omitempty"`
}

// timeTravelHistory is bv's generateHistoryForExportContext for an unscoped
// export of a single repository: issues are the beads the export carries
// (bv's ctx.Issues) and fullIssues the whole analysis set (ctx.FullIssues).
// candidates are the scope's (ctx.CandidateIDs, nil when nothing scopes the
// export), which over a workspace keep the orphan detector out of a member
// holding none of them. repo is the export's --repo, which over a workspace
// walks, orders and loads sprints from only the members it matches. An error
// is bv's "failed to generate history" — the file is not written.
func (s *Session) timeTravelHistory(issues, fullIssues []model.Issue, candidates map[string]bool, repo string) (*TimeTravelHistory, error) {
	commitLimit := timeTravelCommitLimit
	opts := correlation.CorrelatorOptions{Limit: commitLimit}
	s.mu.RLock()
	kind, members := s.kind, s.sourceLoads
	s.mu.RUnlock()

	// The report, the repositories whose `git log --topo-order` orders the
	// timeline, the sprints, and the orphan report, from one repository or
	// from each member of a workspace.
	var (
		report    *correlation.HistoryReport
		repoRoots []string
		sprints   func() ([]model.Sprint, error)
		orphans   func(enforceScope bool, exported map[string]bool, now time.Time) *correlation.OrphanReport
	)
	if kind == "workspace" {
		sources, prefixFiles := workspaceHistorySources(members)
		var err error
		sc := workspaceHistoryScope{issues: issues, full: fullIssues, candidates: candidates, repo: repo}
		if report, err = s.workspaceHistoryReport(sources, prefixFiles, sc, opts, false); err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		for _, ws := range sources {
			if !ws.member.matchesRepoFilter(repo) {
				continue
			}
			if root := filepath.Clean(ws.repoRoot); root != "" && !seen[root] {
				seen[root] = true
				repoRoots = append(repoRoots, root)
			}
		}
		if len(repoRoots) == 0 {
			return nil, fmt.Errorf("no git repositories available in workspace")
		}
		sprints = func() ([]model.Sprint, error) { return s.workspaceSprints(members, fullIssues, s.projectDir(), repo) }
		orphans = func(_ bool, _ map[string]bool, now time.Time) *correlation.OrphanReport {
			rep, err := s.workspaceOrphanReport(sources, prefixFiles, sc, commitLimit, now)
			if err != nil {
				return nil
			}
			return rep
		}
	} else {
		place, err := s.historyPlace()
		if err != nil {
			return nil, err
		}
		if err := correlation.ValidateRepositoryWithBeadsDir(place.workDir, place.beadsDir); err != nil {
			return nil, err
		}
		if report, _, err = s.historyReport(issues, opts, false, false); err != nil {
			return nil, err
		}
		repoRoots = []string{place.workDir}
		sprints = func() ([]model.Sprint, error) { return loader.LoadSprints(place.workDir) }
		orphans = func(enforceScope bool, exported map[string]bool, now time.Time) *correlation.OrphanReport {
			return s.timeTravelOrphanReport(place, report, issues, fullIssues, opts, enforceScope, exported, now)
		}
	}

	// Timeline visibility follows observed issue records, not inferred code
	// correlations or today's status.
	commitMap := make(map[string]*TimeTravelCommit)
	for beadID, history := range report.Histories {
		for _, event := range history.Events {
			if event.CommitSHA == "" || event.Timestamp.IsZero() {
				continue
			}
			ttCommit, exists := commitMap[event.CommitSHA]
			if !exists {
				ttCommit = &TimeTravelCommit{
					SHA:     event.CommitSHA,
					Date:    event.Timestamp.Format(time.RFC3339),
					Message: event.CommitMsg,
				}
				commitMap[event.CommitSHA] = ttCommit
			}
			switch event.EventType {
			case correlation.EventCreated, correlation.EventReopened:
				ttCommit.BeadsAdded = append(ttCommit.BeadsAdded, beadID)
				if event.After != nil && (strings.EqualFold(strings.TrimSpace(event.After.Status), "closed") ||
					strings.EqualFold(strings.TrimSpace(event.After.Status), "tombstone")) {
					ttCommit.BeadsClosed = append(ttCommit.BeadsClosed, beadID)
				}
			case correlation.EventClosed:
				ttCommit.BeadsClosed = append(ttCommit.BeadsClosed, beadID)
			case correlation.EventDeleted:
				ttCommit.BeadsRemoved = append(ttCommit.BeadsRemoved, beadID)
			}
		}
	}
	var commits []TimeTravelCommit
	for _, commit := range commitMap {
		if len(commit.BeadsAdded) > 0 {
			sort.Strings(commit.BeadsAdded)
			commit.BeadsAdded = slices.Compact(commit.BeadsAdded)
		}
		if len(commit.BeadsClosed) > 0 {
			sort.Strings(commit.BeadsClosed)
			commit.BeadsClosed = slices.Compact(commit.BeadsClosed)
		}
		if len(commit.BeadsRemoved) > 0 {
			sort.Strings(commit.BeadsRemoved)
			commit.BeadsRemoved = slices.Compact(commit.BeadsRemoved)
		}
		commits = append(commits, *commit)
	}

	// The timeline's order is git's topological order, oldest first: a
	// commit's rank is minus its place in `git log --topo-order` of its
	// repository. Commits of two repositories go by date, then SHA. A
	// workspace member whose log cannot be read is passed over, as bv does.
	type commitRank struct{ repo, rank int }
	order := make(map[string]commitRank)
	for repo, root := range repoRoots {
		var out strings.Builder
		if err := objgit.Run(context.Background(), root,
			[]string{"log", "--format=%H", "--topo-order", "HEAD"}, nil, &out); err != nil {
			if len(repoRoots) == 1 {
				return nil, fmt.Errorf("ordering timeline commits: %w", err)
			}
			continue
		}
		for i, sha := range strings.Fields(out.String()) {
			if _, exists := order[sha]; !exists {
				order[sha] = commitRank{repo: repo, rank: -i}
			}
		}
	}
	for _, commit := range commits {
		if _, ok := order[commit.SHA]; !ok {
			return nil, fmt.Errorf("timeline commit %s missing from source history", commit.SHA)
		}
	}
	sort.Slice(commits, func(i, j int) bool {
		ri, rj := order[commits[i].SHA], order[commits[j].SHA]
		if ri.repo == rj.repo {
			return ri.rank < rj.rank
		}
		if commits[i].Date != commits[j].Date {
			return commits[i].Date < commits[j].Date
		}
		return commits[i].SHA < commits[j].SHA
	})

	var initialBeads []string
	for beadID, history := range report.Histories {
		var first *correlation.BeadEvent
		for i := range history.Events {
			event := &history.Events[i]
			if _, ok := commitMap[event.CommitSHA]; !ok {
				continue
			}
			if first == nil || order[event.CommitSHA].rank < order[first.CommitSHA].rank {
				first = event
			}
		}
		if first == nil || !first.TransitionObserved || first.Before == nil {
			continue
		}
		status := strings.ToLower(strings.TrimSpace(first.Before.Status))
		if status != "" && status != "closed" && status != "tombstone" {
			initialBeads = append(initialBeads, beadID)
		}
	}
	sort.Strings(initialBeads)

	loaded, err := sprints()
	if err != nil && len(repoRoots) <= 1 {
		return nil, fmt.Errorf("loading timeline sprints: %w", err)
	}
	sort.Slice(loaded, func(i, j int) bool {
		if !loaded[i].StartDate.Equal(loaded[j].StartDate) {
			return loaded[i].StartDate.Before(loaded[j].StartDate)
		}
		return loaded[i].ID < loaded[j].ID
	})
	var timelineSprints []timeTravelSprint
	for _, sp := range loaded {
		timelineSprints = append(timelineSprints, timeTravelSprint(sp))
	}

	// An export enforces its scope whenever it carries a bead, carries fewer
	// than the whole set (--pages-include-closed=false), or names a --repo.
	exportedIDSet := make(map[string]bool, len(issues))
	for _, iss := range issues {
		exportedIDSet[iss.ID] = true
	}
	enforceScope := len(exportedIDSet) > 0 || len(fullIssues) > len(issues) || strings.TrimSpace(repo) != ""

	scopedHistories := make(map[string]correlation.BeadHistory, len(report.Histories))
	for beadID, history := range report.Histories {
		if enforceScope && !exportedIDSet[beadID] {
			continue
		}
		scopedHistories[beadID] = history
	}
	scopedReport := &correlation.HistoryReport{Histories: scopedHistories, CommitIndex: report.CommitIndex}
	fileLookup := correlation.NewFileLookup(scopedReport)
	fileHotspots := timeTravelHotspots(fileLookup, enforceScope, exportedIDSet)

	relNow := robotNow()
	exportClusters := timeTravelClusters(scopedReport, issues, enforceScope, exportedIDSet, relNow)

	orphanList, orphanRatio := s.timeTravelOrphans(orphans(enforceScope, exportedIDSet, relNow), enforceScope, exportedIDSet)

	commitCatalog, beadCatalog, beadHistories := timeTravelBeadHistories(
		scopedReport, fileLookup, exportedIDSet, relNow)

	return &TimeTravelHistory{
		GeneratedAt:   robotNow().Format(time.RFC3339),
		Commits:       commits,
		InitialBeads:  initialBeads,
		Sprints:       timelineSprints,
		CommitCatalog: commitCatalog,
		BeadCatalog:   beadCatalog,
		Histories:     beadHistories,
		FileHotspots:  fileHotspots,
		Clusters:      exportClusters,
		Orphans:       orphanList,
		OrphanRatio:   orphanRatio,
	}, nil
}

// timeTravelHotspots is the files at least two exported beads touched, by
// open beads, then all beads, then path: fifteen at most.
func timeTravelHotspots(fileLookup *correlation.FileLookup, enforceScope bool, exported map[string]bool) []TimeTravelFileHotspot {
	rawHotspots := fileLookup.GetHotspots(0)
	sort.Slice(rawHotspots, func(i, j int) bool {
		if rawHotspots[i].OpenBeads != rawHotspots[j].OpenBeads {
			return rawHotspots[i].OpenBeads > rawHotspots[j].OpenBeads
		}
		if rawHotspots[i].TotalBeads != rawHotspots[j].TotalBeads {
			return rawHotspots[i].TotalBeads > rawHotspots[j].TotalBeads
		}
		return rawHotspots[i].FilePath < rawHotspots[j].FilePath
	})
	var fileHotspots []TimeTravelFileHotspot
	for _, hs := range rawHotspots {
		if hs.TotalBeads < 2 {
			continue
		}
		var openIDs []string
		if lookup := fileLookup.LookupByFile(hs.FilePath); lookup != nil {
			for _, ref := range lookup.OpenBeads {
				if enforceScope && !exported[ref.BeadID] {
					continue
				}
				openIDs = append(openIDs, ref.BeadID)
			}
			sort.Strings(openIDs)
			if len(openIDs) > 6 {
				openIDs = openIDs[:6]
			}
		}
		var coChanged []string
		if co := fileLookup.GetRelatedFiles(hs.FilePath, 0.3, 3); co != nil {
			for _, rf := range co.RelatedFiles {
				if strings.TrimSpace(rf.FilePath) != "" {
					coChanged = append(coChanged, rf.FilePath)
				}
			}
		}
		fileHotspots = append(fileHotspots, TimeTravelFileHotspot{
			Path:        hs.FilePath,
			TotalBeads:  hs.TotalBeads,
			OpenBeads:   hs.OpenBeads,
			ClosedBeads: hs.ClosedBeads,
			OpenBeadIDs: openIDs,
			CoChanged:   coChanged,
		})
		if len(fileHotspots) >= 15 {
			break
		}
	}
	return fileHotspots
}

// timeTravelClusters is the impact network's clusters of at least two
// exported beads, largest first: eight at most.
func timeTravelClusters(
	scopedReport *correlation.HistoryReport, issues []model.Issue, enforceScope bool, exported map[string]bool, now time.Time,
) []TimeTravelCluster {
	if len(scopedReport.Histories) < 2 {
		return nil
	}
	net := correlation.NewNetworkBuilderWithIssues(scopedReport, issues).BuildAt(now)
	if net == nil || len(net.Clusters) == 0 {
		return nil
	}
	var clusters []TimeTravelCluster
	for _, cl := range net.Clusters {
		var scopedIDs []string
		for _, bid := range cl.BeadIDs {
			if !enforceScope || exported[bid] {
				scopedIDs = append(scopedIDs, bid)
			}
		}
		if len(scopedIDs) < 2 {
			continue
		}
		sort.Strings(scopedIDs)
		central := cl.CentralBead
		if enforceScope && !exported[central] {
			central = scopedIDs[0]
		}
		sharedFiles := append([]string(nil), cl.SharedFiles...)
		sort.Strings(sharedFiles)
		if len(sharedFiles) > 5 {
			sharedFiles = sharedFiles[:5]
		}
		clusters = append(clusters, TimeTravelCluster{
			ClusterID:     cl.ClusterID,
			Label:         cl.Label,
			CentralBead:   central,
			BeadIDs:       scopedIDs,
			InternalEdges: cl.InternalEdges,
			Connectivity:  cl.InternalConnectivity,
			SharedFiles:   sharedFiles,
		})
	}
	sort.Slice(clusters, func(i, j int) bool {
		if len(clusters[i].BeadIDs) != len(clusters[j].BeadIDs) {
			return len(clusters[i].BeadIDs) > len(clusters[j].BeadIDs)
		}
		if clusters[i].InternalEdges != clusters[j].InternalEdges {
			return clusters[i].InternalEdges > clusters[j].InternalEdges
		}
		return clusters[i].CentralBead < clusters[j].CentralBead
	})
	if len(clusters) > 8 {
		clusters = clusters[:8]
	}
	return clusters
}

// timeTravelOrphanReport is a single repository's orphan report. The
// detector reads the whole set's report where the export carries fewer
// beads, and keeps to the exported beads' probable links. Nil when the
// detector failed.
func (s *Session) timeTravelOrphanReport(
	place historyPlace, report *correlation.HistoryReport, issues, fullIssues []model.Issue,
	opts correlation.CorrelatorOptions, enforceScope bool, exported map[string]bool, now time.Time,
) *correlation.OrphanReport {
	gitRoot := place.workDir
	if found, err := correlation.FindGitRoot(gitRoot); err == nil && found != "" {
		gitRoot = found
	}
	canon := func(p string) string {
		p = strings.TrimSpace(p)
		if p == "" {
			return ""
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		if eval, err := filepath.EvalSymlinks(p); err == nil && eval != "" {
			p = eval
		}
		return filepath.Clean(p)
	}
	var storeDirs []string
	storeDir := filepath.Clean(filepath.Dir(place.beadsPath))
	if !filepath.IsAbs(storeDir) {
		storeDir = filepath.Clean(filepath.Join(place.workDir, storeDir))
	}
	if rel, err := filepath.Rel(canon(gitRoot), canon(storeDir)); err == nil && rel != "." && rel != "" && !strings.HasPrefix(rel, "..") {
		storeDirs = append(storeDirs, filepath.ToSlash(rel))
	}

	base := report
	if len(fullIssues) > len(issues) {
		if full, _, err := s.historyReport(fullIssues, opts, false, false); err == nil && full != nil {
			base = full
		}
	}
	var orphanReport *correlation.OrphanReport
	if enforceScope && len(exported) == 0 {
		orphanReport = &correlation.OrphanReport{GeneratedAt: now}
	} else {
		_, patterns := s.historyIDPatterns()
		withIDPatterns(patterns, func() {
			detector := correlation.NewOrphanDetectorAt(base, gitRoot, now).WithStoreDirs(storeDirs...)
			if enforceScope {
				detector.WithScopeFilter(exported)
			}
			if rep, err := detector.DetectOrphans(correlation.ExtractOptions{Limit: opts.Limit}); err == nil {
				orphanReport = rep
			}
		})
	}
	return orphanReport
}

// timeTravelOrphans is the suspicious unlinked commits of an orphan report —
// scored at least 30, most suspicious first, ten at most — and its orphan
// ratio, each naming its first exported probable bead.
func (s *Session) timeTravelOrphans(orphanReport *correlation.OrphanReport, enforceScope bool, exported map[string]bool) ([]TimeTravelOrphan, float64) {
	if orphanReport == nil {
		return nil, 0
	}

	candidates := make([]correlation.OrphanCandidate, 0, len(orphanReport.Candidates))
	for _, cand := range orphanReport.Candidates {
		if cand.SuspicionScore >= 30 {
			candidates = append(candidates, cand)
		}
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
	prefix, prefixOK := s.correlationWorkspacePrefix()
	canConfirm := s.claimsProven() && prefixOK
	var orphans []TimeTravelOrphan
	for _, cand := range candidates {
		item := TimeTravelOrphan{
			SHA:            cand.SHA,
			ShortSHA:       cand.ShortSHA,
			Message:        cand.Message,
			Author:         cand.Author,
			SuspicionScore: cand.SuspicionScore,
		}
		if item.ShortSHA == "" && len(item.SHA) >= 7 {
			item.ShortSHA = item.SHA[:7]
		}
		if !cand.Timestamp.IsZero() {
			item.Timestamp = cand.Timestamp.UTC().Format(time.RFC3339)
		}
		for _, pb := range cand.ProbableBeads {
			if enforceScope && !exported[pb.BeadID] {
				continue
			}
			item.ProbableBeadID = pb.BeadID
			item.ProbableBeadTitle = pb.BeadTitle
			item.ProbableConfidence = pb.Confidence
			if canConfirm && isSafeDepCLIArg(item.SHA) && isSafeDepCLIArg(pb.BeadID) {
				item.ConfirmCommand = fmt.Sprintf("bv %s--robot-confirm-correlation %s",
					prefix, shellQuoteWord(item.SHA+":"+pb.BeadID))
			}
			break
		}
		orphans = append(orphans, item)
		if len(orphans) >= 10 {
			break
		}
	}
	return orphans, orphanReport.Stats.OrphanRatio
}

// timeTravelBeadHistories is each exported bead's record — its twenty most
// recent commits, five related beads, cycle time and milestones — compacted
// against catalogs that hold each commit's and each related bead's metadata
// once. A bead with nothing to say beyond its creation has no record.
func timeTravelBeadHistories(
	scopedReport *correlation.HistoryReport, fileLookup *correlation.FileLookup, exported map[string]bool, now time.Time,
) (map[string]TimeTravelCatalogCommit, map[string]TimeTravelCatalogBead, map[string]*TimeTravelBeadHistory) {
	scopedHistories := scopedReport.Histories
	relOpts := correlation.RelatedWorkOptions{
		MinRelevance:  20,
		MaxResults:    5,
		IncludeClosed: true,
		FileLookup:    fileLookup,
	}
	beadHistories := make(map[string]*TimeTravelBeadHistory)
	commitCatalog := make(map[string]TimeTravelCatalogCommit)
	beadCatalog := make(map[string]TimeTravelCatalogBead)
	rawCommitsByBead := make(map[string][]TimeTravelBeadCommit, len(scopedHistories))
	rawRelatedByBead := make(map[string][]TimeTravelRelatedBead, len(scopedHistories))
	scopedBeadIDs := make([]string, 0, len(scopedHistories))
	for beadID := range scopedHistories {
		scopedBeadIDs = append(scopedBeadIDs, beadID)
	}
	sort.Strings(scopedBeadIDs)

	// Pass 1: each bead's commits and related beads, in bead order, seeding
	// the catalogs with the first non-empty metadata seen.
	for _, beadID := range scopedBeadIDs {
		history := scopedHistories[beadID]
		if list := timeTravelBeadCommits(history); len(list) > 0 {
			for _, item := range list {
				cat := commitCatalog[item.SHA]
				if cat.ShortSHA == "" && item.ShortSHA != "" {
					cat.ShortSHA = item.ShortSHA
				}
				if cat.Message == "" && item.Message != "" {
					cat.Message = item.Message
				}
				if cat.Author == "" && item.Author != "" {
					cat.Author = item.Author
				}
				if cat.Timestamp == "" && item.Timestamp != "" {
					cat.Timestamp = item.Timestamp
				}
				commitCatalog[item.SHA] = cat
			}
			rawCommitsByBead[beadID] = list
		}
		if len(history.Commits) == 0 {
			continue
		}
		relRes := scopedReport.FindRelatedWorkAt(beadID, relOpts, now)
		if relRes == nil {
			continue
		}
		related := timeTravelRelated(beadID, relRes, exported)
		for _, item := range related {
			cat := beadCatalog[item.BeadID]
			if cat.Title == "" && item.Title != "" {
				cat.Title = item.Title
			}
			if cat.Status == "" && item.Status != "" {
				cat.Status = item.Status
			}
			beadCatalog[item.BeadID] = cat
		}
		rawRelatedByBead[beadID] = related
	}

	// Pass 2: compact each record against the finished catalogs, keeping any
	// entry that differs from its catalog's.
	for _, beadID := range scopedBeadIDs {
		var compactCommits []TimeTravelBeadCommit
		if raw := rawCommitsByBead[beadID]; len(raw) > 0 {
			compactCommits = make([]TimeTravelBeadCommit, 0, len(raw))
			for _, item := range raw {
				entry := TimeTravelBeadCommit{SHA: item.SHA, Method: item.Method, Confidence: item.Confidence}
				cat := commitCatalog[item.SHA]
				if item.ShortSHA != "" && item.ShortSHA != cat.ShortSHA {
					entry.ShortSHA = item.ShortSHA
				}
				if item.Message != "" && item.Message != cat.Message {
					entry.Message = item.Message
				}
				if item.Author != "" && item.Author != cat.Author {
					entry.Author = item.Author
				}
				if item.Timestamp != "" && item.Timestamp != cat.Timestamp {
					entry.Timestamp = item.Timestamp
				}
				compactCommits = append(compactCommits, entry)
			}
		}
		var compactRelated []TimeTravelRelatedBead
		if raw := rawRelatedByBead[beadID]; len(raw) > 0 {
			compactRelated = make([]TimeTravelRelatedBead, 0, len(raw))
			for _, item := range raw {
				entry := TimeTravelRelatedBead{
					BeadID:        item.BeadID,
					RelationType:  item.RelationType,
					Relevance:     item.Relevance,
					SharedFiles:   item.SharedFiles,
					SharedCommits: item.SharedCommits,
				}
				cat := beadCatalog[item.BeadID]
				if item.Title != "" && item.Title != cat.Title {
					entry.Title = item.Title
				}
				if item.Status != "" && item.Status != cat.Status {
					entry.Status = item.Status
				}
				compactRelated = append(compactRelated, entry)
			}
		}
		history := scopedHistories[beadID]
		cycleTime := timeTravelCycleTime(history, now)
		milestones := timeTravelMilestones(history)
		hasPostCreateMilestone := milestones != nil &&
			(milestones.Claimed != "" || milestones.Closed != "" || milestones.Reopened != "")
		if len(compactCommits) > 0 || len(compactRelated) > 0 || cycleTime != nil || hasPostCreateMilestone {
			beadHistories[beadID] = &TimeTravelBeadHistory{
				Commits:    compactCommits,
				Related:    compactRelated,
				CycleTime:  cycleTime,
				Milestones: milestones,
			}
		}
	}
	if len(commitCatalog) == 0 {
		commitCatalog = nil
	}
	if len(beadCatalog) == 0 {
		beadCatalog = nil
	}
	return commitCatalog, beadCatalog, beadHistories
}

// timeTravelBeadCommits is a bead's correlated commits and then its
// lifecycle commits, each SHA once, newest first: twenty at most.
func timeTravelBeadCommits(history correlation.BeadHistory) []TimeTravelBeadCommit {
	seenSHA := make(map[string]bool)
	var list []TimeTravelBeadCommit
	for _, c := range history.Commits {
		if c.SHA == "" || seenSHA[c.SHA] {
			continue
		}
		seenSHA[c.SHA] = true
		short := c.ShortSHA
		if short == "" {
			short = c.SHA
			if len(c.SHA) >= 7 {
				short = c.SHA[:7]
			}
		}
		ts := ""
		if !c.Timestamp.IsZero() {
			ts = c.Timestamp.UTC().Format(time.RFC3339)
		}
		list = append(list, TimeTravelBeadCommit{
			SHA: c.SHA, ShortSHA: short, Message: c.Message, Author: c.Author, Timestamp: ts,
			Method: string(c.Method), Confidence: c.Confidence,
		})
	}
	for _, ev := range history.Events {
		if ev.CommitSHA == "" || seenSHA[ev.CommitSHA] {
			continue
		}
		seenSHA[ev.CommitSHA] = true
		short := ev.CommitSHA
		if len(short) > 7 {
			short = short[:7]
		}
		ts := ""
		if !ev.Timestamp.IsZero() {
			ts = ev.Timestamp.UTC().Format(time.RFC3339)
		}
		list = append(list, TimeTravelBeadCommit{
			SHA: ev.CommitSHA, ShortSHA: short, Message: ev.CommitMsg, Author: ev.Author, Timestamp: ts,
			Method: "lifecycle:" + string(ev.EventType), Confidence: 1.0,
		})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Timestamp != list[j].Timestamp {
			return list[i].Timestamp > list[j].Timestamp
		}
		return list[i].SHA < list[j].SHA
	})
	if len(list) > 20 {
		list = list[:20]
	}
	return list
}

// timeTravelRelated is a bead's exported related work by commit and file
// overlap, each bead once at its highest relevance: five at most.
func timeTravelRelated(beadID string, relRes *correlation.RelatedWorkResult, exported map[string]bool) []TimeTravelRelatedBead {
	byID := make(map[string]TimeTravelRelatedBead)
	add := func(items []correlation.RelatedWorkBead) {
		for _, rb := range items {
			if rb.BeadID == "" || rb.BeadID == beadID {
				continue
			}
			if len(exported) > 0 && !exported[rb.BeadID] {
				continue
			}
			files := rb.SharedFiles
			if len(files) > 3 {
				files = files[:3]
			}
			cand := TimeTravelRelatedBead{
				BeadID:        rb.BeadID,
				Title:         rb.Title,
				Status:        rb.Status,
				RelationType:  string(rb.RelationType),
				Relevance:     rb.Relevance,
				SharedFiles:   files,
				SharedCommits: len(rb.SharedCommits),
			}
			if existing, ok := byID[rb.BeadID]; !ok || cand.Relevance > existing.Relevance {
				if ok && len(cand.SharedFiles) == 0 && len(existing.SharedFiles) > 0 {
					cand.SharedFiles = existing.SharedFiles
				}
				if ok && cand.SharedCommits == 0 && existing.SharedCommits > 0 {
					cand.SharedCommits = existing.SharedCommits
				}
				byID[rb.BeadID] = cand
			}
		}
	}
	add(relRes.CommitOverlap)
	add(relRes.FileOverlap)
	var related []TimeTravelRelatedBead
	for _, item := range byID {
		related = append(related, item)
	}
	sort.Slice(related, func(i, j int) bool {
		if related[i].Relevance != related[j].Relevance {
			return related[i].Relevance > related[j].Relevance
		}
		return related[i].BeadID < related[j].BeadID
	})
	if len(related) > 5 {
		related = related[:5]
	}
	return related
}

// timeTravelCycleTime is a bead's lead and cycle times in hours, rounded to
// the hundredth, and its time blocked; nil when it has none.
func timeTravelCycleTime(history correlation.BeadHistory, now time.Time) *TimeTravelCycleTime {
	var ct TimeTravelCycleTime
	hasCT := false
	hours := func(d *time.Duration) *float64 {
		h := math.Round(d.Hours()*100) / 100
		return &h
	}
	if c := history.CycleTime; c != nil {
		if c.CreateToClaim != nil && *c.CreateToClaim >= 0 {
			ct.CreateToClaimHours, hasCT = hours(c.CreateToClaim), true
		}
		if c.ClaimToClose != nil && *c.ClaimToClose >= 0 {
			ct.ClaimToCloseHours, hasCT = hours(c.ClaimToClose), true
		}
		if c.CreateToClose != nil && *c.CreateToClose >= 0 {
			ct.TotalHours, hasCT = hours(c.CreateToClose), true
		}
	}
	if bh, bt := blockedCycleTime(history.Events, history.Status, now); bt > 0 || bh != nil {
		ct.BlockedHours, ct.BlockedTransitions, hasCT = bh, bt, true
	}
	if !hasCT {
		return nil
	}
	return &ct
}

// timeTravelMilestones is a bead's lifecycle dates, from its milestones or,
// where it has none, its events; nil when it has none at all.
func timeTravelMilestones(history correlation.BeadHistory) *TimeTravelMilestones {
	var ms TimeTravelMilestones
	day := func(ev *correlation.BeadEvent) string {
		if ev == nil || ev.Timestamp.IsZero() {
			return ""
		}
		return ev.Timestamp.UTC().Format("2006-01-02")
	}
	ms.Created = day(history.Milestones.Created)
	ms.Claimed = day(history.Milestones.Claimed)
	ms.Closed = day(history.Milestones.Closed)
	ms.Reopened = day(history.Milestones.Reopened)
	if ms == (TimeTravelMilestones{}) {
		for i := range history.Events {
			ev := &history.Events[i]
			d := day(ev)
			if d == "" {
				continue
			}
			switch ev.EventType {
			case correlation.EventCreated:
				if ms.Created == "" {
					ms.Created = d
				}
			case correlation.EventClaimed:
				if ms.Claimed == "" {
					ms.Claimed = d
				}
			case correlation.EventClosed:
				ms.Closed = d
			case correlation.EventReopened:
				ms.Reopened = d
			}
		}
	}
	if ms == (TimeTravelMilestones{}) {
		return nil
	}
	return &ms
}

// blockedCycleTime is bv's computeBlockedCycleTime: the hours a bead spent
// in the blocked status and how often it entered it, in the events' git
// order — an event without an after-status read from its type — with a
// still-blocked bead's open interval measured to now.
func blockedCycleTime(events []correlation.BeadEvent, currentStatus string, now time.Time) (*float64, int) {
	if len(events) == 0 {
		return nil, 0
	}
	var blockedSince *time.Time
	inBlocked := false
	transitions := 0
	var total time.Duration
	measured := 0
	for _, ev := range events {
		after := ""
		if ev.After != nil {
			after = strings.ToLower(strings.TrimSpace(ev.After.Status))
		}
		if after == "" {
			switch ev.EventType {
			case correlation.EventClosed, correlation.EventDeleted:
				after = "closed"
			case correlation.EventClaimed:
				after = "in_progress"
			case correlation.EventReopened:
				after = "open"
			}
		}
		if after == "blocked" {
			if !inBlocked {
				inBlocked = true
				transitions++
			}
			if blockedSince == nil && !ev.Timestamp.IsZero() {
				ts := ev.Timestamp
				blockedSince = &ts
			}
		} else if after != "" && inBlocked {
			if blockedSince != nil && !ev.Timestamp.IsZero() && ev.Timestamp.After(*blockedSince) {
				total += ev.Timestamp.Sub(*blockedSince)
				measured++
			}
			inBlocked = false
			blockedSince = nil
		}
	}
	if inBlocked && blockedSince != nil && strings.EqualFold(strings.TrimSpace(currentStatus), "blocked") && now.After(*blockedSince) {
		total += now.Sub(*blockedSince)
		measured++
	}
	var hours *float64
	if (transitions > 0 || total > 0) && (total > 0 || measured > 0) {
		h := math.Round(total.Hours()*100) / 100
		hours = &h
	}
	return hours, transitions
}
