package verify

import (
	"go/build"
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
// file and a comment declare nothing, and a file that doesn't parse is an
// error, never a missing explorer (#933, #960). They read different files.
// The review reads every non-test file, whatever its build constraints,
// since a gate on another machine may build one this machine leaves out. The
// check one size larger reads the files the sandbox's build takes here, for
// Linux on this machine's architecture with cgo off, which are what it
// explores.
func TestFindGoExplorer960(t *testing.T) {
	src := logBufferExplorer(t)
	split, apart, values, grouped := logBufferVariants(t)
	tryValue := "package logbuffer\n\nvar Try = func(s State, tried func(string, []any, State)) {}\n"
	explorer := GoExplorer{Files: []string{"explore.go"}, Init: true, Successors: true}
	withTry := func(files ...string) GoExplorer {
		return GoExplorer{Files: append([]string{"explore.go"}, files...), Init: true, Try: true, Successors: true}
	}
	for _, tc := range []struct {
		name   string
		files  map[string]string
		review GoExplorer
		built  *GoExplorer // the sandbox build's, where it isn't the review's
	}{
		{"explore.go", map[string]string{"explore.go": src}, explorer, nil},
		{"renamed", map[string]string{"environment.go": src}, GoExplorer{Files: []string{"environment.go"}, Init: true, Successors: true}, nil},
		{"split", split, GoExplorer{Files: []string{"initial.go", "steps.go"}, Init: true, Successors: true}, nil},
		{"split, its bounds apart", apart, GoExplorer{Files: []string{"initial.go", "steps.go"}, Init: true, Successors: true}, nil},
		{"function values", map[string]string{"environment.go": values}, GoExplorer{Files: []string{"environment.go"}, Init: true, Successors: true}, nil},
		{"grouped function values", map[string]string{"environment.go": grouped}, GoExplorer{Files: []string{"environment.go"}, Init: true, Successors: true}, nil},
		{"Try as a function value", map[string]string{"initial.go": "package logbuffer\n\n" + logBufferInit + "\n", "try.go": tryValue}, GoExplorer{Files: []string{"initial.go", "try.go"}, Init: true, Try: true}, nil},
		{"Init alone", map[string]string{"initial.go": "package logbuffer\n\n" + logBufferInit + "\n"}, GoExplorer{Files: []string{"initial.go"}, Init: true}, nil},
		{"methods, tests and comments", map[string]string{
			"methods.go":      "package logbuffer\n\nfunc (b *Buffer) Init() {}\nfunc (b *Buffer) Successors() {}\n",
			"notes.go":        "package logbuffer\n\n// func Init() State { return State{} }\n// func Try(s State) {}\n",
			"explore_test.go": "package logbuffer\n\nfunc Init() State { return State{} }\nfunc Try(s State, tried func(string, []any, State)) {}\n",
		}, GoExplorer{}, nil},
		// What the sandbox's build leaves out, the review still reads (#960).
		{"a generator the build ignores", map[string]string{"explore.go": src, "gen.go": "//go:build ignore\n\npackage main\n\nfunc Init() {}\n\nfunc main() {}\n"},
			GoExplorer{Files: []string{"explore.go", "gen.go"}, Init: true, Successors: true}, &explorer},
		{"a file for another system", map[string]string{"explore.go": src, "steps_windows.go": tryValue}, withTry("steps_windows.go"), &explorer},
		{"a file that needs cgo", map[string]string{"explore.go": src, "native.go": "package logbuffer\n\nimport \"C\"\n\nvar Try = func(s State, tried func(string, []any, State)) {}\n"}, withTry("native.go"), &explorer},
		{"a file of another package", map[string]string{"explore.go": src, "other.go": "package other\n\nfunc Try() {}\n"}, withTry("other.go"), &explorer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := logBufferPackage(t, tc.files)
			got, err := FindGoExplorer(dir)
			if err != nil || !reflect.DeepEqual(got, tc.review) {
				t.Fatalf("FindGoExplorer = %+v, %v; want %+v", got, err, tc.review)
			}
			if got.Whole() != (tc.review.Init && (tc.review.Try || tc.review.Successors)) {
				t.Errorf("Whole() = %v for %+v", got.Whole(), got)
			}
			built := tc.built
			if built == nil {
				built = &tc.review
			}
			if got := sandboxExplorer(t, dir); !reflect.DeepEqual(got, *built) {
				t.Errorf("the sandbox's build finds %+v; want %+v", got, *built)
			}
		})
	}
	// A review on one machine and a gate on another: whatever the gate
	// machine's architecture, the review names both step files, and the
	// sandbox's build takes the one for its own.
	steps := logBufferPackage(t, map[string]string{"explore.go": src, "steps_amd64.go": tryValue, "steps_arm64.go": tryValue})
	defer func(c build.Context) { sandboxBuild = c }(sandboxBuild)
	for _, goarch := range []string{"amd64", "arm64", "riscv64"} {
		sandboxBuild.GOARCH = goarch
		if got, err := FindGoExplorer(steps); err != nil || !reflect.DeepEqual(got, withTry("steps_amd64.go", "steps_arm64.go")) {
			t.Errorf("for a gate on %s, the review finds %+v, %v; want both step files", goarch, got, err)
		}
		want := explorer
		if goarch != "riscv64" {
			want = withTry("steps_" + goarch + ".go")
		}
		if got := sandboxExplorer(t, steps); !reflect.DeepEqual(got, want) {
			t.Errorf("on %s, the sandbox's build finds %+v; want %+v", goarch, got, want)
		}
	}
	// A template the build ignores needn't parse, but the review reads it.
	template := logBufferPackage(t, map[string]string{"explore.go": src, "gen_tmpl.go": "//go:build ignore\n\npackage logbuffer\n\nfunc {{.Name}}() {}\n"})
	if _, err := FindGoExplorer(template); err == nil || !strings.Contains(err.Error(), "gen_tmpl.go doesn't parse") {
		t.Errorf("the review reads a template the build ignores, so one that doesn't parse is an error, not %v", err)
	}
	if got := sandboxExplorer(t, template); !reflect.DeepEqual(got, explorer) {
		t.Errorf("the sandbox's build leaves out a template it ignores, but finds %+v", got)
	}
	if _, err := FindGoExplorer(logBufferPackage(t, map[string]string{"broken.go": "package logbuffer\n\nfunc {\n"})); err == nil {
		t.Error("a file that doesn't parse hides any explorer in it, so it's an error")
	}
	if _, err := FindGoExplorer(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("a package that can't be read is an error")
	}
}

// sandboxExplorer is the explorer among the files the sandbox's build takes,
// as the check one size larger finds it.
func sandboxExplorer(t *testing.T, dir string) GoExplorer {
	t.Helper()
	files, err := readGoFiles(dir, true)
	if err != nil {
		t.Fatalf("the sandbox's build can't read the package: %v", err)
	}
	return explorerIn(files)
}
