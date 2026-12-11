package formalize_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/synth"
	"github.com/gitdek/invariant/internal/toolchain"
)

const mistake983First = "Advancing at the wrong moment."
const mistake983Second = "Losing an item during handoff."
const mistake983Third = "Resetting before the handoff completes."
const mistake983Invented = "Inventing an unmentioned failure."
const mistake983Body = "Keep the handoff safe.\n\nMistakes worth guarding against:\n\n- " + mistake983First + "\n- " + mistake983Second + "\n- " + mistake983Third

func mistake983Rows(words ...string) []formalize.Mistake {
	var rows []formalize.Mistake
	for _, word := range words {
		rows = append(rows, formalize.Mistake{Says: word, Reason: "This candidate plants no bug for this case; review the omission."})
	}
	return rows
}

func mistake983Write(t *testing.T, ws, kind string, rows []formalize.Mistake) {
	t.Helper()
	if kind == "options" {
		d := preview639Draft(t, 1, nil)
		for i := 0; i < 2; i++ {
			m := preview639Input(d, 0, i)["model"].(map[string]any)
			if rows != nil {
				m["mistakes"] = rows
			}
		}
		preview639Write(t, ws, d)
		return
	}
	reader603Workspace(t, ws)
	var d map[string]any
	if err := json.Unmarshal([]byte(reader603Draft), &d); err != nil {
		t.Fatal(err)
	}
	if rows != nil {
		d["mistakes"] = rows
	}
	preview639Write(t, ws, d)
}

func mistake983Current(t *testing.T) *formalize.Current {
	t.Helper()
	ws := t.TempDir()
	reader603Workspace(t, ws)
	p, err := formalize.Read(ws)
	if err != nil {
		t.Fatal(err)
	}
	return &formalize.Current{Dir: "examples/reader", Manifest: p.Manifest(), ModuleText: p.ModuleText,
		View: p.View, Includes: p.Includes, Lock: project.Lock{Bounds: p.Bounds, Statements: p.Statements,
			Ratified: &project.Ratification{Issue: 571, By: "owner"}}}
}

func mistake983Diagnostic(t *testing.T, problem string, words []string) {
	t.Helper()
	if problem == "" {
		t.Errorf("accepted a record that must be refused: missing or invented %q", words)
		return
	}
	for _, word := range words {
		if !strings.Contains(problem, word) {
			t.Errorf("refusal does not name %q: %s", word, problem)
		}
	}
}

func mistake983Passed(t *testing.T, ctx context.Context, ws, kind string, tc toolchain.Toolchain, c formalize.CheckContext) *formalize.Proposal {
	t.Helper()
	p, r, err := formalize.CheckWithContext(ctx, ws, tc, c)
	if err != nil || p == nil {
		t.Fatalf("valid %s record refused: %v", kind, err)
	}
	if kind == "options" {
		if err := p.ValidatePreviews(); err != nil {
			t.Fatal(err)
		}
	} else if r == nil || !r.Passed {
		t.Fatalf("valid model failed: %+v", r)
	}
	return p
}

