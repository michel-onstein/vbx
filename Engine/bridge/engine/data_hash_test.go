package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
)

// bv v0.27.0 hashes more of a bead into data_hash than v0.26.0 did — the
// creator, close reason and the ephemeral, pinned and template flags, and each
// dependency's created_at and created_by. A beads.db reader that skips them
// reports a different hash for the same store, which is what moved every
// SQLite fixture's hash under the bump.
func TestLoadSQLiteReadsWhatV027HashesIntoDataHash(t *testing.T) {
	issues, errs, dropped := loadStore(t,
		`CREATE TABLE issues (id TEXT PRIMARY KEY, title TEXT, status TEXT, priority INTEGER,
			created_at DATETIME, created_by TEXT, updated_at DATETIME, close_reason TEXT,
			ephemeral INTEGER, pinned INTEGER, is_template INTEGER)`,
		`CREATE TABLE dependencies (issue_id TEXT, depends_on_id TEXT, type TEXT,
			created_at DATETIME, created_by TEXT)`,
		`INSERT INTO issues VALUES ('a-1','One','closed',2,'2026-01-01T00:00:00Z','alice',
			'2026-01-02T00:00:00Z','done',1,1,1)`,
		`INSERT INTO issues VALUES ('a-2','Two','open',2,'2026-01-01T00:00:00Z','',
			'2026-01-02T00:00:00Z','',0,0,0)`,
		`INSERT INTO dependencies VALUES ('a-2','a-1','blocks','2026-01-03T04:05:06Z','bob')`,
	)
	if errs != 0 || len(dropped) != 0 {
		t.Fatalf("errors %d, dropped %v", errs, dropped)
	}
	byID := map[string]int{}
	for i, issue := range issues {
		byID[issue.ID] = i
	}
	one, two := issues[byID["a-1"]], issues[byID["a-2"]]
	if one.CreatedBy != "alice" || one.CloseReason != "done" || !one.Ephemeral || !one.Pinned || !one.IsTemplate {
		t.Errorf("a-1 = created_by %q, close_reason %q, ephemeral %v, pinned %v, template %v",
			one.CreatedBy, one.CloseReason, one.Ephemeral, one.Pinned, one.IsTemplate)
	}
	if two.Ephemeral || two.Pinned || two.IsTemplate {
		t.Errorf("a-2 flags = %v %v %v, want none", two.Ephemeral, two.Pinned, two.IsTemplate)
	}
	if len(two.Dependencies) != 1 || two.Dependencies[0].CreatedBy != "bob" ||
		two.Dependencies[0].CreatedAt.UTC().Format("2006-01-02T15:04:05Z") != "2026-01-03T04:05:06Z" {
		t.Fatalf("a-2 dependencies = %+v, want the row's created_at and created_by", two.Dependencies)
	}

	// The same beads as JSONL — which bv's own loader reads whole — hash the
	// same, so the two sources agree on data_hash.
	jsonl := `{"id":"a-1","title":"One","status":"closed","priority":2,"issue_type":"task",` +
		`"created_at":"2026-01-01T00:00:00Z","created_by":"alice","updated_at":"2026-01-02T00:00:00Z",` +
		`"close_reason":"done","ephemeral":true,"pinned":true,"is_template":true}` + "\n" +
		`{"id":"a-2","title":"Two","status":"open","priority":2,"issue_type":"task",` +
		`"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-02T00:00:00Z","dependencies":[` +
		`{"issue_id":"a-2","depends_on_id":"a-1","type":"blocks","created_at":"2026-01-03T04:05:06Z","created_by":"bob"}]}` + "\n"
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".beads"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".beads", "issues.jsonl"), []byte(jsonl), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(OpenConfig{Path: dir, SkipPhase2: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	fromJSONL := call[struct {
		DataHash string `json:"data_hash"`
	}](t, s, "info", nil).DataHash
	if got := analysis.ComputeDataHash(issues); got != fromJSONL {
		t.Errorf("the beads.db hashes %s, the same beads as JSONL %s", got, fromJSONL)
	}
}

// bv v0.27.0 stamps every robot envelope under --graph-root with the hash of
// the subgraph, names the root in scope and carries it in scope_hash. The
// values are bv v0.27.0's own over Fixtures/demo.
func TestGraphRootHashesTheSubgraph(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	for _, c := range []struct {
		method string
		req    map[string]any
		data   string
		scope  string
	}{
		{"graph_export", map[string]any{"root": "vbx-3"},
			"6ee7989a45c70c76611bae6c0664462046a3f2e1a567c6e6d7d0640215b4acd2",
			"16bbe49de1a3907f93dbf2931894a05769606d05290d788ccb2eec06261ba63e"},
		{"graph_export", map[string]any{"root": "vbx-3", "depth": 1},
			"19c0830b37554cfbe336ebc95e2835b49433e662e49d3c35a12d2e0651408944",
			"e504ff9f09e2d3917f12397672f83f498219f125917edaea247c3859d0ef96e4"},
		{"triage", map[string]any{"graph_root": "vbx-3"},
			"c9551cc29dd6d2d8fd2d77339ccd8d41637be0e7eea287c2d49d549fd30b29d2",
			"5acaf0fde9ffbd098805bfe1c2d302f6b8b59b8dcf64dba61339dd6ae19fa067"},
		{"next", map[string]any{"graph_root": "vbx-3"},
			"c9551cc29dd6d2d8fd2d77339ccd8d41637be0e7eea287c2d49d549fd30b29d2",
			"5acaf0fde9ffbd098805bfe1c2d302f6b8b59b8dcf64dba61339dd6ae19fa067"},
	} {
		got := call[scopeEnvelope](t, s, c.method, c.req)
		if got.DataHash != c.data || got.ScopeHash != c.scope {
			t.Errorf("%s %v: data_hash %s, scope_hash %s, want bv's %s and %s",
				c.method, c.req, got.DataHash, got.ScopeHash, c.data, c.scope)
		}
		if got.Scope == nil || got.Scope.GraphRoot != "vbx-3" {
			t.Errorf("%s %v: scope = %+v, want graph_root vbx-3", c.method, c.req, got.Scope)
		}
	}

	// Without a root the envelope names no scope.
	if got := call[scopeEnvelope](t, s, "graph_export", nil); got.Scope != nil {
		t.Errorf("an unrooted graph names a scope: %+v", got.Scope)
	}
}

// A root outside the beads is bv's "Root issue not found", where vbx used to
// answer with the whole ranking.
func TestGraphRootOfAnUnknownBeadIsRefused(t *testing.T) {
	s := openDemoFull(t)
	for _, c := range []struct {
		method string
		req    map[string]any
	}{
		{"triage", map[string]any{"graph_root": "no-such-bead"}},
		{"next", map[string]any{"graph_root": "no-such-bead"}},
		{"graph_export", map[string]any{"root": "no-such-bead"}},
	} {
		_, err := s.Call(c.method, mustJSON(t, c.req))
		if err == nil || !strings.Contains(err.Error(), "Root issue not found: no-such-bead") {
			t.Errorf("%s %v: error = %v, want bv's Root issue not found", c.method, c.req, err)
		}
	}
}

// bv scans the whole project for orphans and stamps the report with the
// unscoped data hash — a full SHA-256, not the correlator's short one — under
// any label or recipe, and for an --as-of revision the revision's own hash.
func TestOrphansUnderARecipeOrAsOfCarryTheUnscopedDataHash(t *testing.T) {
	s := openHistorySession(t)
	type hashed struct {
		DataHash string `json:"data_hash"`
	}
	whole := call[hashed](t, s, "orphans", nil)
	if len(whole.DataHash) != 64 {
		t.Fatalf("orphans data_hash = %q, want bv's full SHA-256", whole.DataHash)
	}
	if got := call[hashed](t, s, "orphans", map[string]any{"label": "docs"}); got.DataHash != whole.DataHash {
		t.Errorf("orphans --label docs data_hash = %s, want the unscoped %s", got.DataHash, whole.DataHash)
	}
	if got := call[hashed](t, s, "orphans", map[string]any{"recipe": "actionable"}); got.DataHash != whole.DataHash {
		t.Errorf("orphans --recipe data_hash = %s, want the unscoped %s", got.DataHash, whole.DataHash)
	}

	past := call[hashed](t, s, "orphans", map[string]any{"as_of": "HEAD~1"})
	if len(past.DataHash) != 64 || past.DataHash == whole.DataHash {
		t.Errorf("orphans --as-of HEAD~1 data_hash = %q, want the revision's own full hash", past.DataHash)
	}
	if got := call[hashed](t, s, "orphans", map[string]any{"as_of": "HEAD~1", "label": "docs"}); got.DataHash != past.DataHash {
		t.Errorf("orphans --as-of --label data_hash = %s, want the unscoped revision's %s", got.DataHash, past.DataHash)
	}
}

// bv v0.30.0 keeps a --graph-root under a recipe that selected nothing only
// where the root is one the recipe credits unblocks to, or matches the
// recipe's status and domain filters; otherwise "Root issue not found". The
// recipe here keeps closed beads of priority 3, which the demo's rooted
// subgraphs hold none of: vbx-2 is closed, so it matches and answers empty,
// and vbx-3 is in progress, so it is refused (vbx-ibc9).
func TestGraphRootUnderARecipeThatSelectedNothingFallsBackToTheRootsOwnMatch(t *testing.T) {
	s := openDemoFull(t)
	path := filepath.Join(t.TempDir(), "closed-p3.yml")
	if err := os.WriteFile(path, []byte(
		"name: closed-p3\nfilters:\n  status: [closed]\n  priority: [3]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"plan", "priority", "alerts"} {
		if _, err := s.Call(method, mustJSON(t, map[string]any{"recipe": path, "graph_root": "vbx-2"})); err != nil {
			t.Errorf("%s: a root matching the recipe's filters is refused: %v", method, err)
		}
		_, err := s.Call(method, mustJSON(t, map[string]any{"recipe": path, "graph_root": "vbx-3"}))
		if err == nil || !strings.Contains(err.Error(), "Root issue not found: vbx-3") {
			t.Errorf("%s: error = %v, want bv's Root issue not found for a root the recipe does not match", method, err)
		}
	}
}

// bv v0.30.0 extracts a --graph-root's descendants before it applies the
// recipe, in triage and next as in every other command, so the root is
// checked against the label alone and the recipe selects within the subgraph.
// vbx-2 is closed, so actionable does not pick it, but vbx-3 below it is
// actionable: bv answers with vbx-3. vbx-15 is closed and roots nothing
// actionable, which is still "Root issue not found". Triage and next once
// checked the root against the recipe's picks and refused vbx-2 (vbx-amqi).
func TestGraphRootUnderARecipeIsExtractedBeforeTheRecipeInTriage(t *testing.T) {
	s := openDemoFull(t)
	scope := map[string]any{"recipe": "actionable", "graph_root": "vbx-2"}
	triage := call[feedbackTriageShape](t, s, "triage", scope)
	if want := []string{"vbx-3"}; !slices.Equal(triage.order(), want) {
		t.Errorf("triage --graph-root vbx-2 --recipe actionable ranks %v, want bv's %v", triage.order(), want)
	}
	next := call[struct {
		Diagnostic *struct {
			ID string `json:"id"`
		} `json:"diagnostic_top_pick"`
	}](t, s, "next", scope)
	if next.Diagnostic == nil || next.Diagnostic.ID != "vbx-3" {
		t.Errorf("next --graph-root vbx-2 --recipe actionable = %+v, want bv's vbx-3", next.Diagnostic)
	}
	for _, method := range []string{"triage", "next"} {
		_, err := s.Call(method, mustJSON(t, map[string]any{"recipe": "actionable", "graph_root": "vbx-15"}))
		if err == nil || !strings.Contains(err.Error(), "Root issue not found: vbx-15") {
			t.Errorf("%s: error = %v, want bv's Root issue not found for a root with nothing actionable", method, err)
		}
	}
}

// The beads a recipe pick is credited with unblocking are filtered by the
// recipe's type, assignee and repo as well as its tags and id prefix (bv
// v0.30.0's RecipeUnblockIDs). Only vbx-3 is michel's and unfinished, so under
// this recipe it unblocks nothing michel's; before the fix the unfiltered
// credit gave it all six (vbx-n8pu).
func TestRecipeUnblockCreditHonoursTypeAssigneeAndRepoFilters(t *testing.T) {
	s := openDemoFull(t)
	path := filepath.Join(t.TempDir(), "mine.yml")
	if err := os.WriteFile(path, []byte(
		"name: mine\nfilters:\n  status: [open, in_progress]\n  type: [feature, task]\n  assignee: [michel]\n  repo: [vbx]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	type priorityShape struct {
		Recommendations []struct {
			IssueID string `json:"issue_id"`
			WhatIf  struct {
				DirectUnblocks int `json:"direct_unblocks"`
			} `json:"what_if"`
		} `json:"recommendations"`
	}
	got := call[priorityShape](t, s, "priority", map[string]any{"recipe": path})
	for _, r := range got.Recommendations {
		if r.WhatIf.DirectUnblocks > 1 {
			t.Errorf("%s unblocks %d under a recipe filtering to michel's beads, want credit only within the filter", r.IssueID, r.WhatIf.DirectUnblocks)
		}
	}
}
