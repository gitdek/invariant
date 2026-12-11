package factory

import (
	"errors"
	"fmt"
	"html"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/github"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/receipt"
	"github.com/gitdek/invariant/internal/synth"
	"github.com/gitdek/invariant/internal/verify"
)

// Every factory comment starts with this, so people can tell it apart from
// their own, even though it posts from their account.
const header = "◉ **Invariant** · "

// hashChars is how much of a proposal's hash a ratifying comment must quote.
const hashChars = 12

// maxComment keeps a post under GitHub's limit of 65,536 characters, with
// room to spare. A post GitHub refuses would be drafted again, by an agent,
// on every poll.
const maxComment = 60000

// details are a post's collapsed sections, such as the TLA+ a proposal
// changes. The marker and the proposal's hash already pin what they show.
var details = regexp.MustCompile(`(?s)\n*<details>.*?</details>\n*`)

// closing includes its separator from the body and is kept whole when a
// post is shortened. Only the caller supplies instructions; the body may
// quote commands without asking anyone to run them.
func post(title, body string, m Marker, closing ...string) string {
	out := clippedPost(title, body, m, closing...)
	// A stuck draft's proposal only seeds a revision, and its run's saved
	// result keeps it whole. Clipping never shortens the marker, so a marker
	// that can't be read back, or a post still beyond the limit, as a failed
	// preview's snapshots can make either, leaves the proposal out instead.
	// A reference already keeps the complete previous draft outside the post.
	if m.Kind == KindStuck && m.Proposal != nil && m.ProposalRef == nil {
		if _, ok := DecodeMarker(m.encode()); !ok || len(out) > maxComment {
			m.Proposal = nil
			return clippedPost(title, body, m, closing...)
		}
	}
	return out
}

// clippedPost composes a post, clipping its body to GitHub's limit unless
// the post is an indivisible checked artifact.
func clippedPost(title, body string, m Marker, closing ...string) string {
	if m.Kind == KindProposal || m.Kind == KindForks {
		body = documentsNotRead(m.Proposal) + body
	}
	marker, by := m.encode(), byline(m)
	end := strings.Join(closing, "")
	compose := func(body string) string {
		return header + title + "\n\n" + body + by + "\n\n" + marker + "\n"
	}
	out := compose(strings.TrimSpace(body + end))
	// A new modeled proposal is an indivisible checked artifact. The caller
	// refuses publication if the complete comment cannot fit.
	if m.Kind == KindProposal && (m.ProposalRef != nil || m.Proposal != nil && (m.Proposal.Reader != nil || len(m.Proposal.Mistakes) > 0)) {
		return out
	}
	if m.Kind == KindForks && (m.Proposal.HasPreviews() || m.ProposalRef != nil) {
		return out
	}
	if (m.Kind == KindProposal || m.Kind == KindForks) && documentsNotRead(m.Proposal) != "" {
		return out // every omission stays visible, even for a chart-free question
	}
	if len(out) <= maxComment {
		return out
	}
	const short = "\n\n_Some detail is left out, because GitHub limits how long a comment can be._"
	body = details.ReplaceAllString(body, "\n\n")
	if room := maxComment - len(compose("")) - len(end) - len(short); len(body) > room {
		body = strings.ToValidUTF8(body[:max(room, 0)], "")
	}
	if end == "" {
		return compose(strings.TrimSpace(strings.TrimSpace(body) + short))
	}
	return compose(strings.TrimSpace(body) + end + short)
}

// byline names the coding agent behind a post, as its marker records it
// (#179): the one that drafted it, for a draft's post, whether it asks,
// proposes or is stuck, and the one that built it, for a build's, whether
// it passed or failed. A post that reports no agent's run has none.
func byline(m Marker) string {
	if m.Agent == "" {
		return ""
	}
	switch m.Kind {
	case KindForks, KindProposal, KindStuck, KindUnsupported:
		return "\n\n_Drafted by `" + m.Agent + "`._"
	case KindPR, KindFailed:
		return "\n\n_Built by `" + m.Agent + "`._"
	}
	return ""
}

func forksComment(forks []formalize.Fork, m Marker) string {
	if m.Proposal.HasPreviews() {
		return previewForksComment(forks, m)
	}
	var b strings.Builder
	b.WriteString("Before I write down what must be true for this issue, I need you to decide:\n")
	for _, f := range forks {
		fmt.Fprintf(&b, "\n**%s. %s**\n\n", f.ID, f.Question)
		for _, o := range f.Options {
			fmt.Fprintf(&b, "- **%s.** %s\n", o.ID, o.Says)
		}
	}
	example := forks[0].ID + " " + forks[0].Options[0].ID
	closing := fmt.Sprintf("\n\nAnswer each one with a comment like `/invariant choose %s`, one line per question. "+
		"Or say what you want in your own words, then comment `/invariant revise`.", example)
	return post("a decision for you", strings.TrimSuffix(b.String(), "\n"), m, closing)
}

// thenWhat says what the factory does once people ratify: write or change
// code in the project's language, or, for existing code, run it as it is
// against the model (D-0054).
func thenWhat(p *formalize.Proposal, verb string) string {
	if e := p.Manifest().Existing; len(e) > 0 {
		return "I'll write a driver that runs " + list(e) + " as it is, and CI will check every step the code takes against the model. I never change that code"
	}
	return "I'll " + verb + " " + formalize.Languages[p.Manifest().Language]
}

// Unreplayed names the bugs a proposal calls current that the gate would
// have to replay against the code and can't (#857): one that must break a
// property, whose counterexample no finite replay can run (#913). A build of such
// a proposal stops at the gate, so the person ratifying it is told first.
func Unreplayed(p *formalize.Proposal) []string {
	var names []string
	m := p.Manifest()
	kinds := map[string]string{}
	for _, s := range p.Statements {
		kinds[s.Name] = s.Kind
	}
	for _, s := range p.Statements {
		available := verify.CommandReplayAvailable(m) || verify.PythonApplicationReplayAvailable(m)
		if verify.RequiresBugReplay(m.Language, s) && (!available || kinds[s.Expect] == project.Property) {
			names = append(names, s.Name)
		}
	}
	return names
}

func unbuildable(p *formalize.Proposal) string {
	names := Unreplayed(p)
	if len(names) == 0 {
		return ""
	}
	it := "each"
	if len(names) == 1 {
		it = "it"
	}
	note := fmt.Sprintf("**This can't be built yet.** It calls %s current, so the gate has to replay %s against the code, and this route cannot execute the required replay.", list(names), it)
	// A bug that must break a property has a counterexample that never
	// ends, which no replay can run, and the gate says so with its own
	// status. Unsupported bindings are diagnosed when the adapter executes.
	kinds := map[string]string{}
	for _, s := range p.Statements {
		kinds[s.Name] = s.Kind
	}
	var endless []string
	for _, s := range p.Statements {
		if slices.Contains(names, s.Name) && kinds[s.Expect] == project.Property {
			endless = append(endless, s.Name)
		}
	}
	if len(endless) < len(names) {
		note += " A build would stop there, at `replay-unavailable`. This route has no replay adapter."
	}
	if len(endless) > 0 {
		must, stop := "must each break a property", "their replays stop"
		if len(endless) == 1 {
			must, stop = "must break a property", "its replay stops"
		}
		if len(endless) == len(names) {
			stop = "a build would stop there"
		}
		note += fmt.Sprintf(" %s %s, and a counterexample that never ends isn't one a replay can run, so %s at `replay-unsupported-temporal`.", list(endless), must, stop)
	}
	return note
}

