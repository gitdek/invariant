//go:build integration

package verify

import (
	"os"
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
// and its bounds wherever the package declares them. Renamed, split across
// files with its bounds apart, or declared as function values, the log
// buffer's explorer gets the very check it gets in explore.go (#960).
func TestAnyGoExplorerGetsTheCheckOneSizeLarger960(t *testing.T) {
	src := logBufferExplorer(t)
	split, values, _ := logBufferVariants(t)
	baseline := run(t, copyProject(t, "testdata/examples/03-log-buffer", nil))
	if !baseline.Passed || !baseline.EverySize() || baseline.Larger == nil || !baseline.Larger.Required {
		t.Fatalf("with explore.go, the log buffer should be proved at every size: passed %v, larger %+v", baseline.Passed, baseline.Larger)
	}
	for _, tc := range []struct {
		name  string
		files map[string]string
	}{
		{"renamed", map[string]string{"environment.go": src}},
		{"split across files, its bounds apart", split},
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
	const want = "the explorer can't be made one size larger: the code package declares no constant named MaxLines"
	if r.Larger == nil || r.Larger.Required || r.Larger.Passed || r.Larger.Message != want {
		t.Fatalf("larger %+v; want nothing claimed, because %q", r.Larger, want)
	}
	if !r.Passed || r.Claim() != "proved" {
		t.Errorf("passed %v, claim %q; want a pass, proved but not at every size", r.Passed, r.Claim())
	}
}
