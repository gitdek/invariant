package factory

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/synth"
)

func TestDraftExplicitExtensionlessReferences927(t *testing.T) {
	committed := func(name string) (bool, bool) { return name == "LICENSE", false }
	for _, text := range []string{
		"`LICENSE`",
		"[license](LICENSE)",
		"[license](././LICENSE#terms)",
		"https://github.com/owner/repo/blob/main/LICENSE#L1-L3",
		"[license](https://github.com/owner/repo/blob/main/LICENSE#L1)",
	} {
		t.Run(text, func(t *testing.T) {
			if got := documentReferences(text, "owner/repo", committed); !slices.Equal(got, []string{"LICENSE"}) {
				t.Fatalf("references = %q, want LICENSE", got)
			}
			// A link names a path whether or not it was committed; a
			// backtick span without a directory and an extension names one
			// only when the source commit holds it.
			want := []string{"LICENSE"}
			if text == "`LICENSE`" {
				want = nil
			}
			if got := documentReferences(text, "owner/repo", nil); !slices.Equal(got, want) {
				t.Fatalf("uncommitted references = %q, want %q", got, want)
			}
		})
	}
	text := "Ordinary prose [external](https://elsewhere.invalid/LICENSE) https://github.com/other/repo/blob/main/LICENSE"
	if got := documentReferences(text, "owner/repo", committed); len(got) != 0 {
		t.Fatalf("prose or external links became repository references: %q", got)
	}
}

func TestDraftRelativeReferenceNormalization927(t *testing.T) {
	// A link that escapes or is absolute is kept intact, so it can't alias
	// a supplied file; the same spelling in backticks is not a repository
	// path at all.
	text := "[PRD](docs/./PRD.md#rules) `././docs/PRD.md:4` docs//PRD.md " +
		"https://github.com/owner/repo/blob/main/docs/sub/../PRD.md#L1 " +
		"[missing](docs/./missing.md) `././docs/missing.md` docs/missing.md " +
		"[up](../docs/PRD.md) [root](/docs/PRD.md) [around](docs/../../docs/PRD.md) " +
		"`../docs/PRD.md` `/docs/PRD.md` `docs/../../docs/PRD.md` /work/docs/PRD.md"
	got := documentReferences(text, "owner/repo", nil)
	want := []string{"docs/PRD.md", "docs/missing.md", "../docs/PRD.md", "/docs/PRD.md", "docs/../../docs/PRD.md"}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("references = %q, want %q", got, want)
	}
}

func TestDraftReferenceAvailabilityAndNotice927(t *testing.T) {
	r := newRig(t)
	root := documentCheckout927(t, r)
	declareDocuments927(t, root, []string{"docs/PRD.md", "AUTHORS", "docs/missing.md"})
	writeDocument927(t, root, "docs/PRD.md", []byte("The project releases each lease.\n"))
	writeDocument927(t, root, "AUTHORS", []byte("The repository's authors.\n"))
	commit := commitDocuments927(t, r, root)
	want := []string{"COPYING", "LICENSE", "NOTICE", "docs/missing.md"}
	check := func(d *formalize.Documents) {
		t.Helper()
		if d == nil || d.Commit != commit {
			t.Fatalf("lost document capture: %+v", d)
		}
		var omitted []string
		for _, omission := range d.Omissions {
			omitted = append(omitted, omission.Path)
			if omission.Reason == "" {
				t.Errorf("omission has no reason: %s", omission.Path)
			}
		}
		slices.Sort(omitted)
		if !slices.Equal(omitted, want) {
			t.Errorf("omissions = %q, want %q", omitted, want)
		}
	}
	tc, _ := reader603Tools(t)
	r.f.Formalizer = formalize.Formalizer{Toolchain: tc, Timeout: time.Minute, Backend: comparison648Agent{run: func(_ context.Context, job synth.Job) (synth.Usage, error) {
		index := stagedDocumentIndex927(t, job, commit, want...)
		var d formalize.Documents
		if err := json.Unmarshal([]byte(index), &d); err != nil {
			t.Fatal(err)
		}
		check(&d)
		reader603Workspace(t, job.Workspace)
		return synth.Usage{}, nil
	}}}
	r.gh.open(927, "gitdek", "Read `LICENSE`", "Project: examples/new-leases\n"+
		"Read [PRD](docs/./PRD.md#rules), `././docs/PRD.md:2` and [authors](././AUTHORS).\n"+
		"Read [notice](NOTICE), https://github.com/o/r/blob/main/COPYING#L1, and [missing](docs/./missing.md).\n/invariant solve")
	r.gh.say(927, "gitdek", "Read [license](././LICENSE) and `././docs/missing.md`, also docs/missing.md.")
	r.poll()
	post := r.expect(927, KindProposal, LabelProposal)
	check(post.Marker.Proposal.Documents)
	notice := visibleDocumentNotice927(t, post.Comment.Body, want...)
	for _, name := range want {
		documentReason927(t, notice, name)
	}
	for _, name := range []string{"PRD.md", "AUTHORS", "examples/new-leases"} {
		if strings.Contains(notice, name) {
			t.Errorf("notice falsely names %s as unavailable: %s", name, notice)
		}
	}
	var saved formalize.Result
	if err := json.Unmarshal(savedDocuments927(t, r, 927), &saved); err != nil {
		t.Fatal(err)
	}
	check(saved.Documents)
	check(saved.Proposal.Documents)
}

