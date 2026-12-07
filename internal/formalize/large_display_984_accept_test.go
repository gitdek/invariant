package formalize_test

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/receipt"
	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/synth"
	"github.com/gitdek/invariant/internal/toolchain"
	"github.com/gitdek/invariant/internal/verify"
)

// #984 wire contract, additive to the unchanged full-chart and historical
// limitation encodings. view.json optionally supplies display_bounds, a complete
// replacement constant map for explanatory work only. Unknown/missing names,
// non-string/empty values, unchanged bounds and failed TLC configurations are
// display failures, not a change to the view rules or the verification lock.
// A view mapping or hiding refusal at either scope is instead a refusal to fix,
// including one found only at display bounds; its diagnostic names that scope.
//
// Fresh unavailable full charts carry reader.display (also on comparison
// snapshots), with mode smaller_bound or paths_only. original and shown each
// carry bounds, counts and coverage. Counts use existing tlc_states,
// tlc_generated_states and tlc_steps names; unavailable counts are omitted, never
// copied from another scope. original.coverage is complete only after a completed
// original design check. shown.coverage is complete for a smaller chart,
// selected_paths for actual retained traces, and none when there are none.
// display.chart contains ONLY the independently explored smaller chart;
// reader.chart remains the full original chart slot. display.reason retains why
// the full chart/display attempt is unavailable; original limitations and
// failed-check diagnostics remain in their existing slots.
//
// display.paths contains checked reachability paths with name, says, trace,
// source and snapshot; display.bug_paths retains the existing BugPath contract
// at the ORIGINAL check bounds, even beside a smaller chart. Existing limitation
// bug_paths remain intact; when display is present all renderers draw bugs only
// from display.bug_paths, once per bug, not again from the limitation or chart.
// Selected paths are
// numbered, retain every occurrence, ignore hiding, and never claim unavailable
// actions. Existing full charts/old saved evidence without display retain their
// serialized reader bytes, rendering and fingerprints. New receipts retain
// successful witnesses[].trace in every mode, including full charts, as the sole
// exception to preserving full-chart receipt bytes; verification fingerprints
// exclude those traces. Historical receipts gain no synthesized traces.
// Full-chart scope is the existing
// complete bounded exploration, with identical checking and display bounds.
type display984Scope struct {
	Bounds   map[string]string `json:"bounds"`
	Counts   map[string]int64  `json:"counts"`
	Coverage string            `json:"coverage"`
}
type display984Wire struct {
	Mode     string             `json:"mode"`
	Original display984Scope    `json:"original"`
	Shown    display984Scope    `json:"shown"`
	Chart    *statechart.Result `json:"chart"`
	Reason   string             `json:"reason"`
}

func display984View(t *testing.T, base string, bounds any) string {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(base), &v); err != nil {
		t.Fatal(err)
	}
	if bounds != nil {
		v["display_bounds"] = bounds
	}
	return string(reader603JSON(t, v))
}

func display984Read(t *testing.T, value any) display984Wire {
	t.Helper()
	var r struct {
		Display *display984Wire `json:"display"`
	}
	if err := json.Unmarshal(reader603JSON(t, value), &r); err != nil {
		t.Fatal(err)
	}
	if r.Display == nil {
		t.Fatal("fresh unavailable full chart must retain a scoped display mode")
	}
	return *r.Display
}

func display984Workspace(t *testing.T, limit int, view string) string {
	t.Helper()
	ws := t.TempDir()
	reader603Workspace(t, ws)
	reader603Write(t, filepath.Join(ws, "proposal.json"), strings.Replace(reader603Draft, `"Limit":"2"`, fmt.Sprintf(`"Limit":"%d"`, limit), 1))
	reader603Write(t, filepath.Join(ws, "view.json"), view)
	return ws
}

func display984Checked(t *testing.T, ws string, tc toolchain.Toolchain) (*formalize.Proposal, *verify.Report) {
	t.Helper()
	p, r, err := formalize.Check(t.Context(), ws, tc)
	if err != nil || p == nil || r == nil || !r.Passed {
		t.Fatalf("checked display: %v", err)
	}
	if err := p.ValidateReader(); err != nil {
		t.Fatal(err)
	}
	if p.Hash != project.ProposalHash(p.Bounds, p.Statements) {
		t.Fatal("display changed proposal identity")
	}
	return p, r
}

