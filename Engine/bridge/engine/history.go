package engine

// The nine history commands — history, causality, related, impact network,
// orphans, file beads, file hotspots, file relations and file impact — are
// bv 0.25.2's own handlers, ported from cmd/bv/robot_registry.go, over bv's
// own correlator, with 0.26.0's beads.db-only fallback and its --as-of, which
// reads the beads at a revision and walks from it (asof.go, vbx-nvs7). The correlator is vbx's copy of bv's pkg/correlation
// (Engine/bridge/correlation, ADR-027), identical but for how it reaches git:
// every git command line it runs is answered in-process from the object store
// (package objgit), because the App Sandbox cannot spawn git (ADR-006).
//
// Each report is built from the request's scope, as bv builds it from its
// scoped ctx.Issues: the histories are those of the scope's beads, the data
// hash is theirs, and the envelope names the scope (ADR-023). Only the git
// extraction — the expensive part, and independent of the bead set — is
// cached, per session, keyed by HEAD and the walk's options; the cheap
// assembly runs per request, so feedback and scope changes apply at once.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	bvcorrelation "github.com/Dicklesworthstone/beads_viewer/pkg/correlation"
	"github.com/Dicklesworthstone/beads_viewer/pkg/loader"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	"github.com/Dicklesworthstone/beads_viewer/pkg/recipe"
	"github.com/qjam/vbx/engine/correlation"
	"github.com/qjam/vbx/engine/objgit"
)

// defaultHistoryLimit is bv's --history-limit default: the commits walked.
const defaultHistoryLimit = 500

// historyRequest is the shared request of the history methods. Each key is
// named after the bv flag it carries.
type historyRequest struct {
	scopeRequest
	// ID names a bead: --bead-history, --robot-causality, --robot-related,
	// and --robot-impact-network's bead ("all" or empty for the whole
	// network).
	ID string `json:"id"`
	// Path names a file: --robot-file-beads, --robot-file-relations.
	Path string `json:"path"`
	// Files are --robot-impact's paths.
	Files []string `json:"files"`
	// HistoryLimit is --history-limit: commits walked, 0 for all. Absent
	// means bv's default of 500.
	HistoryLimit *int `json:"history_limit"`
	// HistorySince is --history-since, which history and causality honour.
	HistorySince string `json:"history_since"`
	// MinConfidence is --min-confidence, which history honours.
	MinConfidence float64 `json:"min_confidence"`
	// HotspotsLimit is --hotspots-limit (default 10).
	HotspotsLimit *int `json:"hotspots_limit"`
	// RelationsThreshold and RelationsLimit are --relations-threshold
	// (default 0.5) and --relations-limit (default 10).
	RelationsThreshold *float64 `json:"relations_threshold"`
	RelationsLimit     *int     `json:"relations_limit"`
	// FileBeadsLimit is --file-beads-limit: closed beads listed (default 20).
	FileBeadsLimit *int `json:"file_beads_limit"`
	// NetworkDepth is --network-depth (default 2, clamped to 1..3).
	NetworkDepth *int `json:"network_depth"`
	// RelatedMinRelevance is --related-min-relevance as a percent (default
	// 20), RelatedMaxResults --related-max-results (default 10) and
	// RelatedIncludeClosed --related-include-closed.
	RelatedMinRelevance  *int `json:"related_min_relevance"`
	RelatedMaxResults    *int `json:"related_max_results"`
	RelatedIncludeClosed bool `json:"related_include_closed"`
	// NotReadyLabels is bv's opt-in not-ready label-class
	// (--robot-not-ready-labels), which marks the beads a history report
	// names as not ready and withholds their claim (bv v0.30.0).
	NotReadyLabels string `json:"not_ready_labels"`
	// OrphansMinScore is --orphans-min-score (default 30).
	OrphansMinScore *int `json:"orphans_min_score"`
	// MaxResults is --robot-max-results, which orphans honours (0: all).
	MaxResults *int `json:"max_results"`
	// Ref is --robot-commit's commit SHA or revision.
	Ref string `json:"ref"`
	// Refresh discards the session's cached extraction and walks again.
	Refresh bool `json:"refresh"`
	// AsOf is bv's --as-of: a revision at which to read the bead source, and
	// from which the correlator walks. Empty means the present.
	AsOf string `json:"as_of"`
}

func decodeHistoryRequest(req []byte) (historyRequest, error) {
	return decode[historyRequest](req)
}

func intOr(v *int, fallback int) int {
	if v == nil {
		return fallback
	}
	return *v
}

func floatOr(v *float64, fallback float64) float64 {
	if v == nil {
		return fallback
	}
	return *v
}

// historyLimit is the walk's commit limit.
func (r historyRequest) historyLimit() int { return intOr(r.HistoryLimit, defaultHistoryLimit) }

// since parses --history-since against vbx's clock, as bv parses it against
// robotNow: a relative phrase ("30 days ago") or a date.
func (r historyRequest) since() (*time.Time, error) {
	if strings.TrimSpace(r.HistorySince) == "" {
		return nil, nil
	}
	since, err := recipe.ParseRelativeTime(r.HistorySince, robotNow())
	if err != nil {
		return nil, fmt.Errorf("parsing --history-since: %w", err)
	}
	if since.IsZero() {
		return nil, nil
	}
	return &since, nil
}

// historyPlace is where a session's history lives: the directory bv runs
// git in, and the beads JSONL it follows.
type historyPlace struct {
	workDir   string
	beadsDir  string
	beadsPath string
}

// historyPlace resolves the workspace's directory and beads JSONL as bv's
// handlers do: the directory holding `.beads`, and loader.FindJSONLPath in
// the beads directory — the JSONL even where the session loaded a beads.db.
//
// Unlike bv, the directory need not hold `.git` itself: objgit finds the
// repository that contains it, so a workspace nested in a repository has a
// history in vbx where bv reports "not a git repository".
func (s *Session) historyPlace() (historyPlace, error) {
	s.mu.RLock()
	source, kind := s.source, s.kind
	s.mu.RUnlock()
	if source == "" {
		return historyPlace{}, fmt.Errorf("session has no source")
	}
	// The same directory every other project report is read from; a bare
	// data file has none, and its own directory is not a beads directory.
	if projectDirOf(source, kind) == "" {
		return historyPlace{}, errNoProjectDir
	}
	beadsDir := filepath.Dir(source)
	beadsPath, err := resolveCorrelationBeadsPath(beadsDir)
	if err != nil {
		return historyPlace{}, err
	}
	return historyPlace{workDir: filepath.Dir(beadsDir), beadsDir: beadsDir, beadsPath: beadsPath}, nil
}

