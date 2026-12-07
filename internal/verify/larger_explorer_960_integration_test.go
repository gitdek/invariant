//go:build integration

package verify

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Each test here runs the whole gate, Gobra's proof and TLC included, one
// run at a time, so only what takes the real gate is here: the example's
// explorer, renamed, gets the check one size larger, and a check the gate
// can't make, in the package or in the sandbox's copy, is a row that leaves
// the gate's verdict as it was. How the check finds an explorer and its
// bounds, what the sandbox's copy holds one size larger, what each layout of
// the explorer reaches there, and why the gate can't make one larger are
// pinned without Docker, in larger_explorer_960_test.go and
// goexplorer_960_test.go (#960).

// logBufferWith is a copy of the log buffer whose explorer is files, in
// place of explore.go.
func logBufferWith(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := copyProject(t, "testdata/examples/03-log-buffer", nil)
	pkg := filepath.Join(dir, "logbuffer")
	if err := os.Remove(filepath.Join(pkg, "explore.go")); err != nil {
		t.Fatal(err)
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(pkg, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// The log buffer example itself, whose explorer tries every step through
// Try, gets the very check one size larger in a copy with its explorer
// renamed as it gets in explore.go (#960).
func TestTheLogBufferExampleRenamedGetsTheCheckOneSizeLarger960(t *testing.T) {
	const example = "../../examples/03-log-buffer"
	baseline := run(t, copyProject(t, example, nil))
	if !baseline.Passed || !baseline.EverySize() || baseline.Larger == nil || !baseline.Larger.Required {
		t.Fatalf("with explore.go, the example should be proved at every size: passed %v, larger %+v", baseline.Passed, baseline.Larger)
	}
	dir := copyProject(t, example, nil)
	pkg := filepath.Join(dir, "logbuffer")
	if err := os.Rename(filepath.Join(pkg, "explore.go"), filepath.Join(pkg, "environment.go")); err != nil {
		t.Fatal(err)
	}
	r := run(t, dir)
	if r.Larger == nil || !reflect.DeepEqual(*r.Larger, *baseline.Larger) {
		t.Fatalf("larger %+v; want the check explore.go gets: %+v", r.Larger, baseline.Larger)
	}
	if !r.Passed || !r.EverySize() {
		t.Errorf("passed %v, claim %q; want proved at every size", r.Passed, r.Claim())
	}
}

// A constant named after a bound is the explorer's only where the explorer
// declares it. Main read only explore.go, so a copy of the log buffer whose
// production code names a constant after a bound, and whose explorer names
// its size another way, passed with no check one size larger. Taking the
// constant from wherever the package declared it rewrote one the explorer
// never reads, and failed correct code. It passes again, with the row saying
// why the check isn't claimed (#960). Every reason the gate gives in the
// package takes this one's way to the receipt, so the rest are pinned
// without the gate, by TestGoLargerSaysWhyItCant960.
func TestABoundOutsideTheExplorerLeavesTheVerdictAsItWas960(t *testing.T) {
	r := run(t, logBufferWith(t, map[string]string{
		"explore.go": strings.ReplaceAll(logBufferExplorer(t), "Capacity", "BufferSize"),
		"config.go":  "package logbuffer\n\n// Capacity is the production buffer's size.\nconst Capacity = 1024\n",
	}))
	const want = "the explorer can't be made one size larger: the explorer's files declare no constant or variable named Capacity"
	if r.Larger == nil || r.Larger.Required || r.Larger.Passed || r.Larger.Message != want {
		t.Fatalf("larger %+v; want nothing claimed, because %q", r.Larger, want)
	}
	if !r.Passed || r.Claim() != "proved" {
		t.Errorf("passed %v, claim %q; want a pass, proved, as before", r.Passed, r.Claim())
	}
}

// The gate decides on the package as it is on disk, and the sandbox builds
// git's selection of it. Where the two differ, as with a file git ignores,
// the copy can refuse what the package allowed. That's a check not claimed,
// with the copy's reason, and never a gate that ends without a receipt
// (#960). The copy's refusal itself is pinned without the gate, by
// TestTheSandboxsCopyRefusesWhatGitLeavesOut960.
func TestARefusalInTheSandboxsCopyIsARow960(t *testing.T) {
	src := logBufferExplorer(t)
	dir := logBufferWith(t, map[string]string{
		"explore.go": strings.ReplaceAll(src, "MaxLines", "LinesEach"),
		// Git ignores it, so the sandbox never sees it. On disk it's part of
		// the explorer, and names the bound.
		"zz_local.go": "package logbuffer\n\n// A local override, never committed.\nconst MaxLines = 2\n\nvar Try = func(s State, tried func(string, []any, State)) {}\n",
	})
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("logbuffer/zz_local.go\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	r := run(t, dir)
	const want = "in the sandbox's copy, the explorer can't be made one size larger: the explorer's files declare no constant or variable named MaxLines"
	if r.Larger == nil || r.Larger.Required || r.Larger.Passed || r.Larger.Message != want {
		t.Fatalf("larger %+v; want nothing claimed, because %q", r.Larger, want)
	}
	if !r.Passed || r.Claim() != "proved" {
		t.Errorf("passed %v, claim %q; want a pass, proved", r.Passed, r.Claim())
	}
}
