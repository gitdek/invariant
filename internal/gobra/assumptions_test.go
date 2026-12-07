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
		{"spaced", "// \t@ trusted\nfunc F() {}", []string{"1: trusted"}},
		{"block", "/*@\nassume true\ninhale true\n@*/", []string{"2: assume", "3: inhale"}},
		{"inline", "func F() { /*@ exhale true @*/ }", []string{"1: exhale"}},
		{"repeated", "func F() {\n//@ assume true; assume true\n}", []string{"2: assume", "2: assume"}},
		{"physical", "//line fictitious.go:900\r\n//\r\n@ trusted\r\nfunc F() {}", []string{"3: trusted"}},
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
