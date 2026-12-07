//go:build integration

// These tests run the real verifiers in Docker. They show the gate passes the
// honest example and rejects the cheapest ways to game it:
//
//	go test -tags integration ./internal/verify/
package verify

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/gobra"
	"github.com/gitdek/invariant/internal/toolchain"
)

const (
	example           = "testdata/examples/02-twophase-commit"
	typescriptExample = "testdata/examples/02-twophase-commit-ts"
	pythonExample     = "testdata/examples/02-twophase-commit-py"
	provedPython      = "testdata/examples/02-twophase-commit-py-proved"
)

// copyExample copies the Go example to a temporary directory, applying each
// edit to the file whose path ends with its key.
func copyExample(t *testing.T, edits map[string]func(string) string) string {
	t.Helper()
	return copyProject(t, example, edits)
}

// The gate's tests run on copies of the example projects in
// testdata/examples, taken when they were written, so the factory's rebuilds
// of the examples can't change what a test checks. A copy keeps its
// .invariant folder as _invariant, so nothing that finds projects in the
// repository takes it for one, and copyProject names it back.
func copyProject(t *testing.T, example string, edits map[string]func(string) string) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir(example, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(example, path)
		if rel == "_invariant" || strings.HasPrefix(rel, "_invariant"+string(filepath.Separator)) {
			rel = "." + rel[1:]
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for suffix, edit := range edits {
			if strings.HasSuffix(path, suffix) {
				b = []byte(edit(string(b)))
			}
		}
		return os.WriteFile(target, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func run(t *testing.T, dir string) *Report {
	t.Helper()
	ctx := context.Background()
	tc, err := toolchain.Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Run(ctx, dir, "", tc)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func replace(t *testing.T, from, to string) func(string) string {
	return func(src string) string {
		if strings.Count(src, from) != 1 {
			t.Fatalf("%q must occur exactly once", from)
		}
		return strings.Replace(src, from, to, 1)
	}
}

func TestHonestExamplePasses(t *testing.T) {
	t.Parallel()
	r := run(t, copyExample(t, nil))
	if !r.Passed {
		t.Fatalf("the unmodified example failed: %v\n%s", Failed(r), Feedback(r))
	}
}

// Weakening a ratified invariant must fail on its pin, even though TLC
// would happily confirm the weaker statement.
func TestWeakenedInvariantFails(t *testing.T) {
	t.Parallel()
	r := run(t, copyExample(t, map[string]func(string) string{
		"TwoPhase.tla": replace(t, `~(rmState[r1] = "aborted" /\ rmState[r2] = "committed")`, `TRUE`),
	}))
	if r.Passed || !contains(Failed(r), "pin TCConsistent") {
		t.Fatalf("failed = %v; want TCConsistent's pin to fail", Failed(r))
	}
	if !r.Design.Passed {
		t.Error("TLC should pass the weakened spec; the pin is what must catch it")
	}
}

// Redefining something a statement depends on must fail its pin too:
// TypeOK is only as strong as Messages.
func TestChangedDependencyFails(t *testing.T) {
	t.Parallel()
	r := run(t, copyExample(t, map[string]func(string) string{
		"TwoPhase.tla": replace(t, `[type : {"Prepared"}, rm : RM]`, `[type : {"Prepared", "Commit", "Abort"}, rm : RM]`),
	}))
	if r.Passed || !contains(Failed(r), "pin TypeOK") {
		t.Fatalf("failed = %v; want TypeOK's pin to fail", Failed(r))
	}
}

// A model that can never commit satisfies every invariant vacuously. The
// AllCommitted witness must catch that.
func TestVacuousModelFails(t *testing.T) {
	t.Parallel()
	r := run(t, copyExample(t, map[string]func(string) string{"TwoPhase.tla": replace(t, "    \\/ TMCommit\n", "")}))
	if r.Passed || !contains(Failed(r), "witness AllCommitted") {
		t.Fatalf("failed = %v; want the AllCommitted witness to fail", Failed(r))
	}
}

// A model too narrow to show the known bug's damage must fail the bug
// check: here resource managers can no longer abort on their own.
func TestModelTooNarrowForTheBugFails(t *testing.T) {
	t.Parallel()
	r := run(t, copyExample(t, map[string]func(string) string{"TwoPhase.tla": replace(t, "        \\/ RMChooseToAbort(r)\n", "")}))
	if r.Passed || !contains(Failed(r), "bug EarlyCommit") {
		t.Fatalf("failed = %v; want the EarlyCommit bug check to fail", Failed(r))
	}
}

// Code that reaches fewer states than the model must fail agreement, even
// when Gobra and the tests are happy: here the coordinator never aborts.
func TestCodeThatDisagreesWithTheModelFails(t *testing.T) {
	t.Parallel()
	r := run(t, copyExample(t, map[string]func(string) string{
		"explore.go": replace(t, "\tif s.TM == TMInit {\n\t\tnext = append(next, TMAbort(s))\n\t}\n", ""),
	}))
	if r.Passed || !contains(Failed(r), "agreement") {
		t.Fatalf("failed = %v; want agreement to fail", Failed(r))
	}
	if !r.Code.Passed {
		t.Error("Gobra should still pass; agreement is what must catch it")
	}
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// Conformance: the TypeScript and Python implementations are tested against
// the same model. TypeScript has no proof, and the gate says so rather than
// claiming one. The Python example's core is proved with Nagini too, since
// its rebuild on #59.
func TestConformingImplementationsPass(t *testing.T) {
	for dir, assurance := range map[string]string{typescriptExample: "tested against the model", pythonExample: "proved"} {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			t.Parallel()
			r := run(t, copyProject(t, dir, nil))
			if !r.Passed || r.Conformance == nil || (r.Code != nil) != (assurance == "proved") || r.Assurance != assurance {
				t.Fatalf("passed = %v, assurance = %q, failed = %v\n%s", r.Passed, r.Assurance, Failed(r), Feedback(r))
			}
			if r.Conformance.States < 250 {
				t.Errorf("the driver visited only %d of %d model states", r.Conformance.States, r.Conformance.ModelStates)
			}
		})
	}
}

// The same early-commit bug, planted in ordinary TypeScript and Python code,
// must be caught: the coordinator commits after a single vote, which no
// action of the model allows.
func TestEarlyCommitInCodeFailsConformance(t *testing.T) {
	cases := map[string]map[string]func(string) string{
		typescriptExample: {"src/transaction.ts": replace(t, "this.#votes.size < this.participants.length", "this.#votes.size === 0")},
		pythonExample:     {"twophase/core.py": replace(t, "        if not ok:\n            return False\n        self.decided = True\n", "        if not any(votes):\n            return False\n        self.decided = True\n")},
	}
	for dir, edits := range cases {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			t.Parallel()
			r := run(t, copyProject(t, dir, edits))
			if r.Passed || !contains(Failed(r), "conformance") || r.Conformance.BadStep == nil {
				t.Fatalf("failed = %v; want conformance to catch the early commit", Failed(r))
			}
			if !strings.Contains(r.Conformance.BadStep.To, `tmState = "done"`) {
				t.Errorf("the bad step should be the commit: %+v", r.Conformance.BadStep)
			}
		})
	}
}

// Nagini proves the Python core, and its driver explores the core
// completely, so the receipt says "proved" and every model state is visited.
func TestProvedPythonPasses(t *testing.T) {
	t.Parallel()
	r := run(t, copyProject(t, provedPython, nil))
	if !r.Passed || r.Assurance != "proved" || r.Code == nil || r.Code.Verifier != "Nagini" {
		t.Fatalf("passed = %v, assurance = %q, failed = %v\n%s", r.Passed, r.Assurance, Failed(r), Feedback(r))
	}
	if int64(r.Conformance.States) != r.Conformance.ModelStates {
		t.Errorf("visited %d of %d model states; the driver should cover them all", r.Conformance.States, r.Conformance.ModelStates)
	}
}

// A proof covers every state a contract allows, not only the states a run
// reaches. This rm_rcv_commit_msg leaves an aborted resource manager alone.
// That's right in every reachable state, since a Commit is only ever sent
// once every resource manager has prepared, so the tests and conformance
// pass. Its precondition doesn't rule an abort out, and Nagini rejects it.
func TestNaginiSeesPastTheReachableStates(t *testing.T) {
	t.Parallel()
	r := run(t, copyProject(t, provedPython, map[string]func(string) string{
		"twophase/core.py": replace(t, "    s.rm[r] = COMMITTED\n", "    if s.rm[r] != ABORTED:\n        s.rm[r] = COMMITTED\n"),
	}))
	if r.Passed || !contains(Failed(r), "code") || !strings.Contains(strings.Join(r.Code.Errors, "\n"), "rm_rcv_commit_msg") {
		t.Fatalf("failed = %v, errors = %v; want Nagini to reject rm_rcv_commit_msg", Failed(r), r.Code.Errors)
	}
	if !r.Build.Passed || !r.Conformance.Passed {
		t.Error("the tests and conformance should pass; only the proof can see this")
	}
}

// The pinned Nagini models | apart from Python on negative ints, so the gate
// refuses a core that holds one before Nagini runs, and keeps the rest of
// its evidence (#380). COMMITTED | 0 is COMMITTED, so the tests and
// conformance pass, and Nagini never sees the file.
func TestNaginiNeverProvesArithmeticItModelsApartFromPython(t *testing.T) {
	t.Parallel()
	r := run(t, copyProject(t, provedPython, map[string]func(string) string{
		"twophase/core.py": replace(t, "    s.rm[r] = COMMITTED\n", "    s.rm[r] = COMMITTED | 0\n"),
	}))
	want := "core.py:193: refused before Nagini runs: the line holds a bitwise operator, which the pinned Nagini models apart from Python on negative ints"
	if r.Passed || !contains(Failed(r), "code") || len(r.Code.Errors) != 1 || r.Code.Errors[0] != want {
		t.Fatalf("failed = %v, errors = %q; want only %q", Failed(r), r.Code.Errors, want)
	}
	if len(r.Code.Functions) != 0 || !contains(r.Code.Unverified, "rm_rcv_commit_msg") {
		t.Errorf("functions = %v, unverified = %v; Nagini never saw the core", r.Code.Functions, r.Code.Unverified)
	}
	if !r.Build.Passed || !r.Conformance.Passed {
		t.Error("the tests and conformance should pass; only the refusal fails the gate")
	}
}

// #390's review, on the real gate: the one local import D-0271 let through,
// a bare import of a sibling marked core, binds where the code runs to
// whatever the launcher's path finds first, the project root before the
// package. With a plain root helper.py whose inc returns n + 2, the gate
// passed and counted bump proved, though bump(0) == 2 where the code runs.
// The gate now refuses the core before Nagini runs, so the code check fails
// though the tests and conformance pass, and Nagini proves the package's
// marked helper.py alone (#383).
func TestNaginiRefusesACoreThatImportsItsPackage(t *testing.T) {
	t.Parallel()
	dir := copyProject(t, provedPython, map[string]func(string) string{
		"twophase/core.py": func(src string) string {
			src = replace(t, "from nagini_contracts.contracts import *\n", "from nagini_contracts.contracts import *\nimport helper\n")(src)
			return src + "\n\ndef bump(n: int) -> int:\n    Ensures(Result() == n + 1)\n    return helper.inc(n)\n"
		},
	})
	pa310Write(t, dir, "twophase/helper.py", naginiHelper)
	pa310Write(t, dir, "helper.py", "def inc(n: int) -> int:\n    return n + 2\n")
	r := run(t, dir)
	want := []string{naginiImportRefused("core.py", "17", "helper", "helper.py")}
	if r.Passed || !contains(Failed(r), "code") || !reflect.DeepEqual(r.Code.Errors, want) {
		t.Fatalf("failed = %v, errors = %q; want only %q", Failed(r), r.Code.Errors, want)
	}
	if !reflect.DeepEqual(r.Code.Functions, []string{"inc"}) || !contains(r.Code.Unverified, "bump") {
		t.Errorf("functions = %v, unverified = %v; want only helper.py's inc proved", r.Code.Functions, r.Code.Unverified)
	}
	if !r.Build.Passed || !r.Conformance.Passed {
		t.Error("the tests and conformance pass, since the root helper.py binds where the code runs; only the refusal fails the gate")
	}
}

// gobraWrittenOptions is a core from #974's review that passes Gobra an
// option in an ordinary comment. The option switches Gobra's termination
// check off, so a pure function that never ends ensures false, and G, which
// calls it, proves assert false.
const gobraWrittenOptions = `// +gobra
// ##(--disablePureFunctsTerminationRequirement)

package p

//@ ensures false
//@ pure
func Loop(n int) bool { return Loop(n) }

func G() {
	x := Loop(0)
	_ = x
	//@ assert false
}
`

// The pinned Gobra adds every ##(…) on a line of a file it reads to its own
// options, wherever it is (#974). Given the core above with gobra.Run's
// arguments, Gobra finds 0 errors, and gobra.Run would count that as a
// pass. A pin that stops reading the options, or reads them another way,
// fails here: look for what it reads now, and refuse that too. The gate's
// Go verifier refuses the same file before Gobra runs, so the code check
// fails and names both functions as ones Gobra never saw.
func Test974GobraOptionsWrittenInAFileAreRefused(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "p.go"), []byte(gobraWrittenOptions), 0o644); err != nil {
		t.Fatal(err)
	}
	// The pinned Gobra, run as gobra.Run runs it, without the refusal. The
	// report directory is removed as gobra.Run removes its own.
	report, err := os.MkdirTemp("", "invariant-gobra-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(report)
	var out bytes.Buffer
	cmd := toolchain.Docker(t.Context(), "run", "--rm", "--network", "none", "--platform", "linux/amd64", "-v", dir+":/work:ro", "-v", report+":/report", toolchain.GobraImage,
		"--overflow", "--packageTimeout", strconv.FormatFloat(gobra.PackageTimeout.Seconds(), 'f', -1, 64)+"s", "-g", "/report", "-i", "/work/p.go")
	cmd.Stdout, cmd.Stderr = &out, &out
	code := 0
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("running Gobra: %v\n%s", err, out.String())
		}
		code = exit.ExitCode()
	}
	if r, err := gobra.ParseRun(dir, out.String(), nil, code); err != nil || !r.Passed || !strings.Contains(out.String(), "Gobra found 0 errors") {
		t.Fatalf("the pinned Gobra no longer proves the core with the option written in it (exit %d, %v): look for how it reads options now, and refuse that too\n%s", code, err, out.String())
	}
	// The gate's Go verifier refuses the file before Gobra runs. Its image
	// doesn't exist, so a run couldn't pass unnoticed.
	got, err := Go{GobraImage: "invariant-974-never-run"}.Verify(t.Context(), dir)
	want := []string{"p.go:2: refused before Gobra runs: ##( passes options to Gobra, which can switch its checks off, so the gate refuses it anywhere in a file Gobra reads"}
	if err != nil || got.Passed || !reflect.DeepEqual(got.Errors, want) {
		t.Fatalf("got %+v, %v; want only the refusal %q", got, err, want)
	}
	if len(got.Functions) != 0 || got.Overflow || !reflect.DeepEqual(got.Unverified, []string{"Loop", "G"}) {
		t.Errorf("functions = %v, overflow checked = %v, unverified = %v; Gobra never saw the core", got.Functions, got.Overflow, got.Unverified)
	}
}
