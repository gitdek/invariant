package verify_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/receipt"
	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/tla"
	"github.com/gitdek/invariant/internal/tlc"
	"github.com/gitdek/invariant/internal/toolchain"
	"github.com/gitdek/invariant/internal/verify"
)

// Every new successful witness result, including on full-chart receipts, adds
// trace:<tlc.TraceFile>, independent of output directories and excluded from the
// verification fingerprint. Historical receipts do not acquire traces. display.paths
// retains the same trace as positive reachability, with original check source,
// locked name/words and input snapshot. A graph failure preserves its diagnostic
// and the independently checked paths; it supplies neither full graph counts nor
// globally unavailable actions. A failed original design never gains a chart or
// a passing verdict by lowering its bounds, but completed witness/bug paths can
// still explain that failure with explicitly unknown original coverage.
type path984 struct {
	Name   string         `json:"name"`
	Says   string         `json:"says"`
	Trace  *tlc.TraceFile `json:"trace"`
	Source struct {
		Config tlc.Config `json:"config"`
	} `json:"source"`
}
type scope984 struct {
	Bounds   map[string]string `json:"bounds"`
	Counts   map[string]int64  `json:"counts"`
	Coverage string            `json:"coverage"`
}
type display984 struct {
	Mode     string            `json:"mode"`
	Original scope984          `json:"original"`
	Shown    scope984          `json:"shown"`
	Paths    []path984         `json:"paths"`
	Bugs     []json.RawMessage `json:"bug_paths"`
	Chart    json.RawMessage   `json:"chart"`
	Reason   string            `json:"reason"`
}

func paths984Read(t *testing.T, r *verify.Report) display984 {
	t.Helper()
	var wire struct {
		Display *display984 `json:"display"`
	}
	if r == nil || r.Reader == nil {
		t.Fatal("missing checked reader")
	}
	if err := json.Unmarshal(reader615JSON(t, r.Reader), &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Display == nil {
		t.Fatal("reader lost paths-only display evidence")
	}
	return *wire.Display
}

func init() {
	if os.Getenv("INVARIANT_PATHS984_DOCKER") == "1" {
		os.Exit(paths984Docker(os.Args[1:]))
	}
}

// Extend the existing full-protocol fake only for the witness and controlled
// cancellation/failure. Graph completion, DOT parsing, locked-invariant replay,
// source snapshots and all ordinary flag checks remain production operations.
func paths984Docker(args []string) int {
	if status, handled := paths984BugDocker(args); handled {
		return status
	}
	module, work, cfg, dump := "", "", "", false
	if len(args) > 0 && args[0] == "run" {
		module = strings.TrimSuffix(args[len(args)-1], ".tla")
		for i, a := range args {
			if i+1 == len(args) {
				continue
			}
			if a == "-v" && strings.HasSuffix(args[i+1], ":/work") {
				work = strings.TrimSuffix(args[i+1], ":/work")
			}
			if a == "-config" {
				cfg = args[i+1]
			}
			if a == "-dump" {
				dump = true
			}
		}
	}
	if module == "Witness_ReachedOne" || module == "Reader615" && !dump && os.Getenv("PATHS984_UNKNOWN") == "1" || module == "Reader615" && dump && os.Getenv("PATHS984_HOLD") != "" {
		config, err := os.ReadFile(filepath.Join(work, strings.TrimPrefix(cfg, "/work/")))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 91
		}
		joined := " " + strings.Join(args, " ") + " "
		for _, flag := range []string{" --network none ", " -workers 1 ", " --memory ", " --memory-swap ", " tlc2.TLC "} {
			if !strings.Contains(joined, flag) {
				fmt.Fprintln(os.Stderr, "lost resource/protocol flag", flag)
				return 91
			}
		}
		if strings.Contains(joined, " -deadlock ") {
			return 91
		}
		if module == "Reader615" && dump {
			if strings.Contains(string(config), "CONSTANT Limit = 2\n") {
				root := os.Getenv("PATHS984_HOLD")
				if err := os.WriteFile(filepath.Join(root, "started"), config, 0600); err != nil {
					return 91
				}
				for {
					if _, err := os.Stat(filepath.Join(root, "release")); err == nil {
						break
					}
					time.Sleep(5 * time.Millisecond)
				}
			}
		} else if module == "Witness_ReachedOne" {
			if !strings.Contains(string(config), "INVARIANT Invariant_Never_ReachedOne") || !strings.Contains(string(config), "CONSTANT Limit = 501") {
				return 91
			}
			fmt.Print(tlc497Frame(2262, "TLC2 Version 2.19 of 08 August 2024 (rev: 5a47802)") +
				tlc497Frame(2110, "Invariant Invariant_Never_ReachedOne is violated.") +
				tlc497Frame(2217, "1: <Initial predicate>\n/\\ n = 0") +
				tlc497Frame(2217, "2: <Advance line 7, col 1 to line 7, col 40 of module Reader615>\n/\\ n = 1") +
				tlc497Frame(2186, "Finished in 10ms"))
			return 12
		} else {
			fmt.Print(tlc497Frame(2262, "TLC2 Version 2.19 of 08 August 2024 (rev: 5a47802)") + tlc497Frame(3002, "Parsing or semantic analysis failed.") + tlc497Frame(2186, "Finished in 10ms"))
			return 150
		}
	}
	return reader615Docker(args)
}

