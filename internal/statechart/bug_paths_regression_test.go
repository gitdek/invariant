package statechart_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/tlc"
)

func TestKnownBugSavedPathBindings(t *testing.T) {
	in, view, bugs := bug669Temporal(t)
	c := bug669Compute(t, in, view, bugs)
	paths := c.Report.BugPaths
	snapshot := paths[0].Snapshot
	validate := func(p []statechart.BugPath) error {
		return statechart.ValidateBugPaths(t.Context(), p, in.Lock, c.Report.Source, snapshot, []byte(view))
	}
	if err := validate(paths); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func([]statechart.BugPath){
		"model": func(p []statechart.BugPath) { p[0].Snapshot.Model = "sha256:" + strings.Repeat("0", 64) },
		"include": func(p []statechart.BugPath) {
			p[0].Snapshot.Includes["Local.tla"] = "sha256:" + strings.Repeat("0", 64)
		},
		"tool":       func(p []statechart.BugPath) { p[0].Source.Tool.Image = "different" },
		"display":    func(p []statechart.BugPath) { p[0].States[3].Label = "Innocent" },
		"evaluation": func(p []statechart.BugPath) { p[0].Invariants[3]["Owned"] = false },
		"check":      func(p []statechart.BugPath) { p[0].Trace.Check = p[1].Trace.Check },
		"ending":     func(p []statechart.BugPath) { p[2].Trace.Loop = 99 },
	} {
		t.Run(name, func(t *testing.T) {
			var changed []statechart.BugPath
			if err := json.Unmarshal(bug669JSON(t, paths), &changed); err != nil {
				t.Fatal(err)
			}
			edit(changed)
			if err := validate(changed); err == nil {
				t.Fatal("swapped or altered evidence accepted")
			}
		})
	}
}

func TestKnownBugIndependentDrawingBudget(t *testing.T) {
	in, view, bugs := bug669Inputs(t)
	tr := bugs[0]["trace"].(tlc.TraceFile)
	rows := make([]map[string]bool, statechart.MaxStates+1)
	tr.States = make([]tlc.TraceState, len(rows))
	for i := range rows {
		tr.States[i] = tlc.TraceState{Index: i + 1, Action: "Poll", TLA: map[string]string{"phase": `"busy"`, "worker": "0"}}
		rows[i] = map[string]bool{"Safe": true, "Owned": true}
	}
	rows[len(rows)-1]["Safe"] = false
	bugs[0]["trace"], bugs[0]["invariants"], bugs[0]["planted"] = tr, rows, []int{len(rows)}
	c := bug669Compute(t, in, view, bugs)
	a, b := c.Report.BugPaths[0], c.Report.BugPaths[1]
	if a.Status != "diagnostic" || a.Code != "too_large" || len(a.States) != 0 || a.Shortest || len(a.Trace.States) != len(rows) {
		t.Fatal("oversized trace was clipped or its original evidence lost")
	}
	if b.Status != "path" || len(b.States) != 4 {
		t.Fatal("independent fitting path was lost")
	}
	svg, err := c.SVG()
	if err != nil || strings.Count(svg, "data-bug-path=") != 1 {
		t.Fatal("drawing budget did not isolate paths", err)
	}
}
