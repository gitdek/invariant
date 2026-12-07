package formalize

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gitdek/invariant/internal/plumbing"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/regular"
	"github.com/gitdek/invariant/internal/synth"
	"github.com/gitdek/invariant/internal/toolchain"
	"github.com/gitdek/invariant/internal/verify"
)

// Request is everything people have said about an issue: the issue, their
// comments, the forks they've decided, and the draft they asked to revise.
type Request struct {
	Repo            string // owner/name
	Language        string // the language the code will be written in
	Issue           int
	Title           string
	Body            string
	Author          string
	Thread          []Message  // people's comments, oldest first
	Answers         []Answer   // the forks people decided
	RevisionChoices []Revision // caller-authorized revisions to those answers
	Previous        *Proposal  // the draft people asked to revise, if any
	Current         *Current   // the project an amendment changes, if any (D-0045)
	Existing        *Existing  // the existing code the issue asks the factory to check, if any (D-0054)
	Documents       *Documents // committed source material and caller-owned availability (#927)
	// Plumbing is the base branch, exported, for a plumbing issue: the
	// agent plans a change to it instead of drafting statements (D-0105).
	Plumbing string
	// PRD is the base branch, exported, for an issue a writer asked to plan
	// as a PRD: the agent drafts a plan of issues instead of statements
	// (#112).
	PRD string
	// ParentPlan is the caller-authenticated parent plan's issue number.
	// A step drafts one complete change; zero is an ordinary issue.
	ParentPlan int
}

// Existing is code an issue names for the factory to check as it is: its
// paths in the package, and a directory holding them as they are on the
// base branch.
type Existing struct {
	Paths []string
	Root  string
}

// Current is an existing project as it stands: what an amendment starts
// from.
type Current struct {
	Commit     string `json:"commit,omitempty"`
	Dir        string
	Manifest   project.Manifest
	Lock       project.Lock
	ModuleText string
	View       string            `json:"view,omitempty"`
	Includes   map[string]string `json:"includes,omitempty"`
	Reader     *Reader           `json:"reader,omitempty"`
}

// ModuleName is the TLA+ module's name, from its file name.
func (c *Current) ModuleName() string {
	return strings.TrimSuffix(filepath.Base(c.Manifest.Module), ".tla")
}

// Previous says where the lock an amendment replaces was ratified.
func (c *Current) Previous() string {
	if r := c.Lock.Ratified; r != nil {
		return fmt.Sprintf("#%d", r.Issue)
	}
	return c.Lock.Decision
}

// Message is one comment a person made.
type Message struct {
	By   string `json:"by"`
	Body string `json:"body"`
}

// Answer is a fork a person decided.
type Answer struct {
	Fork     string `json:"fork"`
	Question string `json:"question"`
	Option   string `json:"option"`
	Says     string `json:"says"`
	By       string `json:"by"`
	Comment  string `json:"comment"` // the URL of the comment that decided it
}

// Markdown renders the request. The agent reads it, and the project keeps it
// as .invariant/request.md.
func (r Request) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\nIssue #%d in %s, opened by @%s.\n\n%s\n", r.Title, r.Issue, r.Repo, r.Author, strings.TrimSpace(r.Body))
	if len(r.Answers) > 0 {
		b.WriteString("\n## Decided\n\n")
		for _, a := range r.Answers {
			fmt.Fprintf(&b, "- **%s. %s** %s. %s (decided by @%s: %s)\n", a.Fork, a.Question, a.Option, a.Says, a.By, a.Comment)
		}
	}
	if e := r.Existing; e != nil {
		b.WriteString("\n## The code to check\n\nThe factory checks this code as it is, and never changes it:\n\n")
		for _, p := range e.Paths {
			fmt.Fprintf(&b, "- `%s`\n", p)
		}
	}
	if len(r.Thread) > 0 {
		b.WriteString("\n## Discussion\n")
		for _, m := range r.Thread {
			fmt.Fprintf(&b, "\n**@%s:**\n\n%s\n", m.By, strings.TrimSpace(m.Body))
		}
	}
	return b.String()
}

// Formalizer drafts statements for issues with a coding agent.
type Formalizer struct {
	Backend   synth.Backend
	Binary    string // this invariant binary, which serves the check tool
	CheckRuns int    // the most checks the agent gets
	Timeout   time.Duration
	Toolchain toolchain.Toolchain
	Sandbox   plumbing.Sandbox // where a plumbing plan's acceptance tests run
}

