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
)

// vbx-ym8e: a multi-repository workspace's time-travel history is merged from
// each member's own repository. That the bytes are bv's is the parity
// harness's to prove (the `history (workspace)` fixture); these tests pin down
// that one is written at all, that its ids are the workspace's, and that two
// members' timelines interleave by date.

// newRepoAt is newRepo in a directory of the caller's choosing, so two
// repositories can sit side by side under one workspace root.
func newRepoAt(t *testing.T, dir string, start time.Time) *repoBuilder {
	t.Helper()
	repo, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("init %s: %v", dir, err)
	}
	tree, err := repo.Worktree()
	if err != nil {
		t.Fatalf("worktree: %v", err)
	}
	return &repoBuilder{t: t, dir: dir, repo: repo, tree: tree, when: start}
}

// openWorkspaceHistory builds a workspace of two members, `api` and `web`,
// each its own repository holding a local `t-1`, whose commits alternate:
// api at 10:00, web at 10:30, api at 11:00, web at 11:30. web also carries a
// sprint naming its local t-1.
func openWorkspaceHistory(t *testing.T) *Session {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".bv"), 0o755); err != nil {
		t.Fatal(err)
	}
	yaml := "repos:\n  - name: api\n    path: api\n    prefix: \"api-\"\n" +
		"  - name: web\n    path: web\n    prefix: \"web-\"\n"
	if err := os.WriteFile(filepath.Join(root, ".bv", "workspace.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	api := newRepoAt(t, filepath.Join(root, "api"), start)
	web := newRepoAt(t, filepath.Join(root, "web"), start.Add(30*time.Minute))

	api.write(".beads/issues.jsonl", bead("t-1", "Api one", "open")+"\n")
	api.write("src/api.go", "v1\n")
	api.commit("Add the api's beads", "ada")
	web.write(".beads/issues.jsonl", bead("t-1", "Web one", "open")+"\n")
	web.write(".beads/sprints.jsonl", `{"id":"s1","name":"Web sprint","bead_ids":["t-1"]}`+"\n")
	web.write("src/web.go", "v1\n")
	web.commit("Add the web's beads", "ada")
	api.write(".beads/issues.jsonl", bead("t-1", "Api one", "closed")+"\n")
	api.write("src/api.go", "v2\n")
	api.commit("Close t-1", "ada")
	web.write(".beads/issues.jsonl", bead("t-1", "Web one", "closed")+"\n")
	web.write("src/web.go", "v2\n")
	web.commit("Close t-1", "ada")

	s, err := Open(OpenConfig{Path: filepath.Join(root, ".bv", "workspace.yaml"), SkipPhase2: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestWorkspaceTimeTravelHistoryMergesEveryMember(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)
	issues := s.issuesForBrief()
	history, err := s.timeTravelHistory(issues, issues, nil, "")
	if err != nil {
		t.Fatalf("a workspace has no history: %v", err)
	}

	var added, closed []string
	var messages []string
	for _, c := range history.Commits {
		added = append(added, c.BeadsAdded...)
		closed = append(closed, c.BeadsClosed...)
		messages = append(messages, c.Message)
	}
	if want := []string{"api-t-1", "web-t-1"}; !slices.Equal(added, want) || !slices.Equal(closed, want) {
		t.Errorf("the timeline adds %v and closes %v; want each member's bead under its prefix, %v", added, closed, want)
	}
	// Each member's own order, and the two interleaved by date.
	want := []string{"Add the api's beads", "Add the web's beads", "Close t-1", "Close t-1"}
	if !slices.Equal(messages, want) {
		t.Errorf("timeline %v, want %v", messages, want)
	}
	for _, id := range []string{"api-t-1", "web-t-1"} {
		if _, ok := history.Histories[id]; !ok {
			t.Errorf("%s has no history record; records: %v", id, history.Histories)
		}
	}
	if len(history.Sprints) != 1 || !slices.Equal(history.Sprints[0].BeadIDs, []string{"web-t-1"}) {
		t.Errorf("sprints %+v; want web's sprint with its bead qualified as web-t-1", history.Sprints)
	}
}

// Both bundles carry it, where before only a single repository's did.
func TestWorkspaceExportsWriteTheTimeTravelHistory(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)

	site := filepath.Join(t.TempDir(), "site")
	call[siteShape](t, s, "export_site", map[string]any{"output_dir": site, "include_robot_outputs": true})
	if h := readHistory(t, filepath.Join(site, "data", "history.json")); len(h.Commits) != 4 {
		t.Errorf("data/history.json has %d commits, want both members' 4", len(h.Commits))
	}

	brief := filepath.Join(t.TempDir(), "brief")
	reply := call[agentBriefShape](t, s, "agent_brief", map[string]any{"output_dir": brief})
	if reply.Error != "" {
		t.Fatalf("agent brief failed: %+v", reply)
	}
	if h := readHistory(t, filepath.Join(brief, "history.json")); len(h.Commits) != 4 {
		t.Errorf("history.json has %d commits, want both members' 4", len(h.Commits))
	}
}

// vbx-njl2: the --robot-history family over a workspace reads each member's
// repository too. Before, every one of them failed looking for a beads file
// in the workspace's `.bv` directory.

type workspaceHistoryShape struct {
	Window struct {
		Commits int `json:"commits"`
	} `json:"window"`
	Stats struct {
		TotalBeads   int `json:"total_beads"`
		TotalCommits int `json:"total_commits"`
	} `json:"stats"`
	Histories map[string]struct {
		Commits []struct {
			Files []struct {
				Path string `json:"path"`
			} `json:"files"`
		} `json:"commits"`
	} `json:"histories"`
}

func TestWorkspaceRobotHistoryMergesEveryMember(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)
	h := call[workspaceHistoryShape](t, s, "history", map[string]any{})
	if h.Window.Commits != 4 {
		t.Errorf("window walked %d commits, want each member's 2", h.Window.Commits)
	}
	if h.Stats.TotalBeads != 2 {
		t.Errorf("stats count %d beads, want 2", h.Stats.TotalBeads)
	}
	// The members are separate repositories, so a file is named under its
	// member's directory.
	for id, file := range map[string]string{"api-t-1": "api/src/api.go", "web-t-1": "web/src/web.go"} {
		hist, ok := h.Histories[id]
		if !ok {
			t.Fatalf("%s has no history; histories: %v", id, h.Histories)
		}
		var paths []string
		for _, c := range hist.Commits {
			for _, f := range c.Files {
				paths = append(paths, f.Path)
			}
		}
		if !slices.Contains(paths, file) {
			t.Errorf("%s touched %v, want %s among them", id, paths, file)
		}
	}
}

// A target bead is walked only in the member that holds it, under its local
// id, and reported under the workspace's.
func TestWorkspaceCausalityFindsTheSecondMembersBead(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)
	reply := call[struct {
		Chain struct {
			BeadID string `json:"bead_id"`
			Title  string `json:"title"`
		} `json:"chain"`
	}](t, s, "causality", map[string]any{"id": "web-t-1"})
	if reply.Chain.BeadID != "web-t-1" || reply.Chain.Title != "Web one" {
		t.Errorf("chain %+v, want web's t-1 as web-t-1", reply.Chain)
	}
}

