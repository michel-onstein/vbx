package engine

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	_ "modernc.org/sqlite"
)

// makeBeadsDB builds a store with the column shape a current beads.db has,
// including the columns vbx does not read, so the projection logic is
// exercised against a realistic schema rather than a minimal one.
func makeBeadsDB(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "beads.db")

	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	stmts := []string{
		`CREATE TABLE issues (
			id TEXT PRIMARY KEY, content_hash TEXT, title TEXT, description TEXT,
			design TEXT, acceptance_criteria TEXT, notes TEXT, status TEXT,
			priority INTEGER, issue_type TEXT, assignee TEXT, owner TEXT,
			estimated_minutes INTEGER, created_at DATETIME, created_by TEXT,
			updated_at DATETIME, closed_at DATETIME, due_at DATETIME,
			defer_until DATETIME, external_ref TEXT, source_repo TEXT,
			deleted_at DATETIME, compaction_level INTEGER, original_size INTEGER)`,
		`CREATE TABLE dependencies (
			issue_id TEXT, depends_on_id TEXT, type TEXT,
			created_at DATETIME, created_by TEXT)`,
		`CREATE TABLE labels (issue_id TEXT, label TEXT)`,
		`CREATE TABLE comments (
			id TEXT, issue_id TEXT, author TEXT, text TEXT, created_at DATETIME)`,

		`INSERT INTO issues (id,title,description,status,priority,issue_type,assignee,
			estimated_minutes,created_at,updated_at,defer_until)
		 VALUES ('s-1','First','desc one','open',1,'task','michel',60,
			'2026-01-01T00:00:00Z','2026-02-01T00:00:00Z','2099-01-01T00:00:00Z')`,
		`INSERT INTO issues (id,title,status,priority,issue_type,created_at,updated_at)
		 VALUES ('s-2','Second','closed',0,'bug',
			'2026-01-02T00:00:00Z','2026-02-02T00:00:00Z')`,
		// A deleted row, as br writes one: status tombstone and deleted_at.
		// It loads — a deleted blocker is a resolved one — and the session
		// keeps it out of analysis.
		`INSERT INTO issues (id,title,status,issue_type,deleted_at)
		 VALUES ('s-gone','Deleted','tombstone','task','2026-03-01T00:00:00Z')`,

		`INSERT INTO dependencies (issue_id,depends_on_id,type)
		 VALUES ('s-1','s-2','blocks')`,
		// A legacy row with no type: must still count as blocking.
		`INSERT INTO dependencies (issue_id,depends_on_id,type) VALUES ('s-1','s-2','')`,
		// A dangling target must not crash the load.
		`INSERT INTO dependencies (issue_id,depends_on_id,type)
		 VALUES ('s-1','s-missing','blocks')`,

		`INSERT INTO labels (issue_id,label) VALUES ('s-1','core')`,
		`INSERT INTO labels (issue_id,label) VALUES ('s-1','infra')`,
		`INSERT INTO comments (id,issue_id,author,text,created_at)
		 VALUES ('c1','s-1','michel','a comment','2026-01-05T00:00:00Z')`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("exec %q: %v", s, err)
		}
	}
	return path
}

