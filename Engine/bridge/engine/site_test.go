package engine

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Dicklesworthstone/beads_viewer/pkg/export"
)

type siteShape struct {
	OutputDir  string `json:"output_dir"`
	Title      string `json:"title"`
	IssueCount int    `json:"issue_count"`
	TotalBytes int64  `json:"total_bytes"`
	Files      []struct {
		Path  string `json:"path"`
		Bytes int64  `json:"bytes"`
	} `json:"files"`
	Warnings         []string `json:"warnings"`
	SuggestedRepo    string   `json:"suggested_repo"`
	SuggestedProject string   `json:"suggested_project"`
}

func TestExportSiteBuildsABundle(t *testing.T) {
	s := openFixture(t)
	out := filepath.Join(t.TempDir(), "site")

	result := call[siteShape](t, s, "export_site", map[string]any{
		"output_dir":            out,
		"title":                 "Demo beads",
		"include_robot_outputs": true,
	})

	if result.IssueCount != 5 {
		t.Errorf("exported %d beads, want 5", result.IssueCount)
	}
	if result.TotalBytes == 0 || len(result.Files) == 0 {
		t.Fatalf("the bundle is empty: %+v", result)
	}

	// A SQLite payload is the point of the export.
	sawDatabase := false
	for _, file := range result.Files {
		if filepath.Ext(file.Path) == ".db" || filepath.Ext(file.Path) == ".sqlite3" {
			sawDatabase = true
		}
	}
	if !sawDatabase {
		t.Errorf("no database in the bundle: %+v", result.Files)
	}

	// Largest first, because the file about to blow a host's size limit is
	// the one worth seeing.
	for i := 1; i < len(result.Files); i++ {
		if result.Files[i-1].Bytes < result.Files[i].Bytes {
			t.Errorf("files are not ordered by size: %+v", result.Files)
			break
		}
	}

	// The reported total matches what is actually on disk.
	var onDisk int64
	_ = filepath.Walk(out, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			onDisk += info.Size()
		}
		return nil
	})
	if onDisk != result.TotalBytes {
		t.Errorf("reported %d bytes, found %d on disk", result.TotalBytes, onDisk)
	}
}

func TestExportSiteRequiresAnOutputDirectory(t *testing.T) {
	s := openFixture(t)
	for _, req := range [][]byte{nil, []byte(`{}`), []byte(`{"output_dir":""}`)} {
		if _, err := s.Call("export_site", req); err == nil {
			t.Errorf("expected an error for %q", req)
		}
	}
}

func TestPreviewRejectsSomethingThatIsNotABundle(t *testing.T) {
	s := openFixture(t)
	// A directory with no index.html is not a built bundle, and serving it
	// would present an empty page as a working site.
	if _, err := s.Call("export_preview",
		[]byte(`{"bundle_path":"`+t.TempDir()+`"}`)); err == nil {
		t.Error("expected an error for a directory that is not a bundle")
	}
	if _, err := s.Call("export_preview", nil); err == nil {
		t.Error("expected an error when no path is given")
	}
}

func TestCloudflareReportsWhatItCannotDo(t *testing.T) {
	s := openFixture(t)

	var hint struct {
		Supported bool   `json:"supported"`
		Reason    string `json:"reason"`
		Command   string `json:"command"`
		Project   string `json:"project"`
	}
	hint = call[struct {
		Supported bool   `json:"supported"`
		Reason    string `json:"reason"`
		Command   string `json:"command"`
		Project   string `json:"project"`
	}](t, s, "export_cloudflare_hint", map[string]any{
		"bundle_path": "/tmp/my site", "project": "demo",
	})

	// Saying plainly that this path is unavailable, and how to do it by hand,
	// beats a half-working reimplementation of wrangler's upload protocol.
	if hint.Supported {
		t.Error("claimed Cloudflare deployment is supported in-process")
	}
	if hint.Reason == "" {
		t.Error("no reason given")
	}
	// A path with a space has to survive being pasted into a shell.
	if !strings.Contains(hint.Command, `'/tmp/my site'`) {
		t.Errorf("the command does not quote the path: %s", hint.Command)
	}
}

