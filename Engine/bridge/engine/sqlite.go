package engine

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/loader"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	_ "modernc.org/sqlite"
)

// LoadSQLite reads a beads.db store.
//
// bv has an equivalent reader but it lives in internal/datasource, which Go
// forbids importing across module boundaries, so vbx carries its own. It is
// written to be schema-tolerant in the same way bv's is: columns that a given
// beads version does not have are simply absent from the projection rather
// than causing the whole load to fail.
//
// Every row is returned, deleted ones included, as bv's LoadIssueAuthority
// returns them: a deleted bead is a resolved blocker, and a loader that drops
// it leaves its dependents waiting on a blocker that no longer exists. What
// makes a row a tombstone is bv's rule too — its status, or a nonzero
// `tombstone` column where the schema has one. `deleted_at` alone is not it;
// bv does not read that column, and br sets both together anyway. The session
// keeps tombstones out of analysis (see readiness.go).
//
// A row bv's SQLite reader would drop is dropped here too, and counted: one
// that fails the model's validation (no id, no title, updated_at before
// created_at) or repeats an id already read. The same record in a JSONL is
// dropped by bv's own loader, which vbx uses there, so this keeps the two
// sources agreeing. stats is that accounting in bv's ParseStats shape —
// Skipped is always zero, a database having no non-issue records — and
// dropped is a warning per dropped row, in bv's wording. Both feed the robot
// envelope's load_stats (vbx-dv5).
//
// The store is read as bv 0.26 reads it: read-only but WAL-aware, so a commit
// br has made and not yet checkpointed is visible (vbx-i76, ADR-030). Only
// when that read fails — a sandboxed build granted the database but not its
// -wal, say — is the file read as immutable, and then, if the -wal may hold
// commits, a warning says the read may be stale instead of the loader
// silently showing beads from before the last edit.
func LoadSQLite(path string) (issues []model.Issue, stats loader.ParseStats, dropped []string, err error) {
	issues, stats, dropped, err = loadSQLiteWith(path, sqliteReadOnlyDSN(path))
	if err == nil {
		return issues, stats, dropped, nil
	}
	walErr := err
	issues, stats, dropped, err = loadSQLiteWith(path, sqliteImmutableDSN(path))
	if err != nil {
		// Immutable failing too means the store itself is the problem;
		// the WAL-aware read's error is the one that describes it.
		return nil, loader.ParseStats{}, nil, walErr
	}
	if walMayHoldCommits(path) {
		dropped = append(dropped, fmt.Sprintf(
			"%s read without its write-ahead log (%v): changes br has not checkpointed are not shown",
			path, walErr))
	}
	return issues, stats, dropped, nil
}

// walMayHoldCommits reports whether path's -wal could hold a commit the
// main file lacks: it exists with more than its 32-byte header, or it cannot
// be examined at all. An absent or header-only WAL holds nothing, so an
// immutable read of the main file is then exact.
func walMayHoldCommits(path string) bool {
	info, err := os.Stat(path + "-wal")
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	return err != nil || info.Size() > walHeaderSize
}

// walHeaderSize is the size of a SQLite WAL file's header, which is all a
// WAL holds once br has checkpointed it.
const walHeaderSize = 32

// querier is what the readers below need: a *sql.DB or, as LoadSQLite uses
// them, the *sql.Tx that keeps every table on one snapshot.
type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

