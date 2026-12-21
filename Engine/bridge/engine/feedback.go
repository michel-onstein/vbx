package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/loader"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// Triage feedback and the not-ready label-class: the two inputs bv 0.25's
// --robot-triage and --robot-next pass to ComputeTriageWithOptionsAndTime
// beyond the beads themselves (vbx-5ba).
//
// Feedback is `.beads/feedback.json`, written by `bv --feedback-accept` and
// `--feedback-ignore` — or vbx-cli's same flags, through the methods at the
// end of this file. bv's loadRobotFeedback reads it on every scoring
// surface — triage, next and priority — and applies its adjusted factor
// weights only once analysis.MinFeedbackSamples events exist, so one stray
// verdict cannot reorder a project. Below that the weights stay the defaults,
// but triage still reports the block with `applied: false`. A missing file
// and an unparseable one both mean "no feedback": bv swallows the error and
// scores with the defaults, and so does this.
//
// The session holds the parsed file rather than reading it per call, so what
// the app shows is what was loaded, and the reload gate fingerprints it: an
// edit to feedback.json changes no bead, so a gate on the bead hash alone
// would never pick it up. The file sits beside the bead data, in the
// directory the app's file watch already follows.

// feedbackDir is the directory whose feedback.json applies.
//
// For a single repository it is the data's own `.beads`. For a workspace bv
// 0.27 (workspaceFeedbackDirForContext) keeps it with the workspace
// configuration rather than in some member's `.beads`: the `.bv` directory
// the configuration sits in, from wherever the workspace was discovered.
func feedbackDir(source, kind string) string {
	if source == "" {
		return ""
	}
	if kind == "workspace" {
		return filepath.Dir(source)
	}
	// A data file outside a .beads directory has no feedback: the file's own
	// directory is somebody else's, as projectDir's is.
	if projectDirOf(source, kind) == "" {
		return ""
	}
	return filepath.Dir(source)
}

// readFeedback loads feedback.json from dir, returning the parsed data (nil
// when there is none to apply or report) and a fingerprint of what was on
// disk, so a reload can tell whether it changed.
func readFeedback(dir string) (*analysis.FeedbackData, string) {
	if dir == "" {
		return nil, ""
	}
	raw, err := os.ReadFile(filepath.Join(dir, analysis.FeedbackFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ""
	}
	if err != nil {
		return nil, "unreadable: " + err.Error()
	}
	sum := sha256.Sum256(raw)
	fingerprint := hex.EncodeToString(sum[:])

	// bv's own parser, for its normalisation: adjustments clamped to
	// [0.5, 2.0], unknown factor names ignored, stats recomputed from the
	// events rather than trusted from the file.
	fb, err := analysis.LoadFeedback(dir)
	if err != nil {
		return nil, fingerprint
	}
	return fb, fingerprint
}

// sessionFeedbackDir is the directory this session reads feedback from:
// feedbackDir for the source — or, for a FeedbackCommand session whose load
// failed, the beads directory bv resolved for the working directory.
func (s *Session) sessionFeedbackDir(source, kind string) string {
	if s.config.FeedbackCommand && (s.feedbackLoadErr != nil || s.feedbackCommandDirErr != nil) {
		return s.feedbackCommandDir
	}
	return feedbackDir(source, kind)
}

// refreshFeedback re-reads the feedback for source and reports whether it
// differs from what the session held.
func (s *Session) refreshFeedback(source, kind string) bool {
	fb, fingerprint := readFeedback(s.sessionFeedbackDir(source, kind))
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := fingerprint != s.feedbackFingerprint
	s.feedback, s.feedbackFingerprint = fb, fingerprint
	return changed
}

// feedbackWeights is the factor weights triage scores with: the feedback's,
// once there are enough samples to apply them, and otherwise nil — bv's
// "use the defaults".
func (s *Session) feedbackWeights() *analysis.Weights {
	s.mu.RLock()
	fb := s.feedback
	s.mu.RUnlock()
	if fb == nil || !fb.Applies() {
		return nil
	}
	w := fb.Weights()
	return &w
}

// feedbackBlock is triage's top-level `feedback` report, absent unless at
// least one verdict has been recorded — bv omits it for an empty history
// rather than reporting zero events.
func (s *Session) feedbackBlock() *analysis.FeedbackJSON {
	s.mu.RLock()
	fb := s.feedback
	s.mu.RUnlock()
	if fb == nil || len(fb.Events) == 0 {
		return nil
	}
	block := fb.ToJSON()
	return &block
}

// triageRequest is what triage and next accept: bv's --label scope, its
// --robot-not-ready-labels value, as written, and its --graph-root, which
// ranks only the subgraph rooted at that bead (bv-140).
type triageRequest struct {
	scopeRequest
	NotReadyLabels string `json:"not_ready_labels"`
	GraphRoot      string `json:"graph_root"`
	// IncludeInactive is bv's --robot-include-inactive: by default triage and
	// next rank only what can be worked now — ready, leaf beads — and this
	// adds the planning diagnostics (blocked, parked, container epics).
	IncludeInactive bool `json:"include_inactive"`
	// MaxResults is bv's --robot-max-results for triage: how many
	// recommendations to rank, and the cap on the top picks. Zero is bv's
	// default of ten.
	MaxResults int `json:"max_results"`
	// Brief is bv's --brief (#183): the compact triage payload, only the
	// decision fields of each recommendation.
	Brief bool `json:"brief"`
	// GroupByTrack and GroupByLabel are bv's --robot-triage-by-track and
	// --robot-triage-by-label: the same triage, with its recommendations also
	// grouped by execution track or by label.
	GroupByTrack bool `json:"group_by_track"`
	GroupByLabel bool `json:"group_by_label"`
	// HistoryTimeoutMs is bv's --robot-history-timeout-ms: the budget of the
	// git-history walk, zero for unbounded. Absent is bv's unset (-1): the
	// default of ten seconds.
	HistoryTimeoutMs *int `json:"history_timeout_ms"`
}

func parseTriageRequest(req []byte) (triageRequest, error) {
	return decode[triageRequest](req)
}

// notReadyLabels splits bv's comma-separated not-ready label-class: trimmed,
// empty entries dropped, nil when nothing is left — which disables the gate.
// Matching against bead labels is case-insensitive, and bv's analysis layer
// does it, so the labels are kept as written. The CLI resolves the flag
// against BV_ROBOT_NOT_READY_LABELS before it gets here, as bv's
// resolveNotReadyLabels does.
func notReadyLabels(raw string) []string {
	var labels []string
	for _, part := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			labels = append(labels, trimmed)
		}
	}
	return labels
}