func display984Assert(t *testing.T, p *formalize.Proposal, r *verify.Report, mode string, original, shown int64) display984Wire {
	t.Helper()
	d := display984Read(t, p.Reader)
	if !reflect.DeepEqual(d, display984Read(t, r.Reader)) {
		t.Fatal("proposal and receipt display scopes differ")
	}
	if d.Mode != mode || d.Original.Bounds["Limit"] != p.Bounds["Limit"] || d.Original.Counts["tlc_states"] != original || d.Original.Coverage != "complete" || d.Reason == "" {
		t.Fatalf("lost original scope/mode/reason: %+v", d)
	}
	if r.Bounds["Limit"] != p.Bounds["Limit"] || r.Design.DistinctStates != original || p.Reader.Chart != nil || r.Reader.Chart != nil {
		t.Fatal("display scope replaced the verification bounds, counts or full-chart slot")
	}
	if mode == "smaller_bound" {
		if d.Chart == nil || d.Shown.Coverage != "complete" || d.Shown.Counts["tlc_states"] != shown || d.Chart.Report.Counts["tlc_states"] != shown || !reflect.DeepEqual(d.Shown.Bounds, d.Chart.Report.Source.Config.Constants) {
			t.Fatalf("smaller chart is not complete at its own bounds: %+v", d)
		}
	} else if d.Chart != nil || d.Shown.Coverage != "none" {
		t.Fatal("empty path selection became a chart or claimed coverage")
	}
	return d
}

func TestLargeDisplay984BoundariesAndSmallerExploration(t *testing.T) {
	tc, log := reader603Tools(t)
	// Keep F1-B: 500 projected states draw; 501 concrete states also draw
	// when the complete projection fits. A 501-partition view must fall back.
	for _, c := range []struct {
		limit int
		view  string
	}{{499, proposal944View(500)}, {500, reader603View}} {
		p, _ := display984Checked(t, display984Workspace(t, c.limit, c.view), tc)
		if p.Reader.Chart == nil || p.Reader.Chart.Report.Counts["tlc_states"] != int64(c.limit+1) {
			t.Fatal("regressed #944 full-chart admission")
		}
	}
	kept, keptReport := display984Checked(t, display984Workspace(t, 500, display984View(t, reader603View, map[string]string{"Limit": "2"})), tc)
	if kept.Reader.Chart == nil || kept.Reader.Chart.Report.Counts["tlc_states"] != 501 || keptReport.Reader == nil || keptReport.Reader.Chart == nil ||
		bytes.Contains(reader603JSON(t, kept.Reader), []byte(`"display"`)) || bytes.Contains(reader603JSON(t, keptReport.Reader), []byte(`"display"`)) {
		t.Fatal("display bounds replaced an available full chart")
	}
	fullView := proposal944View(502)
	// The full charts above run at Limit = 499 too. Later calls log here.
	_, shownLog := reader603Tools(t)
	boundary, boundaryReport := display984Checked(t, display984Workspace(t, 500, proposal944View(501)), tc)
	display984Assert(t, boundary, boundaryReport, "paths_only", 501, 0)
	p, r := display984Checked(t, display984Workspace(t, 501, fullView), tc)
	display984Assert(t, p, r, "paths_only", 502, 0)
	for _, limit := range []int{499, 500} {
		view := display984View(t, fullView, map[string]string{"Limit": fmt.Sprint(limit)})
		p, r = display984Checked(t, display984Workspace(t, 501, view), tc)
		if limit == 499 {
			display984Assert(t, p, r, "smaller_bound", 502, 500)
		} else {
			display984Assert(t, p, r, "paths_only", 502, 0)
		}
	}
	// The smaller-display cutoff is concrete, even when its projection fits.
	view := display984View(t, reader603View, map[string]string{"Limit": "500"})
	p, r = display984Checked(t, display984Workspace(t, 100000, view), tc)
	display984Assert(t, p, r, "paths_only", 100001, 0)
	for _, call := range append(reader603Calls(t, log), reader603Calls(t, shownLog)...) {
		if strings.Contains(call["config"], "CONSTANT Limit = 2\n") {
			t.Fatal("display bounds explored beside an available full chart")
		}
		if call["main"] != reader603Model || call["include"] != reader603Include {
			t.Fatal("display changed source snapshot")
		}
		if !strings.Contains(call["args"], " --network none ") || !strings.Contains(call["args"], " -workers 1 ") || strings.Contains(call["args"], " -deadlock ") {
			t.Fatal("TLC isolation/deadlock protocol changed")
		}
	}
	graph, replay := 0, 0
	for _, call := range reader603Calls(t, shownLog) {
		if strings.Contains(call["config"], "CONSTANT Limit = 499\n") && call["dump"] != "" {
			if call["module"] == "Reader603" {
				graph++
			} else {
				replay++
			}
		}
	}
	if graph != 1 || replay != 1 {
		t.Fatal("smaller chart did not get a separate completed graph and invariant replay")
	}
}

