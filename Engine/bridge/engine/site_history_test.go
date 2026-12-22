package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/qjam/vbx/engine/correlation"
)

// vbx-t1x1: bv's time-travel history, data/history.json in --export-pages
// and history.json in --agent-brief. That the bytes are bv's is the parity
// harness's to prove, on every fixture; these tests pin down when it is
// written, where it is not, and the orderings that are vbx's own code.

// historyShape is the part of history.json these tests read.
type historyShape struct {
	GeneratedAt string `json:"generated_at"`
	Commits     []struct {
		SHA         string   `json:"sha"`
		Message     string   `json:"message"`
		BeadsAdded  []string `json:"beads_added"`
		BeadsClosed []string `json:"beads_closed"`
	} `json:"commits"`
	Histories map[string]json.RawMessage `json:"histories"`
}

func readHistory(t *testing.T, path string) historyShape {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	var h historyShape
	if err := json.Unmarshal(raw, &h); err != nil {
		t.Fatalf("decoding %s: %v", path, err)
	}
	return h
}

// commitAt records the staged files as a commit with the given parents at
// the given time, moving HEAD to it.
func (b *repoBuilder) commitAt(message string, when time.Time, parents ...plumbing.Hash) plumbing.Hash {
	b.t.Helper()
	sig := &object.Signature{Name: "ada", Email: "ada@example.com", When: when}
	hash, err := b.tree.Commit(message, &git.CommitOptions{Author: sig, Committer: sig, Parents: parents})
	if err != nil {
		b.t.Fatalf("commit %q: %v", message, err)
	}
	return hash
}

// The site writes data/history.json by default, and records it in
// data/meta.json; --pages-include-history=false writes neither.
func TestExportSiteWritesTheTimeTravelHistory(t *testing.T) {
	setClock(t, readinessClock)
	s := openHistorySession(t)

	out := filepath.Join(t.TempDir(), "site")
	call[siteShape](t, s, "export_site", map[string]any{"output_dir": out, "include_robot_outputs": true})
	h := readHistory(t, filepath.Join(out, "data", "history.json"))
	if len(h.Commits) == 0 {
		t.Fatal("history.json has no timeline")
	}
	if h.GeneratedAt != robotNow().Format(time.RFC3339) {
		t.Errorf("generated_at = %q, want the pinned clock", h.GeneratedAt)
	}
	first := h.Commits[0]
	if first.Message != "Add initial beads" || !slices.Equal(first.BeadsAdded, []string{"proj-1", "proj-2"}) {
		t.Errorf("the timeline does not open with the beads' import: %+v", first)
	}
	last := h.Commits[len(h.Commits)-1]
	if last.Message != "Mark the loader rewrite done" || !slices.Equal(last.BeadsClosed, []string{"proj-1"}) {
		t.Errorf("the timeline does not end with the close: %+v", last)
	}
	if _, ok := h.Histories["proj-1"]; !ok {
		t.Error("proj-1, claimed and closed, has no history record")
	}
	meta, _ := os.ReadFile(filepath.Join(out, "data", "meta.json"))
	if !strings.Contains(string(meta), `"has_history":true`) {
		t.Errorf("data/meta.json does not record the history: %s", meta)
	}

	// Off: not written, and an earlier export's copy is removed.
	call[siteShape](t, s, "export_site", map[string]any{
		"output_dir": out, "include_robot_outputs": true, "include_history": false,
	})
	if _, err := os.Stat(filepath.Join(out, "data", "history.json")); !os.IsNotExist(err) {
		t.Error("--pages-include-history=false kept data/history.json")
	}
	meta, _ = os.ReadFile(filepath.Join(out, "data", "meta.json"))
	if strings.Contains(string(meta), `"has_history":true`) {
		t.Errorf("data/meta.json records a history that was not written: %s", meta)
	}
}

