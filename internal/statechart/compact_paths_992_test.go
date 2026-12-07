package statechart_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/statechart"
)

// #975's compact comment spent 232,913 bytes on 38 known-bug paths, most of
// it provenance repeated on every path. A compact report gives each path one
// row instead: the bug, the rule it must break, the rule TLC found broken,
// whether it was caught, and the path's length and ending, or why it wasn't
// drawn. Its caller links the saved record, where each path stays whole, as
// it does in a complete report (#992).

const rows992 = "| Known bug | Must break | TLC found broken | Caught | Path |\n| :-- | :-- | :-- | :-- | :-- |\n" +
	"| BadA | Safe | Safe | yes | 4 states, TLC's shortest safety counterexample |\n" +
	"| BadB | Owned | Owned | yes | 4 states, TLC's shortest safety counterexample |\n" +
	"| Spin | EventuallyDone | EventuallyDone | yes | 3 states, then a loop back to step 2 forever |\n" +
	"| Stall | EventuallyDone | EventuallyDone | yes | 3 states, then a stutter at the last step forever |\n" +
	"| Miss | Safe | none | no | not drawn: uncaught: expected Safe to be violated; TLC found no violation |\n" +
	"| Failed | Safe | none | no | not drawn: check&#95;failed: TLC failed: operator Broken is undefined |\n" +
	"| Absent | Safe | Safe | yes | not drawn: missing&#95;trace: The caught check retained no TLC counterexample. |\n" +
	"| WrongRule | Owned | Safe | no | not drawn: uncaught: expected Owned to be violated; TLC found Safe violated |\n"

func TestCompactBugPathRows992(t *testing.T) {
	in, view, bugs := bug669Temporal(t)
	c := bug669Compute(t, in, view, bugs)
	if got := statechart.BugPathRows(c.Report.BugPaths); got != rows992 {
		t.Fatalf("rows differ:\n%s\nwant:\n%s", got, rows992)
	}
	compact := c.CompactMarkdown()
	if !strings.HasSuffix(compact, "\n**Known-bug counterexamples**\n\n"+rows992+"\n") || strings.Contains(compact, "flowchart") || strings.Count(compact, "```mermaid") != 1 {
		t.Fatalf("a compact report doesn't end with its paths' rows, or draws a path:\n%s", compact)
	}
	for _, provenance := range []string{"Check configuration", "Original check", "Java image", "TLC jar SHA-256", "Include Local.tla", "Lose <a result>"} {
		if strings.Contains(compact, provenance) {
			t.Errorf("a compact report repeats %q from a complete path", provenance)
		}
	}
	// The complete report keeps every drawn path whole, and no row.
	full := c.Markdown()
	if strings.Count(full, "flowchart TD") != 4 || strings.Count(full, "**Known-bug counterexample**") != 8 || strings.Contains(full, "| Known bug |") {
		t.Fatalf("a complete report lost a complete path, or has rows:\n%s", full)
	}

	// A one-state path is one state; a diagnostic stays in its row, literal.
	one := statechart.BugPath{BugCheck: statechart.BugCheck{Name: "Instant", Caught: true, Violated: "Safe"}, Expect: "Safe", Status: "path", Kind: "safety", Shortest: true,
		States: []statechart.BugState{{Index: 1, Label: "Ready"}}}
	odd := statechart.BugPath{BugCheck: statechart.BugCheck{Name: "Odd", Outcome: "error", Code: "check_failed", Message: "TLC said a | b\nand <c> & `d`"},
		Expect: "Safe", Status: "diagnostic"}
	want := "| Known bug | Must break | TLC found broken | Caught | Path |\n| :-- | :-- | :-- | :-- | :-- |\n" +
		"| Instant | Safe | Safe | yes | 1 state, TLC's shortest safety counterexample |\n" +
		"| Odd | Safe | none | no | not drawn: check&#95;failed: TLC said a &#124; b&#10;and &#60;c&#62; &#38; &#96;d&#96; |\n"
	if got := statechart.BugPathRows([]statechart.BugPath{one, odd}); got != want {
		t.Errorf("rows differ:\n%s\nwant:\n%s", got, want)
	}
	// No path has no rows, and no bytes.
	if statechart.BugPathRows(nil) != "" || statechart.CompactBugPathsMarkdown(nil) != "" {
		t.Error("no known-bug path still writes a table")
	}
}

