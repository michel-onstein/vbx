package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Dicklesworthstone/beads_viewer/pkg/hooks"
)

// Export hooks: bv's .bv/hooks.yaml, run around a report export_report
// writes, only when the session was opened with ExportHooks (vbx-uos).

type hookReportShape struct {
	reportShape
	HookPreOutput  string `json:"hook_pre_output"`
	HookPostOutput string `json:"hook_post_output"`
	HookError      string `json:"hook_error"`
}

// hookOutput is everything bv prints to stdout around the write, in order.
func (r hookReportShape) hookOutput() string { return r.HookPreOutput + r.HookPostOutput }

// reviewedDigest is what `bv --hooks-info` prints for the workspace's hooks:
// the digest a user reviews and then supplies as --trust-hooks.
func reviewedDigest(t *testing.T, dir string) string {
	t.Helper()
	loader := hooks.NewLoader(hooks.WithProjectDir(dir))
	if err := loader.Load(); err != nil {
		t.Fatalf("loading hooks: %v", err)
	}
	inspection, err := loader.Inspect()
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	return inspection.Digest
}

// hookDurations matches the run time bv's summary prints after each
// successful hook, the one part of the output that is not deterministic.
var hookDurations = regexp.MustCompile(`\((?:[0-9.]+(?:ns|µs|ms|h|m|s))+\)`)

// exportWithHooks writes hooksYAML (when not empty) into a fixture workspace,
// opens it with exportHooks, and exports to a file beside it.
func exportWithHooks(t *testing.T, exportHooks bool, hooksYAML string, grant ...string) (hookReportShape, string) {
	t.Helper()
	r, out, err := exportWithHooksTrust(t, exportHooks, hooksYAML, true, grant...)
	if err != nil {
		t.Fatalf("export_report: %v", err)
	}
	return r, out
}

// exportWithHooksTrust is exportWithHooks, trusting the reviewed digest only
// when trust is set, and returning the engine's refusal rather than failing.
func exportWithHooksTrust(t *testing.T, exportHooks bool, hooksYAML string, trust bool, grant ...string) (hookReportShape, string, error) {
	t.Helper()
	setClock(t, readinessClock)
	dir := newFixtureWorkspace(t)
	if hooksYAML != "" {
		writeFile(t, filepath.Join(dir, ".bv", "hooks.yaml"), hooksYAML)
	}
	s, err := Open(OpenConfig{Path: dir, ExportHooks: exportHooks})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(s.Close)
	out := filepath.Join(dir, "report.md")
	request := map[string]any{"path": out, "hooks_dir": dir, "hook_env": grant}
	if trust && hooksYAML != "" {
		request["trust_hooks"] = reviewedDigest(t, dir)
	}
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	reply, err := s.Call("export_report", raw)
	if err != nil {
		return hookReportShape{}, out, err
	}
	var r hookReportShape
	if err := json.Unmarshal(reply, &r); err != nil {
		t.Fatal(err)
	}
	return r, out, nil
}

func readMarker(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("marker %s: %v", path, err)
	}
	return string(data)
}

