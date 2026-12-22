package engine

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// openSprintWorkspace builds a two-member workspace, each member holding a
// local `t-1` and a sprint `s1` naming it; `web` also has a sprint of its own.
// The root has no `.beads`.
func openSprintWorkspace(t *testing.T) *Session {
	t.Helper()
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".bv/workspace.yaml", "repos:\n  - name: api\n    path: api\n    prefix: \"api-\"\n"+
		"  - name: web\n    path: web\n    prefix: \"web-\"\n")
	write("api/.beads/issues.jsonl", bead("t-1", "Api one", "open")+"\n")
	write("api/.beads/sprints.jsonl", `{"id":"s1","name":"Api sprint","bead_ids":["t-1"]}`+"\n")
	write("web/.beads/issues.jsonl", bead("t-1", "Web one", "open")+"\n")
	write("web/.beads/sprints.jsonl", `{"id":"s1","name":"Web sprint","bead_ids":["t-1"]}`+"\n"+
		`{"id":"s2","name":"Web only","bead_ids":["t-1"]}`+"\n")

	s, err := Open(OpenConfig{Path: filepath.Join(root, ".bv", "workspace.yaml"), SkipPhase2: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

// A workspace's sprints are every member's, as bv's loadSprintsForContext
// loads them — not the workspace root's `.beads`, which this one does not
// have (vbx-4o5u).
func TestWorkspaceSprintsComeFromEveryMember(t *testing.T) {
	s := openSprintWorkspace(t)

	type sprint struct {
		ID      string   `json:"id"`
		Name    string   `json:"name"`
		BeadIDs []string `json:"bead_ids"`
	}
	list := call[struct {
		SprintCount int      `json:"sprint_count"`
		Sprints     []sprint `json:"sprints"`
	}](t, s, "sprint_list", nil)

	want := []sprint{
		{ID: "api:s1", Name: "[api] Api sprint", BeadIDs: []string{"api-t-1"}},
		{ID: "web:s1", Name: "[web] Web sprint", BeadIDs: []string{"web-t-1"}},
		{ID: "s2", Name: "Web only", BeadIDs: []string{"web-t-1"}},
	}
	if list.SprintCount != len(want) || len(list.Sprints) != len(want) {
		t.Fatalf("sprint list returned %+v, want %+v", list.Sprints, want)
	}
	for i, got := range list.Sprints {
		if got.ID != want[i].ID || got.Name != want[i].Name || !slices.Equal(got.BeadIDs, want[i].BeadIDs) {
			t.Errorf("sprint %d = %+v, want %+v", i, got, want[i])
		}
	}

	shown := call[struct {
		Issues []struct {
			ID string `json:"id"`
		} `json:"issues"`
		Missing []string `json:"missing"`
	}](t, s, "sprint_show", map[string]any{"id": "web:s1"})
	if len(shown.Issues) != 1 || shown.Issues[0].ID != "web-t-1" || len(shown.Missing) != 0 {
		t.Errorf("sprint show web:s1 = %+v, want web-t-1 and nothing missing", shown)
	}
}
