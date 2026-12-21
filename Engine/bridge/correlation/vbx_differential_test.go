package correlation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	bv "github.com/Dicklesworthstone/beads_viewer/pkg/correlation"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	"github.com/qjam/vbx/engine/objgit"
)

// The two proofs ADR-027 rests on, run on repositories built by real git:
//
//  1. Every git command line this package issues, answered by objgit, is
//     byte-identical to git's own answer (recordingRunner).
//  2. The reports this package builds equal the reports bv's own
//     correlation package builds by spawning git on the same repository.
//
// Tests may spawn git; the package never does.

// recordingRunner answers through objgit and checks each answer against real
// git, failing the test on the first difference.
type recordingRunner struct {
	t    *testing.T
	mu   sync.Mutex
	seen map[string]int
}

func (rr *recordingRunner) run(ctx context.Context, dir string, args []string, stdin io.Reader, stdout io.Writer) error {
	var in bytes.Buffer
	if stdin != nil {
		stdin = io.TeeReader(stdin, &in)
	}
	var out bytes.Buffer
	err := objgit.Run(ctx, dir, args, stdin, io.MultiWriter(stdout, &out))

	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(in.Bytes())
	want, gitErr := cmd.Output()
	if (err != nil) != (gitErr != nil) {
		rr.t.Errorf("git %q: git error %v, objgit error %v", args, gitErr, err)
	} else if err == nil && !bytes.Equal(want, out.Bytes()) {
		rr.t.Errorf("git %q differs\n--- git\n%q\n--- objgit\n%q", args, want, out.Bytes())
	}
	rr.mu.Lock()
	rr.seen[commandShape(args)]++
	rr.mu.Unlock()
	return err
}

// commandShape names an invocation by its subcommand and flags, for the
// coverage assertion.
func commandShape(args []string) string {
	for len(args) >= 2 && args[0] == "-c" {
		args = args[2:]
	}
	if len(args) == 0 {
		return ""
	}
	shape := []string{args[0]}
	for _, a := range args[1:] {
		if a == "--" {
			break
		}
		if a == "--end-of-options" {
			// A separator, not a mode: bv v0.27.0 puts it before every
			// revision, and objgit reads the line the same either way.
			continue
		}
		if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--format=") &&
			!strings.HasPrefix(a, "--since=") && !strings.HasPrefix(a, "--until=") &&
			!strings.HasPrefix(a, "-n") {
			shape = append(shape, a)
		}
	}
	return strings.Join(shape, " ")
}

func recordGit(t *testing.T) *recordingRunner {
	rr := &recordingRunner{t: t, seen: map[string]int{}}
	t.Cleanup(SetGitRunner(rr.run))
	return rr
}

// isolate keeps the user's git configuration and bv's caches out of both
// sides.
func isolate(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	t.Setenv("BV_NO_CACHE", "1")
	t.Setenv("BV_ROBOT", "")
}

// fixtureCommit is one commit of a built repository: the bead statuses it
// sets and the files it writes.
type fixtureCommit struct {
	day     int
	author  int
	message string
	beads   map[string]string
	files   map[string]int
	remove  []string
	rename  [2]string
}

var fixtureAuthors = [][2]string{{"Ada Lovelace", "ada@example.com"}, {"Alan Turing", "alan@example.com"}}

// historyFixture is parity-check.py's `history` repository, built the same
// way: the same beads, authors, days and messages.
var historyBeads = []string{"hist-1", "hist-2", "hist-3", "hist-4", "hist-5", "hist-6", "hist-7", "hist-8"}

