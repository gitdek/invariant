package factory

import (
	"fmt"
	"html"
	"strings"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/github"
	"github.com/gitdek/invariant/internal/plumbing"
	"github.com/gitdek/invariant/internal/receipt"
)

// planComment proposes a plumbing plan for ratification (D-0105): what
// changes, the files the build may write, and the acceptance tests that
// show it works.
func planComment(p *formalize.Proposal, m Marker) string {
	plan := p.Plan
	readiness := "Only final passing checks and approval make the pull request ready; otherwise it stays a draft with unresolved findings for a person."
	regressions := "new regular Go `*_test.go` regression files in the packages it touches, including a planned embedded asset's nearest owning Go package and new packages the plan names"
	if plan.Native() {
		readiness = "Final passing checks and approval are required for readiness; configured trusted builds still stay drafts for a person. Unresolved findings leave a draft for a person."
		regressions += ". In captured Python and TypeScript parts it may also add new regular pytest, Vitest and Jest regression files throughout a touched part, including separate and sibling test areas, where conventional filenames intersect captured suite targets and default or supported literal discovery settings. Unsupported or executable discovery policy grants no implicit allowance. Test configuration stays protected; candidate policy edits cannot grant permission or hide admitted tests"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Here's my plan for **%s**. It's plumbing, so it's tested, not proved. Once you ratify it, the plan and its acceptance tests are pinned by hash: "+
		"the build writes the files it names and may add %s. It has to make every acceptance test pass without changing them.\n\n"+
		"Existing unnamed tests, the ratified plan and acceptance tests, other production files and unrelated packages stay protected. The original checkout stays the baseline, so a repair may correct or remove a regression test the build added. Review findings return to the same builder and workspace for at most two repairs, each checked and reviewed afresh. %s\n\n", plan.Name, regressions, readiness)
	fmt.Fprintf(&b, "**What changes.** %s\n\n", strings.TrimSpace(plan.Summary))
	b.WriteString("**The files the build may write:** " + codeList(plan.Files) + "\n\n")
	b.WriteString("**The acceptance tests,** which fail on the code as it is:\n\n| Test | Shows |\n| :-- | :-- |\n")
	for _, t := range plan.Tests {
		if t.Native() {
			fmt.Fprintf(&b, "| %s — part %s; framework %s; file %s; selector %s | %s |\n", planCode(t.Name), planCode(t.Part), planCode(t.Framework), planCode(t.File), planCode(t.Selector), planCode(t.Says))
		} else {
			fmt.Fprintf(&b, "| `%s` in `%s` | %s |\n", t.Name, t.File, t.Says)
		}
	}
	if plan.Execution != nil {
		fmt.Fprintf(&b, "\nCaptured execution: %s. Base provenance: %s.\n", receipt.EscapeText(plan.Execution.Digest), receipt.EscapeText(plan.Execution.Base))
	}
	if len(plan.Trusted) > 0 {
		fmt.Fprintf(&b, "\nIt changes the trusted base (%s), so once CI's gate and a second agent's review pass, a person merges it.\n", codeList(plan.Trusted))
	} else {
		b.WriteString("\nOnce CI's gate and a second agent's review pass, I merge it.\n")
	}
	if len(m.Answers) > 0 {
		b.WriteString("\n**Decided on this issue:**\n\n")
		for _, a := range m.Answers {
			fmt.Fprintf(&b, "- %s. %s **%s.** %s (@%s)\n", a.Fork, a.Question, a.Option, a.Says, a.By)
		}
	}
	for _, f := range plan.TestFiles() {
		source := plan.Sources[f]
		fence := "```"
		for strings.Contains(source, fence) {
			fence += "`"
		}
		fmt.Fprintf(&b, "\n<details>\n<summary><code>%s</code></summary>\n\n%s%s\n%s", html.EscapeString(f), fence, plan.SourceLanguage(f), source)
		if !strings.HasSuffix(source, "\n") {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "%s\n\n</details>\n", fence)
	}
	closing := fmt.Sprintf("\n\nTo ratify exactly this, comment `/invariant ratify %s`. "+
		"To change anything, say what in a comment, then comment `/invariant revise`.", strings.TrimPrefix(p.Hash, "sha256:")[:hashChars])
	return post("plan for ratification", strings.TrimSuffix(b.String(), "\n"), m, closing)
}

// Code context suppresses GitHub mentions and issue references. Its contents
// still need escaping for Markdown, table boundaries and GFM automatic links.
func planCode(text string) string {
	return "<code>" + receipt.EscapeText(text) + "</code>"
}

