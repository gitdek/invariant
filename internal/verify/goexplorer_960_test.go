package verify

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	logBufferInit       = "func Init() State { return State{} }"
	logBufferSuccessors = "func Successors(s State) []State {"
	logBufferBounds     = "const (\n\tProducers = 2\n\tCapacity  = 2\n\tMaxLines  = 2\n)\n"
)

// logBufferLarger is the log buffer's bounds one size larger: Capacity = 3,
// MaxLines = 3 and Producers = {p1, p2, p3}.
var logBufferLarger = map[string]int{"Capacity": 3, "MaxLines": 3, "Producers": 3}

// logBufferExplorer is the log buffer's explorer, as its copy in testdata
// has it, with Init and Successors and its bounds in one const block.
func logBufferExplorer(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/examples/03-log-buffer/logbuffer/explore.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{logBufferInit, logBufferSuccessors, logBufferBounds} {
		if strings.Count(string(b), want) != 1 {
			t.Fatalf("the log buffer's explorer changed: %q isn't in it once", want)
		}
	}
	return string(b)
}

// logBufferVariants are the log buffer's explorer as other files hold it:
// split across two files, each holding some of its bounds; split with its
// bounds apart from it, in files that declare no part of the explorer; and
// declared as function values, alone or grouped.
func logBufferVariants(t *testing.T) (split, apart map[string]string, values, grouped string) {
	t.Helper()
	src := logBufferExplorer(t)
	steps := strings.Replace(strings.Replace(src, logBufferBounds, "", 1), logBufferInit, "", 1)
	split = map[string]string{
		"initial.go": "package logbuffer\n\n// The bounds TLC checks within, but MaxLines.\nconst (\n\tProducers = 2\n\tCapacity  = 2\n)\n\n" + logBufferInit + "\n",
		"steps.go":   strings.Replace(strings.Replace(src, logBufferBounds, "const MaxLines = 2\n", 1), logBufferInit, "", 1),
	}
	apart = map[string]string{
		"initial.go": "package logbuffer\n\n" + logBufferInit + "\n",
		"steps.go":   steps,
		"bounds.go":  "package logbuffer\n\n// The bounds TLC checks within, but MaxLines.\nconst (\n\tProducers = 2\n\tCapacity  = 2\n)\n",
		"lines.go":   "package logbuffer\n\nconst MaxLines = 2\n",
	}
	values = strings.Replace(src, logBufferInit, "var Init = func() State { return State{} }", 1)
	values = strings.Replace(values, logBufferSuccessors, "var Successors = func(s State) []State {", 1)
	// Successors is the explorer's last declaration, so the group closes
	// after it.
	grouped = strings.Replace(src, logBufferInit, "", 1)
	grouped = strings.Replace(grouped, logBufferSuccessors, "var (\n\tInit       = func() State { return State{} }\n\tSuccessors = func(s State) []State {", 1)
	if !strings.HasSuffix(grouped, "\treturn out\n}\n") {
		t.Fatal("the log buffer's explorer no longer ends with Successors")
	}
	grouped += ")\n"
	return split, apart, values, grouped
}

// logBufferPackage is the log buffer's code package, as its copy in testdata
// has it, with files in place of its explorer, explore.go.
func logBufferPackage(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "logbuffer")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	code, err := os.ReadFile("testdata/examples/03-log-buffer/logbuffer/logbuffer.go")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "logbuffer.go"), code, 0o644); err != nil {
		t.Fatal(err)
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// The review and the check one size larger find a Go explorer the same
// way: the files that declare Init, Try or Successors, as functions or as
// package-level function values, whatever they're named. A method, a test
// file, a comment and a file the build leaves out declare nothing, and a
// file the build takes that doesn't parse is an error, never a missing
// explorer (#933, #960).
func TestFindGoExplorer960(t *testing.T) {
	src := logBufferExplorer(t)
	split, apart, values, grouped := logBufferVariants(t)
	tryValue := "package logbuffer\n\nvar Try = func(s State, tried func(string, []any, State)) {}\n"
	explorer := GoExplorer{Files: []string{"explore.go"}, Init: true, Successors: true}
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  GoExplorer
	}{
		{"explore.go", map[string]string{"explore.go": src}, GoExplorer{Files: []string{"explore.go"}, Init: true, Successors: true}},
		{"renamed", map[string]string{"environment.go": src}, GoExplorer{Files: []string{"environment.go"}, Init: true, Successors: true}},
		{"split", split, GoExplorer{Files: []string{"initial.go", "steps.go"}, Init: true, Successors: true}},
		{"split, its bounds apart", apart, GoExplorer{Files: []string{"initial.go", "steps.go"}, Init: true, Successors: true}},
		{"function values", map[string]string{"environment.go": values}, GoExplorer{Files: []string{"environment.go"}, Init: true, Successors: true}},
		{"grouped function values", map[string]string{"environment.go": grouped}, GoExplorer{Files: []string{"environment.go"}, Init: true, Successors: true}},
		{"Try as a function value", map[string]string{"initial.go": "package logbuffer\n\n" + logBufferInit + "\n", "try.go": tryValue}, GoExplorer{Files: []string{"initial.go", "try.go"}, Init: true, Try: true}},
		{"Init alone", map[string]string{"initial.go": "package logbuffer\n\n" + logBufferInit + "\n"}, GoExplorer{Files: []string{"initial.go"}, Init: true}},
		{"methods, tests and comments", map[string]string{
			"methods.go":      "package logbuffer\n\nfunc (b *Buffer) Init() {}\nfunc (b *Buffer) Successors() {}\n",
			"notes.go":        "package logbuffer\n\n// func Init() State { return State{} }\n// func Try(s State) {}\n",
			"explore_test.go": "package logbuffer\n\nfunc Init() State { return State{} }\nfunc Try(s State, tried func(string, []any, State)) {}\n",
		}, GoExplorer{}},
		// The sandbox builds for Linux without cgo, and Go leaves out of the
		// package what its build constraints exclude, so the explorer is
		// what's left (#960).
		{"a generator the build ignores", map[string]string{"explore.go": src, "gen.go": "//go:build ignore\n\npackage main\n\nfunc Init() {}\n\nfunc main() {}\n"}, explorer},
		{"a template the build ignores, which doesn't parse", map[string]string{"explore.go": src, "gen_tmpl.go": "//go:build ignore\n\npackage logbuffer\n\nfunc {{.Name}}() {}\n"}, explorer},
		{"a file for another system", map[string]string{"explore.go": src, "steps_windows.go": tryValue}, explorer},
		{"a file that needs cgo", map[string]string{"explore.go": src, "native.go": "package logbuffer\n\nimport \"C\"\n\nvar Try = func(s State, tried func(string, []any, State)) {}\n"}, explorer},
		{"a file of another package", map[string]string{"explore.go": src, "other.go": "package other\n\nfunc Try() {}\n"}, explorer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := FindGoExplorer(logBufferPackage(t, tc.files))
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("FindGoExplorer = %+v, %v; want %+v", got, err, tc.want)
			}
			if got.Whole() != (tc.want.Init && (tc.want.Try || tc.want.Successors)) {
				t.Errorf("Whole() = %v for %+v", got.Whole(), got)
			}
		})
	}
	if _, err := FindGoExplorer(logBufferPackage(t, map[string]string{"broken.go": "package logbuffer\n\nfunc {\n"})); err == nil {
		t.Error("a file that doesn't parse hides any explorer in it, so it's an error")
	}
	if _, err := FindGoExplorer(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("a package that can't be read is an error")
	}
}
