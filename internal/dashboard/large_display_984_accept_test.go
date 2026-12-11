package dashboard

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/receipt"
	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/verify"
)

func dashboard984Draft(t *testing.T, limit string) map[string]any {
	t.Helper()
	d := preview639Draft(t, 1, nil)
	for i := range 2 {
		m := preview639Input(d, 0, i)["model"].(map[string]any)
		m["bounds"] = map[string]string{"Limit": "501"}
		v := reader944PartitionView(502)
		if i == 0 {
			v = strings.Replace(v, `"version":1`, `"version":1,"display_bounds":{"Limit":"`+limit+`"}`, 1)
		}
		m["view"] = v
	}
	return d
}

func dashboard984Page(t *testing.T, s *Server, p *ReaderPresentation, mode, label string) {
	t.Helper()
	if p == nil || p.Status != mode || !strings.Contains(p.Message, label) {
		t.Fatalf("dashboard mode/reason mismatch: %+v", p)
	}
	w := reader631GET(s, http.MethodGet, p.Page, "")
	if w.Code != 200 {
		t.Fatal("missing checked evidence page", w.Code)
	}
	for _, want := range []string{label, "501", "502", "coverage"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("evidence page omits %q", want)
		}
	}
	if strings.Contains(w.Body.String(), "<script") || strings.Contains(w.Body.String(), "/act") {
		t.Fatal("public evidence page gained active/private content")
	}
	if mode == "smaller_bound" {
		if p.SVG == "" {
			t.Fatal("smaller chart has no native evidence image")
		}
		w = reader631GET(s, http.MethodGet, p.SVG, "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), label) || !strings.Contains(w.Body.String(), "502") {
			t.Fatal("SVG disagrees with page scope")
		}
		if strings.Contains(w.Body.String(), "<script") || strings.Contains(w.Body.String(), "foreignObject") {
			t.Fatal("active SVG")
		}
	} else if p.SVG != "" {
		t.Fatal("empty path selection advertised an image")
	}
}