func TestLoadSQLite(t *testing.T) {
	path := makeBeadsDB(t, t.TempDir())

	issues, _, _, err := LoadSQLite(path)
	if err != nil {
		t.Fatalf("LoadSQLite: %v", err)
	}

	if len(issues) != 3 {
		t.Fatalf("got %d issues, want 3 (the deleted row is kept, as bv keeps it)", len(issues))
	}

	byID := map[string]int{}
	for i, it := range issues {
		byID[it.ID] = i
	}
	// Regression (vbx-hjz): the loader used to drop rows with deleted_at, so a
	// bead blocked only by a deleted one waited on a missing blocker for ever.
	if gone, ok := byID["s-gone"]; !ok || issues[gone].Status != "tombstone" {
		t.Error("the deleted row was not loaded as a tombstone")
	}

	first := issues[byID["s-1"]]
	if first.Title != "First" || first.Description != "desc one" {
		t.Errorf("text fields wrong: %+v", first)
	}
	if first.Assignee != "michel" {
		t.Errorf("assignee = %q", first.Assignee)
	}
	if first.Priority != 1 {
		t.Errorf("priority = %d, want 1", first.Priority)
	}
	if first.EstimatedMinutes == nil || *first.EstimatedMinutes != 60 {
		t.Errorf("estimated_minutes not read")
	}
	if first.CreatedAt.IsZero() || first.UpdatedAt.IsZero() {
		t.Errorf("timestamps not parsed: %v / %v", first.CreatedAt, first.UpdatedAt)
	}
	// Regression (vbx-hjz): defer_until was not read, so a bead deferred into
	// the future read as ready from beads.db and not from the JSONL.
	if first.DeferUntil == nil || first.DeferUntil.Year() != 2099 {
		t.Errorf("defer_until not read: %v", first.DeferUntil)
	}
	if len(first.Labels) != 2 {
		t.Errorf("labels = %v, want 2", first.Labels)
	}
	if len(first.Comments) != 1 || first.Comments[0].Text != "a comment" {
		t.Errorf("comments not loaded: %+v", first.Comments)
	}
	if len(first.Dependencies) != 3 {
		t.Errorf("dependencies = %d, want 3 (including the dangling one)", len(first.Dependencies))
	}

	// The empty-typed dependency must still block, matching bv's rule.
	blocking := 0
	for _, d := range first.Dependencies {
		if d.Type.IsBlocking() {
			blocking++
		}
	}
	if blocking != 3 {
		t.Errorf("%d blocking deps, want 3 (empty type blocks)", blocking)
	}
}

func TestLoadSQLiteMissingFile(t *testing.T) {
	if _, _, _, err := LoadSQLite(filepath.Join(t.TempDir(), "nope.db")); err == nil {
		t.Error("expected an error for a missing database")
	}
}

