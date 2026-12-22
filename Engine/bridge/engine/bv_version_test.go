package engine

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// vbx-zf0r: bv's version is the tagged module go.mod pins, never the
// "-dev+<rev>" of the engine's own untagged build, which the viewer would
// stamp on every asset URL of an --export-pages bundle.
//
// The check reads a real build, not this test binary: one built by Go 1.26 —
// the toolchain go.mod names, and CI's — records no dependencies in its build
// information, so an in-process check had nothing to read there and skipped,
// leaving CI checking nothing (vbx-nwdu). testdata/bvversion is a main
// importing the engine that prints version.Version; `go version -m` on it
// gives the module version the build records.
func TestBVVersionIsThePinnedModules(t *testing.T) {
	pinned := goModPin(t, bvModulePath)

	bin := filepath.Join(t.TempDir(), "bvversion")
	if out, err := exec.Command("go", "build", "-o", bin, "./testdata/bvversion").CombinedOutput(); err != nil {
		t.Fatalf("go build ./testdata/bvversion: %v\n%s", err, out)
	}
	meta, err := exec.Command("go", "version", "-m", bin).CombinedOutput()
	if err != nil {
		t.Fatalf("go version -m: %v\n%s", err, meta)
	}
	reported, err := exec.Command(bin).Output()
	if err != nil {
		t.Fatalf("running the build: %v", err)
	}

	recorded := recordedDepVersion(string(meta), bvModulePath)
	if err := checkBVVersion(pinned, recorded, strings.TrimSpace(string(reported))); err != nil {
		t.Fatal(err)
	}
}

// The check itself fails on each way the pin can go wrong.
func TestCheckBVVersion(t *testing.T) {
	cases := []struct {
		name, pinned, recorded, reported, want string
	}{
		{"agrees", "v0.30.0", "v0.30.0", "v0.30.0", ""},
		{"untagged pin", "v0.30.1-dev", "v0.30.1-dev", "v0.30.1-dev", "untagged"},
		{"build records another module version", "v0.30.0", "v0.29.1", "v0.29.1", "records bv's module"},
		{"build records none", "v0.30.0", "", "v0.30.0", "records bv's module"},
		{"engine's own dev version leaks", "v0.30.0", "v0.30.0", "v0.30.0-dev+abc123", "version.Version"},
	}
	for _, c := range cases {
		err := checkBVVersion(c.pinned, c.recorded, c.reported)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: unexpected error %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: error %v, want one mentioning %q", c.name, err, c.want)
		}
	}
}

// checkBVVersion holds a build to go.mod's pin: the pin is a tagged release,
// the build records bv's module at it, and version.Version reports it.
func checkBVVersion(pinned, recorded, reported string) error {
	if strings.Contains(pinned, "-dev") {
		return fmt.Errorf("go.mod pins an untagged bv: %q", pinned)
	}
	if recorded != pinned {
		return fmt.Errorf("the build records bv's module as %q, want go.mod's %q", recorded, pinned)
	}
	if reported != pinned {
		return fmt.Errorf("version.Version = %q, want the module's %q", reported, pinned)
	}
	return nil
}

// recordedDepVersion reads module's version from `go version -m` output, or
// "" when the build records no such dependency. A replaced module's "=>" line
// follows its "dep" line and is not what go.mod pins, so only "dep" counts.
func recordedDepVersion(meta, module string) string {
	for _, line := range strings.Split(meta, "\n") {
		f := strings.Fields(line)
		if len(f) >= 3 && f[0] == "dep" && f[1] == module {
			return f[2]
		}
	}
	return ""
}

// goModPin reads the version the engine's go.mod requires of module.
func goModPin(t *testing.T, module string) string {
	t.Helper()
	data, err := os.ReadFile("../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^\s*(?:require\s+)?` + regexp.QuoteMeta(module) + `\s+(\S+)`).FindSubmatch(data)
	if m == nil {
		t.Fatalf("go.mod does not require %s", module)
	}
	return string(m[1])
}
