package dashboard

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/statechart"
)

func TestEmptyDisplay1005IsHonestOnDashboard(t *testing.T) {
	f := reader963Limited(t, "projected_states")
	r := f.Report.Reader
	d := &statechart.Display{Mode: "paths_only", Reason: r.Limitation.Description(), Source: r.Limitation.Source,
		Snapshot: statechart.BugSnapshot{Model: r.Inputs.Model, View: r.Inputs.View, Includes: r.Inputs.Includes},
		Original: statechart.DisplayScope{Bounds: f.Lock.Bounds, Counts: map[string]int64{"tlc_states": f.Report.Design.DistinctStates, "tlc_generated_states": f.Report.Design.StatesGenerated}, Coverage: "complete"},
		Shown:    statechart.DisplayScope{Bounds: f.Lock.Bounds, Coverage: "none"}}
	r.Display = d
	f.bind(t)
	if err := f.Report.ValidateDisplay(f.Lock, f.Files[".invariant/view.json"]); err != nil {
		t.Fatal("invalid empty display fixture", err)
	}
	before := reader631JSON(t, f.Report)
	page := makeReader(receipt723Evidence(t, f))
	if page.presentation.Status != "paths_only" || page.presentation.SVG != "" || len(page.svg) != 0 {
		t.Fatalf("empty display changed its mode or advertised an image: %+v", page.presentation)
	}
	var wire struct {
		EmptyDisplay bool `json:"empty_display"`
	}
	if err := json.Unmarshal(reader631JSON(t, page.presentation), &wire); err != nil {
		t.Fatal(err)
	}
	if !wire.EmptyDisplay {
		t.Error("project tile has no structured indication that the display is empty")
	}
	for _, text := range []string{d.Label(), d.Markdown(), page.presentation.Message, string(page.html)} {
		if !strings.Contains(strings.ToLower(text), "nothing to show") {
			t.Errorf("empty display does not say nothing to show: %.200s", text)
		}
	}
	if strings.Contains(strings.ToLower(page.presentation.Message), "paths only") {
		t.Errorf("empty display still advertises paths: %s", page.presentation.Message)
	}
	for _, want := range []string{"Original", "Display", "coverage complete", "coverage none", "Limit = 24759"} {
		if !strings.Contains(page.presentation.Message, want) {
			t.Errorf("empty display message lost %q", want)
		}
	}
	if !bytes.Equal(before, reader631JSON(t, f.Report)) {
		t.Fatal("presentation rewrote receipt evidence")
	}
	paths := *d
	paths.Paths = []statechart.ReachabilityPath{{Name: "Reached"}}
	paths.Shown.Coverage = "selected_paths"
	if paths.Label() != "paths only" || !strings.Contains(readerDisplayMessage(&paths, nil), "paths only") {
		t.Fatal("nonempty path display lost its established label")
	}
	small := *d
	small.Mode, small.Chart = "smaller_bound", &statechart.Result{}
	if small.Label() != "smaller-bound chart" {
		t.Fatal("smaller display lost its established label")
	}
	// Known-bug diagnostics remain drawable evidence even without a path.
	diagnostic := *d
	diagnostic.BugPaths = []statechart.BugPath{{Status: "diagnostic"}}
	if !diagnostic.Drawable() || strings.Contains(diagnostic.Label(), "nothing to show") {
		t.Fatal("retained diagnostic was mistaken for an empty display")
	}
}
