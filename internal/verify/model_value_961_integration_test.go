//go:build integration

package verify

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/tlc"
	"github.com/gitdek/invariant/internal/toolchain"
)

// #961's own case. A job records how its last run ended, and the bounds make
// Failed, how a run would fail, a model value named OutOfMemoryError. Each
// run prints how it ended with PrintT, so the pinned TLC prints the value on
// a line of its own while it checks the known bug, Crash, which records a
// failed run. That line is the model's, not the JVM running out of memory:
// the bug's check fails as it should, with NeverFailed violated.
const jobs961Model = `---- MODULE Jobs ----
EXTENDS Naturals, TLC
CONSTANT Endings, Failed
VARIABLES last, runs
vars == <<last, runs>>
NeverFailed == Failed \notin last
SomeRun == runs > 0
Run(e) == runs < 2 /\ e # Failed /\ last' = {e} /\ runs' = runs + 1 /\ PrintT(e)
Crash == runs < 2 /\ last' = {Failed} /\ runs' = runs + 1 /\ PrintT(Failed)
Init == last = {} /\ runs = 0
Done == runs = 2 /\ UNCHANGED vars
Next == (\E e \in Endings : Run(e)) \/ Done
Spec == Init /\ [][Next]_vars
====
`

var jobs961Bounds = map[string]string{"Endings": "{ok}", "Failed": "OutOfMemoryError"}

func TestModelValueNamedOutOfMemoryErrorTLC961(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	tc, err := toolchain.Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	specs := filepath.Join(dir, ".invariant", "specs")
	if err := os.MkdirAll(specs, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := project.Manifest{Name: "jobs", Module: ".invariant/specs/Jobs.tla", Code: "jobs", Language: "go"}
	lock := project.Lock{Decision: "a test", Bounds: jobs961Bounds, Statements: []project.Statement{
		{Name: "Spec", Kind: project.Spec, Says: "A job runs at most twice, and records how its last run ended."},
		{Name: "NeverFailed", Kind: project.Invariant, Says: "No run has failed."},
		{Name: "SomeRun", Kind: project.Witness, Says: "A job can run."},
		{Name: "Crash", Kind: project.Bug, Says: "A run fails, and the job records how.", Expect: "NeverFailed"},
	}}
	for file, v := range map[string]any{"invariant.json": manifest, "ratified.lock": lock} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".invariant", file), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(specs, "Jobs.tla"), []byte(jobs961Model), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Pin(); err != nil {
		t.Fatal(err)
	}
	r, err := RunModel(ctx, dir, tc)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Passed || len(r.Bugs) != 1 || !r.Bugs[0].Caught || r.Bugs[0].Outcome != string(tlc.Violated) || r.Bugs[0].Violated != "NeverFailed" || r.Bugs[0].Steps != 1 {
		t.Errorf("a known bug that records a model value named OutOfMemoryError must be caught by NeverFailed: %+v\n%s", r.Bugs, Feedback(r))
	}

	// The pinned TLC prints the value on a line of its own as it checks the
	// bug, so the gate's check above read that line.
	work := t.TempDir()
	for name, body := range map[string]string{
		"Jobs.tla":      jobs961Model,
		"Bug_Crash.tla": "---- MODULE Bug_Crash ----\nEXTENDS Jobs\nInvariant_BuggySpec == Init /\\ [][Next \\/ Crash]_vars\n====\n",
	} {
		if err := os.WriteFile(filepath.Join(work, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runner := tlc.Runner{Image: tc.JavaImage, Jar: tc.TLCJar}
	res, err := runner.Check(ctx, work, "Bug_Crash", tlc.Config{Specification: "Invariant_BuggySpec", Constants: jobs961Bounds, Invariants: []string{"NeverFailed"}})
	if err != nil {
		t.Fatal(err)
	}
	printed := false
	for _, text := range res.Printed {
		printed = printed || slices.Contains(strings.Split(text, "\n"), "OutOfMemoryError")
	}
	if !printed || res.Outcome != tlc.Violated || res.Invariant != "NeverFailed" || res.ExitCode != 12 {
		t.Fatalf("pinned TLC must find NeverFailed violated, printing the value on a line of its own: printed %q, %+v", res.Printed, res)
	}
}
