package verify_test

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/gobra"
	"github.com/gitdek/invariant/internal/receipt"
	"github.com/gitdek/invariant/internal/verify"
)

// The stand-in supplies only a successful prover response. Source selection
// and all preflight checks are the real gate's, and every Docker call is logged.
func docker991(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	log := filepath.Join(t.TempDir(), "docker.log")
	write991(t, filepath.Join(bin, "docker"), `#!/bin/sh
printf '%s\n' "$@" >> "$GOBRA991_LOG"
[ "$1" = run ] || exit 91
case " $* " in
  *" --eraseGhost "*|*" --noVerify "*|*" --parseOnly "*) exit 92 ;;
esac
printf 'Gobra found 0 errors.\n'
`)
	if err := os.Chmod(filepath.Join(bin, "docker"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOBRA991_LOG", log)
	t.Setenv("INVARIANT_CONTAINER_CPUS", "1")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

func write991(t *testing.T, path, src string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read991(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func reset991(t *testing.T, log string) {
	t.Helper()
	if err := os.Remove(log); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func sources991(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() {
			t.Fatalf("unexpected directory in copied source: %s", entry.Name())
		}
		files[entry.Name()] = read991(t, filepath.Join(dir, entry.Name()))
	}
	return files
}

func copyGo991(t *testing.T, from string) string {
	t.Helper()
	dir := t.TempDir()
	entries, err := os.ReadDir(from)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			write991(t, filepath.Join(dir, name), read991(t, filepath.Join(from, name)))
		}
	}
	return dir
}

func example991(t *testing.T) (dir, file, src string) {
	t.Helper()
	dir = copyGo991(t, "testdata/examples/02-twophase-commit/twophase")
	file = "twophase.go"
	return dir, file, read991(t, filepath.Join(dir, file))
}

func line991(t *testing.T, src, needle string) int {
	t.Helper()
	i := strings.LastIndex(src, needle)
	if i < 0 {
		t.Fatalf("fixture has no %q", needle)
	}
	return 1 + strings.Count(src[:i], "\n")
}

// A diagnostic can point to the comment causing a mismatch or the first
// executable token it changes. Both must be physical locations in this file.
func refused991(t *testing.T, dir, file, log string, lines ...int) {
	t.Helper()
	before := sources991(t, dir)
	code, err := (verify.Go{GobraImage: "source991-gobra"}).Verify(t.Context(), dir)
	if err != nil {
		t.Fatalf("want a failed Code result before the prover, got gate error: %v", err)
	}
	if code == nil || code.Passed {
		t.Fatalf("different source supported a successful proof: %+v", code)
	}
	if len(code.Functions) != 0 || len(code.Contracts) != 0 || code.Overflow || len(code.Members) != 0 ||
		!slices.Contains(code.Unverified, "Probe991") {
		t.Errorf("refused package retained proof evidence or lost its unverified function: %+v", code)
	}
	found := ""
	for _, diagnostic := range code.Errors {
		for _, line := range lines {
			where := fmt.Sprintf("%s:%d:", file, line)
			if strings.Contains(diagnostic, where) && strings.Contains(diagnostic, "before Gobra runs") {
				found = where
			}
		}
	}
	if found == "" {
		t.Errorf("no pre-prover diagnostic at %s physical lines %v: %q", file, lines, code.Errors)
	}
	if b, err := os.ReadFile(log); !os.IsNotExist(err) {
		t.Errorf("refused source reached Docker: %q, %v", b, err)
	}
	r := verify.Report{Project: "source991", Assurance: "proved", Code: code,
		Build: verify.Build{Passed: true}, Agreement: &verify.Agreement{Passed: true}}
	if r.CodeAssurance() != "tested against the model" || !slices.Contains(verify.Failed(&r), "code") {
		t.Errorf("refusal supported proof or lost the failed Code check: %s, %v", r.CodeAssurance(), verify.Failed(&r))
	}
	md := receipt.Markdown(&r)
	if found != "" && (!strings.Contains(md, found) || !strings.Contains(verify.Feedback(&r), found)) {
		t.Error("receipt or feedback lost the physical refusal location")
	}
	if strings.Contains(md, "proved:") || strings.Contains(md, "**proved") {
		t.Errorf("receipt claims refused proof:\n%s", md)
	}
	again, err := (verify.Go{GobraImage: "source991-gobra"}).Verify(t.Context(), dir)
	if err != nil || !reflect.DeepEqual(code, again) {
		t.Errorf("nondeterministic refusal: first %+v; again %+v, %v", code, again, err)
	}
	if !reflect.DeepEqual(before, sources991(t, dir)) {
		t.Error("preflight wrote into its input directory")
	}
}

func clean991(t *testing.T, dir, log string) {
	t.Helper()
	reset991(t, log)
	before := sources991(t, dir)
	old, err := gobra.ParseRun(dir, "Gobra found 0 errors.\n", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := &verify.Code{Verifier: "Gobra", Passed: old.Passed, Functions: old.Functions,
		Contracts: old.Contracts, Unverified: old.Unverified, Overflow: true, Errors: old.Errors, Members: old.Members}
	got, err := (verify.Go{GobraImage: "source991-gobra"}).Verify(t.Context(), dir)
	if err != nil || got == nil || !got.Passed || !reflect.DeepEqual(got, want) {
		t.Fatalf("clean source changed its Code result:\n got %+v, %v\nwant %+v", got, err, want)
	}
	args := strings.Split(strings.TrimSpace(read991(t, log)), "\n")
	value := func(flag string) string {
		for i, a := range args {
			if a == flag && i+1 < len(args) {
				return args[i+1]
			}
		}
		return ""
	}
	if len(args) == 0 || args[0] != "run" || !slices.Contains(args, "--overflow") ||
		value("--network") != "none" || value("--platform") != "linux/amd64" ||
		value("--packageTimeout") != "1170s" || !slices.Contains(args, dir+":/work:ro") {
		t.Fatalf("clean source no longer reaches the existing prover invocation: %q", args)
	}
	if !reflect.DeepEqual(before, sources991(t, dir)) {
		t.Error("verification wrote into its input directory")
	}
}

func Test991GobraRefusesCommentReinterpretation(t *testing.T) {
	log := docker991(t)
	for _, tc := range []struct{ name, addition, cause, affected string }{
		{"hidden function", "/* note @*/\n// @ ensures res == 2\nfunc Probe991() (res int) { return 1 }\n/* done */\n", "/* note @*/", "func Probe991"},
		{"hidden assignment", "// @ ensures res == 1\nfunc Probe991() (res int) {\nres = 1 /* first @*/\nres = 2\n/* done */\nreturn\n}\n", "/* first @*/", "res = 2"},
		{"added expression", "// @ ensures res == 2\nfunc Probe991() (res int) {\nres = 1 // @ + 1\nreturn\n}\n", "res = 1 // @", "res = 1 // @"},
		{"lone carriage return", "// @ ensures res == 2\nfunc Probe991() (res int) {\nres = 1 // comment\rres = 2\nreturn\n}\n", "res = 1 // comment", "res = 1 // comment"},
	} {
		for _, crlf := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/CRLF=%v", tc.name, crlf), func(t *testing.T) {
				reset991(t, log)
				dir, file, src := example991(t)
				src += "\n//line imaginary991.go:900\n" + tc.addition
				if crlf {
					src = strings.ReplaceAll(src, "\n", "\r\n")
				}
				if _, err := parser.ParseFile(token.NewFileSet(), file, src, 0); err != nil {
					t.Fatalf("attack must remain Go source: %v", err)
				}
				write991(t, filepath.Join(dir, file), src)
				refused991(t, dir, file, log, line991(t, src, tc.cause), line991(t, src, tc.affected))
			})
		}
	}
}

func Test991GobraRefusesChangedExecutableTokens(t *testing.T) {
	log := docker991(t)
	for _, addition := range []string{
		"func Probe991() string { return \"left //@ right\" }\n",
		"func Probe991() string { return `left /*@ right @*/ end` }\n",
		"func Probe991() int { one, two := 1, 2; return one/*@+@*/+two }\n",
		"func Probe991() int { one, onex := 1, 2; _ = onex; return one/*@x@*/ }\n",
		"func Probe991() int { res := 1 /*@ + 1 @*/; return res }\n",
	} {
		for _, marked := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/marked=%v", addition, marked), func(t *testing.T) {
				reset991(t, log)
				dir := t.TempDir()
				src := "package p\n" + addition
				if marked {
					src = gobra.Header + "\n" + src
				}
				write991(t, filepath.Join(dir, "core.go"), src)
				refused991(t, dir, "core.go", log, line991(t, src, "func Probe991"))
			})
		}
	}
}