// plumbingElsewhereComment explains the committed setup missing from an
// external repository. Neither an agent run nor a branch is needed to answer.
func plumbingElsewhereComment(m Marker) string {
	return post("repository setup needed", "This `Kind: plumbing` issue cannot start yet: the authoritative base has no committed `.invariant/repository.json`. "+
		"Run `invariant init` in a checkout to draft the configuration and CI gate. Complete its unresolved requirements for parts, commands, dependencies, documents, agent rules and trusted base, then have a person review and commit the contract and capable `invariant/gate` workflow to the base branch. "+
		"The gate must run `check-repository`, factory `scope` and project/plan `ratification`. Configuration or a gate only in a worktree or candidate branch cannot enable intake.\n\n"+
		"I haven't run an agent or created a branch. This issue waits for a person; after committing the reviewed setup on the base, comment `/invariant revise`.", m)
}

func planRatifiedComment(by, branch string, n int, p *formalize.Proposal, m Marker) string {
	return post("ratified", fmt.Sprintf("Ratified by @%s. I recorded the plan in `%s` on branch `%s`, with its %d acceptance tests (plan `%s`). Building it now.",
		by, plumbing.LockPath(n), branch, len(p.Plan.Tests), short(p.Hash)), m)
}

func planPRComment(pr github.PullRequest, res *plumbing.BuildResult, trusted []string, m Marker) string {
	merge := "I'll merge it once CI's `invariant/gate` passes on it."
	if len(trusted) > 0 {
		merge = fmt.Sprintf("It changes the trusted base (%s), so once CI's `invariant/gate` passes on it, a person merges it.", codeList(trusted))
		if pr.Draft {
			merge += " It stays a draft; I won't mark it ready or merge it."
		}
	}
	checks := "gofmt, go vet, the tests of every package it touches"
	if m.Proposal != nil && m.Proposal.Plan != nil && m.Proposal.Plan.Native() {
		checks = "the captured repository checks"
	}
	body := fmt.Sprintf("The change is built: %s and all %d acceptance tests pass, and a second agent's review approves it. I opened #%d. %s",
		checks, res.Tests, pr.Number, merge)
	if m.Proposal != nil && m.Proposal.Plan != nil && m.Proposal.Plan.Native() {
		body += configuredBuildChecks(res, m.Proposal.Plan)
	}
	body += replacedSentence(m)
	if res.Fallback != nil {
		body += "\n\n" + fellBack(res.Fallback)
	}
	return post("pull request", body, m)
}

// replacedSentence says which failed draft a retry's build replaced, if it
// did (#271).
func replacedSentence(m Marker) string {
	if m.Replaces == 0 {
		return ""
	}
	return fmt.Sprintf(" It replaces #%d, the failed draft I closed when you retried.", m.Replaces)
}

// rebuildingComment answers a writer's retry of a plan's failed draft, old,
// which the factory closed: it builds the plan again, as a new pull request
// (#271). m is the build's marker, on the retry's own branch.
func rebuildingComment(by string, old int, m Marker) string {
	return post("building again", fmt.Sprintf("@%s retried, so I'm building the ratified plan `%s` again, as a new pull request that replaces #%d. "+
		"I closed #%d without merging it, so its work stays there to read. The new build starts from the plan's ratification, on branch `%s`, "+
		"and its checks and review run afresh.", by, short(m.Hash), old, old, m.Branch), m)
}

// cantRebuild says what a person does when a retry can't build a plan's
// failed draft, pr, again, since the branch holding the plan's ratification
// is gone: close the draft, and draft the plan again (#271).
func cantRebuild(pr int) string {
	return fmt.Sprintf("\n\nA person needs to look at this. Close #%d, then comment `/invariant revise` to draft the plan again, "+
		"and I'll build it once you ratify the new draft.", pr)
}

// cantRebuildFrom says what a person does when a retry's build can't start,
// since what holds the plan's ratification is gone: draft the plan again,
// as the draft it replaced is closed already (D-0220).
func cantRebuildFrom() string {
	return "\n\nA person needs to look at this. Comment `/invariant revise` to draft the plan again, and I'll build it once you ratify the new draft."
}

// rebuildOffer says what a writer's retry of a plan's failed draft, pr,
// does, and what else a person can do (#271, D-0218): a retry closes the draft and
// builds the same ratified plan again, review included, and the factory
// drafts again only once the draft is closed (#218, D-0156). A plan that
// changes the trusted base still has a person merge what it builds, so
// trusted says so (D-0105).
func rebuildOffer(pr int, trusted bool) string {
	s := fmt.Sprintf("Comment `/invariant retry` to have me close #%d and build the plan again, from its ratification, in a new pull request: "+
		"its checks and review run afresh, and #%d's work stays there to read.", pr, pr)
	if trusted {
		s += " The plan changes the trusted base, so a person merges the new pull request once its checks, review and CI's `invariant/gate` pass."
	}
	return s + fmt.Sprintf(" To keep #%d instead, push any fixes it needs, mark it ready and merge it yourself. To change the plan, close #%d, say what to change, "+
		"and comment `/invariant revise`. I'll draft it for you to ratify again before I build it.", pr, pr)
}

