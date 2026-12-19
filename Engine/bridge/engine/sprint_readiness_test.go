package engine

import (
	"path/filepath"
	"testing"
)

type readinessRow struct {
	ID        string `json:"id"`
	Claimable bool   `json:"claimable"`
	NotReady  bool   `json:"not_ready"`
	IsBlocked bool   `json:"is_blocked"`
}

func openSprintsFixture(t *testing.T) *Session {
	t.Helper()
	setClock(t, readinessClock)
	path, err := filepath.Abs(filepath.Join("..", "..", "..", "Fixtures", "sprints"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(OpenConfig{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func notReadyIDs(rows []readinessRow) []string {
	ids := []string{}
	for _, r := range rows {
		if r.NotReady {
			ids = append(ids, r.ID)
		}
	}
	return ids
}

// bv v0.30.0 annotates each burndown at_risk entry with readiness: an open
// bead carrying a --robot-not-ready-labels label is not_ready. Without the
// flag nothing is.
func TestBurndownAtRiskCarriesNotReady(t *testing.T) {
	s := openSprintsFixture(t)
	type burned struct {
		AtRisk []readinessRow `json:"at_risk"`
	}
	plain := call[burned](t, s, "burndown", map[string]any{"id": "spr-sprint-2"})
	if len(plain.AtRisk) == 0 || len(notReadyIDs(plain.AtRisk)) != 0 {
		t.Fatalf("at_risk without labels = %+v, want entries and none not_ready", plain.AtRisk)
	}
	marked := call[burned](t, s, "burndown",
		map[string]any{"id": "spr-sprint-2", "not_ready_labels": "needs-design"})
	if got := notReadyIDs(marked.AtRisk); len(got) != 1 || got[0] != "spr-9" {
		t.Errorf("not_ready at-risk beads = %v, want [spr-9]", got)
	}
}

// Sprint show carries bv v0.30.0's at_risk and per-bead readiness.
func TestSprintShowCarriesReadiness(t *testing.T) {
	s := openSprintsFixture(t)
	type shown struct {
		AtRisk []readinessRow `json:"at_risk"`
		Beads  []readinessRow `json:"beads"`
	}
	got := call[shown](t, s, "sprint_show",
		map[string]any{"id": "spr-sprint-2", "not_ready_labels": "needs-design"})
	if ids := notReadyIDs(got.AtRisk); len(ids) != 1 || ids[0] != "spr-9" {
		t.Errorf("sprint show at_risk not_ready = %v, want [spr-9]", ids)
	}
	if ids := notReadyIDs(got.Beads); len(ids) != 1 || ids[0] != "spr-9" {
		t.Errorf("sprint show beads not_ready = %v, want [spr-9]", ids)
	}
	byID := map[string]readinessRow{}
	for _, b := range got.Beads {
		byID[b.ID] = b
	}
	if !byID["spr-5"].IsBlocked || byID["spr-6"].IsBlocked || byID["spr-1"].IsBlocked {
		t.Errorf("is_blocked = spr-5 %v, spr-6 %v, closed spr-1 %v; want true, false, false",
			byID["spr-5"].IsBlocked, byID["spr-6"].IsBlocked, byID["spr-1"].IsBlocked)
	}
	if _, ghost := byID["spr-ghost"]; ghost {
		t.Error("a bead the workspace no longer has is listed among the beads")
	}
}
