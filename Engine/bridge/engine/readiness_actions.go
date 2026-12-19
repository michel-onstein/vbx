package engine

import (
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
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
