package gobra

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestAssumptionsReadRewrittenSource(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      []string
	}{
		{"line", "//@ trusted\nfunc F() {}", []string{"1: trusted"}},
		{"spaced", "// @ trusted\nfunc F() {}", []string{"1: trusted"}},
		{"tab", "//\t@ trusted\nfunc F() {}", []string{"1: trusted"}},
		// Gobra allows one whitespace character before the @, so these are
		// ordinary comments, and a stray @ on the next line is Gobra's error.
		{"two spaces", "// \t@ trusted\nfunc F() {}", nil},
		{"two newlines", "//\n\n@ trusted\nfunc F() {}", []string{"3: trusted"}},
		{"block", "/*@\nassume true\ninhale true\n@*/", []string{"2: assume", "3: inhale"}},
		{"inline", "func F() { /*@ exhale true @*/ }", []string{"1: exhale"}},
		{"repeated", "func F() {\n//@ assume true; assume true\n}", []string{"2: assume", "2: assume"}},
		{"physical", "//line fictitious.go:900\r\n//\n@ trusted\r\nfunc F() {}", []string{"3: trusted"}},
		{"spaced block", "func F() { /* @ assume true @ */ }", []string{"1: assume"}},
		{"block across lines", "func F() {\n/*\n@ assume true @\n*/\n}", []string{"3: assume"}},
		{"line joins", "func F() { as//@ sume true\n}", []string{"1: assume"}},
		{"line joins lines", "func F() { as//@\n\nsume true\n}", []string{"1: assume"}},
		{"opening joins", "func F() { as/*@\tsume true @*/ }", []string{"1: assume"}},
		{"closing joins", "func F() { /*@ as\t@*/sume true }", []string{"1: assume"}},
		{"joined keyword", "func F() { as/*@sume true @*/ }", []string{"1: assume"}},
		{"joined identifier", "func F() { assume/*@d := true @*/ }", nil},
		{"exposed comment", "func F() { //*@/ assume true @*/\n}", nil},
		{"comment closes", "func F() { /* //@*/ assume true }", []string{"1: assume"}},
		{"ordinary comments", "// assume true\n/* inhale true */\n// prose //@ exhale true", nil},
		{"quoted", "var s = \"assume true; inhale true\"\nvar r = `exhale true; trusted`\nvar c = '@'", nil},
		{"rewritten quoted", "var s = \"//@ assume true @*/\"\nvar r = `/*@ inhale true @*/`", nil},
		{"longer identifiers", "func assumed() {}\nfunc inhaleMore() {}\nfunc trustedHelper() {}", nil},
		{"function", "func F(x int) (r bool)\n", []string{"1: bodyless func member"}},
		{"method", "func (s *State) F(x int) (r bool)\n", []string{"1: bodyless func member"}},
		{"predicate", "/*@ pred P(x int) @*/", []string{"1: bodyless pred member"}},
		{"method predicate", "/*@ pred (s *State) P(x int) @*/", []string{"1: bodyless pred member"}},
		{"bodies", "func F() struct{ n int } { return struct{ n int }{} }\n/*@ pred P() { true } @*/", nil},
		{"function values", "var f func(int) bool\nvar g = func(x int) bool { return true }\nfunc F() func(int) bool { return g }", nil},
		{"interface", "type I interface {\n F(x int) bool\n}", []string{"2: bodyless interface member"}},
		{"inline pure interface", "type I interface { /*@ pure @*/ F() bool }", []string{"1: bodyless interface member"}},
		{"inline ghost interface", "type I interface { /*@ ghost @*/ F() bool }", []string{"1: bodyless interface member"}},
		{"inline trusted interface", "type I interface { /*@ trusted @*/ F() bool }", []string{"1: trusted", "1: bodyless interface member"}},
		{"interface specifications", "type I interface { /*@ requires ready(); ensures ready(); decreases 0; pure @*/ F() bool }", []string{"1: bodyless interface member"}},
		{"interface specification lines", "type I interface {\r\n//line fictitious.go:900\r\n/*@ requires ready()\r\nensures ready()\r\ndecreases 0\r\npure @*/ F() bool\r\n}", []string{"6: bodyless interface member"}},
		{"multiple inline interface members", "type I interface { /*@ pure @*/ F() bool; /*@ pure @*/ G() bool }", []string{"1: bodyless interface member", "1: bodyless interface member"}},
		{"interface predicate", "type I interface { /*@ pred P() @*/ }", []string{"1: bodyless pred member"}},
		{"embedded interface", "type I interface { Other }", nil},
		{"domain", "/*@ type D domain {\nfunc F() int\naxiom { true }\n} @*/", []string{"2: bodyless func member", "3: axiom"}},
		{"imports", "import \"math\"\n//@ import _ \"math\"", []string{"1: import", "2: import"}},
		{"wildcard", "//@ decreases /* explanation */ _\n//@ pure\nfunc F() bool { return true }", []string{"1: decreases _"}},
		{"measure", "//@ decreases\n//@ pure\nfunc F() bool { return true }", nil},
		{"pure", "// @ pure  \t\n\n// @ ensures true\nfunc F() bool { return true }", nil},
		{"escaped pure", "//@ pure // $1\nfunc F() bool { return true }\n//@ pure \\u\nfunc G() bool { return true }", []string{"1: pure annotation holding \\ or $", "3: pure annotation holding \\ or $"}},
		// The pure rewrite removes the space between /* and the \r, which
		// Java's $ stops before, so Gobra opens an annotation there and
		// G's assume is code. Go reads all of the first line as a comment,
		// so the reader refuses the carriage return too.
		{"pure opens a block", "//@ pure /* \r@ @*/\nfunc F() bool { return true }\nfunc G() {\n//@ assume false\n}", []string{"1: carriage return without a newline", "4: assume"}},
		{"pure at the end", "//@ pure", nil},
		{"goified parameters in a string", "var s = `\n//@ ghost-parameters: x int\n`\nfunc F() {}", []string{"2: goified ghost-parameters annotation"}},
		{"goified results in a comment", "/*\n// @ ghost-results: r int\n*/\nfunc F() {}", []string{"2: goified ghost-results annotation"}},
		{"goified with", "func F() {\ng() //@ with: x\nh() /*@ with: y @*/\n}", []string{"2: goified with annotation", "3: goified with annotation"}},
		{"goified addressable", "func F() {\nx := 1 //@ addressable: x\n}", []string{"2: goified addressable annotation"}},
		{"goified unfolding", "func F() { _ = /*@ unfolding: P() @*/ x }", []string{"1: goified unfolding annotation"}},
		{"goified across whitespace", "func F() { g() // \n\n@ with: x\n}", []string{"1: goified with annotation"}},
		// Go's scanner reads these differently from Gobra's lexer, so they
		// could hide an assumption Gobra reads (found by review on #1008).
		{"carriage return ends a comment", "func F() {\n\t// note\rassume false\n}", []string{"2: carriage return without a newline"}},
		{"carriage return ends a declaration", "//@ ghost\n//@ ensures false\n//@ decreases\n//@ func lemma()\rfunc G() {}", []string{"4: carriage return without a newline"}},
		{"unclosed comment in an annotation", "//@ requires x /*q != 0\n//@ trusted\nfunc F(x int, q *int) int {\n\treturn x\n}\nfunc G() {\n\t//@ assume false\n}", []string{"1: unterminated comment"}},
		{"string across lines", "func F() {\n\t//@ _ = \"a\n\t//@ \"; assume false\n}", []string{"2: unterminated string", "3: unterminated string"}},
		{"unclosed raw string", "var s = `assume false", []string{"1: unterminated raw string"}},
		{"unclosed rune", "var r = 'a\nfunc F() {}", []string{"1: unterminated rune"}},
		{"crlf", "//@ trusted\r\nfunc F() {}\r\n", []string{"1: trusted"}},
		{"vertical tab", "func F() { //\v@ assume false\n}", []string{"1: assume"}},
		{"opening keeps its newline", "// c /*@\nassume false @*/", []string{"2: assume"}},
		{"delimiter order", "func F() {\n///@ *@ assume false\n}", []string{"2: assume"}},
		{"pure resumes after its match", "//@ pure //@ pure x  \nfunc F() bool { return true }", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var want []string
			for _, site := range tc.want {
				line, what, _ := strings.Cut(site, ": ")
				want = append(want, fmt.Sprintf("p.go:%s: refused before Gobra runs: %s can supply an assumption, so it cannot support a proved claim", line, what))
			}
			if got := assumptionRefusals("p.go", []byte(tc.src)); !reflect.DeepEqual(got, want) {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}

// The pinned Gobra's own rewrites of these, from --unparse beside the input.
func TestRewriteMatchesPinnedGobrafier(t *testing.T) {
	for _, tc := range []struct{ name, src, gobrafied string }{
		{"u2028", "package p\n//@ pure x \u2028 \nfunc F() bool { return true }\n", "package p\npure x\u2028 \nfunc F() bool { return true }\n"},
		{"u2029", "package p\n//@ pure /* \u2029@ @*/\nfunc F() bool { return true }\n", "package p\npure /*\u2029@ \nfunc F() bool { return true }\n"},
		{"u0085", "package p\n//@ pure x\t\u0085\nfunc F() bool { return true }\n", "package p\npure x\u0085\nfunc F() bool { return true }\n"},
		{"crlf_dollar", "package p\n//@ pure x \r\n\r\n\t\r\nfunc F() bool { return true }\r\n", "package p\npure x\r\nfunc F() bool { return true }\r\n"},
		{"resume", "package p\n//@ pure //@ pure x  \nfunc F() bool { return true }\n", "package p\npure pure x\nfunc F() bool { return true }\n"},
		{"vtab", "package p\nfunc F() {\n//\x0b@ assume true\n}\n", "package p\nfunc F() {\nassume true\n}\n"},
		{"order", "package p\nfunc F() {\n///@ *@ assume true\n}\n", "package p\nfunc F() {\n assume true\n}\n"},
		{"opening_newline", "package p\nfunc F() {\n// c /*@\nassume true @*/\n}\n", "package p\nfunc F() {\n// c \nassume true \n}\n"},
	} {
		if got := string(Rewrite([]byte(tc.src))); got != tc.gobrafied {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.gobrafied)
		}
	}
}