func loadSQLiteWith(path, dsn string) (issues []model.Issue, stats loader.ParseStats, dropped []string, err error) {
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, stats, nil, err
	}
	defer conn.Close()

	// One transaction, so issues, labels, dependencies and comments are read
	// from the same snapshot even if br commits between the queries. An
	// immutable read never saw a commit land; a WAL-aware one can.
	db, err := conn.Begin()
	if err != nil {
		return nil, stats, nil, err
	}
	defer func() { _ = db.Rollback() }()

	cols, err := tableColumns(db, "issues")
	if err != nil {
		return nil, stats, nil, fmt.Errorf("reading issues schema: %w", err)
	}
	if len(cols) == 0 {
		return nil, stats, nil, fmt.Errorf("%s has no issues table", path)
	}

	// Project only columns this database actually has.
	want := []string{
		"id", "title", "description", "design", "acceptance_criteria", "notes",
		"status", "priority", "issue_type", "assignee", "estimated_minutes",
		"created_at", "updated_at", "closed_at", "due_at", "defer_until",
		"external_ref", "source_repo", "compaction_level", "original_size",
		"tombstone", "compacted_at", "compacted_at_commit", "labels",
		// bv v0.27.0 reads these and hashes them into data_hash.
		"created_by", "close_reason", "ephemeral", "pinned", "is_template",
	}
	// br's deadline column is due_at; older stores call it due_date. Like bv
	// 0.26, a present due_at is authoritative even where a row leaves it NULL.
	if !cols["due_at"] && cols["due_date"] {
		want = append(want, "due_date")
	}
	var selected, exprs []string
	for _, c := range want {
		if cols[c] {
			selected = append(selected, c)
			exprs = append(exprs, c)
		}
	}
	// bv's COALESCE(priority, 3): a NULL or absent priority is P3, not P0.
	if cols["priority"] {
		for i, c := range selected {
			if c == "priority" {
				exprs[i] = "COALESCE(priority, 3)"
			}
		}
	} else {
		selected = append(selected, "priority")
		exprs = append(exprs, "3")
	}
	if !cols["id"] || !cols["title"] {
		return nil, stats, nil, fmt.Errorf("%s issues table lacks id/title", path)
	}

	// Order as bv's reader does: newest update first, by id where there is no
	// updated_at. Every tie-break downstream — the order of equal-scored
	// alerts, a label's issue list and its top issue — follows the order the
	// loader returns, so sorting by id here reordered them all (vbx-dj4).
	// The clause is bv's, spelled as bv spells it: since bv 0.26 rows that tie
	// on updated_at break by id. Before that bv had no tie-break, and neither
	// did this, so a tie came back in whatever order SQLite yielded (vbx-rst).
	orderBy := "ORDER BY id"
	if cols["updated_at"] {
		orderBy = "ORDER BY updated_at DESC, id"
	}
	q := fmt.Sprintf("SELECT %s FROM issues %s", strings.Join(exprs, ", "), orderBy)

	rows, err := db.Query(q)
	if err != nil {
		return nil, stats, nil, err
	}
	defer rows.Close()

	// Related-table read failures are counted as bv counts them (ReadErrors)
	// and make the load incomplete: zero dependencies from a failed read would
	// otherwise read every blocked bead as ready (vbx-ak4z).
	var rr readReport
	labels := loadLabels(db, &rr)
	deps := loadDependencies(db, &rr)
	comments := loadComments(db, &rr)

	seen := map[string]bool{}
	for rows.Next() {
		scan := make([]any, len(selected))
		holders := make([]sql.NullString, len(selected))
		for i := range selected {
			scan[i] = &holders[i]
		}
		if err := rows.Scan(scan...); err != nil {
			return nil, stats, nil, err
		}

		var it model.Issue
		for i, col := range selected {
			v := holders[i]
			if !v.Valid {
				continue
			}
			if col == "labels" {
				it.Labels = parseInlineLabels(v.String, it.ID, &rr)
				continue
			}
			assignIssueField(&it, col, v.String)
		}
		inline := len(it.Labels) > 0
		if it.Status == "" {
			it.Status = model.StatusOpen
		}
		if it.IssueType == "" {
			it.IssueType = model.TypeTask
		}
		// bv's LoadIssueAuthority rule, and its wording.
		if err := it.Validate(); err != nil {
			stats.Errors++
			dropped = append(dropped, fmt.Sprintf("invalid issue %q: %v", it.ID, err))
			continue
		}
		if seen[it.ID] {
			stats.Errors++
			dropped = append(dropped, fmt.Sprintf("duplicate issue ID %q", it.ID))
			continue
		}
		seen[it.ID] = true
		// Like bv, table labels fill only an issue with no inline labels.
		if !inline {
			it.Labels = labels[it.ID]
		}
		it.Dependencies = deps[it.ID]
		it.Comments = comments[it.ID]
		issues = append(issues, it)
	}
	if err := rows.Err(); err != nil {
		return nil, stats, nil, err
	}
	stats.Valid = len(issues)
	stats.Errors += rr.errors
	dropped = append(dropped, rr.warnings...)
	return issues, stats, dropped, nil
}

// readReport counts failed related-record reads, bv's LoadReport.ReadErrors,
// separately from the rows dropped for validation.
type readReport struct {
	errors   int
	warnings []string
}

func (r *readReport) fail(format string, args ...any) {
	r.errors++
	r.warnings = append(r.warnings, fmt.Sprintf(format, args...))
}

// parseInlineLabels reads the issues.labels JSON column as bv's
// parseSQLiteLabels does: a malformed array is a read error, and the labels
// are then taken from a tolerant comma split.
func parseInlineLabels(raw, issueID string, rr *readReport) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" || raw == "[]" {
		return nil
	}
	var labels []string
	if err := json.Unmarshal([]byte(raw), &labels); err != nil {
		rr.fail("parsing labels for %q: %v", issueID, err)
		raw = strings.TrimSuffix(strings.TrimPrefix(raw, "["), "]")
		labels = nil
		for _, item := range strings.Split(raw, ",") {
			item = strings.Trim(strings.TrimSpace(item), `"`)
			if item != "" {
				labels = append(labels, item)
			}
		}
	}
	return labels
}