// Each side of a comparison keeps its rows under its own name, whichever
// sides are drawn: a drawn candidate's rows inside its chart, a drawn
// baseline's under its heading, or inside its chart when the comparison is
// unavailable, and a limited side's under its heading.
func TestCompactComparisonRows992(t *testing.T) {
	drawn, err := statechart.Compare(bug669ComparisonSnapshot(t, 2, "Ratified baseline"), bug669ComparisonSnapshot(t, 1, "Amended proposal"))
	if err != nil {
		t.Fatal(err)
	}
	if drawn.Unavailable != nil {
		t.Fatalf("fixture is not a drawable comparison: %+v", drawn.Unavailable)
	}
	// Each side's path has its own name here, so a row under the other side's
	// heading shows.
	candidateChart := *drawn.Candidate.Chart
	candidateChart.Report.BugPaths = slices.Clone(candidateChart.Report.BugPaths)
	candidateChart.Report.BugPaths[0].Name = "BadCandidate"
	drawn.Candidate.Chart = &candidateChart
	const baselineRow = "| Bad | Safe | Safe | yes | 3 states, TLC's shortest safety counterexample |\n"
	const candidateRow = "| BadCandidate | Safe | Safe | yes | 3 states, TLC's shortest safety counterexample |\n"
	limit := func(s statechart.ComparisonSnapshot) statechart.ComparisonSnapshot {
		checked := true
		s.Limitation = &statechart.Limitation{Code: "too_large", Actual: 200001, Limit: 100000, Kind: "concrete_states", ConcreteStates: 200001, ViewChecked: &checked,
			Source: s.Chart.Report.Source, BugPaths: s.Chart.Report.BugPaths}
		s.Chart = nil
		return s
	}
	unavailable := &statechart.ComparisonUnavailable{Code: "too_large", Message: "Comparison unavailable: a complete source exceeds a reader work, projection or evidence limit. No partial delta is substituted."}
	cases := []struct {
		name string
		edit func(c *statechart.Comparison)
		// sections are the headings each side's row follows, in order, each
		// with that side's own row.
		sections [][2]string
	}{
		{"both drawn", func(*statechart.Comparison) {}, [][2]string{{"Complete candidate chart:", candidateRow}, {"Baseline known-bug counterexamples:", baselineRow}}},
		{"unavailable, both drawn", func(c *statechart.Comparison) { c.Unavailable = unavailable }, [][2]string{{"Complete candidate chart:", candidateRow}, {"Complete baseline chart:", baselineRow}}},
		{"both limited", func(c *statechart.Comparison) {
			c.Unavailable, c.Baseline, c.Candidate = unavailable, limit(c.Baseline), limit(c.Candidate)
		}, [][2]string{{"Baseline known-bug counterexamples:", baselineRow}, {"Candidate known-bug counterexamples:", candidateRow}}},
		{"baseline limited", func(c *statechart.Comparison) {
			c.Unavailable, c.Baseline = unavailable, limit(c.Baseline)
		}, [][2]string{{"Baseline known-bug counterexamples:", baselineRow}, {"Complete candidate chart:", candidateRow}}},
		{"candidate limited", func(c *statechart.Comparison) {
			c.Unavailable, c.Candidate = unavailable, limit(c.Candidate)
		}, [][2]string{{"Candidate known-bug counterexamples:", candidateRow}, {"Complete baseline chart:", baselineRow}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := *drawn
			tc.edit(&c)
			compact := c.CompactMarkdown()
			if strings.Count(compact, baselineRow) != 1 || strings.Count(compact, candidateRow) != 1 || strings.Count(compact, "| Known bug |") != 2 || strings.Contains(compact, "flowchart TD") || strings.Contains(compact, "Check configuration") {
				t.Fatalf("a compact comparison doesn't give each side's path one row:\n%s", compact)
			}
			at := 0
			for _, section := range tc.sections {
				heading, row := section[0], section[1]
				i := strings.Index(compact[at:], heading)
				if i < 0 {
					t.Fatalf("no %q after byte %d:\n%s", heading, at, compact)
				}
				at += i
				// The first row after a side's heading is that side's own.
				j := strings.Index(compact[at:], "\n| Bad")
				if j < 0 || !strings.HasPrefix(compact[at+j+1:], row) {
					t.Fatalf("%q isn't followed by its own side's row:\n%s", heading, compact)
				}
				at += j + 1 + len(row)
			}
			// The complete comparison keeps both sides' paths whole.
			if full := c.Markdown(); strings.Count(full, "flowchart TD") != 2 || strings.Contains(full, "| Known bug |") {
				t.Fatalf("a complete comparison lost a side's complete path:\n%s", full)
			}
		})
	}
	// A comparison with no known-bug path keeps its bytes: no row, no heading.
	bare := *drawn
	for _, s := range []*statechart.ComparisonSnapshot{&bare.Baseline, &bare.Candidate} {
		chart := *s.Chart
		chart.Report.BugPaths = nil
		s.Chart = &chart
	}
	if compact := bare.CompactMarkdown(); strings.Contains(compact, "known-bug") || strings.Contains(compact, "Known-bug") || strings.Contains(compact, "| Known bug |") {
		t.Fatalf("a comparison with no known-bug path has rows:\n%s", compact)
	}
}