// resolveCorrelationBeadsPath is bv 0.26's resolveCorrelationBeadsPath: the
// beads JSONL the correlator follows through git. Where there is no JSONL in
// the working tree but a beads.db or metadata.json is, the history is still
// walkable — the JSONL is what git recorded — and the path is metadata.json's
// `jsonl_export`, or `issues.jsonl`, in the beads directory.
func resolveCorrelationBeadsPath(beadsDir string) (string, error) {
	beadsPath, err := loader.FindJSONLPath(beadsDir)
	if err == nil {
		return beadsPath, nil
	}
	for _, name := range []string{"beads.db", "metadata.json"} {
		if info, statErr := os.Stat(filepath.Join(beadsDir, name)); statErr == nil && !info.IsDir() {
			return sqliteStoreJSONLPath(beadsDir), nil
		}
	}
	return "", fmt.Errorf("finding beads file: %w", err)
}

// sqliteStoreJSONLPath is bv's resolveSQLiteStoreJSONLPath.
func sqliteStoreJSONLPath(beadsDir string) string {
	if raw, err := os.ReadFile(filepath.Join(beadsDir, "metadata.json")); err == nil {
		var meta struct {
			JSONLExport string `json:"jsonl_export"`
		}
		if json.Unmarshal(raw, &meta) == nil {
			if name := strings.TrimSpace(meta.JSONLExport); name != "" {
				if filepath.IsAbs(name) {
					return name
				}
				return filepath.Join(beadsDir, name)
			}
		}
	}
	return filepath.Join(beadsDir, "issues.jsonl")
}

// maxHistoryArtifacts bounds the session's extraction cache. Each entry
// holds every event and commit of its window.
const maxHistoryArtifacts = 8

// historyArtifact returns the extraction for the options, from the
// session's cache when HEAD has not moved since it was taken. The lock is
// held through an extraction, so two requests arriving together walk once.
func (s *Session) historyArtifact(place historyPlace, infos []correlation.BeadInfo, opts correlation.CorrelatorOptions, refresh bool, patterns []string, compiled []*regexp.Regexp) (*correlation.HistoryArtifact, error) {
	head := "unborn"
	var out strings.Builder
	if err := objgit.Run(context.Background(), place.workDir, []string{"rev-parse", "HEAD"}, nil, &out); err == nil {
		head = strings.TrimSpace(out.String())
	}
	// The explicit-id strategy recognises the ids it is told of (bv v0.27.0),
	// so an extraction is only shared by reports over the same id set.
	idHash := sha256.New()
	for _, info := range infos {
		fmt.Fprintf(idHash, "%s\x00", info.ID)
	}
	ids := fmt.Sprintf("%x", idHash.Sum(nil))
	key := func(o correlation.CorrelatorOptions) string {
		since := ""
		if o.Since != nil {
			// A relative --history-since is parsed against the clock, so
			// to the second it never repeats; the minute is the grain at
			// which two requests mean the same window.
			since = o.Since.UTC().Truncate(time.Minute).Format(time.RFC3339)
		}
		return fmt.Sprintf("%s|%s|%d|%s|%s|%s|%s|%s|%q|%s", place.workDir, place.beadsPath, o.Limit,
			since, o.BeadID, o.CausalityBeadID, o.Revision, o.TargetCommitSHA, patterns, ids)
	}

	s.historyMu.Lock()
	defer s.historyMu.Unlock()
	// Entries are only valid for the HEAD they were built at: a commit that
	// touches no bead would otherwise orphan every one of them.
	if refresh || s.historyArtifacts == nil || s.historyHead != head {
		s.historyArtifacts = map[string]*correlation.HistoryArtifact{}
		s.historyReports = nil
		s.historyHead = head
	}
	// remember stores an extraction, emptying the map first when it is full:
	// per-bead and causal requests add an entry each, so it must be bounded.
	remember := func(k string, art *correlation.HistoryArtifact) {
		if len(s.historyArtifacts) >= maxHistoryArtifacts {
			s.historyArtifacts = map[string]*correlation.HistoryArtifact{}
			s.historyReports = nil
		}
		s.historyArtifacts[k] = art
	}
	c := s.newCorrelator(place, compiled)

	// The walk is shared by every report over the same options; causality
	// adds its target's full record to it rather than walking again.
	plain := opts
	plain.CausalityBeadID = ""
	base, ok := s.historyArtifacts[key(plain)]
	if !ok {
		var err error
		if base, err = c.ExtractArtifact(infos, plain); err != nil {
			return nil, fmt.Errorf("generating history report: %w", err)
		}
		remember(key(plain), base)
	}
	if opts.CausalityBeadID == "" {
		return base, nil
	}
	if art, ok := s.historyArtifacts[key(opts)]; ok {
		return art, nil
	}
	causal, err := c.ExtractCausalHistory(opts.CausalityBeadID, opts)
	if err != nil {
		return nil, fmt.Errorf("generating history report: extracting causal history: %w", err)
	}
	art := base.WithCausalHistory(causal)
	remember(key(opts), art)
	return art, nil
}

// invalidateHistory drops the cached extractions. Called whenever the
// workspace reloads; HEAD moving is caught by the cache key as well.
func (s *Session) invalidateHistory() {
	s.historyMu.Lock()
	s.historyArtifacts = nil
	s.historyReports = nil
	s.historyHead = ""
	s.historyMu.Unlock()
}

// beadInfos is bv's buildCorrelationBeadInfos.
func beadInfos(issues []model.Issue) []correlation.BeadInfo {
	out := make([]correlation.BeadInfo, len(issues))
	for i, issue := range issues {
		out[i] = correlation.BeadInfo{ID: issue.ID, Title: issue.Title, Status: string(issue.Status)}
	}
	return out
}

// historyReport is bv's generateCorrelationReport over the scope's issues:
// the report for those beads, with stored confirm/reject feedback applied
// unless raw is set (bv's generateRawCorrelationReport, for the verdicts
// themselves).
func (s *Session) historyReport(issues []model.Issue, opts correlation.CorrelatorOptions, refresh, raw bool) (*correlation.HistoryReport, historyPlace, error) {
	if s.isWorkspace() {
		return s.workspaceRobotHistory(nil, "", issues, opts, raw)
	}
	r, place, err := s.cachedHistoryReport(issues, opts, refresh, raw)
	if err != nil {
		return nil, place, err
	}
	return r.stamped(), place, nil
}

