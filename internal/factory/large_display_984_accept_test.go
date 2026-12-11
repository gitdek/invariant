package factory

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/statechart"
)

func TestLargeDisplay984PublicationAndRecovery(t *testing.T) {
	tc, _ := reader603Tools(t)
	for _, smaller := range []bool{true, false} {
		ws := t.TempDir()
		reader603Workspace(t, ws)
		reader603Write(t, filepath.Join(ws, "proposal.json"), strings.Replace(reader603Draft, `"Limit":"2"`, `"Limit":"501"`, 1))
		view := reader944PartitionView(502)
		mode, label := "paths_only", "nothing to show"
		if smaller {
			view = strings.Replace(view, `"version":1`, `"version":1,"display_bounds":{"Limit":"2"}`, 1)
			mode, label = "smaller_bound", "smaller-bound chart"
		}
		reader603Write(t, filepath.Join(ws, "view.json"), view)
		for _, compact := range []bool{false, true} {
			if compact {
				reader603Write(t, filepath.Join(ws, "Helper603.tla"), strings.Replace(reader603Include, "====", "\\* "+strings.Repeat("x", (4<<20)+1024)+"\n====", 1))
			}
			p, report := reader603Checked(t, ws, tc)
			var wire struct {
				Display *struct {
					Mode  string
					Chart *statechart.Result
				} `json:"display"`
			}
			if err := json.Unmarshal(reader603JSON(t, p.Reader), &wire); err != nil {
				t.Fatal(err)
			}
			if wire.Display == nil || wire.Display.Mode != mode {
				t.Fatal("checked factory input lost display mode")
			}
			r := newRig(t)
			r.f.DashboardURL = compact911DashboardURL
			result := &formalize.Result{Proposal: p, Report: report, CheckContext: &formalize.CheckContext{}}
			r.f.Formalizer = reader603Formalizer{run: func(context.Context, formalize.Request, string) (*formalize.Result, error) { return result, nil }}
			r.gh.open(984, "gitdek", "Explain a large model", "/invariant solve")
			r.poll()
			post := r.expect(984, KindProposal, LabelProposal)
			visible := reader603Visible(post.Comment.Body)
			for _, want := range []string{label, "501", "502", "coverage", p.Statements[1].Says} {
				if !strings.Contains(visible, want) {
					t.Fatalf("published explanation omits %q", want)
				}
			}
			if len(post.Comment.Body) > 60000 {
				t.Fatal("display increased publication limit")
			}
			if smaller {
				compact911Topology(t, post.Comment.Body, wire.Display.Chart)
			} else if strings.Contains(visible, "stateDiagram-v2") {
				t.Fatal("empty path selection fabricated a graph")
			}
			m, ok := DecodeMarker(post.Comment.Body)
			if !ok {
				t.Fatal("unreadable publication marker")
			}
			if compact {
				if m.ProposalRef == nil || m.Proposal != nil {
					t.Fatal("oversized source did not use saved evidence")
				}
				_, saved, err := m.ResolveDraft(t.Context(), r.f.Repository, 984, r.f.Repo.Run, r.f.Repo.Show)
				if err != nil || !draftEqual(saved.Proposal.Reader, p.Reader) || !draftEqual(saved.Report, report) {
					t.Fatal("saved record changed display evidence", err)
				}
			} else if m.Proposal == nil || !draftEqual(m.Proposal.Reader, p.Reader) {
				t.Fatal("inline publication lost display evidence")
			}
			compact911Fresh(t, r)
			r.poll()
			if len(r.gh.comments[984]) != 1 {
				t.Fatal("recovery redrafted or republished checked scope")
			}
		}
	}
	// A fresh reader keeps each known bug in limitation.bug_paths and in
	// display.bug_paths. Its comment draws the bug once: one row when
	// compact (#992), one complete entry otherwise.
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
	q := &formalize.Proposal{Reader: &both}
	q.Bounds = map[string]string{"Limit": "501"}
	if compact := readerCommentWithEvidence(q, compact911DashboardURL); strings.Count(compact, "\n| Bad | ") != 1 {
		t.Fatal("a compact comment gave a known bug other than one row", compact)
	}
	if inline := readerCommentWithEvidence(q, ""); strings.Count(inline, "**Known-bug counterexample**") != 1 {
		t.Fatal("a comment drew a known bug other than once", inline)
	}
}
