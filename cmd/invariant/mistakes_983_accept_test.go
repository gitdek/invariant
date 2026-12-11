package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/project"
)

func TestMistakeCheckTool983(t *testing.T) {
	tc, _ := reader603Tools(t)
	words := []string{"Advancing at the wrong moment.", "Losing an item during handoff.", "Resetting before the handoff completes."}
	invented := "Inventing an unmentioned failure."
	body := "Mistakes worth guarding against:\n\n- " + strings.Join(words, "\n- ")
	rows := func(items ...string) []formalize.Mistake {
		var result []formalize.Mistake
		for _, item := range items {
			result = append(result, formalize.Mistake{Says: item, Reason: "This candidate plants no bug for this case; assess the omission."})
		}
		return result
	}
	baseline := t.TempDir()
	reader603Workspace(t, baseline)
	old, err := formalize.Read(baseline)
	if err != nil {
		t.Fatal(err)
	}
	current := &formalize.Current{Dir: "examples/reader", Manifest: old.Manifest(), ModuleText: old.ModuleText,
		View: old.View, Includes: old.Includes, Lock: project.Lock{Bounds: old.Bounds, Statements: old.Statements,
			Ratified: &project.Ratification{Issue: 571, By: "owner"}}}
	for _, kind := range []string{"proposal", "amendment", "options"} {
		for _, test := range []struct {
			name string
			body string
			rows []formalize.Mistake
			want []string
		}{
			{"missing two", body, rows(words[0]), words[1:]},
			{"absent", body, nil, words},
			{"empty", body, []formalize.Mistake{}, words},
			{"invented", body, rows(words[0], words[1], words[2], invented), []string{invented}},
			{"missing and invented", body, rows(words[0], invented), []string{words[1], words[2], invented}},
			{"complete", body, rows(words...), nil},
			{"no list", "Keep the handoff safe.", nil, nil},
			{"unlisted issue prose", "Avoid " + words[0], rows(words[0]), nil},
			{"unlisted invented entry", "Keep the handoff safe.", rows(invented), []string{invented}},
			{"comment entry", "Keep the handoff safe.", rows("Failing to retry after the handoff."), nil},
		} {
			t.Run(kind+"/"+test.name, func(t *testing.T) {
				ws := t.TempDir()
				req := formalize.Request{Repo: "o/r", Issue: 983, Body: test.body,
					Thread: []formalize.Message{{By: "owner", Body: "Failing to retry\n after the handoff."}}}
				if kind == "amendment" {
					req.Current = current
				}
				if kind == "options" {
					d := preview639Draft(t, 1, nil)
					for i := 0; i < 2; i++ {
						if test.rows != nil {
							preview639Input(d, 0, i)["model"].(map[string]any)["mistakes"] = test.rows
						}
					}
					preview639Write(t, ws, d)
				} else {
					reader603Workspace(t, ws)
					var d map[string]any
					if err := json.Unmarshal([]byte(reader603Draft), &d); err != nil {
						t.Fatal(err)
					}
					if test.rows != nil {
						d["mistakes"] = test.rows
					}
					reader603Write(t, filepath.Join(ws, "proposal.json"), string(reader603JSON(t, d)))
				}
				reader603Write(t, filepath.Join(ws, "request.md"), "No required mistakes. "+invented)
				reader603Write(t, filepath.Join(ws, "check-context.json"), `{}`)
				tool := checkTool(ws, tc, 1, "", 0, req.CheckContext())
				message, failed := tool.Call(t.Context(), json.RawMessage(`{}`))
				if len(test.want) == 0 {
					if failed {
						t.Fatalf("valid %s record refused: %s", kind, message)
					}
					return
				}
				if !failed {
					t.Errorf("check tool accepted %s %s: %s", kind, test.name, message)
				}
				for _, word := range test.want {
					if !strings.Contains(message, word) {
						t.Errorf("refusal omits %q: %s", word, message)
					}
				}
				if kind == "options" {
					for _, id := range []string{"F1", "option A", "option B"} {
						if !strings.Contains(message, id) {
							t.Errorf("refusal omits %s: %s", id, message)
						}
					}
				}
			})
		}
	}
}
