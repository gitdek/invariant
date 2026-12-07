package dashboard

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/toolchain"
	"github.com/gitdek/invariant/internal/verify"
)

// Extend only the witness search; graph completion and invariant replay still
// use the original fake and the production reader.
func TestDisplay984ReviewDocker(t *testing.T) {
	if os.Getenv("INVARIANT_DISPLAY984_REVIEW_DOCKER") != "1" {
		return
	}
	var args []string
	for i, arg := range os.Args {
		if arg == "--" {
			args = os.Args[i+1:]
			break
		}
	}
	if len(args) > 0 && args[0] == "run" && strings.TrimSuffix(args[len(args)-1], ".tla") == "Witness_ReachedOne" {
		frame := func(code int, body string) {
			fmt.Printf("@!@!@STARTMSG %d:0 @!@!@\n%s\n@!@!@ENDMSG %d @!@!@\n", code, body, code)
		}
		frame(2262, "TLC2 Version 2.19 of 08 August 2024 (rev: 5a47802)")
		frame(2110, "Invariant Invariant_Never_ReachedOne is violated.")
		frame(2217, "1: <Initial predicate>\n/\\ n = 0")
		frame(2217, "2: <Advance line 7, col 1 to line 7, col 40 of module Reader603>\n/\\ n = 1")
		frame(2186, "Finished in 10ms")
		os.Exit(12)
	}
	os.Exit(reader603Docker(args))
}

func display984ReviewTools(t *testing.T) toolchain.Toolchain {
	t.Helper()
	tc, _ := reader603Tools(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nexport INVARIANT_DISPLAY984_REVIEW_DOCKER=1\nexec '" + strings.ReplaceAll(exe, "'", "'\"'\"'") + "' -test.run='^TestDisplay984ReviewDocker$' -- \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return tc
}

func display984ReviewEvidence(f formalize.Fork, o formalize.Option) previewEvidence {
	return previewEvidence{Format: previewFormat, Repo: "owner/display", Issue: 984, Fork: f.ID, Kind: f.Kind, Question: f.Question, Option: o}
}

func TestDisplay984PreviewPathsKeepQualification(t *testing.T) {
	tc := display984ReviewTools(t)
	draft := dashboard984Draft(t, "2")
	for i := range 2 {
		m := preview639Input(draft, 0, i)["model"].(map[string]any)
		m["module_text"] = strings.Replace(reader603Model, "====", "ReachedOne == n = 1\n====", 1)
		m["statements"] = append(m["statements"].([]any), map[string]any{"name": "ReachedOne", "kind": project.Witness, "says": "Reach one."})
	}
	ws := t.TempDir()
	preview639Write(t, ws, draft)
	p := preview639Checked(t, ws, tc)
	out := t.TempDir()
	if err := p.WritePreviews(out); err != nil {
		t.Fatal(err)
	}
	var restored formalize.Proposal
	if err := json.Unmarshal(reader603JSON(t, p), &restored); err != nil {
		t.Fatal(err)
	}
	if err := restored.ValidatePreviews(); err != nil {
		t.Fatal(err)
	}
	f := restored.Forks[0]
	for _, o := range f.Options {
		v := o.Preview
		if len(v.Model.Reader.Display.Paths) != 1 {
			t.Fatal("preview has no checked witness")
		}
		svg, err := os.ReadFile(filepath.Join(out, "previews", f.ID, o.ID, "reader.svg"))
		if err != nil {
			t.Fatal(err)
		}
		e := display984ReviewEvidence(f, o)
		status, message, rendered := e.checked()
		if status != v.Model.Reader.Display.Mode || string(svg) != rendered {
			t.Fatalf("dashboard and exported preview differ: %s %s", status, message)
		}
		for _, want := range []string{"Unratified alternative " + f.ID + "/" + o.ID, "model-only evidence with candidate rules", "ReachedOne", "Original bounds: Limit = 501", v.Model.Reader.Display.Label()} {
			if !strings.Contains(html.UnescapeString(rendered), want) {
				t.Fatalf("%s image omits %q", status, want)
			}
		}
		s := &Server{Cache: t.TempDir(), Repos: []*Repo{{Name: e.Repo}}}
		presentation := s.keepPreview(e)
		image := reader631GET(s, "GET", presentation.SVG, "")
		if image.Code != 200 || image.Body.String() != rendered {
			t.Fatal("served alternative image lost its identity")
		}
	}
}

