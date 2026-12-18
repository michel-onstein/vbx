package engine

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
)

// bv 0.26's --as-of reaches the nine history commands (vbx-nvs7): the beads
// are read as they stood at the revision and the correlator walks from it.
// That the output equals bv's is the parity harness's to prove; these tests
// pin vbx's side — the envelope, the revision's effect and its error.

type asOfShape struct {
	AsOf         string `json:"as_of"`
	AsOfCommit   string `json:"as_of_commit"`
	SourcePath   string `json:"source_path"`
	SourceKind   string `json:"source_kind"`
	ScopeHash    string `json:"scope_hash"`
	LatestCommit string `json:"latest_commit_sha"`
	GitRange     string `json:"git_range"`
	Scope        *struct {
		Label       string   `json:"label"`
		Unsupported []string `json:"unsupported"`
	} `json:"scope"`
}

// asOfRequests is one request per history method, each naming a revision.
func asOfRequests(rev string) map[string]map[string]any {
	return map[string]map[string]any{
		"history":        {"as_of": rev},
		"causality":      {"as_of": rev, "id": "proj-1"},
		"related":        {"as_of": rev, "id": "proj-1"},
		"impact_network": {"as_of": rev},
		"orphans":        {"as_of": rev},
		"file_beads":     {"as_of": rev, "path": "src/loader.go"},
		"file_hotspots":  {"as_of": rev},
		"file_relations": {"as_of": rev, "path": "src/loader.go"},
		"file_impact":    {"as_of": rev, "files": []string{"src/loader.go"}},
	}
}

func headParent(t *testing.T, dir string, back int) string {
	t.Helper()
	repo, err := git.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	head, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	commit, err := repo.CommitObject(head.Hash())
	if err != nil {
		t.Fatal(err)
	}
	for ; back > 0; back-- {
		if commit, err = commit.Parent(0); err != nil {
			t.Fatal(err)
		}
	}
	return commit.Hash.String()
}