// A path as the member's repository knows it finds the member's beads: bv
// tries it again one directory down when it finds nothing as given.
func TestWorkspaceFileBeadsFindsAMemberPath(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)
	for _, path := range []string{"src/web.go", "web/src/web.go"} {
		reply := call[struct {
			TotalBeads  int `json:"total_beads"`
			ClosedBeads []struct {
				BeadID string `json:"bead_id"`
			} `json:"closed_beads"`
		}](t, s, "file_beads", map[string]any{"path": path})
		if reply.TotalBeads != 1 || len(reply.ClosedBeads) != 1 || reply.ClosedBeads[0].BeadID != "web-t-1" {
			t.Errorf("%s: %+v, want web-t-1 alone", path, reply)
		}
	}
}

// Orphans are detected per member repository and merged, so the window counts
// both members' commits.
func TestWorkspaceOrphansWalkEveryMember(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)
	reply := call[struct {
		Window struct {
			Commits int `json:"commits"`
		} `json:"window"`
	}](t, s, "orphans", map[string]any{"orphans_min_score": 0})
	if reply.Window.Commits != 4 {
		t.Errorf("orphan window walked %d commits, want each member's 2: %+v", reply.Window.Commits, reply)
	}
}

// workspaceRoot is the directory a workspace session's `.bv/workspace.yaml`
// sits in.
func workspaceRoot(s *Session) string {
	return filepath.Dir(filepath.Dir(s.source))
}

