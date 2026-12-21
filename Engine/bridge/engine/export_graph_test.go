package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type exportGraphShape struct {
	Path    string `json:"path"`
	Format  string `json:"format"`
	Nodes   int    `json:"nodes"`
	Edges   int    `json:"edges"`
	Content string `json:"content"`
}

// vbx-qajc: bv's --export-graph, as the engine renders it.
func TestExportGraphWritesTheInteractivePage(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	out := filepath.Join(t.TempDir(), "graph.html")
	got := call[exportGraphShape](t, s, "export_graph", map[string]any{"path": out})
	if got.Format != "html" || got.Path != out || got.Nodes == 0 {
		t.Fatalf("unexpected reply %+v", got)
	}
	page, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), "const DATA = ") {
		t.Error("the page carries no graph data")
	}
}

func TestExportGraphInlineReturnsThePageWithoutWriting(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	dir := t.TempDir()
	t.Chdir(dir)
	got := call[exportGraphShape](t, s, "export_graph", map[string]any{"path": "html", "inline": true})
	if !strings.Contains(got.Content, "const DATA = ") {
		t.Error("inline export returned no page")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("inline export left files behind: %v", entries)
	}
}

func TestExportGraphScopesToAGraphRoot(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	whole := call[exportGraphShape](t, s, "export_graph", map[string]any{"path": "html", "inline": true})
	rooted := call[exportGraphShape](t, s, "export_graph",
		map[string]any{"path": "html", "inline": true, "graph_root": "vbx-3"})
	if rooted.Nodes >= whole.Nodes {
		t.Errorf("a --graph-root left %d of %d nodes", rooted.Nodes, whole.Nodes)
	}
	if _, err := s.Call("export_graph", []byte(`{"path":"html","inline":true,"graph_root":"no-such-bead"}`)); err == nil {
		t.Error("a root outside the scope produced a graph")
	}
}

func TestExportGraphRefusesAnEmptyScopeAndWarnsAboutTheLabel(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	_, err := s.Call("export_graph", []byte(`{"path":"html","inline":true,"label":"no-such-label"}`))
	if err == nil || !strings.Contains(err.Error(), "No issues to export (check filters)") ||
		!strings.HasPrefix(err.Error(), `Warning: No issues found with label "no-such-label"`) {
		t.Errorf("empty scope error = %v", err)
	}
}

func TestExportGraphDiffSinceNeedsAnHTMLTarget(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	out := filepath.Join(t.TempDir(), "graph.svg")
	_, err := s.Call("export_graph", []byte(`{"path":"`+out+`","diff_since":"HEAD~1"}`))
	if err == nil || !strings.Contains(err.Error(), "--diff-since is only supported for interactive HTML") {
		t.Errorf("diff-since beside .svg = %v", err)
	}
}

func TestExportGraphWritesAStaticSnapshot(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	out := filepath.Join(t.TempDir(), "graph.svg")
	got := call[exportGraphShape](t, s, "export_graph", map[string]any{"path": out})
	if got.Format != "svg" {
		t.Errorf("format = %q", got.Format)
	}
	if data, err := os.ReadFile(out); err != nil || !strings.Contains(string(data), "<svg") {
		t.Errorf("no svg written: %v", err)
	}
}
