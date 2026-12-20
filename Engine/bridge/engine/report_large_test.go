package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/loader"
)

// writeLargeWorkspace writes the shape of the Swift suite's LargeWorkspace
// (Tests/VBXUITests/MainActorStallAuditTests.swift): count beads over a pool
// of labels, each blocked by up to two earlier ones and parented under an
// epic every 50 beads. No git repository, so the report's history walk is
// absent and the time measured is the analysis alone.
func writeLargeWorkspace(t *testing.T, count int) string {
	t.Helper()
	const labelCount = 60
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".beads"), 0o755); err != nil {
		t.Fatal(err)
	}
	statuses := []string{"open", "open", "open", "in_progress", "blocked", "closed", "closed"}
	types := []string{"task", "task", "feature", "bug", "chore"}
	areas := []string{"engine", "list", "graph", "export"}
	var b strings.Builder
	for index := 0; index < count; index++ {
		id := fmt.Sprintf("lg-%d", index)
		created := fmt.Sprintf("2026-0%d-%02dT09:00:00Z", 1+index%9, 1+index%28)
		status := statuses[index%len(statuses)]
		kind := types[index%len(types)]
		if index%50 == 0 {
			kind = "epic"
		}
		record := map[string]any{
			"id":          id,
			"title":       fmt.Sprintf("Large bead %d: %s work", index, areas[index%4]),
			"description": fmt.Sprintf("Generated for the main-actor audit. Bead %d of %d.", index, count),
			"status":      status,
			"issue_type":  kind,
			"priority":    index % 5,
			"created_at":  created,
			"updated_at":  created,
			"labels": []string{
				fmt.Sprintf("label-%d", index%labelCount),
				fmt.Sprintf("label-%d", (index*7+3)%labelCount),
			},
			"assignee": fmt.Sprintf("agent-%d", index%12),
		}
		if status == "closed" {
			record["closed_at"] = created
		}
		var deps []map[string]any
		depend := func(other int, kind string) {
			if other < 0 || other == index {
				return
			}
			deps = append(deps, map[string]any{
				"issue_id": id, "depends_on_id": fmt.Sprintf("lg-%d", other),
				"type": kind, "created_at": created,
			})
		}
		if index > 0 {
			depend((index*31+7)%index, "blocks")
		}
		if index > 10 && index%3 == 0 {
			depend(index-1-(index%10), "blocks")
		}
		if index%50 != 0 {
			depend((index/50)*50, "parent-child")
		}
		if len(deps) > 0 {
			record["dependencies"] = deps
		}
		line, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	writeFile(t, filepath.Join(dir, ".beads", "issues.jsonl"), b.String())
	return dir
}

// An export of a 3,000-bead workspace took over five minutes, where it now
// takes about five seconds, nearly all of it bv's own detectors (vbx-m39s.3).
// The bound is two minutes, not a few seconds: CI's macOS runner, running this
// alongside the Swift suite, took 37.8 s where a laptop takes 5 s. The old cost,
// over five minutes on that laptop, still cannot hide under it.
func TestExportReportOnALargeWorkspaceIsFast(t *testing.T) {
	if testing.Short() {
		t.Skip("generates and exports a 3,000-bead workspace")
	}
	dir := writeLargeWorkspace(t, 3000)
	s, err := Open(OpenConfig{Path: dir})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(s.Close)

	start := time.Now()
	r := call[reportShape](t, s, "export_report", map[string]any{"format": "markdown"})
	elapsed := time.Since(start)
	t.Logf("export of 3,000 beads: %v", elapsed)
	if !strings.Contains(r.Content, "Global Backlog Capacity") {
		t.Error("the export has no decision intel; the bound measured nothing")
	}
	if elapsed > 2*time.Minute {
		t.Errorf("export of 3,000 beads took %v; want well under two minutes", elapsed)
	}
}

// generateSuggestions stops bv's dependency detection and cycle filter early;
// what it returns must be what bv's GenerateAllSuggestionsAt returns, over the
// fixtures, a generated workspace, a candidate subset, and caps that make
// missingDependencies grow its detection cap more than once.
func TestGenerateSuggestionsMatchesBV(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	workspaces := map[string]string{"large-300": writeLargeWorkspace(t, 300)}
	for _, name := range []string{"demo", "readiness", "sprints", "search"} {
		path, err := filepath.Abs(filepath.Join("..", "..", "..", "Fixtures", name))
		if err != nil {
			t.Fatal(err)
		}
		workspaces[name] = path
	}
	for name, dir := range workspaces {
		issues, err := loader.LoadIssuesFromFile(filepath.Join(dir, ".beads", "issues.jsonl"))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		all := make(map[string]bool, len(issues))
		even := make(map[string]bool, len(issues))
		for i, iss := range issues {
			all[iss.ID] = true
			if i%2 == 0 {
				even[iss.ID] = true
			}
		}
		cases := map[string]func(*analysis.SuggestAllConfig){
			"report": func(c *analysis.SuggestAllConfig) {
				c.MinConfidence, c.MaxSuggestions, c.CandidateIDs = 0.6, 20, all
			},
			"half the candidates": func(c *analysis.SuggestAllConfig) {
				c.MinConfidence, c.MaxSuggestions, c.CandidateIDs = 0.6, 20, even
			},
			"no candidates set": func(c *analysis.SuggestAllConfig) {},
			"wide caps": func(c *analysis.SuggestAllConfig) {
				c.MaxSuggestions, c.CandidateIDs = 500, even
				c.Dependencies.MaxSuggestions = 200
			},
			"one dependency": func(c *analysis.SuggestAllConfig) {
				c.CandidateIDs = all
				c.Dependencies.MaxSuggestions = 1
			},
			"dependencies only": func(c *analysis.SuggestAllConfig) {
				c.CandidateIDs = even
				c.FilterType = analysis.SuggestionMissingDependency
			},
		}
		for label, tweak := range cases {
			config := analysis.DefaultSuggestAllConfig()
			tweak(&config)
			want, err := json.Marshal(analysis.GenerateAllSuggestionsAt(issues, config, "hash", now))
			if err != nil {
				t.Fatal(err)
			}
			got, err := json.Marshal(generateSuggestions(issues, config, "hash", now))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(want) {
				t.Errorf("%s, %s: generateSuggestions differs from bv\n got %s\nwant %s", name, label, got, want)
			}
		}
	}
}