func TestSessionOpensSQLiteWorkspace(t *testing.T) {
	// An empty issues.jsonl next to a populated beads.db is the normal shape
	// in bd-managed repos; discovery must not stop at the empty JSONL.
	dir := t.TempDir()
	beads := filepath.Join(dir, ".beads")
	if err := os.MkdirAll(beads, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(beads, "issues.jsonl"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	makeBeadsDB(t, beads)

	s, err := Open(OpenConfig{Path: dir})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	raw, err := s.Call("info", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(raw); !contains(got, `"kind":"sqlite"`) {
		t.Errorf("expected the sqlite source to be chosen, got %s", got)
	}
	// issue_count is every record, the tombstone included; the analysis set
	// leaves it out, as bv's does.
	if got := string(raw); !contains(got, `"issue_count":3`) {
		t.Errorf("expected 3 records, got %s", got)
	}
	if issues, _, _ := s.snapshot(); len(issues) != 2 {
		t.Errorf("analysis set has %d beads, want 2 without the tombstone", len(issues))
	}
}

// TestLoadSQLiteHonoursTheTombstoneColumn: an older schema marks a deleted
// row with a `tombstone` flag rather than its status, and bv reads it.
func TestLoadSQLiteHonoursTheTombstoneColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "beads.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE issues (id TEXT PRIMARY KEY, title TEXT, status TEXT, tombstone INTEGER)`,
		`INSERT INTO issues VALUES ('t-1','Kept','open',0), ('t-2','Flagged','open',1)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	issues, _, _, err := LoadSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 2 || issues[0].Status != "open" || issues[1].Status != "tombstone" {
		t.Errorf("loaded %+v, want t-1 open and t-2 a tombstone", issues)
	}
}

// TestLoadSQLiteOrdersAsBvDoes is the regression test for vbx-dj4: the
// loader sorted by id, so on a beads.db every tie-break downstream (alerts,
// a label's issue list and top issue) came out in a different order from
// bv's. bv's reader orders by updated_at DESC and, since bv 0.26, breaks a
// tie by id (vbx-rst: the 0.25 rule left ties in SQLite's row order, which
// is what this loader then matched); by id alone where there is no
// updated_at.
func TestLoadSQLiteOrdersAsBvDoes(t *testing.T) {
	open := func(t *testing.T, stmts ...string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "beads.db")
		db, err := sql.Open("sqlite", "file:"+path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		for _, stmt := range stmts {
			if _, err := db.Exec(stmt); err != nil {
				t.Fatalf("exec %q: %v", stmt, err)
			}
		}
		return path
	}
	ids := func(t *testing.T, path string) []string {
		t.Helper()
		issues, _, _, err := LoadSQLite(path)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, it := range issues {
			out = append(out, it.ID)
		}
		return out
	}

	t.Run("newest update first, ties by id", func(t *testing.T) {
		// Inserted so that neither insertion order nor numeric order is the
		// answer. o-9 and o-10 tie: inserted o-9 first, numerically o-9
		// first, but bv 0.26 breaks the tie by id as a string — o-10.
		path := open(t,
			`CREATE TABLE issues (id TEXT PRIMARY KEY, title TEXT, status TEXT, updated_at DATETIME)`,
			`INSERT INTO issues VALUES ('o-2','Oldest','open','2026-01-01T00:00:00Z')`,
			`INSERT INTO issues VALUES ('o-11','Newest','open','2026-03-01T00:00:00Z')`,
			`INSERT INTO issues VALUES ('o-9','Tied A','open','2026-02-01T00:00:00Z')`,
			`INSERT INTO issues VALUES ('o-10','Tied B','open','2026-02-01T00:00:00Z')`,
		)
		got := ids(t, path)
		want := []string{"o-11", "o-10", "o-9", "o-2"}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("order = %v, want %v (bv's updated_at DESC, id)", got, want)
		}
	})

	t.Run("by id without updated_at", func(t *testing.T) {
		path := open(t,
			`CREATE TABLE issues (id TEXT PRIMARY KEY, title TEXT, status TEXT)`,
			`INSERT INTO issues VALUES ('o-2','B','open'), ('o-11','A','open')`,
		)
		got := ids(t, path)
		want := []string{"o-11", "o-2"}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("order = %v, want %v (bv's fallback orders by id)", got, want)
		}
	})
}

// TestLoadSQLiteReadsDueDateAndOrdersCommentsAsBv026 locks in two more rules
// of bv 0.26's rewritten SQLite read (vbx-rst): an older store's `due_date`
// is read where there is no `due_at` — while a present `due_at` wins even
// when NULL — and an issue's comments come back by created_at, then id.
func TestLoadSQLiteReadsDueDateAndOrdersCommentsAsBv026(t *testing.T) {
	load := func(t *testing.T, stmts ...string) map[string]*model.Issue {
		t.Helper()
		path := filepath.Join(t.TempDir(), "beads.db")
		db, err := sql.Open("sqlite", "file:"+path)
		if err != nil {
			t.Fatal(err)
		}
		for _, stmt := range stmts {
			if _, err := db.Exec(stmt); err != nil {
				t.Fatalf("exec %q: %v", stmt, err)
			}
		}
		db.Close()
		issues, _, _, err := LoadSQLite(path)
		if err != nil {
			t.Fatal(err)
		}
		byID := map[string]*model.Issue{}
		for i := range issues {
			byID[issues[i].ID] = &issues[i]
		}
		return byID
	}

	t.Run("due_date without due_at", func(t *testing.T) {
		byID := load(t,
			`CREATE TABLE issues (id TEXT PRIMARY KEY, title TEXT, status TEXT, due_date DATETIME)`,
			`INSERT INTO issues VALUES ('d-1','Due','open','2026-05-01T00:00:00Z')`,
		)
		due := byID["d-1"].DueDate
		if due == nil || due.Month() != 5 {
			t.Errorf("due_date not read: %v", due)
		}
	})

	t.Run("a present due_at wins, even NULL", func(t *testing.T) {
		byID := load(t,
			`CREATE TABLE issues (id TEXT PRIMARY KEY, title TEXT, status TEXT, due_at DATETIME, due_date DATETIME)`,
			`INSERT INTO issues VALUES ('d-1','Due','open',NULL,'2026-05-01T00:00:00Z')`,
		)
		if due := byID["d-1"].DueDate; due != nil {
			t.Errorf("due_date read past a present due_at: %v", due)
		}
	})

	t.Run("comments by created_at, then id", func(t *testing.T) {
		byID := load(t,
			`CREATE TABLE issues (id TEXT PRIMARY KEY, title TEXT, status TEXT)`,
			`INSERT INTO issues VALUES ('c-1','Commented','open')`,
			`CREATE TABLE comments (id TEXT, issue_id TEXT, author TEXT, text TEXT, created_at DATETIME)`,
			// Inserted out of order: newest first, then a tie broken by id.
			`INSERT INTO comments VALUES ('k3','c-1','a','third','2026-01-03T00:00:00Z')`,
			`INSERT INTO comments VALUES ('k2','c-1','a','second (tie)','2026-01-01T00:00:00Z')`,
			`INSERT INTO comments VALUES ('k1','c-1','a','first (tie)','2026-01-01T00:00:00Z')`,
		)
		var got []string
		for _, c := range byID["c-1"].Comments {
			got = append(got, c.ID)
		}
		if want := []string{"k1", "k2", "k3"}; fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("comment order = %v, want %v", got, want)
		}
	})
}

func contains(haystack, needle string) bool {
	return len(haystack) >= len(needle) &&
		(haystack == needle || len(needle) == 0 || indexOf(haystack, needle) >= 0)
}

func indexOf(h, n string) int {
	for i := 0; i+len(n) <= len(h); i++ {
		if h[i:i+len(n)] == n {
			return i
		}
	}
	return -1
}

// openWALWriter makes the beads.db fixture a WAL database and returns a
// connection holding it open with automatic checkpoints off — br partway
// through its life, or a br that exited before checkpointing. A commit made
// on it reaches the -wal only, never the main file, for as long as it is open.
func openWALWriter(t *testing.T, path string) *sql.DB {
	t.Helper()
	w, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=wal_autocheckpoint(0)")
	if err != nil {
		t.Fatal(err)
	}
	w.SetMaxOpenConns(1)
	t.Cleanup(func() { w.Close() })
	var mode string
	if err := w.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode = %q, %v; want wal", mode, err)
	}
	return w
}

func titleOf(issues []model.Issue, id string) string {
	for _, it := range issues {
		if it.ID == id {
			return it.Title
		}
	}
	return ""
}

// TestLoadSQLiteSeesUncheckpointedWALCommits is the regression test for
// vbx-i76: the reader opened beads.db with immutable=1, which tells SQLite the
// file cannot change, so it ignored the -wal and a commit br had not yet
// checkpointed was invisible — the app showed a bead as it was before the edit.
func TestLoadSQLiteSeesUncheckpointedWALCommits(t *testing.T) {
	path := makeBeadsDB(t, t.TempDir())
	w := openWALWriter(t, path)
	if _, err := w.Exec(`UPDATE issues SET title = 'First, edited' WHERE id = 's-1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Exec(`INSERT INTO labels (issue_id,label) VALUES ('s-2','wal-only')`); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path + "-wal")
	if err != nil || info.Size() <= walHeaderSize {
		t.Fatalf("the edit did not stay in the WAL: %v, %v", info, err)
	}

	issues, _, dropped, err := LoadSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := titleOf(issues, "s-1"); got != "First, edited" {
		t.Errorf("s-1 title = %q, want the WAL-only edit %q", got, "First, edited")
	}
	var labels []string
	for _, it := range issues {
		if it.ID == "s-2" {
			labels = it.Labels
		}
	}
	if len(labels) != 1 || labels[0] != "wal-only" {
		t.Errorf("s-2 labels = %v, want the WAL-only label", labels)
	}
	if len(dropped) != 0 {
		t.Errorf("a WAL-aware read warned: %v", dropped)
	}

	// The immutable DSN is what the reader used to open, and it still misses
	// the edit: the test above fails against it.
	old, _, _, err := loadSQLiteWith(path, sqliteImmutableDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	if got := titleOf(old, "s-1"); got != "First" {
		t.Errorf("immutable read saw %q; the fixture no longer exercises the WAL", got)
	}
}

// TestLoadSQLiteReportsAWALItCannotRead: where the -wal cannot be opened — a
// sandboxed build granted beads.db alone — the loader falls back to reading
// the main file, and says the result may be stale instead of presenting it as
// current.
func TestLoadSQLiteReportsAWALItCannotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file whatever its mode")
	}
	path := makeBeadsDB(t, t.TempDir())
	w := openWALWriter(t, path)
	if _, err := w.Exec(`UPDATE issues SET title = 'First, edited' WHERE id = 's-1'`); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path+"-wal", 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path+"-wal", 0o644) })

	issues, _, dropped, err := LoadSQLite(path)
	if err != nil {
		t.Fatalf("no fallback: %v", err)
	}
	if got := titleOf(issues, "s-1"); got != "First" {
		t.Errorf("s-1 title = %q, want the checkpointed %q", got, "First")
	}
	if len(dropped) != 1 || !strings.Contains(dropped[0], "write-ahead log") {
		t.Errorf("warnings = %v, want one naming the unread write-ahead log", dropped)
	}
}