func TestDisplay984CompletePagesKeepSizeLimit(t *testing.T) {
	tc, _ := reader603Tools(t)
	draft := dashboard984Draft(t, "2")
	// The raw record fits. Its repeated name in the folded evidence and
	// HTML escaping take the complete page past the existing 60 MiB budget.
	for i := range 2 {
		preview639Input(draft, 0, i)["model"].(map[string]any)["name"] = strings.Repeat("'", 7<<20)
	}
	ws := t.TempDir()
	preview639Write(t, ws, draft)
	p := preview639Checked(t, ws, tc)
	f := p.Forks[0]
	for _, o := range f.Options {
		t.Run(o.ID, func(t *testing.T) {
			e := display984ReviewEvidence(f, o)
			mode, message, svg := e.checked()
			if mode != o.Preview.Model.Reader.Display.Mode {
				t.Fatalf("invalid large preview fixture: %s %s", mode, message)
			}
			if len(readerRecord(o.Preview)) >= statechart.MaxEvidenceBytes {
				t.Fatal("fixture already exceeds the raw record budget")
			}
			display984ReviewPageLimit(t, makePreview(e), svg)

			selected := o.Preview.Model
			dir := t.TempDir()
			if err := selected.Write(dir, "request", nil); err != nil {
				t.Fatal(err)
			}
			r, err := verify.RunModel(t.Context(), dir, tc)
			if err != nil {
				t.Fatal(err)
			}
			jar, err := os.ReadFile(tc.TLCJar)
			if err != nil {
				t.Fatal(err)
			}
			r.Toolchain.TLCJarSHA256 = fmt.Sprintf("%x", sha256.Sum256(jar))
			fixture := reader631Fixture{Dir: "examples/reader", Manifest: selected.Manifest(), Lock: project.Lock{Bounds: selected.Bounds, Statements: selected.Statements}, Report: r, Files: map[string][]byte{
				selected.Manifest().Module: []byte(selected.ModuleText), ".invariant/specs/Helper603.tla": []byte(reader603Include), ".invariant/view.json": []byte(selected.View),
			}}
			fixture.bind(t)
			re := receipt723Evidence(t, fixture)
			status, message, svg := re.checked()
			if status != mode {
				t.Fatalf("invalid large receipt fixture: %s %s", status, message)
			}
			display984ReviewPageLimit(t, makeReader(re), svg)
		})
	}
}

func display984ReviewPageLimit(t *testing.T, page readerPage, svg string) {
	t.Helper()
	if page.presentation.Status != "reader_output" || !strings.Contains(page.presentation.Message, "HTML requires") || !strings.Contains(page.presentation.Message, "limit 62914560 bytes") {
		t.Fatalf("oversized scoped page was published: status=%s bytes=%d message=%s", page.presentation.Status, len(page.html), page.presentation.Message)
	}
	if len(page.html) > statechart.MaxEvidenceBytes || string(page.svg) != svg || (page.presentation.SVG != "") != (svg != "") {
		t.Fatal("page limitation clipped or discarded fitting evidence")
	}
	if strings.Contains(string(page.html), "Checked known-bug paths") {
		t.Fatal("display fixture unexpectedly rendered a separate bug panel")
	}
}

func TestDisplay984MixedHistoricalComparisons(t *testing.T) {
	tc, _ := reader603Tools(t)
	ws := t.TempDir()
	preview639Write(t, ws, dashboard984Draft(t, "2"))
	p := preview639Checked(t, ws, tc)
	for _, o := range p.Forks[0].Options {
		m := o.Preview.Model
		current := statechart.ComparisonSnapshot{Kind: "proposal", Name: "Current", Module: m.Module, Model: m.ModuleText, Includes: m.Includes, View: m.View, Lock: project.Lock{Bounds: m.Bounds, Statements: m.Statements}, Display: m.Reader.Display, Limitation: m.Reader.Limitation}
		if current.Display.Chart != nil {
			current.Display.Chart.Preview = statechart.Preview{}
		}
		historical := current
		historical.Name, historical.Display = "Historical", nil
		historical.Limitation = &statechart.Limitation{Code: "too_large", Actual: 502, Limit: 500, Source: current.Limitation.Source}
		before := reader603JSON(t, historical)
		for _, reversed := range []bool{false, true} {
			a, b := historical, current
			oldSide, newSide := "Baseline", "Candidate"
			if reversed {
				a, b = b, a
				oldSide, newSide = newSide, oldSide
			}
			c, err := statechart.Compare(a, b)
			if err != nil {
				t.Fatal(err)
			}
			if c.Unavailable == nil || !reflect.DeepEqual(c.Visible, statechart.Delta{}) || !reflect.DeepEqual(c.BeforeHiding, statechart.Delta{}) {
				t.Fatal("historical limitation produced comparison deltas")
			}
			svg, err := c.SVG()
			if err != nil {
				t.Fatal(err)
			}
			for _, text := range []string{html.UnescapeString(c.Markdown()), html.UnescapeString(c.CompactMarkdown()), html.UnescapeString(svg)} {
				for _, want := range []string{"Display mode: unavailable (historical limitation)", "Original coverage: unknown", "Display coverage: none", "Original bounds: Limit = 501", current.Display.Label(), historical.Limitation.Description()} {
					if !strings.Contains(text, want) {
						t.Fatalf("mixed comparison omits %q", want)
					}
				}
				if strings.Contains(text, "Display mode: full chart") {
					t.Fatal("historical limitation claimed a full chart")
				}
			}
			text := comparisonUnavailable(c)
			for _, want := range []string{oldSide + ": unavailable (historical limitation)", newSide + ": " + current.Display.Label(), "Original Limit = 501: coverage unknown", "Display Limit = 501: coverage none", readerLimitCause(historical.Limitation)} {
				if !strings.Contains(text, want) {
					t.Fatalf("dashboard comparison omits %q: %s", want, text)
				}
			}
			if strings.Contains(text, ": full chart.") {
				t.Fatal("dashboard called historical evidence complete")
			}
		}
		if !bytes.Equal(before, reader603JSON(t, historical)) {
			t.Fatal("comparison rewrote historical evidence")
		}
	}
}
