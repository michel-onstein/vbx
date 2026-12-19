package engine

import (
	"strings"
	"testing"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/drift"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	"github.com/qjam/vbx/engine/correlation"
)

// The tracker actions bv v0.30.0 attaches to --robot-priority, --robot-alerts,
// --robot-diff and --robot-orphans, and the gates that withhold them.

func priorityRec() analysis.PriorityRecommendation {
	return analysis.PriorityRecommendation{IssueID: "a", CurrentPriority: 2, SuggestedPriority: 1}
}

func TestPriorityRecommendationActionGates(t *testing.T) {
	open := model.Issue{ID: "a", Status: model.StatusOpen}
	cases := []struct {
		name                      string
		issue                     model.Issue
		found, historical, proven bool
		wantReason                string
		wantUntouched             bool
	}{
		{"unknown bead is untouched", open, false, false, true, "", true},
		{"closed bead", model.Issue{ID: "a", Status: model.StatusClosed}, true, false, true, "issue is inactive or withheld", false},
		{"template", model.Issue{ID: "a", Status: model.StatusOpen, IsTemplate: true}, true, false, true, "issue is inactive or withheld", false},
		{"historical snapshot", open, true, true, true, "historical snapshot is read-only", false},
		{"unproven authority", open, true, false, false, "source authority is incomplete or stale", false},
		{"inactive wins over historical", model.Issue{ID: "a", Status: model.StatusClosed}, true, true, false, "issue is inactive or withheld", false},
	}
	for _, c := range cases {
		rec := priorityRec()
		attachPriorityRecommendationAction(&rec, c.issue, c.found, c.historical, c.proven)
		if c.wantUntouched {
			if rec.ActionUnavailableReason != "" || rec.Action != nil {
				t.Errorf("%s: touched: %+v", c.name, rec)
			}
			continue
		}
		if rec.ActionUnavailableReason != c.wantReason || rec.Action != nil || rec.ActionCommand != "" {
			t.Errorf("%s: reason %q action %v, want reason %q and no action", c.name, rec.ActionUnavailableReason, rec.Action, c.wantReason)
		}
	}
}

func TestPriorityRecommendationWithNoChangeCarriesNoAction(t *testing.T) {
	rec := priorityRec()
	rec.SuggestedPriority = rec.CurrentPriority
	attachPriorityRecommendationAction(&rec, model.Issue{ID: "a", Status: model.StatusClosed}, true, true, false)
	if rec.ActionUnavailableReason != "" {
		t.Errorf("reason %q for an unchanged priority, want none", rec.ActionUnavailableReason)
	}
}

func TestDriftAlertActionsAreGated(t *testing.T) {
	alerts := func() *drift.Result {
		return &drift.Result{Alerts: []drift.Alert{
			{Type: drift.AlertBlockingCascade, ActionCommand: "br update x"},
			{Type: drift.AlertStaleIssue},
			{Type: drift.AlertNewCycle},
		}}
	}

	proven := alerts()
	gateDriftAlertActions(proven, false, true)
	if proven.Alerts[0].ActionCommand == "" || proven.Alerts[0].ActionUnavailableReason != "" {
		t.Errorf("proven present gated an alert: %+v", proven.Alerts[0])
	}

	unproven := alerts()
	gateDriftAlertActions(unproven, false, false)
	if got := unproven.Alerts[0]; got.ActionCommand != "" || got.ActionUnavailableReason != "source authority is incomplete or stale" {
		t.Errorf("mutating alert not withheld: %+v", got)
	}
	if unproven.Alerts[1].ActionUnavailableReason != "" || unproven.Alerts[2].ActionUnavailableReason != "" {
		t.Errorf("a read-only alert was gated for unproven authority: %+v", unproven.Alerts)
	}

	historical := alerts()
	gateDriftAlertActions(historical, true, true)
	for i, want := range []bool{true, true, false} {
		got := historical.Alerts[i].ActionUnavailableReason == "historical snapshot is read-only"
		if got != want {
			t.Errorf("historical alert %d gated=%v, want %v", i, got, want)
		}
	}
}

func orphanSession(source, kind string, complete bool) *Session {
	return &Session{source: source, kind: kind, complete: complete}
}