func bugClassification(s project.Statement) string {
	if s.Kind != project.Bug {
		return ""
	}
	if s.CodeBehavior == "" {
		return " Code behavior: not classified."
	}
	return " Code behavior: " + tableLiteral(s.CodeBehavior) + "."
}

// mistakeComment is indispensable decision text in ordinary and compact
// comments alike. Every entry stays beside its own disposition, in order.
func mistakeComment(p *formalize.Proposal) string {
	if len(p.Mistakes) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n**Listed mistakes:**\n\nCompare this transcription and each bug's modeled step and moment with the issue before ratifying or choosing. With caller issue text, the drafting and final checks require every marked-list item and refuse wording absent from the issue and each person's comment. A person still reviews faithful modeling and every reason for planting none.\n\n")
	b.WriteString("| Mistake in the issue's words | Bugs or reason for planting none |\n| :-- | :-- |\n")
	for _, m := range p.Mistakes {
		disposition := "No bug planted: " + tableLiteral(m.Reason)
		if len(m.Bugs) > 0 {
			var names []string
			for _, name := range m.Bugs {
				names = append(names, tableLiteral(name))
			}
			disposition = "Bugs: " + strings.Join(names, ", ")
		}
		fmt.Fprintf(&b, "| %s | %s |\n", tableLiteral(m.Says), disposition)
	}
	return b.String()
}

func proposalComment(p *formalize.Proposal, r *verify.Report, m Marker) string {
	return proposalCommentWithEvidence(p, r, m, "")
}

func proposalCommentWithEvidence(p *formalize.Proposal, r *verify.Report, m Marker, evidence string) string {
	return composeProposal(p, r, m, evidence, nil)
}

// composeProposal is proposalCommentWithEvidence, marking each part of its
// body in parts, when it's given, for a compact refusal to measure.
func composeProposal(p *formalize.Proposal, r *verify.Report, m Marker, evidence string, parts *commentParts) string {
	var b strings.Builder
	parts.mark(&b, "the statements")
	fmt.Fprintf(&b, "Here's what I propose must always be true for **%s**. Once you ratify it, these statements are pinned by hash, and I can't change them. "+
		"Then %s.\n\n", p.Name, thenWhat(p, "write the code"))
	b.WriteString("| Statement | Kind | Says |\n| :-- | :-- | :-- |\n")
	for _, s := range p.Statements {
		says := tableLiteral(s.Says)
		if s.Expect != "" {
			says += fmt.Sprintf(" It must break `%s`.", s.Expect)
		}
		says += bugClassification(s)
		fmt.Fprintf(&b, "| `%s` | %s | %s |\n", s.Name, s.Kind, says)
	}
	parts.mark(&b, "the listed mistakes")
	b.WriteString(mistakeComment(p))
	parts.mark(&b, "what TLC checked")
	if r != nil {
		fmt.Fprintf(&b, "\n**Already checked** against a draft model, within %s: %s\n", bounds(p.Bounds), checked(r))
	}
	if note := unbuildable(p); note != "" {
		b.WriteString("\n" + note + "\n")
	}
	parts.mark(&b, "the reader chart and known-bug paths")
	b.WriteString(readerCommentWithEvidence(p, evidence))
	parts.mark(&b, "the changes from the previous draft")
	if p.Reader != nil && p.Reader.Comparison != nil {
		old := p.Reader.Comparison.Baseline
		changes := formalize.Diff(&formalize.Current{ModuleText: old.Model, Lock: old.Lock}, p)
		fmt.Fprintf(&b, "\nChanges from %s:\n\n| Statement | Change |\n| :-- | :-- |\n", tableLiteral(old.Name))
		for _, change := range changes.Statements {
			fmt.Fprintf(&b, "| %s | %s |\n", tableLiteral(change.Name), change.How)
		}
		if len(changes.Bounds) > 0 {
			b.WriteString("\n| Bound | Before | After |\n| :-- | :-- | :-- |\n")
			for _, bound := range changes.Bounds {
				fmt.Fprintf(&b, "| %s | %s | %s |\n", tableLiteral(bound.Name), tableLiteral(bound.From), tableLiteral(bound.To))
			}
		}
	}
	parts.mark(&b, "the decisions on this issue")
	if evidence != "" {
		b.WriteString(compactAnswers(m.Answers))
	} else if len(m.Answers) > 0 {
		b.WriteString("\n**Decided on this issue:**\n\n")
		for _, a := range m.Answers {
			fmt.Fprintf(&b, "- %s. %s **%s.** %s (@%s)\n", a.Fork, a.Question, a.Option, a.Says, a.By)
		}
	}
	parts.mark(&b, "the statements in TLA+")
	if pinned, err := p.Pinned(); evidence == "" && err == nil {
		fmt.Fprintf(&b, "\n<details>\n<summary>The statements in TLA+</summary>\n\n```tla\n%s```\n\n</details>\n", pinned)
	}
	parts.mark(&b, "the link to the saved record")
	b.WriteString(evidence)
	closing := fmt.Sprintf("\n\nTo ratify exactly this, comment `/invariant ratify %s`. "+
		"To change anything, say what in a comment, then comment `/invariant revise`.", strings.TrimPrefix(p.Hash, "sha256:")[:hashChars])
	out := post("proposal for ratification", strings.TrimSuffix(b.String(), "\n"), m, closing)
	parts.end(&b, out, m)
	return out
}

// amendmentComment proposes changes to an existing project: what's
// ratified now, what changes, and a callout for anything removed or any
// invariant changed, since that can loosen what was promised (D-0045).
func amendmentComment(p *formalize.Proposal, r *verify.Report, ch *formalize.Changes, m Marker) string {
	return amendmentCommentWithEvidence(p, r, ch, m, "")
}

func amendmentCommentWithEvidence(p *formalize.Proposal, r *verify.Report, ch *formalize.Changes, m Marker, evidence string) string {
	return composeAmendment(p, r, ch, m, evidence, tlaInComment, nil)
}

