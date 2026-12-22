package engine

import (
	"errors"
	"fmt"
	"github.com/qjam/vbx/engine/objgit"
	"path/filepath"
	"sort"
	"strings"

	"github.com/qjam/vbx/engine/correlation"
)

// robotCorrelationRequest is bv's `--robot-{ignore,confirm,reject,explain}-correlation
// SHA:ID`, with its
// `--correlation-by` and `--correlation-reason` modifiers.
type robotCorrelationRequest struct {
	Arg    string `json:"arg"`
	By     string `json:"by"`
	Reason string `json:"reason"`
}

// robotCorrelationVerdict is bv's handleRobotCorrelationFeedback (bv 0.27): a
// verdict is recorded on one link and the result is bv's own map under its
// robot envelope. The commit may be named by a prefix, as in bv, and must
// already be one of the bead's correlated commits — only a confirmation may
// name a commit the report has not linked, which is then resolved in the
// repository and recorded at confidence 0.
func (s *Session) robotCorrelationVerdict(req []byte, verdict correlation.FeedbackType) ([]byte, error) {
	flag := "--robot-" + map[correlation.FeedbackType]string{
		correlation.FeedbackConfirm: "confirm",
		correlation.FeedbackReject:  "reject",
		correlation.FeedbackIgnore:  "ignore",
	}[verdict] + "-correlation"
	out, err := s.correlationVerdict(req, verdict, flag)
	return out, dispatchedError(flag, err)
}

// dispatchedError is bv's dispatcher naming the flag in front of any error its
// handler returns, except one it has already printed itself.
func dispatchedError(flag string, err error) error {
	var reported reportedError
	if err != nil && !errors.As(err, &reported) {
		return fmt.Errorf("Error handling %s: %w", flag, err)
	}
	return err
}

// reportedError is a failure bv prints as a bare line of its own and exits 1
// on, which its dispatcher does not wrap.
type reportedError struct{ error }

func (s *Session) correlationVerdict(req []byte, verdict correlation.FeedbackType, flag string) ([]byte, error) {
	r, err := decodeRequired[robotCorrelationRequest](req, fmt.Errorf("%s requires SHA:beadID", flag))
	if err != nil {
		return nil, err
	}
	sha, beadID, err := parseCorrelationArg(r.Arg)
	if err != nil {
		return nil, err
	}

	v := s.wholeView()
	if !s.correlationTargetKnown(beadID) {
		return nil, reportedError{fmt.Errorf("Bead not found: %s", beadID)}
	}
	store, storeID, repoPath, err := s.feedbackTarget(beadID)
	if err != nil {
		return nil, err
	}
	report, _, err := s.viewHistoryReport(v, v.issues,
		correlation.CorrelatorOptions{BeadID: beadID}, false, true)
	if err != nil {
		return nil, fmt.Errorf("generating report: %w", err)
	}
	history, ok := report.Histories[beadID]
	if !ok {
		return nil, reportedError{fmt.Errorf("Bead not found: %s", beadID)}
	}
	target, err := resolveCorrelatedCommit(history.Commits, sha)
	if err != nil {
		return nil, err
	}
	var commit string
	var original float64
	if target != nil {
		commit, original = target.SHA, target.Confidence
	} else {
		if verdict != correlation.FeedbackConfirm {
			return nil, reportedError{fmt.Errorf("Commit %s not found in bead %s correlations", sha, beadID)}
		}
		resolved, resolveErr := resolveRepositoryCommit(repoPath, sha)
		if resolveErr != nil {
			return nil, reportedError{fmt.Errorf("Commit %s not found in bead %s correlations or repository: %v", sha, beadID, resolveErr)}
		}
		commit = resolved
	}

	by := strings.TrimSpace(r.By)
	if by == "" {
		by = "cli"
	}
	switch verdict {
	case correlation.FeedbackReject:
		err = store.Reject(commit, storeID, by, original, r.Reason)
	case correlation.FeedbackIgnore:
		err = store.Ignore(commit, storeID, by, original, r.Reason)
	default:
		err = store.Confirm(commit, storeID, by, original, r.Reason)
	}
	if err != nil {
		return nil, fmt.Errorf("saving feedback: %w", err)
	}
	status := map[correlation.FeedbackType]string{
		correlation.FeedbackConfirm: "confirmed",
		correlation.FeedbackReject:  "rejected",
		correlation.FeedbackIgnore:  "ignored",
	}[verdict]
	return s.envelope(map[string]any{
		"status":    status,
		"commit":    commit,
		"bead":      beadID,
		"by":        by,
		"reason":    r.Reason,
		"orig_conf": original,
	}, report.DataHash, v.scope, envelopeFull)
}

