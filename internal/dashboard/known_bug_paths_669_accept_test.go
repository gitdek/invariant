package dashboard

import (
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/receipt"
	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/tla"
	"github.com/gitdek/invariant/internal/tlc"
	"github.com/gitdek/invariant/internal/verify"
)

func dashboard669Fixture(t *testing.T) reader631Fixture {
	t.Helper()
	f := reader631FixtureFor(t, 3, "Ready")
	model := strings.Replace(reader631Model, "====", `BadA == n = 1 /\ n' = 3
BadB == n = 1 /\ n' = 4
Spin == n = 1 /\ n' = 0
Stall == n = 1 /\ UNCHANGED n
Live == []<>(n = 2)
====`, 1)
	f.Files[f.Manifest.Module] = []byte(model)
	f.Lock.Statements = append(f.Lock.Statements, project.Statement{Name: "Live", Kind: project.Property, Says: "Every cycle eventually finishes."})
	for _, b := range []struct{ name, rule, says string }{{"BadA", "Safe", "Cross the limit <now> & lose safety."}, {"BadB", "Safe", "Cross a different limit."}, {"Spin", "Live", "Cycle forever before finishing."}, {"Stall", "Live", "Stop forever before finishing."}, {"Failed", "Safe", "A failed bug check."}} {
		if b.name == "Failed" {
			model = strings.Replace(model, "====", "Failed == BadA\n====", 1)
			f.Files[f.Manifest.Module] = []byte(model)
		}
		f.Lock.Statements = append(f.Lock.Statements, project.Statement{Name: b.name, Kind: project.Bug, Expect: b.rule, Says: b.says, CodeBehavior: "hypothetical"})
	}
	for i := range f.Lock.Statements {
		s := &f.Lock.Statements[i]
		var e error
		s.SHA256, e = tla.PinHashWith(model, map[string]string{"Helper631.tla": string(f.Files[".invariant/specs/Helper631.tla"])}, s.Name, project.Model)
		if e != nil {
			t.Fatal(e)
		}
	}
	g := tlc.GraphResult{Module: "Dashboard631", Config: tlc.Config{Specification: "Spec", Constants: f.Lock.Bounds, Invariants: []string{"Safe"}}, Tool: tlc.GraphTool{Image: f.Report.Toolchain.JavaImage, JarSHA256: f.Report.Toolchain.TLCJarSHA256}, Run: tlc.Result{Outcome: tlc.Passed, Version: f.Report.Toolchain.TLC, Depth: 3, DistinctStates: 3, StatesGenerated: 7}, StateCount: 3, StepCount: 6}
	g.Graph.Initial = []string{"0"}
	truth := map[string]map[string]bool{}
	for i, id := range []string{"0", "1", "2"} {
		g.Graph.States = append(g.Graph.States, tlc.GraphState{ID: id, Label: "n = " + id, Values: map[string]string{"n": id}})
		action := "Advance"
		if i == 2 {
			action = "Reset"
		}
		g.Graph.Steps = append(g.Graph.Steps, tlc.GraphStep{From: id, To: []string{"1", "2", "0"}[i], Action: action}, tlc.GraphStep{From: id, To: id, Action: "Poll"})
		truth[id] = map[string]bool{"Safe": true}
	}
	in := statechart.Input{Graph: g, Lock: f.Lock, Invariants: truth}
	var raw map[string]any
	_ = json.Unmarshal(reader631JSON(t, in), &raw)
	var checks []any
	var reportBugs []any
	snapshot := map[string]any{"model_sha256": reader631Hash(f.Files[f.Manifest.Module]), "view_sha256": reader631Hash(f.Files[".invariant/view.json"]), "includes": map[string]string{"Helper631.tla": reader631Hash(f.Files[".invariant/specs/Helper631.tla"])}}
	for _, name := range []string{"BadA", "BadB", "Spin", "Stall", "Failed"} {
		label := map[string]string{"BadA": "bad-a", "BadB": "bad-b", "Spin": "spin", "Stall": "stall", "Failed": "failed"}[name]
		expect, outcome := "Safe", string(tlc.Violated)
		source := statechart.Source{Module: g.Module, Config: tlc.Config{Specification: "Invariant_BuggySpec", Constants: f.Lock.Bounds, Invariants: []string{"Safe"}}, Tool: g.Tool, TLC: g.Run.Version}
		final := "3"
		if name == "BadB" {
			final = "4"
		}
		if name == "Spin" {
			final = "0"
		}
		if name == "Stall" {
			final = "1"
		}
		trace := tlc.TraceFile{Module: g.Module, Check: "known bug " + label, Violated: "Safe", TLC: g.Run.Version, States: []tlc.TraceState{{Index: 1, Action: "Initial predicate", TLA: map[string]string{"n": "0"}}, {Index: 2, Action: "Advance", TLA: map[string]string{"n": "1"}}, {Index: 3, Action: name, TLA: map[string]string{"n": final}}}}
		if name == "Spin" || name == "Stall" {
			expect = "Live"
			outcome = string(tlc.PropertyViolated)
			trace.Violated = expect
			source.Config.Invariants = nil
			source.Config.Properties = []string{"Live"}
			if name == "Spin" {
				trace.Loop = 2
			} else {
				trace.Stutters = true
			}
		}
		check := map[string]any{"name": name, "label": label, "caught": true, "outcome": outcome, "violated": expect, "trace": trace, "source": source, "snapshot": snapshot, "invariants": []map[string]bool{{"Safe": true}, {"Safe": true}, {"Safe": expect == "Live"}}, "planted": []int{3}}
		var st project.Statement
		for _, s := range f.Lock.Statements {
			if s.Name == name {
				st = s
			}
		}
		bug := map[string]any{"name": name, "label": label, "says": st.Says, "expect": expect, "caught": true, "outcome": outcome, "violated": expect, "steps": 2, "counterexample": trace, "code_behavior": "hypothetical"}
		if name == "Failed" {
			for _, m := range []map[string]any{check, bug} {
				m["caught"] = false
				m["outcome"] = "error"
				m["message"] = "TLC failed: operator Broken is undefined"
				delete(m, "violated")
				delete(m, "steps")
				delete(m, "trace")
				delete(m, "counterexample")
				delete(m, "invariants")
				delete(m, "planted")
			}
			f.Report.Passed = false
		}
		checks = append(checks, check)
		reportBugs = append(reportBugs, bug)
	}
	raw["bugs"] = checks
	if e := json.Unmarshal(reader631JSON(t, raw), &in); e != nil {
		t.Fatal(e)
	}
	var e error
	f.Report.Reader.Chart, e = statechart.Compute(t.Context(), in, f.Files[".invariant/view.json"])
	if e != nil {
		t.Fatal(e)
	}
	if e = json.Unmarshal(reader631JSON(t, reportBugs), &f.Report.Bugs); e != nil {
		t.Fatal(e)
	}
	f.bind(t)
	return f
}
func dashboard669Visible(t *testing.T, s *Server, p reader631Presentation) (string, string) {
	t.Helper()
	svg := reader631GET(s, "GET", p.SVG, "")
	page := reader631GET(s, "GET", p.Page, "")
	if svg.Code != 200 || page.Code != 200 {
		t.Fatalf("reader endpoints: SVG %d page %d", svg.Code, page.Code)
	}
	if strings.Count(svg.Body.String(), `data-bug-path=`) != 4 {
		t.Fatal("dashboard SVG discarded separate numbered bug paths")
	}
	body := html.UnescapeString(page.Body.String())
	if strings.Count(body, `data-bug-path=`) < 4 {
		t.Fatal("dashboard page hides bug paths in a JSON record or poster link")
	}
	for _, want := range []string{"BadA", "BadB", "Spin", "Stall", "Cross the limit <now> & lose safety.", "Every cycle eventually finishes.", "operator Broken is undefined", "Limit", "loop", "stutter"} {
		if !strings.Contains(strings.ToLower(body), strings.ToLower(want)) {
			t.Fatalf("dashboard page lost %q", want)
		}
	}
	if strings.Contains(strings.ToLower(body), "<script") {
		t.Fatal("reader page requires executable script")
	}
	return svg.Body.String(), page.Body.String()
}
func TestKnownBug669ReceiptDashboardAndOfflineRecovery(t *testing.T) {
	f := dashboard669Fixture(t)
	archive := t.TempDir()
	before := reader631JSON(t, f.Report)
	if e := receipt.Write(archive, f.Report); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(before, reader631JSON(t, f.Report)) {
		t.Fatal("receipt rendering mutated evidence")
	}
	for _, name := range []string{"receipt.json", "reader.json", "reader.svg", "receipt.md"} {
		data, e := os.ReadFile(filepath.Join(archive, name))
		if e != nil {
			t.Fatal(e)
		}
		for _, want := range []string{"BadA", "BadB", "Spin", "Stall", "operator Broken is undefined"} {
			if !strings.Contains(string(data), want) {
				t.Fatalf("%s lost bug evidence %s", name, want)
			}
		}
	}
	var restored verify.Report
	data, e := os.ReadFile(filepath.Join(archive, "receipt.json"))
	if e != nil {
		t.Fatal(e)
	}
	if e = json.Unmarshal(data, &restored); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(reader631JSON(t, restored.Reader), reader631JSON(t, f.Report.Reader)) {
		t.Fatal("structured receipt lost reader evidence")
	}
	r := reader631Repo(t, "owner/bugs", strings.Repeat("6", 40), 669, []reader631Fixture{f}, reader631Archive(t, []reader631Fixture{f}, nil))
	s := &Server{Repos: []*Repo{r}, Cache: t.TempDir()}
	p := reader631Find(t, reader631Load(t, s, r), r.Name, f.Dir)
	if p.Status != "chart" {
		t.Fatalf("reader failed: %+v", p)
	}
	svg, page := dashboard669Visible(t, s, p)
	cold := &Server{Cache: s.Cache, Repos: []*Repo{{Name: r.Name}}}
	cold.loadSnapshot()
	svg2, page2 := dashboard669Visible(t, cold, p)
	if svg2 != svg || page2 != page {
		t.Fatal("offline restart changed numbered paths, diagnostics or provenance")
	}
}
