package verify

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/project"
)

// The check one size larger finds a Go explorer by what its package
// declares, and each bound's constant or variable in the explorer's own
// files, and writes each one size larger where it's written. explore.go
// comes out as it did before, and so does the same file under another name
// (#960). What the build leaves out isn't the explorer's, and a declaration
// outside the explorer's files is none of its business.
func TestGoLargerFindsTheExplorerAndItsBounds960(t *testing.T) {
	src := logBufferExplorer(t)
	larger := string(largerExplorer([]byte(src), logBufferLarger))
	split, _, values, grouped := logBufferVariants(t)
	varBounds := "var (\n\tProducers = 2\n\tCapacity  = 2\n\tMaxLines  = 2\n)\n"
	const readsMaxLines = "\nfunc lines(b *struct{ MaxLines int }) int {\n\tn := MaxLines\n\tb.MaxLines = n\n\treturn n\n}\n"
	for _, tc := range []struct {
		name  string
		files map[string]string
		edit  func(t *testing.T, dir string)
		want  map[string]string
	}{
		{name: "explore.go", files: map[string]string{"explore.go": src}, want: map[string]string{"explore.go": larger}},
		{name: "renamed", files: map[string]string{"environment.go": src}, want: map[string]string{"environment.go": larger}},
		{name: "split across files, each holding some of its bounds", files: split, want: map[string]string{
			"initial.go": strings.Replace(strings.Replace(split["initial.go"], "\tProducers = 2\n", "\tProducers = 3\n", 1), "\tCapacity  = 2\n", "\tCapacity  = 3\n", 1),
			"steps.go":   strings.Replace(split["steps.go"], "const MaxLines = 2\n", "const MaxLines = 3\n", 1),
		}},
		{name: "function values", files: map[string]string{"environment.go": values}, want: map[string]string{"environment.go": string(largerExplorer([]byte(values), logBufferLarger))}},
		{name: "grouped function values", files: map[string]string{"environment.go": grouped}, want: map[string]string{"environment.go": string(largerExplorer([]byte(grouped), logBufferLarger))}},
		{
			name:  "typed, and several to a line",
			files: map[string]string{"explore.go": strings.Replace(src, logBufferBounds, "const Producers, Capacity int = 2, 2\n\nconst MaxLines = 0x2\n", 1)},
			want:  map[string]string{"explore.go": strings.Replace(src, logBufferBounds, "const Producers, Capacity int = 3, 3\n\nconst MaxLines = 3\n", 1)},
		},
		{
			// main's line pattern took bounds in a var block too.
			name:  "bounds in a var block",
			files: map[string]string{"explore.go": strings.Replace(src, logBufferBounds, varBounds, 1)},
			want:  map[string]string{"explore.go": strings.Replace(src, logBufferBounds, strings.ReplaceAll(varBounds, "= 2", "= 3"), 1)},
		},
		{
			name:  "a typed variable beside constants",
			files: map[string]string{"explore.go": strings.Replace(src, "\tMaxLines  = 2\n)\n", ")\n\nvar MaxLines int = 2\n", 1)},
			want:  map[string]string{"explore.go": strings.Replace(larger, "\tMaxLines  = 3\n)\n", ")\n\nvar MaxLines int = 3\n", 1)},
		},
		{
			// The code's own constant, in a function outside the explorer,
			// leaves the explorer's alone, as it did when only explore.go was
			// read.
			name:  "a constant of the same name in a function outside the explorer",
			files: map[string]string{"explore.go": src, "shadow.go": "package logbuffer\n\nfunc limit() int {\n\tconst Capacity = 5\n\treturn Capacity\n}\n"},
			want:  map[string]string{"explore.go": larger},
		},
		{
			name:  "a generator the build ignores, with an Init and a bound of its own",
			files: map[string]string{"explore.go": src, "gen.go": "//go:build ignore\n\npackage main\n\nconst MaxLines = 2\n\nfunc Init() {}\n\nfunc main() {}\n"},
			want:  map[string]string{"explore.go": larger},
		},
		{
			name:  "a template the build ignores, which doesn't parse",
			files: map[string]string{"explore.go": src, "gen_tmpl.go": "//go:build ignore\n\npackage logbuffer\n\nconst MaxLines = {{.Lines}}\n"},
			want:  map[string]string{"explore.go": larger},
		},
		{
			name:  "a bound's twin in a file for another system",
			files: map[string]string{"explore.go": src, "limits_windows.go": "package logbuffer\n\nconst MaxLines = 2\n\nvar Init = func() State { return State{} }\n"},
			want:  map[string]string{"explore.go": larger},
		},
		{
			// With no file marked for Gobra, Gobra reads every file, the
			// explorer's too, and the check runs as it always has.
			name:  "a package that marks nothing for Gobra",
			files: map[string]string{"explore.go": src},
			edit: func(t *testing.T, dir string) {
				editFile(t, filepath.Join(dir, "logbuffer.go"), "// +gobra\n", "")
			},
			want: map[string]string{"explore.go": larger},
		},
		{
			name:  "a test file's constants aren't the package's",
			files: map[string]string{"explore.go": src, "explore_test.go": "package logbuffer\n\nconst MaxLines = 9\n"},
			want:  map[string]string{"explore.go": larger},
		},
		{
			// Reading a bound, or setting a field of the same name, doesn't
			// assign it.
			name:  "a bound the explorer reads, and a field of its name",
			files: map[string]string{"explore.go": src + readsMaxLines},
			want:  map[string]string{"explore.go": larger + readsMaxLines},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := logBufferPackage(t, tc.files)
			if tc.edit != nil {
				tc.edit(t, dir)
			}
			got, reason := goLarger(dir, logBufferLarger)
			if reason != "" {
				t.Fatalf("the gate can't make the explorer larger: %s", reason)
			}
			rewritten := map[string]string{}
			for name, b := range got {
				rewritten[name] = string(b)
			}
			if !reflect.DeepEqual(rewritten, tc.want) {
				t.Errorf("rewritten:\n%v\nwant:\n%v", rewritten, tc.want)
			}
		})
	}
}