func TestWALMayHoldCommits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "beads.db")
	if walMayHoldCommits(path) {
		t.Error("no -wal at all reported as holding commits")
	}
	if err := os.WriteFile(path+"-wal", make([]byte, walHeaderSize), 0o644); err != nil {
		t.Fatal(err)
	}
	if walMayHoldCommits(path) {
		t.Error("a header-only -wal reported as holding commits")
	}
	if err := os.WriteFile(path+"-wal", make([]byte, 4152), 0o644); err != nil {
		t.Fatal(err)
	}
	if !walMayHoldCommits(path) {
		t.Error("a -wal with frames reported as empty")
	}
}

// loadStore builds a store from stmts and loads it.
func loadStore(t *testing.T, stmts ...string) ([]model.Issue, int, []string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "beads.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}
	db.Close()
	issues, stats, dropped, err := LoadSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	return issues, stats.Errors, dropped
}

const readErrIssues = `CREATE TABLE issues (id TEXT PRIMARY KEY, title TEXT, status TEXT, priority INTEGER)`

// A dependencies table whose columns cannot be read is a read error, not "no
// dependencies": the latter reads every blocked bead as ready (vbx-ak4z).
func TestLoadSQLiteReportsAnUnreadableDependenciesTable(t *testing.T) {
	_, errs, dropped := loadStore(t, readErrIssues,
		`INSERT INTO issues (id,title,status) VALUES ('a','A','open')`,
		`CREATE TABLE dependencies (src TEXT, dst TEXT)`)
	if errs != 1 || len(dropped) != 1 || !strings.Contains(dropped[0], "missing issue_id or depends_on_id") {
		t.Fatalf("errors=%d dropped=%v", errs, dropped)
	}
}