// robotCorrelationExplain is bv's handleRobotExplainCorrelation: why a commit
// is linked to a bead, scored from the strategy's own report (a rejected pair
// is absent from the feedback-applied one) with the stored verdict, if any.
func (s *Session) robotCorrelationExplain(req []byte) ([]byte, error) {
	const flag = "--robot-explain-correlation"
	out, err := s.explainCorrelation(req, flag)
	return out, dispatchedError(flag, err)
}

func (s *Session) explainCorrelation(req []byte, flag string) ([]byte, error) {
	r, err := decodeRequired[robotCorrelationRequest](req, fmt.Errorf("%s requires SHA:beadID", flag))
	if err != nil {
		return nil, err
	}
	sha, beadID, err := parseCorrelationArg(r.Arg)
	if err != nil {
		return nil, err
	}
	v := s.wholeView()
	if !s.correlationTargetKnown(beadID) {
		return nil, reportedError{fmt.Errorf("Bead not found: %s", beadID)}
	}
	store, storeID, _, err := s.feedbackTarget(beadID)
	if err != nil {
		return nil, err
	}
	report, _, err := s.viewHistoryReport(v, v.issues,
		correlation.CorrelatorOptions{BeadID: beadID}, false, true)
	if err != nil {
		return nil, fmt.Errorf("generating report: %w", err)
	}
	history, ok := report.Histories[beadID]
	if !ok {
		return nil, reportedError{fmt.Errorf("Bead not found: %s", beadID)}
	}
	target, err := resolveCorrelatedCommit(history.Commits, sha)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, reportedError{fmt.Errorf("Commit %s not found in bead %s correlations", sha, beadID)}
	}
	explanation := correlation.NewScorer().BuildExplanation(*target, beadID)
	if fb, ok := store.Get(target.SHA, storeID); ok {
		fb.BeadID = beadID
		explanation.Feedback = &fb
		explanation.Recommendation = describeCorrelationFeedback(fb)
	}
	return s.envelope(explanation, report.DataHash, v.scope, envelopeFull)
}

// describeCorrelationFeedback is bv's: the stored verdict as the explanation's
// recommendation.
func describeCorrelationFeedback(fb correlation.CorrelationFeedback) string {
	verb := string(fb.Type)
	switch fb.Type {
	case correlation.FeedbackConfirm:
		verb = "confirmed"
	case correlation.FeedbackReject:
		verb = "rejected"
	case correlation.FeedbackIgnore:
		verb = "ignored"
	}
	out := verb + " by feedback"
	if by := strings.TrimSpace(fb.FeedbackBy); by != "" {
		out += " (" + by + ")"
	}
	if reason := strings.TrimSpace(fb.Reason); reason != "" {
		out += ": " + reason
	}
	return out
}

