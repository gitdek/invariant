package gobra

import (
	"fmt"
	"strings"
	"testing"
)

func TestGhostVariableAssignments991(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		refused      bool
	}{
		{"block", "func F() { /*@ ghost var q int; q = 1; assert q == 1; @*/ }", false},
		{"line", "func F() {\n// @ ghost var q int\n// @ q = 1\n// @ assert q == 1\n}", false},
		{"separate annotations", "func F() { /*@ ghost var q int; @*/ n := 1; /*@ q = n; assert q == 1; @*/ _ = n }", false},
		{"multiple variables", "func F() { /*@ ghost var q, r int; q, r = 1, 2; q += r; r++; assert q == r; @*/ }", false},
		{"short declaration", "func F() { /*@ ghost q := 0; q = 1; assert q == 1; @*/ }", false},
		{"grouped declaration", "func F() { /*@ ghost var (q int; r int); q, r = 1, 2; assert q < r; @*/ }", false},
		{"nested block", "func F() { /*@ ghost var q int; @*/ { /*@ q = 1; assert q == 1; @*/ } }", false},
		{"ghost parameter", "func F(/*@ ghost q int @*/) { /*@ q = 1; assert q == 1; @*/ }", false},
		{"ghost result", "func F() (/*@ ghost q int @*/) { /*@ q = 1; assert q == 1; @*/ }", false},
		{"executable variable", "func F() { q := 0; /*@ q = 1; @*/ _ = q }", true},
		{"mixed assignment", "func F() { n := 0; /*@ ghost var q int; q, n = 1, 2; @*/ _ = n }", true},
		{"executable shadow", "func F() { /*@ ghost var q int; @*/ { q := 0; /*@ q = 1; @*/ _ = q } }", true},
		{"executable parameter", "func F(q int) { /*@ q = 1; @*/ }", true},
		{"executable outer variable", "var q int\nfunc F() { /*@ ghost var q int; q = 1; @*/ }", true},
		{"other function", "func F() { /*@ ghost var q int; @*/ }\nfunc G() { q := 0; /*@ q = 1; @*/ _ = q }", true},
		{"out of scope", "func F() { { /*@ ghost var q int; @*/ }; /*@ q = 1; @*/ }", true},
		{"before declaration", "func F() { /*@ q = 1; ghost var q int; @*/ }", true},
		{"incomplete assignment", "func F() { /*@ ghost var q int; q = @*/ F() }", true},
	} {
		for _, crlf := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/CRLF=%v", tc.name, crlf), func(t *testing.T) {
				src := "package p\n//line imaginary991.go:900\n" + tc.source + "\n"
				if crlf {
					src = strings.ReplaceAll(src, "\n", "\r\n")
				}
				got := equivalenceRefusals("core.go", []byte(src))
				if (len(got) > 0) != tc.refused {
					t.Fatalf("refused = %v, want %v: %q", len(got) > 0, tc.refused, got)
				}
			})
		}
	}
}