// Result is how a formalization went.
type Result struct {
	Documents       *Documents       `json:"documents,omitempty"`
	CheckContext    *CheckContext    `json:"check_context,omitempty"`
	Proposal        *Proposal        `json:"proposal,omitempty"` // forks to ask, a reason the issue is unsupported, or a draft to ratify
	Report          *verify.Report   `json:"report,omitempty"`   // the factory's own check of a draft to ratify
	Problem         string           `json:"problem,omitempty"`  // why there's nothing to ask or ratify, when there isn't
	Changes         *Changes         `json:"changes,omitempty"`  // what an amendment changes
	Usage           synth.Usage      `json:"usage"`
	CheckRuns       []synth.GateRun  `json:"check_runs,omitempty"`
	BaselineSources *BaselineSources `json:"baseline_sources,omitempty"`
}

// Formalize runs the agent on a request. Its transcript and draft land in
// out. Whatever the agent says, the factory checks the draft itself.
func (f Formalizer) Formalize(ctx context.Context, req Request, out string) (*Result, error) {
	if req.PRD != "" {
		return f.PlanIssues(ctx, req, req.PRD, out)
	}
	if req.Plumbing != "" {
		return f.Plan(ctx, req, req.Plumbing, out)
	}
	req.Current = req.CapturedCurrent()
	if err := os.MkdirAll(out, 0o755); err != nil {
		return nil, err
	}
	ws, err := os.MkdirTemp("", "invariant-formalize-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(ws)
	authority := req.CheckContext()
	contextJSON, release, err := stageCheckContext(ws, authority)
	if err != nil {
		return nil, err
	}
	defer release()
	reference, closeContext, err := serveCheckContext(ctx, contextJSON)
	if err != nil {
		return nil, err
	}
	defer closeContext()
	if err := writeFile(filepath.Join(ws, "request.md"), req.Markdown()); err != nil {
		return nil, err
	}
	documents := req.Documents.Record()
	cleanupDocuments, err := stageDocuments(ws, req.Documents)
	if err != nil {
		return nil, err
	}
	defer cleanupDocuments()
	var readOnlyPaths []string
	if documents != nil {
		readOnlyPaths = []string{filepath.Join(ws, "context")}
	}
	if c := req.Current; c != nil {
		if err := seedAmendment(ws, c); err != nil {
			return nil, err
		}
	}
	// The existing code is there to read. The factory never takes anything
	// back from existing/.
	if e := req.Existing; e != nil {
		for _, p := range e.Paths {
			if err := copyPath(filepath.Join(e.Root, filepath.FromSlash(p)), filepath.Join(ws, "existing", filepath.FromSlash(p))); err != nil {
				return nil, fmt.Errorf("the existing code %s: %w", p, err)
			}
		}
	}
	if p := req.Previous; p != nil && p.drafted() {
		b, err := json.MarshalIndent(p, "", "  ")
		if err != nil {
			return nil, err
		}
		if err := writeFile(filepath.Join(ws, "previous", "proposal.json"), string(b)+"\n"); err != nil {
			return nil, err
		}
		if p.ModuleText != "" {
			if err := writeFile(filepath.Join(ws, "previous", p.Module+".tla"), p.ModuleText); err != nil {
				return nil, err
			}
		}
		if err := validateIncludes(p.Includes, p.Module); err != nil {
			return nil, err
		}
		if err := writeIncludes(filepath.Join(ws, "previous"), p.Includes); err != nil {
			return nil, err
		}
		if p.View != "" {
			if err := writeFile(filepath.Join(ws, "previous", "view.json"), p.View); err != nil {
				return nil, err
			}
		}
	}
	transcript, err := os.Create(filepath.Join(out, "transcript.jsonl"))
	if err != nil {
		return nil, err
	}
	defer transcript.Close()
	checkLog := filepath.Join(out, "check-runs.jsonl")

	usage, runErr := f.Backend.Run(ctx, synth.Job{
		Workspace:     ws,
		ReadOnlyPaths: readOnlyPaths,
		Prompt:        Prompt(req, f.CheckRuns),
		GateServer: []string{f.Binary, "mcp", "-formalize", "-max-runs", fmt.Sprint(f.CheckRuns), "-log", checkLog, "-parent-plan", fmt.Sprint(req.ParentPlan),
			"-draft-context-endpoint", reference.Endpoint, "-draft-context-token", reference.Token, "-draft-context-sha256", reference.SHA256, ws},
		Tools:      []string{"check"},
		Transcript: transcript,
		Timeout:    f.Timeout,
	})
	usage.Backend = f.Backend.Name()
	// Drafting has ended. Final validation uses the original source authority
	// through CheckWithContext, with no session memo or drafting artifacts.
	release()
	r := &Result{Usage: usage, CheckContext: &authority, Documents: documents}
	r.CheckRuns, _ = readRuns(checkLog)

	var p *Proposal
	var report *verify.Report
	if synth.ProviderUnavailable(runErr) {
		err = unfinished(runErr)
	} else if err = CheckStepDraft(ws, req.ParentPlan); err == nil {
		p, report, err = CheckWithContext(ctx, ws, f.Toolchain, authority)
	}
	// A failed repair is not a new selected baseline. Keep the caller's
	// source even when no candidate could be read, so another revision can
	// repair it without fetching a newer branch or inventing an empty model.
	if (err != nil || report != nil && !report.Passed) && authority.Baseline != nil && !synth.ProviderUnavailable(runErr) {
		if p == nil {
			p = &Proposal{}
		}
		p.Baseline = detachedSnapshot(authority.Baseline)
	}
	if p != nil {
		p.Documents = documents.ProposalRecord()
		// The issue decides a draft's language and the code it checks as
		// it is, never proposal.json, which the check read neither from
		// (#910).
		p.Language, p.Existing = req.Language, nil
		if e := req.Existing; e != nil {
			p.Existing, p.Language = e.Paths, "typescript"
		}
	}
	if c := req.Current; c != nil && p != nil {
		if err == nil && p.Reader != nil && p.Reader.Comparison != nil {
			c.View = p.Reader.Comparison.Baseline.View
		}
		amendErr := p.Amend(c)
		if err == nil {
			err = amendErr
		}
		if err == nil && p.Ratifiable() {
			r.Changes = Diff(c, p)
		}
	}
	if req.Current == nil && p != nil && err == nil && p.Reader != nil && p.Reader.Comparison != nil {
		s := p.Reader.Comparison.Baseline
		r.Changes = Diff(&Current{ModuleText: s.Model, Lock: s.Lock}, p)
	}
	r.Proposal, r.Report = p, report
	switch {
	case synth.ProviderUnavailable(runErr):
		r.Problem = err.Error()
	case err != nil && runErr != nil:
		r.Problem = fmt.Sprintf("the agent's run failed (%v), and it left no usable draft: %v", runErr, err)
	case err != nil:
		r.Problem = err.Error()
	default:
		if report != nil && !report.Passed {
			r.Problem = verify.Feedback(report)
		}
	}
	// Remove previous exports even after a failed repair. Only a complete
	// checked request may appear under previews/.
	if err := os.RemoveAll(filepath.Join(out, "previews")); err != nil {
		return nil, err
	}
	if r.Problem == "" && p != nil && p.HasPreviews() {
		if err := p.WritePreviews(out); err != nil {
			r.Problem = err.Error()
		}
	}
	for _, name := range []string{"reader.json", "comparison.json", "reader.svg", "reader-baseline.json", "reader-candidate.json", "reader-comparison.json"} {
		if err := os.Remove(filepath.Join(out, name)); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}
	for _, name := range []string{"proposal.json"} {
		if b, err := regular.ReadFile(ws, name); err == nil {
			os.WriteFile(filepath.Join(out, name), b, 0o644)
		}
	}
	if p != nil && p.ModuleText != "" {
		if err := writeFile(filepath.Join(out, p.Module+".tla"), p.ModuleText); err != nil {
			return nil, err
		}
		if err := writeIncludes(out, p.Includes); err != nil {
			return nil, err
		}
		if err := writeReader(out, p.View, p.Reader, false); err != nil {
			return nil, err
		}
	}
	b, files, err := r.EvidenceFiles("formalization.json", func(result *Result) ([]byte, error) {
		b, e := json.MarshalIndent(result, "", "  ")
		return append(b, '\n'), e
	})
	if err != nil {
		return nil, err
	}
	for name, data := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(out, name)), 0755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(out, name), data, 0644); err != nil {
			return nil, err
		}
	}
	if err := os.WriteFile(filepath.Join(out, "formalization.json"), b, 0644); err != nil {
		return nil, err
	}
	return r, nil
}

