package formalize_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/synth"
	"github.com/gitdek/invariant/internal/toolchain"
)

// baseline982Mark marks a captured model whose reader graph TLC completes
// with a warning that graph completion still refuses. Its model gate passes,
// as #975's baseline's did: Parse calls success with exit status 0 passing.
const baseline982Mark = "\\* graph warning 982\n"

// TLC_EXCEPT_APPLIED_TO_UNKNOWN_FIELD at class 3, a warning graph completion
// refuses, after the initial states, where TLC printed #975's warning.
const baseline982Warning = "@!@!@STARTMSG 2144:3 @!@!@\nThe EXCEPT was applied to non-existing fields of the value at\nline 9, col 1 to line 9, col 20 of module Reader603\n@!@!@ENDMSG 2144 @!@!@\n"

func init() {
	if os.Getenv("INVARIANT_BASELINE982_DOCKER") == "1" {
		os.Exit(baseline982Docker(os.Args[1:]))
	}
}

// baseline982Tools is reader603's Docker double, with the warning added to
// the reader graph run of a marked model only. The gate, every other graph
// and every invariant replay run as reader603's do.
func baseline982Tools(t *testing.T) toolchain.Toolchain {
	t.Helper()
	tc, _ := reader603Tools(t)
	bin := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nexport INVARIANT_BASELINE982_DOCKER=1\nexec '" + strings.ReplaceAll(exe, "'", "'\"'\"'") + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return tc
}

func baseline982Docker(args []string) int {
	var work, dump string
	for i, a := range args {
		if i+1 >= len(args) {
			continue
		}
		switch a {
		case "-v", "--volume":
			if strings.HasSuffix(args[i+1], ":/work") {
				work = strings.TrimSuffix(args[i+1], ":/work")
			}
		case "-dump":
			dump = args[i+1]
		}
	}
	if len(args) == 0 || args[0] != "run" || work == "" || dump == "" || args[len(args)-1] != "Reader603.tla" {
		return reader603Docker(args)
	}
	if model, err := os.ReadFile(filepath.Join(work, "Reader603.tla")); err != nil || !strings.Contains(string(model), baseline982Mark) {
		return reader603Docker(args)
	}
	out, err := os.CreateTemp("", "baseline982-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 93
	}
	defer os.Remove(out.Name())
	stdout := os.Stdout
	os.Stdout = out
	code := reader603Docker(args)
	os.Stdout = stdout
	out.Close()
	b, err := os.ReadFile(out.Name())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 93
	}
	transcript := string(b)
	end := "@!@!@ENDMSG 2190 @!@!@\n"
	at := strings.Index(transcript, end)
	if at < 0 {
		fmt.Fprintln(os.Stderr, "baseline982 Docker double: the transcript has no initial states")
		return 93
	}
	at += len(end)
	fmt.Print(transcript[:at] + baseline982Warning + transcript[at:])
	return code
}

