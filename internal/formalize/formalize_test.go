package formalize

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/gitdek/invariant/internal/synth"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// workspace copies testdata/buffer into a temporary workspace, applying
// edits to its files.
func workspace(t *testing.T, edits map[string]func(string) string) string {
	t.Helper()
	ws := t.TempDir()
	for _, name := range []string{"BoundedBuffer.tla", "proposal.json"} {
		b, err := os.ReadFile(filepath.Join("testdata", "buffer", name))
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		if edit, ok := edits[name]; ok {
			text = edit(text)
		}
		if err := os.WriteFile(filepath.Join(ws, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	view := `{"version":1,"state":[{"id":"all","when":true,"label":"Buffer"}],"step":[{"id":"all","when":true,"label":"Update buffer"}]}`
	if edit, ok := edits["view.json"]; ok {
		view = edit(view)
	}
	if err := os.WriteFile(filepath.Join(ws, "view.json"), []byte(view), 0o644); err != nil {
		t.Fatal(err)
	}
	return ws
}

func replace(from, to string) func(string) string {
	return func(s string) string { return strings.Replace(s, from, to, 1) }
}

func TestReadPinsTheDraft(t *testing.T) {
	p, err := Read(workspace(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	if !p.Ratifiable() || !strings.HasPrefix(p.Hash, "sha256:") {
		t.Fatalf("proposal = %+v", p)
	}
	for _, s := range p.Statements {
		if !strings.HasPrefix(s.SHA256, "sha256:") {
			t.Errorf("%s isn't pinned", s.Name)
		}
	}
	pinned, err := p.Pinned()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"WithinCap ==", "PutWhenFull ==", "Spec ==", "vars =="} {
		if !strings.Contains(pinned, want) {
			t.Errorf("the pinned text lacks %q", want)
		}
	}
	for _, model := range []string{"Init ==", "Next ==", "Put(m) ==", "Take =="} {
		if strings.Contains(pinned, model) {
			t.Errorf("the pinned text includes the model's %q", model)
		}
	}
	// The hash covers the plain-language meaning as well as the TLA+.
	q, _ := Read(workspace(t, map[string]func(string) string{"proposal.json": replace("never holds more than", "rarely holds more than")}))
	if q.Hash == p.Hash {
		t.Error("changing what a statement says must change the proposal's hash")
	}
}

func TestReadRejectsBadDrafts(t *testing.T) {
	for name, tc := range map[string]struct {
		edits map[string]func(string) string
		want  string
	}{
		"slug":                       {map[string]func(string) string{"proposal.json": replace(`"bounded-buffer"`, `"Bounded Buffer"`)}, "kebab case"},
		"module name":                {map[string]func(string) string{"BoundedBuffer.tla": replace("MODULE BoundedBuffer", "MODULE Buffer")}, "must begin with ---- MODULE BoundedBuffer"},
		"no module":                  {map[string]func(string) string{"proposal.json": replace(`"module": "BoundedBuffer"`, `"module": "Missing"`)}, "Missing.tla can't be read"},
		"undefined":                  {map[string]func(string) string{"proposal.json": replace(`"name": "CanFill"`, `"name": "CanOverflow"`)}, "CanOverflow"},
		"bad expect":                 {map[string]func(string) string{"proposal.json": replace(`"expect": "WithinCap"`, `"expect": "Nope"`)}, "isn't a ratified invariant"},
		"no spec":                    {map[string]func(string) string{"proposal.json": replace(`"kind": "spec"`, `"kind": "invariant"`)}, `want exactly one statement of kind "spec"`},
		"lonely fork":                {map[string]func(string) string{"proposal.json": replace(`"forks": []`, `"forks": [{"id": "F1", "question": "Which?", "options": [{"id": "A", "says": "This."}]}]`)}, "at least two options"},
		"model is not":               {map[string]func(string) string{"proposal.json": replace(`"name": "CanFill"`, `"name": "Next"`)}, "belongs to the factory's model"},
		"second mistake reference":   {map[string]func(string) string{"proposal.json": replace(`"forks": []`, `"mistakes": [{"says": "Appending after checking capacity.", "bugs": ["PutWhenFull", "Put"]}]`)}, `bug reference 2 "Put"`},
		"mistake reference case":     {map[string]func(string) string{"proposal.json": replace(`"forks": []`, `"mistakes": [{"says": "Appending after checking capacity.", "bugs": ["putwhenfull"]}]`)}, `"putwhenfull" is not a declared statement`},
		"empty mistake dispositions": {map[string]func(string) string{"proposal.json": replace(`"forks": []`, `"mistakes": [{"says": "Dropping a handoff.", "bugs": [], "reason": "\t\n"}]`)}, "needs bugs or a nonblank reason"},
		"blank reason beside bugs":   {map[string]func(string) string{"proposal.json": replace(`"forks": []`, `"mistakes": [{"says": "Appending after checking capacity.", "bugs": ["PutWhenFull"], "reason": " "}]`)}, "not both"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Read(workspace(t, tc.edits))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v; want %q", err, tc.want)
			}
		})
	}
}

func TestMistakesKeepExactWordsWithoutChangingLocks(t *testing.T) {
	ws := workspace(t, nil)
	p, err := Read(ws)
	if err != nil {
		t.Fatal(err)
	}
	hash := p.Hash
	statements := append(p.Statements[:0:0], p.Statements...)
	dir := t.TempDir()
	if err := p.Write(dir, "", nil); err != nil {
		t.Fatal(err)
	}
	lock, err := os.ReadFile(filepath.Join(dir, ".invariant/ratified.lock"))
	if err != nil {
		t.Fatal(err)
	}
	rows := []Mistake{
		{Says: "  Accepting | `Cap`\n\tbefore checking.  ", Bugs: []string{"PutWhenFull"}},
		{Says: "Skipping the same check on retry.", Bugs: []string{"PutWhenFull"}},
		{Says: "Losing <a page> in handoff.", Reason: "  No handoff\nexists in this model.  "},
	}
	p.Mistakes = rows
	data, err := json.Marshal(p.Draft)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "proposal.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	p, err = Read(ws)
	if err != nil {
		t.Fatal(err)
	}
	if p.Hash != hash || !reflect.DeepEqual(p.Statements, statements) || !reflect.DeepEqual(p.Mistakes, rows) {
		t.Fatal("mistakes changed statement identity or lost literal wording")
	}
	if err := p.Write(dir, "", nil); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, ".invariant/ratified.lock"))
	if err != nil || !bytes.Equal(got, lock) {
		t.Fatalf("explanatory metadata changed the lock: %v", err)
	}
	// A saved proposal is checked again even if its statements were pinned.
	p.Mistakes[1].Bugs = []string{"WithinCap"}
	for _, err := range []error{p.Pin(), p.ValidateReader(), p.Write(t.TempDir(), "", nil)} {
		if err == nil || !strings.Contains(err.Error(), "mistake 2") || !strings.Contains(err.Error(), "WithinCap") {
			t.Errorf("bad saved record was not identified: %v", err)
		}
	}
}