// The pre-export hook runs before the file exists and the post-export hook
// after, each with bv's BV_* context, a hook env entry expanded from it, and
// the summary printed as bv prints it.
func TestReportHooksRunAroundTheWrite(t *testing.T) {
	t.Setenv("PARITY_SECRET_TOKEN", "hunter2")
	const before = `if [ -e "$BV_EXPORT_PATH" ]; then echo present; else echo absent; fi > "$BV_EXPORT_PATH.pre"; ` +
		`printf "%s|%s|%s|%s|%s|%s\n" "$BV_EXPORT_FORMAT" "$BV_ISSUE_COUNT" "$BV_TIMESTAMP" "$GREETING" "$PARITY_SECRET_TOKEN" "$REGRANTED" >> "$BV_EXPORT_PATH.pre"`
	r, out := exportWithHooks(t, true, `hooks:
  pre-export:
    - name: before
      command: '`+before+`'
      env:
        GREETING: "hello ${BV_ISSUE_COUNT}"
        REGRANTED: "${PARITY_SECRET_TOKEN}"
  post-export:
    - command: 'wc -c < "$BV_EXPORT_PATH" | tr -d " " > "$BV_EXPORT_PATH.post"'
`, "PARITY_SECRET_TOKEN")
	if r.HookError != "" || r.Path != out {
		t.Fatalf("error=%q path=%q, want a written report", r.HookError, r.Path)
	}
	// --hook-env PARITY_SECRET_TOKEN lets the hook read the ambient token and
	// expand it in its own env.
	want := "absent\nmarkdown|5|2026-08-29T10:40:00Z|hello 5|hunter2|hunter2\n"
	if got := readMarker(t, out+".pre"); got != want {
		t.Errorf("pre marker = %q, want %q", got, want)
	}
	if got := strings.TrimSpace(readMarker(t, out+".post")); got != strconv.Itoa(r.Bytes) {
		t.Errorf("post marker = %q, want the report's %d bytes", got, r.Bytes)
	}
	wantPre := "  → Running pre-export hook \"before\": " + strconv.Quote(before) + "\n"
	wantOutput := "  → Running post-export hook \"post-export-1\": " + strconv.Quote(`wc -c < "$BV_EXPORT_PATH" | tr -d " " > "$BV_EXPORT_PATH.post"`) + "\n" +
		"Hook execution: 2 succeeded, 0 failed\n" +
		"  [OK] before (<d>)\n" +
		"  [OK] post-export-1 (<d>)\n" +
		"\n"
	if r.HookPreOutput != wantPre {
		t.Errorf("pre-export output = %q, want %q", r.HookPreOutput, wantPre)
	}
	if got := hookDurations.ReplaceAllString(r.HookPostOutput, "(<d>)"); got != wantOutput {
		t.Errorf("post-export output =\n%s\nwant\n%s", got, wantOutput)
	}
}

// Without --hook-env the ambient credential never reaches a hook, and a hook
// env entry expanding it gets nothing.
func TestReportHookEnvIsScrubbedUnlessGranted(t *testing.T) {
	t.Setenv("PARITY_SECRET_TOKEN", "hunter2")
	_, out := exportWithHooks(t, true, `hooks:
  pre-export:
    - command: 'printf "%s|%s\n" "$PARITY_SECRET_TOKEN" "$REGRANTED" > "$BV_EXPORT_PATH.pre"'
      env:
        REGRANTED: "${PARITY_SECRET_TOKEN}"
`)
	if got := readMarker(t, out+".pre"); got != "|\n" {
		t.Errorf("marker = %q, want an ungranted hook to see no credential", got)
	}
}

// A failing pre-export hook aborts: nothing is written, no summary is
// printed, and the failure is bv's exit 1.
func TestReportPreExportFailureWritesNothing(t *testing.T) {
	r, out := exportWithHooks(t, true, `hooks:
  pre-export:
    - name: gate
      command: 'echo nope >&2; exit 3'
  post-export:
    - command: 'touch "$BV_EXPORT_PATH.post"'
`)
	if r.HookError == "" || r.Path != "" {
		t.Fatalf("error=%q path=%q, want a failure and no write", r.HookError, r.Path)
	}
	for _, path := range []string{out, out + ".post"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s exists; a failed pre-export hook must stop the export", path)
		}
	}
	want := "  → Running pre-export hook \"gate\": \"echo nope >&2; exit 3\"\n"
	if r.HookPreOutput != want || r.HookPostOutput != "" {
		t.Errorf("hook output = %q, want %q", r.hookOutput(), want)
	}
	wantErr := "pre-export hook failed: pre-export hook \"gate\" failed: exit status 3"
	if r.HookError != wantErr {
		t.Errorf("hook error = %q, want %q", r.HookError, wantErr)
	}
}

