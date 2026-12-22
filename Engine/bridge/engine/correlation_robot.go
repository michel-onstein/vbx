package engine

import (
	"errors"
	"fmt"
	"github.com/qjam/vbx/engine/objgit"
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
	if err := s.refuseWorkspaceCorrelationFeedback(); err != nil {
		return nil, err
	}
	r, err := decodeRequired[robotCorrelationRequest](req, fmt.Errorf("%s requires SHA:beadID", flag))
	if err != nil {
		return nil, err
	}
	sha, beadID, err := parseCorrelationArg(r.Arg)
	if err != nil {
		return nil, err
	}

	v := s.wholeView()
	if !s.hasBead(beadID) {
		return nil, reportedError{fmt.Errorf("Bead not found: %s", beadID)}
	}
	store, err := s.feedbackStore()
	if err != nil {
		return nil, err
	}
	report, _, err := s.historyReport(v.issues,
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
		resolved, resolveErr := s.resolveRepositoryCommit(sha)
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
		err = store.Reject(commit, beadID, by, original, r.Reason)
	case correlation.FeedbackIgnore:
		err = store.Ignore(commit, beadID, by, original, r.Reason)
	default:
		err = store.Confirm(commit, beadID, by, original, r.Reason)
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
	if err := s.refuseWorkspaceCorrelationFeedback(); err != nil {
		return nil, err
	}
	r, err := decodeRequired[robotCorrelationRequest](req, fmt.Errorf("%s requires SHA:beadID", flag))
	if err != nil {
		return nil, err
	}
	sha, beadID, err := parseCorrelationArg(r.Arg)
	if err != nil {
		return nil, err
	}
	v := s.wholeView()
	if !s.hasBead(beadID) {
		return nil, reportedError{fmt.Errorf("Bead not found: %s", beadID)}
	}
	store, err := s.feedbackStore()
	if err != nil {
		return nil, err
	}
	report, _, err := s.historyReport(v.issues,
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
	if fb, ok := store.Get(target.SHA, beadID); ok {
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
// the object store (the sandbox cannot spawn git, and objgit does not answer
// that function's `rev-parse --verify` and `show --numstat` command line).
// Only the hash is needed, since an unlinked commit is recorded at confidence
// 0. A revision that is a range, tree or blob is refused, as git's
// `--verify <rev>^{commit}` refuses it.
func (s *Session) resolveRepositoryCommit(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if strings.HasPrefix(ref, "-") {
		return "", fmt.Errorf("invalid commit ref %q", ref)
	}
	s.mu.RLock()
	source := s.source
	s.mu.RUnlock()
	extractor, err := openObjectStore(source)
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