// composeAmendment is amendmentCommentWithEvidence, leaving as much of its
// TLA+ to the saved record as step says (#992), and marking each part of
// its body in parts, when it's given, for a compact refusal to measure. A
// complete comment keeps all of its TLA+.
func composeAmendment(p *formalize.Proposal, r *verify.Report, ch *formalize.Changes, m Marker, evidence string, step recordTLA, parts *commentParts) string {
	var b strings.Builder
	t := p.Target
	parts.mark(&b, "the introduction and warnings")
	fmt.Fprintf(&b, "Here's how I propose to change **%s**, in `%s`. It amends the statements ratified in %s (proposal `%s`). "+
		"Once you ratify it, the whole new set is pinned by hash. Then %s.\n\n",
		p.Name, t.Dir, t.Previous, short(t.Amends), thenWhat(p, "change the code"))
	if ch == nil {
		ch = &formalize.Changes{}
	}
	if evidence == "" {
		step = tlaInComment
	}
	names := func(cs []formalize.Change) string {
		var out []string
		for _, c := range cs {
			out = append(out, c.Name)
		}
		return list(out)
	}
	if removed := ch.Of(formalize.Removed); len(removed) > 0 {
		fmt.Fprintf(&b, "**This removes %s.** Nothing will hold the code to it any more.\n\n", names(removed))
	}
	var loosened, properties, assumed []formalize.Change
	for _, c := range ch.Of(formalize.Changed) {
		switch c.Old.Kind {
		case project.Invariant:
			loosened = append(loosened, c)
		case project.Property:
			properties = append(properties, c)
		case project.Fairness:
			assumed = append(assumed, c)
		}
	}
	for _, c := range ch.Of(formalize.Added) {
		if c.New.Kind == project.Fairness {
			assumed = append(assumed, c)
		}
	}
	// A callout sends its reader to the old and new TLA+ further down. A
	// compact comment points at the complete record instead for a statement
	// the section doesn't show all of: one whose pin changed while neither
	// its own text nor a definition under it did, one that depends on a
	// definition the amendment removes once the old TLA+ of what it removes
	// is left to the record, and every one once all of it is (#992).
	removedDefs := removedDefinitions(ch)
	shown := func(c formalize.Change) bool {
		switch {
		case step == tlaAllOut, c.OwnTextSame() && len(c.Through) == 0:
			return false
		case step == tlaRemovedOut:
			return !slices.ContainsFunc(c.Through, func(n string) bool { return removedDefs[n] })
		}
		return true
	}
	where := func(cs []formalize.Change) string {
		for _, c := range cs {
			if evidence != "" && !shown(c) {
				return "in the complete record"
			}
		}
		return "below"
	}
	switch len(loosened) {
	case 0:
	case 1:
		fmt.Fprintf(&b, "**This changes the invariant %s.** A changed invariant can promise less than before, so compare its old and new text %s.\n\n", names(loosened), where(loosened))
	default:
		fmt.Fprintf(&b, "**This changes the invariants %s.** A changed invariant can promise less than before, so compare their old and new text %s.\n\n", names(loosened), where(loosened))
	}
	switch len(properties) {
	case 0:
	case 1:
		fmt.Fprintf(&b, "**This changes the property %s.** A changed property can promise less than before, so compare its old and new text %s.\n\n", names(properties), where(properties))
	default:
		fmt.Fprintf(&b, "**This changes the properties %s.** A changed property can promise less than before, so compare their old and new text %s.\n\n", names(properties), where(properties))
	}
	if len(assumed) > 0 {
		fmt.Fprintf(&b, "**This changes what the properties assume: %s.** Fairness is an assumption, and a property can hold only because it assumes more, so read what each one says below.\n\n", names(assumed))
	}
	// A bug the ratified lock calls current is one the code is said to
	// have today, and where a driver checks the code the gate has to replay
	// it. Calling it anything else ends both (#857).
	var lowered []formalize.Change
	for _, c := range ch.Of(formalize.Changed) {
		if c.Old.Kind == project.Bug && c.Old.CodeBehavior == "current" && c.New.CodeBehavior != "current" {
			lowered = append(lowered, c)
		}
	}
	if len(lowered) > 0 {
		that, one := "those bugs", "those"
		if len(lowered) == 1 {
			that, one = "that bug", "that one"
		}
		if verify.ReplaysBugs(p.Manifest().Language) {
			fmt.Fprintf(&b, "**This stops calling %s current.** The gate has to replay a current bug against the code, and it would no longer replay %s.\n\n", names(lowered), one)
		} else {
			fmt.Fprintf(&b, "**This stops calling %s current.** Nothing would say any more that the code has %s today.\n\n", names(lowered), that)
		}
	}
	if note := unbuildable(p); note != "" {
		b.WriteString(note + "\n\n")
	}
	parts.mark(&b, "the statement changes")
	changed := len(ch.Of(formalize.Added)) + len(ch.Of(formalize.Changed)) + len(ch.Of(formalize.Removed))
	if changed == 0 {
		if p.Reader != nil && p.Reader.Comparison != nil && (p.Reader.Comparison.ModelChanged || p.Reader.Comparison.ViewChanged || p.Reader.Comparison.BoundsChanged) {
			b.WriteString("No statement changes. Every ratified statement stays exactly as it is; the reader comparison qualifies the model, view and checking-scope changes.\n")
		} else {
			b.WriteString("No statement changes. Every ratified statement stays exactly as it is, and only the code changes.\n")
		}
	} else {
		b.WriteString("| Statement | Change | Says |\n| :-- | :-- | :-- |\n")
	}
	for _, c := range ch.Statements {
		switch c.How {
		case formalize.Added:
			fmt.Fprintf(&b, "| `%s` | added %s | %s |\n", c.Name, c.New.Kind, tableLiteral(c.New.Says)+bugClassification(*c.New))
		case formalize.Changed:
			says := tableLiteral(c.New.Says)
			says += bugClassification(*c.New)
			if c.Old.CodeBehavior != c.New.CodeBehavior {
				says += " *(was:" + bugClassification(*c.Old) + ")*"
			}
			if c.Old.Says != c.New.Says {
				says += " *(was: " + tableLiteral(c.Old.Says) + ")*"
			}
			how := "changed " + c.New.Kind
			if c.OwnTextSame() && len(c.Through) > 0 {
				how += ", only through " + list(c.Through)
			}
			fmt.Fprintf(&b, "| `%s` | %s | %s |\n", c.Name, how, says)
		case formalize.Removed:
			fmt.Fprintf(&b, "| `%s` | **removed** %s | %s |\n", c.Name, c.Old.Kind, tableLiteral(c.Old.Says)+bugClassification(*c.Old))
		}
	}
	parts.mark(&b, "the unchanged statements and bound changes")
	if same := ch.Of(formalize.Unchanged); len(same) > 0 {
		fmt.Fprintf(&b, "\nUnchanged: %s.\n", names(same))
	}
	for _, bc := range ch.Bounds {
		switch {
		case bc.From == "":
			fmt.Fprintf(&b, "\nNew bound: `%s = %s`.", bc.Name, bc.To)
		case bc.To == "":
			fmt.Fprintf(&b, "\nBound removed: `%s = %s`.", bc.Name, bc.From)
		default:
			fmt.Fprintf(&b, "\nBound changed: `%s`, from `%s` to `%s`.", bc.Name, bc.From, bc.To)
		}
	}
	if len(ch.Bounds) > 0 {
		b.WriteString("\n")
	}
	parts.mark(&b, "what TLC checked")
	if r != nil {
		fmt.Fprintf(&b, "\n**Already checked** against the amended model, within %s: %s\n", bounds(p.Bounds), checked(r))
	}
	parts.mark(&b, "the complete candidate statements")
	if evidence != "" {
		b.WriteString("\n**Complete candidate statements:**\n\n" + compactStatements(p))
	}
	parts.mark(&b, "the listed mistakes")
	b.WriteString(mistakeComment(p))
	parts.mark(&b, "the reader comparison and known-bug paths")
	b.WriteString(readerCommentWithEvidence(p, evidence))
	parts.mark(&b, "the decisions on this issue")
	if evidence != "" {
		b.WriteString(compactAnswers(m.Answers))
	} else if len(m.Answers) > 0 {
		b.WriteString("\n**Decided on this issue:**\n\n")
		for _, a := range m.Answers {
			fmt.Fprintf(&b, "- %s. %s **%s.** %s (@%s)\n", a.Fork, a.Question, a.Option, a.Says, a.By)
		}
	}
	// What changes is what a person approves. A compact comment keeps as
	// much of its TLA+ as fits and says beside the link what it leaves to
	// the saved record (#992).
	parts.mark(&b, "what changes, in TLA+")
	b.WriteString(amendmentTLA(ch, step))
	parts.mark(&b, "the link to the saved record")
	b.WriteString(evidence)
	closing := fmt.Sprintf("\n\nTo ratify exactly this, comment `/invariant ratify %s`. "+
		"To change anything, say what in a comment, then comment `/invariant revise`.", strings.TrimPrefix(p.Hash, "sha256:")[:hashChars])
	out := post("amendment for ratification", strings.TrimSuffix(b.String(), "\n"), m, closing)
	parts.end(&b, out, m)
	return out
}