// unfinished is why a draft whose agent's provider stayed unavailable
// proposes nothing (#261): what the agent left is an interrupted attempt,
// however usable it looks, so the factory neither checks nor proposes it.
func unfinished(runErr error) error {
	return fmt.Errorf("the agent's run didn't finish, so nothing it left is proposed: %w", runErr)
}

// copyPath copies a file, or a directory and everything in it.
func copyPath(from, to string) error {
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		target := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}

func readRuns(path string) ([]synth.GateRun, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var runs []synth.GateRun
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		var g synth.GateRun
		if json.Unmarshal(scanner.Bytes(), &g) == nil {
			runs = append(runs, g)
		}
	}
	return runs, scanner.Err()
}

// Amend makes a draft an amendment of the project c: it keeps the project's
// name, module, package and language, and records which lock it replaces.
func (p *Proposal) Amend(c *Current) error {
	p.Target = &Target{Dir: c.Dir, Manifest: c.Manifest, Amends: project.ProposalHash(c.Lock.Bounds, c.Lock.Statements), Previous: c.Previous(), Baseline: detachCurrent(c)}
	p.Name, p.Slug, p.Package, p.Language = c.Manifest.Name, slugOf(c.Dir), seedPackage(c), c.Manifest.Language
	if p.Ratifiable() && p.Module != c.ModuleName() {
		return fmt.Errorf("an amendment keeps its module: %s, not %s", c.ModuleName(), p.Module)
	}
	return nil
}

