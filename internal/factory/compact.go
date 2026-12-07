package factory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/gitdek/invariant/internal/formalize"
)

var errCompactSize = errors.New("The indispensable decision text and complete charts still exceed the comment or expanded marker size limit. Nothing actionable was published; the full saved record is retained.")

// errLegacyDraft is a completed record that was saved without its
// publication, as records were before a draft's run kept it. A reference
// holds a saved record to the check context saved with it, which that record
// lacks, so it can't be published by reference: its caller refuses the
// overflow as it does with no dashboard, and a revision drafts a record that
// can.
var errLegacyDraft = errors.New("the completed draft was saved without its publication, so no reference can name it")

func completeComment(body string, m Marker) bool {
	_, ok := DecodeMarker(m.encode())
	return ok && len(body) <= maxComment
}

// An inline question can first exceed a limit when its marker gains answers.
// Its original full-question post names the command that completed the draft;
// subsequent partial-choice posts name answers, not new draft runs.
func questionDraftStep(t Thread, p *formalize.Proposal) string {
	for i := len(t.Posts) - 1; i >= 0; i-- {
		m := t.Posts[i].Marker
		if m.Kind == KindForks && len(m.Forks) == len(p.Forks) && draftEqual(m.Proposal, p) && len(m.ReplyTo) > 0 {
			return draftStepName(Command{Comment: m.ReplyTo[len(m.ReplyTo)-1]})
		}
	}
	return ""
}

// compactDraft is used only after the complete inline comment exceeds a
// publication limit. Read back the completed record through the same resolver
// that will later authorize answers and ratification; never shorten its data.
func (f *Factory) compactDraft(ctx context.Context, issue int, step string, m Marker) (Marker, string, error) {
	var ref DraftReference
	if m.ProposalRef == nil {
		state, commit, err := f.Repo.Run(ctx, issue, step)
		if err != nil {
			return Marker{}, "", err
		}
		if state != RunDone {
			return Marker{}, "", fmt.Errorf("compact publication needs a completed saved draft")
		}
		payload, err := f.Repo.Show(ctx, commit, "result.json")
		if err != nil {
			return Marker{}, "", err
		}
		if fields, err := draftObject(payload); err == nil && (fields["publication"] == nil || string(fields["publication"]) == "null") {
			return Marker{}, "", errLegacyDraft
		}
		ref = DraftReference{Version: 1, Repository: f.Repository, Issue: issue, Step: step,
			Commit: commit, SHA256: draftDigest(payload), ProposalHash: m.Proposal.Hash}
		m.ProposalRef, err = json.Marshal(ref)
		if err != nil {
			return Marker{}, "", err
		}
	} else if err := json.Unmarshal(m.ProposalRef, &ref); err != nil {
		return Marker{}, "", err
	}
	m, result, err := m.ResolveDraft(ctx, f.Repository, issue, f.Repo.Run, f.Repo.Show)
	if err != nil {
		return Marker{}, "", err
	}
	link, err := ref.URL(f.DashboardURL)
	if err != nil {
		return Marker{}, "", err
	}
	// A compact comment never leaves out unsaid what a person ratifies or
	// chooses. A proposal, or a question whose alternatives have statements,
	// leaves their TLA+ to the record, and an amendment that doesn't fit
	// with its TLA+ leaves some of it there too; each says which beside the
	// link. Each known-bug path is a row here, and complete in the record
	// (#992).
	paths := ""
	evidence := func(statements string) string {
		return "\n\n[Complete saved draft and evidence](" + link + ")." + statements + paths +
			" The exact saved record retains full sources, occurrence tables, full comparison evidence, hidden steps and provenance.\n"
	}
	var body string
	parts := &commentParts{}
	left := ""
	switch p := result.Proposal; {
	case m.Kind == KindForks:
		statements := ""
		if slices.ContainsFunc(m.Forks, func(f formalize.Fork) bool {
			return slices.ContainsFunc(f.Options, func(o formalize.Option) bool { return o.Preview != nil })
		}) {
			statements = " Each alternative's statements are in that record in TLA+, not in this comment."
		}
		if forksHaveBugPaths(m.Forks) {
			paths = pathsInRecord
		}
		body = composeForks(m.Forks, m, evidence(statements), parts)
	case p.Target != nil:
		if readerHasBugPaths(p.Reader) {
			paths = pathsInRecord
		}
		// Leave TLA+ to the record only as far as the comment must: first
		// the old TLA+ of what the amendment removes, then the rest. A step
		// that leaves nothing more out is no step.
		changes := formalize.Diff(p.Target.Baseline, p)
		shown := ""
		for i, step := range []recordTLA{tlaInComment, tlaRemovedOut, tlaAllOut} {
			tla := amendmentTLA(changes, step)
			if i > 0 && tla == shown {
				continue
			}
			shown, left = tla, tlaLeft(changes, step)
			statements := ""
			if left != "" {
				statements = " " + capitalize(left) + " is in that record, not in this comment."
			}
			parts = &commentParts{}
			body = composeAmendment(p, result.Report, changes, m, evidence(statements), step, parts)
			if completeComment(body, m) {
				break
			}
		}
	default:
		if readerHasBugPaths(p.Reader) {
			paths = pathsInRecord
		}
		body = composeProposal(p, result.Report, m, evidence(" The statements' TLA+ is in that record, not in this comment."), parts)
	}
	if !completeComment(body, m) {
		return Marker{}, "", compactRefusal(body, m, left, parts)
	}
	return m, body, nil
}

