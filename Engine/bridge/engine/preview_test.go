package engine

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type previewResult struct {
	URL  string `json:"url"`
	Port int    `json:"port"`
}

func writeBundle(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	page := "<html><body>hello</body></html>"
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func previewOf(t *testing.T, s *Session, dir string) previewResult {
	t.Helper()
	return call[previewResult](t, s, "export_preview", map[string]any{"bundle_path": dir})
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

func requireDown(t *testing.T, url string) {
	t.Helper()
	if code, _ := get(t, url); code != 0 {
		t.Errorf("%s still answers (%d) after the preview was stopped", url, code)
	}
}

func TestPreviewServesTheBundleWithLiveReload(t *testing.T) {
	s := openFixture(t)
	p := previewOf(t, s, writeBundle(t))
	code, body := get(t, p.URL)
	if code != 200 || !strings.Contains(body, "hello") || !strings.Contains(body, "livereload.js") {
		t.Errorf("got %d %q", code, body)
	}
	if code, _ := get(t, p.URL+"/__preview__/livereload.js"); code != 200 {
		t.Errorf("live-reload script: %d", code)
	}
}

func TestPreviewOfTheSameBundleIsReused(t *testing.T) {
	s := openFixture(t)
	dir := writeBundle(t)
	first := previewOf(t, s, dir)
	second := previewOf(t, s, dir)
	if first.Port != second.Port {
		t.Errorf("a repeat preview started a second server: %d then %d", first.Port, second.Port)
	}
	s.previewMu.Lock()
	n := len(s.previews)
	s.previewMu.Unlock()
	if n != 1 {
		t.Errorf("%d servers held for one bundle", n)
	}
}

func TestPreviewStopShutsTheServerDown(t *testing.T) {
	s := openFixture(t)
	dir := writeBundle(t)
	p := previewOf(t, s, dir)
	out := call[struct {
		Stopped bool `json:"stopped"`
	}](t, s, "export_preview_stop", map[string]any{"bundle_path": dir})
	if !out.Stopped {
		t.Error("stop reported nothing running")
	}
	requireDown(t, p.URL)

	// Stopping again is not an error.
	again := call[struct {
		Stopped bool `json:"stopped"`
	}](t, s, "export_preview_stop", map[string]any{"bundle_path": dir})
	if again.Stopped {
		t.Error("second stop claimed to stop something")
	}

	// And a new preview works after a stop.
	q := previewOf(t, s, dir)
	if code, _ := get(t, q.URL); code != 200 {
		t.Errorf("preview after stop: %d", code)
	}
}

func TestSessionCloseStopsEveryPreview(t *testing.T) {
	s, err := Open(OpenConfig{Path: newFixtureWorkspace(t)})
	if err != nil {
		t.Fatal(err)
	}
	a := previewOf(t, s, writeBundle(t))
	b := previewOf(t, s, writeBundle(t))
	if a.Port == b.Port {
		t.Fatalf("two bundles shared port %d", a.Port)
	}
	s.Close()
	requireDown(t, a.URL)
	requireDown(t, b.URL)
}

func TestPreviewRefusesToLeaveTheBundle(t *testing.T) {
	s := openFixture(t)
	dir := writeBundle(t)
	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(dir, "leak.txt")); err != nil {
		t.Fatal(err)
	}
	p := previewOf(t, s, dir)
	if _, body := get(t, p.URL+"/leak.txt"); strings.Contains(body, "secret") {
		t.Error("a symlink led out of the bundle")
	}
}