// retriedComment answers a writer's retry of a pull request that failed, and
// says what watching it again leads to (#263). It promises a merge only when
// the factory will make one: a pull request that changes the trusted base
// waits for a person, a plan's or a project's (D-0105, D-0109). trusted is
// what its branch changes there now, as the scope check before a merge
// reads it. When the factory will merge it, the answer says how a person
// stops it: closing it or the issue, or turning a ready one into a draft,
// since the factory marks ready only a draft a retry watched as that draft
// (#371). stopped says someone turned it into a draft after the retry, so
// the factory won't mark it ready, which the answer says instead (#389's
// review).
func retriedComment(pr github.PullRequest, trusted []string, stopped bool, m Marker) string {
	body := fmt.Sprintf("Watching #%d again. %s", pr.Number, watchedAgain(pr, len(trusted) > 0, false))
	switch {
	case len(trusted) > 0:
		body += fmt.Sprintf("\n\nIt changes these files in the trusted base: %s.", codeList(trusted))
	case stopped:
		body = fmt.Sprintf("Watching #%d again, but someone turned it into a draft after the retry I'm answering, so I won't mark it ready or merge it. "+
			"Once CI's `invariant/gate` passes on its current head, I'll say so, and a writer's `/invariant retry` after that has me watch the draft and merge it.", pr.Number)
	case pr.Draft:
		body += fmt.Sprintf(" To stop me, close #%d or this issue.", pr.Number)
	default:
		body += fmt.Sprintf(" To stop me, turn #%d into a draft, or close it or this issue.", pr.Number)
	}
	return post("pull request", body, m)
}

func planFailedComment(pr *github.PullRequest, res *plumbing.BuildResult, runErr error, m Marker) string {
	var b strings.Builder
	switch {
	case res == nil:
		fmt.Fprintf(&b, "I couldn't build the plan: %v", runErr)
	case res.AgentError != "":
		fmt.Fprintf(&b, "The build's agent stopped with an error, so the build failed, whatever its checks found. Its last run's error:\n\n%s\n\nWhat the factory's own run found of the work it left:\n\n%s",
			quote(res.AgentError, 20), quote(res.Summary, 60))
	case res.Passed && !res.Approved:
		b.WriteString("The change passes its checks, but the second agent's review asks for changes:\n\n" + quote(clip(res.Review, accountLimit), 120))
	default:
		fmt.Fprintf(&b, "I couldn't build a change that passes every check in %d test runs. What the factory's own run found:\n\n%s", max(len(res.TestRuns), 1), quote(res.Summary, 60))
		if res.Review != "" {
			b.WriteString("\n\nUnresolved review findings:\n\n" + quote(clip(res.Review, accountLimit), 120))
		}
		if account := strings.TrimSpace(res.Usage.Summary); account != "" {
			b.WriteString("\n\nThe agent's own account, which nothing checks:\n\n" + quote(clip(account, accountLimit), 120))
		}
	}
	if res != nil && res.Fallback != nil {
		b.WriteString("\n\n" + fellBack(res.Fallback))
	}
	if pr == nil {
		return post("needs a person", b.String(), m,
			"\n\nA person needs to look at this. Comment `/invariant retry` to build again, or say what to change and comment `/invariant revise`.")
	}
	// A retry closes the draft and builds the plan again, and the factory
	// drafts again only once the draft is closed (#218, #271). The trusted
	// files are detail in the body, which a long post clips, while its
	// closing keeps the commands and what they do whole (D-0167).
	fmt.Fprintf(&b, "\n\nThe build is in draft pull request #%d.%s", pr.Number, replacedSentence(m))
	files, trusted, _ := trustedOf(m)
	if len(files) > 0 {
		fmt.Fprintf(&b, " It changes these files in the trusted base: %s.", codeList(files))
	}
	closing := "\n\nA person needs to look at this. " + rebuildOffer(pr.Number, trusted)
	return post("needs a person", b.String(), m, closing)
}

// trustedComment says a pull request passed CI's gate and changes the
// trusted base, so a person merges it, a plan's or a project's (D-0105,
// D-0109). It doesn't say the review passed: a writer's retry of a draft
// whose review asked for changes gets here too, without another review
// (#263).
func trustedComment(pr github.PullRequest, trusted []string, m Marker) string {
	ready := ""
	if pr.Draft {
		ready = "mark it ready or "
	}
	return post("needs a person", fmt.Sprintf("CI's `invariant/gate` passed on #%d's current head, and it changes the trusted base: %s. Only a person merges that (D-0105), "+
		"so #%d is waiting for you to review and merge it. I won't %smerge it, and I won't review it again.", pr.Number, codeList(trusted), pr.Number, ready), m)
}

