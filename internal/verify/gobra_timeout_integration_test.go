//go:build integration

package verify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitdek/invariant/internal/gobra"
	"github.com/gitdek/invariant/internal/toolchain"
)

// Missing Docker or the pinned image's prerequisites fail this test, just as
// they fail the other real-verifier tests in CI's integration suite.
func TestGobraOwnTimeoutNamesUnfinishedMember(t *testing.T) {
	t.Setenv(toolchain.ContainerCPUsEnv, "2")
	outer, inner := gobra.Timeout, gobra.PackageTimeout
	gobra.Timeout, gobra.PackageTimeout = 2*time.Minute, 40*time.Second
	t.Cleanup(func() { gobra.Timeout, gobra.PackageTimeout = outer, inner })
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tiny.go"), []byte(gobraBranchesSource), 0o644); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	r, err := gobra.Run(t.Context(), toolchain.GobraImage, dir, true)
	if err == nil || r.Passed || !r.Overflow {
		t.Fatalf("want Gobra's own timeout with overflow checking: %+v, %v", r, err)
	}
	if time.Since(start) >= gobra.Timeout || strings.Contains(err.Error(), "didn't finish within") {
		t.Fatalf("container backstop fired before Gobra reported: %v", err)
	}
	for _, want := range []string{"The verification of package", "timed out after 40 seconds", "The verification of member .. - tiny.Branches(", "did not terminate", "1 member timed out", "tiny.go: Branches"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing Gobra timeout evidence %q: %v", want, err)
		}
	}
	for _, m := range r.Members {
		if m.Symbol == "Branches" && m.File == "tiny.go" && m.Reported && m.HasBody && !m.Verified && m.TimedOut {
			return
		}
	}
	t.Fatalf("Gobra did not report Branches unfinished: %+v", r.Members)
}

// Unedited source supplied with #946's timeout capture. With the pinned Gobra
// image, overflow checking and two CPUs it reported Branches at a 40s package
// deadline, exiting 1 after 45 seconds. The capture's bytes live in the offline
// acceptance tests; this test must obtain a fresh report from the real tool.
const gobraBranchesSource = `// +gobra
package tiny

type Alpha struct{ n int }

type Beta struct{ n int }

// @ requires acc(a)
// @ ensures acc(a)
func (a *Alpha) Start() { a.n = 1 }

// @ ensures r == b.n
func (b Beta) Start() (r int) { return b.n }

// @ requires 0 <= x && x < 100
// @ ensures r == x + 1
func Inc(x int) (r int) { return x + 1 }

// Expensive on purpose: Silicon explores each branch separately, 2^24 paths.
// @ ensures 0 <= r && r <= 24
func Branches(b0, b1, b2, b3, b4, b5, b6, b7, b8, b9, b10, b11, b12, b13, b14, b15, b16, b17, b18, b19, b20, b21, b22, b23 bool) (r int) {
	if b0 {
		r += 1
	}
	if b1 {
		r += 1
	}
	if b2 {
		r += 1
	}
	if b3 {
		r += 1
	}
	if b4 {
		r += 1
	}
	if b5 {
		r += 1
	}
	if b6 {
		r += 1
	}
	if b7 {
		r += 1
	}
	if b8 {
		r += 1
	}
	if b9 {
		r += 1
	}
	if b10 {
		r += 1
	}
	if b11 {
		r += 1
	}
	if b12 {
		r += 1
	}
	if b13 {
		r += 1
	}
	if b14 {
		r += 1
	}
	if b15 {
		r += 1
	}
	if b16 {
		r += 1
	}
	if b17 {
		r += 1
	}
	if b18 {
		r += 1
	}
	if b19 {
		r += 1
	}
	if b20 {
		r += 1
	}
	if b21 {
		r += 1
	}
	if b22 {
		r += 1
	}
	if b23 {
		r += 1
	}
	return r
}
`
