package engine

import (
	"os"
	"path/filepath"
	"testing"
)

// cycleBreakPayload is the part of insights that carries the cycle cuts.
type cycleBreakPayload struct {
	Advanced struct {
		CycleBreak struct {
			CycleCount  int `json:"cycle_count"`
			Suggestions []struct {
				EdgeFrom   string `json:"edge_from"`
				EdgeTo     string `json:"edge_to"`
				Impact     int    `json:"impact"`
				Collateral int    `json:"collateral"`
				Rationale  string `json:"rationale"`
				Action     any    `json:"action"`
			} `json:"suggestions"`
		} `json:"cycle_break"`
	} `json:"advanced_insights"`
}

// A workspace with a cycle gets its cycle cuts, each with the collateral of
// removing it, in insights' advanced_insights; and none carries a command,
// because vbx's engine never resolves the live tracker.
func TestInsightsCarryCycleCuts(t *testing.T) {
	dir := t.TempDir()
	beads := filepath.Join(dir, ".beads")
	if err := os.MkdirAll(beads, 0o755); err != nil {
		t.Fatal(err)
	}
	rows := `{"id":"cy-1","title":"A","status":"open","issue_type":"task","priority":1,"created_at":"2026-05-01T00:00:00Z","updated_at":"2026-05-01T00:00:00Z","dependencies":[{"issue_id":"cy-1","depends_on_id":"cy-2","type":"blocks","created_at":"2026-05-01T00:00:00Z"}]}
{"id":"cy-2","title":"B","status":"open","issue_type":"task","priority":1,"created_at":"2026-05-01T00:00:00Z","updated_at":"2026-05-01T00:00:00Z","dependencies":[{"issue_id":"cy-2","depends_on_id":"cy-1","type":"blocks","created_at":"2026-05-01T00:00:00Z"}]}
{"id":"cy-3","title":"C","status":"open","issue_type":"task","priority":2,"created_at":"2026-05-01T00:00:00Z","updated_at":"2026-05-01T00:00:00Z","dependencies":[{"issue_id":"cy-3","depends_on_id":"cy-1","type":"blocks","created_at":"2026-05-01T00:00:00Z"}]}
`
	if err := os.WriteFile(filepath.Join(beads, "issues.jsonl"), []byte(rows), 0o644); err != nil {
		t.Fatal(err)
	}
	setClock(t, readinessClock)
	s, err := Open(OpenConfig{Path: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	payload := call[cycleBreakPayload](t, s, "insights", nil)
	cb := payload.Advanced.CycleBreak
	if cb.CycleCount == 0 || len(cb.Suggestions) == 0 {
		t.Fatalf("no cycle cuts for a cycle: %+v", cb)
	}
	for _, cut := range cb.Suggestions {
		if cut.EdgeFrom == "" || cut.EdgeTo == "" || cut.Impact < 1 {
			t.Errorf("incomplete cut %+v", cut)
		}
		if cut.Action != nil {
			t.Errorf("cut %s->%s carries a tracker action", cut.EdgeFrom, cut.EdgeTo)
		}
	}
	for i := 1; i < len(cb.Suggestions); i++ {
		if cb.Suggestions[i].Impact == cb.Suggestions[i-1].Impact &&
			cb.Suggestions[i].Collateral < cb.Suggestions[i-1].Collateral {
			t.Errorf("cuts are not ranked by collateral at %d", i)
		}
	}
}
