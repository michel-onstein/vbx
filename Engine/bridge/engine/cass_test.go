package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/cass"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// bv's --robot-cass, ported as the cass method. The parity check
// compares it with bv where cass is installed; these pin the behaviour
// without cass or a bv binary.

type cassPayload struct {
	GeneratedAt string        `json:"generated_at"`
	DataHash    string        `json:"data_hash"`
	BeadID      string        `json:"bead_id"`
	BeadTitle   string        `json:"bead_title"`
	CassStatus  string        `json:"cass_status"`
	Available   bool          `json:"available"`
	Keywords    []string      `json:"keywords"`
	Sessions    []cassSession `json:"sessions"`
	UsageHints  []string      `json:"usage_hints"`
}

// withoutCass hides any cass on this machine, so the status is the same
// wherever the suite runs.
func withoutCass(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
}

func openFixtureWithCass(t *testing.T) *Session {
	t.Helper()
	s, err := Open(OpenConfig{Path: newFixtureWorkspace(t), SkipPhase2: true, Cass: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

// The app never opens a session with Cass, so it can never spawn cass: the
// method refuses rather than looking for the program.
func TestCassRefusesUnlessOpenedForIt(t *testing.T) {
	s := openFixture(t)
	_, err := s.Call("cass", []byte(`{"id":"a"}`))
	if err == nil || !strings.Contains(err.Error(), "cass option") {
		t.Fatalf("cass on a session without the option: err = %v, want a refusal naming it", err)
	}
}

func TestCassWithoutTheProgramIsAvailableFalse(t *testing.T) {
	withoutCass(t)
	s := openFixtureWithCass(t)
	got := call[cassPayload](t, s, "cass", map[string]any{"id": "a"})
	if got.BeadID != "a" || got.BeadTitle == "" {
		t.Errorf("bead = %q %q, want the bead named", got.BeadID, got.BeadTitle)
	}
	if got.CassStatus != "not_installed" || got.Available {
		t.Errorf("status %q available %v, want not_installed and unavailable", got.CassStatus, got.Available)
	}
	if got.Sessions == nil || len(got.Sessions) != 0 {
		t.Errorf("sessions = %#v, want an empty list, not null", got.Sessions)
	}
	if got.Keywords == nil {
		t.Error("keywords is null; bv prints an empty list")
	}
	if got.GeneratedAt == "" || got.DataHash == "" {
		t.Errorf("envelope missing: generated_at %q data_hash %q", got.GeneratedAt, got.DataHash)
	}
	if len(got.UsageHints) != 3 {
		t.Errorf("usage_hints = %d, want bv's three", len(got.UsageHints))
	}
}

func TestCassUnknownAndMissingBead(t *testing.T) {
	withoutCass(t)
	s := openFixtureWithCass(t)
	if _, err := s.Call("cass", []byte(`{"id":"nope"}`)); err == nil || err.Error() != "Bead not found: nope" {
		t.Errorf("unknown bead: err = %v, want bv's text", err)
	}
	if _, err := s.Call("cass", []byte(`{"id":"  "}`)); err == nil || err.Error() != "Error handling --robot-cass: --robot-cass requires a bead ID" {
		t.Errorf("blank id: err = %v, want bv's text", err)
	}
}

func TestResolveCassTargetFallsBackToAUniqueLocalID(t *testing.T) {
	issues := []model.Issue{
		{ID: "app-1", Origin: &model.IssueOrigin{LocalID: "x-1"}},
		{ID: "lib-1", Origin: &model.IssueOrigin{LocalID: "x-1"}},
		{ID: "app-2", Origin: &model.IssueOrigin{LocalID: "x-2"}},
	}
	if got := resolveCassTarget(issues, " app-1 "); got == nil || got.ID != "app-1" {
		t.Errorf("exact id: %v", got)
	}
	if got := resolveCassTarget(issues, "x-1"); got != nil {
		t.Errorf("ambiguous local id resolved to %v, want none", got.ID)
	}
	if got := resolveCassTarget(issues, "x-2"); got == nil || got.ID != "app-2" {
		t.Errorf("unique local id: %v", got)
	}
	if got := resolveCassTarget(issues, ""); got != nil {
		t.Errorf("empty id resolved to %v", got.ID)
	}
}

func TestCassSessionsBuildViewAndExpandCommands(t *testing.T) {
	when := time.Date(2026, 12, 1, 10, 0, 0, 0, time.FixedZone("x", 3600))
	corr := cass.CorrelationResult{
		TotalFound: 3, Strategy: cass.StrategyIDMention,
		TopSessions: []cass.ScoredResult{
			{SearchResult: cass.SearchResult{SourcePath: "/s/it's.jsonl", LineNumber: 7, Timestamp: when}},
			{SearchResult: cass.SearchResult{SourcePath: "/s/b.jsonl"}},
			{SearchResult: cass.SearchResult{}},
		},
	}
	sessions, total, strategy := cassSessions(corr, false, 0)
	if total != 3 || strategy != cass.StrategyIDMention || len(sessions) != 3 {
		t.Fatalf("total %d strategy %q sessions %d", total, strategy, len(sessions))
	}
	if sessions[0].Timestamp != "2026-12-01T09:00:00Z" {
		t.Errorf("timestamp = %q, want UTC RFC 3339", sessions[0].Timestamp)
	}
	if want := `cass view '/s/it'\''s.jsonl' -n 7 --json`; sessions[0].ViewCommand != want {
		t.Errorf("view = %q, want %q", sessions[0].ViewCommand, want)
	}
	if want := `cass expand '/s/it'\''s.jsonl' -n 7 -C 3 --json`; sessions[0].ExpandCommand != want {
		t.Errorf("expand = %q, want %q", sessions[0].ExpandCommand, want)
	}
	if sessions[1].ViewCommand != "cass view '/s/b.jsonl' --json" || sessions[1].ExpandCommand != "" {
		t.Errorf("no line number: view %q expand %q", sessions[1].ViewCommand, sessions[1].ExpandCommand)
	}
	if sessions[2].ViewCommand != "" || sessions[2].Timestamp != "" {
		t.Errorf("no source path: %+v", sessions[2])
	}

	capped, _, _ := cassSessions(corr, false, 2)
	if len(capped) != 2 {
		t.Errorf("max_results 2 kept %d sessions", len(capped))
	}
	// An as-of answer with nothing left reports no total and no strategy.
	empty, total, strategy := cassSessions(cass.CorrelationResult{TotalFound: 5, Strategy: cass.StrategyIDMention}, true, 0)
	if len(empty) != 0 || total != 0 || strategy != "" {
		t.Errorf("as-of with no sessions: %d sessions total %d strategy %q", len(empty), total, strategy)
	}
}

func TestCassLookupBudgetClamps(t *testing.T) {
	for _, c := range []struct {
		env  string
		want time.Duration
	}{
		{"", 3 * time.Second}, {"junk", 3 * time.Second}, {"0", 3 * time.Second}, {"-5", 3 * time.Second},
		{"10", 100 * time.Millisecond}, {"8000", 8 * time.Second}, {"99999999", time.Hour},
	} {
		t.Setenv("BV_CASS_SEARCH_TIMEOUT_MS", c.env)
		if got := cassLookupBudget(); got != c.want {
			t.Errorf("BV_CASS_SEARCH_TIMEOUT_MS=%q: %v, want %v", c.env, got, c.want)
		}
	}
}