// readFeedbackLines is a member's correlation_feedback.jsonl, one record a line.
func readFeedbackLines(t *testing.T, path string) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		out = append(out, record)
	}
	return out
}

// vbx-0o1z: a verdict on a link over a workspace is the member's. It is written
// to the store of the member holding the bead, keyed on the member's own id —
// what that member's report reads back — and the explanation and the stats
// read it there. It used to be refused.
func TestWorkspaceCorrelationVerdictIsTheMembers(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)
	root := workspaceRoot(s)
	web := commitsByMessage(t, filepath.Join(root, "web"))
	closeT1 := web["Close t-1"]

	got := call[struct {
		Status string `json:"status"`
		Commit string `json:"commit"`
		Bead   string `json:"bead"`
	}](t, s, "robot_correlation_reject", map[string]any{"arg": closeT1[:8] + ":web-t-1", "by": "test"})
	if got.Status != "rejected" || got.Commit != closeT1 || got.Bead != "web-t-1" {
		t.Fatalf("reject: %+v, want web's commit rejected for web-t-1", got)
	}
	records := readFeedbackLines(t, filepath.Join(root, "web", ".beads", "correlation_feedback.jsonl"))
	if len(records) != 1 || records[0]["bead_id"] != "t-1" || records[0]["commit_sha"] != closeT1 {
		t.Errorf("web's store holds %v, want one verdict on its local t-1", records)
	}
	for _, elsewhere := range []string{filepath.Join(root, "api", ".beads"), filepath.Join(root, ".bv"), root} {
		if _, err := os.Stat(filepath.Join(elsewhere, "correlation_feedback.jsonl")); err == nil {
			t.Errorf("a verdict was written to %s too", elsewhere)
		}
	}

	explained := call[struct {
		Feedback *struct {
			BeadID string `json:"bead_id"`
			Type   string `json:"type"`
		} `json:"feedback"`
		Recommendation string `json:"recommendation"`
	}](t, s, "robot_correlation_explain", map[string]any{"arg": closeT1 + ":web-t-1"})
	if explained.Feedback == nil || explained.Feedback.Type != "reject" || explained.Feedback.BeadID != "web-t-1" {
		t.Errorf("explain: %+v, want web's stored rejection under web-t-1", explained)
	}

	// A commit the report has not linked is confirmed from the member's own
	// repository: HEAD is web's there, which is not api's.
	head := call[struct {
		Commit string `json:"commit"`
	}](t, s, "robot_correlation_confirm", map[string]any{"arg": "HEAD:web-t-1"})
	if head.Commit != closeT1 {
		t.Errorf("HEAD resolved to %s for web-t-1, want web's head %s", head.Commit, closeT1)
	}

	// The app's verdict goes to the same place.
	api := commitsByMessage(t, filepath.Join(root, "api"))
	call[map[string]any](t, s, "correlation_ignore", map[string]any{"sha": api["Close t-1"], "bead_id": "api-t-1"})
	apiRecords := readFeedbackLines(t, filepath.Join(root, "api", ".beads", "correlation_feedback.jsonl"))
	if len(apiRecords) != 1 || apiRecords[0]["bead_id"] != "t-1" || apiRecords[0]["type"] != "ignore" {
		t.Errorf("api's store holds %v, want the ignore on its local t-1", apiRecords)
	}

	// The stats add every member's up, and the verdicts carry the
	// workspace's ids.
	fb := call[struct {
		Feedback []struct {
			BeadID string `json:"bead_id"`
		} `json:"feedback"`
		Stats struct {
			Total     int `json:"total_feedback"`
			Confirmed int `json:"confirmed"`
			Rejected  int `json:"rejected"`
			Ignored   int `json:"ignored"`
		} `json:"stats"`
	}](t, s, "correlation_feedback", nil)
	// web's confirmation replaced its rejection of the same link.
	if fb.Stats.Total != 2 || fb.Stats.Confirmed != 1 || fb.Stats.Ignored != 1 || fb.Stats.Rejected != 0 {
		t.Errorf("stats %+v, want web's confirmation and api's ignore", fb.Stats)
	}
	var ids []string
	for _, f := range fb.Feedback {
		ids = append(ids, f.BeadID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"api-t-1", "web-t-1"}) {
		t.Errorf("verdicts on %v, want api-t-1 and web-t-1", ids)
	}
}