// A capture with nothing available, supplied or omitted keeps its commit in
// the run result, and adds nothing to the proposal, so the draft is published
// exactly as it was before #927 (#911's small-draft pin depends on that).
func TestDraftEmptyDocumentCaptureKeepsRunCommit927(t *testing.T) {
	tc, _ := reader603Tools(t)
	for _, manifest := range []string{"absent", "empty"} {
		t.Run(manifest, func(t *testing.T) {
			r := newRig(t)
			root := documentCheckout927(t, r)
			if manifest == "empty" {
				declareDocuments927(t, root, []string{})
			}
			writeDocument927(t, root, "docs/unlisted.md", []byte("No document is requested or declared.\n"))
			commit := commitDocuments927(t, r, root)
			check := func(d *formalize.Documents) {
				t.Helper()
				if d == nil || d.Commit != commit || len(d.Available)+len(d.Supplied)+len(d.Omissions) != 0 {
					t.Fatalf("empty capture lost its provenance: %+v", d)
				}
			}
			none := func(what string, d *formalize.Documents) {
				t.Helper()
				if d != nil {
					t.Fatalf("an empty capture changed the %s: %+v", what, d)
				}
			}
			form := formalize.Formalizer{Toolchain: tc, Timeout: time.Minute, Backend: comparison648Agent{run: func(_ context.Context, job synth.Job) (synth.Usage, error) {
				index := stagedDocumentIndex927(t, job, commit)
				var d formalize.Documents
				if err := json.Unmarshal([]byte(index), &d); err != nil {
					t.Fatal(err)
				}
				check(&d)
				reader603Workspace(t, job.Workspace)
				return synth.Usage{}, nil
			}}}
			r.f.Formalizer = reader603Formalizer{run: func(ctx context.Context, req formalize.Request, out string) (*formalize.Result, error) {
				res, err := form.Formalize(ctx, req, out)
				if err != nil || res == nil || res.Proposal == nil {
					t.Fatalf("draft failed: %+v, %v", res, err)
				}
				check(res.Documents)
				none("formalizer's proposal", res.Proposal.Documents)
				return res, err
			}}
			r.gh.open(927, "gitdek", "Start a project", "/invariant solve")
			r.poll()
			post := r.expect(927, KindProposal, LabelProposal)
			none("published proposal", post.Marker.Proposal.Documents)
			if strings.Contains(post.Comment.Body, "Documents not read") || strings.Contains(post.Comment.Body, commit) {
				t.Fatal("empty capture invented an omission or changed the published proposal")
			}
			var saved formalize.Result
			if err := json.Unmarshal(savedDocuments927(t, r, 927), &saved); err != nil {
				t.Fatal(err)
			}
			check(saved.Documents)
			none("saved proposal", saved.Proposal.Documents)
		})
	}
}

