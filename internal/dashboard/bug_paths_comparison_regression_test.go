package dashboard

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/tla"
	"github.com/gitdek/invariant/internal/tlc"
)

const bugComparisonView = `{"version":1,"state":[{"id":"ready","when":{"eq":[{"var":"n"},"0"]},"label":"Ready"},{"id":"work","when":{"eq":[{"var":"n"},"1"]},"label":"Working"},{"id":"done","when":true,"label":"Done"}],"step":[{"id":"reset","when":{"eq":[{"action":true},"Reset"]},"label":"Reset"},{"id":"advance","when":true,"label":"Advance"}]}`

// bugComparisonSide is one side of an amendment of a model with a known bug:
// the ratified baseline and the proposal both carry a checked path for it.
func bugComparisonSide(t *testing.T, n int, name string) statechart.ComparisonSnapshot {
	t.Helper()
	model := fmt.Sprintf("---- MODULE Compare669 ----\nEXTENDS Naturals\nCONSTANT Limit\nVARIABLE n\nvars == <<n>>\nInit == n = 0\nAdvance == /\\ n = 0 /\\ n' = %d\nReset == /\\ n = %d /\\ n' = 0\nNext == Advance \\/ Reset\nSpec == Init /\\ [][Next]_vars\nSafe == n <= Limit\nBad == n = %d /\\ n' = Limit + 1\n====\n", n, n, n)
	lock := project.Lock{Bounds: map[string]string{"Limit": "2"}, Statements: []project.Statement{
		{Name: "Spec", Kind: project.Spec, Says: "Advance or reset."},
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
	g := tlc.GraphResult{Module: "Compare669", Config: tlc.Config{Specification: "Spec", Constants: lock.Bounds, Invariants: []string{"Safe"}}, Tool: tlc.GraphTool{Image: "java@sha256:" + strings.Repeat("a", 64), JarSHA256: strings.Repeat("b", 64)}, Run: tlc.Result{Outcome: tlc.Passed, Version: "TLC fixture", DistinctStates: 2, StatesGenerated: 3, Depth: 2}, StateCount: 2, StepCount: 2,
		Graph: tlc.Graph{States: []tlc.GraphState{{ID: "0", Label: "n = 0", Values: map[string]string{"n": "0"}}, {ID: id, Label: "n = " + id, Values: map[string]string{"n": id}}}, Initial: []string{"0"}, Steps: []tlc.GraphStep{{From: "0", To: id, Action: "Advance"}, {From: id, To: "0", Action: "Reset"}}}}
	bug := statechart.BugCheck{Name: "Bad", Label: "bad", Caught: true, Outcome: string(tlc.Violated), Violated: "Safe",
		Trace: &tlc.TraceFile{Module: "Compare669", Check: "known bug bad", Violated: "Safe", TLC: g.Run.Version, States: []tlc.TraceState{
			{Index: 1, Action: "Initial predicate", TLA: map[string]string{"n": "0"}},
			{Index: 2, Action: "Advance", TLA: map[string]string{"n": id}},
			{Index: 3, Action: "Bad", TLA: map[string]string{"n": "3"}},
		}},
		Source:     statechart.Source{Module: g.Module, Config: tlc.Config{Specification: "Invariant_BuggySpec", Constants: lock.Bounds, Invariants: []string{"Safe"}}, Tool: g.Tool, TLC: g.Run.Version},
		Snapshot:   statechart.BugSourceSnapshot(model, bugComparisonView, nil),
		Invariants: []map[string]bool{{"Safe": true}, {"Safe": true}, {"Safe": false}}, Planted: []int{3}}
	c, err := statechart.Compute(t.Context(), statechart.Input{Graph: g, Lock: lock, Invariants: map[string]map[string]bool{"0": {"Safe": true}, id: {"Safe": true}}, Bugs: []statechart.BugCheck{bug}}, []byte(bugComparisonView))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Report.BugPaths) != 1 || c.Report.BugPaths[0].Status != "path" {
		t.Fatalf("fixture did not draw its known-bug path: %+v", c.Report.BugPaths)
	}
	return statechart.ComparisonSnapshot{Kind: "proposal", Name: name, Module: "Compare669", Model: model, View: bugComparisonView, Includes: map[string]string{}, Lock: lock, Chart: c}
}

// A proposal page shows the paths of both sides of its comparison. Each set
// must sit under its own side's name, the candidate's first, so a baseline
// path can't be read as part of the proposal being ratified.
func TestKnownBugProposalPanelsNameComparisonSides(t *testing.T) {
	c, err := statechart.Compare(bugComparisonSide(t, 2, "Ratified baseline"), bugComparisonSide(t, 1, "Amended proposal"))
	if err != nil {
		t.Fatal(err)
	}
	panels := string(proposalBugPanels(&formalize.Proposal{Reader: &formalize.Reader{Comparison: c}}))
	candidate := strings.Index(panels, "Candidate: Amended proposal")
	baseline := strings.Index(panels, "Baseline: Ratified baseline")
	first := strings.Index(panels, `data-bug-path="Bad"`)
	last := strings.LastIndex(panels, `data-bug-path="Bad"`)
	if strings.Count(panels, `data-bug-path="Bad"`) != 2 || candidate < 0 || !(candidate < first && first < baseline && baseline < last) {
		t.Fatalf("comparison paths are not each under their own side's name: candidate %d, first path %d, baseline %d, last path %d", candidate, first, baseline, last)
	}
	if !strings.Contains(panels[first:baseline], "2. Working") || strings.Contains(panels[baseline:], "Working") {
		t.Fatal("a side's panel holds the other side's path")
	}
}