// amendmentTLA is what an amendment changes, in TLA+, less what step leaves
// to the saved record: first the old TLA+ of the statements and definitions
// it removes, then all of it.
func amendmentTLA(ch *formalize.Changes, step recordTLA) string {
	if step == tlaAllOut {
		return ""
	}
	removedDefs := removedDefinitions(ch)
	var tla strings.Builder
	for _, c := range ch.Statements {
		switch c.How {
		case formalize.Added:
			fmt.Fprintf(&tla, "**`%s`**, added:\n\n```tla\n%s\n```\n\n", c.Name, c.NewText)
		case formalize.Changed:
			if c.OwnTextSame() {
				continue // shown through the definitions it depends on, below
			}
			fmt.Fprintf(&tla, "**`%s`**, before:\n\n```tla\n%s\n```\n\nafter:\n\n```tla\n%s\n```\n\n", c.Name, c.OldText, c.NewText)
		case formalize.Removed:
			if step == tlaRemovedOut {
				continue
			}
			fmt.Fprintf(&tla, "**`%s`**, removed:\n\n```tla\n%s\n```\n\n", c.Name, c.OldText)
		}
	}
	for _, d := range ch.Definitions {
		if step == tlaRemovedOut && removedDefs[d.Name] {
			continue
		}
		fmt.Fprintf(&tla, "**`%s`**, which statements above depend on, before:\n\n```tla\n%s\n```\n\nafter:\n\n```tla\n%s\n```\n\n", d.Name, d.OldText, d.NewText)
	}
	if tla.Len() == 0 {
		return ""
	}
	return fmt.Sprintf("\n<details>\n<summary>What changes, in TLA+</summary>\n\n%s</details>\n", tla.String())
}

// removedDefinitions names the definitions an amendment removes: those under
// its statements that its new model no longer holds.
func removedDefinitions(ch *formalize.Changes) map[string]bool {
	out := map[string]bool{}
	for _, d := range ch.Definitions {
		if strings.TrimSpace(d.NewText) == "" {
			out[d.Name] = true
		}
	}
	return out
}

// list writes names in code and joins them: `a`, `a` and `b`, or
// `a`, `b` and `c`.
func list(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = "`" + n + "`"
	}
	if len(quoted) < 2 {
		return strings.Join(quoted, "")
	}
	return strings.Join(quoted[:len(quoted)-1], ", ") + " and " + quoted[len(quoted)-1]
}

// checked says in a sentence what the model check of a draft found.
func checked(r *verify.Report) string {
	var parts []string
	parts = append(parts, fmt.Sprintf("TLC explored %s states and found no violation and no deadlock", thousands(r.Design.DistinctStates)))
	switch n := len(r.Witnesses); n {
	case 0:
	case 1:
		parts = append(parts, "the witness was reached")
	default:
		parts = append(parts, fmt.Sprintf("all %d witnesses were reached", n))
	}
	// Properties hold under the fairness, and each fair action is a step the
	// model takes (D-0071).
	switch n, fair := len(r.Properties), len(r.Fairness); {
	case n == 1 && fair > 0:
		parts = append(parts, "the property held under the fairness")
	case n > 1 && fair > 0:
		parts = append(parts, fmt.Sprintf("all %d properties held under the fairness", n))
	case n == 1:
		parts = append(parts, "the property held")
	case n > 1:
		parts = append(parts, fmt.Sprintf("all %d properties held", n))
	}
	var bugs []string
	for _, g := range r.Bugs {
		bugs = append(bugs, "`"+g.Name+"`")
	}
	switch len(bugs) {
	case 0:
	case 1:
		parts = append(parts, "the known bug "+bugs[0]+" was caught")
	default:
		parts = append(parts, "the known bugs "+strings.Join(bugs, ", ")+" were caught")
	}
	if len(parts) == 1 {
		return parts[0] + "."
	}
	return strings.Join(parts[:len(parts)-1], ", ") + ", and " + parts[len(parts)-1] + "."
}

func stuckComment(problem string, m Marker, closing ...string) string {
	return post("I couldn't draft this", "I couldn't draft statements for this issue that check out. What went wrong:\n\n"+
		quote(problem, strings.Count(problem, "\n")+1), m, strings.Join(closing, ""), "\n\nSay what you'd like in a comment, then comment `/invariant revise` to try again.")
}

// movedComment says a draft was refused because base, the base branch,
// moved after the plan it keeps captured the repository's authority, and
// quotes what changed (#989). A revision keeps that authority, so the post
// doesn't suggest one. It names the command that drafts afresh on the base
// as it is now: a writer's /invariant solve, on an ordinary plumbing issue
// and on a step of a ratified plan of issues alike. Solve drafts with no
// earlier proposal, so nativeAuthority keeps nothing, and a step still
// drafts one change (#560). /invariant plan drafts a step afresh too, but on
// any other issue it asks for a plan of issues, and the issue stays a PRD
// (#112). A PRD's own issue drafts no plumbing plan, so it never gets here.
// /act hands an issue with a Kind: line over with solve as well (D-0468).
// D-0548 records the choice.
func movedComment(problem, base string, m Marker) string {
	return post("I couldn't draft this", fmt.Sprintf("`%s` changed after this issue's plan captured it, so I couldn't draft the plan again. What changed:\n\n", base)+
		quote(problem, strings.Count(problem, "\n")+1), m,
		fmt.Sprintf("\n\nA revision keeps the authority the plan captured, so it would be refused the same way. "+
			"To draft this issue afresh on `%s` as it is now, say what you'd like in a comment, then comment `/invariant solve`. "+
			"A fresh draft reads the issue and its comments, but not the earlier plan or its answers.", base))
}