func TestLargeDisplay984InvalidBoundsAndViewRefusals(t *testing.T) {
	tc, _ := reader603Tools(t)
	fullView := proposal944View(502)
	for _, bounds := range []any{nil, map[string]string{}, map[string]string{"Absent": "1"}, map[string]string{"Limit": ""}, map[string]int{"Limit": 2}, map[string]string{"Limit": "NoSuchConstant"}, map[string]string{"Limit": "501"}, map[string]string{"Limit": "500"}} {
		view := display984View(t, fullView, bounds)
		p, r := display984Checked(t, display984Workspace(t, 501, view), tc)
		display984Assert(t, p, r, "paths_only", 502, 0)
	}
	for _, bad := range []struct{ view, code string }{
		{strings.ReplaceAll(fullView, `"var":"n"`, `"var":"absent"`), "evaluation"},
		{strings.Replace(fullView, `"label":"Continue"`, `"label":"Continue","hide":true`, 1), "unreachable_chart"},
		{`{"version":1,"state":[],"step":[]}`, "invalid_view"},
	} {
		view := display984View(t, bad.view, map[string]string{"Limit": "2"})
		p, _, err := formalize.Check(t.Context(), display984Workspace(t, 501, view), tc)
		if err == nil || !strings.Contains(err.Error(), bad.code) || p != nil && p.Reader != nil {
			t.Fatalf("view refusal bypassed with smaller chart: %v", err)
		}
	}
	// At 501 this only hides Poll at n=2, leaving Advance visible; at 2 it
	// hides both outgoing actions at the final state. The smaller exploration
	// must report that refusal, not silently turn it into paths-only evidence.
	onlyAtTwo := strings.Replace(fullView, `"step":[`, `"step":[{"id":"top","when":{"all":[{"eq":[{"from":"n"},"2"]},{"not":{"eq":[{"action":true},"Advance"]}}]},"label":"Hidden at two","hide":true},`, 1)
	p, r := display984Checked(t, display984Workspace(t, 501, onlyAtTwo), tc)
	display984Assert(t, p, r, "paths_only", 502, 0)
	view := display984View(t, onlyAtTwo, map[string]string{"Limit": "2"})
	p, _, err := formalize.Check(t.Context(), display984Workspace(t, 501, view), tc)
	if err == nil || p != nil && p.Reader != nil {
		t.Fatalf("display-only view refusal was bypassed: %v", err)
	}
	for _, want := range []string{"empty_outgoing", "top", "display", "Limit = 2"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("display-only refusal omits %q: %v", want, err)
		}
	}
}

func display984SafeSVG(t *testing.T, svg string) {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(svg))
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if el, ok := tok.(xml.StartElement); ok {
			if el.Name.Local == "script" || el.Name.Local == "foreignObject" {
				t.Fatal("executable SVG element")
			}
			for _, a := range el.Attr {
				if strings.HasPrefix(strings.ToLower(a.Name.Local), "on") || a.Name.Local == "href" && !strings.HasPrefix(a.Value, "#") {
					t.Fatal("active/external SVG resource")
				}
			}
		}
	}
}