// The gate's tests hand goLarger the log buffer's bounds one size larger as
// the gate makes them from its ratified bounds, so they ask what the gate
// asks of the log buffer's copies (#960).
func TestLogBufferLargerIsTheGates960(t *testing.T) {
	b, err := os.ReadFile("testdata/examples/03-log-buffer/_invariant/ratified.lock")
	if err != nil {
		t.Fatal(err)
	}
	var lock project.Lock
	if err := json.Unmarshal(b, &lock); err != nil {
		t.Fatal(err)
	}
	if _, sizes := largerBounds(lock.Bounds); !reflect.DeepEqual(sizes, logBufferLarger) {
		t.Errorf("one size larger, the gate makes the log buffer's bounds %v; the tests use %v", sizes, logBufferLarger)
	}
}

// The gate explores whatever file of the package declares Init and
// Successors, so the check one size larger finds the explorer the same way,
// and its bounds in the explorer's own files. Renamed, split across files,
// or declared as function values, the log buffer's explorer, made one size
// larger, reaches the very states explore.go reaches there, in as many
// levels, and more than at its bounds. The sandbox's agreement step runs
// here as the gate runs it, with the harness's directory in place of the
// container's, so it needs no Docker. TLC's side of the check doesn't depend
// on the explorer's files, and TestTheLogBufferHoldsAtEverySize shows
// explore.go's count agrees with it (#960).
func TestAnyGoExplorerReachesWhatExploreGoReachesOneSizeLarger960(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and explores the log buffer at its bounds, and one size larger in each layout")
	}
	for _, tool := range []string{"sh", "go"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("no %s on PATH", tool)
		}
	}
	mod, err := os.ReadFile("testdata/examples/03-log-buffer/go.mod")
	if err != nil {
		t.Fatal(err)
	}
	// explore runs the agreement step on the log buffer with files for its
	// explorer, made one size larger to sizes, when there are any, as
	// exploreLarger makes the sandbox's copy.
	explore := func(t *testing.T, files map[string]string, sizes map[string]int) Exploration {
		t.Helper()
		pkg := logBufferPackage(t, files)
		root := filepath.Dir(pkg)
		if err := os.WriteFile(filepath.Join(root, "go.mod"), mod, 0o644); err != nil {
			t.Fatal(err)
		}
		if sizes != nil {
			rewritten, reason := goLarger(pkg, sizes)
			if reason != "" {
				t.Fatalf("the gate can't make the explorer larger: %s", reason)
			}
			for name, b := range rewritten {
				if err := os.WriteFile(filepath.Join(pkg, name), b, 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
		agree := t.TempDir()
		if err := os.WriteFile(filepath.Join(agree, "zz_invariant_agreement_test.go"), []byte(explorerTest(pkg, "logbuffer")), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("sh", "-c", strings.ReplaceAll(agreementStep, "/agree/", agree+"/"))
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "PKG=logbuffer", "GOFLAGS=-mod=readonly", "GOWORK=off", "CGO_ENABLED=0")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("the agreement step didn't run: %v\n%s", err, out)
		}
		e, err := parseLarger(string(out))
		if err != nil || !e.OK {
			t.Fatalf("the harness explored nothing: %+v, %v\n%s", e, err, out)
		}
		return e
	}
	src := logBufferExplorer(t)
	split, _, values, grouped := logBufferVariants(t)
	at := explore(t, map[string]string{"explore.go": src}, nil)
	larger := explore(t, map[string]string{"explore.go": src}, logBufferLarger)
	if larger.States <= at.States {
		t.Fatalf("one size larger, explore.go reaches %d states, and %d at its bounds; want more", larger.States, at.States)
	}
	t.Logf("explore.go reaches %d states in %d levels at its bounds, and %d in %d one size larger", at.States, at.Depth, larger.States, larger.Depth)
	for _, tc := range []struct {
		name  string
		files map[string]string
	}{
		{"renamed", map[string]string{"environment.go": src}},
		{"split across files, each holding some of its bounds", split},
		{"function values", map[string]string{"environment.go": values}},
		{"grouped function values", map[string]string{"environment.go": grouped}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := explore(t, tc.files, logBufferLarger); got != larger {
				t.Errorf("one size larger, it reaches %d states in %d levels; explore.go reaches %d in %d", got.States, got.Depth, larger.States, larger.Depth)
			}
		})
	}
}