func TestShellQuote(t *testing.T) {
	cases := map[string]string{
		"":             ".",
		"/tmp/site":    "/tmp/site",
		"/tmp/my site": `'/tmp/my site'`,
		`/tmp/it's`:    `'/tmp/it'\''s'`,
		"/tmp/a$b":     `'/tmp/a$b'`,
	}
	for input, want := range cases {
		if got := shellQuote(input); got != want {
			t.Errorf("shellQuote(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestDeployRequiresItsInputs(t *testing.T) {
	s := openFixture(t)
	cases := map[string][]byte{
		"nothing":   nil,
		"no bundle": []byte(`{"repo":"me/site","token":"t"}`),
		"no repo":   []byte(`{"bundle_path":"/tmp","token":"t"}`),
		"no token":  []byte(`{"bundle_path":"/tmp","repo":"me/site"}`),
	}
	for name, req := range cases {
		if _, err := s.Call("export_deploy_github", req); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// The GitHub client is exercised against a stub, so the request shaping is
// covered without touching the network.

func TestGitHubClientResolvesTheOwnerFromTheToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("token was not sent as a bearer: %q", r.Header.Get("Authorization"))
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"login": "octocat"})
	}))
	defer server.Close()

	client := &githubClient{token: "test-token", http: server.Client()}
	original := githubAPIBase
	githubAPIBase = server.URL
	defer func() { githubAPIBase = original }()

	owner, name, err := client.resolveRepo("dashboard")
	if err != nil {
		t.Fatalf("resolveRepo: %v", err)
	}
	if owner != "octocat" || name != "dashboard" {
		t.Errorf("resolved to %s/%s", owner, name)
	}

	// An explicit owner is taken as given, with no round trip at all.
	owner, name, err = client.resolveRepo("someone/else")
	if err != nil || owner != "someone" || name != "else" {
		t.Errorf("explicit owner resolved to %s/%s (%v)", owner, name, err)
	}
}

func TestGitHubClientSurfacesTheAPIMessage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": "Bad credentials"})
	}))
	defer server.Close()

	client := &githubClient{token: "bad", http: server.Client()}
	original := githubAPIBase
	githubAPIBase = server.URL
	defer func() { githubAPIBase = original }()

	_, _, err := client.resolveRepo("dashboard")
	if err == nil {
		t.Fatal("expected an error")
	}
	// GitHub's own message is far more useful than the status alone.
	if !strings.Contains(err.Error(), "Bad credentials") {
		t.Errorf("error does not carry the API message: %v", err)
	}
}

// vbx-q83: bv 0.26's --export-graph gives the interactive graph the git
// history when the workspace is itself a checkout (v0.30.0: under a pinned
// clock too). The payload carries `history_stats` only when it had a history.
func TestExportSiteGraphCarriesHistoryLikeBV(t *testing.T) {
	export := func(t *testing.T, epoch string) string {
		t.Setenv("SOURCE_DATE_EPOCH", epoch)
		b := newRepo(t)
		b.write(".beads/issues.jsonl", staleBeads)
		b.commit("Add beads", "ada")
		s, err := Open(OpenConfig{Path: b.dir, SkipPhase2: true})
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		t.Cleanup(s.Close)
		out := filepath.Join(t.TempDir(), "site")
		call[siteShape](t, s, "export_site", map[string]any{
			"output_dir": out, "interactive_graph": true,
		})
		html, err := os.ReadFile(filepath.Join(out, "graph.html"))
		if err != nil {
			t.Fatalf("reading graph.html: %v", err)
		}
		return string(html)
	}

	if html := export(t, ""); !strings.Contains(html, "history_stats") {
		t.Error("graph.html has no history_stats in a checkout; bv gives the graph its history")
	}
	// bv v0.30.0 no longer skips the walk under a pinned clock.
	if html := export(t, "1788000000"); !strings.Contains(html, "history_stats") {
		t.Error("graph.html has no history_stats under a pinned clock; bv v0.30.0 gives the graph its history there too")
	}
}