func TestPromptKeepsBugGuidanceWithoutListedMistakes(t *testing.T) {
	for _, existing := range []*Existing{nil, {Paths: []string{"src/buffer.ts"}}} {
		prompt := Prompt(Request{Title: "A buffer", Body: "Hold at most two items.", Existing: existing}, 3)
		if !strings.Contains(prompt, "when the issue lists no mistakes, add at least one bug, for the invariant that matters most") {
			t.Error("no-list drafting lost its known-bug guidance")
		}
		if existing != nil && !strings.Contains(prompt, "If it lists no mistakes, add known bugs for the mistakes that matter most, the kind the code's own tests guard against") {
			t.Error("no-list existing-code drafting lost its guidance")
		}
	}
}

func TestForksNeedNoModule(t *testing.T) {
	ws := t.TempDir()
	os.WriteFile(filepath.Join(ws, "proposal.json"), []byte(`{"forks": [{"id": "F1", "question": "When the buffer is full, what happens?",
		"options": [{"id": "A", "says": "The producer waits."}, {"id": "B", "says": "The oldest item is dropped."}]}]}`), 0o644)
	p, err := Read(ws)
	if err != nil || p.Ratifiable() || len(p.Forks) != 1 {
		t.Fatalf("p = %+v, err = %v", p, err)
	}
	if o, ok := p.Forks[0].Option("b"); !ok || o.Says != "The oldest item is dropped." {
		t.Error("options are found by id, in either case")
	}
}

