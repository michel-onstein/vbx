package engine

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

// vbx-jaek: --as-of over a multi-repository workspace resolves the revision
// in each member's own repository, reads each member's beads at its own
// commit and walks each from there, as bv v0.30.0's
// loadWorkspaceHistoricalAsOf and workspaceSourceRevision do. That the bytes
// are bv's is the parity harness's to prove (the `history (workspace)`
// fixture); these pin down the shape.

// memberCommit is the commit a revision names in one member's repository.
func memberCommit(t *testing.T, s *Session, member, rev string) string {
	t.Helper()
	root := filepath.Dir(filepath.Dir(s.source))
	repo, err := git.PlainOpen(filepath.Join(root, member))
	if err != nil {
		t.Fatal(err)
	}
	hash, err := repo.ResolveRevision(plumbing.Revision(rev))
	if err != nil {
		t.Fatal(err)
	}
	return hash.String()
}

func TestWorkspaceHistoryAsOfWalksEachMemberFromItsOwnCommit(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)
	reply := call[struct {
		SourcePath string `json:"source_path"`
		SourceKind string `json:"source_kind"`
		AsOf       string `json:"as_of"`
		AsOfCommit string `json:"as_of_commit"`
		workspaceHistoryShape
	}](t, s, "history", map[string]any{"as_of": "HEAD~1"})

	// bv names the first member's commit, and keeps the workspace's source.
	if want := memberCommit(t, s, "api", "HEAD~1"); reply.AsOfCommit != want {
		t.Errorf("as_of_commit %s, want api's HEAD~1 %s", reply.AsOfCommit, want)
	}
	if reply.AsOf != "HEAD~1" || reply.SourceKind != "workspace" || !strings.HasSuffix(reply.SourcePath, "workspace.yaml") {
		t.Errorf("envelope as_of %q, source %q (%s); want HEAD~1 over the workspace's yaml",
			reply.AsOf, reply.SourcePath, reply.SourceKind)
	}
	// Each member walks one commit — its own HEAD~1 — not the other's.
	if reply.Window.Commits != 2 {
		t.Errorf("window walked %d commits, want one per member", reply.Window.Commits)
	}
	for _, id := range []string{"api-t-1", "web-t-1"} {
		if _, ok := reply.Histories[id]; !ok {
			t.Errorf("%s has no history; histories: %v", id, reply.Histories)
		}
	}
}

// The beads are each member's at its own commit: both t-1s were open then.
func TestWorkspaceAsOfReadsEachMembersBeadsAtTheRevision(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)
	v, err := s.viewAsOf("HEAD~1", scopeRequest{})
	if err != nil {
		t.Fatal(err)
	}
	statuses := map[string]string{}
	for _, issue := range v.issues {
		statuses[issue.ID] = string(issue.Status)
	}
	if statuses["api-t-1"] != "open" || statuses["web-t-1"] != "open" || len(statuses) != 2 {
		t.Errorf("beads at HEAD~1 %v, want api-t-1 and web-t-1, both open", statuses)
	}
	for _, m := range v.asOf.members {
		if want := memberCommit(t, s, m.name, "HEAD~1"); m.asOfCommit != want {
			t.Errorf("member %s resolved %s, want its own HEAD~1 %s", m.name, m.asOfCommit, want)
		}
	}
}

// A member that cannot resolve the revision fails the load, naming it, as
// bv's does.
func TestWorkspaceAsOfFailsWhenAMemberCannotResolve(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)
	_, err := s.Call("history", []byte(`{"as_of":"HEAD~2"}`))
	if err == nil || !strings.Contains(err.Error(), "in workspace repo api") {
		t.Errorf("history as of HEAD~2 = %v, want api's failure to resolve it", err)
	}
}