// An absent optional table is a store with none of that data, which bv
// accepts without a warning.
func TestLoadSQLiteAcceptsAbsentRelatedTables(t *testing.T) {
	issues, errs, dropped := loadStore(t, readErrIssues,
		`INSERT INTO issues (id,title,status) VALUES ('a','A','open')`)
	if len(issues) != 1 || errs != 0 || len(dropped) != 0 {
		t.Fatalf("issues=%d errors=%d dropped=%v", len(issues), errs, dropped)
	}
}

// A related table whose query fails (a column renamed) is counted and
// warned of, not returned as empty.
func TestLoadSQLiteReportsARelatedQueryThatFails(t *testing.T) {
	issues, errs, dropped := loadStore(t, readErrIssues,
		`INSERT INTO issues (id,title,status) VALUES ('a','A','open')`,
		`CREATE TABLE comments (id TEXT, issue_id TEXT, author TEXT, body TEXT, created_at TEXT)`,
		`CREATE TABLE labels (issue_id TEXT, name TEXT)`)
	if errs != 2 || len(dropped) != 2 || len(issues) != 1 {
		t.Fatalf("issues=%d errors=%d dropped=%v", len(issues), errs, dropped)
	}
	if !strings.Contains(dropped[0], "labels") || !strings.Contains(dropped[1], "comments") {
		t.Fatalf("warnings %v", dropped)
	}
}