// Outside a git repository there is no history, as in bv, and the export
// still succeeds.
func TestExportSiteOutsideARepositoryHasNoHistory(t *testing.T) {
	setClock(t, readinessClock)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".beads"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".beads", "issues.jsonl"),
		[]byte(bead("solo-1", "Alone", "open")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(OpenConfig{Path: dir, SkipPhase2: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	out := filepath.Join(t.TempDir(), "site")
	call[siteShape](t, s, "export_site", map[string]any{"output_dir": out})
	if _, err := os.Stat(filepath.Join(out, "data", "history.json")); !os.IsNotExist(err) {
		t.Error("a workspace outside git wrote data/history.json")
	}
}

// The timeline is in git's topological order, oldest first, not date order:
// a side branch's commit dated before a main-line commit still comes after
// it, because the merge lists the main line first and git's graph order
// prints the last-listed parent's line first.
func TestTimeTravelTimelineIsTopological(t *testing.T) {
	setClock(t, readinessClock)
	b := newRepo(t)
	base := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	b.write(".beads/issues.jsonl", bead("t-1", "One", "open")+"\n"+bead("t-2", "Two", "open")+"\n")
	root := b.commitAt("Root", base)
	b.write(".beads/issues.jsonl", bead("t-1", "One", "open")+"\n"+bead("t-2", "Two", "closed")+"\n")
	side := b.commitAt("Side closes t-2", base.Add(1*time.Hour), root)
	b.write(".beads/issues.jsonl", bead("t-1", "One", "closed")+"\n"+bead("t-2", "Two", "open")+"\n")
	main := b.commitAt("Main closes t-1", base.Add(2*time.Hour), root)
	b.write(".beads/issues.jsonl", bead("t-1", "One", "closed")+"\n"+bead("t-2", "Two", "closed")+"\n")
	b.commitAt("Merge side", base.Add(3*time.Hour), main, side)

	s, err := Open(OpenConfig{Path: b.dir, SkipPhase2: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	history, err := s.timeTravelHistory(s.issuesForBrief(), s.issuesForBrief(), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	position := map[string]int{}
	for i, c := range history.Commits {
		position[c.SHA] = i
	}
	sideAt, sideOK := position[side.String()]
	mainAt, mainOK := position[main.String()]
	if !sideOK || !mainOK {
		t.Fatalf("the timeline lacks a branch's commit: %+v", history.Commits)
	}
	if mainAt > sideAt {
		t.Errorf("the timeline is in date order (side %d, main %d); git's topological order puts main first",
			sideAt, mainAt)
	}
}

// bv's computeBlockedCycleTime: time in the blocked status, entries into
// it, an event's status read from its type when it has none, and an open
// interval measured to now only while the bead is still blocked.
func TestBlockedCycleTime(t *testing.T) {
	at := func(h int) time.Time { return time.Date(2026, 1, 1, h, 0, 0, 0, time.UTC) }
	status := func(s string) *correlation.HistoricalIssueState { return &correlation.HistoricalIssueState{Status: s} }
	events := []correlation.BeadEvent{
		{EventType: correlation.EventCreated, Timestamp: at(0), After: status("open")},
		{EventType: correlation.EventModified, Timestamp: at(1), After: status("blocked")},
		{EventType: correlation.EventModified, Timestamp: at(2), After: status("Blocked")},
		{EventType: correlation.EventClaimed, Timestamp: at(4)},
		{EventType: correlation.EventModified, Timestamp: at(5), After: status("blocked")},
	}
	hours, transitions := blockedCycleTime(events, "blocked", at(8))
	if transitions != 2 || hours == nil || *hours != 6 {
		t.Errorf("still blocked: %v hours over %d transitions, want 6 over 2", deref(hours), transitions)
	}
	hours, transitions = blockedCycleTime(events, "in_progress", at(8))
	if transitions != 2 || hours == nil || *hours != 3 {
		t.Errorf("no longer blocked: %v hours over %d transitions, want 3 over 2", deref(hours), transitions)
	}
	if hours, transitions := blockedCycleTime(events[:1], "open", at(8)); hours != nil || transitions != 0 {
		t.Errorf("never blocked: %v hours over %d transitions", deref(hours), transitions)
	}
}

func deref(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}

// --agent-brief writes history.json beside the other companions, lists it
// in meta.json and announces it with its commit count, as bv does.
func TestAgentBriefWritesTheTimeTravelHistory(t *testing.T) {
	setClock(t, readinessClock)
	s := openHistorySession(t)
	dir := filepath.Join(t.TempDir(), "brief")
	reply := call[agentBriefShape](t, s, "agent_brief", map[string]any{"output_dir": dir})
	if reply.Error != "" {
		t.Fatalf("agent brief failed: %+v", reply)
	}
	h := readHistory(t, filepath.Join(dir, "history.json"))
	line := "history.json (" + itoa(len(h.Commits)) + " commits)"
	if !slices.Contains(reply.Written, line) {
		t.Errorf("progress lines %v lack %q", reply.Written, line)
	}
	meta, _ := os.ReadFile(filepath.Join(dir, "meta.json"))
	if !strings.Contains(string(meta), `"history.json"`) {
		t.Errorf("meta.json does not list history.json: %s", meta)
	}

	reply = call[agentBriefShape](t, s, "agent_brief", map[string]any{"output_dir": dir, "include_history": false})
	if _, err := os.Stat(filepath.Join(dir, "history.json")); !os.IsNotExist(err) {
		t.Error("--pages-include-history=false kept history.json")
	}
	if slices.ContainsFunc(reply.Written, func(l string) bool { return strings.HasPrefix(l, "history.json") }) {
		t.Errorf("progress lines %v announce a history that was not written", reply.Written)
	}
}

func itoa(n int) string {
	raw, _ := json.Marshal(n)
	return string(raw)
}
