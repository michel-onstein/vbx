package engine

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// The Swift side no longer serialises a session's calls (vbx-7it5): reads run
// while a long call — wait_phase2, compute_phase2, the first history walk — is
// in flight, and a reload may land among them. These tests drive one session
// from many goroutines at once, so `go test -race` checks the locking that
// makes that safe.

// concurrentReads are the calls the app makes while a long one is in flight.
var concurrentReads = []struct {
	method string
	req    string
}{
	{"info", ""},
	{"issues", ""},
	{"metrics", ""},
	{"actionable", ""},
	{"plan", ""},
	{"graph", ""},
	{"unblocks", `{"id":"b"}`},
	{"triage", ""},
	{"label_health", ""},
	{"alerts", ""},
	{"search", `{"query":"alpha"}`},
	{"head_revisions", ""},
}

func hammer(t *testing.T, s *Session, extra ...string) {
	t.Helper()
	var wg sync.WaitGroup
	errs := make(chan error, 256)
	run := func(method, req string) {
		defer wg.Done()
		var raw []byte
		if req != "" {
			raw = []byte(req)
		}
		if _, err := s.Call(method, raw); err != nil {
			errs <- err
		}
	}
	for round := 0; round < 4; round++ {
		for _, long := range extra {
			wg.Add(1)
			go run(long, "")
		}
		for _, c := range concurrentReads {
			wg.Add(1)
			go run(c.method, c.req)
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent call failed: %v", err)
	}
}

func TestConcurrentCallsOnOneSession(t *testing.T) {
	s := openFixture(t)
	hammer(t, s, "wait_phase2", "compute_phase2", "reload")
}

// A reload that changes the bead set swaps the analyzer while reads and a
// Phase-2 recompute are in flight.
func TestConcurrentCallsAcrossAChangingReload(t *testing.T) {
	dir := newFixtureWorkspace(t)
	s, err := Open(OpenConfig{Path: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		hammer(t, s, "wait_phase2", "compute_phase2")
	}()
	addFoxtrot(t, dir)
	if _, err := s.Call("reload", nil); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
}

func addFoxtrot(t *testing.T, dir string) {
	t.Helper()
	path := filepath.Join(dir, ".beads", "issues.jsonl")
	extra := `{"id":"f","title":"Foxtrot","status":"open","issue_type":"task","priority":2,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-02T00:00:00Z"}` + "\n"
	if err := os.WriteFile(path, []byte(fixture+extra), 0o644); err != nil {
		t.Fatal(err)
	}
}

// compute_phase2 that finishes after a reload replaced its analyzer must not
// install stats for the old bead set beside the new analyzer: metrics would
// then describe five beads while issues returned six.
func TestComputePhase2DoesNotInstallStatsAReloadReplaced(t *testing.T) {
	dir := newFixtureWorkspace(t)
	s, err := Open(OpenConfig{Path: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	afterPhase2 = func(s *Session) {
		afterPhase2 = nil
		addFoxtrot(t, dir)
		if _, err := s.Call("reload", nil); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { afterPhase2 = nil })

	m := call[map[string]any](t, s, "compute_phase2", nil)
	if n, _ := m["node_count"].(float64); n != 6 {
		t.Errorf("compute_phase2 across a reload answered for %v nodes, want 6", m["node_count"])
	}
	m = call[map[string]any](t, s, "wait_phase2", nil)
	if n, _ := m["node_count"].(float64); n != 6 {
		t.Errorf("metrics after the reload describe %v nodes, want 6", m["node_count"])
	}
}

// The history walk runs under its own lock, not the analysis lock: reads on
// the same session proceed while it is built.
func TestConcurrentCallsDuringHistoryWalk(t *testing.T) {
	s := openHistorySession(t)
	hammer(t, s, "history", "orphans", "wait_phase2")
}

// wait_phase2 that a reload overtakes waits again, on the new analysis: it
// answers with the reloaded bead set's Phase 2, never a Phase-1 snapshot the
// caller would publish as final.
func TestWaitPhase2FollowsAReload(t *testing.T) {
	dir := newFixtureWorkspace(t)
	s, err := Open(OpenConfig{Path: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	waits := 0
	afterPhase2 = func(s *Session) {
		waits++
		if waits > 1 {
			return
		}
		addFoxtrot(t, dir)
		if _, err := s.Call("reload", nil); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { afterPhase2 = nil })

	m := call[map[string]any](t, s, "wait_phase2", nil)
	if waits != 2 {
		t.Errorf("wait_phase2 waited %d times across a reload, want 2", waits)
	}
	if n, _ := m["node_count"].(float64); n != 6 {
		t.Errorf("wait_phase2 across a reload answered for %v nodes, want 6", m["node_count"])
	}
	if ready, _ := m["phase2_ready"].(bool); !ready {
		t.Error("wait_phase2 across a reload answered before the new Phase 2 was ready")
	}
}