// ---- recording feedback (vbx-rt3) ------------------------------------------
//
// bv's --feedback-accept, --feedback-ignore, --feedback-reset and
// --feedback-show, as engine methods. Every one goes through bv's exported
// FeedbackData — LoadFeedback, RecordFeedback, Reset, Save, ToJSON, Summary —
// so the smoothing, the clamping and the file format are bv's, not a copy.
//
// Each returns the structured state and `message`, the exact text bv prints
// on stdout for the same flag, so vbx-cli prints that rather than composing
// its own. An error's text is likewise bv's stderr line. bv stamps the event,
// the adjustments and updated_at from the wall clock (time.Now, not
// SOURCE_DATE_EPOCH); so does this, because those are bv's functions.
//
// A write does not refresh the session's own copy of the feedback. The file
// sits in the directory the app's watch follows, so the write is picked up by
// the reload that follows it, which reports `changed` — exactly the path an
// edit by `bv --feedback-accept` from a terminal takes. Refreshing here would
// make that reload see an unchanged fingerprint and leave the app's triage
// stale.

// triageFeedbackResult is what every feedback method returns.
type triageFeedbackResult struct {
	// Feedback is the state after the operation, as --feedback-show reports
	// it.
	Feedback analysis.FeedbackJSON `json:"feedback"`
	// Message is bv's stdout for the same flag, without the final newline.
	Message string `json:"message"`
	// Path is the feedback.json the operation read and, for a write, wrote.
	Path string `json:"path"`

	// Set by accept and ignore only.
	IssueID string   `json:"issue_id,omitempty"`
	Action  string   `json:"action,omitempty"`
	Score   *float64 `json:"score,omitempty"`
}

// loadSessionFeedback is bv's LoadFeedback over the directory this session
// reads feedback from (sessionFeedbackDir): the defaults when there is no
// file, and an error — not the defaults, as the read path uses — when the
// file cannot be parsed, so a write never silently replaces a file it could
// not read.
func (s *Session) loadSessionFeedback() (*analysis.FeedbackData, string, error) {
	if s.feedbackCommandDirErr != nil {
		return nil, "", fmt.Errorf("Error getting beads directory: %w", s.feedbackCommandDirErr)
	}
	s.mu.RLock()
	source, kind := s.source, s.kind
	s.mu.RUnlock()
	dir := s.sessionFeedbackDir(source, kind)
	if dir == "" {
		return nil, "", fmt.Errorf("session has no source")
	}
	fb, err := analysis.LoadFeedback(dir)
	if err != nil {
		return nil, "", fmt.Errorf("Error loading feedback: %w", err)
	}
	return fb, dir, nil
}