func Test991GobraPreservesStatementBoundaries(t *testing.T) {
	log := docker991(t)
	for _, tc := range []struct{ body, cause string }{
		{"switch choose991() // @\n{\ncase false: return 2\ndefault: return 1\n}\n", "switch choose991()"},
		{"res = 1 // @\nres++\nreturn\n", "res = 1"},
	} {
		t.Run(tc.cause, func(t *testing.T) {
			reset991(t, log)
			dir, file, src := example991(t)
			src += "\n// @ decreases\n// @ pure\nfunc choose991() bool { return false }\n" +
				"// @ ensures res == 2\nfunc Probe991() (res int) {\n" + tc.body + "}\n"
			write991(t, filepath.Join(dir, file), src)
			line := line991(t, src, tc.cause)
			refused991(t, dir, file, log, line, line+1)
		})
	}
}

func Test991GobraRefusesBuildExcludedProofFiles(t *testing.T) {
	log := docker991(t)
	otherArch := "amd64"
	if runtime.GOARCH == otherArch {
		otherArch = "arm64"
	}
	for _, tc := range []struct{ name, prefix string }{
		{"twophase.go", "//go:build ignore\n\n"},
		{"twophase.go", "// +build ignore\n\n"},
		{"twophase.go", "//go:build cgo\n\n"},
		{"twophase.go", "//go:build source991_custom\n\n"},
		{"twophase_windows.go", ""},
		{"twophase_" + otherArch + ".go", ""},
		{"_twophase.go", ""},
		{".twophase.go", ""},
	} {
		t.Run(tc.name+tc.prefix, func(t *testing.T) {
			reset991(t, log)
			dir, file, src := example991(t)
			if err := os.Remove(filepath.Join(dir, file)); err != nil {
				t.Fatal(err)
			}
			// The build runs this plain implementation; the header selects
			// the excluded one with the same declarations and another body.
			plain := strings.ReplaceAll(src, gobra.Header, "// ordinary Go") + "\nfunc Probe991() int { return 1 }\n"
			write991(t, filepath.Join(dir, "runtime.go"), plain)
			selected := tc.prefix + src + "\n// @ ensures res == 2\nfunc Probe991() (res int) { return 2 }\n"
			write991(t, filepath.Join(dir, tc.name), selected)
			refused991(t, dir, tc.name, log, 1, line991(t, selected, gobra.Header), line991(t, selected, "package twophase"))
		})
	}
	for _, prefix := range []string{
		"//go:build linux\n\n", "//go:build !cgo\n\n", "// +build linux\n\n",
		"//go:build linux && " + runtime.GOARCH + "\n\n",
	} {
		t.Run("included "+prefix, func(t *testing.T) {
			dir := t.TempDir()
			write991(t, filepath.Join(dir, "core_linux_"+runtime.GOARCH+".go"), prefix+gobra.Header+"\npackage p\nfunc Probe991() {}\n")
			clean991(t, dir, log)
		})
	}
}

