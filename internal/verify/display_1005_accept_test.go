package verify_test

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/receipt"
	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/tla"
	"github.com/gitdek/invariant/internal/verify"
)

func snapshot1005(t *testing.T, dir string, r *verify.Report, name string) statechart.ComparisonSnapshot {
	t.Helper()
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	model, err := os.ReadFile(p.ModulePath())
	if err != nil {
		t.Fatal(err)
	}
	view, err := os.ReadFile(filepath.Join(dir, ".invariant/view.json"))
	if err != nil {
		t.Fatal(err)
	}
	includes, err := tla.Siblings(filepath.Dir(p.ModulePath()), filepath.Base(p.ModulePath()))
	if err != nil {
		t.Fatal(err)
	}
	return statechart.ComparisonSnapshot{Kind: "proposal", Name: name, Module: p.ModuleName(), Model: string(model), View: string(view), Includes: includes, Lock: p.Lock,
		Chart: r.Reader.Chart, Limitation: r.Reader.Limitation, Display: r.Reader.Display}
}

// Read visible XML text; a reason hidden in JSON metadata is not a note.
func text1005(t *testing.T, svg string) string {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(svg))
	var b strings.Builder
	inText := false
	for {
		token, err := d.Token()
		if err == io.EOF {
			return b.String()
		}
		if err != nil {
			t.Fatal("invalid native SVG", err)
		}
		switch v := token.(type) {
		case xml.StartElement:
			if v.Name.Local == "text" {
				inText = true
			}
		case xml.EndElement:
			if v.Name.Local == "text" {
				inText = false
				b.WriteByte('\n')
			}
		case xml.CharData:
			if inText {
				b.Write(v)
			}
		}
	}
}

func TestFinalEmptyDisplay1005SurvivesComparison(t *testing.T) {
	tc, _ := reader615Tools(t)
	dir := reader615Project(t, 501)
	reader615Write(t, filepath.Join(dir, ".invariant/view.json"), reader944PartitionView(502))
	report := reader615Run(t, dir, tc, true)
	if report.Reader == nil || report.Reader.Display == nil || report.Reader.Display.Drawable() {
		t.Fatal("fixture must have an empty display")
	}
	a := snapshot1005(t, dir, report, "Retained baseline")
	b := a
	b.Name = "Retained candidate"
	c, err := statechart.Compare(a, b)
	if err != nil {
		t.Fatal(err)
	}
	r := report.Reader
	const finalReason = "Final model has no selected paths to draw."
	r.Display.Reason = finalReason
	if svg, err := r.SVG(); err != nil || svg != "" {
		t.Fatal("standalone empty display acquired an image", err)
	}
	for _, diagnostic := range []bool{false, true} {
		r.Comparison, r.ComparisonDiagnostic = c, nil
		if diagnostic {
			r.Comparison, r.ComparisonDiagnostic = nil, &verify.ReaderDiagnostic{Code: "comparison_evidence", Message: "Retained comparison is damaged."}
		}
		before := reader615JSON(t, r)
		svg, err := r.SVG()
		if err != nil {
			t.Fatal(err)
		}
		visible := text1005(t, svg)
		for _, want := range []string{finalReason, "Final model", "Original bounds: Limit = 501", "Original coverage: complete", "Display coverage: none", "nothing to show"} {
			if !strings.Contains(strings.ToLower(visible), strings.ToLower(want)) {
				t.Errorf("diagnostic=%t: final display note omits %q", diagnostic, want)
			}
		}
		if !bytes.Equal(before, reader615JSON(t, r)) {
			t.Fatal("drawing the final note mutated the reader")
		}
	}
}

func TestFinalDisplay1005DrawsOnceWhenCandidateMatches(t *testing.T) {
	tc := paths984Tools(t)
	for _, smaller := range []bool{false, true} {
		dir := paths984BugProject(t)
		if smaller {
			reader615Write(t, filepath.Join(dir, ".invariant/view.json"), strings.Replace(reader944PartitionView(502), `"version":1`, `"version":1,"display_bounds":{"Limit":"2"}`, 1))
		}
		proposed := reader615Run(t, dir, tc, true)
		a := snapshot1005(t, dir, proposed, "Retained baseline")
		b := a
		b.Name = "Retained candidate"
		c, err := statechart.Compare(a, b)
		if err != nil {
			t.Fatal(err)
		}
		reader615Write(t, filepath.Join(dir, ".invariant/comparison.json"), string(reader615JSON(t, c)))
		final := reader615Run(t, dir, tc, true)
		r := final.Reader
		if !final.Passed || r == nil || r.Comparison == nil || r.ComparisonDiagnostic != nil || r.Display == nil || len(r.Display.Paths) != 1 || len(r.Display.BugPaths) != 1 {
			t.Fatal("fixture lost checked comparison, witness or bug evidence")
		}
		if !bytes.Equal(reader615JSON(t, r.Display), reader615JSON(t, r.Comparison.Candidate.Display)) {
			t.Fatal("fixture must independently reproduce the candidate display")
		}
		before := reader615JSON(t, final)
		out := t.TempDir()
		if err := receipt.Write(out, final); err != nil {
			t.Fatal(err)
		}
		svg, err := os.ReadFile(filepath.Join(out, "reader.svg"))
		if err != nil {
			t.Fatal(err)
		}
		for _, marker := range []string{`data-bug-path="Break"`, `data-witness-path="ReachedOne"`} {
			if n := strings.Count(string(svg), marker); n != 2 {
				t.Errorf("smaller=%t: %s appears %d times; baseline and candidate/final need one each", smaller, marker, n)
			}
		}
		visible := strings.ToLower(text1005(t, string(svg)))
		for _, want := range []string{"retained baseline", "retained candidate", "final", "candidate", "independently checked"} {
			if !strings.Contains(visible, want) {
				t.Errorf("shared display lost %q context", want)
			}
		}
		if !bytes.Equal(before, reader615JSON(t, final)) || verify.Fingerprint(*final) != final.Fingerprint {
			t.Fatal("rendering changed retained evidence or verification identity")
		}
		// Matching source hashes alone are insufficient: the final result may
		// have different evidence or tools even for the same source snapshot.
		for name, edit := range map[string]func(*verify.Reader){
			"reason":  func(r *verify.Reader) { r.Display.Reason += " A different final exploration." },
			"tool":    func(r *verify.Reader) { r.Display.Source.Tool.Image += "-different" },
			"model":   func(r *verify.Reader) { r.Inputs.Model = "sha256:" + strings.Repeat("f", 64) },
			"view":    func(r *verify.Reader) { r.Inputs.View = "sha256:" + strings.Repeat("e", 64) },
			"include": func(r *verify.Reader) { r.Inputs.Includes["Helper615.tla"] = "sha256:" + strings.Repeat("d", 64) },
		} {
			var changed verify.Reader
			if err := json.Unmarshal(reader615JSON(t, r), &changed); err != nil {
				t.Fatal(err)
			}
			edit(&changed)
			different, err := changed.SVG()
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(different, `data-bug-path="Break"`) != 3 || strings.Count(different, `data-witness-path="ReachedOne"`) != 3 {
				t.Errorf("%s: different final display was suppressed", name)
			}
		}
	}
}
