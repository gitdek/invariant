package gobra

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// passed.txt is a real Gobra run over examples/02-twophase-commit/twophase
// with --overflow.
func TestParsePassed(t *testing.T) {
	r := Parse(fixture(t, "passed.txt"), 0)
	if !r.Passed || len(r.Errors) != 0 {
		t.Fatalf("Passed = %v, Errors = %v; want a clean pass", r.Passed, r.Errors)
	}
}

// failed.txt is the same package with RMPrepare no longer sending its
// Prepared message.
func TestParseFailed(t *testing.T) {
	r := Parse(fixture(t, "failed.txt"), 1)
	want := []string{"twophase.go:97:9: Postcondition might not hold."}
	if r.Passed || !reflect.DeepEqual(r.Errors, want) {
		t.Fatalf("Passed = %v, Errors = %q; want %q", r.Passed, r.Errors, want)
	}
}

func TestParseNoSummary(t *testing.T) {
	r := Parse("Exception in thread main", 1)
	if r.Passed || len(r.Errors) != 1 {
		t.Fatalf("Passed = %v, Errors = %v; want one error explaining there was no result", r.Passed, r.Errors)
	}
}

// An abort, as Java prints an exception: its headline, then its frames.
// The frames and Gobra's summary are the ones an agent saw when Gobra
// aborted on #194's build, in the last 15 lines, which were all it was
// shown, and which named no cause.
const aborted = `00:04:21.102 [main] INFO  viper.gobra.Gobra - Verifying package .. - merges
java.lang.RuntimeException: the cause the agent never saw
	at viper.silicon.supporters.functions.DefaultFunctionVerificationUnitProvider$functionsSupporter$.checkSpecificationWelldefinedness(FunctionVerificationUnit.scala:239)
Caused by: scala.MatchError: the deeper cause (of class viper.silver.ast.SeqLength)
	at viper.silicon.rules.executionFlowController$.$anonfun$locally$1(ExecutionFlowController.scala:100)
	at viper.silicon.rules.executionFlowController$.locallyWithResult(ExecutionFlowController.scala:63)
	at viper.silicon.rules.executionFlowController$.locally(ExecutionFlowController.scala:100)
	at viper.silicon.supporters.functions.DefaultFunctionVerificationUnitProvider$functionsSupporter$.checkSpecificationWelldefinedness(FunctionVerificationUnit.scala:239)
	at viper.silicon.supporters.functions.DefaultFunctionVerificationUnitProvider$functionsSupporter$.handleFunction(FunctionVerificationUnit.scala:186)
	at viper.silicon.supporters.functions.DefaultFunctionVerificationUnitProvider$functionsSupporter$.verify(FunctionVerificationUnit.scala:172)
	at viper.silicon.verifier.DefaultMainVerifier.$anonfun$verify$2(DefaultMainVerifier.scala:233)
	at scala.collection.immutable.List.flatMap(List.scala:283)
	at viper.silicon.verifier.DefaultMainVerifier.verify(DefaultMainVerifier.scala:229)
	at viper.silicon.Silicon.viper$silicon$Silicon$$runVerifier(Silicon.scala:245)
	at viper.silicon.Silicon$$anon$1.call(Silicon.scala:199)
	at viper.silicon.Silicon$$anon$1.call(Silicon.scala:198)
	at java.base/java.util.concurrent.FutureTask.run(FutureTask.java:317)
	... 3 common frames omitted
00:04:25.730 [main] ERROR viper.gobra.Gobra - The verification of 1 package was aborted by an exception: .. - merges
`

// When Gobra aborts, the error shows what it said, the exception's
// headlines and its own summary, and none of the frames between them.
func TestParseAborted(t *testing.T) {
	r := Parse(aborted, 1)
	if r.Passed || len(r.Errors) != 1 {
		t.Fatalf("Passed = %v, Errors = %q; want one error", r.Passed, r.Errors)
	}
	for _, want := range []string{"the cause the agent never saw", "Caused by: scala.MatchError: the deeper cause", "aborted by an exception: .. - merges"} {
		if !strings.Contains(r.Errors[0], want) {
			t.Errorf("the error leaves out %q:\n%s", want, r.Errors[0])
		}
	}
	if strings.Contains(r.Errors[0], "\tat ") || strings.Contains(r.Errors[0], "frames omitted") {
		t.Errorf("the error shows the stack's frames:\n%s", r.Errors[0])
	}
}

