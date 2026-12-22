package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type agentBriefShape struct {
	Written   []string `json:"written"`
	Announced bool     `json:"announced"`
	Error     string   `json:"error"`
}

// vbx-glz9: bv's --agent-brief writes its bundle and a meta.json naming
// every file it wrote, in bv's order.
func TestAgentBriefWritesTheBundle(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	dir := filepath.Join(t.TempDir(), "brief")
	reply := call[agentBriefShape](t, s, "agent_brief", map[string]any{"output_dir": dir})
	if reply.Error != "" || !reply.Announced {
		t.Fatalf("agent brief failed: %+v", reply)
	}
	var meta struct {
		DataHash   string   `json:"data_hash"`
		IssueCount int      `json:"issue_count"`
		Files      []string `json:"files"`
	}
	raw, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	want := []string{"triage.json", "insights.json", "brief.md", "helpers.md", "plan.json"}
	if !slices.Equal(meta.Files[:len(want)], want) || meta.Files[len(meta.Files)-1] != "meta.json" {
		t.Errorf("meta.json lists %v", meta.Files)
	}
	for _, name := range meta.Files {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("meta.json lists %s, which was not written", name)
		}
	}
	if meta.DataHash == "" || meta.IssueCount == 0 {
		t.Errorf("meta.json has no envelope or count: %s", raw)
	}
	// bv indents the envelope-wrapped JSON, and the triage carries the
	// track and label groupings the brief asks for.
	triage, _ := os.ReadFile(filepath.Join(dir, "triage.json"))
	if !strings.HasPrefix(string(triage), "{\n  \"") {
		t.Errorf("triage.json is not indented: %.40q", triage)
	}
	for _, key := range []string{`"recommendations_by_track"`, `"recommendations_by_label"`} {
		if !strings.Contains(string(triage), key) {
			t.Errorf("triage.json has no %s", key)
		}
	}
	if helpers, _ := os.ReadFile(filepath.Join(dir, "helpers.md")); !strings.HasPrefix(string(helpers), "# jq Helper Snippets") {
		t.Errorf("helpers.md is not bv's: %.40q", helpers)
	}
	if reply.Written[0] != "triage.json" || !slices.Contains(reply.Written, "meta.json") {
		t.Errorf("progress lines %v", reply.Written)
	}
}

// A file an earlier bundle wrote and this one does not is removed, as bv's
// pruneManagedDirFile removes it, so meta.json never sits beside a stale
// companion.
func TestAgentBriefPrunesAStaleCompanion(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	dir := t.TempDir()
	stale := filepath.Join(dir, "sprints.json")
	if err := os.WriteFile(stale, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	call[agentBriefShape](t, s, "agent_brief", map[string]any{"output_dir": dir})
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Error("a demo bundle, which has no sprints, kept an earlier sprints.json")
	}
}

// bv refuses a symlinked output directory before it writes anything.
func TestAgentBriefRefusesASymlinkedDirectory(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	root := t.TempDir()
	link := filepath.Join(root, "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	reply := call[agentBriefShape](t, s, "agent_brief", map[string]any{"output_dir": link})
	if !strings.HasPrefix(reply.Error, "Error creating directory: refusing symlink output directory") || reply.Announced {
		t.Errorf("symlinked directory: %+v", reply)
	}
}

// A revision --diff-since cannot resolve fails before the directory exists.
func TestAgentBriefRefusesABadRevisionBeforeWriting(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	dir := filepath.Join(t.TempDir(), "brief")
	reply := call[agentBriefShape](t, s, "agent_brief", map[string]any{
		"output_dir": dir, "diff_since": "no-such-revision-anywhere",
	})
	if !strings.HasPrefix(reply.Error, "Error computing diff since no-such-revision-anywhere") || reply.Announced {
		t.Errorf("bad revision: %+v", reply)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Error("a failed diff still created the directory")
	}
}