// providerStuckComment says a draft stopped because its agent's provider
// stayed unavailable while it tried again (#261), quoting the last error.
// what is what the draft was: statements, a plan or a plan of issues. The
// draft proposed nothing its agent left, and drafting again is all it needs.
func providerStuckComment(problem, what string, m Marker) string {
	return post("I couldn't draft this", fmt.Sprintf("I couldn't draft the %s for this issue: the provider its agent runs on stayed unavailable while it tried again, "+
		"so the draft didn't finish, and I proposed nothing it left. The last error:\n\n%s", what, quote(problem, 40)), m,
		"\n\nNothing about the issue needs to change. Once the provider is back, comment `/invariant revise` to draft again.")
}

func unsupportedComment(reason string, m Marker) string {
	return post("not one I can take", reason, m, "\n\nIf I've misread the issue, say how in a comment, then comment `/invariant revise`.")
}

func noteComment(text string, m Marker, closing ...string) string {
	return post("note", text, m, closing...)
}

func ratifiedComment(by, dir, branch, hash string, statements int, m Marker) string {
	return post("ratified", fmt.Sprintf("Ratified by @%s. I pinned %d statements in `%s` on branch `%s` (proposal `%s`). Writing the code now.",
		by, statements, dir, branch, short(hash)), m)
}

// prComment says a project's build passed and opened its pull request. One
// that changes the trusted base, as one of the factory's own proved cores
// does, a person merges (D-0109).
func prComment(pr github.PullRequest, res *synth.Result, trusted []string, m Marker) string {
	merge := "and I'll merge it once CI's `invariant/gate` passes on it."
	if len(trusted) > 0 {
		merge = fmt.Sprintf("and it changes the trusted base (%s), so once CI's `invariant/gate` passes on it, a person merges it.", codeList(trusted))
	}
	body := fmt.Sprintf("The code is written, and it passed the gate here: it's **%s**. "+
		"I opened #%d, %s", res.Final.Claim(), pr.Number, merge)
	if res.Fallback != nil {
		body += "\n\n" + fellBack(res.Fallback)
	}
	return post("pull request", body, m)
}

// fellBack says a build ran its agent once more, at a fallback effort,
// because the loop guard stopped its first run (D-0125), and quotes that
// run's error.
func fellBack(fb *synth.Fallback) string {
	return fallbackFact(fb) + " The first run's error:\n\n" + quote(fb.Why, 20)
}

func fallbackFact(fb *synth.Fallback) string {
	return fmt.Sprintf("The loop guard stopped the agent's first run, so the build ran it once more, at `%s` effort (D-0125).", fb.Effort)
}

func buildFailedComment(pr *github.PullRequest, res *synth.Result, runErr error, m Marker, closing ...string) string {
	var b strings.Builder
	switch {
	case res == nil || res.Final == nil:
		fmt.Fprintf(&b, "I couldn't build the code: %v", runErr)
	default:
		fmt.Fprintf(&b, "I couldn't write code that passes the gate in %d runs.", max(len(res.GateRuns), 1))
		if pr != nil {
			fmt.Fprintf(&b, " My last attempt is in draft pull request #%d.", pr.Number)
		}
		b.WriteString(" What failed:\n\n" + quote(verify.Feedback(res.Final), 60))
		// The agent's own account often says why in plain words, such as
		// existing code breaking a ratified choice. The gate checks none of it.
		if account := strings.TrimSpace(res.Usage.Summary); account != "" {
			b.WriteString("\n\nThe agent's own account, which the gate doesn't check:\n\n" + quote(clip(account, accountLimit), 120))
		}
	}
	if res != nil && res.Fallback != nil {
		b.WriteString("\n\n" + fellBack(res.Fallback))
	}
	end := strings.Join(closing, "")
	const footer = "\n\nA person needs to look at this."
	if end == "" {
		b.WriteString(footer)
	} else {
		end += footer
	}
	return post("needs a person", b.String(), m, end)
}

func reviewHeldComment(pr github.PullRequest, res *synth.Result, m Marker) string {
	_, trusted, unsure := trustedOf(m)
	body := fmt.Sprintf("The gate passed, but the driver or explorer review reported a problem or couldn't finish. I've left #%d as a draft for a person.\n\n", pr.Number) +
		quote(clip(reviewText(res.Review), reviewLimit), 400)
	return post("needs a person", body, m,
		fmt.Sprintf("\n\nA person needs to look at this and can merge it. Comment `/invariant retry` to have me watch #%d again without rebuilding. %s Close the pull request before `/invariant revise` drafts new statements for ratification.",
			pr.Number, watchedAgain(pr, trusted, unsure)))
}

// providerFailedComment says a build stopped because its agent's provider,
// or its review's, stayed unavailable while it tried again (#261), quoting
// the last error. The build published nothing, so a retry builds the
// ratified proposal again, review included.
func providerFailedComment(why string, m Marker) string {
	proposal := "statements"
	if isPlan(m.Project) {
		proposal = "plan"
	}
	return post("needs a person", "The build stopped with its provider unavailable: the provider its agent or its review runs on stayed unavailable while it tried again, "+
		"so the build didn't finish. I published nothing it left, and opened no pull request. The last error:\n\n"+quote(why, 40), m,
		fmt.Sprintf("\n\nA retry is all it needs. Once the provider is back, comment `/invariant retry` to build again from the same ratified %s, review included.", proposal))
}

// trustedOf is what a failed build's marker shows of whether its pull
// request changes the trusted base, which only a person merges (D-0105):
// the trusted files its plan names, and whether those, a failure recorded
// as one in the trusted base, or a project that lies there, such as one of
// the factory's own proved cores, show that it does (D-0109). Any is
// enough, so an older failure whose post carries no plan still counts
// (#263). A plan's marker with none can't tell, and unsure says so.
func trustedOf(m Marker) (files []string, trusted, unsure bool) {
	if p := m.Proposal; p != nil && p.Plan != nil {
		files = p.Plan.Trusted
	}
	trusted = m.Why() == FailTrusted || len(files) > 0 || trustedProject(m.Project)
	unsure = !trusted && isPlan(m.Project) && (m.Proposal == nil || m.Proposal.Plan == nil)
	return files, trusted, unsure
}

// ChangesTrustedBase says what a failed build's marker shows: that its pull
// request changes the trusted base, which only a person merges, as
// trustedOf has it.
func (m Marker) ChangesTrustedBase() bool {
	_, trusted, _ := trustedOf(m)
	return trusted
}

