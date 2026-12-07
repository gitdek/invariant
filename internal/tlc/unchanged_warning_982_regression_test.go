package tlc_test

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// unchangedWarning982 is TLC's message 2143, TLC_UNCHANGED_VARIABLE_CHANGED,
// as the pinned TLC printed it, at class 3, its warning class, for
// factory/protocol as #428 ratified it. TLC prints it when an UNCHANGED
// conjunct meets a variable an earlier conjunct of the same step already
// primed to another value: the conjunct is false, as TLA+ says, so that
// branch adds no step and TLC's counts still match the dump. Graph completion
// refused that complete graph, the comparison baseline of #975's amendment
// draft (#982, D-0530).
func unchangedWarning982(class int, variable string) string {
	return fmt.Sprintf("@!@!@STARTMSG 2143:%d @!@!@\n"+
		"The variable %s was changed while it is specified as UNCHANGED at\n"+
		"line 23, col 24 to line 23, col 29 of module IssueProtocol\n"+
		"@!@!@ENDMSG 2143 @!@!@\n", class, variable)
}

// framedBefore982 puts frame just before the first message whose start is at.
func framedBefore982(t *testing.T, out, at, frame string) string {
	t.Helper()
	i := strings.Index(out, at)
	if i < 0 {
		t.Fatalf("the transcript has no %q", at)
	}
	return out[:i] + frame + out[i:]
}

// TLC prints the warning while it explores steps, after its summary of the
// initial states, and while it computes them, when an initial predicate asks
// whether such a step is ENABLED, as known-bug evaluation writes.
func TestGraphCompletionAcceptsTLCsUnchangedWarning982(t *testing.T) {
	f := graph575Setup(t)
	plain, err := f.runner.DumpGraph(graph575Context(t), f.dir, "Graph575", f.config)
	if err != nil {
		t.Fatal(err)
	}
	valid := graph575Transcript(false)
	warning := unchangedWarning982(3, "source")
	for name, out := range map[string]string{
		"while exploring steps":          framedBefore982(t, valid, "@!@!@STARTMSG 2193:0", warning),
		"while computing initial states": framedBefore982(t, valid, "@!@!@STARTMSG 2190:0", warning),
		"beside initial-state progress":  framedBefore982(t, initProgress594(t, valid), "@!@!@STARTMSG 2190:0", warning),
		"in both places, for two variables": framedBefore982(t,
			framedBefore982(t, valid, "@!@!@STARTMSG 2190:0", warning), "@!@!@STARTMSG 2193:0", unchangedWarning982(3, "follow")),
	} {
		t.Run(name, func(t *testing.T) {
			f := graph575Setup(t)
			graph575Write(t, filepath.Join(f.root, "transcript"), out)
			with, err := f.runner.DumpGraph(graph575Context(t), f.dir, "Graph575", f.config)
			if err != nil {
				t.Fatalf("TLC's UNCHANGED warning failed graph completion: %v", err)
			}
			if !reflect.DeepEqual(with.Run, plain.Run) || with.StateCount != plain.StateCount || with.StepCount != plain.StepCount ||
				!reflect.DeepEqual(with.Graph, plain.Graph) {
				t.Fatalf("the warning changed the evidence: %+v, want %+v", with, plain)
			}
		})
	}
}

// Only that warning, at its warning class, while TLC evaluates the
// specification, is admitted. Every other warning, class and place still
// returns no graph.
func TestGraphCompletionRefusesOtherWarnings982(t *testing.T) {
	valid := graph575Transcript(false)
	warning := unchangedWarning982(3, "source")
	// TLC_EXCEPT_APPLIED_TO_UNKNOWN_FIELD, another warning TLC prints at class 3.
	except := "@!@!@STARTMSG 2144:3 @!@!@\nThe EXCEPT was applied to non-existing fields of the value at\nline 9, col 1 to line 9, col 20 of module Graph575\n@!@!@ENDMSG 2144 @!@!@\n"
	for name, out := range map[string]string{
		"the warning at error class":       framedBefore982(t, valid, "@!@!@STARTMSG 2193:0", unchangedWarning982(1, "source")),
		"the warning at no class":          framedBefore982(t, valid, "@!@!@STARTMSG 2193:0", unchangedWarning982(0, "source")),
		"another warning":                  framedBefore982(t, valid, "@!@!@STARTMSG 2193:0", except),
		"another warning at initial":       framedBefore982(t, valid, "@!@!@STARTMSG 2190:0", except),
		"success at warning class":         strings.Replace(valid, "STARTMSG 2193:0", "STARTMSG 2193:3", 1),
		"the warning before a version":     warning + valid,
		"the warning after success":        framedBefore982(t, valid, "@!@!@STARTMSG 2199:0", warning),
		"the warning after the statistics": framedBefore982(t, valid, "@!@!@STARTMSG 2194:0", warning),
		"the warning after the depth":      framedBefore982(t, valid, "@!@!@STARTMSG 2186:0", warning),
		"the warning after finishing":      valid + warning,
	} {
		t.Run(name, func(t *testing.T) {
			f := graph575Setup(t)
			graph575Write(t, filepath.Join(f.root, "transcript"), out)
			g, err := f.runner.DumpGraph(graph575Context(t), f.dir, "Graph575", f.config)
			if err == nil || g != nil {
				t.Fatalf("an unadmitted message supplied graph evidence: %+v, %v", g, err)
			}
			if !strings.Contains(err.Error(), "incomplete or inconsistent TLC completion evidence") {
				t.Fatalf("graph completion didn't refuse it: %v", err)
			}
		})
	}
}