// sqliteReadOnlyDSN is bv 0.26's DSN (internal/datasource/sqlite.go): read
// only, but through the WAL and its shared index, so br's uncheckpointed
// commits are visible. bv's comment on it, after br GH#555: "Do not use
// immutable=1 … WAL commits and concurrent readers must stay visible." vbx
// used immutable=1 until vbx-i76, and so showed beads from before an edit
// whenever br had not yet checkpointed it. See ADR-030.
func sqliteReadOnlyDSN(path string) string {
	query := url.Values{}
	query.Set("mode", "ro")
	query.Add("_pragma", "busy_timeout(5000)")
	query.Add("_pragma", "cache_size(-64000)")
	query.Add("_pragma", "mmap_size(268435456)")
	query.Add("_pragma", "temp_store(MEMORY)")
	query.Add("_pragma", "query_only(1)")
	return "file:" + url.PathEscape(path) + "?" + query.Encode()
}

// sqliteImmutableDSN reads the main file alone, never opening -wal or -shm.
// It is LoadSQLite's fallback for when the WAL-aware read cannot open them,
// and it misses every commit still in the WAL.
func sqliteImmutableDSN(path string) string {
	return "file:" + url.PathEscape(path) + "?mode=ro&immutable=1&_pragma=busy_timeout(2000)"
}

func tableColumns(db querier, table string) (map[string]bool, error) {
	rows, err := db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]bool{}
	for rows.Next() {
		var (
			cid         int
			name, ctype string
			notnull, pk int
			dflt        sql.NullString
		)
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return nil, err
		}
		out[name] = true
	}
	return out, rows.Err()
}

func assignIssueField(it *model.Issue, col, v string) {
	switch col {
	case "id":
		it.ID = v
	case "title":
		it.Title = v
	case "description":
		it.Description = v
	case "design":
		it.Design = v
	case "acceptance_criteria":
		it.AcceptanceCriteria = v
	case "notes":
		it.Notes = v
	case "status":
		it.Status = model.Status(v).Normalize()
	case "created_by":
		it.CreatedBy = v
	case "close_reason":
		it.CloseReason = v
	case "ephemeral":
		it.Ephemeral = sqliteBool(v)
	case "pinned":
		it.Pinned = sqliteBool(v)
	case "is_template":
		it.IsTemplate = sqliteBool(v)
	case "issue_type":
		it.IssueType = model.IssueType(v)
	case "assignee":
		it.Assignee = v
	case "source_repo":
		it.SourceRepo = v
	case "external_ref":
		s := v
		it.ExternalRef = &s
	case "priority":
		it.Priority = atoiSafe(v)
	case "compaction_level":
		it.CompactionLevel = atoiSafe(v)
	case "original_size":
		it.OriginalSize = atoiSafe(v)
	case "estimated_minutes":
		n := atoiSafe(v)
		it.EstimatedMinutes = &n
	case "created_at":
		if t, ok := parseTime(v); ok {
			it.CreatedAt = t
		}
	case "updated_at":
		if t, ok := parseTime(v); ok {
			it.UpdatedAt = t
		}
	case "closed_at":
		if t, ok := parseTime(v); ok {
			it.ClosedAt = &t
		}
	case "due_at", "due_date":
		if t, ok := parseTime(v); ok {
			it.DueDate = &t
		}
	case "defer_until":
		// A future defer_until withholds the bead from the ready set, so
		// leaving it unread made a deferred bead look ready (vbx-hjz).
		if t, ok := parseTime(v); ok {
			it.DeferUntil = &t
		}
	case "compacted_at":
		if t, ok := parseTime(v); ok {
			it.CompactedAt = &t
		}
	case "compacted_at_commit":
		s := v
		it.CompactedAtCommit = &s
	case "tombstone":
		if atoiSafe(v) != 0 {
			it.Status = model.StatusTombstone
		}
	}
}

// sqliteBool reads a boolean column as database/sql's NullBool does for bv:
// "1", "true" and the other strconv spellings are true, anything else false.
func sqliteBool(v string) bool {
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	return err == nil && b
}