// cachedHistoryReport is the assembled report for the inputs, from the
// session's cache while its artifact is the one it was built from. A hit
// skips assembly, the feedback load and the correlator build; the cached
// value is shared, so callers take it through stamped().
func (s *Session) cachedHistoryReport(issues []model.Issue, opts correlation.CorrelatorOptions, refresh, raw bool) (*cachedHistoryReport, historyPlace, error) {
	place, err := s.historyPlace()
	if err != nil {
		return nil, place, err
	}
	// bv builds the correlator for a historical read without the feedback
	// store, so a verdict recorded today is not applied to the past.
	raw = raw || opts.Revision != ""
	// Read once per call: each read parses the workspace configuration.
	patterns, compiled := s.historyIDPatterns()
	infos := beadInfos(issues)
	art, err := s.historyArtifact(place, infos, opts, refresh, patterns, compiled)
	if err != nil {
		return nil, place, err
	}
	key := historyReportKey(place, opts, infos, raw)

	s.historyMu.Lock()
	hit := s.historyReports[key]
	s.historyMu.Unlock()
	if hit != nil && hit.artifact == art {
		return hit, place, nil
	}

	c := s.newCorrelator(place, compiled)
	if !raw {
		store := correlation.NewFeedbackStore(place.beadsDir)
		if err := store.Load(); err != nil {
			return nil, place, fmt.Errorf("loading feedback: %w", err)
		}
		c = c.WithFeedbackStore(store)
	}
	entry := &cachedHistoryReport{artifact: art, report: c.AssembleReport(infos, opts, art)}
	s.historyMu.Lock()
	// Only while the artifact is still current: a HEAD move or reload while
	// this assembled has reset the maps, and the entry would be orphaned.
	if s.historyReports == nil {
		s.historyReports = map[string]*cachedHistoryReport{}
	}
	if len(s.historyReports) >= maxHistoryArtifacts {
		s.historyReports = map[string]*cachedHistoryReport{}
	}
	s.historyReports[key] = entry
	s.historyMu.Unlock()
	return entry, place, nil
}

// cachedHistoryReport is one assembled report and, built on first use for
// triage, its copy in bv's type. artifact is what it was assembled from.
type cachedHistoryReport struct {
	artifact *correlation.HistoryArtifact
	report   *correlation.HistoryReport

	convertOnce sync.Once
	converted   *bvcorrelation.HistoryReport
	convertErr  error
}

// stamped is a copy of the report with generated_at set to now. The copy is
// shallow: callers may replace its fields but never edit what they share.
func (c *cachedHistoryReport) stamped() *correlation.HistoryReport {
	out := *c.report
	out.GeneratedAt = robotNow()
	return &out
}

// historyReportKey identifies everything assembly depends on beyond the
// artifact: the scope's beads, the options, whether feedback applies and the
// feedback file's state (a write changes its size or modification time).
func historyReportKey(place historyPlace, opts correlation.CorrelatorOptions, infos []correlation.BeadInfo, raw bool) string {
	h := sha256.New()
	for _, info := range infos {
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00", info.ID, info.Title, info.Status)
	}
	since := ""
	if opts.Since != nil {
		since = opts.Since.UTC().Truncate(time.Minute).Format(time.RFC3339)
	}
	feedback := "none"
	if !raw {
		if fi, err := os.Stat(filepath.Join(place.beadsDir, correlation.FeedbackFileName)); err == nil {
			feedback = fmt.Sprintf("%d|%d", fi.Size(), fi.ModTime().UnixNano())
		}
	}
	return fmt.Sprintf("%x|%s|%s|%t|%s|%d|%s|%s|%s|%s|%s", h.Sum(nil), place.workDir, place.beadsPath, raw,
		feedback, opts.Limit, since, opts.BeadID, opts.CausalityBeadID, opts.Revision, opts.TargetCommitSHA)
}

// historyView decodes a history request and resolves its scope.
func (s *Session) historyView(req []byte) (historyRequest, robotView, error) {
	r, err := decodeHistoryRequest(req)
	if err != nil {
		return r, robotView{}, err
	}
	if r.AsOf != "" {
		v, err := s.viewAsOf(r.AsOf, r.scopeRequest)
		return r, v, err
	}
	v, err := s.view(r.scopeRequest)
	if err != nil {
		return r, robotView{}, err
	}
	return r, v, nil
}

// scopeCandidates is bv's RobotContext.CandidateIDs: the beads a scope
// selected — the label's core, narrowed to what the recipe kept — or nil when
// nothing scopes the view. It is never nil for a scoped view, however empty
// the selection, and it is not robotView.candidates, which a recipe alone
// leaves nil.
func (v robotView) scopeCandidates() map[string]bool {
	if !v.scoped() {
		return nil
	}
	ids := make(map[string]bool, len(v.scope.candidates))
	for _, id := range v.scope.candidates {
		ids[id] = true
	}
	return ids
}

// blockerTitles names the blockers of a causality chain: every bead of the
// whole set, the scope's own over them (bv's ctx.FullIssues, then the scoped
// issues), so a blocker outside the scope still has its title.
func (v robotView) blockerTitles(s *Session) map[string]string {
	full := s.wholeView().issues
	if v.asOf != nil {
		full = v.asOf.issues
	}
	titles := titlesByID(full)
	for id, title := range titlesByID(v.correlationIssues()) {
		titles[id] = title
	}
	return titles
}

// envelopeDataHash is bv's RobotContext.DataHash for a history command: the
// hash of the whole set the view reads, before any scope narrows it.
func (v robotView) envelopeDataHash() string {
	if v.dataHash != "" {
		return v.dataHash
	}
	if v.asOf != nil {
		return analysis.ComputeDataHash(v.asOf.issues)
	}
	return ""
}

// correlationIssues is the beads a history report is built over: bv v0.27.0's
// scopedCorrelationIssues, the analysis set narrowed to the scope's
// candidates (all of it when nothing scopes the view).
func (v robotView) correlationIssues() []model.Issue {
	candidates := v.scopeCandidates()
	if candidates == nil {
		return v.issues
	}
	scoped := make([]model.Issue, 0, len(candidates))
	for _, issue := range v.issues {
		if candidates[issue.ID] {
			scoped = append(scoped, issue)
		}
	}
	return scoped
}

// recomputeHistoryStats is bv's: the statistics of a merged set of
// histories — a workspace's, one report per member — over every bead.
func recomputeHistoryStats(histories map[string]correlation.BeadHistory, strategies []correlation.StrategyRun, fb *correlation.FeedbackApplied) correlation.HistoryStats {
	return recomputeHistoryStatsWith(histories, strategies, fb, false)
}

