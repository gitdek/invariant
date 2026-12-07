package dashboard

import (
	"bytes"
	"html/template"
	"strings"

	"github.com/gitdek/invariant/internal/factory"
	"github.com/gitdek/invariant/internal/formalize"
)

const savedDraftHTML = `<!doctype html>
<html lang="en"><head>` + evidenceHead + `<title>{{.Result.Proposal.Name}} — saved draft evidence</title></head>
<body><main>{{template "top" .View}}
<div class="hero">{{template "hero" .View}}<p class="lede">Complete saved draft. Unratified, model-only evidence: this record grants no code assurance and offers no commands.</p>{{template "links" .View}}</div>
<section><h2>The saved reference</h2><p>{{.Reference.Repository}} · issue #{{.Reference.Issue}} · {{.Reference.Step}}</p>
<details><summary>Saved result identity</summary><p>Result commit: <code>{{.Reference.Commit}}</code><br>Exact payload: <code>{{.Reference.SHA256}}</code><br>Proposal: <code>{{.Reference.ProposalHash}}</code></p></details>
<p><a href="{{.Locator}}">Permanent saved draft locator</a> · <a href="{{.Download}}" download="result.json">Download the exact complete result.json</a></p></section>
{{if .Comparison}}<p class="lede" data-reader-reason>{{.Comparison.Message}}</p>{{template "reader-details" .Details}}<p><a href="{{.Comparison.Page}}">Proposal chart and comparison evidence</a></p>{{end}}
<div class="chart">{{if .Posters}}<picture><source media="(prefers-reduced-motion: reduce)" srcset="{{.Posters.Still}}"><img class="poster" src="{{.Posters.Animated}}" alt="Checked draft state chart"></picture>{{end}}
{{if .Presentation.SVG}}<p><a href="{{.Presentation.SVG}}">Complete native SVG and report</a></p>{{end}}</div>
{{.BugPanels}}{{if .Result.Proposal.Statements}}<section><h2>Candidate rules</h2>{{template "rules" .View}}</section><section><h2>Checked bounds</h2>{{template "bounds" .View}}</section>{{end}}
{{with .Changes}}<section data-record-tla><h2>What changes, in TLA+</h2><p>Each statement this amendment adds, changes or removes, and each definition they depend on that it adds, changes or removes, as its TLA+ reads before and after.</p>
{{range .}}<h3><code>{{.Name}}</code> · {{.Change}}</h3>{{if .Before}}<p>Before:</p><pre>{{.Before}}</pre>{{end}}{{if .After}}<p>After:</p><pre>{{.After}}</pre>{{end}}
{{end}}</section>{{end}}{{with .Statements}}<section data-record-tla><h2>The statements in TLA+</h2><pre>{{.}}</pre></section>{{end}}
{{range .Questions}}<section><h2>{{.ID}}: {{.Question}}</h2><p>All original alternatives, unratified and model-only. Later answers do not edit these snapshots.</p>
{{range .Options}}<h3>{{.ID}}: {{.Says}}</h3>{{if .Reader}}<p data-reader-reason>{{.Reader.Message}}</p>{{if ne .Reader.Status "chart"}}<details data-reader-details><summary>Complete option inputs, receipt and reader evidence</summary><pre>{{readerRecord .Preview}}</pre></details>{{end}}<p><a href="{{.Reader.Page}}">Read this option's complete evidence</a></p>{{end}}
{{if .Posters}}<picture><source media="(prefers-reduced-motion: reduce)" srcset="{{.Posters.Still}}"><img class="poster" src="{{.Posters.Animated}}" alt="Checked alternative state chart"></picture>{{end}}
{{with .Preview}}{{with .Model}}{{proposalBugPanels .}}{{with statementsTLA .}}<h4>This alternative's statements in TLA+</h4><pre data-record-tla>{{.}}</pre>{{end}}{{end}}{{if .Choices}}<h4>Previously authorized choices at this check</h4><ul class="bounds">{{range $fork, $option := .Choices}}<li class="bound"><b>{{$fork}}</b> <span>= {{$option}}</span></li>{{end}}</ul>{{end}}{{end}}{{end}}</section>{{end}}
{{if not .Comparison}}<details><summary>Complete saved result</summary><p>Original questions, sources and includes, candidate rules and bounds, TLC outcomes, pinned tool and source identities, captured baselines, comparisons and qualifications, and prior-choice context are retained below. Backend: {{.Result.Usage.Backend}}.</p><pre>{{.Record}}</pre></details>{{end}}
<p class="meta">Presentation: <code>{{.Presentation.Fingerprint}}</code><br>Format: {{.Presentation.Format}}</p>
<p class="foot">This is a bounded model explanation. Equal charts do not establish behavioral equivalence. The issue's current answers and ratification remain on its dashboard card.</p>
</main></body></html>` + evidenceParts

var savedDraftTemplate = template.Must(template.New("saved-draft").Funcs(evidenceFuncs).Funcs(template.FuncMap{"statementsTLA": statementsTLA}).Parse(savedDraftHTML))

// A compact comment can leave TLA+ to the saved record (#992): a proposal's
// statements and each alternative's, and some or all of what an amendment
// changes. The page shows all of it as TLA+, not only inside the raw result.

// recordTLA is a statement's or a definition's TLA+ before and after an
// amendment. An added one has no before, and a removed one no after.
type recordTLA struct {
	Name, Change, Before, After string
}

