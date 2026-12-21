package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type priorityBriefShape struct {
	Content    string `json:"content"`
	Path       string `json:"path"`
	IssueCount int    `json:"issue_count"`
}

// vbx-rw1x: bv's --priority-brief, as the engine renders it.
func TestPriorityBriefRendersTheBriefWithoutWriting(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	brief := call[priorityBriefShape](t, s, "priority_brief", map[string]any{})
	if brief.Path != "" {
		t.Errorf("a brief asked for no path wrote %q", brief.Path)
	}
	if !strings.Contains(brief.Content, "Priority Brief") {
		t.Errorf("brief has no heading:\n%.300s", brief.Content)
	}
	if brief.IssueCount == 0 {
		t.Error("brief counts no issues")
	}
}

func TestPriorityBriefWritesItsPath(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	out := filepath.Join(t.TempDir(), "brief.md")
	brief := call[priorityBriefShape](t, s, "priority_brief", map[string]any{"path": out})
	written, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(written) != brief.Content {
		t.Error("the file differs from the content returned")
	}
}

func TestPriorityBriefScopesToAGraphRoot(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	whole := call[priorityBriefShape](t, s, "priority_brief", map[string]any{})
	rooted := call[priorityBriefShape](t, s, "priority_brief", map[string]any{"graph_root": "vbx-3"})
	if whole.Content == rooted.Content {
		t.Error("a --graph-root left the brief unchanged")
	}
	if _, err := s.Call("priority_brief", []byte(`{"graph_root":"no-such-bead"}`)); err == nil {
		t.Error("a root outside the scope produced a brief")
	}
}

// A brief carries no proactive-alerts section unless a saved baseline exists:
// bv passes allowProactiveWithoutBaseline=false here, where a report passes
// true.
func TestPriorityBriefHasNoProactiveAlertsWithoutABaseline(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	brief := call[priorityBriefShape](t, s, "priority_brief", map[string]any{})
	if strings.Contains(brief.Content, "Proactive Alerts") {
		t.Error("a brief without a baseline lists proactive alerts")
	}
	report := call[reportShape](t, s, "export_report", map[string]any{})
	if !strings.Contains(report.Content, "Proactive Alerts") {
		t.Skip("the demo's report has none to contrast")
	}
}

func TestAgentsBlurbIsBvsVersionedText(t *testing.T) {
	s := openDemo(t)
	blurb := call[struct {
		Version int    `json:"version"`
		Content string `json:"content"`
	}](t, s, "agents_blurb", nil)
	if blurb.Version < 1 || !strings.HasPrefix(blurb.Content, "<!-- bv-agent-instructions-v") {
		t.Errorf("blurb v%d starts %.60q", blurb.Version, blurb.Content)
	}
	if !strings.Contains(blurb.Content, "<!-- end-bv-agent-instructions -->") {
		t.Error("blurb has no end marker")
	}
}