// recomputeHistoryStatsFiltered is bv's: the statistics of a narrowed set of
// histories, counting only the beads that have commits.
func recomputeHistoryStatsFiltered(histories map[string]correlation.BeadHistory, strategies []correlation.StrategyRun, fb *correlation.FeedbackApplied) correlation.HistoryStats {
	return recomputeHistoryStatsWith(histories, strategies, fb, true)
}

// recomputeHistoryStatsWith is bv's recomputeHistoryStatsFiltered, whose
// onlyWithCommits leaves a bead without commits out of everything but
// total_beads.
func recomputeHistoryStatsWith(histories map[string]correlation.BeadHistory, strategies []correlation.StrategyRun, fb *correlation.FeedbackApplied, onlyWithCommits bool) correlation.HistoryStats {
	stats := correlation.HistoryStats{
		TotalBeads:         len(histories),
		MethodDistribution: make(map[string]int),
		Strategies:         strategies,
		FeedbackApplied:    fb,
	}
	authors := make(map[string]bool)
	uniqueCommits := make(map[string]bool)
	var cycleTimes []time.Duration
	for _, history := range histories {
		if len(history.Commits) > 0 {
			stats.BeadsWithCommits++
		} else if onlyWithCommits {
			continue
		}
		for _, commit := range history.Commits {
			uniqueCommits[commit.SHA] = true
			if commit.Author != "" {
				authors[commit.Author] = true
			}
			for _, method := range commit.AllMethods() {
				stats.MethodDistribution[method]++
			}
			if commit.Confirmed {
				stats.MethodDistribution[correlation.MethodDistributionConfirmedByFeedback]++
			}
		}
		for _, event := range history.Events {
			if event.Author != "" {
				authors[event.Author] = true
			}
		}
		if history.CycleTime != nil && history.CycleTime.ClaimToClose != nil {
			cycleTimes = append(cycleTimes, *history.CycleTime.ClaimToClose)
		}
	}
	stats.TotalCommits = len(uniqueCommits)
	stats.UniqueAuthors = len(authors)
	if stats.BeadsWithCommits > 0 {
		stats.AvgCommitsPerBead = float64(stats.TotalCommits) / float64(stats.BeadsWithCommits)
	}
	if len(cycleTimes) > 0 {
		var total time.Duration
		for _, ct := range cycleTimes {
			total += ct
		}
		avgDays := total.Hours() / 24 / float64(len(cycleTimes))
		stats.AvgCycleTimeDays = &avgDays
	}
	return stats
}