// resolveRepositoryCommit is bv's correlation.ResolveCommitInRepo for a
// confirmation: the full hash of the one commit the revision names, read from
// the object store of the repository holding path (the sandbox cannot spawn git, and objgit does not answer
// that function's `rev-parse --verify` and `show --numstat` command line).
// Only the hash is needed, since an unlinked commit is recorded at confidence
// 0. A revision that is a range, tree or blob is refused, as git's
// `--verify <rev>^{commit}` refuses it.
func resolveRepositoryCommit(path, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if strings.HasPrefix(ref, "-") {
		return "", fmt.Errorf("invalid commit ref %q", ref)
	}
	extractor, err := openObjectStore(path)
	if err != nil {
		return "", err
	}
	h, err := objgit.ResolveCommit(extractor.repo, ref)
	if err != nil {
		// What bv prints is the exit of its rev-parse, which carries no more.
		return "", fmt.Errorf("commit %s not found in git repository: exit status 1", ref)
	}
	return h.String(), nil
}

// feedbackTarget is the correlation feedback store a verdict on a link to
// beadID is read from and written to, the id the store keys it on, and a path
// whose repository resolves a commit the report has not linked. Over a
// workspace that is the bead's member: its own store, its local id and its
// repository (workspaceFeedbackTarget); otherwise the session's.
func (s *Session) feedbackTarget(beadID string) (*correlation.FeedbackStore, string, string, error) {
	if s.isWorkspace() {
		store, local, root, err := s.workspaceFeedbackTarget(beadID)
		// openObjectStore opens the repository holding the path's directory.
		return store, local, filepath.Join(root, ".git"), err
	}
	store, err := s.feedbackStore()
	s.mu.RLock()
	source := s.source
	s.mu.RUnlock()
	return store, beadID, source, err
}

// correlationTargetKnown is the check before a verdict or an explanation
// looks for its bead. Outside a workspace a bead the analysis set lacks has no
// history to find, so it is not found at once. Over a workspace bv goes on to
// the member whose prefix begins the id — a deleted bead's commits still name
// it there — and fails only when no member's does, so nothing is decided here.
func (s *Session) correlationTargetKnown(beadID string) bool {
	return s.isWorkspace() || s.hasBead(beadID)
}

// hasBead reports whether the analysis set holds the bead.
func (s *Session) hasBead(id string) bool {
	issues, _, _ := s.snapshot()
	for _, issue := range issues {
		if issue.ID == id {
			return true
		}
	}
	return false
}

// parseCorrelationArg is bv's: "SHA:beadID", both halves non-empty.
func parseCorrelationArg(arg string) (string, string, error) {
	parts := strings.SplitN(strings.TrimSpace(arg), ":", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("expected format: SHA:beadID, got: %q", arg)
	}
	sha := strings.TrimSpace(parts[0])
	beadID := strings.TrimSpace(parts[1])
	if sha == "" || beadID == "" {
		return "", "", fmt.Errorf("expected non-empty SHA and bead ID in format SHA:beadID, got: %q", arg)
	}
	return sha, beadID, nil
}

// resolveCorrelatedCommit is bv's: an exact SHA, else a unique short or
// prefix match; nil when nothing matches, an error when a prefix is ambiguous.
func resolveCorrelatedCommit(commits []correlation.CorrelatedCommit, sha string) (*correlation.CorrelatedCommit, error) {
	sha = strings.ToLower(strings.TrimSpace(sha))
	if sha == "" {
		return nil, fmt.Errorf("commit SHA is required")
	}
	var matches []int
	seen := make(map[string]bool)
	for i := range commits {
		full := strings.ToLower(commits[i].SHA)
		if full == sha {
			return &commits[i], nil
		}
		short := strings.ToLower(commits[i].ShortSHA)
		if (short == sha || strings.HasPrefix(full, sha)) && !seen[full] {
			matches = append(matches, i)
			seen[full] = true
		}
	}
	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return &commits[matches[0]], nil
	}
	shas := make([]string, len(matches))
	for i, m := range matches {
		shas[i] = commits[m].SHA
	}
	sort.Strings(shas)
	return nil, fmt.Errorf("ambiguous commit SHA prefix %q matches %d commits: %s", sha, len(shas), strings.Join(shas, ", "))
}