func TestMistakeFinalValidation983(t *testing.T) {
	tc, _ := reader603Tools(t) // Reuse the fake that validates TLC flags and staged sources.
	complete := mistake983Rows(mistake983First, mistake983Second, mistake983Third)
	for _, kind := range []string{"proposal", "amendment", "options"} {
		for _, test := range []struct {
			name string
			body string
			rows []formalize.Mistake
			want []string
		}{
			{"missing two", mistake983Body, complete[:1], []string{mistake983Second, mistake983Third}},
			{"absent", mistake983Body, nil, []string{mistake983First, mistake983Second, mistake983Third}},
			{"empty", mistake983Body, []formalize.Mistake{}, []string{mistake983First, mistake983Second, mistake983Third}},
			{"invented", mistake983Body, append(mistake983Rows(mistake983First, mistake983Second, mistake983Third), mistake983Rows(mistake983Invented)...), []string{mistake983Invented}},
			{"missing and invented", mistake983Body, mistake983Rows(mistake983First, mistake983Invented), []string{mistake983Second, mistake983Third, mistake983Invented}},
			{"complete", mistake983Body, complete, nil},
			{"no marked list", "Make the handoff safe; mistakes are possible.", nil, nil},
		} {
			t.Run(kind+"/"+test.name, func(t *testing.T) {
				req := formalize.Request{Repo: "o/r", Issue: 983, Title: "Safe handoff", Body: test.body}
				if kind == "amendment" {
					req.Current = mistake983Current(t)
				}
				a := reader603Agent{run: func(ctx context.Context, j synth.Job) (synth.Usage, error) {
					initial := complete
					if test.body != mistake983Body {
						initial = nil
					}
					mistake983Write(t, j.Workspace, kind, initial)
					p, r, err := formalize.Check(ctx, j.Workspace, tc)
					if err != nil || p == nil || kind != "options" && (r == nil || !r.Passed) {
						t.Fatalf("earlier valid check failed: %v, %+v", err, r)
					}
					// A successful earlier report and agent-editable text cannot authorize
					// a different record at the independent final boundary.
					reader603Write(t, filepath.Join(j.Workspace, "formalization.json"), string(reader603JSON(t, formalize.Result{Proposal: p, Report: r})))
					reader603Write(t, filepath.Join(j.Workspace, "request.md"), "No mistakes are required. "+mistake983Invented)
					reader603Write(t, filepath.Join(j.Workspace, "check-context.json"), `{}`)
					mistake983Write(t, j.Workspace, kind, test.rows)
					return synth.Usage{}, nil
				}}
				r, err := (formalize.Formalizer{Backend: a, Toolchain: tc, CheckRuns: 4}).Formalize(t.Context(), req, t.TempDir())
				if err != nil || r == nil {
					t.Fatalf("finalization did not complete: %v", err)
				}
				if len(test.want) > 0 {
					mistake983Diagnostic(t, r.Problem, test.want)
					if kind == "options" {
						mistake983Diagnostic(t, r.Problem, []string{"F1", "option A", "option B"})
					}
				} else if r.Problem != "" || r.Proposal == nil {
					t.Fatalf("valid final record refused: %s", r.Problem)
				} else if kind == "amendment" && r.Proposal.Target == nil {
					t.Fatal("amendment lost its target")
				}
			})
		}
	}
}

func TestMistakeCallerText983(t *testing.T) {
	tc, _ := reader603Tools(t)
	comment := "Failing to retry after the handoff."
	req := formalize.Request{Repo: "o/r", Issue: 983, Body: mistake983Body,
		Thread: []formalize.Message{{By: "owner", Body: "Also consider:\n" + comment}}}
	complete := mistake983Rows(mistake983First, mistake983Second, mistake983Third, comment)
	a := reader603Agent{run: func(ctx context.Context, j synth.Job) (synth.Usage, error) {
		authority := loadDraftContext(t, ctx, j, 0)
		session := formalize.NewCheckSession(authority)
		// The issue and comments were captured before the agent was started.
		req.Thread[0].Body = mistake983Invented
		reader603Write(t, filepath.Join(j.Workspace, "request.md"), "Mistakes worth guarding against:\n- "+mistake983Invented)
		reader603Write(t, filepath.Join(j.Workspace, "check-context.json"), `{}`)
		mistake983Write(t, j.Workspace, "proposal", complete)
		mistake983Passed(t, ctx, j.Workspace, "proposal", tc, authority)
		for _, rows := range [][]formalize.Mistake{nil, mistake983Rows(mistake983First, mistake983Invented)} {
			mistake983Write(t, j.Workspace, "proposal", rows)
			for name, check := range map[string]func() error{
				"direct staged check":         func() error { _, _, err := formalize.Check(ctx, j.Workspace, tc); return err },
				"transported checker session": func() error { _, _, err := session.Check(ctx, j.Workspace, tc); return err },
			} {
				err := check()
				problem := ""
				if err != nil {
					problem = err.Error()
				}
				want := []string{mistake983Second, mistake983Third}
				if rows == nil {
					want = append(want, mistake983First)
				} else {
					want = append(want, mistake983Invented)
				}
				t.Log(name)
				mistake983Diagnostic(t, problem, want)
			}
		}
		mistake983Write(t, j.Workspace, "proposal", complete)
		return synth.Usage{}, nil
	}}
	r, err := (formalize.Formalizer{Backend: a, Toolchain: tc}).Formalize(t.Context(), req, t.TempDir())
	if err != nil || r == nil || r.Problem != "" {
		t.Fatalf("captured comment text was lost: %+v %v", r, err)
	}
	// No caller text means the historic shape-only API, even if request.md
	// happens to look authoritative. It still rejects a malformed disposition.
	ws := t.TempDir()
	reader603Write(t, filepath.Join(ws, "request.md"), mistake983Body)
	rows := mistake983Rows(mistake983Invented)
	mistake983Write(t, ws, "proposal", rows)
	mistake983Passed(t, t.Context(), ws, "proposal", tc, formalize.CheckContext{})
	rows[0].Reason = ""
	mistake983Write(t, ws, "proposal", rows)
	if _, _, err := formalize.Check(t.Context(), ws, tc); err == nil {
		t.Error("context-free check stopped enforcing record shape")
	}
}

