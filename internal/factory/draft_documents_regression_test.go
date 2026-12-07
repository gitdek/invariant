package factory

import (
	"context"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/repository"
	"github.com/gitdek/invariant/internal/synth"
)

func TestDraftReferencesKeepRepositoryPaths(t *testing.T) {
	text := "Read `docs/a.md:12:3`, docs/b.go:10-20, and .invariant/repository.json.\n" +
		"[c](./docs/c.md#section) [spaces](<docs/file name.md>) `docs/a.md#again` " +
		"https://github.com/owner/repo/blob/main/docs/d.md#L3-L5 " +
		"[external](https://elsewhere.invalid/docs/secret.md) https://github.com/other/repo/blob/main/docs/other.md " +
		"[mail](mailto:person@example.invalid) `src/lib` " +
		"[docs/external-label.md](https://elsewhere.invalid/guide.md) " +
		"`/invariant choose F1 A` /invariant solve docs/on-command.md"
	// src/lib is a committed directory; a backtick span needs no extension
	// when the source commit holds the path.
	got := documentReferences(text, "owner/repo", func(name string) (bool, bool) { return name == "src/lib", name == "src/lib" })
	want := []string{"docs/a.md", "docs/b.go", ".invariant/repository.json", "docs/c.md", "docs/file name.md", "docs/d.md", "src/lib", "docs/on-command.md"}
	slices.Sort(got)
	slices.Sort(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("references = %q, want %q", got, want)
	}
}

// Each path is shown verbatim in a code span, where GitHub reads no markup,
// autolink or @mention; control and format characters are shown as escapes.
func TestDraftNoticeRendersPathsLiterally(t *testing.T) {
	for _, c := range []struct{ name, want string }{
		{"docs/<details>**rules**[link](bad).md", "`docs/<details>**rules**[link](bad).md`"},
		{"@types/node", "`@types/node`"},
		{"www.example.com/x.md", "`www.example.com/x.md`"},
		{"docs/a`b``c.md", "```docs/a`b``c.md```"},
		{"`edge`", "`` `edge` ``"},
		{" spaced ", "`  spaced  `"},
		{"docs/line\nbreak\x00\u202e.md", "`docs/line\\x0abreak\\x00\\u202e.md`"},
	} {
		p := &formalize.Proposal{Documents: &formalize.Documents{Omissions: []repository.DraftOmission{{Path: c.name, Reason: "missing"}}}}
		notice := documentsNotRead(p)
		if !strings.Contains(notice, "\n- "+c.want+": missing\n") || strings.Count(notice, "\n- ") != 1 {
			t.Errorf("notice shows %q as %s, want %s", c.name, notice, c.want)
		}
	}
}

func TestDraftDocumentsFollowRetainedAmendment(t *testing.T) {
	tc, _ := reader603Tools(t)
	ws := t.TempDir()
	reader603Workspace(t, ws)
	old, _ := reader603Checked(t, ws, tc)
	r := newRig(t)
	root := documentCheckout927(t, r)
	dir := "examples/reader-lifecycle"
	if err := old.Write(filepath.Join(root, dir), "original", &project.Ratification{Issue: 571, By: "gitdek", Proposal: old.Hash}); err != nil {
		t.Fatal(err)
	}
	declareDocuments927(t, root, []string{"docs/state.md"})
	want := []byte("The captured document.\n")
	writeDocument927(t, root, "docs/state.md", want)
	commit := commitDocuments927(t, r, root)
	calls := 0
	r.f.Formalizer = formalize.Formalizer{Toolchain: tc, Backend: comparison648Agent{run: func(_ context.Context, job synth.Job) (synth.Usage, error) {
		calls++
		if exactDocument927(workspaceDocuments927(t, job.Workspace), want) == "" {
			t.Fatal("revision did not retain its baseline's document bytes")
		}
		stagedDocumentIndex927(t, job, commit, "docs/state.md")
		reader603Workspace(t, job.Workspace)
		reader603Write(t, filepath.Join(job.Workspace, "proposal.json"), strings.ReplaceAll(reader603Draft, "The count stays within its limit.", "The count remains within its limit."))
		return synth.Usage{}, nil
	}}}
	r.gh.open(927, "gitdek", "Amend the reader", "Project: "+dir+"\n/invariant solve")
	r.poll()
	r.expect(927, KindProposal, LabelProposal)
	writeDocument927(t, root, "docs/state.md", []byte("Changed after capture.\n"))
	commitDocuments927(t, r, root)
	r.gh.say(927, "gitdek", "Clarify again.\n/invariant revise")
	r.poll()
	post := r.expect(927, KindProposal, LabelProposal)
	if calls != 2 || post.Marker.Proposal.Documents.Commit != commit {
		t.Fatal("amendment revision lost its document capture")
	}
}