// historyPayload is --robot-history (and --bead-history, with an id).
func (s *Session) historyPayload(req []byte) ([]byte, error) {
	r, v, err := s.historyView(req)
	if err != nil {
		return nil, err
	}
	since, err := r.since()
	if err != nil {
		return nil, err
	}
	opts := correlation.CorrelatorOptions{BeadID: r.ID, Limit: r.historyLimit(), Since: since}
	// A bead the scope does not hold has no history to show (bv's
	// isCorrelationTargetInScope), not the unscoped bead's.
	candidates := v.scopeCandidates()
	targetOutOfScope := r.ID != "" && candidates != nil && !candidates[r.ID]
	if targetOutOfScope {
		opts.BeadID = ""
	}
	report, _, err := s.viewHistoryReport(v, v.correlationIssues(), v.options(opts), r.Refresh, false)
	if err != nil {
		return nil, err
	}
	// Every step below builds new maps: the report's are the session's
	// cached ones, which a request must not change.
	if targetOutOfScope {
		report.Histories = map[string]correlation.BeadHistory{}
		report.CommitIndex = correlation.CommitIndex{}
		report.Stats = recomputeHistoryStatsFiltered(report.Histories, report.Stats.Strategies, report.Stats.FeedbackApplied)
	}
	if r.MinConfidence > 0 {
		scorer := correlation.NewScorer()
		report.Histories = scorer.FilterHistoriesByConfidence(report.Histories, r.MinConfidence)
		report.CommitIndex = correlation.BuildCommitIndex(report.Histories)
		report.Stats = recomputeHistoryStatsFiltered(report.Histories, report.Stats.Strategies, report.Stats.FeedbackApplied)
	}
	if maxN := intOr(r.MaxResults, 0); maxN > 0 {
		capped := make(map[string]correlation.BeadHistory, len(report.Histories))
		if r.ID != "" {
			for id, hist := range report.Histories {
				if len(hist.Commits) > maxN {
					hist.Commits = hist.Commits[:maxN]
				}
				capped[id] = hist
			}
		} else if len(report.Histories) > maxN {
			ids := make([]string, 0, len(report.Histories))
			for id := range report.Histories {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			for _, id := range ids[:maxN] {
				capped[id] = report.Histories[id]
			}
		} else {
			capped = report.Histories
		}
		report.Histories = capped
		report.CommitIndex = correlation.BuildCommitIndex(report.Histories)
		report.Stats = recomputeHistoryStatsFiltered(report.Histories, report.Stats.Strategies, report.Stats.FeedbackApplied)
	}
	return s.envelope(struct {
		GitRange        string                             `json:"git_range"`
		LatestCommitSHA string                             `json:"latest_commit_sha,omitempty"`
		Window          *correlation.HistoryWindow         `json:"window,omitempty"`
		Stats           correlation.HistoryStats           `json:"stats"`
		Histories       map[string]correlation.BeadHistory `json:"histories"`
		CommitIndex     correlation.CommitIndex            `json:"commit_index"`
	}{report.GitRange, report.LatestCommitSHA, report.Window, report.Stats, report.Histories,
		report.CommitIndex}, report.DataHash, v.scope, envelopeFull)
}

// causality is --robot-causality: one bead's causal chain, over its full
// committed record.
func (s *Session) causality(req []byte) ([]byte, error) {
	r, v, err := s.historyView(req)
	if err != nil {
		return nil, err
	}
	if r.ID == "" {
		return nil, fmt.Errorf("causality requires an \"id\"")
	}
	// bv names --as-of unsupported for every history command but this one
	// (unsupportedScopeFor), which it answers at the resolved commit.
	v.scope.asOf.clearUnsupported()
	since, err := r.since()
	if err != nil {
		return nil, err
	}
	if candidates := v.scopeCandidates(); candidates != nil && !candidates[r.ID] {
		return nil, fmt.Errorf("Bead not found: %s", r.ID)
	}
	opts := correlation.CorrelatorOptions{Limit: r.historyLimit(), CausalityBeadID: r.ID, Since: since}
	report, _, err := s.viewHistoryReport(v, v.correlationIssues(), v.options(opts), r.Refresh, false)
	if err != nil {
		return nil, err
	}
	result := report.BuildCausalityChainAt(r.ID, correlation.CausalityOptions{
		IncludeCommits: true,
		BlockerTitles:  v.blockerTitles(s),
	}, robotNow())
	if result == nil {
		return nil, fmt.Errorf("Bead not found: %s", r.ID)
	}
	if result.Chain != nil {
		if claimable, notReady, actions, ok := s.readinessAnnotator(v, r.NotReadyLabels)(result.Chain.BeadID); ok {
			result.Chain.Claimable, result.Chain.NotReady, result.Chain.Actions = claimable, notReady, actions
		}
	}
	return s.envelope(result, report.DataHash, v.scope, envelopeOverride)
}

// relatedWork is --robot-related: beads sharing files, commits, dependencies
// or a working window with one bead.
func (s *Session) relatedWork(req []byte) ([]byte, error) {
	r, v, err := s.historyView(req)
	if err != nil {
		return nil, err
	}
	if r.ID == "" {
		return nil, fmt.Errorf("related requires an \"id\"")
	}
	report, _, err := s.viewHistoryReport(v, v.correlationIssues(), v.options(correlation.CorrelatorOptions{Limit: r.historyLimit()}), r.Refresh, false)
	if err != nil {
		return nil, err
	}
	options := correlation.RelatedWorkOptions{
		ConcurrencyWindow: 7 * 24 * time.Hour,
		DependencyGraph:   dependencyGraph(v.issues),
		MinRelevance:      intOr(r.RelatedMinRelevance, 20),
		MaxResults:        intOr(r.RelatedMaxResults, 10),
		IncludeClosed:     r.RelatedIncludeClosed,
	}
	result := report.FindRelatedWorkAt(r.ID, options, robotNow())
	if result == nil {
		return nil, fmt.Errorf("Bead not found in history: %s", r.ID)
	}
	if result.TotalRelated > 0 {
		annotate := s.readinessAnnotator(v, r.NotReadyLabels)
		for _, items := range [][]correlation.RelatedWorkBead{
			result.FileOverlap, result.CommitOverlap, result.DependencyCluster, result.Concurrent,
		} {
			for i := range items {
				if claimable, notReady, actions, ok := annotate(items[i].BeadID); ok {
					items[i].Claimable, items[i].NotReady, items[i].Actions = claimable, notReady, actions
				}
			}
		}
	}
	return s.envelope(result, report.DataHash, v.scope, envelopeOverride)
}

// impactNetwork is --robot-impact-network: the bead network built from shared
// commits, shared files and dependencies, whole ("all" or no id) or around one
// bead.
func (s *Session) impactNetwork(req []byte) ([]byte, error) {
	r, v, err := s.historyView(req)
	if err != nil {
		return nil, err
	}
	report, _, err := s.viewHistoryReport(v, v.correlationIssues(), v.options(correlation.CorrelatorOptions{Limit: r.historyLimit()}), r.Refresh, false)
	if err != nil {
		return nil, err
	}
	network := correlation.NewNetworkBuilderWithIssues(report, v.issues).BuildAt(robotNow())
	annotate := s.readinessAnnotator(v, r.NotReadyLabels)
	for id, node := range network.Nodes {
		if node == nil {
			continue
		}
		if claimable, notReady, actions, ok := annotate(id); ok {
			node.Claimable, node.NotReady, node.Actions = claimable, notReady, actions
		}
	}
	beadID := r.ID
	if beadID == "all" {
		beadID = ""
	}
	if beadID != "" {
		if _, ok := network.Nodes[beadID]; !ok {
			return nil, fmt.Errorf("Bead not found in network: %s", beadID)
		}
	}
	depth := intOr(r.NetworkDepth, 2)
	if depth < 1 {
		depth = 1
	}
	if depth > 3 {
		depth = 3
	}
	return s.envelope(network.ToResult(beadID, depth), report.DataHash, v.scope, envelopeOverride)
}

// orphans is --robot-orphans: commits in the walked window no bead accounts
// for, scored by bv's detector, which reads the window through objgit.
func (s *Session) orphans(req []byte) ([]byte, error) {
	r, v, err := s.historyView(req)
	if err != nil {
		return nil, err
	}
	limit := r.historyLimit()
	if s.isWorkspace() {
		orphanReport, err := s.workspaceRobotOrphans(v, limit)
		if err != nil {
			return nil, err
		}
		return s.orphanPayload(orphanReport, r, v)
	}
	// bv v0.27.0 detects over the whole analysis set and narrows the
	// candidates' probable beads to the scope afterwards, rather than
	// detecting over the scoped subgraph (labelAnalysisIssuesForContext).
	issues := v.issues
	candidates := v.scopeCandidates()
	if candidates != nil {
		issues = s.wholeView().issues
		if v.asOf != nil {
			issues = v.asOf.issues
		}
	}
	// bv v0.30.0: an explicit scope resolving to no beads short-circuits to an
	// empty report — no commits walked, no orphans, no candidates.
	if candidates != nil && len(candidates) == 0 {
		empty := correlation.OrphanReport{Candidates: []correlation.OrphanCandidate{}}
		return s.envelope(struct {
			GitRange   string                        `json:"git_range"`
			Window     correlation.OrphanWindow      `json:"window"`
			Stats      correlation.OrphanReportStats `json:"stats"`
			Candidates []correlation.OrphanCandidate `json:"candidates"`
			ByBead     map[string][]string           `json:"by_bead,omitempty"`
			UsageHints []string                      `json:"usage_hints"`
		}{empty.GitRange, empty.Window, empty.Stats, empty.Candidates, nil, empty.UsageHints},
			v.envelopeDataHash(), v.scope, envelopeFull)
	}
	scopeOpts := v.options(correlation.CorrelatorOptions{Limit: limit})
	report, place, err := s.historyReport(issues, scopeOpts, r.Refresh, false)
	if err != nil {
		return nil, err
	}
	// The envelope carries the scope-independent data hash, not the
	// correlator's own (bv: report.DataHash = ctx.DataHash).
	if hash := v.envelopeDataHash(); hash != "" {
		report.DataHash = hash
	}
	// bv detects from the git root, and excludes commits touching only the
	// tracker's own directory, named relative to it.
	gitRoot := place.workDir
	if found, rootErr := correlation.FindGitRoot(place.workDir); rootErr == nil {
		gitRoot = found
	}
	var storeDirs []string
	storeDir := filepath.Clean(filepath.Dir(place.beadsPath))
	if !filepath.IsAbs(storeDir) {
		storeDir = filepath.Clean(filepath.Join(place.workDir, storeDir))
	}
	if rel, relErr := filepath.Rel(filepath.Clean(gitRoot), storeDir); relErr == nil && rel != "." && rel != "" && !strings.HasPrefix(rel, "..") {
		storeDirs = append(storeDirs, filepath.ToSlash(rel))
	}
	// The detector reads the custom id patterns while it scores, so it runs
	// with the session's registered.
	_, patterns := s.historyIDPatterns()
	var orphanReport *correlation.OrphanReport
	withIDPatterns(patterns, func() {
		detector := correlation.NewOrphanDetectorAt(report, gitRoot, robotNow()).
			WithStoreDirs(storeDirs...)
		if candidates != nil {
			detector.WithScopeFilter(candidates)
		}
		orphanReport, err = detector.DetectOrphans(correlation.ExtractOptions{Limit: limit, Revision: v.asOfCommit()})
	})
	if err != nil {
		return nil, fmt.Errorf("detecting orphans: %w", err)
	}
	return s.orphanPayload(orphanReport, r, v)
}

// orphanPayload is the tail of bv's handleRobotOrphans: the report filtered
// by score and scope, its probable beads annotated, under the envelope.
func (s *Session) orphanPayload(orphanReport *correlation.OrphanReport, r historyRequest, v robotView) ([]byte, error) {
	candidates := v.scopeCandidates()
	filterOrphanReportByMinScore(orphanReport, intOr(r.OrphansMinScore, 30), intOr(r.MaxResults, 0), candidates)
	for i := range orphanReport.Candidates {
		s.annotateOrphanProbableBeads(
			orphanReport.Candidates[i].SHA, orphanReport.Candidates[i].ProbableBeads, v.asOf != nil)
	}
	return s.envelope(struct {
		GitRange   string                        `json:"git_range"`
		Window     correlation.OrphanWindow      `json:"window"`
		Stats      correlation.OrphanReportStats `json:"stats"`
		Candidates []correlation.OrphanCandidate `json:"candidates"`
		ByBead     map[string][]string           `json:"by_bead,omitempty"`
		UsageHints []string                      `json:"usage_hints"`
	}{orphanReport.GitRange, orphanReport.Window, orphanReport.Stats, orphanReport.Candidates,
		orphanReport.ByBead, orphanReport.UsageHints}, orphanReport.DataHash, v.scope, envelopeFull)
}

// filterOrphanReportByMinScore is bv v0.30.0's filterOrphanReportWithScope.
// Under a scope, a candidate whose probable beads all fall outside it is
// dropped (and leaves the orphan counts), its signals for out-of-scope beads
// are stripped and its score recomputed from those that remain. Candidates
// under the score are dropped, the rest are re-sorted by the post-scope score,
// the list stops at maxResults (0: no limit), and the per-bead index, ratio
// and averages follow.
func filterOrphanReportByMinScore(orphanReport *correlation.OrphanReport, minScore, maxResults int, candidateIDs map[string]bool) {
	filtered := make([]correlation.OrphanCandidate, 0, len(orphanReport.Candidates))
	dropFromCounts := func() {
		if orphanReport.Stats.OrphanCount > 0 {
			orphanReport.Stats.OrphanCount--
			if orphanReport.Stats.TotalCommits > orphanReport.Stats.CorrelatedCount {
				orphanReport.Stats.TotalCommits--
			}
		}
	}
	for _, candidate := range orphanReport.Candidates {
		if candidateIDs != nil {
			if candidate.ExcludedByScope {
				dropFromCounts()
				continue
			}
			if len(candidate.ProbableBeads) > 0 {
				scoped := make([]correlation.ProbableBead, 0, len(candidate.ProbableBeads))
				for _, pb := range candidate.ProbableBeads {
					if candidateIDs[pb.BeadID] {
						scoped = append(scoped, pb)
					}
				}
				if len(scoped) == 0 {
					dropFromCounts()
					continue
				}
				candidate.ProbableBeads = scoped
			}
			if len(candidate.Signals) > 0 {
				kept := make([]correlation.OrphanSignalHit, 0, len(candidate.Signals))
				for _, sig := range candidate.Signals {
					if sig.BeadID != "" && !candidateIDs[sig.BeadID] {
						continue
					}
					kept = append(kept, sig)
				}
				candidate.Signals = kept
				candidate.SuspicionScore = correlation.ComputeOrphanSuspicionScore(kept)
			}
		}
		if candidate.SuspicionScore < minScore {
			continue
		}
		filtered = append(filtered, candidate)
	}
	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].SuspicionScore != filtered[j].SuspicionScore {
			return filtered[i].SuspicionScore > filtered[j].SuspicionScore
		}
		if !filtered[i].Timestamp.Equal(filtered[j].Timestamp) {
			return filtered[i].Timestamp.After(filtered[j].Timestamp)
		}
		return filtered[i].SHA < filtered[j].SHA
	})
	if maxResults > 0 && len(filtered) > maxResults {
		filtered = filtered[:maxResults]
	}
	byBead := make(map[string][]string)
	totalSuspicion := 0
	for _, candidate := range filtered {
		totalSuspicion += candidate.SuspicionScore
		for _, bead := range candidate.ProbableBeads {
			byBead[bead.BeadID] = append(byBead[bead.BeadID], candidate.ShortSHA)
		}
	}
	orphanReport.Candidates = filtered
	orphanReport.ByBead = byBead
	orphanReport.Stats.CandidateCount = len(filtered)
	orphanReport.Stats.OrphanRatio = 0
	if orphanReport.Stats.TotalCommits > 0 {
		orphanReport.Stats.OrphanRatio = float64(orphanReport.Stats.OrphanCount) / float64(orphanReport.Stats.TotalCommits)
	}
	orphanReport.Stats.AvgSuspicion = 0
	if len(filtered) > 0 {
		orphanReport.Stats.AvgSuspicion = float64(totalSuspicion) / float64(len(filtered))
	}
}