// amendmentTLA is each statement an amendment adds, changes or removes, and
// each definition under them that it adds, changes or removes. A statement
// whose own text stays is still here: a warning can send its reader to
// compare it. A question asked on an amending issue carries the project's
// target and baseline too, as every draft for it does, but it changes
// nothing itself: its page shows each alternative's statements instead.
func amendmentTLA(p *formalize.Proposal) []recordTLA {
	if p == nil || p.Target == nil || p.Target.Baseline == nil || !p.Ratifiable() {
		return nil
	}
	ch := formalize.Diff(p.Target.Baseline, p)
	var out []recordTLA
	for _, c := range ch.Statements {
		switch c.How {
		case formalize.Added:
			out = append(out, recordTLA{c.Name, "added", "", c.NewText})
		case formalize.Changed:
			out = append(out, recordTLA{c.Name, "changed", c.OldText, c.NewText})
		case formalize.Removed:
			out = append(out, recordTLA{c.Name, "removed", c.OldText, ""})
		}
	}
	for _, d := range ch.Definitions {
		change := "changed, a definition statements depend on"
		switch {
		case strings.TrimSpace(d.OldText) == "":
			change = "added, a definition statements depend on"
		case strings.TrimSpace(d.NewText) == "":
			change = "removed, a definition statements depended on"
		}
		out = append(out, recordTLA{d.Name, change, d.OldText, d.NewText})
	}
	return out
}

// statementsTLA is a draft's statements in TLA+, as a complete proposal
// shows them, or nothing for a draft that can't be read.
func statementsTLA(p *formalize.Proposal) string {
	if p == nil || len(p.Statements) == 0 {
		return ""
	}
	pinned, err := p.Pinned()
	if err != nil {
		return ""
	}
	return pinned
}

type savedDraftView struct {
	Reference    factory.DraftReference
	Locator      string
	Download     string
	Result       *formalize.Result
	Comparison   *ReaderPresentation
	Presentation ReaderPresentation
	Posters      *PosterLinks
	Questions    []Question
	Record       string
	Details      readerDetails
	View         evidenceView
	BugPanels    template.HTML
	// Changes is what an amendment changes in TLA+, and Statements a new
	// proposal's statements in TLA+.
	Changes    []recordTLA
	Statements string
}

func makeSavedDraft(ref factory.DraftReference, payload []byte, result *formalize.Result, comparison *ReaderPresentation, native readerPage, questions []Question) (readerPage, error) {
	p := ReaderPresentation{Format: savedDraftFormat, Commit: ref.Commit, Status: "questions", Message: "Complete unratified model-only alternatives."}
	if comparison != nil {
		p.Status, p.Message = comparison.Status, comparison.Message
	}
	view := proposalView(comparisonEvidence{Repo: ref.Repository, Issue: ref.Issue, Proposal: result.Proposal})
	view.Kind, view.Chips = "saved draft", []evidenceChip{{Text: "Unratified", Tone: "people"}, {Text: "Model only"}}
	view.Groups = rulesOf(result.Proposal.Statements, result.Report)
	v := savedDraftView{Reference: ref, Locator: draftLocator(ref), Result: result, Comparison: comparison,
		Questions: questions, Record: string(payload), View: view}
	v.Details.Record = string(payload)
	if v.Changes = amendmentTLA(result.Proposal); result.Proposal.Target == nil {
		v.Statements = statementsTLA(result.Proposal)
	}
	if len(native.svg) > 0 {
		v.BugPanels = proposalBugPanels(result.Proposal)
	}
	if r := result.Proposal.Reader; r != nil && r.Comparison != nil {
		v.Details.Notes = append(comparisonSources(r.Comparison), r.Comparison.Qualifications()...)
	}
	v.Details.Notes = append(v.Details.Notes, "Result commit: "+ref.Commit, "Exact payload: "+ref.SHA256, "Proposal: "+ref.ProposalHash)
	links := func(base string) {
		p.Page = base + ".html"
		v.Download = base + ".json"
		if len(native.svg) > 0 {
			p.SVG = base + ".svg"
		}
		if len(native.poster) > 0 {
			v.Posters = &PosterLinks{Animated: base + ".poster.svg", Still: base + ".still.svg"}
		}
		v.Presentation = p
	}
	// Normalize only the self-referential links for the first render. The
	// identity covers actual current HTML, exact bytes (including whitespace),
	// reference and native image contents, rather than a template version alone.
	links("/reader/presentation")
	var b bytes.Buffer
	if err := savedDraftTemplate.Execute(&b, v); err != nil {
		return readerPage{}, err
	}
	p.Fingerprint = readerHash(readerJSON(struct {
		Reference                         factory.DraftReference
		Payload, HTML, SVG, Poster, Still string
	}{ref, readerHash(payload), readerHash(b.Bytes()), readerHash(native.svg), readerHash(native.poster), readerHash(native.still)}))
	links("/reader/" + strings.TrimPrefix(p.Fingerprint, "sha256:"))
	b.Reset()
	if err := savedDraftTemplate.Execute(&b, v); err != nil {
		return readerPage{}, err
	}
	return boundedBugPage(readerPage{repo: ref.Repository, presentation: p, posters: v.Posters, html: b.Bytes(),
		svg: native.svg, poster: native.poster, still: native.still, download: bytes.Clone(payload)}, proposalHasBugPaths(result.Proposal)), nil
}
