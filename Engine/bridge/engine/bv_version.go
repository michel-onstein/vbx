package engine

import (
	"runtime/debug"

	"github.com/Dicklesworthstone/beads_viewer/pkg/version"
)

// bvModulePath is the module the engine's analysis is.
const bvModulePath = "github.com/Dicklesworthstone/beads_viewer"

// bv's version package resolves its version from the main module's build
// information, and in vbx the main module is the engine, not bv: an untagged
// build of it reads as "v0.30.0-dev+<rev>", which the viewer then stamps on
// every asset URL (`head_init.js?v=…`) of an --export-pages bundle. The bv
// code that runs is the tagged module go.mod pins, so its version is that
// module's — and the bundle comes out as bv's release writes it (vbx-zf0r).
func init() {
	if v := bvModuleVersion(); v != "" {
		version.Version = v
	}
}

// bvModuleVersion is the version of bv's module this binary was built
// against, or "" when the build carries no record of it.
func bvModuleVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, dep := range info.Deps {
		if dep.Path == bvModulePath {
			return dep.Version
		}
	}
	return ""
}
