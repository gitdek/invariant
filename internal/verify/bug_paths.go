package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/tlc"
)

// Retain the original search result independently of file output and code replay.
func retainBugTrace(b *Bug, res tlc.Result, module string) {
	if len(res.Trace) == 0 {
		return
	}
	trace, err := res.TraceFile(module, "known bug "+b.Label)
	if err != nil {
		// Keep TLC's exact text even if its optional JSON value conversion
		// cannot represent a value. Evaluation can then give its own refusal.
		trace = tlc.TraceFile{Module: module, Check: "known bug " + b.Label, TLC: res.Version,
			Violated: res.Invariant, Loop: res.Loop, Stutters: res.Stutters}
		if res.Property != "" {
			trace.Violated = res.Property
		}
		previous := map[string]string{}
		for _, s := range res.Trace {
			x := tlc.TraceState{Index: s.Index, Action: s.Action, TLA: map[string]string{}, Changed: []string{}}
			for _, v := range s.Vars {
				x.TLA[v.Name] = v.Value
				if old, exists := previous[v.Name]; exists && old != v.Value {
					x.Changed = append(x.Changed, v.Name)
				}
				previous[v.Name] = v.Value
			}
			trace.States = append(trace.States, x)
		}
	}
	b.Counterexample = &trace
}

func (b *Bug) UnmarshalJSON(data []byte) error {
	type bug Bug
	var out bug
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := d.Decode(&out); err != nil {
		return err
	}
	*b = Bug(out)
	return nil
}

func (r *Reader) BugPaths() []statechart.BugPath {
	if r == nil {
		return nil
	}
	if r.Display != nil {
		return r.Display.BugPaths
	}
	if r.Chart != nil {
		return r.Chart.Report.BugPaths
	}
	if r.Limitation != nil {
		return r.Limitation.BugPaths
	}
	return nil
}

// ValidateReaderBugs ties the explanatory paths to the original gate checks,
// independently of the verification fingerprint, which excludes these traces.
func (r *Report) ValidateReaderBugs(lock project.Lock, view []byte) error {
	paths := r.Reader.BugPaths()
	if len(paths) == 0 {
		return nil
	}
	rr := r.Reader
	source := statechart.Source{}
	if rr.Display != nil {
		source = rr.Display.Source
	} else if rr.Chart != nil {
		source = rr.Chart.Report.Source
	} else {
		source = rr.Limitation.Source
	}
	snapshot := statechart.BugSnapshot{Model: rr.Inputs.Model, View: rr.Inputs.View, Includes: rr.Inputs.Includes}
	if err := statechart.ValidateBugPaths(context.Background(), paths, lock, source, snapshot, view); err != nil {
		return err
	}
	return r.ValidateBugChecks()
}

// ValidateBugChecks is also available to an archive writer that has the
// captured input hashes and original checks, but no source view to evaluate.
func (r *Report) ValidateBugChecks() error {
	paths := r.Reader.BugPaths()
	if len(paths) == 0 {
		return nil
	}
	rr := r.Reader
	if len(paths) != len(r.Bugs) {
		return fmt.Errorf("reader known-bug checks differ from the receipt")
	}
	for i, p := range paths {
		b := r.Bugs[i]
		if p.Snapshot.Model != rr.Inputs.Model || p.Snapshot.View != rr.Inputs.View || !maps.Equal(p.Snapshot.Includes, rr.Inputs.Includes) {
			return fmt.Errorf("reader known-bug sources differ from the receipt")
		}
		x, _ := json.Marshal(b.Counterexample)
		y, _ := json.Marshal(p.Trace)
		if b.Name != p.Name || b.Label != p.Label || b.Says != p.Says || b.Expect != p.Expect || b.Caught != p.Caught ||
			b.Outcome != p.Outcome || b.Violated != p.Violated || !bytes.Equal(x, y) || !b.Caught && b.Message != "" && b.Message != p.Message {
			return fmt.Errorf("reader known bug %s differs from the receipt's original check", p.Name)
		}
	}
	return nil
}

func readerBugChecks(bugs []Bug, lock project.Lock, inputs ReaderInputs, tool tlc.GraphTool, version string) []statechart.BugCheck {
	var checks []statechart.BugCheck
	for _, b := range bugs {
		cfg := tlc.Config{Specification: "Invariant_BuggySpec", Constants: lock.Bounds}
		for _, s := range lock.Statements {
			if s.Kind == project.Property && s.Name == b.Expect {
				cfg.Properties = []string{b.Expect}
			}
		}
		if len(cfg.Properties) == 0 {
			for _, s := range lock.Statements {
				if s.Kind == project.Invariant {
					cfg.Invariants = append(cfg.Invariants, s.Name)
				}
			}
		}
		checks = append(checks, statechart.BugCheck{Name: b.Name, Label: b.Label, Caught: b.Caught,
			Outcome: b.Outcome, Violated: b.Violated, Message: b.Message, Trace: b.Counterexample,
			Source:   statechart.Source{Module: inputs.Module, Config: cfg, Tool: tool, TLC: version},
			Snapshot: statechart.BugSnapshot{Model: inputs.Model, View: inputs.View, Includes: inputs.Includes}})
	}
	return checks
}
