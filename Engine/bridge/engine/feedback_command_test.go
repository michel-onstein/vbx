package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
)

// bv's feedback commands run after workspace discovery since 0.27 (vbx-v1t).
// Every expected message here was read from bv 0.27.0 run over the same
// layout: a copy of Fixtures/dropped-workspace outside any checkout, and the
// parity harness's discovery workspace, whose root has a `.beads` of its own.
// bv 0.26 answered them before discovery, so at a workspace root with no
// `.beads` they failed to load anything.

const feedbackWorkspaceConfig = `repos:
  - {name: api, path: api, prefix: "api-"}
  - {name: web, path: web, prefix: "web-"}
`

// discoveredFeedbackWorkspace is a workspace whose root holds no `.beads`,
// so every robot command there answers over the members.
func discoveredFeedbackWorkspace(t *testing.T) string {
	t.Helper()
	return writeWorkspace(t, feedbackWorkspaceConfig, map[string]string{
		"api": `{"id":"1","title":"Serve","status":"open","issue_type":"task","priority":1,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}` + "\n",
		"web": `{"id":"1","title":"Form","status":"open","issue_type":"task","priority":1,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}` + "\n",
	})
}

func openFeedbackCommand(t *testing.T, cfg OpenConfig) *Session {
	t.Helper()
	setClock(t, readinessClock)
	cfg.FeedbackCommand = true
	s, err := Open(cfg)
	if err != nil {
		t.Fatalf("Open(%+v): %v", cfg, err)
	}
	t.Cleanup(s.Close)
	return s
}

func feedbackCallError(t *testing.T, s *Session, method string, req any) string {
	t.Helper()
	var raw []byte
	if req != nil {
		raw, _ = json.Marshal(req)
	}
	_, err := s.Call(method, raw)
	if err == nil {
		t.Fatalf("%s %v: succeeded, want bv's error", method, req)
	}
	return err.Error()
}

// TestFeedbackCommandInADiscoveredWorkspace: at a workspace root with no
// `.beads`, bv 0.27 answers over the workspace. Feedback lives beside its
// configuration, in `.bv`; a verdict on a member's bead is scored over the
// members, by its id or by the id it has in its own repository; and the
// notice that the workspace was discovered is printed, as for any command.
func TestFeedbackCommandInADiscoveredWorkspace(t *testing.T) {
	root := discoveredFeedbackWorkspace(t)
	bvDir := filepath.Join(root, ".bv")

	s := openFeedbackCommand(t, OpenConfig{Path: root})
	if s.kind != "workspace" {
		t.Fatalf("a feedback session opens as %q, want the discovered workspace", s.kind)
	}

	shown := call[feedbackRecordShape](t, s, "triage_feedback", nil)
	if shown.Feedback.TotalEvents != 0 || shown.Path != filepath.Join(bvDir, "feedback.json") {
		t.Errorf("show = %d events from %s, want the defaults from .bv", shown.Feedback.TotalEvents, shown.Path)
	}

	// bv 0.27.0: api-1 and web-1 are both found, scored at 0.434.
	for _, id := range []string{"api-1", "web-1"} {
		got := call[feedbackRecordShape](t, s, "triage_feedback_record",
			map[string]string{"id": id, "action": "accept"})
		if got.IssueID != id || got.Score == nil || fmt.Sprintf("%.3f", *got.Score) != "0.434" {
			t.Errorf("accept %s = %+v, want bv's score 0.434", id, got)
		}
		if got.Path != filepath.Join(bvDir, "feedback.json") {
			t.Errorf("accept %s wrote %s, want the file in .bv", id, got.Path)
		}
	}
	if got := feedbackCallError(t, s, "triage_feedback_record",
		map[string]string{"id": "no-such-bead", "action": "accept"}); got != "Issue not found: no-such-bead" {
		t.Errorf("accept no-such-bead: %q", got)
	}
	if _, err := os.Stat(filepath.Join(root, ".beads")); !os.IsNotExist(err) {
		t.Errorf("the root's .beads was created (stat err %v)", err)
	}

	reset := call[feedbackRecordShape](t, s, "triage_feedback_reset", nil)
	if reset.Message != "Feedback data reset to defaults." || reset.Feedback.TotalEvents != 0 {
		t.Errorf("reset = %+v", reset)
	}
}

// TestFeedbackCommandNamesAMemberBeadByItsLocalId: in a workspace a verdict
// may name a bead by the id it has in its own repository, when exactly one
// bead has it. Here api-4 is the only bead whose local id is 4, and "1" is
// both api-1 and web-1.
func TestFeedbackCommandNamesAMemberBeadByItsLocalId(t *testing.T) {
	_, notes := feedbackBelowRootLayout(t, false)
	root := filepath.Dir(notes)
	s := openFeedbackCommand(t, OpenConfig{
		Path: root, Workspace: filepath.Join(root, ".bv", "workspace.yaml"),
	})
	got := call[feedbackRecordShape](t, s, "triage_feedback_record",
		map[string]string{"id": "4", "action": "accept"})
	if got.IssueID != "api-4" {
		t.Errorf("accept 4 recorded %q, want api-4", got.IssueID)
	}
	if got := feedbackCallError(t, s, "triage_feedback_record",
		map[string]string{"id": "1", "action": "accept"}); got != "Issue not found: 1" {
		t.Errorf("accept 1 (ambiguous): %q", got)
	}
}

