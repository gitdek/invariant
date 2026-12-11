package dashboard

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/toolchain"
	"github.com/gitdek/invariant/internal/verify"
)

func display1005ArchiveFixture(t *testing.T, tc toolchain.Toolchain, mode string) reader631Fixture {
	t.Helper()
	draft := dashboard984Draft(t, "2")
	if mode != "empty" {
		for i := range 2 {
			m := preview639Input(draft, 0, i)["model"].(map[string]any)
			m["module_text"] = strings.Replace(reader603Model, "====", "ReachedOne == n = 1\n====", 1)
			m["statements"] = append(m["statements"].([]any), map[string]any{"name": "ReachedOne", "kind": project.Witness, "says": "Reach one."})
		}
	}
	ws := t.TempDir()
	preview639Write(t, ws, draft)
	p := preview639Checked(t, ws, tc)
	i := 1
	if mode == "smaller_bound" {
		i = 0
	}
	m := p.Forks[0].Options[i].Preview.Model
	dir := t.TempDir()
	if err := m.Write(dir, "request", nil); err != nil {
		t.Fatal(err)
	}
	r, err := verify.RunModel(t.Context(), dir, tc)
	if err != nil || !r.Passed || r.Reader.Display == nil {
		t.Fatal("invalid display fixture", err)
	}
	jar, err := os.ReadFile(tc.TLCJar)
	if err != nil {
		t.Fatal(err)
	}
	r.Toolchain.TLCJarSHA256 = fmt.Sprintf("%x", sha256.Sum256(jar))
	f := reader631Fixture{Dir: "examples/reader", Manifest: m.Manifest(), Lock: project.Lock{Bounds: m.Bounds, Statements: m.Statements}, Report: r, Files: map[string][]byte{
		m.Manifest().Module: []byte(m.ModuleText), ".invariant/specs/Helper603.tla": []byte(reader603Include), ".invariant/view.json": []byte(m.View),
	}}
	f.bind(t)
	a := statechart.ComparisonSnapshot{Kind: "proposal", Name: "Retained baseline", Module: r.Reader.Inputs.Module,
		Model: m.ModuleText, View: m.View, Includes: map[string]string{}, Lock: f.Lock,
		Limitation: r.Reader.Limitation, Display: r.Reader.Display}
	for name := range r.Reader.Inputs.Includes {
		a.Includes[name] = string(f.Files[path.Join(path.Dir(f.Manifest.Module), name)])
	}
	b := a
	b.Name = "Retained candidate"
	c, err := statechart.Compare(a, b)
	if err != nil {
		t.Fatal(err)
	}
	r.Reader.Comparison = c
	f.Files[".invariant/comparison.json"] = reader631JSON(t, c)
	f.bind(t)
	if status, message, _ := receipt723Evidence(t, f).checked(); status != r.Reader.Display.Mode {
		t.Fatalf("invalid comparison fixture: %s %s", status, message)
	}
	return f
}

