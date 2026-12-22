package engine

import (
	"strings"
	"testing"

	"github.com/Dicklesworthstone/beads_viewer/pkg/version"
)

// vbx-zf0r: bv's version is the tagged module go.mod pins, never the
// "-dev+<rev>" of the engine's own untagged build, which the viewer would
// stamp on every asset URL of an --export-pages bundle.
func TestBVVersionIsThePinnedModules(t *testing.T) {
	want := bvModuleVersion()
	if want == "" || strings.Contains(want, "-dev") {
		t.Fatalf("the build records bv's module as %q", want)
	}
	if version.Version != want {
		t.Errorf("version.Version = %q, want the module's %q", version.Version, want)
	}
}