func TestOrphanProbableBeadsCarryAConfirmCommand(t *testing.T) {
	probable := func() []correlation.ProbableBead {
		return []correlation.ProbableBead{{BeadID: "vbx-1"}, {BeadID: "-bad"}, {BeadID: ""}}
	}

	s := orphanSession("/w/.beads/issues.jsonl", "file", true)
	got := probable()
	s.annotateOrphanProbableBeads("abc123", got, false)
	if want := "bv --robot-confirm-correlation abc123:vbx-1"; got[0].ConfirmCommand != want {
		t.Errorf("confirm command %q, want %q", got[0].ConfirmCommand, want)
	}
	if got[1].ConfirmCommand != "" || got[2].ConfirmCommand != "" {
		t.Errorf("an unsafe or empty bead id got a command: %+v", got)
	}

	for name, c := range map[string]struct {
		s          *Session
		sha        string
		historical bool
	}{
		"historical":     {s, "abc123", true},
		"unproven":       {orphanSession("/w/.beads/issues.jsonl", "file", false), "abc123", false},
		"unsafe sha":     {s, "--oops", false},
		"empty sha":      {s, "", false},
		"unprintable ws": {orphanSession("/w/\x01.yaml", "workspace", true), "abc123", false},
	} {
		got := probable()
		c.s.annotateOrphanProbableBeads(c.sha, got, c.historical)
		if got[0].ConfirmCommand != "" {
			t.Errorf("%s: got %q, want none", name, got[0].ConfirmCommand)
		}
	}

	ws := orphanSession("/my ws/.bv/workspace.yaml", "workspace", true)
	got = probable()
	ws.annotateOrphanProbableBeads("abc123", got, false)
	if want := "bv --workspace='/my ws/.bv/workspace.yaml' --robot-confirm-correlation abc123:vbx-1"; got[0].ConfirmCommand != want {
		t.Errorf("workspace confirm command %q, want %q", got[0].ConfirmCommand, want)
	}
}

func TestShellQuoteWordQuotesWhatAShellWouldReadAgain(t *testing.T) {
	for in, want := range map[string]string{
		"abc:vbx-1": "abc:vbx-1", "": "''", "a b": "'a b'", "it's": `'it'\''s'`,
	} {
		if got := shellQuoteWord(in); got != want {
			t.Errorf("shellQuoteWord(%q) = %q, want %q", in, got, want)
		}
	}
}

// bv states the incomplete authority over whatever reason the binding found,
// so a partial load says one thing on every bead (and so on every alert).
func TestLiveOriginsOfAPartialLoadSayTheAuthorityIsIncomplete(t *testing.T) {
	saved := attachLiveOrigins
	defer func() { attachLiveOrigins = saved }()
	attachLiveOrigins = func(issues []model.Issue, _ string, _ bool) {
		for i := range issues {
			issues[i].Origin = &model.IssueOrigin{ReadOnlyReason: "source has no readable tracker metadata"}
		}
	}
	s := &Session{config: OpenConfig{LiveTrackerActions: true}}

	complete := []model.Issue{{ID: "a"}}
	s.bindOrigins(complete, "x", true)
	if got := complete[0].Origin.ReadOnlyReason; !strings.Contains(got, "no readable tracker") {
		t.Errorf("complete load reason %q, want the binding's own", got)
	}
	partial := []model.Issue{{ID: "a"}}
	s.bindOrigins(partial, "x", false)
	if got := partial[0].Origin.ReadOnlyReason; got != "source authority is incomplete or stale" {
		t.Errorf("partial load reason %q, want the incomplete-authority reason", got)
	}
}

func TestDiffAnnotatesChangedBeadsWithReadiness(t *testing.T) {
	ready := model.Issue{ID: "r", Status: model.StatusOpen}
	closed := model.Issue{ID: "c", Status: model.StatusClosed}
	graph := []model.Issue{ready, closed}
	diff := &analysis.SnapshotDiff{
		NewIssues:      []model.Issue{ready},
		ReopenedIssues: []model.Issue{{ID: "gone", Status: model.StatusOpen}},
		ModifiedIssues: []analysis.ModifiedIssue{{IssueID: "c", NewIssue: closed}},
	}
	s := &Session{complete: true}
	s.annotateDiffActions(diff, graph, model.NewReadinessIndex(graph))

	if len(diff.IssueActions) != 3 {
		t.Fatalf("issue_actions has %d entries, want 3: %+v", len(diff.IssueActions), diff.IssueActions)
	}
	if got := diff.IssueActions["r"]; got.Status != "open" || !got.Claimable {
		t.Errorf("ready bead: %+v, want open and claimable", got)
	}
	if got := diff.ModifiedIssues[0]; got.Status != "closed" || got.Claimable {
		t.Errorf("closed modified bead: %+v, want closed and not claimable", got)
	}

	unchanged := &analysis.SnapshotDiff{}
	s.annotateDiffActions(unchanged, graph, model.NewReadinessIndex(graph))
	if unchanged.IssueActions != nil {
		t.Errorf("an empty diff got issue_actions %+v", unchanged.IssueActions)
	}
}