// The known-bug extension handles only the new search and exact trace replay.
// All other calls keep the original reader615 fake and its protocol checks.
func paths984BugDocker(args []string) (int, bool) {
	if len(args) == 0 || args[0] != "run" {
		return 0, false
	}
	module := strings.TrimSuffix(args[len(args)-1], ".tla")
	var work, cfg, dump string
	for i, a := range args {
		if i+1 >= len(args) {
			continue
		}
		switch a {
		case "-v", "--volume":
			if strings.HasSuffix(args[i+1], ":/work") {
				work = strings.TrimSuffix(args[i+1], ":/work")
			}
		case "-config":
			cfg = args[i+1]
		case "-dump":
			if i+2 < len(args) && args[i+1] == "dot,actionlabels" {
				dump = args[i+2]
			}
		}
	}
	if work == "" {
		return 0, false
	}
	src, err := os.ReadFile(filepath.Join(work, module+".tla"))
	isSearch := module == "Bug_Break"
	isReplay := err == nil && strings.Contains(string(src), "ENABLED (Break")
	if !isSearch && !isReplay {
		return 0, false
	}
	fail := func(message string) (int, bool) {
		fmt.Fprintln(os.Stderr, "paths984 bug Docker double: "+message)
		return 91, true
	}
	if err != nil {
		return fail(err.Error())
	}
	local := func(p string) string { return filepath.Join(work, strings.TrimPrefix(p, "/work/")) }
	config, err := os.ReadFile(local(cfg))
	if err != nil {
		return fail(err.Error())
	}
	joined := " " + strings.Join(args, " ") + " "
	for _, flag := range []string{" --network none ", " -workers 1 ", " --memory ", " --memory-swap ", " tlc2.TLC "} {
		if !strings.Contains(joined, flag) {
			return fail("lost TLC resource/protocol flag " + flag)
		}
	}
	if strings.Contains(joined, " -deadlock ") || !strings.Contains(string(config), "CONSTANT Limit = 501\n") {
		return fail("bug check or trace evaluation changed its original bounds or deadlock policy")
	}
	main, err := os.ReadFile(filepath.Join(work, "Reader615.tla"))
	if err != nil || !strings.Contains(string(main), `Break == n = 1 /\ n' = Limit + 1`) {
		return fail("missing planted action in captured model")
	}
	if isSearch {
		if dump != "" || !strings.Contains(string(config), "SPECIFICATION Invariant_BuggySpec\n") || !strings.Contains(string(config), "INVARIANT Safe\n") || !strings.Contains(string(src), `Next \/ Break`) {
			return fail("bug search lost wrapper or locked invariant")
		}
		fmt.Print(tlc497Frame(2262, "TLC2 Version 2.19 of 08 August 2024 (rev: 5a47802)") +
			tlc497Frame(2110, "Invariant Safe is violated.") +
			tlc497Frame(2217, "1: <Initial predicate>\n/\\ n = 0") +
			tlc497Frame(2217, "2: <Advance line 7, col 1 to line 7, col 40 of module Reader615>\n/\\ n = 1") +
			tlc497Frame(2217, "3: <Break line 15, col 1 to line 15, col 40 of module Reader615>\n/\\ n = 502") +
			tlc497Frame(2186, "Finished in 10ms"))
		return 12, true
	}
	if dump == "" || strings.Contains(string(config), "INVARIANT ") || strings.Contains(string(config), "PROPERTY ") ||
		strings.Contains(string(config), "SPECIFICATION Invariant_BuggySpec") {
		return fail("trace replay became a second bug search")
	}
	vars := regexp.MustCompile(`(?m)^VARIABLES ([A-Za-z0-9_]+), ([A-Za-z0-9_]+)$`).FindStringSubmatch(string(src))
	if len(vars) != 3 {
		return fail("missing trace replay variables")
	}
	for _, want := range []string{"Safe |-> Safe", `ENABLED (Break /\ n' = (1))`, `ENABLED (Break /\ n' = (502))`, "UNCHANGED"} {
		if !strings.Contains(string(src), want) {
			return fail("trace replay omits " + want)
		}
	}
	// Read the exact trace snapshots, including n=502 outside the correct graph.
	pattern := regexp.QuoteMeta(vars[1]) + ` = "([0-9]+)"\s*/\\ n = \(([0-9]+)\)`
	rows := regexp.MustCompile(pattern).FindAllStringSubmatch(string(src), -1)
	if len(rows) != 3 || rows[0][1] != "1" || rows[0][2] != "0" || rows[1][1] != "2" || rows[1][2] != "1" || rows[2][1] != "3" || rows[2][2] != "502" {
		return fail("trace replay changed or omitted an original state")
	}
	quote := func(s string) string {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s) + `"`
	}
	var dot strings.Builder
	dot.WriteString("strict digraph DiskGraph {\nsubgraph cluster_graph {\n")
	for i, row := range rows {
		safe, planted := "TRUE", "FALSE"
		if i == 2 {
			safe = "FALSE"
		}
		if i == 1 {
			planted = "TRUE"
		}
		label := fmt.Sprintf("/\\ n = %s\n/\\ %s = %q\n/\\ %s = [Safe |-> %s, InvariantReaderPlantedAction |-> %s]", row[2], vars[1], row[1], vars[2], safe, planted)
		fmt.Fprintf(&dot, "%d [label=%s,style=filled];\n%d -> %d [label=\"Stay\"];\n", i+1, quote(label), i+1, i+1)
	}
	dot.WriteString("}\n}\n")
	if err := os.WriteFile(local(dump)+".dot", []byte(dot.String()), 0600); err != nil {
		return fail(err.Error())
	}
	fmt.Print(tlc497Frame(2262, "TLC2 Version 2.19 of 08 August 2024 (rev: 5a47802)") +
		tlc497Frame(2190, "Finished computing initial states: 3 distinct states generated at 2026-11-05 00:00:00.") +
		tlc497Frame(2193, "Model checking completed. No error has been found.") +
		tlc497Frame(2199, "6 states generated, 3 distinct states found, 0 states left on queue.") +
		tlc497Frame(2194, "The depth of the complete state graph search is 1.") +
		tlc497Frame(2186, "Finished in 10ms at (2026-11-05 00:00:00)"))
	return 0, true
}

