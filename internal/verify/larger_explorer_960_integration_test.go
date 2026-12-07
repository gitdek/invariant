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

// The gate explores whatever file of the package declares Init and
// Successors, so the check one size larger finds the explorer the same way,
// and its bounds in the explorer's own files. Renamed, split across files,
// or declared as function values, the log buffer's explorer gets the very
// check it gets in explore.go (#960).
func TestAnyGoExplorerGetsTheCheckOneSizeLarger960(t *testing.T) {
	src := logBufferExplorer(t)
	split, _, values, _ := logBufferVariants(t)
	baseline := run(t, copyProject(t, "testdata/examples/03-log-buffer", nil))
	if !baseline.Passed || !baseline.EverySize() || baseline.Larger == nil || !baseline.Larger.Required {
		t.Fatalf("with explore.go, the log buffer should be proved at every size: passed %v, larger %+v", baseline.Passed, baseline.Larger)
	}
	for _, tc := range []struct {
		name  string
		files map[string]string
	}{
		{"renamed", map[string]string{"environment.go": src}},
		{"split across files", split},
		{"function values", map[string]string{"environment.go": values}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := run(t, logBufferWith(t, tc.files))
			if r.Larger == nil || !reflect.DeepEqual(*r.Larger, *baseline.Larger) {
				t.Fatalf("larger %+v; want the check explore.go gets: %+v", r.Larger, baseline.Larger)
			}
			if !r.Passed || !r.EverySize() {
				t.Errorf("passed %v, claim %q; want proved at every size", r.Passed, r.Claim())
			}
		})
	}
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

// An explorer that names no constant after one of its bounds can't be made
// one size larger. The gate claims nothing there, as before, and fails
// nothing, but the receipt now says why rather than nothing (#960).
func TestAGoExplorerWithoutItsBoundSaysWhy960(t *testing.T) {
	src := strings.ReplaceAll(logBufferExplorer(t), "MaxLines", "MaxWrites")
	r := run(t, logBufferWith(t, map[string]string{"explore.go": src}))
	const want = "the explorer can't be made one size larger: the explorer's files declare no constant or variable named MaxLines"
	if r.Larger == nil || r.Larger.Required || r.Larger.Passed || r.Larger.Message != want {
		t.Fatalf("larger %+v; want nothing claimed, because %q", r.Larger, want)
	}
	if !r.Passed || r.Claim() != "proved" {
		t.Errorf("passed %v, claim %q; want a pass, proved but not at every size", r.Passed, r.Claim())
	}
}

// A constant named after a bound is the explorer's only where the explorer
// declares it. Main read only explore.go, so these copies of the log buffer,
// where no explorer's file names the bound, passed with no check one size
// larger. Taking the constant from wherever the package declared it rewrote
// one the explorer never reads, and failed correct code. They pass again,
// with the row saying why the check isn't claimed (#960).
func TestABoundOutsideTheExplorerLeavesTheVerdictAsItWas960(t *testing.T) {
	src := logBufferExplorer(t)
	_, apart, _, _ := logBufferVariants(t)
	const cant = "the explorer can't be made one size larger: "
	none := func(name string) string { return "the explorer's files declare no constant or variable named " + name }
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"a production constant", map[string]string{
			"explore.go": strings.ReplaceAll(src, "Capacity", "BufferSize"),
			"config.go":  "package logbuffer\n\n// Capacity is the production buffer's size.\nconst Capacity = 1024\n",
		}, cant + none("Capacity")},
		{"a bound only in a generator the build ignores", map[string]string{
			"explore.go": strings.ReplaceAll(src, "MaxLines", "LinesEach"),
			"gen.go":     "//go:build ignore\n\npackage main\n\n// MaxLines is what the generator writes.\nconst MaxLines = 2\n\nfunc main() {}\n",
		}, cant + none("MaxLines")},
		{"bounds apart from the explorer", apart, cant + none("Capacity") + "; " + none("MaxLines") + "; " + none("Producers")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := run(t, logBufferWith(t, tc.files))
			if r.Larger == nil || r.Larger.Required || r.Larger.Passed || r.Larger.Message != tc.want {
				t.Fatalf("larger %+v; want nothing claimed, because %q", r.Larger, tc.want)
			}
			if !r.Passed || r.Claim() != "proved" {
				t.Errorf("passed %v, claim %q; want a pass, proved, as before", r.Passed, r.Claim())
			}
		})
	}
}

// The gate decides on the package as it is on disk, and the sandbox builds
// git's selection of it. Where the two differ, as with a file git ignores,
// the copy can refuse what the package allowed. That's a check not claimed,
// with the copy's reason, and never a gate that ends without a receipt
// (#960).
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
