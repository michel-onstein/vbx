package engine

import (
	"os"
	"path/filepath"
	"testing"
)

// A data file opened from outside a .beads directory has no project
// directory (vbx-1ueu). Its grandparent used to stand in, so recipes, the
// baseline and the sprints were read from and written to a directory above
// the file — possibly another workspace's.
func TestBareDataFileHasNoProjectDirectory(t *testing.T) {
	root := t.TempDir()
	exports := filepath.Join(root, "exports")
	if err := os.MkdirAll(exports, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(exports, "issues.jsonl")
	if err := os.WriteFile(file, []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}
	// Another workspace sits where the grandparent logic would have looked.
	other := filepath.Join(root, ".beads")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "sprints.jsonl"),
		[]byte(`{"id":"s1","name":"Not ours"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := Open(OpenConfig{Path: file})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(s.Close)

	if got := s.projectDir(); got != "" {
		t.Fatalf("projectDir = %q, want none", got)
	}
	for _, method := range []string{"sprint_list", "baseline_info", "baseline_save", "alerts", "drift", "history"} {
		if _, err := s.Call(method, nil); err == nil {
			t.Errorf("%s succeeded for a bare data file, want it unavailable", method)
		}
	}
	if _, err := s.Call("recipe_save", []byte(`{"name":"mine","recipe":{"name":"mine"}}`)); err == nil {
		t.Error("recipe_save succeeded for a bare data file")
	}

	// Nothing was written above the file, and nothing beside it.
	if _, err := os.Stat(filepath.Join(root, ".bv")); !os.IsNotExist(err) {
		t.Errorf("a .bv directory appeared above the data file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(exports, ".bv")); !os.IsNotExist(err) {
		t.Errorf("a .bv directory appeared beside the data file: %v", err)
	}
}

func TestProjectDirOfBeadsAndWorkspaceSources(t *testing.T) {
	for _, tc := range []struct{ source, kind, want string }{
		{"/p/.beads/issues.jsonl", "jsonl", "/p"},
		{"/p/.beads/beads.db", "sqlite", "/p"},
		{"/p/.bv/workspace.yaml", "workspace", "/p"},
		{"/p/exports/issues.jsonl", "jsonl", ""},
		{"/p/issues.jsonl", "jsonl", ""},
		{"/p/.beads/workspace.yaml", "workspace", ""},
		{"", "jsonl", ""},
	} {
		if got := projectDirOf(tc.source, tc.kind); got != tc.want {
			t.Errorf("projectDirOf(%q, %q) = %q, want %q", tc.source, tc.kind, got, tc.want)
		}
	}
}