func feedbackResult(fb *analysis.FeedbackData, dir, message string) triageFeedbackResult {
	return triageFeedbackResult{
		Feedback: fb.ToJSON(),
		Message:  message,
		Path:     filepath.Join(dir, analysis.FeedbackFile),
	}
}

// triageFeedbackShow is --feedback-show. It writes nothing.
func (s *Session) triageFeedbackShow() ([]byte, error) {
	fb, dir, err := s.loadSessionFeedback()
	if err != nil {
		return nil, err
	}
	// bv prints the block with json.MarshalIndent, two spaces.
	text, err := json.MarshalIndent(fb.ToJSON(), "", "  ")
	if err != nil {
		return nil, err
	}
	return json.Marshal(feedbackResult(fb, dir, string(text)))
}

// triageFeedbackReset is --feedback-reset: every verdict dropped and every
// adjustment back to 1, written to the file — which stays, as bv leaves it.
func (s *Session) triageFeedbackReset() ([]byte, error) {
	s.feedbackWriteMu.Lock()
	defer s.feedbackWriteMu.Unlock()

	fb, dir, err := s.loadSessionFeedback()
	if err != nil {
		return nil, err
	}
	fb.Reset()
	if err := s.saveFeedback(fb, dir); err != nil {
		return nil, fmt.Errorf("Error saving feedback: %w", err)
	}
	return json.Marshal(feedbackResult(fb, dir, "Feedback data reset to defaults."))
}

// triageFeedbackRecordRequest names the bead and the verdict.
type triageFeedbackRecordRequest struct {
	ID     string `json:"id"`
	Action string `json:"action"`
}

// triageFeedbackRecord is --feedback-accept and --feedback-ignore.
//
// The verdict carries the bead's impact score and breakdown at the pinned
// clock, scored with the feedback weights once the file on disk has enough
// samples to apply them, as bv 0.27 does (0.26 scored with the defaults). A
// bead outside the analysis set, an unknown id or a tombstone, is bv's "Issue
// not found"; a closed bead is found but has no impact score, so it is
// recorded at zero, as bv records it. In a workspace a bead may also be named
// by its member-local id, when that names exactly one.
func (s *Session) triageFeedbackRecord(req []byte) ([]byte, error) {
	var r triageFeedbackRecordRequest
	if err := decodeInto(req, &r); err != nil {
		return nil, err
	}
	if r.ID == "" {
		return nil, fmt.Errorf("feedback requires an \"id\"")
	}
	if r.Action != "accept" && r.Action != "ignore" {
		return nil, fmt.Errorf("invalid action: %s (must be 'accept' or 'ignore')", r.Action)
	}

	// bv reads the feedback file before it loads issues, so a file it cannot
	// parse is the error even for a bead that does not exist; then a load
	// that failed; then the bead.
	if _, _, err := s.loadSessionFeedback(); err != nil {
		return nil, err
	}
	if s.feedbackLoadErr != nil {
		return nil, fmt.Errorf("Error loading issues: %w", s.feedbackLoadErr)
	}
	issues, an, stats := s.snapshot()
	if an == nil || stats == nil {
		return nil, fmt.Errorf("session has no analyzer")
	}
	id := r.ID
	if !slices.ContainsFunc(issues, func(issue model.Issue) bool { return issue.ID == id }) {
		local, found := uniqueLocalID(issues, id)
		if !found || s.workspaceSource() == "" {
			return nil, fmt.Errorf("Issue not found: %s", r.ID)
		}
		id = local
	}

	s.feedbackWriteMu.Lock()
	defer s.feedbackWriteMu.Unlock()

	fb, dir, err := s.loadSessionFeedback()
	if err != nil {
		return nil, err
	}

	// bv's scores include the Phase-2 metrics, which it computes
	// synchronously. Wait before taking the clock, never while holding it.
	// The session analyzer is shared with every other call, so the weights
	// hold only for this computation, under the same lock priority takes.
	stats.WaitForPhase2()
	release := s.pinClock(an)
	scoring := an.CaptureScoring()
	if fb.Applies() {
		an.SetWeights(fb.Weights())
	}
	scores := an.ComputeImpactScoresFromStats(stats, an.Now())
	an.RestoreScoring(scoring)
	release()

	var score float64
	var breakdown analysis.ScoreBreakdown
	for _, candidate := range scores {
		if candidate.IssueID == id {
			score, breakdown = candidate.Score, candidate.Breakdown
			break
		}
	}

	if err := fb.RecordFeedback(id, r.Action, score, breakdown); err != nil {
		return nil, fmt.Errorf("Error recording feedback: %w", err)
	}
	if err := s.saveFeedback(fb, dir); err != nil {
		return nil, fmt.Errorf("Error saving feedback: %w", err)
	}

	result := feedbackResult(fb, dir, fmt.Sprintf(
		"Recorded %s feedback for %s (score: %.3f)\n%s", r.Action, id, score, fb.Summary()))
	result.IssueID, result.Action, result.Score = id, r.Action, &score
	return json.Marshal(result)
}