// fileBeads is --robot-file-beads: the beads that touched a file. A path
// holding a glob character (`*`, `?`, `[`) is matched as a glob — vbx's
// extension, which the History view's file search uses; bv looks such a path
// up literally, so its answer for one is empty.
func (s *Session) fileBeads(req []byte) ([]byte, error) {
	r, v, err := s.historyView(req)
	if err != nil {
		return nil, err
	}
	if r.Path == "" {
		return nil, fmt.Errorf("file_beads requires a \"path\"")
	}
	report, _, err := s.viewHistoryReport(v, v.correlationIssues(), v.options(correlation.CorrelatorOptions{Limit: r.historyLimit()}), r.Refresh, false)
	if err != nil {
		return nil, err
	}
	lookup := correlation.NewFileLookup(report)
	var result *correlation.FileBeadLookupResult
	// Over a workspace whose members span repositories a file is recorded
	// under its member's name, so a path that finds nothing is tried once
	// more one directory down (bv v0.30.0).
	inWorkspace := s.isWorkspace()
	if strings.ContainsAny(r.Path, "*?[") {
		result = lookup.LookupByFileGlob(r.Path)
		if result.TotalBeads == 0 && inWorkspace {
			clean := strings.TrimPrefix(strings.ReplaceAll(r.Path, "\\", "/"), "./")
			if !strings.HasPrefix(clean, "*/") {
				if fallback := lookup.LookupByFileGlob("*/" + clean); fallback.TotalBeads > 0 {
					result = fallback
				}
			}
		}
	} else {
		result = lookup.LookupByFile(r.Path)
		if result.TotalBeads == 0 && inWorkspace {
			clean := strings.TrimPrefix(strings.ReplaceAll(r.Path, "\\", "/"), "./")
			if fallback := lookup.LookupByFileGlob("*/" + clean); fallback.TotalBeads > 0 {
				result = fallback
			}
		}
	}
	closedLimit := intOr(r.FileBeadsLimit, 20)
	if closedLimit < 0 {
		closedLimit = 0
	}
	if len(result.ClosedBeads) > closedLimit {
		result.ClosedBeads = result.ClosedBeads[:closedLimit]
	}
	annotate := s.readinessAnnotator(v, r.NotReadyLabels)
	for _, refs := range [][]correlation.BeadReference{result.OpenBeads, result.ClosedBeads} {
		for i := range refs {
			if claimable, notReady, actions, ok := annotate(refs[i].BeadID); ok {
				refs[i].Claimable, refs[i].NotReady, refs[i].Actions = claimable, notReady, actions
			}
		}
	}
	return s.envelope(struct {
		FilePath    string                      `json:"file_path"`
		TotalBeads  int                         `json:"total_beads"`
		OpenBeads   []correlation.BeadReference `json:"open_beads"`
		ClosedBeads []correlation.BeadReference `json:"closed_beads"`
	}{r.Path, result.TotalBeads, result.OpenBeads, result.ClosedBeads}, report.DataHash, v.scope, envelopeFull)
}