// vbx-farq: a repository for a named organisation is created under that
// organisation (as bv's `gh repo create owner/name` does), never under the
// token's own account; the token's own login still uses /user/repos.
func TestEnsureRepositoryCreatesUnderTheNamedOwner(t *testing.T) {
	cases := []struct {
		owner, wantPath string
		orgStatus       int
		wantErr         string
	}{
		{"acme", "/orgs/acme/repos", http.StatusCreated, ""},
		{"Octocat", "/user/repos", http.StatusCreated, ""},
		{"nobody", "/orgs/nobody/repos", http.StatusNotFound, `"nobody" is neither`},
	}
	for _, tc := range cases {
		t.Run(tc.owner, func(t *testing.T) {
			var posted []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/user":
					_ = json.NewEncoder(w).Encode(map[string]string{"login": "octocat"})
				case r.Method == http.MethodGet:
					w.WriteHeader(http.StatusNotFound)
				default:
					posted = append(posted, r.URL.Path)
					if r.URL.Path == "/user/repos" {
						w.WriteHeader(http.StatusCreated)
					} else {
						w.WriteHeader(tc.orgStatus)
					}
				}
			}))
			defer server.Close()
			original := githubAPIBase
			githubAPIBase = server.URL
			defer func() { githubAPIBase = original }()

			client := &githubClient{token: "t", http: server.Client()}
			created, err := client.ensureRepository(tc.owner, "dashboard", true)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || !created {
				t.Fatalf("ensureRepository: created=%v err=%v", created, err)
			}
			if len(posted) != 1 || posted[0] != tc.wantPath {
				t.Errorf("POSTed to %v, want %s", posted, tc.wantPath)
			}
		})
	}
}

// TestExportSiteViewerCarriesBVsAdditions holds the app's bundle to bv's own:
// the viewer is copied from the exporter embedded in the pinned bv module, so
// the readiness filters, Hygiene tab, check-dep HUD, Tree mode and CSV/JSON
// export that bv 0.28-0.30 added arrive with it (vbx-v71u.15). A byte-for-byte
// match with what bv writes is the claim; the markers say what is in those
// bytes, so a bump that drops a feature fails here rather than silently.
func TestExportSiteViewerCarriesBVsAdditions(t *testing.T) {
	s := openFixture(t)
	out := filepath.Join(t.TempDir(), "site")
	call[siteShape](t, s, "export_site", map[string]any{
		"output_dir": out,
		"title":      "Demo beads",
	})

	want := filepath.Join(t.TempDir(), "bv")
	if err := export.CopyEmbeddedAssets(want, "Demo beads"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"index.html", "viewer.js", "graph.js", "charts.js", "styles.css"} {
		got, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatalf("%s missing from the bundle: %v", name, err)
		}
		exp, err := os.ReadFile(filepath.Join(want, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, exp) {
			t.Errorf("%s differs from bv's embedded copy", name)
		}
	}

	markers := map[string][]string{
		"index.html": {"Hygiene", "check-dep", "active-not-ready-filter-pill", "Tree mode"},
		"viewer.js":  {"Hygiene", "check-dep", "text/csv"},
		"graph.js":   {"what-if"},
	}
	for name, words := range markers {
		data, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range words {
			if !bytes.Contains(bytes.ToLower(data), bytes.ToLower([]byte(w))) {
				t.Errorf("%s lacks %q", name, w)
			}
		}
	}
}

func TestExportSiteWritesREADMEAndSubtitle(t *testing.T) {
	s := openFixture(t)
	out := filepath.Join(t.TempDir(), "site")
	call[siteShape](t, s, "export_site", map[string]any{
		"output_dir": out,
		"title":      "Demo beads",
		"subtitle":   "A quiet subtitle",
	})

	readme, err := os.ReadFile(filepath.Join(out, "README.md"))
	if err != nil {
		t.Fatalf("README.md missing from the bundle: %v", err)
	}
	for _, want := range []string{"# Demo beads\n", "## 📊 Executive Summary", "## 📋 Status Summary", "by [bv](https://github.com/Dicklesworthstone/beads_viewer)*"} {
		if !strings.Contains(string(readme), want) {
			t.Errorf("README.md lacks %q:\n%s", want, readme)
		}
	}

	want := filepath.Join(t.TempDir(), "bv")
	if err := export.CopyEmbeddedAssetsWithSubtitle(want, "Demo beads", "A quiet subtitle"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(out, "index.html"))
	exp, _ := os.ReadFile(filepath.Join(want, "index.html"))
	if !bytes.Equal(got, exp) || !bytes.Contains(got, []byte("A quiet subtitle")) {
		t.Errorf("index.html does not carry the subtitle as bv renders it")
	}
}

func TestSiteREADMEHelpers(t *testing.T) {
	if got := truncateTitle("héllo wörld, long title", 10); got != "héllo w..." {
		t.Errorf("truncateTitle = %q", got)
	}
	if got := escapeMarkdownTableCell("a|b\nc\r"); got != `a\|b c` {
		t.Errorf("escapeMarkdownTableCell = %q", got)
	}
	if got := siteREADME("", nil, nil); !strings.HasPrefix(got, "# Project Dashboard\n") {
		t.Errorf("an empty title should read Project Dashboard: %q", got)
	}
}