var historyCommits = []fixtureCommit{
	{1, 0, "Initial import", nil, map[string]int{"README.md": 1, "src/parser.go": 1}, nil, [2]string{}},
	{2, 0, "hist-1: start the parser rewrite", map[string]string{"hist-1": "in_progress"}, map[string]int{"src/parser.go": 2}, nil, [2]string{}},
	{3, 0, "Parse nested blocks (hist-1)", nil, map[string]int{"src/parser.go": 3, "src/ast.go": 1}, nil, [2]string{}},
	{4, 0, "Close hist-1", map[string]string{"hist-1": "closed"}, map[string]int{"src/parser.go": 4}, nil, [2]string{}},
	{5, 1, "hist-2 lexer recovery", map[string]string{"hist-2": "in_progress"}, map[string]int{"src/lexer.go": 1, "src/parser.go": 5}, nil, [2]string{}},
	{6, 1, "tweak lexer constants", nil, map[string]int{"src/lexer.go": 2}, nil, [2]string{}},
	{7, 0, "hist-3: results view", map[string]string{"hist-3": "in_progress"}, map[string]int{"ui/view.swift": 1, "ui/model.swift": 1}, nil, [2]string{}},
	{8, 1, "close hist-2", map[string]string{"hist-2": "closed"}, map[string]int{"src/lexer.go": 3}, nil, [2]string{}},
	{9, 1, "docs: update the guide", map[string]string{"hist-4": "closed"}, map[string]int{"README.md": 2, "docs/guide.md": 1}, nil, [2]string{}},
	{10, 0, "cache: add an LRU (hist-5)", map[string]string{"hist-5": "in_progress"}, map[string]int{"src/cache.go": 1, "src/parser.go": 6}, nil, [2]string{}},
	{11, 0, "Drop the spike", map[string]string{"hist-8": "tombstone"}, map[string]int{"src/cache.go": 2}, nil, [2]string{}},
	{12, 1, "Fix view refresh for hist-3", nil, map[string]int{"ui/view.swift": 2, "ui/model.swift": 2}, nil, [2]string{}},
	{13, 1, "Plan the build split", nil, map[string]int{"scripts/build.sh": 1}, nil, [2]string{}},
}

// buildRepo writes the commits into a new repository and returns its
// directory and the beads as they stand at HEAD.
func buildRepo(t *testing.T, beadIDs []string, commits []fixtureCommit, beadsFile string) (string, []model.Issue) {
	t.Helper()
	dir := t.TempDir()
	git := func(env []string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), env...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git(nil, "init", "-q", "-b", "main")
	statuses := map[string]string{}
	created := map[string]int{}
	var issues []model.Issue
	for _, c := range commits {
		for id, status := range c.beads {
			statuses[id] = status
		}
		if c.rename[0] != "" {
			if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(c.rename[1])), 0o755); err != nil {
				t.Fatal(err)
			}
			git(nil, "mv", c.rename[0], c.rename[1])
			beadsFile = c.rename[1]
		}
		var lines []string
		issues = issues[:0]
		for _, id := range beadIDs {
			if _, ok := created[id]; !ok {
				created[id] = c.day
			}
			status := statuses[id]
			if status == "" {
				status = "open"
			}
			stamp := fmt.Sprintf("2026-08-%02dT10:00:00Z", created[id])
			rec := map[string]any{"id": id, "title": "Bead " + id, "status": status,
				"issue_type": "task", "priority": 2, "created_at": stamp, "updated_at": stamp}
			raw, _ := json.Marshal(rec)
			lines = append(lines, string(raw))
			issues = append(issues, model.Issue{ID: id, Title: "Bead " + id, Status: model.Status(status)})
		}
		full := filepath.Join(dir, beadsFile)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		for path, version := range c.files {
			p := filepath.Join(dir, path)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(fmt.Sprintf("%s version %d\n", path, version)), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		for _, path := range c.remove {
			if err := os.Remove(filepath.Join(dir, path)); err != nil {
				t.Fatal(err)
			}
		}
		git(nil, "add", "-A")
		who := fixtureAuthors[c.author]
		when := fmt.Sprintf("2026-08-%02dT10:00:00Z", c.day)
		git([]string{"GIT_AUTHOR_NAME=" + who[0], "GIT_AUTHOR_EMAIL=" + who[1], "GIT_AUTHOR_DATE=" + when,
			"GIT_COMMITTER_NAME=" + who[0], "GIT_COMMITTER_EMAIL=" + who[1], "GIT_COMMITTER_DATE=" + when},
			"commit", "-q", "--allow-empty", "-m", c.message)
	}
	visible := issues[:0:0]
	for _, issue := range issues {
		if issue.Status != model.StatusTombstone {
			visible = append(visible, issue)
		}
	}
	return dir, visible
}

func beadInfos(issues []model.Issue) ([]BeadInfo, []bv.BeadInfo) {
	ours := make([]BeadInfo, len(issues))
	theirs := make([]bv.BeadInfo, len(issues))
	for i, issue := range issues {
		ours[i] = BeadInfo{ID: issue.ID, Title: issue.Title, Status: string(issue.Status)}
		theirs[i] = bv.BeadInfo{ID: issue.ID, Title: issue.Title, Status: string(issue.Status)}
	}
	return ours, theirs
}