// fileHotspots is --robot-file-hotspots: files ranked by the beads that
// touched them.
func (s *Session) fileHotspots(req []byte) ([]byte, error) {
	r, v, err := s.historyView(req)
	if err != nil {
		return nil, err
	}
	report, _, err := s.viewHistoryReport(v, v.correlationIssues(), v.options(correlation.CorrelatorOptions{Limit: r.historyLimit()}), r.Refresh, false)
	if err != nil {
		return nil, err
	}
	lookup := correlation.NewFileLookup(report)
	return s.envelope(struct {
		Hotspots []correlation.FileHotspot  `json:"hotspots"`
		Stats    correlation.FileIndexStats `json:"stats"`
	}{lookup.GetHotspots(intOr(r.HotspotsLimit, 10)), lookup.GetStats()}, report.DataHash, v.scope, envelopeFull)
}

// fileRelations is --robot-file-relations: files that change alongside one.
func (s *Session) fileRelations(req []byte) ([]byte, error) {
	r, v, err := s.historyView(req)
	if err != nil {
		return nil, err
	}
	if r.Path == "" {
		return nil, fmt.Errorf("file_relations requires a \"path\"")
	}
	report, _, err := s.viewHistoryReport(v, v.correlationIssues(), v.options(correlation.CorrelatorOptions{Limit: r.historyLimit()}), r.Refresh, false)
	if err != nil {
		return nil, err
	}
	lookup := correlation.NewFileLookup(report)
	threshold, limit := floatOr(r.RelationsThreshold, 0.5), intOr(r.RelationsLimit, 10)
	result := lookup.GetRelatedFiles(r.Path, threshold, limit)
	if result.TotalCommits == 0 && s.isWorkspace() {
		if matches := workspaceReportFilePaths(report, r.Path); len(matches) == 1 {
			result = lookup.GetRelatedFiles(matches[0], threshold, limit)
		}
	}
	return s.envelope(struct {
		FilePath     string                      `json:"file_path"`
		TotalCommits int                         `json:"total_commits"`
		Threshold    float64                     `json:"threshold"`
		RelatedFiles []correlation.CoChangeEntry `json:"related_files"`
	}{result.FilePath, result.TotalCommits, result.Threshold, result.RelatedFiles}, report.DataHash, v.scope, envelopeFull)
}

// fileImpact is --robot-impact: the risk of changing a set of files, from the
// beads that touched them.
func (s *Session) fileImpact(req []byte) ([]byte, error) {
	r, v, err := s.historyView(req)
	if err != nil {
		return nil, err
	}
	var requested []string
	for _, f := range r.Files {
		requested = append(requested, strings.TrimSpace(f))
	}
	if len(requested) == 0 {
		return nil, fmt.Errorf("file_impact requires a non-empty \"files\"")
	}
	report, _, err := s.viewHistoryReport(v, v.correlationIssues(), v.options(correlation.CorrelatorOptions{Limit: r.historyLimit()}), r.Refresh, false)
	if err != nil {
		return nil, err
	}
	// Over a workspace a path names every member's file it is the tail of.
	files := requested
	if s.isWorkspace() {
		files = nil
		for _, f := range requested {
			if matches := workspaceReportFilePaths(report, f); len(matches) > 0 {
				files = append(files, matches...)
				continue
			}
			files = append(files, f)
		}
	}
	impact := correlation.NewFileLookup(report).ImpactAnalysisAt(files, robotNow())
	annotate := s.readinessAnnotator(v, r.NotReadyLabels)
	for i := range impact.AffectedBeads {
		bead := &impact.AffectedBeads[i]
		if claimable, notReady, actions, ok := annotate(bead.BeadID); ok {
			bead.Claimable, bead.NotReady, bead.Actions = claimable, notReady, actions
		}
	}
	return s.envelope(struct {
		Files         []string                   `json:"files"`
		RiskLevel     string                     `json:"risk_level"`
		RiskScore     float64                    `json:"risk_score"`
		Summary       string                     `json:"summary"`
		Warnings      []string                   `json:"warnings"`
		AffectedBeads []correlation.AffectedBead `json:"affected_beads"`
	}{impact.Files, impact.RiskLevel, impact.RiskScore, impact.Summary, impact.Warnings,
		impact.AffectedBeads}, report.DataHash, v.scope, envelopeFull)
}