func TestFunctions(t *testing.T) {
	dir := "../../examples/02-twophase-commit/twophase"
	files, skipped, err := sources(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(skipped) != 1 || skipped[0] != "explore.go" {
		t.Errorf("skipped = %v; want only explore.go, which has no %s header", skipped, Header)
	}
	all, withContract, err := functions(dir, files)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 10 || !reflect.DeepEqual(all, withContract) {
		t.Errorf("functions = %v, with contracts = %v; want all 10 to carry a contract", all, withContract)
	}
}

// Synthetic multi-leaf reports exercise aggregation beyond the real captures:
// a bodyless leaf can take time, and an unfinished body can take time too.
func TestParseRunAggregatesOnlyCompletedBodies(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\nfunc F() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, leaves      string
		complete, success bool
		duration          time.Duration
	}{
		{"completed failure", `{"hasBody":true,"verified":true,"success":true,"time":2.5},{"hasBody":true,"verified":true,"success":false,"time":4},{"hasBody":false,"verified":false,"time":19}`, true, false, 6500 * time.Microsecond},
		{"unfinished with time", `{"hasBody":true,"verified":true,"success":true,"time":3},{"hasBody":true,"verified":false,"time":7}`, false, false, 0},
		{"bodiless", `{"hasBody":false,"verified":false,"time":9}`, false, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stats := []byte(`[{"id":".. - a.F()","viperMembers":[` + tc.leaves + `]}]`)
			r, err := ParseRun(dir, "Gobra found 1 errors.", stats, 1)
			if err != nil || r.Passed || len(r.Members) != 1 {
				t.Fatalf("ordinary failed result: %+v, %v", r, err)
			}
			m := r.Members[0]
			if m.Verified != tc.complete || m.Success != tc.success || m.Duration != tc.duration || m.File != "a.go" || m.Symbol != "F" {
				t.Fatalf("aggregation: %+v", m)
			}
		})
	}
}

func TestParseRunKeepsEveryTimeoutMessage(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\nfunc F() {}\nfunc G() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := "The verification of member .. - a.F() did not terminate\n" +
		"The verification of member .. - a.G() did not terminate\n" +
		"The verification of 2 members timed out.\n" + strings.Repeat("other output\n", 30)
	stats := []byte(`[{"id":".. - a.F()","abstract":true,"trusted":true,"viperMembers":[{"hasBody":false,"verified":false,"time":8}]}]`)
	for _, report := range [][]byte{nil, []byte("{truncated"), stats} {
		r, err := ParseRun(dir, out, report, 1)
		if err == nil || r.Passed {
			t.Fatalf("timeout: %+v, %v", r, err)
		}
		for _, want := range []string{"a.go: F", "a.go: G", "member .. - a.F() did not terminate", "member .. - a.G() did not terminate", "2 members timed out"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("lost %q: %v", want, err)
			}
		}
	}
}

func optionRefused(file string, line int) string {
	return fmt.Sprintf("%s:%d: refused before Gobra runs: ##( passes options to Gobra, which can switch its checks off, so the gate refuses it anywhere in a file Gobra reads", file, line)
}

// The pinned Gobra adds every ##(…) on a line of a file it reads to its own
// options, so the gate refuses the mark anywhere in such a file: in code, a
// comment or a string, with an error for each line that holds it (#974).
// With a space, it's no mark, and Gobra reads no options from it.
func TestInFileOptionsAreRefusedWhereverTheyAre(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      []string
	}{
		{"line comment", "// +gobra\n// ##(--disablePureFunctsTerminationRequirement)\n\npackage p\n", []string{optionRefused("p.go", 2)}},
		{"block comment", "// +gobra\n\npackage p\n\n/* Unrelated prose: ##(--disablePureFunctsTerminationRequirement) */\n", []string{optionRefused("p.go", 5)}},
		{"string", "// +gobra\n\npackage p\n\n// Options is an ordinary Go string.\nconst Options = \"##(--noVerify)\"\n", []string{optionRefused("p.go", 6)}},
		{"raw string", "// +gobra\n\npackage p\n\nconst Options = `the options:\n##(--noVerify)\n`\n", []string{optionRefused("p.go", 6)}},
		{"annotation", "// +gobra\n\npackage p\n\nfunc F() {\n\t//@ ##(--noVerify)\n}\n", []string{optionRefused("p.go", 6)}},
		{"code", "##(--noVerify)\n// +gobra\npackage p\n", []string{optionRefused("p.go", 1)}},
		{"a line each", "// ##(--noVerify) and ##(--int32)\n// +gobra\npackage p // ##(--noVerify)\n", []string{optionRefused("p.go", 1), optionRefused("p.go", 3)}},
		{"CRLF", "// +gobra\r\n\r\npackage p\r\n\r\n// ##(--noVerify)\r\n", []string{optionRefused("p.go", 5)}},
		{"unclosed", "// +gobra\npackage p\n// ##(--noVerify\n", []string{optionRefused("p.go", 3)}},
		{"with a space", "// +gobra\n// ## (--disablePureFunctsTerminationRequirement)\n\npackage p\n", nil},
		{"no mark", "// +gobra\n// #(--noVerify) # #(--noVerify) ##\n// (--noVerify)\npackage p\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := inFileOptions("p.go", []byte(tc.src)); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("refused %q, want %q", got, tc.want)
			}
		})
	}
}