// watchedAgain says what a writer's retry of pr, a failed build's open pull
// request, leads to (#263). The factory watches it again and builds nothing
// (D-0047, D-0064). Once CI's gate passes on its current head, and it can
// still merge, the factory marks a draft ready and merges it (#145), unless
// it changes the trusted base, which only a person merges (D-0105, D-0109).
// It never runs the review again, so a draft whose review asked for changes
// merges as it is unless someone pushes them. unsure keeps the trusted-base
// exception for a pull request whose post can't tell. It names no files,
// since a post's closing is never clipped (D-0167).
func watchedAgain(pr github.PullRequest, trusted, unsure bool) string {
	var b strings.Builder
	if trusted {
		b.WriteString("It changes the trusted base, so a person merges it once CI's `invariant/gate` passes on its current head.")
		if pr.Draft {
			b.WriteString(" I won't mark it ready or merge it.")
		} else {
			b.WriteString(" I won't merge it.")
		}
	} else {
		b.WriteString("I'll merge it once CI's `invariant/gate` passes on its current head.")
		if pr.Draft {
			b.WriteString(" It's a draft, so I'll mark it ready first, once GitHub says it can merge it.")
		}
		if unsure {
			b.WriteString(" If it changes the trusted base, a person merges it instead.")
		}
	}
	fmt.Fprintf(&b, " I won't review #%d again, so if it needs fixes, including any changes its review asked for, push them first: otherwise it merges as it is.", pr.Number)
	return b.String()
}

// buildAgainInstead says how to build again while a failed build's pull
// request is open, since a retry only watches it: the factory drafts again
// only once it's closed (#218, D-0156), and builds only what a writer
// ratifies again.
func buildAgainInstead(pr int, plan bool) string {
	if plan {
		return fmt.Sprintf("To build the plan again instead, close #%d, say \"draft the same plan again\" or what to change, and comment `/invariant revise`. "+
			"I'll draft it for you to ratify again before I build it.", pr)
	}
	return fmt.Sprintf("To build again instead, close #%d and comment `/invariant revise` again, saying what to change or \"draft the same statements again\". "+
		"I'll draft them for you to ratify again before I build them.", pr)
}

// ciFailedComment says why CI's gate didn't pass. A gate GitHub never
// started didn't fail, so it says that instead, and how to go on. Each says
// what a retry does then, apart from re-running CI's job (#263).
// gateStart is whether CI's gate job ran. GitHub fails a job it never gives
// a runner, as when the account's Actions minutes run out (D-0081).
type gateStart int

const (
	gateRan gateStart = iota
	gateNeverStarted
	gateUnknown // the App can't read the job to tell
)

func ciFailedComment(pr github.PullRequest, run github.CheckRun, started gateStart, m Marker) string {
	_, trusted, unsure := trustedOf(m)
	retry := fmt.Sprintf("comment `/invariant retry` to have me watch #%d again. %s", pr.Number, watchedAgain(pr, trusted, unsure))
	switch started {
	case gateNeverStarted:
		return post("needs a person", fmt.Sprintf("CI couldn't start `invariant/gate` on #%d ([run](%s)). GitHub never gave the job a runner, so the gate didn't run, and I won't merge it.",
			pr.Number, run.URL), m, " Once CI can run, re-run the job, then "+retry)
	case gateUnknown:
		return post("needs a person", fmt.Sprintf("CI's `invariant/gate` failed on #%d ([run](%s)), so I won't merge it. I can't tell whether the job ran, because this App can't read GitHub Actions here:",
			pr.Number, run.URL), m, " give it the Actions read-only permission to let it tell. If CI couldn't start, re-run the job once it can. Otherwise, a person needs to look at this. Once the cause is fixed, "+retry)
	}
	return post("needs a person", fmt.Sprintf("CI's `invariant/gate` %s on #%d ([run](%s)), so I won't merge it. A person needs to look at this.",
		gateWords(run.Conclusion), pr.Number, run.URL), m, " Once the cause is fixed, "+retry)
}

// gateWords says how a check run that didn't pass ended.
func gateWords(conclusion string) string {
	switch conclusion {
	case "failure":
		return "failed"
	case "cancelled":
		return "was cancelled"
	case "timed_out":
		return "timed out"
	case "action_required":
		return "is waiting for someone to approve it"
	case "skipped":
		return "was skipped"
	}
	return "ended " + strings.ReplaceAll(conclusion, "_", " ")
}

func scopeFailedComment(pr github.PullRequest, problems []string, m Marker) string {
	return post("needs a person", fmt.Sprintf("#%d is out of scope, so I won't merge it:\n\n- %s\n\nA person needs to look at this.",
		pr.Number, strings.Join(problems, "\n- ")), m)
}

// mergeRefusedComment says GitHub refused to merge a pull request whose gate
// passed, or to mark it ready for review when it was a draft, quoting what
// GitHub said, and how to go on (#145): a retry watches it again (#263).
// When GitHub kept failing to instead, it says that, for how long, and
// GitHub's last answer (#376).
func mergeRefusedComment(pr github.PullRequest, unready bool, answer error, m Marker) string {
	what := "GitHub refused to merge it"
	if unready {
		what = "it's a draft, and GitHub refused to mark it ready for review, so I haven't merged it"
	}
	var kept keptFailing
	switch {
	case errors.As(answer, &kept) && unready:
		what = fmt.Sprintf("it's a draft, and GitHub kept failing to mark it ready for review: it failed each time I asked, for %s, so I've stopped asking, and I haven't merged it. It last said", kept.span())
	case errors.As(answer, &kept):
		what = fmt.Sprintf("GitHub kept failing to merge it: it failed each time I asked, for %s, so I've stopped asking. It last said", kept.span())
	}
	_, trusted, unsure := trustedOf(m)
	return post("needs a person", fmt.Sprintf("CI's `invariant/gate` passed on #%d, but %s:\n\n%s", pr.Number, what, quote(answer.Error(), 20)), m,
		fmt.Sprintf("\n\nA person needs to look at this. Once the cause is fixed, comment `/invariant retry` to have me watch #%d again. %s", pr.Number, watchedAgain(pr, trusted, unsure)))
}

// unreadyComment says a build that passed found a draft open from its
// branch, which GitHub refused to mark ready for review, or kept failing to,
// quoting GitHub's last answer, and how to go on: a writer's retry watches
// it again, as for a failed draft (#369's review, #376).
func unreadyComment(pr github.PullRequest, answer error, m Marker) string {
	what := "GitHub refused to mark it ready for review"
	var kept keptFailing
	if errors.As(answer, &kept) {
		what = fmt.Sprintf("GitHub kept failing to mark it ready for review: it failed each time I asked, for %s, so I've stopped asking. It last said", kept.span())
	}
	_, trusted, unsure := trustedOf(m)
	return post("needs a person", fmt.Sprintf("The build passed, but #%d, the draft open from its branch that it took as its pull request, is still a draft: %s:\n\n%s", pr.Number, what, quote(answer.Error(), 20)), m,
		fmt.Sprintf("\n\nA person needs to look at this. Comment `/invariant retry` to have me watch #%d again. %s", pr.Number, watchedAgain(pr, trusted, unsure)))
}

