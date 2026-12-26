package engine

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	"github.com/go-git/go-git/v5"
)

// vbx-q8hg: --diff-since over a multi-repository workspace resolves the
// revision in each member's own repository and compares each member's beads
// at its own commit with the current ones, as bv v0.30.0's
// loadWorkspaceHistoricalDiffSource does. Before, the engine refused it
// (ADR-028). That the bytes are bv's is the parity harness's to prove (the
// `history (workspace)` fixture); these pin down the shape.

// reopenRepoAt is newRepoAt over a member that is already a repository, to
// commit on top of it.
func reopenRepoAt(t *testing.T, dir string, start time.Time) *repoBuilder {
	t.Helper()
	repo, err := git.PlainOpen(dir)
	if err != nil {
		t.Fatalf("open %s: %v", dir, err)
	}
	tree, err := repo.Worktree()
	if err != nil {
		t.Fatalf("worktree: %v", err)
	}
	return &repoBuilder{t: t, dir: dir, repo: repo, tree: tree, when: start}
}

func closedIDs(diff *scopedDiffResult) []string {
	ids := []string{}
	for _, issue := range diff.diff.ClosedIssues {
		ids = append(ids, issue.ID)
	}
	sort.Strings(ids)
	return ids
}

// Both members closed their t-1 since their own HEAD~1, so both show closed,
// and the revision named is the first member's commit.
func TestWorkspaceDiffSinceComparesEachMemberAtItsOwnCommit(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)

	diff, err := s.scopedDiff("HEAD~1", scopeRequest{})
	if err != nil {
		t.Fatalf("a workspace diff was refused: %v", err)
	}
	if got := closedIDs(diff); strings.Join(got, ",") != "api-t-1,web-t-1" {
		t.Errorf("closed since HEAD~1 %v, want both members' t-1", got)
	}
	if want := memberCommit(t, s, "api", "HEAD~1"); diff.revision != want {
		t.Errorf("revision %s, want api's HEAD~1 %s", diff.revision, want)
	}
	if len(diff.diff.NewIssues) != 0 {
		t.Errorf("new issues %v: the members' beads were read from the root, not each member", diff.diff.NewIssues)
	}

	// The engine call answers too, where it used to refuse.
	reply := call[struct {
		ResolvedRevision string `json:"resolved_revision"`
	}](t, s, "diff", map[string]any{"revision": "HEAD~1"})
	if reply.ResolvedRevision != diff.revision {
		t.Errorf("diff call resolved %q, want %q", reply.ResolvedRevision, diff.revision)
	}
}

// Under --repo only the matching member names the revision, and only its
// beads are compared.
func TestWorkspaceDiffSinceHonoursRepo(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)

	diff, err := s.scopedDiff("HEAD~1", scopeRequest{Repo: "web"})
	if err != nil {
		t.Fatal(err)
	}
	if got := closedIDs(diff); strings.Join(got, ",") != "web-t-1" {
		t.Errorf("closed under --repo web %v, want web-t-1 alone", got)
	}
	if want := memberCommit(t, s, "web", "HEAD~1"); diff.revision != want {
		t.Errorf("revision %s, want web's HEAD~1 %s", diff.revision, want)
	}
}

// A member the revision does not resolve in fails the comparison when --repo
// matches it, and is passed over when it does not, as bv's are.
func TestWorkspaceDiffSinceFailsOnlyForAMatchingMember(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)
	root := filepath.Dir(filepath.Dir(s.source))
	web := reopenRepoAt(t, filepath.Join(root, "web"), time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC))
	web.write("src/web.go", "v3\n")
	web.commit("Touch web", "ada")

	// web has HEAD~2, api does not.
	if _, err := s.scopedDiff("HEAD~2", scopeRequest{}); err == nil ||
		!strings.Contains(err.Error(), "loading workspace issues at HEAD~2") ||
		!strings.Contains(err.Error(), "in workspace repo api") {
		t.Errorf("HEAD~2 unscoped = %v, want api's failure to resolve it", err)
	}
	if _, err := s.scopedDiff("HEAD~2", scopeRequest{Repo: "web"}); err != nil {
		t.Errorf("HEAD~2 under --repo web = %v, want api passed over", err)
	}
}

// The historical side's readiness sees a member's tombstones, qualified to
// the workspace's ids, so a deleted blocker counts as resolved there as it
// does in a single repository.
func TestWorkspaceAsOfKeepsTombstoneStubsForReadiness(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)
	root := filepath.Dir(filepath.Dir(s.source))
	api := reopenRepoAt(t, filepath.Join(root, "api"), time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC))
	api.write(".beads/issues.jsonl", bead("t-1", "Api one", "closed")+"\n"+bead("t-2", "Gone", "tombstone")+"\n")
	api.commit("Delete t-2", "ada")

	info, err := s.workspaceAsOf("HEAD", "")
	if err != nil {
		t.Fatal(err)
	}
	var stub *model.Issue
	for i := range info.authority {
		if info.authority[i].ID == "api-t-2" {
			stub = &info.authority[i]
		}
	}
	if stub == nil || !stub.Status.IsTombstone() {
		t.Fatalf("authority %v has no tombstone stub for api-t-2", info.authority)
	}
	for _, issue := range info.issues {
		if issue.ID == "api-t-2" {
			t.Errorf("the tombstone is among the visible beads: %v", info.issues)
		}
	}
	if len(info.authority) != len(info.issues)+1 {
		t.Errorf("authority %d records, want the %d visible and one stub", len(info.authority), len(info.issues))
	}
}