// workspaceSource is the workspace configuration the session loaded, empty
// for a single repository.
func (s *Session) workspaceSource() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.workspacePath
}

// uniqueLocalID is bv's workspace fallback: a verdict may name a bead by the
// id it has in its own repository, when exactly one bead has it.
func uniqueLocalID(issues []model.Issue, local string) (string, bool) {
	found := ""
	for _, issue := range issues {
		if issue.Origin == nil || strings.TrimSpace(issue.Origin.LocalID) != local {
			continue
		}
		if found != "" {
			return "", false
		}
		found = issue.ID
	}
	return found, found != ""
}

// saveFeedback writes feedback.json, and for a workspace — whose `.bv`
// directory may not exist yet — creates it and keeps it out of the project's
// version control, as bv does before a write.
func (s *Session) saveFeedback(fb *analysis.FeedbackData, dir string) error {
	if s.workspaceSource() != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		_ = loader.EnsureBVIgnored(filepath.Dir(dir))
	}
	return fb.Save(dir)
}

// ---- bv's feedback commands (vbx-v1t) ---------------------------------------
//
// bv 0.27.0 answers its four feedback flags after workspace discovery, so a
// workspace root with no `.beads` is the workspace — its feedback.json is the
// one in `.bv`, and a verdict is scored over its members' beads, exactly as
// a robot command there is. (bv 0.26 answered before discovery and read the
// root's own, absent, `.beads`.) Where nothing loads — no `.beads`, no
// workspace — bv still answers show and reset from the beads directory
// loader.GetBeadsDir resolves, and fails a verdict with the load's error.

// openForFeedback prepares a FeedbackCommand session. It never fails: bv's
// show and reset need only the directory, so a load that fails is kept for a
// verdict to report, and a directory that cannot be resolved is reported by
// whichever command runs.
func (s *Session) openForFeedback() {
	err := s.load()
	if err == nil {
		return
	}
	s.feedbackCommandDir, s.feedbackCommandDirErr = bvFeedbackBeadsDir(s.config.Path)
	if s.feedbackCommandDirErr != nil {
		return
	}
	s.feedbackLoadErr = bvLoadIssuesError(s.feedbackCommandDir, err)
	s.mu.Lock()
	s.loadStderr = nil
	s.mu.Unlock()
}

// bvFeedbackBeadsDir is the directory bv reads and writes feedback.json in:
// loader.GetBeadsDir over the working directory — BEADS_DB or BEADS_DIR when
// set, else `.beads` there, else at the root of the checkout it sits in —
// returned even when it does not exist. vbx-cli's --path stands in for the
// working directory; a `.beads` directory or a data file named directly,
// which bv cannot be given, is its own directory.
func bvFeedbackBeadsDir(path string) (string, error) {
	if path == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", fmt.Errorf("failed to get current working directory: %w", err)
		}
		path = wd
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(abs); err == nil && !info.IsDir() {
		return filepath.Dir(abs), nil
	}
	if filepath.Base(abs) == ".beads" {
		return abs, nil
	}
	return loader.GetBeadsDir(abs)
}

// bvLoadIssuesError is the error bv's datasource.LoadIssues reports for a
// load vbx could not make. When every candidate source fails, bv falls back
// to its legacy JSONL loader, which fails first on finding the file —
// "failed to read beads directory: open …: no such file or directory" for a
// directory that is not there. When the file is found the failure is in the
// data, and vbx's own error says which.
func bvLoadIssuesError(beadsDir string, err error) error {
	if _, findErr := loader.FindJSONLPath(beadsDir); findErr != nil {
		return findErr
	}
	return err
}
