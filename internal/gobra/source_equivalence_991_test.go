package gobra

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSourceEquivalence991(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		line         int
	}{
		{"hidden function", "/* note @*/\nfunc F() {}\n/* done */", 2},
		{"hidden assignment", "func F() int {\nx := 1 /* first @*/\nx = 2\n/* done */\nreturn x\n}", 3},
		{"added expression", "func F() int {\nx := 1 // @ + 1\nreturn x\n}", 2},
		{"literal", "func F() string { return \"left //@ right\" }", 1},
		{"raw literal", "func F() string { return `left /*@ right @*/` }", 1},
		{"joined identifier", "func F() int { x, xy := 1, 2; _ = xy; return x/*@y@*/ }", 1},
		{"joined operator", "func F() int { x := 1; return x/*@+@*/+x }", 1},
		{"switch ending", "func F() {\nswitch f() // @\n{ default: }\n}", 2},
		{"added switch ending", "func F() {\nswitch f() /*@;@*/ { default: }\n}", 2},
		{"statement ending", "func F() {\nx := 1 // @\nx++\n}", 2},
		{"block ending", "func F() {\nx := 1 /*@ @\n*/ x++\n}", 2},
		{"proof followed by assignment", "func F() {\nx := 1\n// @ assert true; x = 2\n_ = x\n}", 3},
		{"ghost modifier on real function", "// @ ghost\n// @ ensures true\nfunc F() {}", 1},
		{"added pure implementation", "// @ decreases\n// @ pure func replacement() int { return 2 }\nfunc F() int { return replacement() }", 1},
		{"escaping argument", "func F() { f(1 /*@, 2) + f(3 @*/) }", 1},
		{"ordinary comments", "// prose //@ words\nfunc F() { /* note */ }", 0},
		{"block contracts", "/*@ requires true\nensures true @*/\nfunc F() {}", 0},
		{"multiline clauses", "// @ requires\n// @ true\n/*@ ensures\ntrue @*/\nfunc F() {\n// @ assert\n// @ true\n}", 0},
		{"inline proof", "func F() { /*@ assert true @*/ }", 0},
		{"ghost declaration", "func F() { /*@ ghost var q int @*/ }", 0},
		{"ghost function", "// @ ghost\n// @ requires true\n// @ decreases\n// @ pure func lemma() bool {\n// @ return true\n// @ }\nfunc F() {}", 0},
		{"inline lists", "func F(x int /*@, ghost q perm @*/) (r int /*@, ghost g int @*/) { return x }\nfunc G() { _ = F(1 /*@, 1/4 @*/) }", 0},
		{"ghost return and assignment", "func F(x int /*@, ghost q int @*/) (r int /*@, ghost g int @*/) { return x /*@, q @*/ }\nfunc G() { var n int; /*@ ghost var g int; @*/ n /*@, g @*/ = F(1 /*@, 2 @*/); _ = n }", 0},
		{"wrong return slot", "func F(x int) (r int /*@, ghost g int @*/) { return /*@ 2, @*/ x }", 1},
		{"empty lists", "func F(/*@ ghost q perm @*/) {}\nfunc G() { F(/*@ 1/4 @*/) }", 0},
		{"prefix ghosts", "func F(/*@ ghost q int, @*/ x int) {}\nfunc G() { F(/*@ 2, @*/ 1) }", 0},
		{"middle ghosts", "func F(x int /*@, ghost q int @*/, y int) {}\nfunc G() { F(1 /*@, 2 @*/, 3) }", 0},
		{"after comma", "func F(x int, /*@ ghost q int, @*/ y int) {}\nfunc G() { F(1, /*@ 2, @*/ 3) }", 0},
		{"wrong ghost slot", "func F(x int /*@, ghost q int @*/) {}\nfunc G() { F(/*@ 2, @*/ 1) }", 2},
		{"ordinary argument", "func F(x ...int) {}\nfunc G() { F(1 /*@, 2 @*/) }", 2},
		{"ordinary parameter", "func F(x int /*@, ghost q int, y int @*/) {}", 1},
		{"shadowed call", "func F(x int /*@, ghost q int @*/) {}\nfunc G() { F := func(x ...int) {}; F(1 /*@, 2 @*/) }", 2},
		{"method ghost", "type S struct {}\nfunc (s S) F(x int /*@, ghost q int @*/) {}\nfunc G(s S) { s.F(1 /*@, 2 @*/) }", 0},
		{"shadowed method", "type S struct {}\nfunc (s S) F(x int /*@, ghost q int @*/) {}\ntype T struct { F func(...int) }\nfunc G(t T) { t.F(1 /*@, 2 @*/) }", 4},
		{"raw CRLF", "var s = `a\nb`\nfunc F() {}", 0},
	} {
		for _, crlf := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/CRLF=%v", tc.name, crlf), func(t *testing.T) {
				src := "package p\n//line fictional.go:900\n" + tc.source + "\n"
				if crlf {
					src = strings.ReplaceAll(src, "\n", "\r\n")
				}
				got := equivalenceRefusals("core.go", []byte(src))
				if tc.line == 0 {
					if len(got) != 0 {
						t.Fatal(got)
					}
				} else if len(got) != 1 || !strings.HasPrefix(got[0], fmt.Sprintf("core.go:%d:", tc.line+2)) {
					t.Fatalf("want physical line %d, got %q", tc.line+2, got)
				}
				if again := equivalenceRefusals("core.go", []byte(src)); !reflect.DeepEqual(got, again) {
					t.Fatalf("nondeterministic refusal: %q, %q", got, again)
				}
			})
		}
	}
}

func TestRepositorySourceEquivalence991(t *testing.T) {
	count := 0
	packages := make(map[string]map[string]ghostCalls)
	for _, root := range []string{"../../factory", "../../examples"} {
		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil || !HasHeader(string(src)) {
				return err
			}
			count++
			t.Run(path, func(t *testing.T) {
				dir := filepath.Dir(path)
				calls, ok := packages[dir]
				if !ok {
					files, _, err := sources(dir)
					if err != nil {
						t.Fatal(err)
					}
					contents := make(map[string][]byte)
					for _, name := range files {
						b, err := os.ReadFile(filepath.Join(dir, name))
						if err != nil {
							t.Fatal(err)
						}
						contents[name] = b
					}
					calls = packageGhostCalls(contents)
					packages[dir] = calls
				}
				if got := sourceEquivalence(filepath.Base(path), src, calls[filepath.Base(path)]); len(got) != 0 {
					t.Fatal(got)
				}
				mutated := append(bytes.Clone(src), []byte("\nfunc Probe991() int { return 1 /*@ + 1 @*/ }\n")...)
				if got := sourceEquivalence(filepath.Base(path), mutated, calls[filepath.Base(path)]); len(got) == 0 {
					t.Fatal("accepted added executable expression")
				}
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if count < 12 {
		t.Fatalf("found only %d Go cores", count)
	}
}
