package engine

import (
	"os"
	"regexp"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/Dicklesworthstone/beads_viewer/pkg/version"
)

// vbx-zf0r: bv's version is the tagged module go.mod pins, never the
// "-dev+<rev>" of the engine's own untagged build, which the viewer would
// stamp on every asset URL of an --export-pages bundle.
//
// A test binary built by Go 1.26 — the toolchain go.mod names, and CI's —
// records no dependencies in its build information, though every real build
// of the engine does; Go 1.27 records them in both. So with no dependency
// record at all the test has nothing to read and skips, rather than failing
// on the toolchain; where there is one, it must be go.mod's version.
func TestBVVersionIsThePinnedModules(t *testing.T) {
	if info, ok := debug.ReadBuildInfo(); !ok || len(info.Deps) == 0 {
		t.Skip("this test binary records no dependencies (Go before 1.27)")
	}
	pinned := goModPin(t, bvModulePath)
	if got := bvModuleVersion(); got != pinned {
		t.Fatalf("the build records bv's module as %q, want go.mod's %q", got, pinned)
	}
	if strings.Contains(pinned, "-dev") {
		t.Fatalf("go.mod pins an untagged bv: %q", pinned)
	}
	if version.Version != pinned {
		t.Errorf("version.Version = %q, want the module's %q", version.Version, pinned)
	}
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