// Prose, identifiers and commands in backticks are not repository paths, or
// every proposal would lead with a long list of documents nobody named.
func TestDraftReferencesIgnoreProse927(t *testing.T) {
	files := map[string]bool{"LICENSE": true, "go.mod": true, "SPEC.md": true}
	directories := map[string]bool{"core": true, "core/session": true, "internal/spool": true, "docs": true}
	committed := func(name string) (bool, bool) { return files[name] || directories[name], directories[name] }
	text := "The session core decides; read/write and and/or stay prose, as do e.g. and i.e.\n" +
		"`verify.Run`, `filepath.Clean`, `go test ./...`, `--logLevel DEBUG`, `INVARIANT_TRACES=/out/traces.json`, " +
		"`ghcr.io/viperproject/gobra@sha256:abc`, v0.1.0, 1.27.3, 18:25:05.773, **Never start.**, `Choices`, " +
		"`/work`, /report/stats.json, @types/node, docs, core, `x*x*x`, Node.js, github.com/gitdek/onair/core/handover.\n" +
		"Paths: core/session, `internal/spool`, LICENSE, go.mod's pin, SPEC.md's rule, docs/missing.md, `src/new_file.go:12`, **docs/bold.md**."
	got := documentReferences(text, "owner/repo", committed)
	want := []string{"core/session", "internal/spool", "LICENSE", "go.mod", "SPEC.md", "docs/missing.md", "src/new_file.go", "docs/bold.md"}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("references = %q, want %q", got, want)
	}
}

// Detection isn't limited to Markdown: a .txt document, an extensionless one,
// a Go file and LICENSE are found through relative links, same-repository blob
// links, backticks and bare words, and only the unsupplied ones are named.
func TestDraftNonMarkdownReferences927(t *testing.T) {
	r := newRig(t)
	root := documentCheckout927(t, r)
	declareDocuments927(t, root, []string{"rules/lease.txt", "SPEC"})
	lease, spec := []byte("A lease is released before another starts.\n"), []byte("The extensionless specification.\n")
	writeDocument927(t, root, "rules/lease.txt", lease)
	writeDocument927(t, root, "SPEC", spec)
	writeDocument927(t, root, "src/server.go", []byte("package server\n"))
	writeDocument927(t, root, "LICENSE", []byte("The license.\n"))
	commit := commitDocuments927(t, r, root)
	tc, _ := reader603Tools(t)
	r.f.Formalizer = formalize.Formalizer{Toolchain: tc, Timeout: time.Minute, Backend: comparison648Agent{run: func(_ context.Context, job synth.Job) (synth.Usage, error) {
		files := workspaceDocuments927(t, job.Workspace)
		for _, data := range [][]byte{lease, spec} {
			if exactDocument927(files, data) == "" {
				t.Errorf("declared document %q was not staged", data)
			}
		}
		stagedDocumentIndex927(t, job, commit, "rules/lease.txt", "SPEC", "src/server.go", "LICENSE", "docs/notes.txt", "rules/missing.yaml")
		reader603Workspace(t, job.Workspace)
		return synth.Usage{}, nil
	}}}
	r.gh.open(927, "gitdek", "Lease rules from the specification", "Project: examples/new-leases\n"+
		"Read [the lease rules](rules/lease.txt#L2), https://github.com/o/r/blob/main/SPEC#L1 and `rules/lease.txt`.\n"+
		"The server in `src/server.go` and the LICENSE matter, and so do [notes](docs/notes.txt) and https://github.com/o/r/blob/main/rules/missing.yaml#L3.\n"+
		"Not paths: and/or, `verify.Run`, `go test ./...`, e.g. 1.27.3, `--flag`, `/work/out.txt`, examples, @types/node.\n/invariant solve")
	r.poll()
	post := r.expect(927, KindProposal, LabelProposal)
	unread := []string{"src/server.go", "LICENSE", "docs/notes.txt", "rules/missing.yaml"}
	notice := visibleDocumentNotice927(t, post.Comment.Body, unread...)
	for _, name := range unread {
		documentReason927(t, notice, name)
	}
	var listed []string
	for _, line := range strings.Split(notice, "\n") {
		if strings.HasPrefix(line, "- ") {
			listed = append(listed, line)
		}
	}
	if len(listed) != len(unread) {
		t.Errorf("notice lists %d paths, want only %q: %s", len(listed), unread, notice)
	}
	for _, supplied := range []string{"rules/lease.txt", "`SPEC`", "and/or", "verify.Run", "go test", "1.27.3", "--flag", "/work", "@types", "examples"} {
		if strings.Contains(notice, supplied) {
			t.Errorf("notice names %s, which was supplied or isn't a path: %s", supplied, notice)
		}
	}
}