// normalized marshals a report with the values that measure the run rather
// than the history — wall-clock stamps and strategy timings — zeroed.
func normalized(t *testing.T, v any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "generated_at")
	if stats, ok := m["stats"].(map[string]any); ok {
		if runs, ok := stats["strategies"].([]any); ok {
			for _, run := range runs {
				if r, ok := run.(map[string]any); ok {
					delete(r, "duration_ms")
				}
			}
		}
	}
	return m
}

func requireSame(t *testing.T, what string, ours, theirs any) {
	t.Helper()
	a, b := normalized(t, ours), normalized(t, theirs)
	if !reflect.DeepEqual(a, b) {
		x, _ := json.MarshalIndent(a, "", " ")
		y, _ := json.MarshalIndent(b, "", " ")
		t.Fatalf("%s differs from bv's\n--- vbx\n%s\n--- bv\n%s", what, x, y)
	}
}

// compareWithBV runs every report the nine history commands read, both
// ways, on one repository.
func compareWithBV(t *testing.T, dir, beadsPath string, issues []model.Issue, focus string) {
	t.Helper()
	ours, theirs := beadInfos(issues)
	now := time.Date(2026, 8, 29, 10, 40, 0, 0, time.UTC)
	since := time.Date(2026, 8, 5, 0, 0, 0, 0, time.UTC)
	for _, opts := range []CorrelatorOptions{
		{Limit: 500},
		{Limit: 4},
		{Limit: 500, Since: &since},
		{Limit: 500, BeadID: focus},
		{Limit: 500, CausalityBeadID: focus},
	} {
		bvOpts := bv.CorrelatorOptions{Limit: opts.Limit, Since: opts.Since, BeadID: opts.BeadID,
			CausalityBeadID: opts.CausalityBeadID}
		name := fmt.Sprintf("%+v", bvOpts)

		report, err := NewCorrelator(dir, beadsPath).GenerateReport(ours, opts)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want, err := bv.NewCorrelator(dir, beadsPath).GenerateReport(theirs, bvOpts)
		if err != nil {
			t.Fatalf("%s: bv: %v", name, err)
		}
		requireSame(t, "report "+name, report, want)

		// The artifact route vbx uses must assemble the same report.
		c := NewCorrelator(dir, beadsPath)
		art, err := c.ExtractArtifact(ours, CorrelatorOptions{Limit: opts.Limit, Since: opts.Since, BeadID: opts.BeadID})
		if err != nil {
			t.Fatal(err)
		}
		if opts.CausalityBeadID != "" {
			causal, err := c.ExtractCausalHistory(opts.CausalityBeadID, opts)
			if err != nil {
				t.Fatal(err)
			}
			art = art.WithCausalHistory(causal)
		}
		requireSame(t, "assembled report "+name, c.AssembleReport(ours, opts, art), want)

		orphans, err := NewOrphanDetectorAt(report, dir, now).DetectOrphans(ExtractOptions{Limit: opts.Limit})
		if err != nil {
			t.Fatal(err)
		}
		wantOrphans, err := bv.NewOrphanDetectorAt(want, dir, now).DetectOrphans(bv.ExtractOptions{Limit: opts.Limit})
		if err != nil {
			t.Fatal(err)
		}
		requireSame(t, "orphans "+name, orphans, wantOrphans)

		if opts.CausalityBeadID != "" {
			requireSame(t, "causality "+name,
				report.BuildCausalityChainAt(focus, CausalityOptions{IncludeCommits: true}, now),
				want.BuildCausalityChainAt(focus, bv.CausalityOptions{IncludeCommits: true}, now))
		}
	}
}

func TestHistoryFixtureMatchesBV(t *testing.T) {
	isolate(t)
	rr := recordGit(t)
	dir, issues := buildRepo(t, historyBeads, historyCommits, ".beads/issues.jsonl")
	compareWithBV(t, dir, filepath.Join(dir, ".beads", "issues.jsonl"), issues, "hist-1")

	// Every kind of command line the correlator issues was exercised, so
	// none of them escaped the byte comparison.
	for _, shape := range []string{
		"log --no-merges --name-only",
		"log --no-walk=unsorted --name-status",
		"log --no-walk=unsorted --numstat",
		"log --raw --no-abbrev --follow",
		"log --first-parent --diff-merges=first-parent --raw --no-abbrev --follow",
		"cat-file --batch",
	} {
		if rr.seen[shape] == 0 {
			t.Errorf("no %q invocation was compared; seen: %v", shape, rr.seen)
		}
	}
}

