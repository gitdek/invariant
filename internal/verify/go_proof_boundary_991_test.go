package verify_test

import (
	"fmt"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/gobra"
)

func proofBoundarySource991(body string) string {
	return gobra.Header + "\npackage p\n" + `
// @ requires x != 0
// @ decreases
// @ pure
func div991(x int) int { return 1 / x }

//line imaginary991.go:900
func Probe991() {
` + body + "\n}\n"
}

// The executable call panics. Moving it into a short-circuited assertion
// must fail preflight even though erasing that assertion restores all of
// the original Go tokens and statement endings.
func Test991ProofAnnotationsCannotConsumeExecutableCalls(t *testing.T) {
	log := docker991(t)
	for _, tc := range []struct{ name, body string }{
		{"equality operand", "/*@ assert true || 0 == @*/ div991(0)"},
		{"line operand", "// @ assert true || 0 ==\ndiv991(0)"},
		{"block operand on next line", "/*@ assert true || 0 == @*/\ndiv991(0)"},
		{"split annotations", "/*@ assert true || @*/ /*@ 0 == @*/ div991(0)"},
		{"unary operand", "/*@ assert true || 0 == - @*/ div991(0)"},
		{"empty assertion", "/*@ assert @*/ div991(0)"},
		{"empty decreases", "/*@ decreases @*/ div991(0)\nfor false {}"},
		{"empty decreases on next line", "/*@ decreases @*/\ndiv991(0)\nfor false {}"},
		{"line decreases", "// @ decreases\ndiv991(0)\nfor false {}"},
		{"decreases consumes closure", "/*@ decreases @*/ func() int { return div991(0) }()\nfor false {}"},
		{"call continuation", "/*@ assert true || 0 == div991 @*/ (div991(0))"},
		{"ghost initializer", "/*@ ghost var ignored = @*/ div991(0)"},
		{"let operand", "/*@ assert true || 0 == let x := 0 in @*/ div991(0)"},
		{"let operand on next line", "// @ assert true || 0 == let x := 0 in\ndiv991(0)"},
	} {
		for _, crlf := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/CRLF=%v", tc.name, crlf), func(t *testing.T) {
				reset991(t, log)
				dir := t.TempDir()
				src := proofBoundarySource991(tc.body)
				line := line991(t, src, tc.body)
				if crlf {
					src = strings.ReplaceAll(src, "\n", "\r\n")
				}
				if _, err := parser.ParseFile(token.NewFileSet(), "core.go", src, 0); err != nil {
					t.Fatalf("attack must remain Go source: %v", err)
				}
				write991(t, filepath.Join(dir, "core.go"), src)
				refused991(t, dir, "core.go", log, line)
			})
		}
	}
}

func Test991ProofAnnotationsKeepSeparateStatements(t *testing.T) {
	log := docker991(t)
	for _, body := range []string{
		"/*@ assert true; @*/ div991(1)",
		"/*@ assert true @*/; div991(1)",
		"/*@ assert true @*/\ndiv991(1)",
		"// @ assert true\ndiv991(1)",
		"/*@ assert true @*/",
		"/*@ ghost var ignored int; @*/ div991(1)",
		"/*@ ghost var ignored int @*/",
		"/*@ decreases @*/ for false {}",
		"// @ decreases\nfor false {}",
		"/*@ ghost var q int; q = 1; assert q == 1; @*/",
		"// @ ghost var q int\ndiv991(1)\n// @ q = 1\n// @ assert q == 1",
	} {
		t.Run(body, func(t *testing.T) {
			dir := t.TempDir()
			write991(t, filepath.Join(dir, "core.go"), proofBoundarySource991(body))
			clean991(t, dir, log)
		})
	}
}