// TestFeedbackCommandBelowAWorkspaceRoot: from a folder below a root that
// has a `.beads` of its own, that `.beads` is the nearest, so it is the
// repository bv answers over — not the workspace the root also holds.
func TestFeedbackCommandBelowAWorkspaceRoot(t *testing.T) {
	root := discoveredFeedbackWorkspace(t)
	rootBeads := filepath.Join(root, ".beads")
	if err := os.MkdirAll(rootBeads, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootBeads, "issues.jsonl"),
		[]byte(`{"id":"vbx-2","title":"Root","status":"open","issue_type":"task","priority":1,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}`+"\n"),
		0o644); err != nil {
		t.Fatal(err)
	}
	notes := filepath.Join(root, "notes")
	if err := os.Mkdir(notes, 0o755); err != nil {
		t.Fatal(err)
	}

	below := openFeedbackCommand(t, OpenConfig{Path: notes})
	call[feedbackRecordShape](t, below, "triage_feedback_record",
		map[string]string{"id": "vbx-2", "action": "accept"})
	if _, err := os.ReadFile(filepath.Join(rootBeads, analysis.FeedbackFile)); err != nil {
		t.Errorf("the verdict did not land in the root's .beads: %v", err)
	}
	if got := feedbackCallError(t, below, "triage_feedback_record",
		map[string]string{"id": "api-1", "action": "accept"}); got != "Issue not found: api-1" {
		t.Errorf("accept api-1 below the root: %q", got)
	}
	if _, err := os.Stat(filepath.Join(root, ".bv", analysis.FeedbackFile)); !os.IsNotExist(err) {
		t.Errorf("the workspace's feedback.json was written (stat err %v)", err)
	}
}

// TestFeedbackCommandWithoutABeadsDirectory: where nothing loads, bv still
// answers show and reset from the beads directory it resolves, and a verdict
// fails with the load's error.
func TestFeedbackCommandWithoutABeadsDirectory(t *testing.T) {
	dir := t.TempDir()
	s := openFeedbackCommand(t, OpenConfig{Path: dir})
	beads := filepath.Join(dir, ".beads")
	shown := call[feedbackRecordShape](t, s, "triage_feedback", nil)
	if shown.Feedback.TotalEvents != 0 || shown.Path != filepath.Join(beads, "feedback.json") {
		t.Errorf("show = %d events from %s", shown.Feedback.TotalEvents, shown.Path)
	}
	if got := feedbackCallError(t, s, "triage_feedback_record",
		map[string]string{"id": "x-1", "action": "accept"}); !strings.HasPrefix(got, "Error loading issues:") {
		t.Errorf("accept with nothing loaded: %q", got)
	}
}

// TestFeedbackCommandInARepository: where a `.beads` is reachable nothing
// changes — the verdict lands in it, as an ordinary session's does.
func TestFeedbackCommandInARepository(t *testing.T) {
	workspace := writableFeedbackFixture(t, "feedback")
	s := openFeedbackCommand(t, OpenConfig{Path: workspace})
	before := len(feedbackOnDisk(t, workspace).Events)
	got := call[feedbackRecordShape](t, s, "triage_feedback_record",
		map[string]string{"id": "fb-5", "action": "accept"})
	if got.Path != filepath.Join(workspace, ".beads", analysis.FeedbackFile) {
		t.Errorf("path = %s", got.Path)
	}
	if after := len(feedbackOnDisk(t, workspace).Events); after != before+1 {
		t.Errorf("events on disk %d -> %d, want one more", before, after)
	}
}

// TestFeedbackCommandSessionAnswersNothingElse: a session opened for the
// feedback flags may have loaded nothing, so it refuses any other method
// rather than answering over an empty graph.
func TestFeedbackCommandSessionAnswersNothingElse(t *testing.T) {
	s := openFeedbackCommand(t, OpenConfig{Path: discoveredFeedbackWorkspace(t)})
	if got := feedbackCallError(t, s, "triage", nil); !strings.Contains(got, "opened for feedback") {
		t.Errorf("triage: %q", got)
	}
}

// TestFeedbackRecordReadsTheFileFirst: bv loads feedback.json before it
// looks the bead up, so a file it cannot parse is the error even for a bead
// that does not exist.
func TestFeedbackRecordReadsTheFileFirst(t *testing.T) {
	workspace := writableFeedbackFixture(t, "feedback")
	if err := os.WriteFile(filepath.Join(workspace, ".beads", analysis.FeedbackFile),
		[]byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]*Session{
		"ordinary": openFeedback(t, workspace),
		"feedback": openFeedbackCommand(t, OpenConfig{Path: workspace}),
	} {
		got := feedbackCallError(t, s, "triage_feedback_record",
			map[string]string{"id": "no-such-bead", "action": "accept"})
		if !strings.HasPrefix(got, "Error loading feedback: failed to parse feedback file") {
			t.Errorf("%s session: %q, want bv's feedback load error", name, got)
		}
	}
}
