package engine

import (
	"bytes"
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

// vbx-i8ak: under --label, --recipe or --graph-root every file of the
// bundle carries the scoped envelope, and meta.json counts the scope's
// beads. The companions were the whole workspace's, under an unscoped
// envelope, before.
func TestAgentBriefScopesEveryFile(t *testing.T) {
	for _, tc := range []struct {
		name    string
		request map[string]any
		scope   string
	}{
		{"label", map[string]any{"label": "engine"}, `{"label":"engine"}`},
		{"recipe", map[string]any{"recipe": "actionable"}, `{"recipe":"actionable"}`},
		{"graph root", map[string]any{"graph_root": "vbx-3"}, `{"graph_root":"vbx-3"}`},
		// bv's RobotScope names the label before the root.
		{"label and root", map[string]any{"label": "engine", "graph_root": "vbx-3"},
			`{"label":"engine","graph_root":"vbx-3"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setClock(t, readinessClock)
			s := openDemoFull(t)
			dir := filepath.Join(t.TempDir(), "brief")
			request := map[string]any{"output_dir": dir}
			for k, v := range tc.request {
				request[k] = v
			}
			reply := call[agentBriefShape](t, s, "agent_brief", request)
			if reply.Error != "" {
				t.Fatalf("agent brief failed: %+v", reply)
			}
			var meta struct {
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
			unscoped := len(s.issuesForBrief())
			if meta.IssueCount == 0 || meta.IssueCount >= unscoped {
				t.Errorf("meta.json counts %d of %d beads", meta.IssueCount, unscoped)
			}
			for _, name := range meta.Files {
				// history.json is bv's time-travel history, which has no
				// envelope.
				if !strings.HasSuffix(name, ".json") || name == "history.json" {
					continue
				}
				data, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				var envelope struct {
					Scope json.RawMessage `json:"scope"`
				}
				if err := json.Unmarshal(data, &envelope); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				if got := compactJSON(t, envelope.Scope); got != tc.scope {
					t.Errorf("%s names the scope %s, want %s", name, got, tc.scope)
				}
			}
		})
	}
}

// Under a --graph-root the plan and the companions are the subgraph's: no
// bead outside it is planned or suggested.
func TestAgentBriefUnderAGraphRootPlansTheSubgraph(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	dir := filepath.Join(t.TempDir(), "brief")
	reply := call[agentBriefShape](t, s, "agent_brief", map[string]any{"output_dir": dir, "graph_root": "vbx-3"})
	if reply.Error != "" {
		t.Fatalf("agent brief failed: %+v", reply)
	}
	issues, _, _ := s.snapshot()
	subgraph, ok := descendantSubgraph(issues, "vbx-3")
	if !ok {
		t.Fatal("vbx-3 has no subgraph")
	}
	inside := map[string]bool{}
	for _, iss := range subgraph {
		inside[iss.ID] = true
	}
	var plan struct {
		Plan struct {
			Tracks []struct {
				Items []struct {
					ID string `json:"id"`
				} `json:"items"`
			} `json:"tracks"`
		} `json:"plan"`
	}
	raw, err := os.ReadFile(filepath.Join(dir, "plan.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Plan.Tracks) == 0 {
		t.Fatal("plan.json has no track")
	}
	for _, track := range plan.Plan.Tracks {
		for _, item := range track.Items {
			if !inside[item.ID] {
				t.Errorf("plan.json plans %s, outside vbx-3's subgraph", item.ID)
			}
		}
	}
}

func compactJSON(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	if len(raw) == 0 {
		return ""
	}
	var out bytes.Buffer
	if err := json.Compact(&out, raw); err != nil {
		t.Fatal(err)
	}
	return out.String()
}
