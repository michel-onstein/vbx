package engine

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/qjam/vbx/engine/correlation"
)

// robotCorrelationRequest is bv's `--robot-ignore-correlation SHA:ID`, with its
// `--correlation-by` and `--correlation-reason` modifiers.
type robotCorrelationRequest struct {
	Arg    string `json:"arg"`
	By     string `json:"by"`
	Reason string `json:"reason"`
}

// robotCorrelationIgnore is bv's handleRobotCorrelationFeedback for the
// ignore verdict (bv 0.27): the link is recorded without an accuracy
// penalty, and the result is bv's own map under its robot envelope. The
// commit may be named by a prefix, as in bv, and must already be one of the
// bead's correlated commits — only a confirmation may name a commit the
// report has not linked.
func (s *Session) robotCorrelationIgnore(req []byte) ([]byte, error) {
	out, err := s.ignoreCorrelation(req)
	var reported reportedError
	if err != nil && !errors.As(err, &reported) {
		// bv's dispatcher names the flag in front of any error its handler
		// returns, except one it has already printed itself.
		return nil, fmt.Errorf("Error handling --robot-ignore-correlation: %w", err)
	}
	return out, err
}

// reportedError is a failure bv prints as a bare line of its own and exits 1
// on, which its dispatcher does not wrap.
type reportedError struct{ error }

func (s *Session) ignoreCorrelation(req []byte) ([]byte, error) {
	r, err := decodeRequired[robotCorrelationRequest](req, fmt.Errorf("--robot-ignore-correlation requires SHA:beadID"))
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

	by := strings.TrimSpace(r.By)
	if by == "" {
		by = "cli"
	}
	if err := store.Ignore(target.SHA, beadID, by, target.Confidence, r.Reason); err != nil {
		return nil, fmt.Errorf("saving feedback: %w", err)
	}
	return s.envelope(map[string]any{
		"status":    "ignored",
		"commit":    target.SHA,
		"bead":      beadID,
		"by":        by,
		"reason":    r.Reason,
		"orig_conf": target.Confidence,
	}, report.DataHash, v.scope, envelopeFull)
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