// The log buffer example's own explorer, which tries every step through Try,
// renamed in a copy: the gate finds it, and makes it one size larger just as
// it makes explore.go (#960).
func TestGoLargerFindsTheExampleRenamed960(t *testing.T) {
	p, err := project.Load("../../examples/03-log-buffer")
	if err != nil {
		t.Fatal(err)
	}
	_, sizes := largerBounds(p.Lock.Bounds)
	entries, err := os.ReadDir(p.CodeDir())
	if err != nil {
		t.Fatal(err)
	}
	pkg := t.TempDir()
	var src []byte
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(p.CodeDir(), e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		name := e.Name()
		if name == "explore.go" {
			name, src = "environment.go", b
		}
		if err := os.WriteFile(filepath.Join(pkg, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if src == nil {
		t.Fatal("the example has no explore.go to rename")
	}
	if got, err := FindGoExplorer(pkg); err != nil || !reflect.DeepEqual(got, GoExplorer{Files: []string{"environment.go"}, Init: true, Try: true}) {
		t.Fatalf("FindGoExplorer = %+v, %v; want Init and Try in environment.go", got, err)
	}
	got, reason := goLarger(pkg, sizes)
	if reason != "" {
		t.Fatalf("the gate can't make the explorer larger: %s", reason)
	}
	want := largerExplorer(src, sizes)
	if len(got) != 1 || string(got["environment.go"]) != string(want) || string(want) == string(src) {
		t.Errorf("rewritten %d files, environment.go:\n%s\nwant:\n%s", len(got), got["environment.go"], want)
	}
}

// The gate decides on the package on disk, and the sandbox builds git's
// selection of it. A file git ignores can hold what the package needed, and
// then the copy refuses with a reason of its own, which the gate takes as a
// check not claimed rather than a failure to finish (#960).
func TestTheSandboxsCopyRefusesWhatGitLeavesOut960(t *testing.T) {
	src := logBufferExplorer(t)
	dir := logBufferPackage(t, map[string]string{
		"explore.go":  strings.ReplaceAll(src, "MaxLines", "LinesEach"),
		"zz_local.go": "package logbuffer\n\nconst MaxLines = 2\n\nvar Try = func(s State, tried func(string, []any, State)) {}\n",
	})
	root := filepath.Dir(dir)
	for name, text := range map[string]string{"go.mod": "module example.com/logbuffer\n\ngo 1.27\n", ".gitignore": "logbuffer/zz_local.go\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	if _, reason := goLarger(dir, logBufferLarger); reason != "" {
		t.Fatalf("on disk, the explorer can't be made larger: %s", reason)
	}
	_, err := Go{GoImage: "never-pulled"}.exploreLarger(context.Background(), root, dir, logBufferLarger)
	var refused *largerRefused
	const want = "in the sandbox's copy, the explorer can't be made one size larger: the explorer's files declare no constant or variable named MaxLines"
	if !errors.As(err, &refused) || refused.reason != want {
		t.Fatalf("exploreLarger = %v; want the refusal %q", err, want)
	}
}

// The sandbox explores its copy of the package with every file goLarger
// rewrote in place of the package's own, and the rest as they are, however
// the explorer's files are laid out: both files of a split explorer are one
// size larger there. A docker first on PATH stands in for the sandbox. It
// keeps the package it's handed and reports a count, so this needs no
// Docker (#960).
func TestTheSandboxsCopyHoldsTheExplorerMadeLarger960(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake docker is a shell script")
	}
	bin := t.TempDir()
	const docker = `#!/bin/sh
[ "$1" = run ] || exit 0
prev=
for a in "$@"; do
	case $prev in
	-v) case $a in *:/src) src=${a%:/src} ;; esac ;;
	-e) case $a in PKG=*) pkg=${a#PKG=} ;; esac ;;
	esac
	prev=$a
done
cp -R "$src/$pkg/." "$INVARIANT_960_KEPT" || exit 1
echo "invariant-agreement states=1 depth=0"
echo "@@invariant agree=0"
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(docker), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	src := logBufferExplorer(t)
	split, _, values, grouped := logBufferVariants(t)
	for _, tc := range []struct {
		name  string
		files map[string]string
		grown int // the files goLarger rewrites
	}{
		{"explore.go", map[string]string{"explore.go": src}, 1},
		{"renamed", map[string]string{"environment.go": src}, 1},
		{"split across files, each holding some of its bounds", split, 2},
		{"function values", map[string]string{"environment.go": values}, 1},
		{"grouped function values", map[string]string{"environment.go": grouped}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pkg := logBufferPackage(t, tc.files)
			root := filepath.Dir(pkg)
			if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/logbuffer\n\ngo 1.27\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			rewritten, reason := goLarger(pkg, logBufferLarger)
			if reason != "" || len(rewritten) != tc.grown {
				t.Fatalf("goLarger rewrites %d files, %q; want %d", len(rewritten), reason, tc.grown)
			}
			read := func(dir string) map[string]string {
				t.Helper()
				entries, err := os.ReadDir(dir)
				if err != nil {
					t.Fatal(err)
				}
				files := map[string]string{}
				for _, e := range entries {
					b, err := os.ReadFile(filepath.Join(dir, e.Name()))
					if err != nil {
						t.Fatal(err)
					}
					files[e.Name()] = string(b)
				}
				return files
			}
			want := read(pkg)
			for name, b := range rewritten {
				want[name] = string(b)
			}
			kept := t.TempDir()
			t.Setenv("INVARIANT_960_KEPT", kept)
			e, err := Go{GoImage: "fixture-go"}.exploreLarger(context.Background(), root, pkg, logBufferLarger)
			if err != nil || !e.OK || e.States != 1 {
				t.Fatalf("exploreLarger = %+v, %v; want the count the sandbox reported", e, err)
			}
			got := read(kept)
			for name, text := range want {
				if got[name] != text {
					t.Errorf("in the sandbox's copy, %s isn't the package's one size larger:\n%s", name, got[name])
				}
			}
			if len(got) != len(want) {
				t.Errorf("the sandbox's copy holds %d files; want the package's %d", len(got), len(want))
			}
		})
	}
}

// When the gate can't make a Go explorer one size larger, it says why, on
// one line a receipt can carry, naming files as the package names them and
// never where the package is (#960). A bound is the explorer's own, so a
// constant of the same name elsewhere in the package, or in a file the build
// leaves out, isn't it: rewriting one the explorer never reads would fail
// correct code. A bound in an explorer's file marked for Gobra is code Gobra
// proved as it's written, so the gate never rewrites it to check a larger
// size (D-0068).
func TestGoLargerSaysWhyItCant960(t *testing.T) {
	src := logBufferExplorer(t)
	const cant = "the explorer can't be made one size larger: "
	withoutMaxLines := strings.Replace(src, "\tMaxLines  = 2\n", "", 1)
	_, apart, _, _ := logBufferVariants(t)
	none := func(name string) string { return "the explorer's files declare no constant or variable named " + name }
	assigns := func(name string) string {
		return "the explorer's code assigns " + name + ", so its declaration isn't its only value"
	}
	varBounds := strings.ReplaceAll(logBufferBounds, "const (", "var (")
	for _, tc := range []struct {
		name  string
		files map[string]string
		edit  func(t *testing.T, dir string)
		sizes map[string]int
		want  string
	}{
		{
			name:  "a bound with no constant",
			files: map[string]string{"explore.go": strings.ReplaceAll(src, "MaxLines", "MaxWrites")},
			want:  cant + none("MaxLines"),
		},
		{
			name:  "two bounds with none",
			files: map[string]string{"explore.go": strings.ReplaceAll(strings.ReplaceAll(src, "MaxLines", "MaxWrites"), "Producers", "Writers")},
			want:  cant + none("MaxLines") + "; " + none("Producers"),
		},
		{
			name:  "bounds apart from the explorer",
			files: apart,
			want:  cant + none("Capacity") + "; " + none("MaxLines") + "; " + none("Producers"),
		},
		{
			// The review's first case: the code's production constant takes
			// the model's name, so the explorer names its size another way.
			name: "a production constant outside the explorer",
			files: map[string]string{
				"explore.go": strings.ReplaceAll(src, "Capacity", "BufferSize"),
				"config.go":  "package logbuffer\n\n// Capacity is the production buffer's size.\nconst Capacity = 1024\n",
			},
			want: cant + none("Capacity"),
		},
		{
			// The review's second: the only MaxLines is in a generator the
			// build ignores.
			name: "a bound only in a generator the build ignores",
			files: map[string]string{
				"explore.go": strings.ReplaceAll(src, "MaxLines", "LinesEach"),
				"gen.go":     "//go:build ignore\n\npackage main\n\n// MaxLines is what the generator writes.\nconst MaxLines = 2\n\nfunc main() {}\n",
			},
			want: cant + none("MaxLines"),
		},
		{
			name: "a bound only in an ignored generator that declares an Init",
			files: map[string]string{
				"explore.go": strings.ReplaceAll(src, "MaxLines", "LinesEach"),
				"gen.go":     "//go:build ignore\n\npackage main\n\nconst MaxLines = 2\n\nfunc Init() {}\n\nfunc main() {}\n",
			},
			want: cant + none("MaxLines"),
		},
		{
			name:  "a bound declared twice in the explorer",
			files: map[string]string{"explore.go": src + "\nfunc limit() int {\n\tconst Capacity = 5\n\treturn Capacity\n}\n"},
			want:  cant + "the explorer's files declare Capacity 2 times",
		},
		{
			name:  "a bound the explorer declares again as a local variable",
			files: map[string]string{"explore.go": src + "\nfunc limit() int {\n\tvar Capacity = 5\n\treturn Capacity\n}\n"},
			want:  cant + "the explorer's files declare Capacity 2 times",
		},
		{
			name:  "a bound the explorer declares only inside a function",
			files: map[string]string{"explore.go": withoutMaxLines + "\nfunc lines() int {\n\tconst MaxLines = 2\n\treturn MaxLines\n}\n"},
			want:  cant + "the explorer's files declare MaxLines only inside a function",
		},
		{
			name:  "a bound that isn't a number written out",
			files: map[string]string{"explore.go": strings.Replace(src, "\tCapacity  = 2\n", "\tCapacity  = 1 + 1\n", 1)},
			want:  cant + "Capacity's value isn't a number written out",
		},
		{
			name:  "a bound that repeats the one before it",
			files: map[string]string{"explore.go": strings.Replace(src, "\tCapacity  = 2\n", "\tCapacity\n", 1)},
			want:  cant + "Capacity's value isn't a number written out",
		},
		{
			// Rewriting the declaration wouldn't change the size the
			// explorer runs at, so the check would fail correct code.
			name:  "a variable bound the explorer sets again in init",
			files: map[string]string{"explore.go": strings.Replace(src, logBufferBounds, varBounds, 1) + "\nfunc init() { Capacity = 2 }\n"},
			want:  cant + assigns("Capacity"),
		},
		{
			name:  "a variable bound the explorer increments",
			files: map[string]string{"explore.go": strings.Replace(src, logBufferBounds, varBounds, 1) + "\nfunc grow() { MaxLines++ }\n"},
			want:  cant + assigns("MaxLines"),
		},
		{
			name:  "a bound the explorer shadows with :=",
			files: map[string]string{"explore.go": src + "\nfunc lines() int {\n\tMaxLines := 5\n\treturn MaxLines\n}\n"},
			want:  cant + assigns("MaxLines"),
		},
		{
			name:  "a bound the explorer ranges over by name",
			files: map[string]string{"explore.go": src + "\nfunc each() {\n\tfor Producers := range []int{1, 2} {\n\t\t_ = Producers\n\t}\n}\n"},
			want:  cant + assigns("Producers"),
		},
		{
			name: "a bound in an explorer's file Gobra verifies",
			files: map[string]string{
				"initial.go": "// +gobra\n\npackage logbuffer\n\nconst MaxLines = 2\n\n" + logBufferInit + "\n",
				"steps.go":   strings.Replace(withoutMaxLines, logBufferInit, "", 1),
			},
			want: cant + "MaxLines is declared in initial.go, a file Gobra verifies, which the gate never rewrites (D-0068)",
		},
		{
			name:  "a bound in the code Gobra verifies, outside the explorer",
			files: map[string]string{"explore.go": withoutMaxLines},
			edit: func(t *testing.T, dir string) {
				appendFile(t, filepath.Join(dir, "logbuffer.go"), "\nconst MaxLines = 2\n")
			},
			want: cant + none("MaxLines"),
		},
		{
			name:  "no explorer",
			files: map[string]string{"explore.go": strings.Replace(strings.Replace(src, logBufferInit, "", 1), logBufferSuccessors, "func successors(s State) []State {", 1)},
			want:  cant + "the code package declares no explorer, Init with Try or Successors",
		},
		{
			name:  "Init and nothing to take a step",
			files: map[string]string{"explore.go": strings.Replace(src, logBufferSuccessors, "func successors(s State) []State {", 1)},
			want:  cant + "the code package declares no explorer, Init with Try or Successors",
		},
		{
			name:  "a file that doesn't parse",
			files: map[string]string{"explore.go": src, "broken.go": "package logbuffer\n\nfunc {\n"},
			want:  cant + "broken.go doesn't parse",
		},
		{
			name:  "a file whose build constraint doesn't parse",
			files: map[string]string{"explore.go": src, "broken.go": "//go:build linux &&\n\npackage logbuffer\n"},
			want:  cant + "broken.go doesn't parse",
		},
		{
			name:  "a file that isn't a regular file",
			files: map[string]string{"explore.go": src},
			edit: func(t *testing.T, dir string) {
				if err := os.Symlink(filepath.Join(dir, "explore.go"), filepath.Join(dir, "linked.go")); err != nil {
					t.Fatal(err)
				}
			},
			want: cant + "linked.go isn't a regular file",
		},
		{
			name: "a package that can't be read",
			edit: func(t *testing.T, dir string) {
				if err := os.RemoveAll(dir); err != nil {
					t.Fatal(err)
				}
			},
			want: cant + "the code package can't be read",
		},
		{
			name:  "no bound with a next size",
			files: map[string]string{"explore.go": src},
			sizes: map[string]int{},
			want:  "no bound has a next size: one size larger needs a number, or a set of numbered model values such as {p1, p2}",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := logBufferPackage(t, tc.files)
			if tc.edit != nil {
				tc.edit(t, dir)
			}
			sizes := logBufferLarger
			if tc.sizes != nil {
				sizes = tc.sizes
			}
			got, reason := goLarger(dir, sizes)
			if got != nil || reason != tc.want {
				t.Fatalf("goLarger = %d files, %q; want none, %q", len(got), reason, tc.want)
			}
			if strings.Contains(reason, filepath.Dir(dir)) || strings.Contains(reason, "\n") {
				t.Errorf("the reason must be one line without the package's path: %q", reason)
			}
		})
	}
}

func editFile(t *testing.T, name, from, to string) {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(b), from) != 1 {
		t.Fatalf("%q isn't in %s once", from, name)
	}
	if err := os.WriteFile(name, []byte(strings.Replace(string(b), from, to, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func appendFile(t *testing.T, name, text string) {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, append(b, text...), 0o644); err != nil {
		t.Fatal(err)
	}
}