func TestLargeDisplay984PreviewReceiptPersistence(t *testing.T) {
	tc, _ := reader603Tools(t)
	draft := preview639Draft(t, 1, nil)
	for i := range 2 {
		m := preview639Input(draft, 0, i)["model"].(map[string]any)
		m["bounds"] = map[string]string{"Limit": "501"}
		var bounds any
		if i == 0 {
			bounds = map[string]string{"Limit": "2"}
		}
		m["view"] = display984View(t, proposal944View(502), bounds)
	}
	ws := t.TempDir()
	preview639Write(t, ws, draft)
	p := preview639Checked(t, ws, tc)
	if err := p.ValidatePreviews(); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := p.WritePreviews(out); err != nil {
		t.Fatal(err)
	}
	for i, mode := range []string{"smaller_bound", "paths_only"} {
		v := p.Forks[0].Options[i].Preview
		d := display984Read(t, v.Model.Reader)
		if d.Mode != mode || !reflect.DeepEqual(d, display984Read(t, v.Receipt.Reader)) {
			t.Fatal("preview scope drift")
		}
		md, err := os.ReadFile(filepath.Join(out, "previews", "F1", v.Option, "receipt.md"))
		if err != nil {
			t.Fatal(err)
		}
		label := strings.ReplaceAll(mode, "_", " ")
		if mode == "smaller_bound" {
			label = "smaller-bound chart"
		}
		for _, want := range []string{label, "501", "502", "Unratified alternative", "coverage"} {
			if !strings.Contains(strings.ToLower(string(md)), strings.ToLower(want)) {
				t.Fatalf("receipt omits %q", want)
			}
		}
		if i == 0 {
			svg, err := os.ReadFile(filepath.Join(out, "previews", "F1", v.Option, "reader.svg"))
			if err != nil {
				t.Fatal(err)
			}
			display984SafeSVG(t, string(svg))
			if d.Chart == nil || len(d.Chart.States) == 0 || strings.Count(string(svg), "data-state-id=") != len(d.Chart.States) ||
				strings.Count(string(svg), "data-from=") != len(d.Chart.Arrows) || strings.Count(string(svg), "data-initial=") != len(d.Chart.Initial) {
				t.Fatal("smaller-bound SVG does not draw its chart")
			}
			for _, want := range []string{"smaller-bound chart", "501", "502", "coverage", "F1"} {
				if !strings.Contains(string(svg), want) {
					t.Fatalf("SVG omits %q", want)
				}
			}
		}
	}
	// A selected model persists its display input with its ordinary project,
	// and synthesis consumes exactly those source-owned bytes.
	selected := p.Forks[0].Options[0].Preview.Model
	dir := t.TempDir()
	if err := selected.Write(dir, "request", nil); err != nil {
		t.Fatal(err)
	}
	savedView, err := os.ReadFile(filepath.Join(dir, ".invariant/view.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(savedView) != selected.View {
		t.Fatal("project write lost requested display bounds")
	}
	current, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	staged := t.TempDir()
	if err := synth.Prepare(current, selected.ModuleText, staged); err != nil {
		t.Fatal(err)
	}
	dir = staged
	r, err := verify.RunModel(t.Context(), dir, tc)
	if err != nil {
		t.Fatal(err)
	}
	if display984Read(t, r.Reader).Mode != "smaller_bound" || r.Bounds["Limit"] != "501" {
		t.Fatal("final model check lost display or lowered lock")
	}
	if err := receipt.Write(out, r); err != nil {
		t.Fatal(err)
	}
	before := r.Fingerprint
	reader603Write(t, filepath.Join(dir, ".invariant/view.json"), proposal944View(502))
	r, err = verify.RunModel(t.Context(), dir, tc)
	if err != nil {
		t.Fatal(err)
	}
	if r.Fingerprint != before || display984Read(t, r.Reader).Mode != "paths_only" {
		t.Fatal("display altered verification identity")
	}
	if err := receipt.Write(out, r); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "reader.svg")); !os.IsNotExist(err) {
		t.Fatal("refresh retained obsolete smaller chart SVG")
	}
}

