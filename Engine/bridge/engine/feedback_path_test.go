package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
)

// Which feedback.json a robot command reads (vbx-15s). bv 0.27's triage, next
// and priority read a workspace's from its `.bv` directory and a repository's
// from its own `.beads`, wherever the command is run from. bv 0.26 read the
// working directory's `.beads` whichever graph it answered over, which below
// a workspace root was a folder's own, absent one; vbx-cli's FeedbackFromPath
// matched that and is now ignored, the app and the CLI reading the same file.

// feedbackBelowRootLayout is the parity harness's discovery layout: a
// discovered workspace whose root holds a `.beads` of its own, with
// Fixtures/feedback's four verdicts in it — enough to apply the weights —
// and a plain `notes/` folder. The members carry a blocking chain so that
// the feedback weights move the scores. Returns the root and `notes/`.
func feedbackBelowRootLayout(t *testing.T, withFeedback bool) (string, string) {
	t.Helper()
	bead := func(id, title string, priority string, deps string) string {
		return `{"id":"` + id + `","title":"` + title + `","status":"open","issue_type":"task","priority":` +
			priority + `,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"` + deps + "}\n"
	}
	blocks := func(id, on string) string {
		return `,"dependencies":[{"issue_id":"` + id + `","depends_on_id":"` + on +
			`","type":"blocks","created_at":"2026-01-01T00:00:00Z"}]`
	}
	root := writeWorkspace(t, feedbackWorkspaceConfig, map[string]string{
		"api": bead("1", "Serve", "3", "") +
			bead("2", "Route", "2", blocks("2", "1")) +
			bead("3", "Cache", "2", blocks("3", "1")) +
			bead("4", "Urgent", "0", ""),
		"web": bead("1", "Form", "1", ""),
	})
	src := filepath.Join(feedbackFixturePath(t, "feedback"), ".beads")
	rootBeads := filepath.Join(root, ".beads")
	if err := os.MkdirAll(rootBeads, 0o755); err != nil {
		t.Fatal(err)
	}
	files := []string{"issues.jsonl"}
	if withFeedback {
		files = append(files, analysis.FeedbackFile)
	}
	for _, name := range files {
		raw, err := os.ReadFile(filepath.Join(src, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(rootBeads, name), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	notes := filepath.Join(root, "notes")
	if err := os.Mkdir(notes, 0o755); err != nil {
		t.Fatal(err)
	}
	return root, notes
}

func openFeedbackConfig(t *testing.T, cfg OpenConfig) *Session {
	t.Helper()
	setClock(t, readinessClock)
	s, err := Open(cfg)
	if err != nil {
		t.Fatalf("Open(%+v): %v", cfg, err)
	}
	t.Cleanup(s.Close)
	return s
}

// scoringShape is what the three scoring surfaces report that feedback
// weights move: triage's order, scores and block, next's pick and priority's
// impact scores.
type scoringShape struct {
	triage   feedbackTriageShape
	next     float64
	priority []float64
}

func scoring(t *testing.T, s *Session) scoringShape {
	t.Helper()
	next := call[struct {
		Diagnostic *struct {
			Score float64 `json:"score"`
		} `json:"diagnostic_top_pick"`
	}](t, s, "next", nil)
	if next.Diagnostic == nil {
		t.Fatal("next has no diagnostic top pick")
	}
	priority := call[struct {
		Recommendations []struct {
			ImpactScore float64 `json:"impact_score"`
		} `json:"recommendations"`
	}](t, s, "priority", nil)
	got := scoringShape{triage: call[feedbackTriageShape](t, s, "triage", nil), next: next.Diagnostic.Score}
	for _, rec := range priority.Recommendations {
		got.priority = append(got.priority, rec.ImpactScore)
	}
	return got
}

func sameScoring(a, b scoringShape) bool {
	if len(a.triage.Recommendations) != len(b.triage.Recommendations) || len(a.priority) != len(b.priority) {
		return false
	}
	for i := range a.triage.Recommendations {
		if a.triage.Recommendations[i].ID != b.triage.Recommendations[i].ID ||
			!near(a.triage.Recommendations[i].Score, b.triage.Recommendations[i].Score) {
			return false
		}
	}
	for i := range a.priority {
		if !near(a.priority[i], b.priority[i]) {
			return false
		}
	}
	return near(a.next, b.next)
}

// copyFeedbackInto puts Fixtures/feedback's four verdicts in dir.
func copyFeedbackInto(t *testing.T, dir string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(feedbackFixturePath(t, "feedback"), ".beads", analysis.FeedbackFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, analysis.FeedbackFile), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestFeedbackBelowAWorkspaceRoot: from `notes/`, below a root that holds a
// `.beads` of its own, the nearest `.beads` is the root's, so the session is
// that one repository and its feedback.json is the root's — with
// FeedbackFromPath or without, which no longer matters.
func TestFeedbackBelowAWorkspaceRoot(t *testing.T) {
	_, notes := feedbackBelowRootLayout(t, true)
	for name, cfg := range map[string]OpenConfig{
		"app":     {Path: notes},
		"vbx-cli": {Path: notes, FeedbackFromPath: true},
	} {
		s := openFeedbackConfig(t, cfg)
		if s.kind == "workspace" {
			t.Errorf("%s: notes/ opens as a workspace, want the root's repository", name)
		}
		got := call[feedbackTriageShape](t, s, "triage", nil)
		if got.Feedback == nil || got.Feedback.TotalEvents != 4 || !got.Feedback.Applied {
			t.Errorf("%s: feedback block = %+v, want the root's four verdicts, applied", name, got.Feedback)
		}
	}
}

// TestWorkspaceFeedbackIsKeptBesideTheConfiguration: bv 0.27 reads a
// workspace's feedback.json from the directory its configuration sits in —
// `.bv` — not from the root's `.beads`, so a file there is not applied and
// one in `.bv` is, whichever way the workspace was reached.
func TestWorkspaceFeedbackIsKeptBesideTheConfiguration(t *testing.T) {
	root, notes := feedbackBelowRootLayout(t, true)
	config := filepath.Join(root, ".bv", "workspace.yaml")
	cases := map[string]OpenConfig{
		"--workspace at the root":   {Path: root, Workspace: config},
		"--workspace from a folder": {Path: notes, Workspace: config},
	}

	for name, cfg := range cases {
		s := openFeedbackConfig(t, cfg)
		if s.kind != "workspace" {
			t.Fatalf("%s: opens as %q, want the workspace", name, s.kind)
		}
		if got := call[feedbackTriageShape](t, s, "triage", nil); got.Feedback != nil {
			t.Errorf("%s: triage reports the root's .beads feedback (%d events); bv reads .bv",
				name, got.Feedback.TotalEvents)
		}
	}

	copyFeedbackInto(t, filepath.Join(root, ".bv"))
	for name, cfg := range cases {
		s := openFeedbackConfig(t, cfg)
		got := call[feedbackTriageShape](t, s, "triage", nil)
		if got.Feedback == nil || got.Feedback.TotalEvents != 4 || !got.Feedback.Applied {
			t.Errorf("%s: feedback block = %+v, want .bv's four verdicts, applied", name, got.Feedback)
		}
		if s.feedbackWeights() == nil {
			t.Errorf("%s: .bv's weights are not applied", name)
		}
	}
}

// TestPathFeedbackInARepository: for a single repository the working
// directory's `.beads` is the data's, so nothing changes.
func TestPathFeedbackInARepository(t *testing.T) {
	path := feedbackFixturePath(t, "feedback")
	ordinary := call[feedbackTriageShape](t, openFeedback(t, path), "triage", nil)
	got := call[feedbackTriageShape](t,
		openFeedbackConfig(t, OpenConfig{Path: path, FeedbackFromPath: true}), "triage", nil)
	if got.Feedback == nil || got.Feedback.TotalEvents != ordinary.Feedback.TotalEvents {
		t.Errorf("feedback block = %+v, want the repository's own", got.Feedback)
	}
	if len(got.order()) == 0 || got.order()[0] != ordinary.order()[0] {
		t.Errorf("order = %v, want %v", got.order(), ordinary.order())
	}
}

// TestAppWorkspaceVerdictLandsBesideTheConfiguration: a verdict recorded in a
// workspace session lands in the `.bv` directory the app reads — created if
// it is not there — and the reload that follows shows it.
func TestAppWorkspaceVerdictLandsBesideTheConfiguration(t *testing.T) {
	root, notes := feedbackBelowRootLayout(t, false)
	config := filepath.Join(root, ".bv", "workspace.yaml")
	s := openFeedbackConfig(t, OpenConfig{Path: notes, Workspace: config})

	if before := call[feedbackTriageShape](t, s, "triage", nil); before.Feedback != nil {
		t.Fatalf("the workspace has feedback before any verdict: %+v", before.Feedback)
	}
	recorded := call[feedbackRecordShape](t, s, "triage_feedback_record",
		map[string]string{"id": "api-4", "action": "accept"})
	if want := filepath.Join(root, ".bv", analysis.FeedbackFile); recorded.Path != want {
		t.Errorf("verdict written to %s, want %s", recorded.Path, want)
	}
	if _, err := os.Stat(filepath.Join(notes, ".beads")); !os.IsNotExist(err) {
		t.Errorf("the app created notes/.beads (stat err %v)", err)
	}
	if !call[struct {
		Changed bool `json:"changed"`
	}](t, s, "reload", nil).Changed {
		t.Fatal("recording a verdict did not reload")
	}
	after := call[feedbackTriageShape](t, s, "triage", nil)
	if after.Feedback == nil || after.Feedback.TotalEvents != 1 {
		t.Errorf("after the verdict the block = %+v, want the one the app wrote", after.Feedback)
	}
}
