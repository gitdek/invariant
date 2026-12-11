package verify_test

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/verify"
)

func TestFinalDisplay1005RequiresCompleteCandidateEvidence(t *testing.T) {
	tc := paths984Tools(t)
	dir := paths984BugProject(t)
	report := reader615Run(t, dir, tc, true)
	a := snapshot1005(t, dir, report, "Baseline")
	b := a
	b.Name = "Candidate"
	c, err := statechart.Compare(a, b)
	if err != nil {
		t.Fatal(err)
	}
	r := report.Reader
	r.Comparison = c
	before := reader615JSON(t, r)
	for name, edit := range map[string]func(*verify.Reader){
		"module": func(r *verify.Reader) { r.Inputs.Module = "Other" },
		"scope":  func(r *verify.Reader) { r.Display.Original.Counts["tlc_states"]++ },
		"path":   func(r *verify.Reader) { r.Display.Paths[0].States[0].Label += " different" },
		"bug":    func(r *verify.Reader) { r.Display.BugPaths[0].States[0].Label += " different" },
	} {
		t.Run(name, func(t *testing.T) {
			var changed verify.Reader
			if err := json.Unmarshal(before, &changed); err != nil {
				t.Fatal(err)
			}
			edit(&changed)
			retained := reader615JSON(t, &changed)
			svg, err := changed.SVG()
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(svg, `data-witness-path="ReachedOne"`) != 3 || strings.Count(svg, `data-bug-path="Break"`) != 3 {
				t.Fatal("different final evidence was not drawn separately")
			}
			if !strings.Contains(text1005(t, svg), "Independently checked final-model display") {
				t.Fatal("different final display lost its context")
			}
			if !bytes.Equal(retained, reader615JSON(t, &changed)) {
				t.Fatal("rendering changed retained evidence")
			}
		})
	}
	if !bytes.Equal(before, reader615JSON(t, r)) {
		t.Fatal("drawing separate final evidence changed original reader")
	}
}

func TestFinalDisplay1005SharesEmptyCandidateNote(t *testing.T) {
	tc, _ := reader615Tools(t)
	dir := reader615Project(t, 501)
	reader615Write(t, filepath.Join(dir, ".invariant/view.json"), reader944PartitionView(502))
	report := reader615Run(t, dir, tc, true)
	r := report.Reader
	if r == nil || r.Display == nil || r.Display.Drawable() {
		t.Fatal("fixture must have an empty display")
	}
	a := snapshot1005(t, dir, report, "Baseline")
	b := a
	b.Name = "Candidate"
	c, err := statechart.Compare(a, b)
	if err != nil {
		t.Fatal(err)
	}
	r.Comparison = c
	before := reader615JSON(t, r)
	svg, err := r.SVG()
	if err != nil {
		t.Fatal(err)
	}
	visible := text1005(t, svg)
	for _, want := range []string{"candidate display", "independently checked final-model display", "Final model:", r.Display.Reason, "nothing to show", "Original bounds: Limit = 501", "Display coverage: none"} {
		if !strings.Contains(visible, want) {
			t.Errorf("shared empty display lost %q", want)
		}
	}
	if strings.Count(visible, r.Display.Reason) != 2 {
		t.Fatal("empty final display needs only the baseline and shared candidate notes")
	}
	if !bytes.Equal(before, reader615JSON(t, r)) {
		t.Fatal("drawing a shared empty note changed the reader")
	}
}