// unwatchedComment says CI's gate passed on a draft no writer's retry
// watches as that draft, such as one a person made of the factory's pull
// request, so the factory hasn't marked it ready, and how to go on: a draft
// stops the factory, and a writer's retry watches it (#369's review). One
// someone turned into a draft after the retry the factory's answer watches,
// before or after that answer, the post says a person made, and one whose
// answer is from before answers recorded what they watched, the factory
// can't tell (#371). Nor can it when GitHub didn't show the draft's events,
// and unread, GitHub's answer, says so: its refusal, or its having kept
// failing for longer than the factory asks (#389's review).
func unwatchedComment(pr github.PullRequest, w watchState, unread error, m Marker) string {
	why := "it's a draft, and no retry asked me to watch it"
	switch w {
	case watchReady, watchRedrafted:
		why = "someone turned it into a draft after the retry that has me watch it"
	case watchUnknown:
		why = "it's a draft, and I answered the retry that has me watch it before I recorded whether I watched a draft"
	case watchUnread:
		why = "it's a draft, and I can't tell whether someone turned it into one after the retry that has me watch it"
	}
	body := fmt.Sprintf("CI's `invariant/gate` passed on #%d, but %s, so I haven't marked it ready or merged it. "+
		"If someone made it a draft to stop me, it stays stopped.", pr.Number, why)
	if unread != nil {
		said := "GitHub refused to show me its events"
		var kept keptFailing
		if errors.As(unread, &kept) {
			said = fmt.Sprintf("GitHub kept failing to show me its events: it failed each time I asked, for %s, so I've stopped asking. It last said", kept.span())
		}
		body += fmt.Sprintf("\n\n%s:\n\n%s", said, quote(unread.Error(), 20))
	}
	_, trusted, unsure := trustedOf(m)
	return post("needs a person", body, m,
		fmt.Sprintf("\n\nA person needs to look at this. To have me merge it after all, comment `/invariant retry` to have me watch #%d again. %s", pr.Number, watchedAgain(pr, trusted, unsure)))
}

func mergedComment(pr github.PullRequest, run github.CheckRun, sha string, r *Marker) string {
	body := fmt.Sprintf("CI's `invariant/gate` passed on #%d ([run](%s)), and I merged it as %s.", pr.Number, run.URL, sha)
	if r.Numbers != nil {
		body += "\n\n" + r.Numbers.Sentence()
	}
	return post("merged", body, *r)
}

func closedComment(pr github.PullRequest, m Marker) string {
	return post("closed", fmt.Sprintf("#%d was closed without merging, so I've stopped.", pr.Number), m,
		" Comment `/invariant revise` to start again from a new proposal.")
}

// pullRequestBody is a project's pull request. m is the marker of the
// build's post: its project, the ratified proposal's hash, and the agent
// that built it. trusted is what it changes in the trusted base.
func pullRequestBody(t Thread, m Marker, res *synth.Result, proposal *formalize.Proposal, trusted []string) string {
	return pullRequestBodyWithEvidence(t, m, res, proposal, trusted, "")
}

func pullRequestBodyWithEvidence(t Thread, m Marker, res *synth.Result, proposal *formalize.Proposal, trusted []string, evidence string) string {
	var b pullRequestParts
	fmt.Fprintf(&b, "Closes #%d.\n\n", t.Issue.Number)
	fmt.Fprintf(&b, "◉ Written by Invariant for #%d, against the statements ratified there.\n\n", t.Issue.Number)
	if reviewHeld(res) {
		b.WriteString("This build stays a draft for a person because its review reported a problem or could not finish.\n")
		b.review(res.Review)
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "- **Project:** `%s`\n- **Ratified proposal:** `%s`\n", m.Project, short(m.Hash))
	if len(trusted) > 0 {
		fmt.Fprintf(&b, "- **Trusted base:** it changes %s, so a person merges it\n", codeList(trusted))
	}
	b.WriteString(agentsLine(t, m, res != nil && res.Review != nil && res.Review.Text != ""))
	if res != nil {
		gate := fmt.Sprintf("the gate never passed in %d runs", len(res.GateRuns))
		for _, g := range res.GateRuns {
			if g.Passed {
				gate = fmt.Sprintf("the gate passed on run %d", g.Run)
				break
			}
		}
		// Only the final gate counts. An agent can pass a run and change the
		// code afterwards, as copythis-ad#37's did with a step turned off to
		// diagnose a failure.
		if res.Final != nil && !res.Final.Passed {
			gate = fmt.Sprintf("the final gate failed, after %d runs", len(res.GateRuns))
		}
		fmt.Fprintf(&b, "- **Synthesis:** %s, %d turns, %s\n", res.Usage.Backend, res.Usage.Turns, gate)
		if len(res.Tampered) > 0 {
			fmt.Fprintf(&b, "- **Discarded:** the agent edited protected files (%s), and its edits were thrown away\n", strings.Join(res.Tampered, ", "))
		}
		if res.Fallback != nil {
			b.fallback(res.Fallback)
		}
	}
	if res != nil && res.Final != nil {
		b.detail("Receipt", "\n"+receipt.Markdown(res.Final), "")
	}
	if res != nil && res.Review != nil && !reviewHeld(res) {
		b.review(res.Review)
	}
	return b.body(evidence)
}

// Pull request bodies share one budget, measured after rendering and escaping.
// Facts stay in the builder; only explicitly marked detail can be shortened.
const maxPullRequestBody = 65535

type pullRequestDetail struct {
	name       string
	start, end int
	plain      string
	short      string
}

type pullRequestParts struct {
	strings.Builder
	details []pullRequestDetail
}

func (b *pullRequestParts) detail(name, text, plain string) {
	start := b.Len()
	b.WriteString(text)
	b.details = append(b.details, pullRequestDetail{name: name, start: start, end: b.Len(), plain: plain})
}

func (b *pullRequestParts) fallback(fb *synth.Fallback) {
	b.WriteString("\n" + fallbackFact(fb) + " The first run's error:\n\n")
	text := quote(fb.Why, 20)
	b.detail("Fallback diagnostic", text, text)
	b.WriteString("\n")
}

func (b *pullRequestParts) review(review *synth.Review) {
	b.WriteString(driverReviewHeading(review))
	text := quote(clip(reviewText(review), reviewLimit), 400)
	b.detail("Review", text, text)
	b.WriteString("\n")
}