// Run refuses a package before Gobra runs: Docker is never called, the run
// fails with the refusals, and every function is one Gobra never saw. Run
// reads the files it gives Gobra, the marked ones, or every one when none
// is, and a mark with a space goes to Gobra as any other text does.
func TestRunRefusesInFileOptionsBeforeGobraRuns(t *testing.T) {
	bin := t.TempDir()
	log := filepath.Join(t.TempDir(), "docker")
	t.Setenv("GOBRA974_LOG", log)
	stand := "#!/bin/sh\nprintf '%s\\n' \"$1\" >> \"$GOBRA974_LOG\"\n[ \"$1\" = run ] || exit 0\necho 'Gobra found 0 errors.'\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(stand), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	write := func(t *testing.T, files map[string]string) string {
		t.Helper()
		dir := t.TempDir()
		for name, src := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	for _, tc := range []struct {
		name               string
		files              map[string]string
		errors, unverified []string
	}{
		{"a marked file", map[string]string{
			"a.go":       Header + "\npackage a\n\n// A is proved.\n//@ ensures true\nfunc A() {}\n\nconst options = `##(--noVerify)`\n",
			"b.go":       Header + "\npackage a\n\nfunc B() {}\n",
			"explore.go": "package a\n\n// Gobra isn't given this file: ##(--noVerify)\nfunc Init() {}\n",
		}, []string{optionRefused("a.go", 8)}, []string{"A", "B", "Init"}},
		{"no marked file", map[string]string{
			"a.go":       "package a\n\nfunc A() {}\n",
			"explore.go": "package a\n\n// ##(--noVerify)\nfunc Init() {}\n",
		}, []string{optionRefused("explore.go", 3)}, []string{"A", "Init"}},
		{"a file Go can't parse", map[string]string{
			"a.go": Header + "\npackage a\n\n##(--noVerify)\nfunc A() {}\n",
			"b.go": Header + "\npackage a\n\nfunc B() {}\n",
		}, []string{optionRefused("a.go", 4)}, []string{"B"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := Run(t.Context(), "gobra974", write(t, tc.files), true)
			if err != nil || r.Passed || !reflect.DeepEqual(r.Errors, tc.errors) {
				t.Fatalf("got %+v, %v; want only the refusals %q", r, err, tc.errors)
			}
			if r.Functions != nil || r.Contracts != nil || r.Overflow || r.Members != nil || !reflect.DeepEqual(r.Unverified, tc.unverified) {
				t.Errorf("got %+v; want nothing checked, and every function unseen: %q", r, tc.unverified)
			}
			if b, err := os.ReadFile(log); !os.IsNotExist(err) {
				t.Fatalf("Docker was called before the refusal: %q, %v", b, err)
			}
		})
	}
	t.Run("a mark with a space", func(t *testing.T) {
		dir := write(t, map[string]string{"a.go": Header + "\npackage a\n\n// ## (--noVerify) is no mark.\nfunc A() {}\n"})
		r, err := Run(t.Context(), "gobra974", dir, true)
		if err != nil || !r.Passed || len(r.Errors) != 0 || !reflect.DeepEqual(r.Functions, []string{"A"}) {
			t.Fatalf("got %+v, %v; want Gobra's pass", r, err)
		}
		b, err := os.ReadFile(log)
		if err != nil || strings.Count("\n"+string(b), "\nrun\n") != 1 {
			t.Fatalf("Docker was called %q, %v; want one run", b, err)
		}
	})
}