// pathsInRecord is what the line beside the link says of a compact
// comment's known-bug paths, when it has any.
const pathsInRecord = " Each known-bug path is a row here, and complete in that record."

// recordTLA is how much of an amendment's TLA+ a compact comment leaves to
// the saved record (#992).
type recordTLA int

const (
	tlaInComment  recordTLA = iota // none of it
	tlaRemovedOut                  // the old TLA+ of the statements and definitions it removes
	tlaAllOut                      // all of it
)

// tlaLeft names the TLA+ an amendment's compact comment leaves to the
// record at step, for the line beside the link to say.
func tlaLeft(ch *formalize.Changes, step recordTLA) string {
	switch step {
	case tlaRemovedOut:
		var what []string
		if n := len(ch.Of(formalize.Removed)); n > 0 {
			what = append(what, counted(n, "statement"))
		}
		if n := len(removedDefinitions(ch)); n > 0 {
			what = append(what, counted(n, "definition"))
		}
		return "the old TLA+ of the " + strings.Join(what, " and ") + " this removes"
	case tlaAllOut:
		return "what changes, in TLA+,"
	}
	return ""
}

func counted(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// commentPart is a named part of a comment and its size in bytes.
type commentPart struct {
	name  string
	bytes int
}

// commentParts records where each named part of a comment's body starts,
// and the size of what the post adds around it: its title, a notice of
// documents not read, its closing command, its byline and its marker. A
// nil one records nothing.
type commentParts struct {
	names              []string
	starts             []int
	body, documents, n int
}

func (c *commentParts) mark(b *strings.Builder, name string) {
	if c == nil {
		return
	}
	c.names = append(c.names, name)
	c.starts = append(c.starts, b.Len())
}

func (c *commentParts) end(b *strings.Builder, post string, m Marker) {
	if c == nil {
		return
	}
	c.body, c.n = b.Len(), len(post)
	if m.Kind == KindProposal || m.Kind == KindForks {
		c.documents = len(documentsNotRead(m.Proposal))
	}
}

// largest is the parts, largest first, each with its size.
func (c *commentParts) largest() []commentPart {
	if c == nil {
		return nil
	}
	var out []commentPart
	for i, name := range c.names {
		end := c.body
		if i+1 < len(c.starts) {
			end = c.starts[i+1]
		}
		if size := end - c.starts[i]; size > 0 {
			out = append(out, commentPart{name, size})
		}
	}
	if c.documents > 0 {
		out = append(out, commentPart{"the documents not read", c.documents})
	}
	if rest := c.n - c.body - c.documents; rest > 0 {
		out = append(out, commentPart{"the title, closing command, byline and marker", rest})
	}
	slices.SortStableFunc(out, func(a, b commentPart) int { return b.bytes - a.bytes })
	return out
}

// compactSizeError is a refused compact comment, which says what didn't
// fit: the limit it exceeds, its size against that limit, and its largest
// parts (#992). It is errCompactSize, whose words it keeps.
type compactSizeError struct {
	limits string
}

func (e *compactSizeError) Error() string {
	return strings.TrimSuffix(errCompactSize.Error(), compactRetained) + e.limits + compactRetained
}

func (e *compactSizeError) Is(target error) bool { return target == errCompactSize }

// compactRetained is how errCompactSize ends.
const compactRetained = " Nothing actionable was published; the full saved record is retained."

func compactRefusal(body string, m Marker, left string, parts *commentParts) error {
	var b strings.Builder
	if len(body) > maxComment {
		fmt.Fprintf(&b, " The compact comment is %s bytes, over the comment limit of %s bytes by %s", thousands(int64(len(body))), thousands(maxComment), thousands(int64(len(body)-maxComment)))
		if left != "" {
			b.WriteString(", even with " + left + " left to the saved record")
		}
		b.WriteString(".")
	}
	if _, ok := DecodeMarker(m.encode()); !ok {
		expanded, _ := json.Marshal(m)
		fmt.Fprintf(&b, " Its marker expands to %s bytes, against the expanded marker limit of %s bytes, and can't be read back.", thousands(int64(len(expanded))), thousands(maxMarker))
	}
	if largest := parts.largest(); len(largest) > 0 {
		var names []string
		for _, p := range largest[:min(3, len(largest))] {
			names = append(names, fmt.Sprintf("%s, %s bytes", p.name, thousands(int64(p.bytes))))
		}
		b.WriteString(" Its largest parts are " + strings.Join(names, "; ") + ".")
	}
	return &compactSizeError{limits: b.String()}
}

// compactStatements lists a model's statements as a proposal's own table
// does. A name is written in a code span, which shows its text as it is: an
// entity there would be read as the name's own characters.
func compactStatements(p *formalize.Proposal) string {
	var b strings.Builder
	b.WriteString("| Statement | Kind | Says |\n| :-- | :-- | :-- |\n")
	for _, s := range p.Statements {
		says := tableLiteral(s.Says)
		if s.Expect != "" {
			says += fmt.Sprintf(" It must break `%s`.", s.Expect)
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s |\n", s.Name, tableLiteral(s.Kind), says)
	}
	return b.String()
}

func compactAnswers(answers []formalize.Answer) string {
	if len(answers) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n**Decided on this issue:**\n\n")
	for _, a := range answers {
		fmt.Fprintf(&b, "- %s. %s **%s.** %s (@%s)\n", tableLiteral(a.Fork), tableLiteral(a.Question), tableLiteral(a.Option), tableLiteral(a.Says), tableLiteral(a.By))
	}
	return b.String()
}

func compactForksComment(forks []formalize.Fork, m Marker, evidence string) string {
	return composeForks(forks, m, evidence, nil)
}

// composeForks is compactForksComment, marking each question and each
// alternative in parts, when it's given, for a compact refusal to measure.
func composeForks(forks []formalize.Fork, m Marker, evidence string, parts *commentParts) string {
	var b strings.Builder
	parts.mark(&b, "the introduction")
	if m.Proposal.HasPreviews() {
		b.WriteString("These are unratified alternatives with model-only evidence and candidate rules. Decide which behavior you want:\n")
	} else {
		b.WriteString("Before I write down what must be true for this issue, I need you to decide:\n")
	}
	for _, f := range forks {
		parts.mark(&b, "question "+tableLiteral(f.ID))
		fmt.Fprintf(&b, "\n**%s. %s**\n", tableLiteral(f.ID), tableLiteral(f.Question))
		for _, o := range f.Options {
			parts.mark(&b, "question "+tableLiteral(f.ID)+"'s alternative "+tableLiteral(o.ID))
			fmt.Fprintf(&b, "\n**%s.** %s\n", tableLiteral(o.ID), tableLiteral(o.Says))
			if v := o.Preview; v != nil {
				b.WriteString("\n" + compactStatements(v.Model))
				b.WriteString(mistakeComment(v.Model))
				if v.Receipt != nil {
					fmt.Fprintf(&b, "\n**Already checked** against this unratified model-only alternative, within %s: %s\n", bounds(v.Model.Bounds), checked(v.Receipt))
				}
				b.WriteString(readerCommentWithEvidence(v.Model, evidence))
				if v.Model.Reader.Chart == nil {
					for _, fork := range slices.Sorted(maps.Keys(v.Choices)) {
						fmt.Fprintf(&b, "\nPreviously authorized choice: %s = %s.\n", tableLiteral(fork), tableLiteral(v.Choices[fork]))
					}
				}
			}
		}
	}
	parts.mark(&b, "the decisions on this issue")
	b.WriteString(compactAnswers(m.Answers))
	parts.mark(&b, "the link to the saved record")
	b.WriteString(evidence)
	example := forks[0].ID + " " + forks[0].Options[0].ID
	closing := fmt.Sprintf("\n\nAnswer each one with a comment like `/invariant choose %s`, one line per question. "+
		"Or say what you want in your own words, then comment `/invariant revise`.", example)
	out := post("a decision for you", strings.TrimSuffix(b.String(), "\n"), m, closing)
	parts.end(&b, out, m)
	return out
}
