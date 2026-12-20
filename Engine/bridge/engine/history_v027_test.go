package engine

import (
	"testing"

	"github.com/qjam/vbx/engine/correlation"
)

// bv v0.27.0's history handlers: what a narrowed report recounts, which beads
// a scope hands a report, and what the orphan list carries.

// A narrowed set of histories is recounted over the beads that kept commits —
// the totals, the authors and the average follow the filter (bv's
// recomputeHistoryStatsFiltered), where 0.26 recounted only the beads.
func TestRecomputeHistoryStatsCountsOnlyBeadsWithCommits(t *testing.T) {
	histories := map[string]correlation.BeadHistory{
		"a-1": {Commits: []correlation.CorrelatedCommit{
			{SHA: "1", Author: "ada", Method: correlation.MethodExplicitID},
			{SHA: "2", Author: "grace", Method: correlation.MethodCoCommitted},
		}},
		"a-2": {Commits: []correlation.CorrelatedCommit{{SHA: "2", Author: "grace", Method: correlation.MethodCoCommitted}}},
		"a-3": {},
	}
	stats := recomputeHistoryStatsFiltered(histories, nil, nil)
	if stats.TotalBeads != 3 || stats.BeadsWithCommits != 2 {
		t.Errorf("beads %d / with commits %d, want 3 / 2", stats.TotalBeads, stats.BeadsWithCommits)
	}
	if stats.TotalCommits != 2 || stats.UniqueAuthors != 2 {
		t.Errorf("commits %d, authors %d, want 2 distinct of each", stats.TotalCommits, stats.UniqueAuthors)
	}
	if stats.AvgCommitsPerBead != 1 {
		t.Errorf("average %v, want 2 commits over 2 beads", stats.AvgCommitsPerBead)
	}
}

// --min-confidence drops commits, so the totals drop with them (vbx-987b.1.4).
func TestHistoryMinConfidenceRecountsTheStats(t *testing.T) {
	s := openHistorySession(t)
	whole := call[historyPayloadShape](t, s, "history", nil)
	strict := call[historyPayloadShape](t, s, "history", map[string]any{"min_confidence": 0.99})
	if strict.Stats.TotalCommits >= whole.Stats.TotalCommits {
		t.Skipf("the fixture has no commit under 0.99 (%d of %d)", strict.Stats.TotalCommits, whole.Stats.TotalCommits)
	}
	n := 0
	for _, shas := range strict.CommitIndex {
		n += len(shas)
	}
	if strict.Stats.TotalCommits > n {
		t.Errorf("stats count %d commits, the index holds %d", strict.Stats.TotalCommits, n)
	}
}

// --robot-max-results caps the beads a history lists, and the stats follow.
func TestHistoryMaxResultsCapsTheBeads(t *testing.T) {
	s := openHistorySession(t)
	capped := call[historyPayloadShape](t, s, "history", map[string]any{"max_results": 1})
	if capped.Stats.TotalBeads != 1 {
		t.Errorf("max_results 1 reported %d beads", capped.Stats.TotalBeads)
	}
	// The session's cached report is not changed by the cap.
	whole := call[historyPayloadShape](t, s, "history", nil)
	if whole.Stats.TotalBeads < 2 {
		t.Errorf("a capped request shrank the cached report to %d beads", whole.Stats.TotalBeads)
	}
}

// A causality chain for a bead the scope does not select is refused, as bv
// does, rather than answered from the unscoped report.
func TestCausalityOutsideTheScopeIsNotFound(t *testing.T) {
	s := openHistorySession(t)
	_, err := s.Call("causality", []byte(`{"id":"proj-1","label":"docs"}`))
	if err == nil || err.Error() != "Bead not found: proj-1" {
		t.Errorf("causality outside the scope: %v", err)
	}
}

// bv hands the report the whole set's data hash, whatever the scope.
func TestOrphansCarryTheUnscopedDataHash(t *testing.T) {
	s := openHistorySession(t)
	want := s.wholeView().dataHash
	for _, req := range []map[string]any{nil, {"label": "docs"}} {
		got := call[historyPayloadShape](t, s, "orphans", req)
		if got.DataHash != want {
			t.Errorf("orphans %v: data_hash %q, want the whole set's %q", req, got.DataHash, want)
		}
	}
}

