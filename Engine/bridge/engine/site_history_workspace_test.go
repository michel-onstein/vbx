package engine

import (
	"os"
	"path/filepath"
	"slices"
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
	history, err := s.timeTravelHistory(issues, issues)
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
