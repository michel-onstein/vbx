package engine

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

// The data/*.json companions bv's --export-pages writes (vbx-xkm6). The parity
// check compares their bytes with bv's over the demo, sprints, feedback and
// history fixtures; these hold the rules that decide whether each is written.

// exportSiteTo builds the site for s into a fresh directory and returns it.
func exportSiteTo(t *testing.T, s *Session, extra map[string]any) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "site")
	req := map[string]any{"output_dir": out, "include_robot_outputs": true}
	for k, v := range extra {
		req[k] = v
	}
	call[siteShape](t, s, "export_site", req)
	return out
}

// readJSONObject decodes one written file as a JSON object.
func readJSONObject(t *testing.T, path string) map[string]json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	object := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &object); err != nil {
		t.Fatalf("%s is not a JSON object: %v", path, err)
	}
	return object
}

// hasFlags is data/meta.json's has_* flags that are true.
func hasFlags(t *testing.T, out string) []string {
	t.Helper()
	var flags []string
	for key, value := range readJSONObject(t, filepath.Join(out, "data", "meta.json")) {
		if len(key) > 4 && key[:4] == "has_" && string(value) == "true" {
			flags = append(flags, key)
		}
	}
	sort.Strings(flags)
	return flags
}

func TestExportSiteWritesTheForecastAndRecordsIt(t *testing.T) {
	s := openFixture(t)
	out := exportSiteTo(t, s, nil)

	for _, name := range []string{"forecast.json"} {
		object := readJSONObject(t, filepath.Join(out, "data", name))
		for _, key := range []string{"generated_at", "data_hash", "output_format", "scope_hash"} {
			if _, ok := object[key]; !ok {
				t.Errorf("data/%s has no envelope key %q", name, key)
			}
		}
	}
	// bv merges the envelope and the payload into one map, so the keys come
	// out sorted.
	raw, _ := os.ReadFile(filepath.Join(out, "data", "forecast.json"))
	dec := json.NewDecoder(bytes.NewReader(raw))
	_, _ = dec.Token()
	var keys []string
	for dec.More() {
		token, _ := dec.Token()
		keys = append(keys, token.(string))
		var skip json.RawMessage
		_ = dec.Decode(&skip)
	}
	if !sort.StringsAreSorted(keys) {
		t.Errorf("data/forecast.json's keys are not sorted: %v", keys)
	}

	flags := hasFlags(t, out)
	if !hasString(flags, "has_forecast") {
		t.Errorf("meta.json does not record has_forecast: %v", flags)
	}
	// No sprints file, no baseline, no --diff-since, and nothing in this
	// fixture to suggest: none of those four.
	for _, absent := range []string{"sprints.json", "drift.json", "diff.json", "suggestions.json"} {
		if _, err := os.Stat(filepath.Join(out, "data", absent)); err == nil {
			t.Errorf("data/%s was written with nothing to put in it", absent)
		}
	}
	for _, unwanted := range []string{"has_sprints", "has_drift", "has_diff", "has_suggestions"} {
		if hasString(flags, unwanted) {
			t.Errorf("meta.json records %s for a file that is not there", unwanted)
		}
	}
}

// A companion an earlier export wrote is removed when this one has nothing
// to put in it, so the viewer never reads a stale file the flags disown.
func TestExportSitePrunesAStaleCompanion(t *testing.T) {
	s := openFixture(t)
	out := filepath.Join(t.TempDir(), "site")
	if err := os.MkdirAll(filepath.Join(out, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(out, "data", "drift.json")
	if err := os.WriteFile(stale, []byte(`{"stale":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	call[siteShape](t, s, "export_site", map[string]any{"output_dir": out})
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("the stale data/drift.json survived the export: %v", err)
	}
}

func TestExportSiteWritesTheSprints(t *testing.T) {
	now := time.Now().UTC()
	s := openSprintSession(t, now.Add(-72*time.Hour), now.Add(72*time.Hour))
	out := exportSiteTo(t, s, nil)

	var doc struct {
		ActiveSprintID string `json:"active_sprint_id"`
		SprintCount    int    `json:"sprint_count"`
		Sprints        []struct {
			ID     string            `json:"id"`
			Status string            `json:"status"`
			Beads  []json.RawMessage `json:"beads"`
			AtRisk []json.RawMessage `json:"at_risk"`
		} `json:"sprints"`
	}
	raw, err := os.ReadFile(filepath.Join(out, "data", "sprints.json"))
	if err != nil {
		t.Fatalf("no data/sprints.json: %v", err)
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.SprintCount != 1 || len(doc.Sprints) != 1 || doc.ActiveSprintID != "s1" {
		t.Fatalf("sprints = %+v", doc)
	}
	if doc.Sprints[0].Status != "active" || len(doc.Sprints[0].Beads) != 4 {
		t.Errorf("sprint = %+v", doc.Sprints[0])
	}
	if doc.Sprints[0].AtRisk == nil {
		t.Error("at_risk is null; bv writes an empty list")
	}
	if !hasString(hasFlags(t, out), "has_sprints") {
		t.Error("meta.json does not record has_sprints")
	}
}

func TestExportSiteWritesTheDiffSinceARevision(t *testing.T) {
	s := openHistorySession(t)
	out := exportSiteTo(t, s, map[string]any{"diff_since": "HEAD~2"})

	object := readJSONObject(t, filepath.Join(out, "data", "diff.json"))
	var since, to string
	_ = json.Unmarshal(object["diff_since"], &since)
	_ = json.Unmarshal(object["to_revision"], &to)
	if since != "HEAD~2" || to != "HEAD" {
		t.Errorf("diff_since %q, to_revision %q", since, to)
	}
	for _, key := range []string{"resolved_revision", "from_revision", "from_data_hash", "to_data_hash", "diff"} {
		if _, ok := object[key]; !ok {
			t.Errorf("data/diff.json has no %q", key)
		}
	}
	if !hasString(hasFlags(t, out), "has_diff") {
		t.Error("meta.json does not record has_diff")
	}
}

// bv fails the export when the diff cannot be computed, rather than
// publishing a site without the changelog it was asked for.
func TestExportSiteRefusesAnUnknownDiffRevision(t *testing.T) {
	s := openHistorySession(t)
	req, _ := json.Marshal(map[string]any{
		"output_dir": filepath.Join(t.TempDir(), "site"), "diff_since": "no-such-revision",
	})
	if _, err := s.Call("export_site", req); err == nil {
		t.Error("an unknown --diff-since revision exported a site")
	}
}

func hasString(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