// Preserve the pre-#1005 renderer's composition here independently of the
// compatibility validator: notes, comparison, then an untitled final display.
// Its empty comparison report called both sides paths only.
func display1005OriginalSVG(t *testing.T, r *verify.Reader) string {
	t.Helper()
	notes, err := statechart.TextSVG(r.ComparisonNotes())
	if err != nil {
		t.Fatal(err)
	}
	parts := []string{notes}
	if c := r.Comparison; c != nil {
		comparison, err := c.SVG()
		if !c.Baseline.Display.Drawable() && !c.Candidate.Display.Drawable() {
			lines := []string{"Proposal comparison", "Legend: added (green, solid); removed (red, dashed); changed retains before and after evidence."}
			lines = append(lines, c.Qualifications()...)
			for i, s := range []statechart.ComparisonSnapshot{c.Baseline, c.Candidate} {
				id, side := c.BaselineIdentity, "Baseline"
				if i == 1 {
					id, side = c.CandidateIdentity, "Candidate"
				}
				lines = append(lines, side+": "+s.Name, "Model: "+id.ModelSHA256, "View: "+id.ViewSHA256, "Lock: "+id.LockSHA256, "Proposal: "+id.ProposalHash)
				d := s.Display
				lines = append(lines, "Display mode: paths only", d.Reason)
				for i, scope := range []statechart.DisplayScope{d.Original, d.Shown} {
					name := "Original"
					if i == 1 {
						name = "Display"
					}
					var bounds []string
					for _, key := range slices.Sorted(maps.Keys(scope.Bounds)) {
						bounds = append(bounds, key+" = "+scope.Bounds[key])
					}
					lines = append(lines, name+" bounds: "+strings.Join(bounds, ", "), name+" coverage: "+scope.Coverage)
					for _, key := range slices.Sorted(maps.Keys(scope.Counts)) {
						lines = append(lines, fmt.Sprintf("%s %s: %d", name, key, scope.Counts[key]))
					}
				}
				lines = append(lines, "Original module: "+d.Source.Module, "Original TLC: "+d.Source.TLC,
					"Original Java image: "+d.Source.Tool.Image, "Original TLC jar SHA-256: "+d.Source.Tool.JarSHA256,
					"Model: "+d.Snapshot.Model, "View: "+d.Snapshot.View)
				for _, name := range slices.Sorted(maps.Keys(d.Snapshot.Includes)) {
					lines = append(lines, "Include "+name+": "+d.Snapshot.Includes[name])
				}
				lines = append(lines, "Display evidence adds no proof claim and does not change verification bounds or verdicts.")
				for _, name := range slices.Sorted(maps.Keys(id.Includes)) {
					lines = append(lines, "Include "+name+": "+id.Includes[name])
				}
				lines = append(lines, side+" checked bounds:")
				for _, name := range slices.Sorted(maps.Keys(s.Lock.Bounds)) {
					lines = append(lines, name+" = "+s.Lock.Bounds[name])
				}
				lines = append(lines, s.Limitation.Description())
			}
			comparison, err = statechart.TextSVG(lines)
			if err == nil {
				comparison, err = statechart.StackSVG(comparison)
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		parts = append(parts, comparison)
	}
	final := *r
	final.Comparison, final.ComparisonDiagnostic = nil, nil
	svg, err := final.SVG()
	if err != nil {
		t.Fatal(err)
	}
	if svg != "" {
		parts = append(parts, svg)
	}
	svg, err = statechart.StackSVG(parts...)
	if err != nil {
		t.Fatal(err)
	}
	return svg
}

func TestDisplay1005PreviousArchivesRemainReadable(t *testing.T) {
	tc := display984ReviewTools(t)
	for _, mode := range []string{"paths_only", "smaller_bound", "empty"} {
		f := display1005ArchiveFixture(t, tc, mode)
		for _, outcome := range []string{"shared", "different final", "diagnostic"} {
			t.Run(mode+"/"+outcome, func(t *testing.T) {
				f := receipt723Clone(t, f)
				r := f.Report.Reader
				if outcome == "different final" {
					r.Display.Reason += " Independent final exploration."
				}
				if outcome == "diagnostic" {
					f.Files[".invariant/comparison.json"] = []byte(`{"version":`)
					r.Comparison, r.ComparisonDiagnostic = verify.CapturedComparison(f.Files[".invariant/comparison.json"], nil, f.Lock)
				}
				f.bind(t)
				before := reader631JSON(t, f.Report)
				old := display1005OriginalSVG(t, r)
				current, err := r.SVG()
				if err != nil || current == old {
					t.Fatal("fixture must cross a renderer change", err)
				}
				for _, damage := range []string{"none", "text", "wrapper"} {
					t.Run(damage, func(t *testing.T) {
						svg := old
						if damage == "text" {
							svg = strings.Replace(svg, "Original bounds:", "Changed bounds:", 1)
							if svg == old {
								svg = strings.Replace(svg, "comparison_evidence", "changed_evidence", 1)
							}
						}
						if damage == "wrapper" {
							svg = strings.Replace(svg, `<g transform=`, `<g opacity="0" transform=`, 1)
						}
						if damage != "none" && svg == old {
							t.Fatal("ineffective archive damage")
						}
						s, _, p := receipt723Load(t, f, func(entries map[string][]byte) { entries["reader/reader.svg"] = []byte(svg) })
						for _, server := range []*Server{s, receipt723Restart(t, s, p, f)} {
							if damage != "none" {
								reader631Diagnostic(t, server, p, "artifact_mismatch")
								continue
							}
							if p.Status != r.Display.Mode || p.SVG == "" {
								t.Fatalf("old archive lost its display: %+v", p)
							}
							if got := receipt723HTTP(t, server, p.SVG); string(got) != current {
								t.Fatal("accepted archive was not redrawn with the current renderer")
							}
						}
					})
				}
				if !bytes.Equal(before, reader631JSON(t, f.Report)) {
					t.Fatal("archive upgrade mutated original evidence")
				}
			})
		}
	}
}

func TestDisplay1005SharedArchiveComparisonFallback(t *testing.T) {
	tc := display984ReviewTools(t)
	for _, mode := range []string{"paths_only", "smaller_bound", "empty"} {
		f := display1005ArchiveFixture(t, tc, mode)
		for _, previous := range []bool{false, true} {
			original, err := f.Report.Reader.SVG()
			if err != nil {
				t.Fatal(err)
			}
			if previous {
				original = display1005OriginalSVG(t, f.Report.Reader)
			}
			for _, comparison := range []string{"captured", "omitted", "damaged", "both"} {
				for _, damage := range []string{"none", "drawing", "wrapper", "height", "unrelated"} {
					t.Run(fmt.Sprintf("%s/previous=%t/%s/%s", mode, previous, comparison, damage), func(t *testing.T) {
						f := receipt723Clone(t, f)
						if comparison == "captured" || comparison == "both" {
							f.Files[".invariant/comparison.json"] = []byte(`{"version":`)
						}
						s, _, p := receipt723Load(t, f, func(entries map[string][]byte) {
							if comparison != "captured" {
								receipt723EditRecord(t, f.Lock, entries, func(r *verify.Reader) {
									if comparison == "damaged" {
										r.Comparison.Candidate.Display.Reason += " Damaged comparison."
									} else {
										r.Comparison = nil
									}
								})
							}
							svg := original
							switch damage {
							case "drawing":
								if mode == "empty" {
									at := strings.LastIndex(svg, "Original bounds:")
									svg = svg[:at] + strings.Replace(svg[at:], "Original bounds:", "Changed bounds:", 1)
								} else {
									at := strings.Index(svg, `data-witness-index="2"`)
									if previous {
										at = strings.LastIndex(svg, `data-witness-index="2"`)
									}
									svg = svg[:at] + strings.Replace(svg[at:], `data-witness-index="2"`, `data-witness-index="9"`, 1)
								}
							case "wrapper":
								svg = strings.ReplaceAll(svg, `<g transform=`, `<g opacity="0" transform=`)
							case "height":
								svg = strings.Replace(svg, `height="`, `height="9`, 1)
							case "unrelated":
								svg = `<svg xmlns="http://www.w3.org/2000/svg"><text>Other evidence</text></svg>`
							}
							if damage != "none" && svg == original {
								t.Fatal("ineffective final drawing damage")
							}
							entries["reader/reader.svg"] = []byte(svg)
						})
						for _, server := range []*Server{s, receipt723Restart(t, s, p, f)} {
							if damage != "none" {
								reader631Diagnostic(t, server, p, "artifact_mismatch")
								continue
							}
							if p.Status != f.Report.Reader.Display.Mode || p.SVG == "" {
								t.Fatalf("optional comparison damage hid final evidence: %+v", p)
							}
							svg := string(receipt723HTTP(t, server, p.SVG))
							paths := 1
							if mode == "empty" {
								paths = 0
								if !strings.Contains(svg, "nothing to show") {
									t.Fatal("fallback lost the empty final display note")
								}
							}
							if strings.Count(svg, `data-witness-path="ReachedOne"`) != paths || !strings.Contains(svg, "Independently checked final-model display") || strings.Contains(svg, "Retained baseline") {
								t.Fatal("fallback did not redraw only the independent final display")
							}
							if !strings.Contains(readerFoldedComparison(t, receipt723HTTP(t, server, p.Page)), "comparison_evidence") {
								t.Fatal("fallback lost comparison diagnostic")
							}
						}
					})
				}
			}
		}
	}
}

func TestDisplay1005SeparateFinalTitleRemainsChecked(t *testing.T) {
	tc := display984ReviewTools(t)
	f := display1005ArchiveFixture(t, tc, "smaller_bound")
	for _, diagnostic := range []bool{false, true} {
		for _, damage := range []bool{false, true} {
			t.Run(fmt.Sprintf("diagnostic=%t/damage=%t", diagnostic, damage), func(t *testing.T) {
				f := receipt723Clone(t, f)
				f.Report.Reader.Display.Reason += " Separate final exploration."
				if diagnostic {
					f.Files[".invariant/comparison.json"] = []byte(`{"version":`)
					f.Report.Reader.Comparison, f.Report.Reader.ComparisonDiagnostic = verify.CapturedComparison(f.Files[".invariant/comparison.json"], nil, f.Lock)
				}
				f.bind(t)
				s, _, p := receipt723Load(t, f, func(entries map[string][]byte) {
					if !diagnostic {
						receipt723EditRecord(t, f.Lock, entries, func(r *verify.Reader) { r.Comparison = nil })
					}
					if damage {
						before := string(entries["reader/reader.svg"])
						after := strings.Replace(before, "Independently checked final-model display", "Changed final display", 1)
						if before == after {
							t.Fatal("fixture has no separate final title")
						}
						entries["reader/reader.svg"] = []byte(after)
					}
				})
				if damage {
					reader631Diagnostic(t, s, p, "artifact_mismatch")
				} else if p.Status != "smaller_bound" || p.SVG == "" {
					t.Fatalf("valid separate final display was rejected: %+v", p)
				}
			})
		}
	}
	t.Run("previous comparison budget report", func(t *testing.T) {
		final := *f.Report.Reader
		final.Comparison, final.ComparisonDiagnostic = nil, nil
		display, err := final.SVG()
		if err != nil {
			t.Fatal(err)
		}
		notes, err := statechart.TextSVG(f.Report.Reader.ComparisonNotes())
		if err != nil {
			t.Fatal(err)
		}
		report, err := statechart.TextSVG([]string{"Proposal comparison", "Comparison evidence exceeds its complete output budget. Independently checked sources are retained; no partial delta is shown."})
		if err != nil {
			t.Fatal(err)
		}
		archived, err := statechart.StackSVG(notes, report, display)
		if err != nil || !readerCompanionMatches(&final, []byte(archived), true) {
			t.Fatal("previous text-only comparison hid an intact final display", err)
		}
		damaged := strings.Replace(archived, `data-witness-index="2"`, `data-witness-index="9"`, 1)
		if damaged == archived || readerCompanionMatches(&final, []byte(damaged), true) {
			t.Fatal("previous text-only comparison masked a changed final drawing")
		}
	})
}