// triageReport is the history triage scores staleness with: bv's bounded
// report over the triage's issues, in bv's own type, which is what its
// scorer takes. The copy and the original share every JSON field name, so a
// round trip through JSON converts one to the other.
func (s *Session) triageReport(issues []model.Issue, limit int) (*bvcorrelation.HistoryReport, error) {
	entry, _, err := s.cachedHistoryReport(issues, correlation.CorrelatorOptions{Limit: limit}, false, false)
	if err != nil {
		return nil, err
	}
	entry.convertOnce.Do(func() {
		raw, err := json.Marshal(entry.report)
		if err != nil {
			entry.convertErr = err
			return
		}
		entry.converted = &bvcorrelation.HistoryReport{}
		entry.convertErr = json.Unmarshal(raw, entry.converted)
	})
	if entry.convertErr != nil {
		return nil, entry.convertErr
	}
	out := *entry.converted
	out.GeneratedAt = robotNow()
	return &out, nil
}

// feedbackStore opens the workspace's correlation feedback sidecar.
func (s *Session) feedbackStore() (*correlation.FeedbackStore, error) {
	place, err := s.historyPlace()
	if err != nil {
		s.mu.RLock()
		source := s.source
		s.mu.RUnlock()
		if source == "" {
			return nil, err
		}
		place.beadsDir = filepath.Dir(source)
	}
	store := correlation.NewFeedbackStore(place.beadsDir)
	if err := store.Load(); err != nil {
		return nil, err
	}
	return store, nil
}

// feedbackRequest is a verdict on one commit-to-bead link.
type feedbackRequest struct {
	SHA    string `json:"sha"`
	BeadID string `json:"bead_id"`
	By     string `json:"by"`
	Reason string `json:"reason"`
}

// correlationFeedback returns every recorded verdict and the accuracy stats:
// over a workspace, every member's, aggregated as bv's
// loadWorkspaceCorrelationFeedbackStats aggregates them (vbx-0o1z).
func (s *Session) correlationFeedback() ([]byte, error) {
	if s.isWorkspace() {
		all, stats, err := s.workspaceFeedback()
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]any{"feedback": all, "stats": stats})
	}
	store, err := s.feedbackStore()
	if err != nil {
		return nil, err
	}
	all := store.GetAll()
	if all == nil {
		all = []correlation.CorrelationFeedback{}
	}
	return json.Marshal(map[string]any{
		"feedback": all,
		"stats":    store.GetStats(),
	})
}

// recordFeedback confirms, rejects or ignores one link (an ignore carries no
// accuracy penalty, unlike a reject). The confidence recorded
// beside the verdict is the strategy's own, read from the report without
// feedback applied — bv's generateRawCorrelationReport — so a second verdict
// on the same link does not record the first one's pinned 1.0. Over a
// workspace the verdict is the bead's member's, keyed on its local id.
func (s *Session) recordFeedback(req []byte, verdict correlation.FeedbackType) ([]byte, error) {
	r, err := decodeRequired[feedbackRequest](req, fmt.Errorf("feedback requires \"sha\" and \"bead_id\""))
	if err != nil {
		return nil, err
	}
	if r.SHA == "" || r.BeadID == "" {
		return nil, fmt.Errorf("feedback requires a non-empty \"sha\" and \"bead_id\"")
	}
	if r.By == "" {
		r.By = "vbx"
	}

	store, storeID, _, err := s.feedbackTarget(r.BeadID)
	if err != nil {
		return nil, err
	}
	original := 0.0
	v := s.wholeView()
	if report, _, err := s.viewHistoryReport(v, v.issues,
		correlation.CorrelatorOptions{Limit: defaultHistoryLimit}, false, true); err == nil {
		for _, commit := range report.Histories[r.BeadID].Commits {
			if commit.SHA == r.SHA {
				original = commit.Confidence
			}
		}
	}

	switch verdict {
	case correlation.FeedbackReject:
		err = store.Reject(r.SHA, storeID, r.By, original, r.Reason)
	case correlation.FeedbackIgnore:
		err = store.Ignore(r.SHA, storeID, r.By, original, r.Reason)
	default:
		err = store.Confirm(r.SHA, storeID, r.By, original, r.Reason)
	}
	if err != nil {
		return nil, err
	}
	stats := store.GetStats()
	if s.isWorkspace() {
		if _, agg, aggErr := s.workspaceFeedback(); aggErr == nil {
			stats = agg
		}
	}
	return json.Marshal(map[string]any{
		"sha":           r.SHA,
		"bead_id":       r.BeadID,
		"type":          string(verdict),
		"by":            r.By,
		"reason":        r.Reason,
		"original_conf": original,
		"stats":         stats,
	})
}

// commitPatch renders one commit's diff, optionally narrowed to one file.
func (s *Session) commitPatch(req []byte) ([]byte, error) {
	r, err := decodeRequired[struct {
		SHA  string `json:"sha"`
		Path string `json:"path"`
	}](req, fmt.Errorf("commit_patch requires a \"sha\""))
	if err != nil {
		return nil, err
	}
	if r.SHA == "" {
		return nil, fmt.Errorf("commit_patch requires a non-empty \"sha\"")
	}

	s.mu.RLock()
	source := s.source
	s.mu.RUnlock()

	extractor, err := openObjectStore(source)
	if err != nil {
		return nil, err
	}
	text, err := extractor.patch(context.Background(), r.SHA, r.Path)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{
		"sha":   r.SHA,
		"path":  r.Path,
		"patch": text,
		"bytes": len(text),
	})
}

// titlesByID maps bead ids to titles.
func titlesByID(issues []model.Issue) map[string]string {
	out := make(map[string]string, len(issues))
	for _, issue := range issues {
		out[issue.ID] = issue.Title
	}
	return out
}

// dependencyGraph maps each bead to the beads it depends on, every type
// included, as bv's --robot-related builds it.
func dependencyGraph(issues []model.Issue) map[string][]string {
	out := make(map[string][]string, len(issues))
	for _, issue := range issues {
		for _, dep := range issue.Dependencies {
			if dep == nil {
				continue
			}
			out[issue.ID] = append(out[issue.ID], dep.DependsOnID)
		}
	}
	return out
}
