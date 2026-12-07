package tlc_test

import (
	"fmt"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"
	"time"

	"github.com/gitdek/invariant/internal/tlc"
)

// Both transcripts are real runs of the pinned TLC, in its pinned image, on
// models with a model value named OutOfMemoryError, and both print it on a
// line of its own (#961).
//
// model-value-bug.txt is the gate's check of a known bug: a job's Crash
// step records how a run failed, Failed, which the bounds make the model
// value OutOfMemoryError, and the model prints what each step records with
// PrintT. TLC finds the violation of NeverFailed, as it should.
//
// model-value-operator.txt is a step that gives Naturals' <= the model
// value. TLC's own message prints it on a line of its own, under its code
// for the error, 2266, as #928's check one size larger reads it.
//
// Neither is the JVM running out of memory, so each keeps the result its
// output gives, and earns no memory retry.
func TestModelValueNamedOutOfMemoryErrorIsNotMemory961(t *testing.T) {
	bare := regexp.MustCompile(`(?m)^OutOfMemoryError$`)
	for _, c := range []struct {
		name, file string
		exit       int
		check      func(tlc.Result) bool
	}{
		{"a known bug's violation", "testdata/model-value-bug.txt", 12, func(r tlc.Result) bool {
			return r.Outcome == tlc.Violated && r.Invariant == "NeverFailed" && len(r.Trace) == 2
		}},
		{"an operator given the value", "testdata/model-value-operator.txt", 255, func(r tlc.Result) bool {
			return r.Outcome == tlc.Failed && reflect.DeepEqual(r.Codes, []int{2266, 2103}) && r.ExitCode == 255
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := stall470Read(t, c.file)
			if !bare.MatchString(out) {
				t.Fatal("the transcript must print the model value on a line of its own")
			}
			f := stall470Setup(t, fmt.Sprintf("cat \"$root/transcript\"\nexit %d\n", c.exit))
			tlc552Write(t, filepath.Join(f.root, "transcript"), out)
			b := tlc552Budget(t)
			runner := f.runner(5 * time.Second)
			runner.Budget = b
			r, err := runner.Check(stall470Context(t), f.dir, "Jobs", stall470Config())
			if want := tlc.Parse(out, c.exit); err != nil || !reflect.DeepEqual(r, want) || !c.check(r) {
				t.Fatalf("a model value named OutOfMemoryError was read as memory: got %+v, %v; want %+v", r, err, want)
			}
			if attempts := b.Attempts(); len(attempts) != 1 || attempts[0].Outcome != r.Outcome || attempts[0].MemoryBytes != 2<<30 {
				t.Fatalf("a model value earned a memory retry: %+v", attempts)
			}
			f.events(t, 1, 0)
		})
	}
}