// slugOf is a project directory's name without its number: log-buffer
// for examples/03-log-buffer.
func slugOf(dir string) string {
	base := filepath.Base(dir)
	if i := strings.Index(base, "-"); i > 0 && strings.Trim(base[:i], "0123456789") == "" {
		return base[i+1:]
	}
	return base
}

// seedSlug is a directory name the name rules take, for the draft an
// amendment starts from: the project's own, when that is kebab case, and
// otherwise the same name in kebab case. An issue's Project: line may name
// a directory the rules for a new project's wouldn't, with capitals or an
// underscore in it. Only the seed carries this name: Amend gives the
// checked draft its directory's own, which a saved amendment is found and
// ratified by (#799). The package is the seed's in both, so a revision
// copied from an amendment's saved proposal passes the rules too.
func seedSlug(c *Current) string {
	slug := slugOf(c.Dir)
	if slugRE.MatchString(slug) {
		return slug
	}
	var name strings.Builder
	for _, r := range strings.ToLower(slug) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			name.WriteRune(r)
		case name.Len() > 0 && !strings.HasSuffix(name.String(), "-"):
			name.WriteByte('-')
		}
	}
	if slug = strings.Trim(name.String(), "-"); slug == "" {
		return "project"
	}
	return slug
}

// seedPackage is a package name the name rules take, for the draft an
// amendment starts from: the last part of where the project's code is,
// when that is one, and otherwise a name made from the project's directory.
// A project that checks code as it is keeps its code at ".", which no
// draft's check takes (#916). An amendment keeps its project's manifest as
// it is (D-0046), so the name changes nothing in what's built: it lets the
// check read the rest of the draft.
func seedPackage(c *Current) string {
	if base := filepath.Base(c.Manifest.Code); packageRE.MatchString(base) {
		return base
	}
	var name strings.Builder
	for _, r := range strings.ToLower(slugOf(c.Dir)) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' && name.Len() > 0 {
			name.WriteRune(r)
		}
	}
	if name.Len() == 0 {
		return "project"
	}
	return name.String()
}

// seedAmendment starts an amendment's workspace from the project as it is:
// its module, and its ratified statements as a draft for the agent to edit.
func seedAmendment(ws string, c *Current) error {
	d := Draft{Name: c.Manifest.Name, Slug: seedSlug(c), Module: c.ModuleName(), Package: seedPackage(c),
		Bounds: c.Lock.Bounds, Language: c.Manifest.Language}
	for _, s := range c.Lock.Statements {
		s.SHA256 = ""
		d.Statements = append(d.Statements, s)
	}
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(ws, "proposal.json"), string(b)+"\n"); err != nil {
		return err
	}
	if err := validateIncludes(c.Includes, d.Module); err != nil {
		return err
	}
	if err := writeIncludes(ws, c.Includes); err != nil {
		return err
	}
	if err := writeReader(ws, c.View, c.Reader, false); err != nil {
		return err
	}
	return writeFile(filepath.Join(ws, d.Module+".tla"), c.ModuleText)
}