// vbx-zf0r: export_site without the interactive graph writes no graph.html,
// as bv's --export-pages writes none — and its triage still reads the git
// history, which was once tied to the graph. The database records HEAD's
// commit and the envelope, as bv's does.
func TestExportSiteTriageHistoryWithoutTheGraph(t *testing.T) {
	b := newRepo(t)
	b.write(".beads/issues.jsonl", staleBeads)
	head := b.commit("Add beads", "ada")
	s, err := Open(OpenConfig{Path: b.dir, SkipPhase2: true})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(s.Close)
	out := filepath.Join(t.TempDir(), "site")
	result := call[siteShape](t, s, "export_site", map[string]any{
		"output_dir": out, "include_robot_outputs": true,
	})
	if _, err := os.Stat(filepath.Join(out, "graph.html")); !os.IsNotExist(err) {
		t.Errorf("graph.html written without the interactive graph: %v", err)
	}
	if result.Title != "Beads Viewer" {
		t.Errorf("an untitled bundle reports %q, want the viewer's own heading", result.Title)
	}

	var triage struct {
		DataHash string `json:"data_hash"`
		Meta     struct {
			HistoryStatus string `json:"history_status"`
		} `json:"meta"`
	}
	raw, err := os.ReadFile(filepath.Join(out, "data", "triage.json"))
	if err != nil {
		t.Fatalf("reading triage.json: %v", err)
	}
	if err := json.Unmarshal(raw, &triage); err != nil {
		t.Fatalf("decoding triage.json: %v", err)
	}
	if triage.DataHash == "" {
		t.Error("triage.json carries no robot envelope")
	}
	if triage.Meta.HistoryStatus != "ok" {
		t.Errorf("triage's history_status is %q without the graph, want ok", triage.Meta.HistoryStatus)
	}

	db, err := sql.Open("sqlite", filepath.Join(out, "beads.sqlite3"))
	if err != nil {
		t.Fatalf("opening the database: %v", err)
	}
	defer db.Close()
	meta := map[string]string{}
	rows, err := db.Query(`SELECT key, value FROM export_meta`)
	if err != nil {
		t.Fatalf("reading export_meta: %v", err)
	}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			t.Fatal(err)
		}
		meta[key] = value
	}
	rows.Close()
	if meta["git_commit"] != head {
		t.Errorf("export_meta git_commit = %q, want HEAD %q", meta["git_commit"], head)
	}
	if _, titled := meta["title"]; titled {
		t.Errorf("an untitled bundle records a title: %q", meta["title"])
	}
	if meta["source_kind"] == "" || meta["claims_proven"] == "false" {
		t.Errorf("export_meta does not carry the envelope of a complete load: %v", meta)
	}
}

// bv's --label, --recipe and --graph-root narrow the --export-pages bundle to
// the scope's beads; the export once took no scope and wrote the whole
// workspace whatever was asked (vbx-3faz).
func TestExportSiteCarriesOnlyTheScope(t *testing.T) {
	s := openFixture(t)
	for _, tc := range []struct {
		name  string
		scope map[string]any
		want  []string
	}{
		{"unscoped", map[string]any{}, []string{"a", "b", "c", "d", "e"}},
		{"label", map[string]any{"label": "core"}, []string{"a", "b"}},
		{"unknown label", map[string]any{"label": "no-such-label"}, nil},
		{"graph root", map[string]any{"graph_root": "b"}, []string{"a", "b"}},
		{"recipe", map[string]any{"recipe": "actionable"}, []string{"c", "d"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "site")
			request := map[string]any{"output_dir": out}
			for key, value := range tc.scope {
				request[key] = value
			}
			result := call[siteShape](t, s, "export_site", request)
			if result.IssueCount != len(tc.want) {
				t.Errorf("reported %d beads, want %d", result.IssueCount, len(tc.want))
			}
			db, err := sql.Open("sqlite", filepath.Join(out, "beads.sqlite3"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			rows, err := db.Query("SELECT id FROM issues ORDER BY id")
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var got []string
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					t.Fatal(err)
				}
				got = append(got, id)
			}
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Errorf("the database holds %v, want %v", got, tc.want)
			}
		})
	}
}
