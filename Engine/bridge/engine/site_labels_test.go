package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// data/labels.json and --pages-include-closed=false (vbx-88l0). The parity
// check compares the bytes with bv's on every fixture; these hold the rules
// that decide what the file carries.

// siteLabelsFixture adds a closed bead whose only label no open bead carries.
const siteLabelsFixture = fixture +
	`{"id":"f","title":"Foxtrot","status":"closed","issue_type":"task","priority":2,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-04T00:00:00Z","closed_at":"2026-01-04T00:00:00Z","labels":["legacy"]}
`

func openSiteLabelsFixture(t *testing.T) *Session {
	t.Helper()
	dir := t.TempDir()
	beads := filepath.Join(dir, ".beads")
	if err := os.MkdirAll(beads, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(beads, "issues.jsonl"), []byte(siteLabelsFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(OpenConfig{Path: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

type siteLabelsShape struct {
	TotalLabels int `json:"total_labels"`
	Labels      []struct {
		Label         string `json:"label"`
		AttentionRank int    `json:"attention_rank"`
	} `json:"labels"`
	Flow struct {
		Labels []string `json:"labels"`
	} `json:"flow"`
}

func readSiteLabels(t *testing.T, out string) siteLabelsShape {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(out, "data", "labels.json"))
	if err != nil {
		t.Fatalf("data/labels.json was not written: %v", err)
	}
	var doc siteLabelsShape
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func labelNames(doc siteLabelsShape) map[string]bool {
	names := map[string]bool{}
	for _, entry := range doc.Labels {
		names[entry.Label] = true
	}
	return names
}

func TestExportSiteWritesTheLabelsAndRecordsThem(t *testing.T) {
	s := openSiteLabelsFixture(t)
	out := exportSiteTo(t, s, nil)
	doc := readSiteLabels(t, out)

	names := labelNames(doc)
	for _, want := range []string{"core", "infra", "docs", "legacy"} {
		if !names[want] {
			t.Errorf("data/labels.json has no %q: %v", want, names)
		}
	}
	if doc.TotalLabels != len(doc.Labels) {
		t.Errorf("total_labels %d for %d labels", doc.TotalLabels, len(doc.Labels))
	}
	// Ranks are renumbered 1..N once the list is filtered and sorted.
	for i, entry := range doc.Labels {
		if entry.AttentionRank != i+1 {
			t.Errorf("label %d (%s) has attention_rank %d", i, entry.Label, entry.AttentionRank)
		}
	}
	if flags := hasFlags(t, out); !hasString(flags, "has_labels") {
		t.Errorf("meta.json does not record has_labels: %v", flags)
	}
}

// Under --pages-include-closed=false the site carries the open beads alone:
// a label only a closed bead carries is not exported, and the count the
// export reports is the open beads'.
func TestExportSiteWithoutClosedBeads(t *testing.T) {
	s := openSiteLabelsFixture(t)
	out := filepath.Join(t.TempDir(), "site")
	shape := call[siteShape](t, s, "export_site", map[string]any{
		"output_dir": out, "include_robot_outputs": true, "include_closed": false,
	})
	if shape.IssueCount != 5 {
		t.Errorf("issue_count %d, want the 5 open beads", shape.IssueCount)
	}
	doc := readSiteLabels(t, out)
	if names := labelNames(doc); names["legacy"] {
		t.Errorf("a label only a closed bead carries was exported: %v", names)
	}
	for _, label := range doc.Flow.Labels {
		if label == "legacy" {
			t.Errorf("the flow names a label no exported bead carries: %v", doc.Flow.Labels)
		}
	}

	// And with the flag at its default, the closed bead is there.
	all := call[siteShape](t, s, "export_site", map[string]any{
		"output_dir": filepath.Join(t.TempDir(), "all"), "include_closed": true,
	})
	if all.IssueCount != 6 {
		t.Errorf("issue_count %d with closed beads included, want 6", all.IssueCount)
	}
}

// No exported bead carries a label: no file, and no flag pointing at one.
func TestExportSiteWritesNoLabelsWithoutLabels(t *testing.T) {
	s := openSiteLabelsFixture(t)
	issues, _, stats := s.snapshot()
	bare := append(issues[:0:0], issues...)
	for i := range bare {
		bare[i].Labels = nil
	}
	data, err := s.exportLabelsPayload(exportScope{}, bare, bare, stats, "", robotNow())
	if err != nil || data != nil {
		t.Errorf("labels for unlabelled beads: %q, %v", data, err)
	}
}