// The orphan list keeps a candidate's probable beads to the scope's, drops
// those under the score or left with none, stops at the maximum and re-derives the index.
func TestFilterOrphanReportNarrowsToTheScope(t *testing.T) {
	candidate := func(sha string, score int, beads ...string) correlation.OrphanCandidate {
		c := correlation.OrphanCandidate{ShortSHA: sha, SuspicionScore: score}
		for _, id := range beads {
			c.ProbableBeads = append(c.ProbableBeads, correlation.ProbableBead{BeadID: id})
		}
		return c
	}
	report := func() *correlation.OrphanReport {
		return &correlation.OrphanReport{Candidates: []correlation.OrphanCandidate{
			candidate("aaa", 80, "in-1", "out-1"),
			candidate("bbb", 10, "in-1"),
			candidate("ccc", 60, "out-1"),
			candidate("ddd", 50, "in-1"),
		}}
	}

	r := report()
	filterOrphanReportByMinScore(r, 30, 0, map[string]bool{"in-1": true})
	if len(r.Candidates) != 2 || r.Stats.CandidateCount != 2 {
		t.Fatalf("candidates %d, want the two over the score with a bead in scope", len(r.Candidates))
	}
	if got := len(r.Candidates[0].ProbableBeads); got != 1 {
		t.Errorf("the first candidate keeps %d probable beads, want the scope's one", got)
	}
	if got := r.ByBead["in-1"]; len(got) != 2 || got[0] != "aaa" || got[1] != "ddd" {
		t.Errorf("by_bead[in-1] = %v", got)
	}
	if _, ok := r.ByBead["out-1"]; ok {
		t.Error("a bead outside the scope is indexed")
	}

	r = report()
	filterOrphanReportByMinScore(r, 30, 2, nil)
	if len(r.Candidates) != 2 || r.Stats.AvgSuspicion != 70 {
		t.Errorf("max 2: %d candidates, average %v", len(r.Candidates), r.Stats.AvgSuspicion)
	}
}

// bv v0.30.0 scopes the orphan list: a commit whose probable beads are all
// outside the scope leaves the counts, out-of-scope signals are stripped and
// the score is recomputed, and the order follows the post-scope score.
func TestFilterOrphanReportScopesSignalsAndCounts(t *testing.T) {
	sig := func(bead string, w int) correlation.OrphanSignalHit {
		return correlation.OrphanSignalHit{Signal: correlation.SignalOrphanFiles, Weight: w, BeadID: bead}
	}
	r := &correlation.OrphanReport{
		Stats: correlation.OrphanReportStats{TotalCommits: 10, CorrelatedCount: 6, OrphanCount: 4},
		Candidates: []correlation.OrphanCandidate{
			{ShortSHA: "aaa", SuspicionScore: 90,
				ProbableBeads: []correlation.ProbableBead{{BeadID: "in-1"}, {BeadID: "out-1"}},
				Signals:       []correlation.OrphanSignalHit{sig("in-1", 40), sig("out-1", 50)}},
			{ShortSHA: "bbb", SuspicionScore: 60,
				ProbableBeads: []correlation.ProbableBead{{BeadID: "out-1"}},
				Signals:       []correlation.OrphanSignalHit{sig("out-1", 60)}},
			{ShortSHA: "ccc", SuspicionScore: 50,
				ProbableBeads: []correlation.ProbableBead{{BeadID: "in-1"}},
				Signals:       []correlation.OrphanSignalHit{sig("in-1", 50)}},
		},
	}
	filterOrphanReportByMinScore(r, 30, 0, map[string]bool{"in-1": true})
	if len(r.Candidates) != 2 || r.Candidates[0].ShortSHA != "ccc" || r.Candidates[1].ShortSHA != "aaa" {
		t.Fatalf("order %v, want ccc (50) before aaa (rescored to 40)", r.Candidates)
	}
	if got := r.Candidates[1]; got.SuspicionScore != 40 || len(got.Signals) != 1 {
		t.Errorf("aaa score %d with %d signals, want 40 with the in-scope one", got.SuspicionScore, len(got.Signals))
	}
	if r.Stats.OrphanCount != 3 || r.Stats.TotalCommits != 9 {
		t.Errorf("counts %d of %d, want the out-of-scope commit gone", r.Stats.OrphanCount, r.Stats.TotalCommits)
	}
	if want := 3.0 / 9.0; r.Stats.OrphanRatio != want {
		t.Errorf("ratio %v, want %v", r.Stats.OrphanRatio, want)
	}
}