func paths984Tools(t *testing.T) toolchain.Toolchain {
	t.Helper()
	tc, _ := reader615Tools(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nexport INVARIANT_PATHS984_DOCKER=1\nexec '" + strings.ReplaceAll(exe, "'", "'\"'\"'") + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return tc
}

func paths984Project(t *testing.T) string {
	t.Helper()
	dir := reader615Project(t, 501)
	src := strings.Replace(reader615Model, "====", "ReachedOne == n = 1\n====", 1)
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	p.Lock.Statements = append(p.Lock.Statements, project.Statement{Name: "ReachedOne", Kind: project.Witness, Says: "The model can reach one."})
	for i := range p.Lock.Statements {
		s := &p.Lock.Statements[i]
		s.SHA256, err = tla.PinHashWith(src, map[string]string{"Helper615.tla": reader615Include}, s.Name, project.Model)
		if err != nil {
			t.Fatal(err)
		}
	}
	reader615Write(t, p.ModulePath(), src)
	reader615Write(t, filepath.Join(dir, ".invariant/ratified.lock"), string(reader615JSON(t, p.Lock)))
	reader615Write(t, filepath.Join(dir, ".invariant/view.json"), reader944PartitionView(502))
	return dir
}

func paths984BugProject(t *testing.T) string {
	t.Helper()
	dir := paths984Project(t)
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	model, err := os.ReadFile(p.ModulePath())
	if err != nil {
		t.Fatal(err)
	}
	src := strings.Replace(string(model), "====", "Break == n = 1 /\\ n' = Limit + 1\n====", 1)
	p.Lock.Statements = append(p.Lock.Statements, project.Statement{Name: "Break", Kind: project.Bug, Says: "Exceed the bound.", Expect: "Safe", CodeBehavior: "hypothetical"})
	for i := range p.Lock.Statements {
		s := &p.Lock.Statements[i]
		s.SHA256, err = tla.PinHashWith(src, map[string]string{"Helper615.tla": reader615Include}, s.Name, project.Model)
		if err != nil {
			t.Fatal(err)
		}
	}
	reader615Write(t, p.ModulePath(), src)
	reader615Write(t, filepath.Join(dir, ".invariant/ratified.lock"), string(reader615JSON(t, p.Lock)))
	return dir
}