func TestRenamedBeadsFileMatchesBV(t *testing.T) {
	isolate(t)
	recordGit(t)
	ids := []string{"r-1", "r-2", "r-3", "r-4", "r-5", "r-6", "r-7", "r-8"}
	commits := []fixtureCommit{
		{1, 0, "Initial import", nil, map[string]int{"main.go": 1}, nil, [2]string{}},
		{2, 0, "r-1: start", map[string]string{"r-1": "in_progress"}, map[string]int{"main.go": 2}, nil, [2]string{}},
		{3, 1, "Move the beads file", map[string]string{"r-2": "in_progress"}, map[string]int{"lib/a.go": 1}, nil,
			[2]string{".beads/beads.jsonl", ".beads/issues.jsonl"}},
		{4, 1, "Rename lib (r-2)", nil, nil, nil, [2]string{"lib/a.go", "pkg/a.go"}},
		{5, 0, "Close r-1 and r-2", map[string]string{"r-1": "closed", "r-2": "closed"}, map[string]int{"pkg/a.go": 2}, []string{"main.go"}, [2]string{}},
		{6, 1, "Unrelated work", nil, map[string]int{"vendor/x.go": 1, "node_modules/y.js": 1, "docs/z.md": 1}, nil, [2]string{}},
	}
	dir, issues := buildRepo(t, ids, commits, ".beads/beads.jsonl")
	compareWithBV(t, dir, filepath.Join(dir, ".beads", "issues.jsonl"), issues, "r-1")
}

// An orphan the walk lists no files for — an empty commit, or one touching
// only excluded directories such as vendor/ — is one the detector asks git
// about per commit, with `git show --name-status`, which objgit refused until
// vbx-lh0. --robot-orphans then failed on any repository whose window held
// one, this repository's own empty root commit among them.
func TestFilelessOrphanMatchesBV(t *testing.T) {
	isolate(t)
	rr := recordGit(t)
	ids := []string{"e-1", "e-2", "e-3", "e-4", "e-5"}
	commits := []fixtureCommit{
		{1, 0, "Initial import", nil, map[string]int{"main.go": 1}, nil, [2]string{}},
		{2, 1, "An empty commit", nil, nil, nil, [2]string{}},
		{3, 0, "e-1: start", map[string]string{"e-1": "in_progress"}, map[string]int{"main.go": 2}, nil, [2]string{}},
		{4, 1, "Another empty commit, for e-1", nil, nil, nil, [2]string{}},
		{5, 1, "Vendor only", nil, map[string]int{"vendor/x.go": 1, "node_modules/y.js": 1}, nil, [2]string{}},
		{6, 0, "Close e-1", map[string]string{"e-1": "closed"}, map[string]int{"lib/a.go": 1}, nil, [2]string{}},
	}
	dir, issues := buildRepo(t, ids, commits, ".beads/issues.jsonl")
	compareWithBV(t, dir, filepath.Join(dir, ".beads", "issues.jsonl"), issues, "e-1")

	if rr.seen["show --name-status"] == 0 {
		t.Errorf("the orphan detector never asked for an empty commit's files; seen: %v", rr.seen)
	}
}

// supportedShapes are the command lines objgit answers. A shape outside the
// set is one objgit refuses, so a run that issues one fails where bv's
// succeeds — what vbx-lh0 was.
var supportedShapes = map[string]bool{
	"log --no-merges --name-only":           true,
	"log --no-walk=unsorted --name-status":  true,
	"log --no-walk=unsorted --numstat":      true,
	"log --no-merges --name-only --no-walk": true,
	"log -1":                                true,
	"log --raw --no-abbrev --follow":        true,
	"log --first-parent --diff-merges=first-parent --raw --no-abbrev --follow": true,
	"cat-file --batch":   true,
	"cat-file -s":        true,
	"rev-parse":          true,
	"show -s":            true,
	"show --name-status": true,
	"show --numstat":     true,
	// ResolveCommitInRepo, for a confirmed commit the bead does not link
	// (vbx-j0bv).
	"rev-parse --verify --quiet":                    true,
	"show --no-renames -m --first-parent --numstat": true,
}