// A receipt or check table is left whole to the saved evidence instead of
// cutting through its Markdown. Prose can keep a literal excerpt. Largest
// sections give up space first, so a long receipt need not crowd out review.
func (b *pullRequestParts) body(evidence string) string {
	full := b.String()
	if utf8.RuneCountInString(full) <= maxPullRequestBody {
		return full
	}
	footer := "\n\nThe complete report, review and check summary are in this build's saved `result.json`"
	if evidence != "" {
		footer += " at commit " + planCode(evidence)
	}
	footer += "."
	for _, d := range b.details {
		if d.name == "Receipt" {
			footer += " The whole receipt is in the build run's `gate/receipt.md`."
			break
		}
	}
	footer += "\n"
	compose := func() string {
		var out strings.Builder
		at := 0
		for _, d := range b.details {
			out.WriteString(full[at:d.start])
			if d.short == "" {
				out.WriteString(full[d.start:d.end])
			} else {
				out.WriteString(d.short)
			}
			at = d.end
		}
		out.WriteString(full[at:])
		out.WriteString(footer)
		return out.String()
	}
	out := full + footer
	for utf8.RuneCountInString(out) > maxPullRequestBody {
		which, saving := -1, 0
		for i, d := range b.details {
			if d.short != "" {
				continue
			}
			n := utf8.RuneCountInString(full[d.start:d.end]) - utf8.RuneCountInString(pullRequestOmission(d.name))
			if n > saving {
				which, saving = i, n
			}
		}
		if which < 0 {
			return out // Publication refuses facts and notices that cannot fit.
		}
		b.details[which].short = pullRequestOmission(b.details[which].name)
		out = compose()
	}
	for i := range b.details {
		d := &b.details[i]
		if d.short == "" || d.plain == "" {
			continue
		}
		room := maxPullRequestBody - utf8.RuneCountInString(out)
		// Bound the input before escaping, then find a prefix whose rendered
		// characters fit. Never split a rune, entity or HTML wrapper.
		text := []rune(runePrefix(d.plain, room))
		lo, hi := 0, len(text)
		excerpt := func(n int) string {
			return "<pre>" + html.EscapeString(string(text[:n])) + "</pre>\n\n"
		}
		for lo < hi {
			mid := (lo + hi + 1) / 2
			if utf8.RuneCountInString(excerpt(mid)) <= room {
				lo = mid
			} else {
				hi = mid - 1
			}
		}
		if lo > 0 {
			d.short += excerpt(lo)
			out = compose()
		}
	}
	return out
}

func pullRequestOmission(section string) string {
	return "\n\n_" + section + " detail shortened for GitHub's length limit; complete evidence is located below._\n\n"
}

func runePrefix(text string, n int) string {
	for at := range text {
		if n == 0 {
			return text[:at]
		}
		n--
	}
	return text
}

func checkPullRequestBody(body string) error {
	if !utf8.ValidString(body) {
		return errors.New("pull request body is not valid UTF-8")
	}
	if n := utf8.RuneCountInString(body); n > maxPullRequestBody {
		return fmt.Errorf("pull request's indispensable facts and shortening notices need %d characters, beyond GitHub's limit of %d", n, maxPullRequestBody)
	}
	return nil
}

func reviewText(review *synth.Review) string {
	if strings.TrimSpace(review.Text) == "" {
		return "The review didn't return a complete structured result."
	}
	return review.Text
}

func driverReviewBody(review *synth.Review) string {
	return driverReviewHeading(review) + quote(clip(reviewText(review), reviewLimit), 400) + "\n"
}

func driverReviewHeading(review *synth.Review) string {
	of := review.Of
	if of == "" {
		of = "driver"
	}
	return fmt.Sprintf("\n### A second agent's review of the %s\n\n", of) +
		fmt.Sprintf("An agent with fresh context was asked to read the %s and change nothing. This is its opinion, not evidence, and the receipt doesn't count it (D-0082, #933).\n\n", of)
}

// agentsLine names a pull request's coding agents (D-0087, D-0108): the one
// that drafted what was ratified, and the one that built it, whose review,
// when there is one, the builder makes with the same agent. m is the
// marker of the build's post. A post or a record from before they named
// their agents leaves its part out.
func agentsLine(t Thread, m Marker, reviewed bool) string {
	var parts []string
	if drafted := draftedBy(t, m.Hash); drafted != "" {
		parts = append(parts, "drafted by `"+drafted+"`")
	}
	switch {
	case m.Agent == "":
	case reviewed:
		parts = append(parts, "built and reviewed by `"+m.Agent+"`")
	default:
		parts = append(parts, "built by `"+m.Agent+"`")
	}
	if len(parts) == 0 {
		return ""
	}
	return "- **Agents:** " + strings.Join(parts, ", ") + "\n"
}

// draftedBy is the agent that drafted the proposal ratified as hash, as the
// latest post that proposed it names it.
func draftedBy(t Thread, hash string) string {
	for i := len(t.Posts) - 1; i >= 0; i-- {
		if m := t.Posts[i].Marker; m.Kind == KindProposal && m.Proposal != nil && m.Proposal.Hash == hash {
			return m.Agent
		}
	}
	return ""
}

// reviewLimit keeps a review from crowding the pull request's body, which
// GitHub caps.
const reviewLimit = 6000

// clip cuts text to at most n bytes, at a line, and says so.
func clip(text string, n int) string {
	if len(text) <= n {
		return text
	}
	cut := strings.LastIndex(text[:n], "\n")
	if cut < 0 {
		cut = n
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
	}
	return text[:cut] + "\n\n(It goes on; the rest is in the build's log.)"
}

// accountLimit keeps an agent's account from crowding a post.
const accountLimit = 6000

// projectReadme introduces a project the factory built.
func projectReadme(t Thread, dir string, p *formalize.Proposal, answers []formalize.Answer, ratifiedBy, commentURL string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", capitalize(p.Name))
	fmt.Fprintf(&b, "Written by Invariant for [#%d](%s): %s.\n\n", t.Issue.Number, t.Issue.URL, t.Issue.Title)
	fmt.Fprintf(&b, "@%s ratified these statements [on the issue](%s). They're pinned by hash in [`ratified.lock`](.invariant/ratified.lock), "+
		"and their text is in [`%s`](%s).\n\n", ratifiedBy, commentURL, p.Manifest().Module, p.Manifest().Module)
	b.WriteString("| Statement | Kind | Says |\n| :-- | :-- | :-- |\n")
	for _, s := range p.Statements {
		fmt.Fprintf(&b, "| `%s` | %s | %s |\n", s.Name, s.Kind, s.Says)
	}
	if len(answers) > 0 {
		b.WriteString("\nDecided on the issue:\n\n")
		for _, a := range answers {
			fmt.Fprintf(&b, "- %s **%s.** %s (@%s)\n", a.Question, a.Option, a.Says, a.By)
		}
	}
	fmt.Fprintf(&b, "\nChecked within %s. To run the gate yourself:\n\n```bash\ngo run ./cmd/invariant verify %s\n```\n", bounds(p.Bounds), dir)
	return b.String()
}

func quote(text string, lines int) string {
	ls := strings.Split(strings.TrimSpace(text), "\n")
	if len(ls) > lines {
		ls = append(ls[:lines], "…")
	}
	return "> " + strings.Join(ls, "\n> ")
}

func bounds(b map[string]string) string {
	var parts []string
	for name, value := range b {
		parts = append(parts, fmt.Sprintf("`%s = %s`", name, value))
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

func short(hash string) string {
	if len(hash) > len("sha256:")+hashChars {
		return hash[:len("sha256:")+hashChars]
	}
	return hash
}

func thousands(n int64) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
