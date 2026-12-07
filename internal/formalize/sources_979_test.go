package formalize

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"unsafe"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/tlc"
)

// detachedSnapshotByJSON is how a snapshot was detached before #979: all of
// it through JSON.
func detachedSnapshotByJSON(s *statechart.ComparisonSnapshot) *statechart.ComparisonSnapshot {
	b, _ := json.Marshal(s)
	var out statechart.ComparisonSnapshot
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	_ = d.Decode(&out)
	if out.Includes == nil {
		out.Includes = map[string]string{}
	}
	return &out
}

func snapshots979() map[string]statechart.ComparisonSnapshot {
	big := strings.Repeat("x", 8<<10)
	chart := &statechart.Result{Version: 1, Report: statechart.Report{Temporal: []tlc.TraceFile{{Module: "M", States: []tlc.TraceState{
		{Index: 1, Vars: map[string]any{"n": json.Number("9007199254740993"), "xs": []any{json.Number("1.50")}}}}}}}}
	return map[string]statechart.ComparisonSnapshot{
		"sources and a chart": {Kind: "proposal", Name: "P", Module: "M", Model: big + " <&>", View: "{}", Includes: map[string]string{"A.tla": big, "B.tla": "b"},
			Lock: project.Lock{Bounds: map[string]string{"N": "2"}}, Chart: chart},
		"no includes":                 {Model: "M", View: "v"},
		"an empty set of includes":    {Model: "M", Includes: map[string]string{}},
		"a replacement character":     {Model: "\ufffd" + big, Includes: map[string]string{"A.tla": big}},
		"a model that isn't UTF-8":    {Model: "\xff" + big, Includes: map[string]string{"A.tla": big}},
		"an include that isn't UTF-8": {Model: big, Includes: map[string]string{"A.tla": "\xc3"}},
		"a name that isn't UTF-8":     {Model: big, Includes: map[string]string{"\xfeA.tla": "a"}},
		"a view that isn't UTF-8":     {Model: big, View: "\xfe"},
	}
}

func TestDetachedSnapshotMatchesItsJSON979(t *testing.T) {
	if detachedSnapshot(nil) != nil {
		t.Fatal("a missing snapshot was detached")
	}
	for name, s := range snapshots979() {
		t.Run(name, func(t *testing.T) {
			want := detachedSnapshotByJSON(&s)
			got := detachedSnapshot(&s)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("detached snapshot differs from its JSON round trip:\n got %#v\nwant %#v", got, want)
			}
			if len(s.Includes) > 0 {
				for name := range got.Includes {
					got.Includes[name] = "changed"
				}
				if reflect.DeepEqual(s.Includes, got.Includes) {
					t.Fatal("the detached snapshot shares its includes with the original")
				}
			}
			if s.Chart != nil && got.Chart == s.Chart {
				t.Fatal("the detached snapshot shares its chart with the original")
			}
		})
	}
}

func TestSameSnapshotJSONAgreesWithJSON979(t *testing.T) {
	all := snapshots979()
	for an, a := range all {
		for bn, b := range all {
			x, _ := json.Marshal(a)
			y, _ := json.Marshal(b)
			if got := sameSnapshotJSON(&a, &b); got != bytes.Equal(x, y) {
				t.Fatalf("%s against %s: sameSnapshotJSON = %v, JSON equal = %v", an, bn, got, bytes.Equal(x, y))
			}
		}
	}
	// Text that isn't UTF-8 is compared as its JSON, which replaces it, so
	// two different such texts are the same here.
	a, b := statechart.ComparisonSnapshot{Model: "\xff"}, statechart.ComparisonSnapshot{Model: "\xfe"}
	if !sameSnapshotJSON(&a, &b) {
		t.Fatal("text that isn't UTF-8 wasn't compared as its JSON")
	}
	// No includes and an empty set encode differently.
	d, e := statechart.ComparisonSnapshot{Model: "M"}, statechart.ComparisonSnapshot{Model: "M", Includes: map[string]string{}}
	if sameSnapshotJSON(&d, &e) {
		t.Fatal("no includes compared the same as an empty set")
	}
}

func TestShareSourcesKeepsJSON979(t *testing.T) {
	text := func(s string) string { return strings.Clone(strings.Repeat(s, 8<<10)) }
	short := func() string { return strings.Clone("short include") }
	snapshot := func() statechart.ComparisonSnapshot {
		return statechart.ComparisonSnapshot{Model: text("m"), View: text("v"), Includes: map[string]string{"A.tla": text("a"), "S.tla": short()}}
	}
	baseline, candidate, current := snapshot(), snapshot(), snapshot()
	p := &Proposal{ModuleText: text("m"), View: text("v"), Includes: map[string]string{"A.tla": text("a"), "S.tla": short()},
		Baseline: &current,
		Reader:   &Reader{Comparison: &statechart.Comparison{Baseline: baseline, Candidate: candidate}},
		Target: &Target{Baseline: &Current{ModuleText: text("m"), View: text("v"), Includes: map[string]string{"A.tla": text("a")},
			Reader: &Reader{Comparison: &statechart.Comparison{Baseline: snapshot(), Candidate: snapshot()}}}},
		Forks: []Fork{{ID: "F1", Options: []Option{{ID: "A", Preview: &Preview{Model: &Proposal{ModuleText: text("m"), Includes: map[string]string{"A.tla": text("a")}}}}}}},
	}
	before, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	p.ShareSources()
	after, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("sharing source texts changed the proposal's JSON")
	}
	same := func(name string, texts ...string) {
		t.Helper()
		for _, s := range texts[1:] {
			if unsafe.StringData(s) != unsafe.StringData(texts[0]) {
				t.Fatalf("%s texts weren't shared", name)
			}
		}
	}
	c, target := p.Reader.Comparison, p.Target.Baseline
	same("model", p.ModuleText, p.Baseline.Model, c.Baseline.Model, c.Candidate.Model, target.ModuleText, target.Reader.Comparison.Candidate.Model, p.Forks[0].Options[0].Preview.Model.ModuleText)
	same("view", p.View, p.Baseline.View, c.Baseline.View, target.View, target.Reader.Comparison.Baseline.View)
	same("include", p.Includes["A.tla"], p.Baseline.Includes["A.tla"], c.Candidate.Includes["A.tla"], target.Includes["A.tla"], p.Forks[0].Options[0].Preview.Model.Includes["A.tla"])
	if unsafe.StringData(p.Includes["S.tla"]) == unsafe.StringData(c.Baseline.Includes["S.tla"]) {
		t.Fatal("a short text was looked up")
	}

	// A resolved result shares its context's baseline with its proposal.
	ctx := snapshot()
	r := &Result{Proposal: &Proposal{ModuleText: text("m")}, CheckContext: &CheckContext{Baseline: &ctx}}
	r.shareSources()
	same("context", r.CheckContext.Baseline.Model, r.Proposal.ModuleText)
	(&Result{}).shareSources()
	(*Proposal)(nil).ShareSources()
}