// This repository's own history, through the reports vbx builds from it,
// with every git command line answered by objgit and checked against real
// git. The fixtures above are small, and a command line only a larger or
// more varied history reaches is exactly what they cannot prove covered. The
// window is the whole history, so the empty root commit vbx-lh0 failed on
// stays in it however long the history grows.
func TestThisRepositoryMatchesBV(t *testing.T) {
	if testing.Short() {
		t.Skip("walks the repository's whole history")
	}
	isolate(t)
	top, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Skip("not inside a git checkout")
	}
	dir := strings.TrimSpace(string(top))
	shallow, _ := exec.Command("git", "-C", dir, "rev-parse", "--is-shallow-repository").Output()
	if strings.TrimSpace(string(shallow)) == "true" {
		t.Skip("a shallow clone has no root commit to reach")
	}
	beads, err := exec.Command("git", "-C", dir, "show", "HEAD:.beads/issues.jsonl").Output()
	if err != nil {
		t.Skipf("no committed beads file: %v", err)
	}
	var issues []model.Issue
	focus := ""
	for _, line := range strings.Split(string(beads), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var issue model.Issue
		if err := json.Unmarshal([]byte(line), &issue); err != nil {
			t.Fatalf("reading the beads file: %v", err)
		}
		if issue.Status == model.StatusTombstone {
			continue
		}
		if focus == "" && issue.Status == model.StatusClosed {
			focus = issue.ID
		}
		issues = append(issues, issue)
	}

	rr := recordGit(t)
	ours, theirs := beadInfos(issues)
	now := time.Now().UTC()
	beadsPath := filepath.Join(dir, ".beads", "issues.jsonl")
	for _, opts := range []CorrelatorOptions{{}, {CausalityBeadID: focus}} {
		name := fmt.Sprintf("%+v", opts)
		report, err := NewCorrelator(dir, beadsPath).GenerateReport(ours, opts)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want, err := bv.NewCorrelator(dir, beadsPath).GenerateReport(theirs,
			bv.CorrelatorOptions{CausalityBeadID: opts.CausalityBeadID})
		if err != nil {
			t.Fatalf("%s: bv: %v", name, err)
		}
		requireSame(t, "report "+name, report, want)

		orphans, err := NewOrphanDetectorAt(report, dir, now).DetectOrphans(ExtractOptions{})
		if err != nil {
			t.Fatalf("%s: orphans: %v", name, err)
		}
		wantOrphans, err := bv.NewOrphanDetectorAt(want, dir, now).DetectOrphans(bv.ExtractOptions{})
		if err != nil {
			t.Fatalf("%s: bv orphans: %v", name, err)
		}
		requireSame(t, "orphans "+name, orphans, wantOrphans)
	}

	for shape := range rr.seen {
		if !supportedShapes[shape] {
			t.Errorf("the correlator issued %q, which objgit does not answer", shape)
		}
	}
	if rr.seen["show --name-status"] == 0 {
		t.Errorf("the empty root commit was never asked about; seen: %v", rr.seen)
	}
}