func TestAsOfReachesEveryHistoryMethod(t *testing.T) {
	dir := historyRepo(t)
	s, err := Open(OpenConfig{Path: dir, SkipPhase2: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	want := headParent(t, dir, 2)

	for method, request := range asOfRequests("HEAD~2") {
		got := call[asOfShape](t, s, method, request)
		if got.AsOf != "HEAD~2" || got.AsOfCommit != want {
			t.Errorf("%s: as_of %q at %q, want HEAD~2 at %s", method, got.AsOf, got.AsOfCommit, want)
		}
		if got.SourceKind != "git" || got.SourcePath != ".beads@HEAD~2" {
			t.Errorf("%s: source %q %q, want git .beads@HEAD~2", method, got.SourceKind, got.SourcePath)
		}
		// bv names as_of unsupported on every history command but causality.
		unsupported := got.Scope != nil && len(got.Scope.Unsupported) == 1 && got.Scope.Unsupported[0] == "as_of"
		if unsupported == (method == "causality") {
			t.Errorf("%s: scope %+v, unsupported as_of is %v", method, got.Scope, unsupported)
		}
		// The present has no revision keys.
		present := call[asOfShape](t, s, method, withoutAsOf(request))
		if present.AsOf != "" || present.AsOfCommit != "" || present.SourceKind == "git" {
			t.Errorf("%s: the present reports %+v", method, present)
		}
	}
}

func withoutAsOf(request map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range request {
		if k != "as_of" {
			out[k] = v
		}
	}
	return out
}

// The beads are the revision's, and so is the walk: HEAD~1 predates the close
// that HEAD records, and a request for the present afterwards is not served
// from the as-of extraction.
func TestAsOfReadsTheBeadsAndWalkAtTheRevision(t *testing.T) {
	dir := historyRepo(t)
	s, err := Open(OpenConfig{Path: dir, SkipPhase2: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	past := call[historyPayloadShape](t, s, "history", map[string]any{"as_of": "HEAD~1"})
	now := call[historyPayloadShape](t, s, "history", nil)
	if got := past.Histories["proj-1"].Status; got != "in_progress" {
		t.Errorf("proj-1 as of HEAD~1 is %q, want in_progress", got)
	}
	if got := now.Histories["proj-1"].Status; got != "closed" {
		t.Errorf("proj-1 now is %q, want closed", got)
	}
	if past.LatestCommitSHA != headParent(t, dir, 1) {
		t.Errorf("the walk ends at %s, want HEAD~1 %s", past.LatestCommitSHA, headParent(t, dir, 1))
	}
	if past.Window.Commits >= now.Window.Commits {
		t.Errorf("the walk as of HEAD~1 holds %d commits, the present %d", past.Window.Commits, now.Window.Commits)
	}
	if !strings.Contains(past.GitRange, "at "+headParent(t, dir, 1)) {
		t.Errorf("git_range %q does not name the revision", past.GitRange)
	}
}

func TestAsOfScopesTheRevisionsBeads(t *testing.T) {
	s := openHistorySession(t)
	got := call[historyPayloadShape](t, s, "history", map[string]any{"as_of": "HEAD~1", "label": "docs"})
	if len(got.Histories) != 1 || got.Histories["proj-2"].BeadID != "proj-2" {
		t.Errorf("the docs scope as of HEAD~1 reported %v, want proj-2 alone", keysOf(got.Histories))
	}
	if got.Scope == nil || got.Scope.Label != "docs" {
		t.Errorf("the envelope does not name the scope: %+v", got.Scope)
	}
}

func TestAsOfAnUnknownRevisionIsAnError(t *testing.T) {
	s := openHistorySession(t)
	for method, request := range asOfRequests("no-such-revision") {
		if _, err := s.Call(method, mustJSON(t, request)); err == nil ||
			!strings.Contains(err.Error(), "no-such-revision") {
			t.Errorf("%s: err = %v, want one naming the revision", method, err)
		}
	}
}

// bv reads a date where a revision does not resolve: the newest commit at or
// before it. Proven against git itself, which is what bv asks.
func TestAsOfADateIsGitsRevListBefore(t *testing.T) {
	gitBinary, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git to compare with")
	}
	dir := historyRepo(t)
	s, err := Open(OpenConfig{Path: dir, SkipPhase2: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	// Commits are an hour apart from 10:00 UTC on 2026-01-01.
	for _, date := range []string{"2026-01-01T12:30:00Z", "2026-01-01T10:00:00Z", "2026-01-01T14:00:00Z",
		"2026-02-01T00:00:00Z"} {
		stamp, err := time.Parse(time.RFC3339, date)
		if err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(gitBinary, "-C", dir, "rev-list", "-1",
			"--before="+stamp.Format(time.RFC3339), "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		got := call[asOfShape](t, s, "file_hotspots", map[string]any{"as_of": date})
		if want := strings.TrimSpace(string(out)); got.AsOfCommit != want {
			t.Errorf("--as-of %s resolved %s, git's rev-list --before says %s", date, got.AsOfCommit, want)
		}
	}
	if _, err := s.Call("file_hotspots", mustJSON(t, map[string]any{"as_of": "2025-01-01"})); err == nil {
		t.Error("a date before the first commit resolved")
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// The orphan detector reads its own window; it too ends at the revision.
func TestAsOfBoundsTheOrphanWindow(t *testing.T) {
	dir := historyRepo(t)
	s, err := Open(OpenConfig{Path: dir, SkipPhase2: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	past := call[struct {
		Window struct {
			Revision string `json:"revision"`
			Commits  int    `json:"commits"`
		} `json:"window"`
	}](t, s, "orphans", map[string]any{"as_of": "HEAD~2", "orphans_min_score": 0})
	if past.Window.Revision != headParent(t, dir, 2) || past.Window.Commits != 3 {
		t.Errorf("orphan window %+v, want 3 commits ending at %s", past.Window, headParent(t, dir, 2))
	}
}