func atoiSafe(s string) int {
	n := 0
	neg := false
	for i, r := range s {
		if i == 0 && r == '-' {
			neg = true
			continue
		}
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	if neg {
		return -n
	}
	return n
}

// parseTime accepts the several timestamp shapes beads has written over time.
func parseTime(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999 -0700 MST",
		"2006-01-02 15:04:05.999999-07:00",
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, l := range layouts {
		if t, err := time.Parse(l, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// tableExists reports whether name is a table or view. A failed inspection
// is a read error and the table is then treated as absent, as bv does.
func tableExists(db querier, name string, rr *readReport) bool {
	cols, err := tableColumns(db, name)
	if err != nil {
		rr.fail("inspecting %s table: %v", name, err)
		return false
	}
	return len(cols) > 0
}

func loadLabels(db querier, rr *readReport) map[string][]string {
	out := map[string][]string{}
	if !tableExists(db, "labels", rr) {
		return out
	}
	rows, err := db.Query("SELECT issue_id, label FROM labels ORDER BY issue_id, label")
	if err != nil {
		rr.fail("reading labels: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, label sql.NullString
		if err := rows.Scan(&id, &label); err != nil {
			rr.fail("reading label for %q: %v", id.String, err)
			continue
		}
		if id.Valid && label.Valid && label.String != "" {
			out[id.String] = append(out[id.String], label.String)
		}
	}
	if err := rows.Err(); err != nil {
		rr.fail("iterating labels: %v", err)
	}
	return out
}

// dependencyTypeExpr is bv's: dependency_type, then type, then ” (which
// keeps bv's legacy blocking meaning). "" with a nil error means the table is
// absent, which bv accepts as a store with no dependencies.
func dependencyTypeExpr(db querier, rr *readReport) string {
	cols, err := tableColumns(db, "dependencies")
	if err != nil {
		rr.fail("inspecting dependency table: %v", err)
		return ""
	}
	if len(cols) == 0 {
		return ""
	}
	if !cols["issue_id"] || !cols["depends_on_id"] {
		rr.fail("dependency table is missing issue_id or depends_on_id")
		return ""
	}
	switch {
	case cols["dependency_type"]:
		return "dependency_type"
	case cols["type"]:
		return "type"
	default:
		return "''"
	}
}

func loadDependencies(db querier, rr *readReport) map[string][]*model.Dependency {
	out := map[string][]*model.Dependency{}
	expr := dependencyTypeExpr(db, rr)
	if expr == "" {
		return out
	}
	// bv v0.27.0 reads each row's created_at and created_by too, and hashes
	// them into data_hash (computeIssueDependencyHash), so a loader that
	// skips them reports a different hash for the same store.
	createdAt, createdBy := "NULL", "NULL"
	if cols, err := tableColumns(db, "dependencies"); err == nil {
		if cols["created_at"] {
			createdAt = "created_at"
		}
		if cols["created_by"] {
			createdBy = "created_by"
		}
	}
	order := "issue_id, depends_on_id"
	if expr != "''" {
		order += ", " + expr
	}
	rows, err := db.Query(fmt.Sprintf(
		"SELECT issue_id, depends_on_id, %s, %s, %s FROM dependencies ORDER BY %s",
		expr, createdAt, createdBy, order))
	if err != nil {
		rr.fail("reading dependencies: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var issueID, dependsOn, typ, created, creator sql.NullString
		if err := rows.Scan(&issueID, &dependsOn, &typ, &created, &creator); err != nil {
			rr.fail("reading dependency for %q: %v", issueID.String, err)
			continue
		}
		if !issueID.Valid || !dependsOn.Valid || dependsOn.String == "" {
			continue
		}
		// An empty type means "blocks" for legacy data; preserving that is
		// load-bearing because every graph metric keys off isBlocking.
		dep := &model.Dependency{
			IssueID:     issueID.String,
			DependsOnID: dependsOn.String,
			Type:        model.DependencyType(typ.String),
			CreatedBy:   creator.String,
		}
		if created.Valid && strings.TrimSpace(created.String) != "" {
			t, ok := parseTime(created.String)
			if !ok {
				rr.fail("invalid dependency created_at for %q->%q: %q", dep.IssueID, dep.DependsOnID, created.String)
				continue
			}
			dep.CreatedAt = t
		}
		out[issueID.String] = append(out[issueID.String], dep)
	}
	if err := rows.Err(); err != nil {
		rr.fail("iterating dependencies: %v", err)
	}
	return out
}

func loadComments(db querier, rr *readReport) map[string][]*model.Comment {
	out := map[string][]*model.Comment{}
	if !tableExists(db, "comments", rr) {
		return out
	}
	// bv 0.26's order, so an issue's comments list as bv lists them.
	rows, err := db.Query("SELECT id, issue_id, author, text, created_at FROM comments ORDER BY issue_id, created_at, id")
	if err != nil {
		rr.fail("reading comments: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, issueID, author, text, created sql.NullString
		if err := rows.Scan(&id, &issueID, &author, &text, &created); err != nil {
			rr.fail("reading comment for %q: %v", issueID.String, err)
			continue
		}
		if !issueID.Valid {
			continue
		}
		c := &model.Comment{
			ID:      id.String,
			IssueID: issueID.String,
			Author:  author.String,
			Text:    text.String,
		}
		if t, ok := parseTime(created.String); ok {
			c.CreatedAt = t
		}
		out[issueID.String] = append(out[issueID.String], c)
	}
	if err := rows.Err(); err != nil {
		rr.fail("iterating comments: %v", err)
	}
	return out
}
