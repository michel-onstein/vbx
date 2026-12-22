package engine

import (
	"slices"
	"testing"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// vbx-3q2e: bv's --repo is a global scope like --label, applied first: the
// beads filterByRepo keeps, their own data hash in the envelope, the filter
// named in `scope` and hashed into scope_hash — and over a workspace only the
// members it matches are walked for history. vbx-cli had no --repo, and the
// engine took none, so every one of these answered over the whole workspace.
// That the bytes are bv's is the parity harness's to prove (the
// `history (workspace)` fixture, under --repo); these pin down the shape.

type repoScopedShape struct {
	DataHash  string `json:"data_hash"`
	ScopeHash string `json:"scope_hash"`
	Scope     *struct {
		Repo string `json:"repo"`
	} `json:"scope"`
	AsOfCommit string `json:"as_of_commit"`
	workspaceHistoryShape
}

func TestRepoScopeNarrowsAWorkspaceHistoryToTheMember(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)
	whole := call[repoScopedShape](t, s, "history", map[string]any{})
	api := call[repoScopedShape](t, s, "history", map[string]any{"repo": "api"})

	if api.Scope == nil || api.Scope.Repo != "api" {
		t.Errorf("scope %+v, want the repo named", api.Scope)
	}
	var apiBeads []model.Issue
	for _, issue := range s.wholeView().issues {
		if issue.ID == "api-t-1" {
			apiBeads = append(apiBeads, issue)
		}
	}
	if want := analysis.ComputeDataHash(apiBeads); api.DataHash != want {
		t.Errorf("data_hash %s, want the api member's beads' own %s", api.DataHash, want)
	}
	if api.ScopeHash == whole.ScopeHash {
		t.Error("scope_hash is the unscoped one; the repo is part of it")
	}
	// Only api's repository is walked: its two commits, its one bead.
	if api.Window.Commits != 2 {
		t.Errorf("window walked %d commits, want api's 2", api.Window.Commits)
	}
	if _, ok := api.Histories["web-t-1"]; ok || len(api.Histories) != 1 {
		t.Errorf("histories %v, want api-t-1's alone", api.Histories)
	}
}

func TestRepoScopeWalksOnlyTheMatchedMembersOrphans(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)
	reply := call[struct {
		Window struct {
			Commits int `json:"commits"`
		} `json:"window"`
	}](t, s, "orphans", map[string]any{"orphans_min_score": 0, "repo": "WEB-"})
	if reply.Window.Commits != 2 {
		t.Errorf("orphan window walked %d commits, want web's 2", reply.Window.Commits)
	}
}

// Under --repo the as_of_commit is the first *matching* member's.
func TestRepoScopeNamesTheMatchedMembersAsOfCommit(t *testing.T) {
	setClock(t, readinessClock)
	s := openWorkspaceHistory(t)
	reply := call[repoScopedShape](t, s, "history", map[string]any{"as_of": "HEAD~1", "repo": "web"})
	if want := memberCommit(t, s, "web", "HEAD~1"); reply.AsOfCommit != want {
		t.Errorf("as_of_commit %s, want web's HEAD~1 %s", reply.AsOfCommit, want)
	}
}

func TestFilterByRepoIsBVs(t *testing.T) {
	issues := []model.Issue{
		{ID: "api-1"}, {ID: "API_2"}, {ID: "apix-3"}, {ID: "web-1"},
		{ID: "x-1", SourceRepo: "api-svc"}, {ID: "y-1", SourceRepo: "."},
	}
	ids := func(kept []model.Issue) []string {
		out := []string{}
		for _, issue := range kept {
			out = append(out, issue.ID)
		}
		return out
	}
	for filter, want := range map[string][]string{
		// A bare prefix is a prefix of the id, case-insensitively — apix-3
		// included, as bv's HasPrefix includes it — or of the source repo.
		"api":  {"api-1", "API_2", "apix-3", "x-1"},
		"api-": {"api-1", "x-1"},
		"WEB":  {"web-1"},
		"nope": {},
		"":     {"api-1", "API_2", "apix-3", "web-1", "x-1", "y-1"},
	} {
		if got := ids(filterByRepo(issues, filter)); !slices.Equal(got, want) {
			t.Errorf("filterByRepo(%q) = %v, want %v", filter, got, want)
		}
	}
}

func TestMemberMatchesRepoFilterIsBVs(t *testing.T) {
	m := sourceLoad{name: "frontend", prefix: "web-"}
	for filter, want := range map[string]bool{
		"": true, "web": true, "WEB-": true, "we": true, "front": true, "frontend": true,
		"api": false, "webx": false,
	} {
		if got := m.matchesRepoFilter(filter); got != want {
			t.Errorf("matchesRepoFilter(%q) = %v, want %v", filter, got, want)
		}
	}
}