// A bead whose id no member's prefix begins has no store to write to: bv's
// error, wrapped by its dispatcher, before any report is built.
func TestWorkspaceCorrelationVerdictOnAnUnknownBead(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)
	_, err := s.Call("robot_correlation_confirm", []byte(`{"arg":"abc1234:no-such"}`))
	want := `Error handling --robot-confirm-correlation: workspace repository not found for bead "no-such"`
	if err == nil || err.Error() != want {
		t.Errorf("error %v, want %q", err, want)
	}
	// One that a prefix begins is looked for in that member, and not found.
	_, err = s.Call("robot_correlation_confirm", []byte(`{"arg":"abc1234:web-no-such"}`))
	if err == nil || err.Error() != "Bead not found: web-no-such" {
		t.Errorf("error %v, want the bead not found", err)
	}
}

// vbx-0o1z: --robot-commit over a workspace resolves the revision in every
// member's repository and looks the commit up in the one that holds it. It
// used to fail looking for a beads file beside the workspace configuration.
func TestWorkspaceRobotCommitFindsTheMembersCommit(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)
	root := workspaceRoot(s)
	web := commitsByMessage(t, filepath.Join(root, "web"))
	sha := web["Close t-1"]

	got := call[commitPayload](t, s, "commit", map[string]any{"ref": sha[:10]})
	if got.CommitSHA != sha || len(got.RelatedBeads) != 1 || got.RelatedBeads[0].BeadID != "web-t-1" {
		t.Fatalf("commit %s: %+v, want web's commit linked to web-t-1", sha[:10], got)
	}
	if !strings.Contains(got.RelatedBeads[0].RejectCommand, "--workspace=") {
		t.Errorf("reject command %q does not name the workspace", got.RelatedBeads[0].RejectCommand)
	}

	// HEAD names a commit in both repositories.
	_, err := s.Call("commit", []byte(`{"ref":"HEAD"}`))
	want := `Ambiguous commit revision "HEAD" matches 2 workspace repositories; pass --repo <prefix> or an unambiguous commit SHA`
	if err == nil || err.Error() != want {
		t.Errorf("HEAD: %v, want %q", err, want)
	}
	_, err = s.Call("commit", []byte(`{"ref":"no-such"}`))
	if err == nil || err.Error() != "Commit not found: no-such" {
		t.Errorf("no-such: %v, want the commit not found", err)
	}
}

// vbx-i066: under --repo, --robot-commit resolves the revision only in the
// members the filter matches, as bv does — so HEAD, ambiguous across the
// workspace, names the one member's head, and a commit of a member the filter
// excludes is not found.
func TestWorkspaceRobotCommitHonoursRepo(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)
	root := workspaceRoot(s)
	web := commitsByMessage(t, filepath.Join(root, "web"))
	head := web["Close t-1"]

	got := call[commitPayload](t, s, "commit", map[string]any{"ref": "HEAD", "repo": "web"})
	if got.CommitSHA != head {
		t.Errorf("HEAD under --repo web resolved to %s, want web's head %s", got.CommitSHA, head)
	}
	_, err := s.Call("commit", []byte(`{"ref":"`+head[:10]+`","repo":"api"}`))
	if want := "Commit not found: " + head[:10]; err == nil || err.Error() != want {
		t.Errorf("web's commit under --repo api: %v, want %q", err, want)
	}
}