func TestLargeDisplay984KnownBugPathsOnceAtOriginalBounds(t *testing.T) {
	tc := paths984Tools(t)
	dir := paths984BugProject(t)
	var original *tlc.TraceFile
	for _, smaller := range []bool{false, true} {
		view := reader944PartitionView(502)
		mode := "paths_only"
		if smaller {
			view = strings.Replace(view, `"version":1`, `"version":1,"display_bounds":{"Limit":"2"}`, 1)
			mode = "smaller_bound"
		}
		reader615Write(t, filepath.Join(dir, ".invariant/view.json"), view)
		r := reader615Run(t, dir, tc, true)
		if !r.Passed || len(r.Bugs) != 1 || !r.Bugs[0].Caught || r.Bugs[0].Counterexample == nil {
			t.Fatalf("offline bug fixture did not retain its original caught check: %+v", r.Bugs)
		}
		if r.Reader == nil || r.Reader.Limitation == nil || len(r.Reader.Limitation.BugPaths) != 1 || r.Reader.Limitation.BugPaths[0].Status != "path" {
			t.Fatal("original limitation lost its independently evaluated bug path")
		}
		if !smaller {
			original = r.Bugs[0].Counterexample
		}
		if !reflect.DeepEqual(original, r.Bugs[0].Counterexample) || len(original.States) != 3 || original.States[2].TLA["n"] != "502" {
			t.Fatal("display work replaced the original 501-bound counterexample")
		}
		d := paths984Read(t, r)
		if d.Mode != mode || d.Original.Bounds["Limit"] != "501" || d.Original.Counts["tlc_states"] != 502 || len(d.Bugs) != 1 {
			t.Fatalf("display dropped or duplicated the original bug: %+v", d)
		}
		var bug statechart.BugPath
		if err := json.Unmarshal(d.Bugs[0], &bug); err != nil {
			t.Fatal(err)
		}
		if bug.Name != "Break" || bug.Status != "path" || bug.Source.Config.Constants["Limit"] != "501" ||
			!bytes.Equal(reader615JSON(t, bug.Trace), reader615JSON(t, original)) ||
			!bytes.Equal(reader615JSON(t, bug), reader615JSON(t, r.Reader.Limitation.BugPaths[0])) {
			t.Fatal("display bug differs from the original check, scope or retained limitation")
		}
		if smaller {
			var chart statechart.Result
			if err := json.Unmarshal(d.Chart, &chart); err != nil {
				t.Fatal(err)
			}
			if d.Shown.Bounds["Limit"] != "2" || d.Shown.Counts["tlc_states"] != 3 || chart.Report.Counts["tlc_states"] != 3 || chart.Report.Source.Config.Constants["Limit"] != "2" {
				t.Fatal("smaller chart is missing or inherited the bug's original scope")
			}
		} else if d.Shown.Bounds["Limit"] != "501" || d.Shown.Coverage != "selected_paths" {
			t.Fatal("paths-only display lost its original checked scope")
		}
		out := t.TempDir()
		if err := receipt.Write(out, r); err != nil {
			t.Fatal(err)
		}
		svg, err := os.ReadFile(filepath.Join(out, "reader.svg"))
		if err != nil {
			t.Fatal(err)
		}
		md, err := os.ReadFile(filepath.Join(out, "receipt.md"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(string(svg), "data-bug-path=") != 1 || !strings.Contains(string(svg), `data-bug-path="Break"`) {
			t.Fatal("SVG must draw the bug once, from display, despite the retained limitation slot")
		}
		panel := statechart.BugPathsMarkdown([]statechart.BugPath{bug})
		begin := strings.Index(panel, "```mermaid\n")
		if begin < 0 {
			t.Fatal("fixture has no drawable known-bug path")
		}
		end := strings.Index(panel[begin+len("```mermaid\n"):], "```")
		if end < 0 {
			t.Fatal("known-bug path has no complete Mermaid panel")
		}
		drawing := panel[begin : begin+len("```mermaid\n")+end+len("```")]
		if strings.Count(string(md), drawing) != 1 || strings.Count(string(md), "**Known-bug counterexample**") != 1 {
			t.Fatal("receipt Markdown must draw the original bug exactly once")
		}
	}
}

func TestLargeDisplay984WitnessPathsWithoutGraph(t *testing.T) {
	tc := paths984Tools(t)
	dir := paths984Project(t)
	t.Setenv("INVARIANT_READER615_GRAPH_FAIL", "1")
	r := reader615Run(t, dir, tc, true)
	d := paths984Read(t, r)
	if !r.Passed || r.Reader.Chart != nil || r.Reader.Unavailable == nil || !strings.Contains(r.Reader.Unavailable.Message, "requested reader graph failure") {
		t.Fatal("fallback erased graph diagnostic or changed verification")
	}
	if d.Mode != "paths_only" || d.Original.Counts["tlc_states"] != 502 || d.Original.Coverage != "complete" || d.Shown.Coverage != "selected_paths" || d.Shown.Bounds["Limit"] != "501" || len(d.Paths) != 1 {
		t.Fatalf("lost path scope: %+v", d)
	}
	path := d.Paths[0]
	if path.Name != "ReachedOne" || path.Says != "The model can reach one." || path.Trace == nil || len(path.Trace.States) != 2 || path.Trace.States[0].TLA["n"] != "0" || path.Trace.States[1].TLA["n"] != "1" || path.Source.Config.Constants["Limit"] != "501" {
		t.Fatalf("fabricated or altered witness path: %+v", path)
	}
	var saved struct {
		Witnesses []struct {
			Trace *tlc.TraceFile `json:"trace"`
		} `json:"witnesses"`
	}
	if err := json.Unmarshal(reader615JSON(t, r), &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Witnesses) != 1 || !reflect.DeepEqual(path.Trace, saved.Witnesses[0].Trace) {
		t.Fatal("witness trace depended on an output directory")
	}
	md := receipt.Markdown(r)
	svg, err := r.Reader.SVG()
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{md, svg} {
		for _, want := range []string{"paths only", "ReachedOne", "501", "502", "coverage"} {
			if !strings.Contains(text, want) {
				t.Fatalf("path rendering omits %q", want)
			}
		}
		if strings.Contains(text, "Unavailable model actions:") || strings.Contains(text, "complete explored model") {
			t.Fatal("selected paths claimed a complete action inventory")
		}
	}
	var without map[string]any
	if err := json.Unmarshal(reader615JSON(t, r), &without); err != nil {
		t.Fatal(err)
	}
	delete(without["witnesses"].([]any)[0].(map[string]any), "trace")
	var historical verify.Report
	if err := json.Unmarshal(reader615JSON(t, without), &historical); err != nil {
		t.Fatal(err)
	}
	if verify.Fingerprint(historical) != r.Fingerprint {
		t.Fatal("retained witness trace changed verification identity")
	}
	out := t.TempDir()
	if err := receipt.Write(out, r); err != nil {
		t.Fatal(err)
	}
	reader944Archive(t, r)
	// Full-chart receipts retain the same successful witness trace too; the
	// additive receipt field changes neither verification identity nor the
	// existing full-chart reader encoding.
	t.Setenv("INVARIANT_READER615_GRAPH_FAIL", "")
	reader615Write(t, filepath.Join(dir, ".invariant/view.json"), reader615View)
	full := reader615Run(t, dir, tc, true)
	if !full.Passed || full.Reader == nil || full.Reader.Chart == nil || full.Fingerprint != r.Fingerprint {
		t.Fatal("full-chart witness changed verification identity or chart admission")
	}
	var fullSaved struct {
		Witnesses []struct {
			Trace *tlc.TraceFile `json:"trace"`
		} `json:"witnesses"`
	}
	if err := json.Unmarshal(reader615JSON(t, full), &fullSaved); err != nil {
		t.Fatal(err)
	}
	if len(fullSaved.Witnesses) != 1 || !reflect.DeepEqual(fullSaved.Witnesses[0].Trace, path.Trace) {
		t.Fatal("full-chart receipt lost the successful witness trace")
	}
	if err := json.Unmarshal(reader615JSON(t, full), &without); err != nil {
		t.Fatal(err)
	}
	delete(without["witnesses"].([]any)[0].(map[string]any), "trace")
	var fullWithoutTrace verify.Report
	if err := json.Unmarshal(reader615JSON(t, without), &fullWithoutTrace); err != nil {
		t.Fatal(err)
	}
	if verify.Fingerprint(fullWithoutTrace) != full.Fingerprint {
		t.Fatal("full-chart witness trace entered verification identity")
	}
	reader615Write(t, filepath.Join(dir, ".invariant/view.json"), reader944PartitionView(502))
	t.Setenv("INVARIANT_READER615_GRAPH_FAIL", "1")
	// Unknown full counts are not the two states visited by this witness.
	t.Setenv("PATHS984_UNKNOWN", "1")
	failed := reader615Run(t, dir, tc, true)
	fd := paths984Read(t, failed)
	if failed.Passed || failed.Design.Passed || fd.Mode != "paths_only" || fd.Original.Coverage != "unknown" || len(fd.Paths) != 1 {
		t.Fatal("failed design became passing or hid its independent path")
	}
	if _, present := fd.Original.Counts["tlc_states"]; present {
		t.Fatal("unknown full reachable count was invented")
	}
	if failed.Reader.Unavailable == nil {
		t.Fatal("failed full check diagnostic disappeared")
	}
}

func TestLargeDisplay984CancelledDisplayDoesNotPublishFallback(t *testing.T) {
	tc := paths984Tools(t)
	dir := paths984Project(t)
	view := strings.Replace(reader944PartitionView(502), `"version":1`, `"version":1,"display_bounds":{"Limit":"2"}`, 1)
	reader615Write(t, filepath.Join(dir, ".invariant/view.json"), view)
	prior := reader615Run(t, dir, tc, true)
	if paths984Read(t, prior).Mode != "smaller_bound" {
		t.Fatal("setup did not independently obtain a smaller chart")
	}
	out := t.TempDir()
	if err := receipt.Write(out, prior); err != nil {
		t.Fatal(err)
	}
	hold := t.TempDir()
	t.Setenv("PATHS984_HOLD", hold)
	defer os.WriteFile(filepath.Join(hold, "release"), nil, 0600)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	type result struct {
		report *verify.Report
		err    error
	}
	done := make(chan result, 1)
	go func() { r, err := verify.RunModel(ctx, dir, tc); done <- result{r, err} }()
	deadline := time.After(60 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(hold, "started")); err == nil {
			break
		}
		select {
		case got := <-done:
			t.Fatalf("display finished before cancellation: %v", got.err)
		case <-deadline:
			t.Fatal("smaller graph never started")
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	select {
	case got := <-done:
		if got.report == nil || got.report.Reader == nil {
			if got.err == nil {
				t.Fatal("cancelled check reported success")
			}
			break
		}
		var rr struct {
			Display json.RawMessage `json:"display"`
		}
		if err := json.Unmarshal(reader615JSON(t, got.report.Reader), &rr); err != nil {
			t.Fatal(err)
		}
		if len(rr.Display) != 0 && string(rr.Display) != "null" || got.report.Reader.Chart != nil {
			t.Fatal("cancelled work published stale chart or fallback")
		}
		if err := receipt.Write(out, got.report); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(out, "reader.svg")); !os.IsNotExist(err) {
			t.Fatal("cancelled receipt refresh retained stale SVG")
		}
	case <-time.After(60 * time.Second):
		t.Fatal("cancellation did not join display cleanup")
	}
	t.Setenv("PATHS984_HOLD", "")
	fresh := reader615Run(t, dir, tc, true)
	if paths984Read(t, fresh).Mode != "smaller_bound" {
		t.Fatal("cancelled work poisoned fresh checking")
	}
	if !bytes.Equal(reader615JSON(t, fresh.Reader), reader615JSON(t, prior.Reader)) {
		t.Fatal("retry reused an incomplete or stale display")
	}
}

// The builder adds only this registration to statechart_integration_test.go:
// func TestLargeDisplay984PinnedTLCIntegration(t *testing.T) { largeDisplay984Real(t) }
// Its existing registrations remain unchanged.
// Existing integration shards must run it; missing Docker/tools fail, not skip.
func largeDisplay984Real(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	tc, err := toolchain.Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ws := t.TempDir()
	src := strings.Replace(reader615Model, "====", "ReachedOne == n = 1\nBreak == n = 1 /\\ n' = Limit + 1\n====", 1)
	draft := map[string]any{"name": "Large display", "slug": "large-display", "module": "Reader615", "package": "machine", "bounds": map[string]string{"Limit": "501"}, "statements": []project.Statement{
		{Name: "Spec", Kind: project.Spec, Says: "Advance, reset or poll."}, {Name: "Safe", Kind: project.Invariant, Says: "Stay within the bound."}, {Name: "ReachedOne", Kind: project.Witness, Says: "Reach one."}, {Name: "Break", Kind: project.Bug, Says: "Exceed the bound.", Expect: "Safe", CodeBehavior: "hypothetical"},
	}}
	for name, text := range map[string]string{"proposal.json": string(reader615JSON(t, draft)), "Reader615.tla": src, "Helper615.tla": reader615Include} {
		reader615Write(t, filepath.Join(ws, name), text)
	}
	for _, smaller := range []bool{false, true} {
		view := reader944PartitionView(502)
		if smaller {
			view = strings.Replace(view, `"version":1`, `"version":1,"display_bounds":{"Limit":"2"}`, 1)
		}
		reader615Write(t, filepath.Join(ws, "view.json"), view)
		p, r, err := formalize.Check(ctx, ws, tc)
		if err != nil || r == nil || !r.Passed {
			t.Fatalf("real display: %v", err)
		}
		d := paths984Read(t, r)
		mode := "paths_only"
		if smaller {
			mode = "smaller_bound"
		}
		if d.Mode != mode || len(d.Paths) != 1 || len(d.Bugs) != 1 || d.Original.Counts["tlc_states"] != 502 {
			t.Fatalf("real paths or counts lost: %+v", d)
		}
		var bug struct {
			Source struct{ Config tlc.Config }
			Trace  *tlc.TraceFile
		}
		if err := json.Unmarshal(d.Bugs[0], &bug); err != nil {
			t.Fatal(err)
		}
		if bug.Trace == nil || len(bug.Trace.States) != 3 || bug.Trace.States[2].TLA["n"] != "502" || bug.Source.Config.Constants["Limit"] != "501" {
			t.Fatal("smaller display replaced original bug trace or scope")
		}
		if err := p.ValidateReader(); err != nil {
			t.Fatal(err)
		}
		if err := receipt.Write(t.TempDir(), r); err != nil {
			t.Fatal(err)
		}
	}
}
