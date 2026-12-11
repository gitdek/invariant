package gobra

import (
	"fmt"
	"go/build"
	"runtime"
)

// Match the sandbox's build, as goexplorer.go does: Linux on the gate
// machine's architecture, cgo disabled, and no custom build tags.
func buildRefusals(dir, name string) []string {
	c := build.Default
	c.GOOS, c.GOARCH, c.CgoEnabled, c.BuildTags = "linux", runtime.GOARCH, false, nil
	match, err := c.MatchFile(dir, name)
	if err != nil {
		return []string{fmt.Sprintf("%s:1: refused before Gobra runs: cannot match the sandbox's build constraints: %v", name, err)}
	}
	if !match {
		return []string{fmt.Sprintf("%s:1: refused before Gobra runs: selected proof file is excluded by the sandbox's build (linux/%s, cgo disabled, no custom build tags)", name, runtime.GOARCH)}
	}
	// Imports, including import "C", already have an assumption refusal.
	return nil
}
