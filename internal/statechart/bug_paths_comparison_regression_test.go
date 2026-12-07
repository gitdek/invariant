package statechart_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/tla"
	"github.com/gitdek/invariant/internal/tlc"
)

// bug669ComparisonSnapshot is one side of an amendment of a model with a known
// bug: both the ratified baseline and the proposal carry a checked path for it.
func bug669ComparisonSnapshot(t *testing.T, n int, name string) statechart.ComparisonSnapshot {
	t.Helper()
	model := fmt.Sprintf("---- MODULE Compare669 ----\nEXTENDS Naturals\nCONSTANT Limit\nVARIABLE n\nvars == <<n>>\nInit == n = 0\nAdvance == /\\ n = 0 /\\ n' = %d\nReset == /\\ n = %d /\\ n' = 0\nPoll == /\\ n = %d /\\ UNCHANGED n\nNext == Advance \\/ Reset \\/ Poll\nSpec == Init /\\ [][Next]_vars\nSafe == n <= Limit\nBad == n = %d /\\ n' = Limit + 1\n====\n", n, n, n, n)
	lock := project.Lock{Bounds: map[string]string{"Limit": "2"}, Statements: []project.Statement{
		{Name: "Spec", Kind: project.Spec, Says: "Advance, reset or poll."},
		{Name: "Safe", Kind: project.Invariant, Says: "The count stays within its limit."},
		{Name: "Bad", Kind: project.Bug, Says: "Jump past the limit.", Expect: "Safe"},
	}}
	for i := range lock.Statements {
		pin, err := tla.PinHash(model, lock.Statements[i].Name, project.Model)
		if err != nil {
			t.Fatal(err)
		}
		lock.Statements[i].SHA256 = pin
	}
	id := fmt.Sprint(n)
	g := tlc.GraphResult{Module: "Compare669", Config: tlc.Config{Specification: "Spec", Constants: lock.Bounds, Invariants: []string{"Safe"}}, Tool: tlc.GraphTool{Image: "java@sha256:" + strings.Repeat("a", 64), JarSHA256: strings.Repeat("b", 64)}, Run: tlc.Result{Outcome: tlc.Passed, Version: "TLC fixture", DistinctStates: 2, StatesGenerated: 4, Depth: 2}, StateCount: 2, StepCount: 3,
		Graph: tlc.Graph{States: []tlc.GraphState{{ID: "0", Label: "n = 0", Values: map[string]string{"n": "0"}}, {ID: id, Label: "n = " + id, Values: map[string]string{"n": id}}}, Initial: []string{"0"}, Steps: []tlc.GraphStep{{From: "0", To: id, Action: "Advance"}, {From: id, To: "0", Action: "Reset"}, {From: id, To: id, Action: "Poll"}}}}
	trace := &tlc.TraceFile{Module: "Compare669", Check: "known bug bad", Violated: "Safe", TLC: g.Run.Version, States: []tlc.TraceState{
		{Index: 1, Action: "Initial predicate", TLA: map[string]string{"n": "0"}},
		{Index: 2, Action: "Advance", TLA: map[string]string{"n": id}},
		{Index: 3, Action: "Bad", TLA: map[string]string{"n": "3"}},
	}}
	bug := statechart.BugCheck{Name: "Bad", Label: "bad", Caught: true, Outcome: string(tlc.Violated), Violated: "Safe", Trace: trace,
		Source:     statechart.Source{Module: g.Module, Config: tlc.Config{Specification: "Invariant_BuggySpec", Constants: lock.Bounds, Invariants: []string{"Safe"}}, Tool: g.Tool, TLC: g.Run.Version},
		Snapshot:   statechart.BugSourceSnapshot(model, comparison648View, nil),
		Invariants: []map[string]bool{{"Safe": true}, {"Safe": true}, {"Safe": false}}, Planted: []int{3}}
	c, err := statechart.Compute(t.Context(), statechart.Input{Graph: g, Lock: lock, Invariants: map[string]map[string]bool{"0": {"Safe": true}, id: {"Safe": true}}, Bugs: []statechart.BugCheck{bug}}, []byte(comparison648View))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Report.BugPaths) != 1 || c.Report.BugPaths[0].Status != "path" {
		t.Fatalf("fixture did not draw its known-bug path: %+v", c.Report.BugPaths)
	}
	return statechart.ComparisonSnapshot{Kind: "proposal", Name: name, Module: "Compare669", Model: model, View: comparison648View, Includes: map[string]string{}, Lock: lock, Chart: c}
}

// An amendment of a model with known bugs carries paths on both sides. Every
// rendering must say which side a path belongs to: the baseline's path is the
// ratified model's, never part of the candidate chart a person would ratify.
func TestKnownBugComparisonNamesEachSidesPaths(t *testing.T) {
	c, err := statechart.Compare(bug669ComparisonSnapshot(t, 2, "Ratified baseline"), bug669ComparisonSnapshot(t, 1, "Amended proposal"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Unavailable != nil || len(c.Baseline.Chart.BugPaths()) != 1 || len(c.Candidate.Chart.BugPaths()) != 1 {
		t.Fatalf("fixture is not a drawable comparison with a path on each side: %+v", c.Unavailable)
	}
	for name, text := range map[string]string{"full": c.Markdown(), "compact": c.CompactMarkdown()} {
		t.Run(name, func(t *testing.T) {
			if name == "compact" {
				// A compact comparison gives each side's path one row, in
				// candidate, baseline order, under that side's name (#992).
				const row = "\n| Bad | Safe | Safe | yes | 3 states, TLC's shortest safety counterexample |\n"
				candidate := strings.Index(text, "Complete candidate chart:")
				heading := strings.Index(text, "Baseline known-bug counterexamples:")
				if candidate < 0 || heading < candidate || strings.Count(text[candidate:heading], row) != 1 || strings.Count(text[heading:], row) != 1 || strings.Contains(text, "flowchart TD") {
					t.Fatalf("expected the candidate chart and then one row per side, the baseline's under its heading:\n%s", text)
				}
				return
			}
			candidate := strings.Index(text, "Complete candidate chart:")
			first := strings.Index(text, "**Known-bug counterexample**")
			last := strings.LastIndex(text, "**Known-bug counterexample**")
			if candidate < 0 || first < candidate || last == first {
				t.Fatalf("expected the candidate chart and then one path per side:\n%s", text)
			}
			// The first path is the candidate's own (n = 1); the second is the
			// baseline's (n = 2), and it must be introduced as the baseline's.
			baseline := text[last:]
			if i := strings.Index(baseline, "```mermaid"); i >= 0 {
				if j := strings.Index(baseline[i+3:], "```"); j >= 0 {
					baseline = baseline[:i+3+j]
				}
			}
			if !strings.Contains(text[first:last], "Working") || strings.Contains(baseline, "Working") {
				t.Fatalf("the paths are not in candidate, baseline order:\n%s", text[first:])
			}
			heading := strings.LastIndex(text[:last], "Baseline known-bug counterexamples:")
			if heading < first {
				t.Fatalf("the baseline's known-bug path follows the candidate chart with no baseline heading:\n%s", text[candidate:])
			}
		})
	}
	svg, err := c.SVG()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(svg, `data-bug-path="Bad"`) != 2 || strings.Index(svg, "Baseline: Ratified baseline") > strings.LastIndex(svg, `data-bug-path="Bad"`) {
		t.Fatal("SVG lost a side's path or its side heading")
	}
}
