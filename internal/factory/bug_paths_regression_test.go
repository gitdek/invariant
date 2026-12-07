package factory

import (
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/tlc"
)

func TestKnownBugPublicationKeepsCompleteIndependentPaths(t *testing.T) {
	view := `{"version":1,"state":[{"id":"all","when":true,"label":"Ready"}],"step":[{"id":"all","when":true,"label":"Wait"}]}`
	lock := project.Lock{Bounds: map[string]string{"Limit": "1"}, Statements: []project.Statement{
		{Name: "Spec", Kind: project.Spec, Says: "Keep waiting.", SHA256: strings.Repeat("a", 64)},
		{Name: "Safe", Kind: project.Invariant, Says: "Never cross the limit.", SHA256: strings.Repeat("b", 64)},
		{Name: "Bad", Kind: project.Bug, Expect: "Safe", Says: "Cross <the limit> & fail.", SHA256: strings.Repeat("c", 64)},
	}}
	g := tlc.GraphResult{Module: "Publication", Config: tlc.Config{Specification: "Spec", Constants: lock.Bounds, Invariants: []string{"Safe"}},
		Tool: tlc.GraphTool{Image: "java", JarSHA256: strings.Repeat("d", 64)}, Run: tlc.Result{Outcome: tlc.Passed, Version: "TLC", Depth: 1, DistinctStates: 1, StatesGenerated: 2}, StateCount: 1, StepCount: 1,
		Graph: tlc.Graph{Initial: []string{"0"}, States: []tlc.GraphState{{ID: "0", Label: "n = 0", Values: map[string]string{"n": "0"}}}, Steps: []tlc.GraphStep{{From: "0", To: "0", Action: "Wait"}}}}
	trace := &tlc.TraceFile{Module: g.Module, Check: "known bug bad", TLC: g.Run.Version, Violated: "Safe", States: []tlc.TraceState{
		{Index: 1, Action: "Initial predicate", TLA: map[string]string{"n": "0"}}, {Index: 2, Action: "Bad", TLA: map[string]string{"n": "2"}},
	}}
	source := statechart.Source{Module: g.Module, Config: tlc.Config{Specification: "Invariant_BuggySpec", Constants: lock.Bounds, Invariants: []string{"Safe"}}, Tool: g.Tool, TLC: g.Run.Version}
	chart, err := statechart.Compute(t.Context(), statechart.Input{Graph: g, Lock: lock, Invariants: map[string]map[string]bool{"0": {"Safe": true}}, Bugs: []statechart.BugCheck{
		{Name: "Bad", Label: "bad", Caught: true, Outcome: string(tlc.Violated), Violated: "Safe", Trace: trace, Source: source, Snapshot: statechart.BugSourceSnapshot("model", view, nil),
			Invariants: []map[string]bool{{"Safe": true}, {"Safe": false}}, Planted: []int{2}},
	}}, []byte(view))
	if err != nil {
		t.Fatal(err)
	}
	p := &formalize.Proposal{Reader: &formalize.Reader{Version: 1, Chart: chart}}
	p.Bounds = lock.Bounds
	// A complete publication keeps the whole path. A compact one gives it a
	// row, and its link names the saved record that keeps it whole (#992).
	const row = "\n| Bad | Safe | Safe | yes | 2 states, TLC's shortest safety counterexample |\n"
	md := readerCommentWithEvidence(p, "")
	if strings.Count(md, "```mermaid") != 2 || !strings.Contains(md, "shortest") || !strings.Contains(md, "Never cross the limit.") || !strings.Contains(md, "bad") {
		t.Fatal("publication omitted a complete path", md)
	}
	md = readerCommentWithEvidence(p, "https://example.test/draft")
	if strings.Count(md, "```mermaid") != 1 || !strings.Contains(md, row) || strings.Contains(md, "flowchart") {
		t.Fatal("compact publication omitted a path's row", md)
	}
	checked, projected := true, 501
	p.Reader.Chart = nil
	p.Reader.Limitation = &statechart.Limitation{Code: "too_large", Actual: 501, Limit: 500, Kind: "projected_states", ConcreteStates: 501, ProjectedStates: &projected, ViewChecked: &checked, Source: chart.Report.Source, BugPaths: chart.Report.BugPaths}
	md = readerCommentWithEvidence(p, "")
	if strings.Count(md, "```mermaid") != 1 || !strings.Contains(md, "501 projected states") || !strings.Contains(md, "Never cross the limit.") {
		t.Fatal("limited publication lost the independent path", md)
	}
	md = readerCommentWithEvidence(p, "https://example.test/draft")
	if strings.Contains(md, "```mermaid") || !strings.Contains(md, "501 projected states") || !strings.Contains(md, row) {
		t.Fatal("limited compact publication lost the independent path's row", md)
	}
}