// A failing post-export hook is reported in the summary; it fails the export
// only when it says `on_error: fail`, and then after the file is written.
func TestReportPostExportFailurePolicy(t *testing.T) {
	r, out := exportWithHooks(t, true, `hooks:
  post-export:
    - name: tolerated
      command: 'echo soft >&2; exit 1'
    - name: strict
      command: 'echo hard >&2; exit 2'
      on_error: fail
`)
	if r.HookError == "" || r.Path != out {
		t.Fatalf("error=%q path=%q, want a failure after the write", r.HookError, r.Path)
	}
	if _, err := os.Stat(out); err != nil {
		t.Errorf("report not written: %v", err)
	}
	want := "  → Running post-export hook \"tolerated\": \"echo soft >&2; exit 1\"\n" +
		"  → Running post-export hook \"strict\": \"echo hard >&2; exit 2\"\n" +
		"Hook execution: 0 succeeded, 2 failed\n" +
		"  [FAIL] tolerated: exit status 1\n" +
		"         stderr: soft\n" +
		"  [FAIL] strict: exit status 2\n" +
		"         stderr: hard\n" +
		"\n"
	if r.HookPostOutput != want {
		t.Errorf("hook output =\n%s\nwant\n%s", r.HookPostOutput, want)
	}
	wantErr := "Error: post-export hook \"strict\" failed: exit status 2 (export written to " + out + ")"
	if r.HookError != wantErr {
		t.Errorf("hook error = %q, want %q", r.HookError, wantErr)
	}

	// The same failure, tolerated: reported, and the export succeeds.
	r, _ = exportWithHooks(t, true, `hooks:
  post-export:
    - name: tolerated
      command: 'exit 1'
`)
	if r.HookError != "" || !strings.Contains(r.HookPostOutput, "  [FAIL] tolerated: exit status 1\n") {
		t.Errorf("error=%q output=%q, want a reported but tolerated failure", r.HookError, r.HookPostOutput)
	}
}

// A hook file that does not parse is bv's error: it exits 1 with "loading
// hooks: …" before anything is written (bv v0.27.0; v0.26 warned and went on).
func TestReportUnreadableHooksRefuse(t *testing.T) {
	_, out, err := exportWithHooksTrust(t, true, "hooks: [not, a, map\n", false)
	if err == nil || !strings.HasPrefix(err.Error(), "loading hooks: parsing ") {
		t.Fatalf("err = %v, want bv's loading hooks error", err)
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Error("a report was written despite unreadable hooks")
	}
}

// Hooks run only for the digest the user reviewed (bv v0.27.0's
// --trust-hooks): without it, or with a stale one, the export is refused
// before anything runs or is written, in bv's words.
func TestReportHooksNeedTrust(t *testing.T) {
	const config = "hooks:\n  pre-export:\n    - command: 'touch \"$BV_EXPORT_PATH.pre\"'\n"
	want := "project hooks are not trusted: review bv --hooks-info, then supply --trust-hooks with the reviewed digest, or use --no-hooks to export without running hooks"
	_, out, err := exportWithHooksTrust(t, true, config, false)
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
	for _, path := range []string{out, out + ".pre"} {
		if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
			t.Errorf("%s exists; an untrusted hook must stop the export", path)
		}
	}
}

// The app's session never runs a hook: a configured one is not even read,
// because running it is a subprocess the App Sandbox forbids. This is also
// --no-hooks, which is vbx-cli opening without ExportHooks.
func TestReportHooksNeedTheSessionOption(t *testing.T) {
	r, out := exportWithHooks(t, false, `hooks:
  pre-export:
    - command: 'touch "$BV_EXPORT_PATH.pre"; exit 1'
`)
	if r.HookError != "" || r.hookOutput() != "" || r.Path != out {
		t.Fatalf("error=%q output=%q path=%q, want a plain export", r.HookError, r.hookOutput(), r.Path)
	}
	if _, err := os.Stat(out + ".pre"); !os.IsNotExist(err) {
		t.Error("a hook ran in a session opened without ExportHooks")
	}
}

// No hook file is no hooks, and no output at all.
func TestReportWithoutHookFileIsSilent(t *testing.T) {
	r, out := exportWithHooks(t, true, "")
	if r.HookError != "" || r.hookOutput() != "" || r.Path != out {
		t.Fatalf("error=%q output=%q path=%q, want a plain export", r.HookError, r.hookOutput(), r.Path)
	}
}

// Content-only exports — the app's, with no path — never run a hook.
func TestReportWithoutPathRunsNoHooks(t *testing.T) {
	setClock(t, readinessClock)
	dir := newFixtureWorkspace(t)
	writeFile(t, filepath.Join(dir, ".bv", "hooks.yaml"), `hooks:
  pre-export:
    - command: 'touch "`+filepath.Join(dir, "ran")+`"'
`)
	s, err := Open(OpenConfig{Path: dir, ExportHooks: true})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(s.Close)
	r := call[hookReportShape](t, s, "export_report", map[string]any{"hooks_dir": dir})
	if r.hookOutput() != "" || r.Content == "" {
		t.Errorf("output=%q, want content and no hooks", r.hookOutput())
	}
	if _, err := os.Stat(filepath.Join(dir, "ran")); !os.IsNotExist(err) {
		t.Error("a hook ran for an export with no path")
	}
}