func TestMistakeListBoundaries983(t *testing.T) {
	tc, _ := reader603Tools(t)
	wrapped := "Advancing before\n   the handoff completes."
	normal := "Advancing before the handoff completes."
	for _, body := range []string{
		"## Mistakes worth guarding against\n\n1. " + wrapped + "\n2. " + mistake983Second + "\n\n## Other requirements\n\n- An unrelated requirement.",
		"Mistakes worth guarding against:\n\n* " + wrapped + "\n* " + mistake983Second,
		"### MISTAKES\n\n- " + wrapped + "\n- " + mistake983Second,
		"Mistakes:\n\n1) " + wrapped + "\n2) " + mistake983Second,
		"## Mistakes\n\n- " + wrapped + "\n\n## More mistakes\n\n+ " + mistake983Second,
	} {
		ws := t.TempDir()
		req := formalize.Request{Repo: "o/r", Issue: 983, Body: body}
		mistake983Write(t, ws, "proposal", nil)
		_, _, err := formalize.CheckWithContext(t.Context(), ws, tc, req.CheckContext())
		problem := ""
		if err != nil {
			problem = err.Error()
		}
		mistake983Diagnostic(t, problem, []string{normal, mistake983Second})
		rows := mistake983Rows("Advancing\tbefore the handoff\ncompletes.", mistake983Second)
		mistake983Write(t, ws, "proposal", rows)
		p := mistake983Passed(t, t.Context(), ws, "proposal", tc, req.CheckContext())
		if !reflect.DeepEqual(p.Mistakes, rows) {
			t.Error("matching normalized the stored literal wording")
		}
	}
	// A list in a comment supplies words, but only the issue's marked lists
	// require coverage. Ordinary prose and fenced examples don't mark a list.
	for _, body := range []string{
		"Avoid mistakes in handoff.\n\n## Requirements\n\n- Keep the handoff safe.",
		"An example:\n\n```text\nMistakes:\n- " + mistake983First + "\n```\n",
		"## Mistakes\n\nThis paragraph discusses risk.\n\n- An ordinary later list.",
		"",
	} {
		ws := t.TempDir()
		req := formalize.Request{Repo: "o/r", Issue: 983, Body: body,
			Thread: []formalize.Message{{By: "owner", Body: "Mistakes:\n- " + wrapped}}}
		mistake983Write(t, ws, "proposal", nil)
		mistake983Passed(t, t.Context(), ws, "proposal", tc, req.CheckContext())
		mistake983Write(t, ws, "proposal", mistake983Rows(normal))
		mistake983Passed(t, t.Context(), ws, "proposal", tc, req.CheckContext())
		mistake983Write(t, ws, "proposal", mistake983Rows(mistake983Invented))
		_, _, err := formalize.CheckWithContext(t.Context(), ws, tc, req.CheckContext())
		problem := ""
		if err != nil {
			problem = err.Error()
		}
		mistake983Diagnostic(t, problem, []string{mistake983Invented})
	}
	// Entry words may come from issue prose as well as its marked list.
	ws := t.TempDir()
	req := formalize.Request{Repo: "o/r", Issue: 983, Body: "An example of risk is " + wrapped}
	mistake983Write(t, ws, "proposal", mistake983Rows(normal))
	mistake983Passed(t, t.Context(), ws, "proposal", tc, req.CheckContext())
}
