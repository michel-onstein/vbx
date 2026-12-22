// Command bvversion prints the bv version a real build of the engine
// reports. TestBVVersionIsThePinnedModules builds it, because a test binary
// cannot be trusted to record its dependencies (vbx-nwdu).
package main

import (
	"fmt"

	"github.com/Dicklesworthstone/beads_viewer/pkg/version"

	_ "github.com/qjam/vbx/engine/engine"
)

func main() {
	fmt.Println(version.Version)
}