func TestWriteLaysOutAProject(t *testing.T) {
	p, err := Read(workspace(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := p.Write(dir, "# Add a bounded buffer\n", nil); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{".invariant/invariant.json", ".invariant/ratified.lock", ".invariant/specs/BoundedBuffer.tla", ".invariant/request.md"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Error(err)
		}
	}
}

func TestRequestMarkdown(t *testing.T) {
	r := Request{Repo: "o/r", Issue: 7, Title: "Add a bounded buffer", Body: "Producers and a shipper.", Author: "gitdek",
		Thread:  []Message{{By: "gitdek", Body: "Keep it small."}},
		Answers: []Answer{{Fork: "F1", Question: "When it's full?", Option: "A", Says: "The producer waits.", By: "gitdek", Comment: "https://c"}}}
	got := r.Markdown()
	for _, want := range []string{"# Add a bounded buffer", "Issue #7 in o/r, opened by @gitdek.", "## Decided", "**F1. When it's full?** A. The producer waits. (decided by @gitdek: https://c)", "**@gitdek:**\n\nKeep it small."} {
		if !strings.Contains(got, want) {
			t.Errorf("markdown lacks %q:\n%s", want, got)
		}
	}
}

// A proposal for existing code becomes a project that holds a model and a
// driver, and checks the named code where it is (D-0054).
func TestExistingManifest(t *testing.T) {
	p := &Proposal{Draft: Draft{Name: "analysis leases", Module: "Leases", Package: "leases", Language: "typescript", Existing: []string{"src/lib", "migrations/admin"}}}
	m := p.Manifest()
	if m.Code != "." || m.Conformance != "conformance.ts" || m.Language != "typescript" || m.Exhaustive || strings.Join(m.Existing, ",") != "src/lib,migrations/admin" {
		t.Errorf("manifest %+v", m)
	}
	req := Request{Repo: "gitdek/copythis-ad", Issue: 1, Title: "Check leases", Existing: &Existing{Paths: []string{"src/lib"}}}
	if md := req.Markdown(); !strings.Contains(md, "## The code to check") || !strings.Contains(md, "`src/lib`") {
		t.Errorf("request %s", md)
	}
	if pr := Prompt(req, 3); !strings.Contains(pr, "writes a driver that runs existing code") || !strings.Contains(pr, "Don't read intent into the code") {
		t.Error("the prompt doesn't explain checking existing code")
	}
}

// scripted is an agent that writes a fixed draft.
type scripted struct{ proposal string }

func (scripted) Name() string { return "scripted" }

func (s scripted) Run(_ context.Context, job synth.Job) (synth.Usage, error) {
	return synth.Usage{}, os.WriteFile(filepath.Join(job.Workspace, "proposal.json"), []byte(s.proposal), 0o644)
}

// A new project's draft isn't an amendment. The formalizer once treated
// every draft that checked out as one, and panicked on copythis-ad#33, the
// first new project after amendments were built.
func TestANewProjectsDraftIsNoAmendment(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "src"), 0o755)
	os.WriteFile(filepath.Join(root, "src", "store.ts"), []byte("export class Store {}"), 0o644)
	f := Formalizer{Backend: scripted{stepFork560},
		CheckRuns: 1, Timeout: time.Minute}
	req := Request{Repo: "gitdek/copythis-ad", Issue: 33, Title: "Check leases", ParentPlan: 10, Existing: &Existing{Paths: []string{"src"}, Root: root}}
	r, err := f.Formalize(context.Background(), req, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if r.Problem != "" || r.Proposal == nil || len(r.Proposal.Forks) != 1 || r.Proposal.Target != nil {
		t.Fatalf("result %+v", r)
	}
	if got := strings.Join(r.Proposal.Existing, ","); got != "src" || r.Proposal.Language != "typescript" {
		t.Errorf("existing %s, language %s", got, r.Proposal.Language)
	}
}
