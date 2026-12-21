package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Dicklesworthstone/beads_viewer/pkg/agents"
)

func agentsCall(t *testing.T, dir string, req map[string]any) agentsActionReply {
	t.Helper()
	req["work_dir"] = dir
	raw, _ := json.Marshal(req)
	out, err := agentsAction(raw)
	if err != nil {
		t.Fatal(err)
	}
	var reply agentsActionReply
	if err := json.Unmarshal(out, &reply); err != nil {
		t.Fatal(err)
	}
	return reply
}

// The question bv asks before it writes is returned, not answered, and
// nothing is written until it is asked again with force (vbx-frrg).
func TestAgentsAddAsksBeforeItWrites(t *testing.T) {
	t.Setenv("BV_NO_SAVED_CONFIG", "1")
	dir := t.TempDir()
	path := filepath.Join(dir, "AGENTS.md")
	if err := os.WriteFile(path, []byte("# Project\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	asked := agentsCall(t, dir, map[string]any{"action": "add"})
	if !strings.HasPrefix(asked.Prompt, "Append blurb to ") || !strings.HasSuffix(asked.Prompt, "AGENTS.md? [Y/n]: ") {
		t.Errorf("prompt = %q", asked.Prompt)
	}
	if text, _ := os.ReadFile(path); string(text) != "# Project\n" {
		t.Errorf("the file changed before the answer: %q", text)
	}
	done := agentsCall(t, dir, map[string]any{"action": "add", "force": true})
	if done.Prompt != "" || done.ExitCode != 0 || !strings.HasPrefix(done.Stdout, "Appended beads workflow instructions to ") {
		t.Errorf("forced add = %+v", done)
	}
	if text, _ := os.ReadFile(path); !strings.Contains(string(text), agents.AgentBlurb) {
		t.Error("the blurb was not written")
	}
}

// Robot mode answers with a document, and never asks.
func TestAgentsRobotModeIsADocumentAndNeverAsks(t *testing.T) {
	t.Setenv("BV_NO_SAVED_CONFIG", "1")
	dir := t.TempDir()
	reply := agentsCall(t, dir, map[string]any{"action": "add", "robot": true})
	if reply.Prompt != "" || reply.ExitCode != 0 {
		t.Fatalf("reply = %+v", reply)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(reply.Stdout), &doc); err != nil {
		t.Fatalf("stdout is not JSON: %q", reply.Stdout)
	}
	if doc["created"] != true || doc["modified"] != true || doc["action"] != "add" {
		t.Errorf("document = %v", doc)
	}
}

// With no action bv checks, and says what it found.
func TestAgentsCheckIsTheDefault(t *testing.T) {
	t.Setenv("BV_NO_SAVED_CONFIG", "1")
	reply := agentsCall(t, t.TempDir(), map[string]any{"dry_run": true})
	if reply.ExitCode != 0 || !strings.HasPrefix(reply.Stdout, "No agent file found (searched up to 3 parent directories from ") {
		t.Errorf("reply = %+v", reply)
	}
}

// A blurb whose markers do not pair is refused for every writing action.
func TestAgentsRefuseAMalformedBlurb(t *testing.T) {
	t.Setenv("BV_NO_SAVED_CONFIG", "1")
	dir := t.TempDir()
	broken := "<!-- bv-agent-instructions-v8 -->\nno end marker\n"
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"add", "update", "remove"} {
		reply := agentsCall(t, dir, map[string]any{"action": action, "force": true})
		if reply.ExitCode != 1 || !strings.Contains(reply.Stderr, "malformed bv blurb markers") {
			t.Errorf("%s: %+v", action, reply)
		}
	}
	if text, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md")); string(text) != broken {
		t.Errorf("a refused action changed the file: %q", text)
	}
}