// A baseline reader refusal its view doesn't cause, here a refused TLC graph,
// keeps its cause and says a person has to look: no view or revision can
// change a captured baseline's graph (D-0362, D-0531). The view's own
// refusals keep their guidance: a missing or invalid legacy view, and a fixed
// view (D-0384).
func TestBaselineRefusalGuidance982(t *testing.T) {
	// The revision's baseline is a marked draft, checked before the double
	// warns, so its reader validates.
	tc, _ := reader603Tools(t)
	ws := t.TempDir()
	reader603Workspace(t, ws)
	reader603Write(t, filepath.Join(ws, "Reader603.tla"), reader603Model+baseline982Mark)
	previous, _ := reader603Checked(t, ws, tc)
	tc = baseline982Tools(t)

	ordinary := t.TempDir()
	reader603Workspace(t, ordinary)
	p, _ := reader603Checked(t, ordinary, tc)
	current := func(model, view string) *formalize.Current {
		return &formalize.Current{Dir: "examples/reader-982", Commit: "captured-982", Manifest: p.Manifest(), ModuleText: model, Includes: p.Includes, View: view,
			Lock: project.Lock{Ratified: &project.Ratification{Issue: 571, By: "owner", Proposal: p.Hash}, Bounds: p.Bounds, Statements: p.Statements}}
	}
	refused := p.ModuleText + baseline982Mark
	hiding := strings.Replace(reader603View, `"label":"Continue"`, `"label":"Continue","hide":true`, 1)
	person := []string{"reader_computation", "incomplete or inconsistent TLC completion evidence", "a person has to look", "retries the same captured baseline"}
	guidance := []string{"baseline/view.json", "examples/reader-982/.invariant/view.json", "separate change", "new amendment issue", "captured proposal view is fixed"}
	for _, c := range []struct {
		name    string
		req     formalize.Request
		staged  string // the drafter's baseline/view.json, if it stages one
		wants   []string
		refuses []string
	}{
		{"legacy baseline whose graph fails", formalize.Request{Current: current(refused, "")}, reader603View, person, guidance},
		{"fixed-view baseline whose graph fails", formalize.Request{Current: current(refused, reader603View)}, "", person, guidance},
		{"revision whose baseline graph fails", formalize.Request{Previous: previous}, "", person, guidance},
		{"missing legacy view", formalize.Request{Current: current(p.ModuleText, "")}, "",
			[]string{"baseline/view.json", "original bounds"}, []string{"a person has to look", "new amendment issue"}},
		{"invalid legacy view", formalize.Request{Current: current(p.ModuleText, "")}, hiding,
			[]string{"unreachable_chart", "supply or repair baseline/view.json for the captured model and original bounds, then check again"}, []string{"a person has to look", "new amendment issue"}},
		{"invalid fixed view", formalize.Request{Current: current(p.ModuleText, `{"version":99}`)}, "",
			[]string{"invalid_view", "repair the project's saved examples/reader-982/.invariant/view.json in a separate change, then open a new amendment issue"}, []string{"a person has to look", "repair baseline/view.json"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.req.Repo, c.req.Issue = "o/r", 982
			if prompt := formalize.Prompt(c.req, 4); !strings.Contains(prompt, "A baseline reader refusal its view doesn't cause, such as a refused TLC graph, keeps its cause and says that a person has to look") {
				t.Errorf("the prompt doesn't say which baseline refusals need a person")
			}
			says := func(where, text string) {
				t.Helper()
				for _, want := range c.wants {
					if !strings.Contains(text, want) {
						t.Errorf("%s omits %q: %s", where, want, text)
					}
				}
				for _, wrong := range c.refuses {
					if strings.Contains(text, wrong) {
						t.Errorf("%s says %q: %s", where, wrong, text)
					}
				}
			}
			checks := 0
			a := reader603Agent{run: func(ctx context.Context, j synth.Job) (synth.Usage, error) {
				reader603Workspace(t, j.Workspace)
				if c.staged != "" {
					reader603Write(t, filepath.Join(j.Workspace, "baseline/view.json"), c.staged)
				}
				authority := loadDraftContext(t, ctx, j, 0)
				for name, check := range map[string]func() error{
					"the check tool": func() error { _, _, err := formalize.Check(ctx, j.Workspace, tc); return err },
					"the drafter's check": func() error {
						_, _, err := formalize.CheckWithContext(ctx, j.Workspace, tc, authority)
						return err
					},
				} {
					err := check()
					if err == nil {
						t.Fatalf("%s accepted the baseline", name)
					}
					says(name, err.Error())
					checks++
				}
				return synth.Usage{}, nil
			}}
			r, err := (formalize.Formalizer{Backend: a, Toolchain: tc}).Formalize(t.Context(), c.req, t.TempDir())
			if err != nil || r == nil || r.Problem == "" {
				t.Fatalf("the draft wasn't refused: %+v %v", r, err)
			}
			if checks != 2 {
				t.Fatalf("the agent ran %d checks", checks)
			}
			says("the final check", r.Problem)
		})
	}
}