// bv reads the dependency type from dependency_type first, then type, then
// takes it as empty (which blocks).
func TestLoadSQLiteSelectsTheDependencyTypeColumnAsBvDoes(t *testing.T) {
	for _, tc := range []struct {
		name, schema, insert, want string
	}{
		{"dependency_type", `CREATE TABLE dependencies (issue_id TEXT, depends_on_id TEXT, dependency_type TEXT)`,
			`INSERT INTO dependencies VALUES ('a','b','related')`, "related"},
		{"type", `CREATE TABLE dependencies (issue_id TEXT, depends_on_id TEXT, type TEXT)`,
			`INSERT INTO dependencies VALUES ('a','b','parent-child')`, "parent-child"},
		{"neither", `CREATE TABLE dependencies (issue_id TEXT, depends_on_id TEXT)`,
			`INSERT INTO dependencies VALUES ('a','b')`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			issues, errs, _ := loadStore(t, readErrIssues,
				`INSERT INTO issues (id,title,status) VALUES ('a','A','open')`,
				`INSERT INTO issues (id,title,status) VALUES ('b','B','open')`,
				tc.schema, tc.insert)
			var a *model.Issue
			for i := range issues {
				if issues[i].ID == "a" {
					a = &issues[i]
				}
			}
			if errs != 0 || a == nil || len(a.Dependencies) != 1 || string(a.Dependencies[0].Type) != tc.want {
				t.Fatalf("errors=%d deps=%+v", errs, a)
			}
		})
	}
}

// bv's COALESCE(priority, 3): NULL or an absent column is P3, never P0.
func TestLoadSQLiteDefaultsAMissingPriorityToThree(t *testing.T) {
	issues, _, _ := loadStore(t, readErrIssues,
		`INSERT INTO issues (id,title,status,priority) VALUES ('n','N','open',NULL)`,
		`INSERT INTO issues (id,title,status,priority) VALUES ('z','Z','open',0)`)
	got := map[string]int{}
	for _, it := range issues {
		got[it.ID] = it.Priority
	}
	if got["n"] != 3 || got["z"] != 0 {
		t.Fatalf("priorities %v", got)
	}
	issues, _, _ = loadStore(t,
		`CREATE TABLE issues (id TEXT PRIMARY KEY, title TEXT, status TEXT)`,
		`INSERT INTO issues (id,title,status) VALUES ('a','A','open')`)
	if len(issues) != 1 || issues[0].Priority != 3 {
		t.Fatalf("absent priority column: %+v", issues)
	}
}

// bv reads the inline labels JSON column and the compaction columns, and
// table labels only fill an issue that has no inline labels.
func TestLoadSQLiteReadsInlineLabelsAndCompactionColumns(t *testing.T) {
	issues, errs, _ := loadStore(t,
		`CREATE TABLE issues (id TEXT PRIMARY KEY, title TEXT, status TEXT, labels TEXT,
			compacted_at TEXT, compacted_at_commit TEXT)`,
		`INSERT INTO issues VALUES ('a','A','open','["x","y"]','2026-01-02T03:04:05Z','abc123')`,
		`INSERT INTO issues VALUES ('b','B','open',NULL,NULL,NULL)`,
		`CREATE TABLE labels (issue_id TEXT, label TEXT)`,
		`INSERT INTO labels VALUES ('a','ignored')`,
		`INSERT INTO labels VALUES ('b','tbl')`)
	by := map[string]model.Issue{}
	for _, it := range issues {
		by[it.ID] = it
	}
	a, b := by["a"], by["b"]
	if errs != 0 || strings.Join(a.Labels, ",") != "x,y" || strings.Join(b.Labels, ",") != "tbl" {
		t.Fatalf("errors=%d a=%v b=%v", errs, a.Labels, b.Labels)
	}
	if a.CompactedAt == nil || a.CompactedAtCommit == nil || *a.CompactedAtCommit != "abc123" || b.CompactedAt != nil {
		t.Fatalf("compaction: %+v %+v", a.CompactedAt, a.CompactedAtCommit)
	}
	// A malformed inline array is a read error but keeps the labels it can.
	issues, errs, dropped := loadStore(t,
		`CREATE TABLE issues (id TEXT PRIMARY KEY, title TEXT, status TEXT, labels TEXT)`,
		`INSERT INTO issues VALUES ('a','A','open','[x, y')`)
	if errs != 1 || len(dropped) != 1 || strings.Join(issues[0].Labels, ",") != "x,y" {
		t.Fatalf("errors=%d dropped=%v labels=%v", errs, dropped, issues[0].Labels)
	}
}