// The lookup behind --robot-commit (vbx-x857): the commit's own header from
// `log -1`, and, for a commit outside the walked window, the single-commit
// correlation over the whole beads history, which walks it with `--no-walk`.
// Each is compared with bv's over every commit of the history fixture, under a
// limit that leaves some of them outside the window.
func TestCommitLookupMatchesBV(t *testing.T) {
	isolate(t)
	rr := recordGit(t)
	dir, issues := buildRepo(t, historyBeads, historyCommits, ".beads/issues.jsonl")
	beadsPath := filepath.Join(dir, ".beads", "issues.jsonl")
	ours, theirs := beadInfos(issues)

	revs, err := exec.Command("git", "-C", dir, "rev-list", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, limit := range []int{500, 3} {
		report, err := NewCorrelator(dir, beadsPath).GenerateReport(ours, CorrelatorOptions{Limit: limit})
		if err != nil {
			t.Fatal(err)
		}
		want, err := bv.NewCorrelator(dir, beadsPath).GenerateReport(theirs, bv.CorrelatorOptions{Limit: limit})
		if err != nil {
			t.Fatal(err)
		}
		for _, sha := range strings.Fields(string(revs)) {
			name := fmt.Sprintf("limit %d, %s", limit, sha[:8])
			got, err := NewReverseLookupWithRepo(report, dir).LookupByCommit(sha)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			wantResult, err := bv.NewReverseLookupWithRepo(want, dir).LookupByCommit(sha)
			if err != nil {
				t.Fatalf("%s: bv: %v", name, err)
			}
			requireSame(t, "lookup "+name, got, wantResult)

			single, err := NewCorrelator(dir, beadsPath).GenerateReport(ours,
				CorrelatorOptions{Limit: 0, TargetCommitSHA: sha})
			if err != nil {
				t.Fatalf("%s: single: %v", name, err)
			}
			wantSingle, err := bv.NewCorrelator(dir, beadsPath).GenerateReport(theirs,
				bv.CorrelatorOptions{Limit: 0, TargetCommitSHA: sha})
			if err != nil {
				t.Fatalf("%s: bv single: %v", name, err)
			}
			requireSame(t, "single-commit report "+name, single, wantSingle)
		}
	}
	for _, shape := range []string{"log -1", "log --no-merges --name-only --no-walk"} {
		if rr.seen[shape] == 0 {
			t.Errorf("%q was never issued; seen: %v", shape, rr.seen)
		}
	}
}

// A confirmation of a commit the bead does not link is resolved by
// ResolveCommitInRepo — `rev-parse --verify --quiet ...^{commit}` and `show
// --no-renames -m --first-parent --numstat` — which objgit refused, so the
// commit never reached the bead's history (vbx-j0bv). The report built with
// the confirmation is compared with bv's, for an unlinked commit named in
// full, abbreviated and by branch, and for a merge commit.
func TestConfirmedUnlinkedCommitMatchesBV(t *testing.T) {
	isolate(t)
	rr := recordGit(t)
	dir, issues := buildRepo(t, historyBeads, historyCommits, ".beads/issues.jsonl")
	gitOut := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	// A merge commit as well, so -m --first-parent has one to take the
	// first parent of.
	gitOut("checkout", "-q", "-b", "side", "HEAD~1")
	if err := os.WriteFile(filepath.Join(dir, "side.txt"), []byte("side\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitOut("add", "side.txt")
	gitOut("-c", "user.name=Ada", "-c", "user.email=ada@example.com", "commit", "-q", "-m", "Side work")
	gitOut("checkout", "-q", "main")
	gitOut("-c", "user.name=Ada", "-c", "user.email=ada@example.com", "merge", "-q", "--no-ff", "-m", "Merge side", "side")

	full := gitOut("rev-parse", "HEAD~1") // "Plan the build split": no bead links it
	merge := gitOut("rev-parse", "HEAD")
	beadsPath := filepath.Join(dir, ".beads", "issues.jsonl")
	ours, theirs := beadInfos(issues)
	for _, sha := range []string{full, full[:10], "main~1", merge} {
		feedbackDir := t.TempDir()
		stamp := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
		fb := CorrelationFeedback{CommitSHA: sha, BeadID: "hist-1", FeedbackAt: stamp,
			FeedbackBy: "tester", Type: FeedbackConfirm}
		if err := NewFeedbackStore(feedbackDir).Save(fb); err != nil {
			t.Fatal(err)
		}
		store := NewFeedbackStore(feedbackDir)
		if err := store.Load(); err != nil {
			t.Fatal(err)
		}
		bvStore := bv.NewFeedbackStore(feedbackDir)
		if err := bvStore.Load(); err != nil {
			t.Fatal(err)
		}
		report, err := NewCorrelator(dir, beadsPath).WithFeedbackStore(store).GenerateReport(ours, CorrelatorOptions{Limit: 500})
		if err != nil {
			t.Fatalf("%s: %v", sha, err)
		}
		want, err := bv.NewCorrelator(dir, beadsPath).WithFeedbackStore(bvStore).GenerateReport(theirs, bv.CorrelatorOptions{Limit: 500})
		if err != nil {
			t.Fatalf("%s: bv: %v", sha, err)
		}
		requireSame(t, "report confirming "+sha, report, want)

		confirmed := false
		for _, commit := range report.Histories["hist-1"].Commits {
			if commit.Confirmed && strings.HasPrefix(commit.SHA, full[:7]) || commit.SHA == merge && commit.Confirmed {
				confirmed = true
			}
		}
		if !confirmed {
			t.Errorf("confirming %s left it out of hist-1's history", sha)
		}
	}
	for _, shape := range []string{"rev-parse --verify --quiet", "show --no-renames -m --first-parent --numstat"} {
		if rr.seen[shape] == 0 {
			t.Errorf("no %q invocation was compared; seen: %v", shape, rr.seen)
		}
	}
}