// summaryLimit keeps the factory's own run from crowding a plan's pull
// request, whose body shares GitHub's character limit: a run that fails
// across a large package names every test that didn't pass (#408).
const summaryLimit = 6000

// The summary is retained in build.json, unlike Final. Use it for both fresh
// and recovered posts so inapplicable phases and native results survive.
func configuredBuildChecks(res *plumbing.BuildResult, plan *plumbing.Plan) string {
	var b pullRequestParts
	writeConfiguredBuildChecks(&b, res, plan)
	return b.String()
}

func writeConfiguredBuildChecks(b *pullRequestParts, res *plumbing.BuildResult, plan *plumbing.Plan) {
	b.WriteString("\n\nNew regression tests are limited to touched Go packages and captured Python/TypeScript part conventions, intersected with suite targets and supported literal discovery. Existing unnamed tests, acceptance sources and discovery policy stay protected; candidate policy cannot expand the allowance.\n")
	b.WriteString("\n**Configured check results** (including inapplicable phases):\n\n")
	summary := res.Summary
	if summary == "" {
		summary = res.Final.Summary()
	}
	summary = clip(summary, summaryLimit)
	b.detail("Run summary", "<pre>"+receipt.EscapeText(summary)+"</pre>", summary)
	var table strings.Builder
	table.WriteString("\n\n| Test | Part | Framework | File | Selector | Shows |\n| :-- | :-- | :-- | :-- | :-- | :-- |\n")
	for _, test := range plan.Tests {
		fmt.Fprintf(&table, "| %s | %s | %s | %s | %s | %s |\n", planCode(test.Name), planCode(test.Part), planCode(test.Framework), planCode(test.File), planCode(test.Selector), planCode(test.Says))
	}
	b.detail("Configured checks", table.String(), "")
	if plan.Execution != nil {
		fmt.Fprintf(b, "\nCaptured execution: %s. Base provenance: %s.\n", receipt.EscapeText(plan.Execution.Digest), receipt.EscapeText(plan.Execution.Base))
	}
}

// planPullRequestBody is a plan's pull request: the plan, how the build
// went, and the second agent's review. m is the marker of the build's post,
// as for a project's.
func planPullRequestBody(t Thread, m Marker, res *plumbing.BuildResult, trusted []string) string {
	return planPullRequestBodyWithEvidence(t, m, res, trusted, "")
}

func planPullRequestBodyWithEvidence(t Thread, m Marker, res *plumbing.BuildResult, trusted []string, evidence string) string {
	var b pullRequestParts
	fmt.Fprintf(&b, "Closes #%d.\n\n", t.Issue.Number)
	fmt.Fprintf(&b, "◉ Built by Invariant for #%d, to the plan ratified there. It's plumbing: tested, not proved (D-0105).\n\n", t.Issue.Number)
	if m.Replaces != 0 {
		fmt.Fprintf(&b, "It replaces #%d, a failed draft of the same plan, which a writer's retry had the factory close and build again (#271).\n\n", m.Replaces)
	}
	fmt.Fprintf(&b, "- **Plan:** `%s`, `%s`\n", m.Project, short(m.Hash))
	b.WriteString(agentsLine(t, m, res.Review != ""))
	fmt.Fprintf(&b, "- **Build:** %s, %d turns, %d test runs\n", res.Usage.Backend, res.Usage.Turns, len(res.TestRuns))
	if len(res.Changes.Written) > 0 {
		fmt.Fprintf(&b, "- **Written:** %s\n", codeList(res.Changes.Written))
	}
	if len(res.Changes.Outside) > 0 {
		fmt.Fprintf(&b, "- **Thrown away:** the agent also changed %s, outside the plan and its regression-test allowance\n", codeList(res.Changes.Outside))
	}
	if len(trusted) > 0 {
		fmt.Fprintf(&b, "- **Trusted base:** it changes %s, so a person merges it\n", codeList(trusted))
	}
	if res.Fallback != nil {
		b.fallback(res.Fallback)
	}
	if m.Proposal != nil && m.Proposal.Plan != nil && m.Proposal.Plan.Native() {
		writeConfiguredBuildChecks(&b, res, m.Proposal.Plan)
	} else {
		b.WriteString("\n**The factory's own run:** ")
		summary := clip(res.Summary, summaryLimit)
		b.detail("Run summary", summary, summary)
	}
	if res.Review != "" {
		b.WriteString("\n**The review,** by a second agent that can only read. It's an opinion, not evidence:\n\n")
		review := quote(clip(res.Review, accountLimit), 200)
		b.detail("Review", review, review)
		b.WriteString("\n")
	}
	return b.body(evidence)
}

// codeList is paths as code, joined.
func codeList(paths []string) string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = "`" + p + "`"
	}
	return strings.Join(out, ", ")
}