func TestLargeDisplay984DashboardPreviewsArchivesAndRefresh(t *testing.T) {
	tc, _ := reader603Tools(t)
	ws := t.TempDir()
	preview639Write(t, ws, dashboard984Draft(t, "2"))
	p := preview639Checked(t, ws, tc)
	s := preview639Server(t, p, "owner/display", 984)
	opts := preview639Choices(t, preview639Snapshot(t, s))
	if len(opts) != 2 {
		t.Fatal("lost alternative")
	}
	for i, mode := range []string{"smaller_bound", "paths_only"} {
		label := "nothing to show"
		if i == 0 {
			label = "smaller-bound chart"
		}
		dashboard984Page(t, s, opts[i].Reader, mode, label)
	}
	var wire struct {
		Display *struct {
			Chart *statechart.Result `json:"chart"`
		} `json:"display"`
	}
	if err := json.Unmarshal(reader603JSON(t, p.Forks[0].Options[0].Preview.Model.Reader), &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Display == nil || wire.Display.Chart == nil || len(wire.Display.Chart.States) == 0 {
		t.Fatal("smaller-bound dashboard display has no chart")
	}
	chart := wire.Display.Chart
	image := reader631GET(s, http.MethodGet, opts[0].Reader.SVG, "")
	if image.Code != 200 || strings.Count(image.Body.String(), "data-state-id=") != len(chart.States) ||
		strings.Count(image.Body.String(), "data-from=") != len(chart.Arrows) || strings.Count(image.Body.String(), "data-initial=") != len(chart.Initial) {
		t.Fatal("smaller-bound dashboard SVG does not draw its chart")
	}
	cold := &Server{Cache: s.Cache, Repos: []*Repo{{Name: "owner/display"}}}
	cold.loadSnapshot()
	again := preview639Choices(t, reader631GET(cold, http.MethodGet, "/api/state.json", "").Body.Bytes())
	if string(reader603JSON(t, opts)) != string(reader603JSON(t, again)) {
		t.Fatal("restart changed display scope or identity")
	}
	dashboard984Page(t, cold, again[0].Reader, "smaller_bound", "smaller-bound chart")
	preview639Write(t, ws, dashboard984Draft(t, "3"))
	q := preview639Checked(t, ws, tc)
	other := preview639Server(t, q, "owner/display", 984)
	changed := preview639Choices(t, preview639Snapshot(t, other))
	if changed[0].Reader.Page == opts[0].Reader.Page || changed[0].Reader.SVG == opts[0].Reader.SVG {
		t.Fatal("changed smaller bound reused cached explanation")
	}
	// A real written receipt archive, loaded with its exact commit's sources,
	// exercises the same mode as the proposal and preview.
	selected := p.Forks[0].Options[0].Preview.Model
	dir := t.TempDir()
	if err := selected.Write(dir, "request", nil); err != nil {
		t.Fatal(err)
	}
	r, err := verify.RunModel(t.Context(), dir, tc)
	if err != nil {
		t.Fatal(err)
	}
	f := reader631Fixture{Dir: "examples/reader", Manifest: selected.Manifest(), Lock: project.Lock{Bounds: selected.Bounds, Statements: selected.Statements}, Report: r, Files: map[string][]byte{
		selected.Manifest().Module: []byte(selected.ModuleText), ".invariant/specs/Helper603.tla": []byte(reader603Include), ".invariant/view.json": []byte(selected.View),
	}}
	// This fake uses a fixture jar, whereas RunModel records the production
	// pin. Bind the archive to the jar actually used, as its reader source does;
	// the dashboard's tool-provenance comparison must remain unchanged.
	jar, err := os.ReadFile(tc.TLCJar)
	if err != nil {
		t.Fatal(err)
	}
	r.Toolchain.TLCJarSHA256 = fmt.Sprintf("%x", sha256.Sum256(jar))
	f.bind(t)
	out := t.TempDir()
	if err := receipt.Write(out, r); err != nil {
		t.Fatal(err)
	}
	set, err := readReceiptZip(dashboard944Zip(t, out))
	if err != nil {
		t.Fatal(err)
	}
	if !sameReaderJSON(set.reports["reader"].Reader, r.Reader) {
		t.Fatal("artifact archive lost scoped display")
	}
	repo := reader631Repo(t, "owner/display", strings.Repeat("a", 40), 984, []reader631Fixture{f}, reader631Archive(t, []reader631Fixture{f}, nil))
	server := &Server{Repos: []*Repo{repo}, Cache: t.TempDir()}
	pres := reader631Find(t, reader631Load(t, server, repo), repo.Name, f.Dir)
	dashboard984Page(t, server, &ReaderPresentation{Status: pres.Status, Message: pres.Message, Page: pres.Page, SVG: pres.SVG}, "smaller_bound", "smaller-bound chart")
	// An intact receipt with an old full-chart companion must be rejected,
	// not allowed to mask the display scope declared by the receipt.
	bad := reader631Archive(t, []reader631Fixture{f}, func(entries map[string][]byte) {
		entries["reader/reader.svg"] = []byte(`<svg xmlns="http://www.w3.org/2000/svg"><text>full chart</text></svg>`)
	})
	badRepo := reader631Repo(t, "owner/display", strings.Repeat("b", 40), 985, []reader631Fixture{f}, bad)
	badServer := &Server{Repos: []*Repo{badRepo}, Cache: t.TempDir()}
	badPres := reader631Find(t, reader631Load(t, badServer, badRepo), badRepo.Name, f.Dir)
	if badPres.Status == "smaller_bound" || badPres.Status == "chart" || badPres.SVG != "" {
		t.Fatal("swapped artifact was accepted")
	}
	// Proposal pages and retained saved-draft pages use the same presentation.
	page := makeComparison(comparisonEvidence{Format: comparisonFormat, Repo: "owner/display", Issue: 984, Proposal: selected})
	if page.presentation.Status != "smaller_bound" || !strings.Contains(string(page.html), "smaller-bound chart") {
		t.Fatal("proposal page lost smaller scope")
	}
	var damaged formalize.Proposal
	if err := json.Unmarshal(reader603JSON(t, selected), &damaged); err != nil {
		t.Fatal(err)
	}
	damaged.View = strings.Replace(damaged.View, `"Limit":"2"`, `"Limit":"3"`, 1)
	broken := makeComparison(comparisonEvidence{Format: comparisonFormat, Repo: "owner/display", Issue: 984, Proposal: &damaged})
	if broken.presentation.SVG != "" || broken.presentation.Status == "smaller_bound" {
		t.Fatal("changed source reused a valid fallback")
	}
	ordinaryWS := t.TempDir()
	reader603Workspace(t, ordinaryWS)
	reader603Write(t, ordinaryWS+"/proposal.json", strings.Replace(reader603Draft, `"Limit":"2"`, `"Limit":"501"`, 1))
	reader603Write(t, ordinaryWS+"/view.json", selected.View)
	ordinary, report, err := formalize.Check(t.Context(), ordinaryWS, tc)
	if err != nil {
		t.Fatal(err)
	}
	result := &formalize.Result{Proposal: ordinary, Report: report, CheckContext: &formalize.CheckContext{}}
	saved := saved897FixtureFor(t, result)
	saved.s.prepare()
	saved.refresh(t)
	waiting := saved897Healthy(t, saved.s, saved.ref, result)
	if waiting.Reader == nil || waiting.Reader.Status != "smaller_bound" {
		t.Fatal("saved-draft page lost display mode")
	}
	text := saved897Evidence(t, saved.s, waiting.SavedDraft, saved.payload)
	if !strings.Contains(text, "smaller-bound chart") {
		t.Fatal("saved-draft page lost visible scope")
	}
	saved897Evidence(t, saved.restart(t, saved897Author), waiting.SavedDraft, saved.payload)
	// A fresh reader keeps each known bug in limitation.bug_paths and in
	// display.bug_paths. Proposal, option and saved-draft pages draw its
	// panel once.
	paths := []statechart.BugPath{{BugCheck: statechart.BugCheck{Name: "Bad", Code: "evaluation_failed", Message: "replay unavailable"}, Status: "diagnostic"}}
	checked, projected := true, 502
	var both formalize.Reader
	if err := json.Unmarshal(reader603JSON(t, map[string]any{"version": 1,
		"limitation": &statechart.Limitation{Code: "too_large", Actual: 502, Limit: 500, Kind: "projected_states", ConcreteStates: 502, ProjectedStates: &projected, ViewChecked: &checked, BugPaths: paths},
		"display": map[string]any{"mode": "paths_only", "reason": "502 projected states are too many to chart.", "bug_paths": paths,
			"original": map[string]any{"bounds": map[string]string{"Limit": "501"}, "counts": map[string]int64{"tlc_states": 502}, "coverage": "complete"},
			"shown":    map[string]any{"bounds": map[string]string{"Limit": "501"}, "coverage": "selected_paths"}},
	}), &both); err != nil {
		t.Fatal(err)
	}
	if panels := string(proposalBugPanels(&formalize.Proposal{Reader: &both})); strings.Count(panels, "Checked known-bug paths") != 1 || strings.Count(panels, "replay unavailable") != 1 {
		t.Fatal("a page drew a known bug other than once", panels)
	}
}
