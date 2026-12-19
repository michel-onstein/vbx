package engine

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	"github.com/qjam/vbx/engine/correlation"
)

// annotateReadiness is bv v0.30.0's annotateIssueReadinessAndActions
// (cmd/bv/robot_registry.go): the readiness fields a robot row carries beside
// its bead — whether it can be claimed, whether a not-ready label withholds
// it, and the authority-gated actions that go with it.
//
//   - claimable needs the present (a bead read at a revision is never
//     claimable), proven claim authority, a bead still open, and the
//     readiness index's own verdict.
//   - not_ready is the readiness index's label-class mark, on a bead that is
//     live work: not closed, a tombstone, a template, pinned or ephemeral.
//   - actions are the bead's own, and only the present's: while claims are
//     unproven the claim command is dropped, and nothing is offered at all
//     for a bead with no origin.
func annotateReadiness(
	issue model.Issue, readiness *model.ReadinessIndex, now time.Time, historical, claimsProven bool,
) (claimable, notReady bool, actions *model.IssueActions) {
	closed := issue.Status.IsClosed() || issue.Status.IsTombstone()
	notReady = !closed && !issue.IsTemplate && !issue.Pinned &&
		issue.Status != model.StatusPinned && !issue.Ephemeral &&
		readiness != nil && readiness.IsNotReady(issue.ID)
	claimable = !historical && claimsProven && !closed && readiness != nil && readiness.Claimable(issue.ID, now)
	if !historical && issue.Origin != nil {
		offered := issue.Actions(claimable)
		if !claimsProven {
			offered.Claim = nil
		}
		if offered.Claim != nil || offered.Show != nil {
			actions = &offered
		}
	}
	return claimable, notReady, actions
}

// readinessWithLabels is the session's readiness index with bv's opt-in
// not-ready label-class (--robot-not-ready-labels) added. A blank list
// changes nothing.
func (s *Session) readinessWithLabels(raw string) *model.ReadinessIndex {
	return s.readinessIndex().AddNotReadyLabels(notReadyLabels(raw))
}

// readinessAnnotator is annotateReadiness over one view's beads, with bv's
// opt-in not-ready label-class (--robot-not-ready-labels) added: the
// closure bv v0.30.0's history handlers build from resolveHandlerReadiness
// and buildGraphIssueMap. A bead the view does not hold reports false.
func (s *Session) readinessAnnotator(
	v robotView, rawLabels string,
) func(id string) (claimable, notReady bool, actions *model.IssueActions, ok bool) {
	readiness := s.readinessWithLabels(rawLabels)
	byID := make(map[string]model.Issue, len(v.issues))
	for _, issue := range v.issues {
		byID[issue.ID] = issue
	}
	historical := v.asOf != nil
	claimsProven := s.claimsProven()
	now := robotNow()
	return func(id string) (bool, bool, *model.IssueActions, bool) {
		issue, found := byID[id]
		if !found {
			return false, false, nil, false
		}
		claimable, notReady, actions := annotateReadiness(issue, readiness, now, historical, claimsProven)
		return claimable, notReady, actions, true
	}
}

// attachPriorityRecommendationAction is bv v0.30.0's function of the same
// name (cmd/bv/robot_registry.go): it binds an authority-verified
// set-priority command to a recommendation whose suggested priority differs
// from the current one, or says why none is offered. The gates run in bv's
// order: an inactive or withheld bead, a historical snapshot, then unproven
// claim authority. Without a live origin (the app, always) the issue's own
// reason is carried.
func attachPriorityRecommendationAction(
	rec *analysis.PriorityRecommendation, issue model.Issue, found, historical, claimsProven bool,
) {
	if rec == nil || rec.SuggestedPriority == rec.CurrentPriority || !found {
		return
	}
	withhold := func(reason string) {
		rec.Action = nil
		rec.ActionCommand = ""
		rec.ActionUnavailableReason = reason
	}
	switch {
	case issue.Status.IsClosed() || issue.Status.IsTombstone() || issue.IsTemplate ||
		issue.Pinned || issue.Status == model.StatusPinned || issue.Ephemeral:
		withhold("issue is inactive or withheld")
	case historical:
		withhold("historical snapshot is read-only")
	case !claimsProven:
		withhold("source authority is incomplete or stale")
	default:
		cmd, reason := issue.MutationAction(model.MutationSetPriority, nil, strconv.Itoa(rec.SuggestedPriority))
		if cmd != nil {
			rec.Action = cmd
			rec.ActionCommand = cmd.Shell
			rec.ActionUnavailableReason = ""
		} else {
			withhold(reason)
		}
	}
}

// correlationWorkspacePrefix is bv's formatCorrelationWorkspacePrefix: the
// `--workspace=<file> ` a feedback command needs to find a workspace's beads,
// empty for a single repository. ok is false when the workspace's path would
// need a control character quoted, which bv refuses to print.
func (s *Session) correlationWorkspacePrefix() (prefix string, ok bool) {
	s.mu.RLock()
	source, kind := s.source, s.kind
	s.mu.RUnlock()
	if kind != "workspace" {
		return "", true
	}
	source = strings.TrimSpace(source)
	if source == "" || hasControlChars(source) {
		return "", false
	}
	return "--workspace=" + shellQuoteWord(source) + " ", true
}

// annotateOrphanProbableBeads is bv v0.30.0's function of the same name: each
// probable bead of an orphan candidate carries the command that confirms the
// link — only for the present, only when claims are proven, and only for a
// commit and bead id that are safe to print on a command line.
func (s *Session) annotateOrphanProbableBeads(sha string, probable []correlation.ProbableBead, historical bool) {
	if historical || !s.claimsProven() || sha == "" || !isSafeDepCLIArg(sha) {
		return
	}
	prefix, ok := s.correlationWorkspacePrefix()
	if !ok {
		return
	}
	for i := range probable {
		id := strings.TrimSpace(probable[i].BeadID)
		if id == "" || !isSafeDepCLIArg(id) {
			continue
		}
		probable[i].ConfirmCommand = fmt.Sprintf(
			"bv %s--robot-confirm-correlation %s", prefix, shellQuoteWord(sha+":"+id))
	}
}

// hasControlChars is bv's: a C0 or C1 control character, or DEL.
func hasControlChars(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			return true
		}
	}
	return false
}

// isSafeDepCLIArg is bv's: a non-empty word that cannot be read as a flag and
// holds no control character.
func isSafeDepCLIArg(s string) bool {
	return s != "" && !strings.HasPrefix(s, "-") && !hasControlChars(s)
}

// shellQuoteWord is bv's: the word as it is when it holds only characters a
// shell leaves alone, single-quoted otherwise.
func shellQuoteWord(word string) string {
	if word == "" {
		return "''"
	}
	if strings.IndexFunc(word, func(r rune) bool {
		return !(r == '-' || r == '_' || r == '=' || r == '/' || r == '.' || r == ':' || r == ',' ||
			(r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z'))
	}) < 0 {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", "'\\''") + "'"
}