func Test991GobraKeepsRepositoryCoresAndInlineGhosts(t *testing.T) {
	log := docker991(t)
	packages := map[string][]string{}
	for _, root := range []string{"../../factory", "../../examples"} {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !entry.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") && gobra.HasHeader(read991(t, path)) {
				dir := filepath.Dir(path)
				packages[dir] = append(packages[dir], filepath.Base(path))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(packages) < 12 || len(packages["../../factory/journal-merges/merges"]) == 0 {
		t.Fatalf("did not find the repository's Go cores: %v", packages)
	}
	var dirs []string
	for dir := range packages {
		dirs = append(dirs, dir)
	}
	slices.Sort(dirs)
	for _, from := range dirs {
		t.Run(from, func(t *testing.T) {
			dir := copyGo991(t, from)
			clean991(t, dir, log)
			for _, file := range packages[from] {
				t.Run("refuse mutation of "+file, func(t *testing.T) {
					reset991(t, log)
					copy := copyGo991(t, from)
					src := read991(t, filepath.Join(copy, file)) + "\n// @ ensures res == 2\nfunc Probe991() (res int) {\nres = 1 // @ + 1\nreturn\n}\n"
					write991(t, filepath.Join(copy, file), src)
					refused991(t, copy, file, log, line991(t, src, "res = 1 // @ + 1"))
				})
			}
		})
	}
	// These are the inline parameter and argument forms used by journal-merges.
	t.Run("inline ghost syntax", func(t *testing.T) {
		dir := t.TempDir()
		src := gobra.Header + "\npackage p\n" + `
// @ requires q > none
// @ ensures res == x
func identity991(x int /*@, ghost q perm @*/) (res int) {
    return x
}
// @ ensures res == 1
func Probe991() (res int) {
    res = identity991(1 /*@, 1/4 @*/)
    return
}
`
		write991(t, filepath.Join(dir, "core.go"), src)
		write991(t, filepath.Join(dir, "environment.go"), "package p\nfunc Environment991() string { return \"//@ ordinary runtime text\" }\n")
		write991(t, filepath.Join(dir, "ignored_test.go"), gobra.Header+"\npackage p\nfunc TestHelper991() string { return \"/*@ test text @*/\" }\n")
		clean991(t, dir, log)
	})
}
