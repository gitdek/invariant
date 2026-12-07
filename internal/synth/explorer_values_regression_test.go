package synth

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/verify"
)

// The gate's agreement harness only calls Init() and Successors(s), so an
// explorer declared as package-level function values explores just as one
// declared as functions does. Without Try the gate takes its agreement path,
// which has no every-step check, so the review is that check: discovery must
// find such an explorer, or its build would merge unreviewed (#933).
func TestDriverReviewFindsExplorerFunctionValues(t *testing.T) {
	const approves = `{"approved":true,"text":"I read the explorer and its operation bindings."}`
	source, err := os.ReadFile("../../examples/03-log-buffer/logbuffer/explore.go")
	if err != nil {
		t.Fatal(err)
	}
	const initDecl = "func Init() State { return State{} }"
	if strings.Count(string(source), initDecl) != 1 || strings.Count(string(source), "func Try(") != 1 {
		t.Fatal("the fixture must contain the Init and Try declarations to rewrite")
	}
	steps := strings.Replace(string(source), "func Try(", "func tryValues(", 1)
	successors := "func(s State) []State {\n\tvar next []State\n\ttryValues(s, func(_ string, _ []any, n State) { next = append(next, n) })\n\treturn next\n}"
	single := strings.Replace(steps, initDecl, "var Init = func() State { return State{} }\n\nvar Successors = "+successors, 1)
	grouped := strings.Replace(steps, initDecl, "var (\n\tInit       = func() State { return State{} }\n\tSuccessors = "+successors+"\n)", 1)
	mixed := strings.Replace(steps, initDecl, "", 1) + "\nvar Successors = " + successors + "\n"
	for _, tc := range []struct {
		name   string
		files  map[string]string
		review []string
		runErr error
	}{
		{
			name:   "function values",
			files:  map[string]string{"environment.go": single},
			review: []string{"environment.go"},
		},
		{
			name:   "grouped function values",
			files:  map[string]string{"environment.go": grouped},
			review: []string{"environment.go"},
		},
		{
			name: "an Init function with a Successors value",
			files: map[string]string{
				"initial.go":     "package logbuffer\n\n" + initDecl + "\n",
				"environment.go": mixed,
			},
			review: []string{"initial.go", "environment.go"},
		},
		{
			name:   "function values whose review can't finish",
			files:  map[string]string{"environment.go": single},
			review: []string{"environment.go"},
			runErr: context.DeadlineExceeded,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "project")
			if err := copyDir("../../examples/03-log-buffer", dir); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(dir, "logbuffer", "explore.go")); err != nil {
				t.Fatal(err)
			}
			for name, body := range tc.files {
				if err := os.WriteFile(filepath.Join(dir, "logbuffer", name), []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			p, err := project.Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			if verify.Explores(p) {
				t.Fatal("the fixture must take the gate's agreement path, which has no every-step check")
			}
			files := map[string]string{}
			for _, name := range tc.review {
				files["logbuffer/"+name] = tc.files[name]
			}
			b := &review933Backend{t: t, summary: approves, outcome: "success", err: tc.runErr, files: files}
			r, err := ReviewDriver(t.Context(), b, dir, filepath.Join(t.TempDir(), "review.jsonl"))
			if b.calls != 1 || r == nil || r.Of != "explorer" {
				t.Fatalf("an explorer declared as function values wasn't reviewed: result=%+v error=%v calls=%d", r, err, b.calls)
			}
			if (err == nil) != (tc.runErr == nil) || review933Approved(t, r) != (tc.runErr == nil) {
				t.Fatalf("only a completed explorer review can approve: result=%+v error=%v", r, err)
			}
		})
	}
}
