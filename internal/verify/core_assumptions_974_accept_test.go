package verify_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/gobra"
	"github.com/gitdek/invariant/internal/receipt"
	"github.com/gitdek/invariant/internal/verify"
)

// The real-tool integration regressions must use the pinned provers. These
// acceptance tests substitute only their successful process output: the gate
// must discover assumptions in the source before it asks a prover anything.
// The Python syntax reader remains real and must never execute the input.
func docker974(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	log := filepath.Join(t.TempDir(), "docker.log")
	write974(t, filepath.Join(bin, "docker"), `#!/bin/sh
last=
for arg in "$@"; do last=$arg; done
printf '%s %s\n' "$1" "$last" >> "$ASSUMPTIONS974_DOCKER_LOG"
case "$1" in
image) [ "$2" = inspect ] || exit 92; exit 0 ;;
run)
  case " $* " in
    *" assumptions974-gobra "*) printf 'Gobra found 0 errors.\n' ;;
    *" invariant-nagini:"*) printf 'Verification successful\n' ;;
    *) exit 93 ;;
  esac ;;
*) exit 94 ;;
esac
`)
	if err := os.Chmod(filepath.Join(bin, "docker"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ASSUMPTIONS974_DOCKER_LOG", log)
	t.Setenv("INVARIANT_CONTAINER_CPUS", "1")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

func write974(t *testing.T, path, src string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read974(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func resetDocker974(t *testing.T, log string) {
	t.Helper()
	if err := os.Remove(log); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func noDocker974(t *testing.T, log string) {
	t.Helper()
	if b, err := os.ReadFile(log); !os.IsNotExist(err) {
		t.Errorf("a refused core reached Docker (including image acquisition): %q, %v", b, err)
	}
}

// Copy the retained example package, never the source fixture itself.
func example974(t *testing.T, python bool) (dir, file, src string) {
	t.Helper()
	name, file := "02-twophase-commit", "twophase.go"
	if python {
		name, file = "02-twophase-commit-py-proved", "core.py"
	}
	from := filepath.Join("testdata", "examples", name, "twophase")
	dir = t.TempDir()
	entries, err := os.ReadDir(from)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			write974(t, filepath.Join(dir, e.Name()), read974(t, filepath.Join(from, e.Name())))
		}
	}
	return dir, file, read974(t, filepath.Join(dir, file))
}

type site974 struct {
	file string
	line int
	form string
}

func at974(t *testing.T, file, src, needle, form string) site974 {
	t.Helper()
	i := strings.LastIndex(src, needle)
	if i < 0 {
		t.Fatalf("fixture has no %q", needle)
	}
	return site974{file, 1 + strings.Count(src[:i], "\n"), form}
}

func refused974(t *testing.T, code *verify.Code, sites ...site974) {
	t.Helper()
	if code == nil || code.Passed {
		t.Fatalf("source assumptions supported a successful proof: %+v", code)
	}
	// Match occurrences, not just distinct lines: two occurrences of the same
	// construct on a line must not silently collapse into one finding.
	used := make([]bool, len(code.Errors))
	for _, site := range sites {
		where := fmt.Sprintf("%s:%d:", site.file, site.line)
		found := false
		for i, diagnostic := range code.Errors {
			if !used[i] && strings.Contains(diagnostic, where) &&
				strings.Contains(strings.ToLower(diagnostic), strings.ToLower(site.form)) &&
				strings.Contains(diagnostic, "before "+code.Verifier+" runs") {
				used[i], found = true, true
				break
			}
		}
		if !found {
			t.Errorf("missing pre-prover refusal for %s %s: %q", where, site.form, code.Errors)
		}
	}
	r := verify.Report{Project: "two-phase", Assurance: "proved", Code: code,
		Build: verify.Build{Passed: true}, Agreement: &verify.Agreement{Passed: true}}
	if r.CodeAssurance() != "tested against the model" || !slices.Contains(verify.Failed(&r), "code") {
		t.Errorf("refusal lost the failed Code check or promoted proof: %s, %v", r.CodeAssurance(), verify.Failed(&r))
	}
	md := receipt.Markdown(&r)
	if strings.Contains(md, "proved:") || strings.Contains(md, "**proved") {
		t.Errorf("receipt claims a refused proof:\n%s", md)
	}
	for _, site := range sites {
		where := fmt.Sprintf("%s:%d:", site.file, site.line)
		if !strings.Contains(md, where) || !strings.Contains(verify.Feedback(&r), where) {
			t.Errorf("receipt or agent feedback lost %s:\n%s\n%s", where, md, verify.Feedback(&r))
		}
	}
}

func sameClean974(t *testing.T, got, want *verify.Code) {
	t.Helper()
	if got == nil || !got.Passed {
		t.Fatalf("clean core was refused: %+v", got)
	}
	gb, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	wb, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if string(gb) != string(wb) {
		t.Errorf("clean Code bytes changed:\n got %s\nwant %s", gb, wb)
	}
	report := func(c *verify.Code) verify.Report {
		return verify.Report{Project: "two-phase", Passed: true, Code: c, Build: verify.Build{Passed: true}}
	}
	gr, wr := report(got), report(want)
	if receipt.Markdown(&gr) != receipt.Markdown(&wr) || verify.Fingerprint(gr) != verify.Fingerprint(wr) {
		t.Error("clean receipt or evidence fingerprint changed")
	}
}

func Test974GobraAssumptionsFailCodeBeforeDocker(t *testing.T) {
	log := docker974(t)
	for _, tc := range []struct{ name, addition, needle, form string }{
		{"trusted function", "// @ trusted\nfunc Probe974() {}\n", "trusted", "trusted"},
		{"trusted method", "// @ trusted\nfunc (s *State) Probe974() {}\n", "trusted", "trusted"},
		{"assume", "func Probe974() {\n// @ assume true\n}\n", "assume true", "assume"},
		{"inhale", "func Probe974() {\n// @ inhale true\n}\n", "inhale true", "inhale"},
		{"exhale", "func Probe974() {\n// @ exhale true\n}\n", "exhale true", "exhale"},
		{"bodyless function", "func Probe974() (r bool)\n", "func Probe974", "body"},
		{"bodyless method", "func (s *State) Probe974() (r bool)\n", "func (s *State)", "body"},
		{"bodyless predicate", "// @ pred Probe974()\n", "pred Probe974", "body"},
		{"axiom", "/*@\ntype Domain974 domain {\n    axiom { true }\n}\n@*/\n", "axiom", "axiom"},
		{"wildcard decreases", "// @ decreases _\n// @ pure\nfunc Probe974() bool { return true }\n", "decreases _", "decreases _"},
		{"import", "import _ \"math\"\n", "import", "import"},
		{"ghost import", "// @ import _ \"math\"\n", "import", "import"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetDocker974(t, log)
			dir, file, src := example974(t, false)
			if strings.Contains(tc.name, "import") {
				src = strings.Replace(src, "package twophase\n", "package twophase\n"+tc.addition, 1)
			} else {
				src += "\n" + tc.addition
			}
			write974(t, filepath.Join(dir, file), src)
			code, err := (verify.Go{GobraImage: "assumptions974-gobra"}).Verify(t.Context(), dir)
			if err != nil {
				t.Fatalf("expected a failed Code result, not a gate error: %v", err)
			}
			refused974(t, code, at974(t, file, src, tc.needle, tc.form))
			if len(code.Functions) != 0 || len(code.Contracts) != 0 || code.Overflow || len(code.Members) != 0 ||
				!slices.Contains(code.Unverified, "TMCommit") {
				t.Errorf("a refused package retained proof evidence: %+v", code)
			}
			noDocker974(t, log)
		})
	}
	t.Run("unchanged clean example", func(t *testing.T) {
		resetDocker974(t, log)
		dir, _, _ := example974(t, false)
		// ParseRun's existing captured-output interpretation remains unchanged;
		// the new source preflight must be transparent when it finds no forms.
		old, err := gobra.ParseRun(dir, "Gobra found 0 errors.\n", nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		want := &verify.Code{Verifier: "Gobra", Passed: old.Passed, Functions: old.Functions,
			Contracts: old.Contracts, Unverified: old.Unverified, Overflow: true, Errors: old.Errors, Members: old.Members}
		got, err := (verify.Go{GobraImage: "assumptions974-gobra"}).Verify(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		sameClean974(t, got, want)
		if !strings.Contains(read974(t, log), "run ") {
			t.Fatal("the clean fixture did not reach the prover")
		}
	})
}

func Test974GobraReadsAnnotationsAndReportsEverySite(t *testing.T) {
	log := docker974(t)
	for _, marked := range []bool{true, false} {
		t.Run(fmt.Sprintf("marked=%v", marked), func(t *testing.T) {
			resetDocker974(t, log)
			dir := t.TempDir()
			header := ""
			if marked {
				header = "// +gobra\n"
			}
			a := header + "package p\n//line imaginary.go:900\n" +
				"//@ trusted\nfunc A() {\n" +
				"/*@\nassume true\ninhale true\n@*/\n" +
				"/*@ exhale true @*/\n" +
				"// @ assume true; assume true\n}\n"
			b := header + "package p\n// @ decreases _\n// @ pure\nfunc B() bool { return true }\n"
			a = strings.ReplaceAll(a, "\n", "\r\n")
			write974(t, filepath.Join(dir, "a.go"), a)
			write974(t, filepath.Join(dir, "b.go"), b)
			// Test files are never inputs. A plain neighbor is excluded only
			// when there is an explicitly marked proof file.
			write974(t, filepath.Join(dir, "probe_test.go"), "// +gobra\npackage p\n// @ trusted\nfunc TestHelper() {}\n")
			if marked {
				write974(t, filepath.Join(dir, "environment.go"), "package p\n// @ trusted\nfunc Environment() {}\n")
			}
			code, err := (verify.Go{GobraImage: "assumptions974-gobra"}).Verify(t.Context(), dir)
			if err != nil {
				t.Fatal(err)
			}
			sites := []site974{
				at974(t, "a.go", a, "trusted", "trusted"),
				at974(t, "a.go", a, "assume true\r\ninhale", "assume"),
				at974(t, "a.go", a, "inhale true", "inhale"),
				at974(t, "a.go", a, "exhale true", "exhale"),
				at974(t, "a.go", a, "assume true;", "assume"),
				at974(t, "a.go", a, "assume true;", "assume"),
				at974(t, "b.go", b, "decreases _", "decreases _"),
			}
			refused974(t, code, sites...)
			if len(code.Errors) != len(sites) {
				t.Errorf("want every actual occurrence and no others: %q", code.Errors)
			}
			wantUnverified := []string{"A", "B"}
			if marked {
				wantUnverified = append(wantUnverified, "Environment")
			}
			if !reflect.DeepEqual(code.Unverified, wantUnverified) || len(code.Functions) != 0 {
				t.Errorf("package refusal lost unverified functions: %+v", code)
			}
			noDocker974(t, log)
			// Repeating the scan must preserve the ordering of diagnostics.
			again, err := (verify.Go{GobraImage: "assumptions974-gobra"}).Verify(t.Context(), dir)
			if err != nil || !reflect.DeepEqual(again, code) {
				t.Errorf("nondeterministic refusal: %+v, %v; first %+v", again, err, code)
			}
		})
	}
	t.Run("ordinary text is not proof syntax", func(t *testing.T) {
		resetDocker974(t, log)
		dir := t.TempDir()
		src := "// +gobra\npackage p\n" +
			"// trusted assume inhale exhale import axiom decreases _\n" +
			"/* trusted assume inhale exhale import axiom decreases _ */\n" +
			"const text = \"trusted assume inhale exhale import axiom decreases _\"\n" +
			"const raw = `assume true; inhale true; exhale true`\n" +
			"// @ decreases\n// @ pure\nfunc assumed() bool { return true }\n" +
			"func trustedHelper() {}\n"
		write974(t, filepath.Join(dir, "core.go"), src)
		write974(t, filepath.Join(dir, "environment.go"), "package p\n// @ trusted\nfunc Environment() {}\n")
		code, err := (verify.Go{GobraImage: "assumptions974-gobra"}).Verify(t.Context(), dir)
		if err != nil || code == nil || !code.Passed || len(code.Errors) != 0 ||
			!reflect.DeepEqual(code.Functions, []string{"assumed", "trustedHelper"}) ||
			!reflect.DeepEqual(code.Unverified, []string{"Environment"}) {
			t.Fatalf("ordinary text or unselected source was treated as an assumption: %+v, %v", code, err)
		}
	})
}

func Test974NaginiAssumptionsFailCodeBeforeDocker(t *testing.T) {
	log := docker974(t)
	for _, tc := range []struct{ name, addition, needle, form string }{
		{"Assume", "def probe974() -> None:\n    Assume(True)\n", "Assume(True)", "Assume"},
		{"Inhale", "def probe974() -> None:\n    Inhale(True)\n", "Inhale(True)", "Inhale"},
		{"Exhale", "def probe974() -> None:\n    Exhale(True)\n", "Exhale(True)", "Exhale"},
		{"ContractOnly", "@ContractOnly\ndef probe974() -> None:\n    pass\n", "@ContractOnly", "ContractOnly"},
		{"abstractmethod", "from abc import abstractmethod\nclass Probe974:\n    @abstractmethod\n    def step(self) -> None:\n        pass\n", "@abstractmethod", "abstractmethod"},
		{"unmeasured Pure", "@Pure\ndef probe974() -> int:\n    return 1\n", "@Pure", "Pure"},
		{"None measure", "@Pure\ndef probe974() -> int:\n    Decreases(None)\n    return 1\n", "@Pure", "Pure"},
		{"nested measure", "@Pure\ndef probe974() -> int:\n    if False:\n        Decreases(0)\n    return 1\n", "@Pure", "Pure"},
		{"qualified call", "import nagini_contracts.contracts as c974\ndef probe974() -> None:\n    c974.Assume(True)\n", "c974.Assume(True)", "Assume"},
		{"aliased call", "from nagini_contracts.contracts import Assume as fact974\ndef probe974() -> None:\n    fact974(True)\n", "fact974(True)", "Assume"},
		{"aliased decorator", "from nagini_contracts.contracts import ContractOnly as opaque974\n@opaque974\ndef probe974() -> None:\n    pass\n", "@opaque974", "ContractOnly"},
		{"aliased Pure", "from nagini_contracts.contracts import Pure as pure974\n@pure974\ndef probe974() -> int:\n    return 1\n", "@pure974", "Pure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetDocker974(t, log)
			dir, file, src := example974(t, true)
			src += "\n\n" + tc.addition
			write974(t, filepath.Join(dir, file), src)
			code, err := (verify.Python{}).Verify(t.Context(), dir)
			if err != nil {
				t.Fatalf("expected a failed Code result, not a gate error: %v", err)
			}
			refused974(t, code, at974(t, file, src, tc.needle, tc.form))
			if len(code.Functions) != 0 || len(code.Contracts) != 0 || !slices.Contains(code.Unverified, "tm_commit") {
				t.Errorf("refused file retained proof evidence: %+v", code)
			}
			noDocker974(t, log)
		})
	}
	t.Run("measured pure function", func(t *testing.T) {
		resetDocker974(t, log)
		dir := t.TempDir()
		write974(t, filepath.Join(dir, "core.py"), "# +nagini\nfrom nagini_contracts.contracts import *\n@Pure\ndef value() -> int:\n    Decreases(0)\n    return 1\n")
		code, err := (verify.Python{}).Verify(t.Context(), dir)
		if err != nil || code == nil || !code.Passed || len(code.Errors) != 0 || !slices.Contains(code.Functions, "value") {
			t.Fatalf("a direct unconditional measure was refused: %+v, %v", code, err)
		}
		if !strings.Contains(read974(t, log), "run core.py") {
			t.Fatal("the measured function never reached the prover")
		}
	})
}

func Test974NaginiReportsEverySiteAndKeepsIndependentEvidence(t *testing.T) {
	log := docker974(t)
	t.Run("all scopes and independent files", func(t *testing.T) {
		resetDocker974(t, log)
		dir := t.TempDir()
		src := "# +nagini\nfrom nagini_contracts.contracts import *\n" +
			"raise RuntimeError('the syntax reader must never execute this file')\n" +
			"Assume(True)\n" +
			"class Box:\n    Inhale(True)\n    def step(self) -> None:\n        Exhale(True)\n" +
			"def outer() -> None:\n    def nested() -> None:\n        Assume(\n            True\n        )\n" +
			"    if False:\n        Inhale(True); Exhale(True)\n    Assume(True); Assume(True)\n"
		src = strings.ReplaceAll(src, "\n", "\r\n")
		write974(t, filepath.Join(dir, "bad.py"), src)
		write974(t, filepath.Join(dir, "good.py"), "# +nagini\nfrom nagini_contracts.contracts import *\n# Assume Inhale Exhale ContractOnly Pure abstractmethod\nTEXT = 'Assume(False); Inhale(False); Exhale(False)'\ndef good() -> int:\n    Ensures(Result() == 1)\n    return 1\n")
		write974(t, filepath.Join(dir, "plain.py"), "def environment():\n    Assume(False)\n")
		write974(t, filepath.Join(dir, "test_ignored.py"), "# +nagini\ndef helper():\n    Inhale(False)\n")
		code, err := (verify.Python{}).Verify(t.Context(), dir)
		if err != nil {
			t.Fatalf("source scanning executed or could not read the marked file: %v", err)
		}
		sites := []site974{
			{"bad.py", 4, "Assume"}, {"bad.py", 6, "Inhale"}, {"bad.py", 8, "Exhale"},
			{"bad.py", 11, "Assume"}, {"bad.py", 15, "Inhale"}, {"bad.py", 15, "Exhale"},
			{"bad.py", 16, "Assume"}, {"bad.py", 16, "Assume"},
		}
		refused974(t, code, sites...)
		if len(code.Errors) != len(sites) || !reflect.DeepEqual(code.Functions, []string{"good"}) ||
			!reflect.DeepEqual(code.Contracts, []string{"good"}) ||
			!reflect.DeepEqual(code.Unverified, []string{"Box.step", "outer", "environment"}) {
			t.Errorf("refusal lost an occurrence, polluted clean code, or discarded independent evidence: %+v", code)
		}
		calls := read974(t, log)
		if strings.Count(calls, "run ") != 1 || !strings.Contains(calls, "run good.py") || strings.Contains(calls, "bad.py") {
			t.Errorf("prover inputs were not confined to the independent clean file: %s", calls)
		}
		resetDocker974(t, log)
		again, err := (verify.Python{}).Verify(t.Context(), dir)
		if err != nil || !reflect.DeepEqual(again, code) {
			t.Errorf("nondeterministic Python refusal: %+v, %v; first %+v", again, err, code)
		}
	})
	t.Run("unchanged clean example", func(t *testing.T) {
		resetDocker974(t, log)
		dir, _, _ := example974(t, true)
		functions := []string{"State.__init__", "all_prepared", "tm_rcv_prepared", "tm_commit", "tm_abort",
			"rm_prepare", "rm_choose_to_abort", "rm_rcv_commit_msg", "rm_rcv_abort_msg"}
		want := &verify.Code{Verifier: "Nagini", Passed: true, Functions: functions, Contracts: functions,
			Unverified: []string{"core", "read", "initial", "index", "take_tm_commit", "take_tm_abort", "take_tm_rcv_prepared",
				"take_rm_prepare", "take_rm_choose_to_abort", "take_rm_rcv_commit_msg", "take_rm_rcv_abort_msg", "steps", "abstract"}}
		got, err := (verify.Python{}).Verify(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		sameClean974(t, got, want)
		if calls := read974(t, log); strings.Count(calls, "run ") != 1 || !strings.Contains(calls, "run core.py") {
			t.Fatalf("clean core's prover invocation changed: %s", calls)
		}
	})
}