func TestLargeDisplay984ComparisonScopesAndIdentity(t *testing.T) {
	tc, log := reader603Tools(t)
	baseView := display984View(t, proposal944View(502), map[string]string{"Limit": "2"})
	base, _ := display984Checked(t, display984Workspace(t, 501, baseView), tc)
	authority := (formalize.Request{Previous: base}).CheckContext()
	session := formalize.NewCheckSession(authority)
	ws := display984Workspace(t, 501, display984View(t, proposal944View(502), map[string]string{"Limit": "3"}))
	p, _, err := session.Check(t.Context(), ws, tc)
	if err != nil {
		t.Fatal(err)
	}
	c := p.Reader.Comparison
	if c == nil || c.Unavailable == nil || c.Scope == "" || c.BoundsChanged || !reflect.DeepEqual(c.Visible, statechart.Delta{}) || !reflect.DeepEqual(c.BeforeHiding, statechart.Delta{}) {
		t.Fatal("display-scope change masqueraded as added/removed behavior")
	}
	if display984Read(t, c.Baseline).Shown.Bounds["Limit"] != "2" || display984Read(t, c.Candidate).Shown.Bounds["Limit"] != "3" {
		t.Fatal("comparison lost its independent display scopes")
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"smaller-bound chart", "501", "502"} {
		if !strings.Contains(c.Markdown(), want) {
			t.Fatalf("comparison omits %q", want)
		}
	}
	first := c.Fingerprint
	reader603Write(t, filepath.Join(ws, "view.json"), proposal944View(502))
	q, _, err := session.Check(t.Context(), ws, tc)
	if err != nil {
		t.Fatal(err)
	}
	if q.Reader.Comparison.Fingerprint == first || display984Read(t, q.Reader.Comparison.Candidate).Mode != "paths_only" {
		t.Fatal("cached smaller chart concealed a scope/mode change")
	}
	display984Comparison(t, q, tc, [2]comparison984Scope{
		{"smaller_bound", "smaller-bound chart", "501", "2"},
		{"paths_only", "paths only", "501", "501"},
	})
	// The small baseline's complete graph has the same size as the candidate's
	// smaller display, but their original checking scopes are 2 and 501.
	// They must not be compared as if equal displayed graphs meant no change.
	fullBase, _ := display984Checked(t, display984Workspace(t, 2, proposal944View(502)), tc)
	fullAuthority := (formalize.Request{Previous: fullBase}).CheckContext()
	mixed, _, err := formalize.CheckWithContext(t.Context(), display984Workspace(t, 501, baseView), tc, fullAuthority)
	if err != nil {
		t.Fatal(err)
	}
	display984Comparison(t, mixed, tc, [2]comparison984Scope{
		{"full_chart", "full chart", "2", "2"},
		{"smaller_bound", "smaller-bound chart", "501", "2"},
	})
	before := len(reader603Calls(t, log))
	final, _, err := formalize.CheckWithContext(t.Context(), ws, tc, authority)
	if err != nil {
		t.Fatal(err)
	}
	if len(reader603Calls(t, log)) <= before || final.Reader.Comparison.Fingerprint != q.Reader.Comparison.Fingerprint {
		t.Fatal("final check did not independently reproduce scoped evidence")
	}
	// Neither missing display evidence nor a recombined side may be accepted
	// with the old reader/comparison fingerprints.
	copy := reader603Copy(t, q, func(m map[string]any) { delete(m["reader"].(map[string]any), "display") })
	if err := copy.ValidateReader(); err == nil {
		t.Fatal("display stripping retained a valid fingerprint")
	}
	data := reader603JSON(t, q)
	var restored formalize.Proposal
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	if err := restored.ValidateReader(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, reader603JSON(t, &restored)) {
		t.Fatal("scoped evidence changed on round trip")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	bad, _, err := session.Check(ctx, ws, tc)
	if err == nil || bad != nil && bad.Reader != nil {
		t.Fatal("cancelled check published cached fallback")
	}
}

type comparison984Scope struct {
	mode, label, original, shown string
}

func display984Comparison(t *testing.T, p *formalize.Proposal, tc toolchain.Toolchain, want [2]comparison984Scope) {
	t.Helper()
	c := p.Reader.Comparison
	if c == nil || c.Unavailable == nil || c.Scope == "" || c.BoundsChanged != (want[0].original != want[1].original) ||
		!reflect.DeepEqual(c.Visible, statechart.Delta{}) || !reflect.DeepEqual(c.BeforeHiding, statechart.Delta{}) {
		t.Fatal("incompatible display scopes produced an added/removed behavior delta")
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	for i, side := range []statechart.ComparisonSnapshot{c.Baseline, c.Candidate} {
		w := want[i]
		if side.Lock.Bounds["Limit"] != w.original {
			t.Fatal("comparison replaced original bounds with display bounds")
		}
		if w.mode == "full_chart" {
			if side.Chart == nil || side.Chart.Report.Source.Config.Constants["Limit"] != w.shown {
				t.Fatal("comparison lost its full-chart side")
			}
		} else {
			d := display984Read(t, side)
			if d.Mode != w.mode || d.Original.Bounds["Limit"] != w.original || d.Shown.Bounds["Limit"] != w.shown || side.Chart != nil {
				t.Fatalf("comparison lost side %d's mode or scopes: %+v", i, d)
			}
		}
	}
	// Exercise the existing proposal-to-project-to-receipt path; the draft
	// gate report precedes comparison construction and is not a final receipt.
	dir := t.TempDir()
	if err := p.Write(dir, "comparison display", nil); err != nil {
		t.Fatal(err)
	}
	r, err := verify.RunModel(t.Context(), dir, tc)
	if err != nil {
		t.Fatal(err)
	}
	if r == nil || r.Reader == nil || r.Reader.Comparison == nil || r.Reader.Comparison.Fingerprint != c.Fingerprint {
		t.Fatal("receipt lost the checked comparison")
	}
	svg, err := c.SVG()
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := receipt.Write(out, r); err != nil {
		t.Fatal(err)
	}
	archived, err := os.ReadFile(filepath.Join(out, "reader.svg"))
	if err != nil {
		t.Fatal(err)
	}
	for name, rendered := range map[string]string{
		"comparison Markdown": c.Markdown(), "compact Markdown": c.CompactMarkdown(),
		"receipt Markdown": receipt.Markdown(r), "comparison SVG": svg, "receipt SVG": string(archived),
	} {
		if strings.HasSuffix(name, "SVG") {
			display984SafeSVG(t, rendered)
			var visible strings.Builder
			d := xml.NewDecoder(strings.NewReader(rendered))
			inText := 0
			for {
				tok, err := d.Token()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				switch x := tok.(type) {
				case xml.StartElement:
					if x.Name.Local == "text" {
						inText++
					}
				case xml.EndElement:
					if x.Name.Local == "text" {
						inText--
						visible.WriteByte('\n')
					}
				case xml.CharData:
					if inText > 0 {
						visible.Write(x)
					}
				}
			}
			rendered = visible.String()
		} else {
			rendered = html.UnescapeString(rendered)
		}
		// The existing Baseline:/Candidate: report sections must each name
		// their own mode and original/display scopes in visible text.
		start, next := strings.Index(rendered, "Baseline: "), strings.Index(rendered, "Candidate: ")
		if start < 0 || next <= start {
			t.Fatalf("%s lost the named comparison sides", name)
		}
		end := len(rendered)
		for _, stop := range []string{"Baseline: ", "Candidate: ", "Final-model reader chart"} {
			if at := strings.Index(rendered[next+len("Candidate: "):], stop); at >= 0 && next+len("Candidate: ")+at < end {
				end = next + len("Candidate: ") + at
			}
		}
		for i, section := range []string{rendered[start:next], rendered[next:end]} {
			w := want[i]
			for _, word := range []string{w.label, "original", "display", "coverage"} {
				if !strings.Contains(strings.ToLower(section), word) {
					t.Fatalf("%s side %d omits %q", name, i, word)
				}
			}
			for _, bound := range []string{w.original, w.shown} {
				if !regexp.MustCompile(`\bLimit\s*=\s*` + regexp.QuoteMeta(bound) + `\b`).MatchString(section) {
					t.Fatalf("%s side %d omits Limit = %s", name, i, bound)
				}
			}
		}
	}
}
