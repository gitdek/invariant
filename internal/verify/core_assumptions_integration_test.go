//go:build integration

package verify_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/gobra"
	"github.com/gitdek/invariant/internal/receipt"
	"github.com/gitdek/invariant/internal/toolchain"
	"github.com/gitdek/invariant/internal/verify"
)

func coreAssumptionExample(t *testing.T, python bool, addition string) (string, string, int) {
	t.Helper()
	name, file := "02-twophase-commit", "twophase.go"
	if python {
		name, file = "02-twophase-commit-py-proved", "core.py"
	}
	from, dir := filepath.Join("testdata", "examples", name), t.TempDir()
	line := 0
	err := filepath.WalkDir(from, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		if rel == "_invariant" || strings.HasPrefix(rel, "_invariant"+string(filepath.Separator)) {
			rel = "." + rel[1:]
		}
		target := filepath.Join(dir, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if rel == filepath.Join("twophase", file) && addition != "" {
			if strings.HasPrefix(addition, "import ") || strings.HasPrefix(addition, "// @ import ") {
				before, after, found := strings.Cut(string(src), "package twophase\n")
				if !found {
					return fmt.Errorf("example has no package clause")
				}
				line = strings.Count(before, "\n") + 2
				src = []byte(before + "package twophase\n" + addition + "\n" + after)
			} else {
				line = strings.Count(string(src), "\n") + 2
				src = append(src, []byte("\n"+addition+"\n")...)
			}
		}
		return os.WriteFile(target, src, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dir, file, line
}

func coreAssumptionGate(t *testing.T, dir string) *verify.Report {
	t.Helper()
	tc, err := toolchain.Ensure(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	r, err := verify.Run(t.Context(), dir, "", tc)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Each mutation is in a copy of an otherwise passing project. These run
// the real gate, retaining the other checks and the receipt's failed Code
// claim, as well as checking the exact original site of the refusal.
func Test974CoreAssumptionsFailTheRealGate(t *testing.T) {
	for _, tc := range []struct {
		name, addition, form string
		python               bool
		offset               int
		assurance            string
	}{
		{"trusted function", "// @ trusted\nfunc Probe974() {}", "trusted", false, 0, ""},
		{"trusted method", "// @ trusted\nfunc (s *State) Probe974() {}", "trusted", false, 0, ""},
		{"assume", "func Probe974() {\n// @ assume true\n}", "assume", false, 1, ""},
		{"inhale", "func Probe974() {\n// @ inhale true\n}", "inhale", false, 1, ""},
		{"exhale", "func Probe974() {\n// @ exhale true\n}", "exhale", false, 1, ""},
		// Go itself refuses a function without a body, so the copy's tests
		// can't build either, and its code is unchecked rather than tested.
		{"bodyless function", "func Probe974() bool", "bodyless", false, 0, "unchecked"},
		{"bodyless method", "func (s *State) Probe974() bool", "bodyless", false, 0, "unchecked"},
		{"bodyless predicate", "// @ pred Probe974()", "bodyless", false, 0, ""},
		{"spaced block", "func Probe974() {\n/* @ assume true @ */\n}", "assume", false, 1, ""},
		{"carriage return", "func Probe974() {\n// note\rassume false\n}", "carriage return without a newline", false, 1, ""},
		{"unclosed comment", "// @ requires true /*\nfunc Probe974() {}", "unterminated comment", false, 0, ""},
		{"goified parameters", "var probe974 = `\n//@ ghost-parameters: x int\n`\n\nfunc Probe974() {}", "goified ghost-parameters annotation", false, 1, ""},
		{"inline bodyless interface", "type Probe974 interface { /*@ pure @*/ F() bool }", "bodyless", false, 0, ""},
		{"axiom", "/*@ type Domain974 domain {\naxiom { true }\n} @*/", "axiom", false, 1, ""},
		{"import", "import _ \"math\"", "import", false, 0, ""},
		{"ghost import", "// @ import _ \"math\"", "import", false, 0, ""},
		{"wildcard measure", "// @ decreases _\n// @ pure\nfunc Probe974() bool { return true }", "decreases _", false, 0, ""},
		{"Assume", "def probe974() -> None:\n    Assume(True)", "Assume", true, 1, ""},
		{"Inhale", "def probe974() -> None:\n    Inhale(True)", "Inhale", true, 1, ""},
		{"Exhale", "def probe974() -> None:\n    Exhale(True)", "Exhale", true, 1, ""},
		{"ContractOnly", "@ContractOnly\ndef probe974() -> None:\n    pass", "ContractOnly", true, 0, ""},
		{"abstractmethod", "from abc import abstractmethod\nclass Probe974:\n    @abstractmethod\n    def step(self) -> None:\n        pass", "abstractmethod", true, 2, ""},
		{"Pure", "@Pure\ndef probe974() -> int:\n    return 1", "Pure", true, 0, ""},
		{"class alias", "class Probe974:\n    from nagini_contracts.contracts import Assume as fact\ndef probe974() -> None:\n    Probe974.fact(True)", "Assume", true, 3, ""},
		{"class decorator alias", "class Probe974:\n    from nagini_contracts.contracts import ContractOnly as opaque\n@Probe974.opaque\ndef probe974() -> None:\n    pass", "ContractOnly", true, 2, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir, file, line := coreAssumptionExample(t, tc.python, tc.addition)
			r := coreAssumptionGate(t, dir)
			assurance := tc.assurance
			if assurance == "" {
				assurance = "tested against the model"
			}
			if r.Passed || r.Code == nil || r.Code.Passed || r.CodeAssurance() != assurance {
				t.Fatalf("refused core claims %q, want %q: %+v", r.CodeAssurance(), assurance, r.Code)
			}
			where := fmt.Sprintf("%s:%d:", file, line+tc.offset)
			if len(r.Code.Errors) != 1 || !strings.Contains(r.Code.Errors[0], where) || !strings.Contains(r.Code.Errors[0], tc.form) || !strings.Contains(r.Code.Errors[0], "before "+r.Code.Verifier+" runs") {
				t.Fatalf("want %s %s, got %q", where, tc.form, r.Code.Errors)
			}
			if len(r.Code.Functions) != 0 || len(r.Code.Contracts) != 0 || r.Code.Overflow || len(r.Code.Members) != 0 || len(r.Code.Unverified) == 0 {
				t.Fatalf("refusal retained proof evidence: %+v", r.Code)
			}
			if !strings.Contains(receipt.Markdown(r), where) || !strings.Contains(verify.Feedback(r), where) {
				t.Fatal("receipt or feedback lost the refusal")
			}
		})
	}
}

func Test974CleanRealGateKeepsCodeAndReceipt(t *testing.T) {
	for _, python := range []bool{false, true} {
		t.Run(fmt.Sprintf("python=%v", python), func(t *testing.T) {
			t.Parallel()
			dir, _, _ := coreAssumptionExample(t, python, "")
			r := coreAssumptionGate(t, dir)
			if !r.Passed || r.Code == nil || !r.Code.Passed {
				t.Fatalf("clean example failed: %s", verify.Feedback(r))
			}
			var want *verify.Code
			if python {
				functions := []string{"State.__init__", "all_prepared", "tm_rcv_prepared", "tm_commit", "tm_abort", "rm_prepare", "rm_choose_to_abort", "rm_rcv_commit_msg", "rm_rcv_abort_msg"}
				want = &verify.Code{Verifier: "Nagini", Passed: true, Functions: functions, Contracts: functions,
					Unverified: []string{"core", "read", "initial", "index", "take_tm_commit", "take_tm_abort", "take_tm_rcv_prepared", "take_rm_prepare", "take_rm_choose_to_abort", "take_rm_rcv_commit_msg", "take_rm_rcv_abort_msg", "steps", "abstract"}}
			} else {
				old, err := gobra.ParseRun(filepath.Join(dir, "twophase"), "Gobra found 0 errors.\n", nil, 0)
				if err != nil {
					t.Fatal(err)
				}
				// Progress is diagnostic and varies with the real run. Retain
				// it while comparing the existing successful interpretation.
				want = &verify.Code{Verifier: "Gobra", Passed: old.Passed, Functions: old.Functions, Contracts: old.Contracts,
					Unverified: old.Unverified, Overflow: true, Errors: old.Errors, Members: r.Code.Members}
			}
			gotJSON, err := json.Marshal(r.Code)
			if err != nil {
				t.Fatal(err)
			}
			wantJSON, err := json.Marshal(want)
			if err != nil {
				t.Fatal(err)
			}
			baseline := *r
			baseline.Code = want
			if !bytes.Equal(gotJSON, wantJSON) || receipt.Markdown(r) != receipt.Markdown(&baseline) || verify.Fingerprint(*r) != verify.Fingerprint(baseline) {
				t.Fatalf("clean Code or receipt changed:\n%s\n%s", gotJSON, wantJSON)
			}
		})
	}
}

func Test991GhostAssignmentsPassPinnedGobra(t *testing.T) {
	src := gobra.Header + "\npackage p\n" + `
func Block991() {
    /*@ ghost var q int; q = 1; assert q == 1; @*/
}
func Line991() {
    // @ ghost var q int
    n := 1
    // @ q = n
    // @ assert q == 1
    _ = n
}
`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "core.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := gobra.Run(t.Context(), toolchain.GobraImage, dir, true)
	if err != nil || !r.Passed || !r.Overflow || len(r.Functions) != 2 || len(r.Unverified) != 0 {
		t.Fatalf("valid ghost assignments failed pinned Gobra: %+v, %v", r, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "core.go"))
	if err != nil || string(got) != src {
		t.Fatalf("verification changed its source: %q, %v", got, err)
	}
}

func Test991SourceChangesFailTheRealGate(t *testing.T) {
	for _, tc := range []struct {
		name, addition string
		offset         int
	}{
		{"hidden function", "/* note @*/\n// @ ensures res == 2\nfunc Probe991() (res int) { return 1 }\n/* done */", 2},
		{"hidden assignment", "// @ ensures res == 1\nfunc Probe991() (res int) {\nres = 1 /* first @*/\nres = 2\n/* done */\nreturn\n}", 3},
		{"added expression", "// @ ensures res == 2\nfunc Probe991() (res int) {\nres = 1 // @ + 1\nreturn\n}", 2},
		{"assertion consumes call", "// @ requires x != 0\n// @ decreases\n// @ pure\nfunc div991(x int) int { return 1 / x }\nfunc Probe991() {\n/*@ assert true || 0 == @*/ div991(0)\n}", 5},
		{"decreases consumes call", "// @ requires x != 0\n// @ decreases\n// @ pure\nfunc div991(x int) int { return 1 / x }\nfunc Probe991() {\n/*@ decreases @*/ div991(0)\nfor false {}\n}", 5},
		{"switch ending", "// @ decreases\n// @ pure\nfunc choose991() bool { return false }\n// @ ensures res == 2\nfunc Probe991() (res int) {\nswitch choose991() // @\n{\ncase false: return 2\ndefault: return 1\n}\n}", 5},
		{"statement ending", "func Probe991() (res int) {\nres = 1 // @\nres++\nreturn\n}", 1},
		{"added pure implementation", "// @ decreases\n// @ pure func implementation991() int { return 2 }\n// @ ensures res == 2\nfunc Probe991() (res int) { return implementation991() }", 0},
		{"excluded core", "// @ ensures res == 2\nfunc Probe991() (res int) { return 2 }", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir, file, line := coreAssumptionExample(t, false, tc.addition)
			if tc.name == "added pure implementation" {
				plain := "package twophase\nfunc implementation991() int { return 1 }\n"
				if err := os.WriteFile(filepath.Join(dir, "twophase", "runtime.go"), []byte(plain), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "excluded core" {
				path := filepath.Join(dir, "twophase", file)
				src, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				plain := strings.ReplaceAll(string(src), gobra.Header, "// ordinary Go")
				plain = strings.ReplaceAll(plain, "func Probe991() (res int) { return 2 }", "func Probe991() (res int) { return 1 }")
				if err := os.WriteFile(filepath.Join(dir, "twophase", "runtime.go"), []byte(plain), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, append([]byte("//go:build ignore\n\n"), src...), 0o644); err != nil {
					t.Fatal(err)
				}
				line = 1
			}
			r := coreAssumptionGate(t, dir)
			if r.Passed || r.Code == nil || r.Code.Passed || r.CodeAssurance() != "tested against the model" {
				t.Fatalf("changed source supported proof: %s", verify.Feedback(r))
			}
			where := fmt.Sprintf("%s:%d:", file, line+tc.offset)
			if len(r.Code.Errors) != 1 || !strings.Contains(r.Code.Errors[0], where) || !strings.Contains(r.Code.Errors[0], "before Gobra runs") {
				t.Fatalf("want refusal at %s, got %q", where, r.Code.Errors)
			}
			if len(r.Code.Functions) != 0 || len(r.Code.Contracts) != 0 || r.Code.Overflow || len(r.Code.Members) != 0 || len(r.Code.Unverified) == 0 {
				t.Fatalf("refusal retained proof evidence: %+v", r.Code)
			}
			if !strings.Contains(receipt.Markdown(r), where) || !strings.Contains(verify.Feedback(r), where) {
				t.Fatal("receipt or feedback lost the refusal")
			}
		})
	}
}

// A canceled context lets the real Run path read its selected source but
// cannot start Docker. A clean scan reaches cancellation; a refusal returns
// a failed result before reaching the process runner.
func coreAssumptionForms(t *testing.T, src string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "p.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r, err := gobra.Run(ctx, toolchain.GobraImage, dir, true)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var forms []string
	for _, diagnostic := range r.Errors {
		_, tail, ok := strings.Cut(diagnostic, "refused before Gobra runs: ")
		if !ok {
			t.Fatalf("not a source refusal: %s", diagnostic)
		}
		form, _, _ := strings.Cut(tail, " can supply an assumption")
		forms = append(forms, form)
	}
	sort.Strings(forms)
	return forms
}

func Test974GobraSourceMatchesPinnedUnparse(t *testing.T) {
	type sourceCase struct {
		name, source string
		forms        []string
	}
	cases := []sourceCase{
		{"line", "//@ assume true", []string{"assume"}},
		{"spaced line", "// @ assume true", []string{"assume"}},
		{"tab line", "//\t@ assume true", []string{"assume"}},
		{"two spaces", "// \t@ assume true", nil},
		{"block", "/*@\nassume true\n@*/", []string{"assume"}},
		{"inline block", "/*@ assume true @*/", []string{"assume"}},
		{"CRLF", "/*@\r\nassume true\r\n@*/", []string{"assume"}},
		{"newline in delimiter", "//\n@ assume true", []string{"assume"}},
		{"joined keyword", "as/*@sume true @*/", []string{"assume"}},
		{"joined identifier", "assume/*@d := true @*/\n_ = assumed", nil},
		{"comment exposed by rewrite", "//*@/ assume true @*/", nil},
		{"comment closed by rewrite", "/* //@*/ assume true", []string{"assume"}},
		{"ordinary comments", "// assume true\n/* inhale true */\n// prose //@ exhale true", nil},
		{"strings", "s := \"assume true; inhale true\"\nr := `exhale true`\n_ = s\n_ = r", nil},
		{"rewritten strings", "s := \"//@ assume true @*/\"\nr := `/*@ inhale true @*/`\n_ = s\n_ = r", nil},
		{"two sites", "//@ assume true; inhale true", []string{"assume", "inhale"}},
		{"spaced block", "/* @ assume true @ */", []string{"assume"}},
		{"block across lines", "/*\n@ assume true @\n*/", []string{"assume"}},
		{"line joins", "as//@ sume true", []string{"assume"}},
		{"line joins lines", "as//@\n\nsume true", []string{"assume"}},
		{"opening joins", "as/*@\tsume true @*/", []string{"assume"}},
		{"closing joins", "/*@ as\t@*/sume true", []string{"assume"}},
	}
	for i := range cases {
		cases[i].source = "func Probe974() {\n" + cases[i].source + "\n}\n"
	}
	cases = append(cases,
		sourceCase{"assertion consumes call", "// @ requires x != 0\n// @ decreases\n// @ pure\nfunc div974(x int) int { return 1 / x }\nfunc Probe974() { /*@ assert true || 0 == @*/ div974(0) }", nil},
		sourceCase{"decreases consumes call", "// @ requires x != 0\n// @ decreases\n// @ pure\nfunc div974(x int) int { return 1 / x }\nfunc Probe974() { /*@ decreases @*/ div974(0)\nfor false {} }", nil},
		sourceCase{"terminated assertion", "func Probe974() { /*@ assert true; @*/ Probe974() }", nil},
		sourceCase{"ghost variable assignment", "func Probe974() { /*@ ghost var q int; q = 1; assert q == 1; @*/ }", nil},
		sourceCase{"separate ghost assignment", "func Probe974() {\n// @ ghost var q int\nn := 1\n// @ q = n\n// @ assert q == 1\n_ = n\n}", nil},
		sourceCase{"inline ghost lists", "func identity974(x int /*@, ghost q int @*/) (r int /*@, ghost g int @*/) { return x /*@, q @*/ }\nfunc Probe974() { var n int; /*@ ghost var g int; @*/ n /*@, g @*/ = identity974(1 /*@, 2 @*/); _ = n }", nil},
		sourceCase{"prefix ghost lists", "func identity974(/*@ ghost q int, @*/ x int) (r int) { return x }\nfunc Probe974() { _ = identity974(/*@ 2, @*/ 1) }", nil},
		sourceCase{"inline interface pure", "type I interface { /*@ pure @*/ F() bool }\nfunc Probe974() {}", []string{"bodyless interface member"}},
		sourceCase{"interface specifications", "type I interface { /*@ requires ready(); ensures ready(); decreases 0; pure @*/ F() bool }\nfunc Probe974() {}", []string{"bodyless interface member"}},
		sourceCase{"interface physical lines", "type I interface {\r\n//\n@ pure\r\nF() bool\r\n}\r\nfunc Probe974() {}", []string{"bodyless interface member"}},
		sourceCase{"pure", "// @ pure  \t\n\n// @ ensures true\nfunc Probe974() bool { return true }", nil},
		sourceCase{"pure CRLF", "// @ pure \r\n\r\n\t\r\n// @ ensures true\r\nfunc Probe974() bool { return true }", nil},
		sourceCase{"vertical tab", "func Probe974() {\n//\v@ assume true\n}", []string{"assume"}},
		sourceCase{"opening keeps its newline", "func Probe974() {\n// c /*@\nassume true @*/\n}", []string{"assume"}},
		sourceCase{"delimiter order", "func Probe974() {\n///@ *@ assume true\n}", []string{"assume"}},
		sourceCase{"repeated interface members", "type I interface { /*@ pure @*/ F() bool; /*@ pure @*/ G() bool }\nfunc Probe974() {}", []string{"bodyless interface member", "bodyless interface member"}},
	)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const original = "// Original974: the input, not the parsed program\n"
			src := original + "package p\n" + tc.source + "\n"
			forms := coreAssumptionForms(t, src)
			want := tc.forms
			if tc.name == "joined identifier" || tc.name == "rewritten strings" || tc.name == "assertion consumes call" || tc.name == "decreases consumes call" {
				want = []string{"Gobra's rewrite changes executable Go tokens or statement endings"}
			}
			if !reflect.DeepEqual(forms, want) {
				t.Fatalf("reader found %q, want %q", forms, want)
			}
			// The pinned Gobra writes its unparse beside the input, as
			// p.go.unparsed, so the input's directory must be writable.
			dir, report := t.TempDir(), t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "p.go"), []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), gobra.Timeout)
			defer cancel()
			cmd := toolchain.Docker(ctx, "run", "--rm", "--network", "none", "--platform", "linux/amd64",
				"-v", dir+":/work", "-v", report+":/report", toolchain.GobraImage,
				"--parseOnly", "--unparse", "-g", "/report", "-i", "/work/p.go")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("pinned Gobra no longer parses %s: %v\n%s", tc.name, err, out)
			}
			// Rewrite fidelity is separate from source equivalence. Even
			// a faithful rewrite must be refused when it changes Go.
			gobrafied, err := os.ReadFile(filepath.Join(dir, "p.go.gobrafied"))
			if err != nil {
				t.Fatalf("pinned Gobra wrote no rewritten source: %v\n%s", err, out)
			}
			if got := gobra.Rewrite([]byte(src)); !bytes.Equal(got, gobrafied) {
				t.Fatalf("reader rewrites %q, pinned Gobra %q", got, gobrafied)
			}
			var unparsed []string
			err = filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
				if err != nil || entry.IsDir() {
					return err
				}
				b, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				if strings.Contains(string(b), "package p") && strings.Contains(string(b), "func Probe974") && !strings.Contains(string(b), original) {
					unparsed = append(unparsed, string(b))
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(unparsed) == 0 {
				// An unparse on stdout must contain the parsed declaration,
				// not a copy of the input with its original comment.
				if i := strings.Index(string(out), "package p"); i >= 0 && strings.Contains(string(out)[i:], "func Probe974") && !strings.Contains(string(out), original) {
					unparsed = append(unparsed, string(out)[i:])
				}
			}
			if len(unparsed) == 0 {
				t.Fatalf("pinned Gobra supplied no unparse:\n%s", out)
			}
			for _, parsed := range unparsed {
				if got := coreAssumptionForms(t, parsed); !reflect.DeepEqual(got, tc.forms) {
					t.Fatalf("scanner and pinned Gobra disagree on assumptions: want %q, unparse %q\n%s", tc.forms, got, parsed)
				}
			}
		})
	}
}
