package statechart_test

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/tla"
	"github.com/gitdek/invariant/internal/tlc"
)

func TestKnownBugEvaluatesExactSnapshotsAndTransitions(t *testing.T) {
	for _, ending := range []string{"safety", "loop", "stutter", "foreign tool"} {
		t.Run(ending, func(t *testing.T) {
			in, dir := reader586EvalFixture(t)
			model := strings.Replace(reader586Model, "====", `Bad == /\ phase' = "busy" /\ UNCHANGED worker
InvariantReaderPlantedAction == TRUE
====`, 1)
			in.Lock.Statements = append(in.Lock.Statements,
				project.Statement{Name: "Bad", Kind: project.Bug, Says: "Enter busy without a worker.", Expect: "Safe"},
				project.Statement{Name: "InvariantReaderPlantedAction", Kind: project.Invariant, Says: "An independent true rule."})
			for i := range in.Lock.Statements {
				s := &in.Lock.Statements[i]
				var err error
				s.SHA256, err = tla.PinHash(model, s.Name, project.Model)
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(dir, "Lifecycle.tla"), []byte(model), 0600); err != nil {
				t.Fatal(err)
			}
			source := statechart.Source{Module: "Lifecycle", Config: in.Graph.Config, Tool: in.Graph.Tool, TLC: in.Graph.Run.Version}
			b := statechart.BugCheck{Name: "Bad", Label: "bad", Caught: true, Outcome: string(tlc.Violated), Violated: "Safe",
				Source: statechart.Source{Module: source.Module, Tool: source.Tool, TLC: source.TLC,
					Config: tlc.Config{Specification: "Invariant_BuggySpec", Constants: in.Lock.Bounds, Invariants: []string{"Safe", "Independent", "InvariantReaderPlantedAction"}}},
				Snapshot: statechart.BugSourceSnapshot(model, reader586View, nil),
				Trace:    &tlc.TraceFile{Module: source.Module, Check: "known bug bad", TLC: source.TLC, Violated: "Safe"}}
			for i, phase := range []string{`"idle"`, `"idle"`, `"busy"`} {
				b.Trace.States = append(b.Trace.States, tlc.TraceState{Index: i + 1, Action: "trace action", TLA: map[string]string{"phase": phase, "worker": "0"}})
			}
			if ending == "loop" || ending == "stutter" {
				in.Lock.Statements[len(in.Lock.Statements)-2].Expect = "EventuallyDone"
				b.Outcome, b.Violated, b.Trace.Violated = string(tlc.PropertyViolated), "EventuallyDone", ""
				b.Source.Config.Invariants, b.Source.Config.Properties = nil, []string{"EventuallyDone"}
				if ending == "loop" {
					b.Trace.Loop = 2
				} else {
					b.Trace.Stutters = true
				}
			}
			before := bug669JSON(t, b)
			calls := 0
			runner := replayFunc(func(ctx context.Context, dir, module string, cfg tlc.Config) (*tlc.GraphResult, error) {
				calls++
				text, err := os.ReadFile(filepath.Join(dir, module+".tla"))
				if err != nil {
					t.Fatal(err)
				}
				if cfg.Specification == "Invariant_BuggySpec" || len(cfg.Invariants) != 0 || len(cfg.Properties) != 0 || !maps.Equal(cfg.Constants, in.Lock.Bounds) {
					t.Fatalf("evaluation changed bounds or repeated the bug search: %+v", cfg)
				}
				for _, want := range []string{`ENABLED (Bad /\ phase' = ("idle") /\ worker' = (0))`, `ENABLED (Bad /\ phase' = ("busy") /\ worker' = (0))`, "InvariantReaderPlantedAction |-> InvariantReaderPlantedAction"} {
					if !strings.Contains(string(text), want) {
						t.Fatalf("missing exact transition or locked rule %q: %s", want, text)
					}
				}
				transitions := 2
				if ending == "loop" || ending == "stutter" {
					transitions++
				}
				if strings.Count(string(text), "ENABLED (Bad") != transitions {
					t.Fatal("temporal closing transition was lost or invented")
				}
				var identity, rules string
				for _, name := range tla.Variables(string(text)) {
					if strings.Contains(string(text), name+` = "1"`) {
						identity = name
					} else {
						rules = name
					}
				}
				g := &tlc.GraphResult{Module: module, Config: cfg, Tool: source.Tool, Run: tlc.Result{Outcome: tlc.Passed, Version: source.TLC, Depth: 1, DistinctStates: 3, StatesGenerated: 6}, StateCount: 3, StepCount: 3}
				for i, s := range b.Trace.States {
					id := strconv.Itoa(i + 1)
					values := maps.Clone(s.TLA)
					values[identity] = strconv.Quote(id)
					values[rules] = fmt.Sprintf("[Safe |-> %s, Independent |-> TRUE, InvariantReaderPlantedAction |-> TRUE, InvariantReaderPlantedActionX |-> %s]", strings.ToUpper(strconv.FormatBool(i < 2)), strings.ToUpper(strconv.FormatBool(i == 1 || i == 2 && ending == "stutter")))
					g.Graph.States = append(g.Graph.States, tlc.GraphState{ID: id, Label: "evaluation", Values: values})
					g.Graph.Initial = append(g.Graph.Initial, id)
					g.Graph.Steps = append(g.Graph.Steps, tlc.GraphStep{From: id, To: id, Action: "Stay"})
				}
				if ending == "foreign tool" {
					g.Tool.Image = "different"
				}
				return g, nil
			})
			got := statechart.EvaluateBugs(t.Context(), runner, dir, source, in.Lock, []statechart.BugCheck{b})
			if calls != 1 || len(got) != 1 {
				t.Fatalf("expected one fixed evaluation: %d %+v", calls, got)
			}
			if ending == "foreign tool" {
				if got[0].Code != "evaluation_failed" || len(got[0].Invariants) != 0 {
					t.Fatal("foreign tool evaluation was accepted")
				}
			} else if got[0].Code != "" || len(got[0].Invariants) != 3 || got[0].Invariants[2]["Safe"] || !got[0].Invariants[2]["InvariantReaderPlantedAction"] || !slices.Equal(got[0].Planted, []int{3}) || got[0].LoopPlanted != (ending == "stutter") {
				t.Fatalf("exact states or action evidence lost: %+v", got[0])
			}
			if !bytes.Equal(before, bug669JSON(t, b)) {
				t.Fatal("evaluation changed the original check")
			}
			reader586Clean(t, dir, &reader586Dumper{})
		})
	}
}
