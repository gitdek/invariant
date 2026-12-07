// Package receipt renders a verification report for people: the Markdown a
// pull request or CI run carries.
package receipt

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/gitdek/invariant/internal/conformance"
	"github.com/gitdek/invariant/internal/gobra"
	"github.com/gitdek/invariant/internal/verify"
)

// Markdown renders the report as a receipt.
func Markdown(r *verify.Report) string {
	var b strings.Builder
	explicit := hasComponentEvidence(r)
	preview := r.Reader != nil && !r.Reader.Preview.IsZero()
	render := renderer{explicit: explicit || r.Application != nil || preview}
	writeRow := func(check string, ok bool, result, evidence string) {
		row(&b, check, ok, result, evidence)
	}
	fmt.Fprintf(&b, "## ◉ Invariant receipt · %s\n\n", render.text(r.Project))
	pass := "Pass."
	if r.Sampled() {
		pass = "Pass (sampled)."
	}
	if r.Passed && explicit {
		fmt.Fprintf(&b, "**✅ %s** Gate passed. Assurance: **component evidence**. Fingerprint %s\n\n", pass, render.literal(short(r.Fingerprint)))
	} else if r.Passed && preview {
		fmt.Fprintf(&b, "**✅ Pass.** Unratified alternative; model-only checks passed for candidate rules. No code was checked. Fingerprint %s\n\n", render.literal(short(r.Fingerprint)))
	} else if r.Passed {
		fmt.Fprintf(&b, "**✅ %s** Every check passed. The code is **%s**. Fingerprint %s\n\n", pass, r.Claim(), render.literal(short(r.Fingerprint)))
	} else {
		fmt.Fprintf(&b, "**❌ Fail.** At least one check failed. Fingerprint %s\n\n", render.literal(short(r.Fingerprint)))
	}
	// The gate checks the code whoever wrote it, so the receipt names the
	// agent but the fingerprint leaves it out (#179).
	if r.Agent != "" {
		fmt.Fprintf(&b, "Coding agent: %s. The fingerprint leaves it out.\n\n", render.literal(r.Agent))
	}

	b.WriteString("| Check | Result | Evidence |\n| :-- | :-- | :-- |\n")
	writeRow("Pinned statements", pinsOK(r) && r.RatificationMatches(), pinsResult(r), render.provenance(r))
	writeRow("Design · TLC", r.Design.Passed, render.designResult(r.Design), designEvidence(r.Design))
	if len(r.TLAPS) > 0 {
		// A proof of the model at every size, on a row of its own: it
		// says nothing of the code, and TLC's row stands beside it (#360).
		writeRow("Design · TLAPS", tlapsOK(r), tlapsResult(r), render.tlapsEvidence(r))
	}
	writeRow("Reachability", witnessesOK(r), fmt.Sprintf("%d of %d witnesses reached", count(r.Witnesses, func(w verify.Witness) bool { return w.Reached }), len(r.Witnesses)), render.witnessEvidence(r))
	if len(r.Properties) > 0 {
		writeRow("Liveness · TLC", propertiesOK(r), fmt.Sprintf("%d of %d properties hold", count(r.Properties, func(p verify.Property) bool { return p.Holds }), len(r.Properties)), render.propertyEvidence(r))
	}
	if len(r.Fairness) > 0 {
		writeRow("Fairness", fairnessOK(r), fmt.Sprintf("%d of %d on steps the model takes", count(r.Fairness, func(f verify.Fair) bool { return f.InNext }), len(r.Fairness)), render.fairnessEvidence(r))
	}
	writeRow("Known bugs", bugsOK(r), fmt.Sprintf("%d of %d caught", count(r.Bugs, func(g verify.Bug) bool { return g.Caught }), len(r.Bugs)), render.bugEvidence(r))
	if required := count(r.Bugs, func(g verify.Bug) bool { return g.ReplayStatus().Required }); required > 0 {
		replayed := count(r.Bugs, func(g verify.Bug) bool { return g.ReplayStatus().Replayed })
		if r.ModelOnly {
			fmt.Fprintf(&b, "| Bug replay | ➖ model only; no code replay | %s |\n", render.bugReplayEvidence(r))
		} else {
			writeRow("Bug replay", replayed == required, fmt.Sprintf("%d of %d required replays passed", replayed, required), render.bugReplayEvidence(r))
		}
	}
	if a := r.Agreement; a != nil && !explicit {
		writeRow("Agreement", a.Passed, agreementResult(*a), agreementEvidence(*a))
		// A Go explorer with Successors and no Try says where it went, not
		// what it tried (D-0090).
		if r.Conformance == nil {
			b.WriteString("| Every step tried | ➖ not checked | the explorer reports the states it reaches, not its attempts (D-0082) |\n")
		}
	}
	if l := r.Larger; l != nil && !explicit {
		// It adds to a claim and never fails a pass, so it isn't marked as a
		// failure when it doesn't hold.
		if l.Passed {
			writeRow("One size larger", true, "code reaches the model's states", fmt.Sprintf("%s states, depth %d, within %s", thousands(l.States), l.Depth, render.bounds(l.Bounds)))
		} else if l.Required && l.States == l.WantStates && l.Depth == l.WantDepth && pythonApplicationLargerFailed(r.Application) {
			// Counts that agree aren't what failed. The application's
			// attempts were checked there too, so the row says what the gate
			// said of them, where a receipt without that evidence keeps its
			// counts (#881).
			writeRow("One size larger", false, "code and model disagree one size larger", render.text(firstLine(l.Message)))
		} else if l.Required {
			writeRow("One size larger", false, "code and model differ, so the code carries a bound", fmt.Sprintf("%s states, depth %d, where the model has %s, depth %d, within %s", thousands(l.States), l.Depth, thousands(l.WantStates), l.WantDepth, render.bounds(l.Bounds)))
		} else {
			// The reason can name a file of the checked repository, so it's
			// literal text: a name can't mention, link or open markup (#960).
			fmt.Fprintf(&b, "| One size larger | ➖ not claimed | %s |\n", componentLiteral(firstLine(l.Message)))
		}
	}
	// A component receipt says what the check one size larger did too
	// (#880): its headline can read Pass where that check claimed nothing,
	// and the only trace was a JSON object further down.
	if explicit && r.Application != nil {
		if ok, result, evidence, shown := pythonApplicationLarger(r.Application, r.Larger); shown && ok != nil {
			writeRow("One size larger", *ok, result, evidence)
		} else if shown {
			fmt.Fprintf(&b, "| One size larger | ➖ %s | %s |\n", result, evidence)
		}
	}
	if c := r.Code; c != nil && !explicit {
		writeRow("Code · "+c.Verifier, c.Passed, codeResult(*c), codeEvidence(*c))
	}
	if c := r.Conformance; c != nil && !explicit {
		coverage := r.ConformanceCoverage()
		evidence := conformanceEvidence(*c)
		// Full exhaustive receipts keep their original wording. All other
		// checks expose their share or its absence beside the result.
		if coverage.Qualification() != "tested in every state" {
			evidence += "; " + coverage.Detail()
		}
		writeRow("Code · conformance", c.Passed, conformanceResult(*c, coverage), evidence)
		switch t := c.Tried; {
		case t != nil && t.Passed:
			writeRow("Every step tried", true, "in every state reached, but where only the environment's bounds rule a step out",
				fmt.Sprintf("%s attempts in %s states, refusals included", thousands(int64(t.Attempts)), thousands(int64(t.States))))
		case t != nil:
			writeRow("Every step tried", false, "a step never tried", render.triedEvidence(*t))
		case c.Exhaustive:
			b.WriteString("| Every step tried | ➖ not checked | the driver records its runs, not its attempts (D-0082) |\n")
		}
	}
	if len(r.Existing) > 0 {
		description := "run as it is, by the factory's driver"
		if r.Application != nil {
			description = "run as it is, by the application driver"
		}
		writeRow("Existing code", r.Build.Passed, description, render.existingEvidence(r.Existing))
	}
	switch r.FileSelection {
	case "git":
		b.WriteString("| File selection | git | git ls-files at the staging root; tracked edits and nonignored new files, within the copier's boundaries and exclusions; deleted files omitted |\n")
	case "directory":
		b.WriteString("| File selection | directory | whole directory at the staging root, subject to the copier's boundaries and exclusions |\n")
	}
	if !r.ModelOnly {
		writeRow("Build", r.Build.Passed, render.buildResult(r.Build), "sandboxed, no network")
	}
	if explicit {
		componentEvidence(&b, r)
		componentViews(&b, r)
	}
	if r.Application != nil {
		// A legacy receipt's table has the check one size larger; a component
		// receipt's section says it in words beside each invocation's record.
		var larger *verify.Larger
		if explicit {
			larger = r.Larger
		}
		pythonApplication(&b, r.Application, larger, r)
		pythonApplicationContractChecks(&b, r)
	}

	proved := render.tlapsProved(r)
	if explicit {
		fmt.Fprintf(&b, "\nDesign checked within %s. Within these bounds TLC's search is exhaustive.%s Independent component evidence and input provenance are listed above; supplied results and declarations do not change the recorded gate outcome.\n", render.bounds(r.Bounds), proved)
	} else if r.EverySize() {
		rules := "the design's rules are claimed only within the sizes checked"
		if proved != "" {
			rules = "the design's other rules are claimed only within the sizes checked"
		}
		fmt.Fprintf(&b, "\nChecked within %s, and again one size larger, within %s. Within each, TLC's search is exhaustive. %s proves the code against its contracts at every size, and %s.%s\n", render.bounds(r.Bounds), render.bounds(r.Larger.Bounds), r.Code.Verifier, rules, proved)
	} else if proved != "" {
		fmt.Fprintf(&b, "\nChecked within %s. Within these bounds TLC's search is exhaustive.%s Nothing else is claimed outside them.\n", render.bounds(r.Bounds), proved)
	} else {
		fmt.Fprintf(&b, "\nChecked within %s. Within these bounds TLC's search is exhaustive. Nothing is claimed outside them.\n", render.bounds(r.Bounds))
	}

	if problems := render.failures(r); len(problems) > 0 {
		b.WriteString("\n**What failed**\n\n")
		for _, p := range problems {
			fmt.Fprintf(&b, "- %s\n", p)
		}
	}

	if r.Code != nil {
		b.WriteString(gobra.Progress(r.Code.Members))
	}
	if len(r.TLCAttempts) > 0 {
		b.WriteString("\n<details>\n<summary>TLC resource history</summary>\n\n")
		b.WriteString("Allocations and retry outcomes are operational history, excluded from the evidence fingerprint.\n\n")
		b.WriteString("| Check | Module | Attempt | Container memory | Java heap | Outcome | Diagnostic |\n| :-- | :-- | --: | --: | --: | :-- | :-- |\n")
		for _, a := range r.TLCAttempts {
			outcome := string(a.Outcome)
			if a.Attempt > 1 {
				outcome = "retry: " + outcome
			}
			detail := a.Message
			if a.Range != nil {
				detail += fmt.Sprintf("; range %s [%d,%d)", a.Range.Kind, a.Range.Start, a.Range.Start+a.Range.Count)
			}
			if a.ParentCheck != "" {
				detail += fmt.Sprintf("; parent %s attempt %d", a.ParentCheck, a.ParentAttempt)
			}
			if a.Split {
				detail += "; split into ordinary halves after memory exhaustion"
			}
			diagnostic := componentText(detail)
			fmt.Fprintf(&b, "| %s | %s | %d | %d MiB | %d MiB | %s | %s |\n",
				tlcCheckLiteral(a.Check), render.literal(a.Module), a.Attempt,
				a.MemoryBytes/(1<<20), a.HeapBytes/(1<<20), render.text(outcome), diagnostic)
		}
		b.WriteString("\n</details>\n")
	}
	if preview {
		b.WriteString("\n<details>\n<summary>Candidate rules</summary>\n\n")
	} else {
		b.WriteString("\n<details>\n<summary>Ratified statements</summary>\n\n")
	}
	// A report from before layout pins has none to show, and keeps its
	// table as it was (#814).
	if layouts(r) {
		b.WriteString("| Statement | Kind | Says | Pin | Layout |\n| :-- | :-- | :-- | :-- | :-- |\n")
	} else {
		b.WriteString("| Statement | Kind | Says | Pin |\n| :-- | :-- | :-- | :-- |\n")
	}
	for _, p := range r.Pins {
		fmt.Fprintf(&b, "| %s | %s | %s | %s %s |", render.literal(p.Name), render.text(p.Kind), render.text(p.Says), mark(p.Match), render.literal(short(p.Want)))
		if layouts(r) {
			fmt.Fprintf(&b, " %s |", render.layout(p))
		}
		b.WriteByte('\n')
	}
	b.WriteString("\n</details>\n\n<details>\n<summary>Toolchain</summary>\n\n")
	b.WriteString("| Tool | Pinned at |\n| :-- | :-- |\n")
	t := r.Toolchain
	fmt.Fprintf(&b, "| TLC | %s · tla2tools.jar %s %s |\n", render.value(t.TLC), render.value(t.TLCRelease), render.literal(short("sha256:"+t.TLCJarSHA256)))
	fmt.Fprintf(&b, "| Java | %s |\n", render.literal(shortImage(t.JavaImage)))
	for _, img := range [][2]string{{"Gobra", t.GobraImage}, {"Go sandbox", t.GoImage}, {"Node sandbox", t.NodeImage}, {"Python sandbox", t.PythonImage}} {
		if img[1] != "" {
			fmt.Fprintf(&b, "| %s | %s |\n", img[0], render.literal(shortImage(img[1])))
		}
	}
	if t.NaginiRecipe != "" {
		fmt.Fprintf(&b, "| Nagini sandbox | recipe %s |\n", render.literal(short(t.NaginiRecipe)))
	}
	if t.DepsRecipe != "" {
		fmt.Fprintf(&b, "| Dependencies sandbox | %s, with the package's locked dependencies: recipe %s |\n", render.literal(shortImage(t.DepsBase)), render.literal(short(t.DepsRecipe)))
	}
	if deps := t.PythonDependencies; deps != nil {
		fmt.Fprintf(&b, "| Python application dependencies | %s, %s, recipe %s |\n", render.literal(shortImage(deps.Base)), render.literal(deps.Platform), render.literal(short(deps.Recipe)))
		for _, input := range deps.Inputs {
			fmt.Fprintf(&b, "| Python original input | %s · %s |\n", render.literal(input.Path), render.literal(short(input.SHA256)))
		}
		for _, input := range deps.CanonicalInputs {
			fmt.Fprintf(&b, "| Python canonical input | %s · %s |\n", render.literal(input.Path), render.literal(short(input.SHA256)))
		}
		for _, artifact := range deps.Artifacts {
			fmt.Fprintf(&b, "| Python wheel | %s %s · %s · %s |\n", render.literal(artifact.Name), render.literal(artifact.Version), render.literal(artifact.Filename), render.literal(short(artifact.SHA256)))
		}
	}
	if t.Go != "" {
		fmt.Fprintf(&b, "| Go | %s |\n", render.value(t.Go))
	}
	if p := t.TLAPS; p != nil {
		var backends []string
		for _, name := range []string{"z3", "zenon", "isabelle", "ls4"} {
			if v := p.Backends[name]; v != "" {
				backends = append(backends, name+" "+v)
			}
		}
		fmt.Fprintf(&b, "| TLAPS | tlapm %s (%s), tarball %s, recipe %s · %s |\n", render.value(p.Release), render.literal(p.Version),
			render.literal(short(p.Tarball)), render.literal(short(p.Recipe)), render.text(strings.Join(backends, ", ")))
	}
	sources := "tool output only"
	qualification := ""
	if explicit {
		sources = "recorded checks, supplied data and declared assumptions"
		qualification = ". Assumptions are assumed / unverified; the component API runs no tools"
	}
	fmt.Fprintf(&b, "\n</details>\n\n<sub>Generated %s from %s. Fingerprint %s%s</sub>\n", render.text(r.GeneratedAt), sources, render.literal(r.Fingerprint), qualification)
	b.WriteString(readerMarkdown(r.Reader))
	return b.String()
}

func hasComponentEvidence(r *verify.Report) bool {
	return r.Components != nil && r.Components.Inventory.Mode == "explicit"
}

// Escape original values before assembling markup. Legacy receipts retain
// their existing text and backtick spans.
type renderer struct {
	explicit bool
}

var portableTLCCheck = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// Keep generated check identities searchable verbatim in Markdown as well
// as in JSON. Decoded reports may carry arbitrary text, which still needs
// the full table and markup escaping used for other source-derived values.
func tlcCheckLiteral(s string) string {
	if portableTLCCheck.MatchString(s) {
		return "`" + s + "`"
	}
	return componentLiteral(s)
}

func (render renderer) text(s string) string {
	if render.explicit {
		return componentText(s)
	}
	return s
}

// journalText is text a repository's journal holds, which the receipt keeps
// within its table cell or list item: a | or a line break in it ends neither.
func (render renderer) journalText(s string) string {
	if render.explicit {
		return componentText(s)
	}
	return strings.NewReplacer("|", `\|`, "\r", " ", "\n", " ").Replace(s)
}

func (render renderer) literal(s string) string {
	if render.explicit {
		return componentLiteral(s)
	}
	return "`" + s + "`"
}

// value renders a literal that legacy receipts left as plain text.
func (render renderer) value(s string) string {
	if render.explicit {
		return componentLiteral(s)
	}
	return s
}

// componentEvidence reports every scoped declaration, even when it was only
// a contract input or had no selected check. Package-wide results cannot
// supply a component's proof status, and a decoded status counts only when
// its own result qualifies again, as attribution qualifies it.
func componentEvidence(b *strings.Builder, r *verify.Report) {
	evidence := r.Components
	proofs := make(map[string]verify.ComponentProof, len(evidence.Proofs))
	for _, p := range evidence.Proofs {
		p.Status = componentProofQualification(r, p)
		proofs[p.Target] = p
	}
	contracts := make(map[string][]string)
	for _, check := range evidence.Inventory.Checks {
		if check.Proof != nil {
			contracts[check.Target] = check.Proof.Contracts
		}
	}
	var standing map[string]verify.ComponentContractEvidence
	if len(evidence.Inventory.TrustedContracts) > 0 {
		standing, _ = componentContractStanding(r)
	}
	// An in-place proof Nagini verified that falls short of an effective
	// guarantee isn't counted as proved (#359).
	unqualified := componentUnqualified(r)
	proved, notQualified := 0, 0
	for _, c := range evidence.Inventory.Components {
		switch {
		case proofs[c.ID].Status == "proved" && unqualified[c.ID]:
			notQualified++
		case proofs[c.ID].Status == "proved":
			proved++
		}
	}
	if notQualified > 0 {
		fmt.Fprintf(b, "\nComponent proofs: **%d proved; %d not qualified; %d unchecked**.\n\n", proved, notQualified, len(evidence.Inventory.Components)-proved-notQualified)
	} else {
		fmt.Fprintf(b, "\nComponent proofs: **%d proved; %d unchecked**.\n\n", proved, len(evidence.Inventory.Components)-proved)
	}
	b.WriteString("| Component | Proof | Source | Contract | Evidence |\n| :-- | :-- | :-- | :-- | :-- |\n")
	for _, c := range evidence.Inventory.Components {
		proof := proofs[c.ID]
		status := "unchecked"
		switch {
		case proof.Status == "proved" && unqualified[c.ID]:
			status = "not qualified"
		case proof.Status == "proved":
			status = "proved"
		}
		contract := "none"
		if c.ContractSHA256 != "" {
			contract = componentLiteral(short(c.ContractSHA256))
		}
		var details []string
		if selected, ok := contracts[c.ID]; ok {
			ids := make([]string, len(selected))
			for i, id := range selected {
				ids[i] = componentLiteral(id)
			}
			details = append(details, "selected contracts: "+strings.Join(ids, ", "))
		} else {
			details = append(details, "no proof selected")
		}
		if result := proof.Result; result != nil {
			if result.Verifier != "" {
				details = append(details, "verifier: "+componentLiteral(result.Verifier))
			}
			for _, diagnostic := range result.Errors {
				details = append(details, componentText(diagnostic))
			}
			details = append(details, fmt.Sprintf("supplied proof passed: %t", result.Passed),
				"verified IDs: "+componentStrings(result.Verified), "checked contracts: "+componentStrings(result.Contracts),
				componentInputs(result.Inputs, result.FileInputs), componentInvocation(result.Invocation), componentTool(result.Tool))
			details = append(details, componentBoundary(result)...)
			if status == "not qualified" {
				details = append(details, "Nagini verified it, but the proof isn't an effective guarantee, as the failures below say")
			}
			if status != "unchecked" && len(result.Assumed) > 0 {
				details = append(details, componentConditional(result, standing))
			}
		} else if _, ok := contracts[c.ID]; ok {
			details = append(details, "no verifier result")
		}
		fmt.Fprintf(b, "| %s | %s | %s · %s | %s | %s |\n", componentLiteral(c.ID), status,
			componentLiteral(c.Source), componentLiteral(short(c.SourceSHA256)), contract, strings.Join(details, "; "))
	}
	b.WriteString("\nScope: ")
	for i, scope := range evidence.Inventory.Scope {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(componentLiteral(scope))
	}
	b.WriteString(".\n\n| Source file | Identity |\n| :-- | :-- |\n")
	for _, file := range evidence.Inventory.Files {
		fmt.Fprintf(b, "| %s | %s |\n", componentLiteral(file.Path), componentLiteral(short(file.SHA256)))
	}
}

func componentLiteral(s string) string {
	return "<code>" + componentText(s) + "</code>"
}

func componentText(s string) string {
	return EscapeText(s)
}

var componentAutolink = regexp.MustCompile(`(?i)(https?|ftp)://|www\.|@[a-z0-9._-]+\.[a-z0-9_-]+`)

// EscapeText keeps raw text literal in both prose and GFM
// tables. Entities cannot delimit table cells, Markdown spans or HTML tags.
// Encode line endings too: even a filename or diagnostic containing a newline
// must stay within its own row. Pass original values, not already escaped text.
// It returns text without a wrapper; callers must supply a code element to
// suppress GitHub mentions and issue references. It is not an attribute encoder.
func EscapeText(s string) string {
	s = strings.NewReplacer(
		"&", "&amp;", "<", "&lt;", ">", "&gt;", "\\", "&#92;",
		"`", "&#96;", "*", "&#42;", "_", "&#95;", "[", "&#91;", "]", "&#93;",
		"~", "&#126;", "|", "&#124;", "\r", "&#13;", "\n", "&#10;",
	).Replace(s)
	// Inline HTML does not suppress GFM automatic links. Encode their
	// triggers without changing ordinary component IDs or source paths.
	return componentAutolink.ReplaceAllStringFunc(s, func(link string) string {
		return strings.NewReplacer(":", "&#58;", ".", "&#46;", "@", "&#64;").Replace(link)
	})
}

// existingEvidence names the existing code a project ran, and its hashes.
func (render renderer) existingEvidence(code []verify.ExistingCode) string {
	var parts []string
	for _, c := range code {
		files := "1 file"
		if c.Files != 1 {
			files = fmt.Sprintf("%d files", c.Files)
		}
		parts = append(parts, fmt.Sprintf("%s, %s, %s", render.literal(c.Path), files, render.literal(short(c.SHA256))))
	}
	return strings.Join(parts, "; ")
}

func row(b *strings.Builder, check string, ok bool, result, evidence string) {
	fmt.Fprintf(b, "| %s | %s %s | %s |\n", check, mark(ok), result, evidence)
}

// provenance says where the statements were ratified: a comment on an issue
// for a factory project, or, for a project ratified by hand, the decision its
// lock names, checked against the repository's journal when it keeps one.
func (render renderer) provenance(r *verify.Report) string {
	if render.explicit && r.Ratified != nil {
		ratified := r.Ratified
		if !r.RatificationMatches() {
			return fmt.Sprintf("the lock no longer matches what %s ratified on #%d", render.literal("@"+ratified.By), ratified.Issue)
		}
		s := fmt.Sprintf("ratified by %s on #%d (%s)", render.literal("@"+ratified.By), ratified.Issue, render.literal(ratified.Comment))
		if ratified.Previous != "" {
			s += ", amending " + render.literal(ratified.Previous)
		}
		return s
	}
	switch {
	case r.Ratified != nil && !r.RatificationMatches():
		return fmt.Sprintf("the lock no longer matches what @%s ratified on #%d", r.Ratified.By, r.Ratified.Issue)
	case r.Journal != nil && !r.RatificationMatches():
		return "the lock isn't what the journal says a person ratified: " + render.journalText(r.Journal.Problem)
	case r.Journal != nil:
		return fmt.Sprintf("ratified by %s in %s, for exactly this proposal", render.journalText(r.Journal.By), render.journalText(r.Journal.Decision))
	case r.Ratified != nil && r.Ratified.Previous != "":
		return fmt.Sprintf("ratified by @%s on [#%d](%s), amending %s", r.Ratified.By, r.Ratified.Issue, r.Ratified.Comment, r.Ratified.Previous)
	case r.Ratified != nil:
		return fmt.Sprintf("ratified by @%s on [#%d](%s)", r.Ratified.By, r.Ratified.Issue, r.Ratified.Comment)
	case r.Decision != "":
		return "recorded in " + render.value(r.Decision)
	default:
		return "not ratified yet"
	}
}

func pinsOK(r *verify.Report) bool {
	return count(r.Pins, func(p verify.Pin) bool { return p.Match && p.LayoutHolds() }) == len(r.Pins)
}

func pinsResult(r *verify.Report) string {
	result := fmt.Sprintf("%d of %d match", count(r.Pins, func(p verify.Pin) bool { return p.Match }), len(r.Pins))
	pinned := count(r.Pins, func(p verify.Pin) bool { return p.Layout != nil && p.Layout.Want != "" })
	switch {
	case !layouts(r):
	case pinned == 0:
		result += "; layout not pinned yet"
	default:
		result += fmt.Sprintf("; %d of %d layouts match", count(r.Pins, func(p verify.Pin) bool { return p.Layout != nil && p.Layout.Match }), pinned)
	}
	return result
}

// layouts says whether the report compares layout pins: whether it's from a
// gate that has them (#814).
func layouts(r *verify.Report) bool {
	return count(r.Pins, func(p verify.Pin) bool { return p.Layout != nil }) > 0
}

// layoutMove says where a statement's layout first moved, with each line in
// a code span as written.
func (render renderer) layoutMove(p verify.Pin) string {
	if p.Layout == nil || p.Layout.Moved == nil {
		return render.text("the gate couldn't read the model as it was ratified to say which line moved, as in a clone without the repository's history")
	}
	mv := p.Layout.Moved
	where := "the first line that moved is in the definition of " + render.literal(mv.Definition)
	if mv.File != "" {
		where += " in " + render.literal(mv.File)
	}
	switch {
	case mv.Ratified == "":
		return fmt.Sprintf("%s, at line %d: %s, a line the ratified layout doesn't have", where, mv.Line, render.literal(mv.Now))
	case mv.Now == "":
		return fmt.Sprintf("%s, which ends at line %d, where the ratified layout goes on with %s", where, mv.Line, render.literal(mv.Ratified))
	}
	return fmt.Sprintf("%s, at line %d: %s, where the ratified layout has %s", where, mv.Line, render.literal(mv.Now), render.literal(mv.Ratified))
}

// layout is a statement's layout pin as the statements table shows it.
func (render renderer) layout(p verify.Pin) string {
	switch l := p.Layout; {
	case l == nil:
		return "➖"
	case l.Want == "":
		return "➖ not pinned yet"
	case l.Migrated:
		return mark(l.Match) + " " + render.literal(short(l.Want)) + " migrated"
	default:
		return mark(l.Match) + " " + render.literal(short(l.Want))
	}
}

func (render renderer) designResult(d verify.Design) string {
	switch d.Outcome {
	case "passed":
		return "no violations, no deadlock"
	case "violated":
		return render.literal(d.Violated) + " violated"
	case "deadlock":
		return "deadlock reachable"
	default:
		return "TLC failed"
	}
}

func designEvidence(d verify.Design) string {
	return fmt.Sprintf("%s distinct states (%s generated), depth %d", thousands(d.DistinctStates), thousands(d.StatesGenerated), d.Depth)
}

func witnessesOK(r *verify.Report) bool {
	return count(r.Witnesses, func(w verify.Witness) bool { return w.Reached }) == len(r.Witnesses)
}

func (render renderer) witnessEvidence(r *verify.Report) string {
	var parts []string
	for _, w := range r.Witnesses {
		if w.Reached {
			parts = append(parts, fmt.Sprintf("%s in %s", render.literal(w.Name), steps(w.Steps)))
		} else {
			parts = append(parts, fmt.Sprintf("%s unreachable", render.literal(w.Name)))
		}
	}
	return strings.Join(parts, ", ")
}

func propertiesOK(r *verify.Report) bool {
	return count(r.Properties, func(p verify.Property) bool { return p.Holds }) == len(r.Properties)
}

// propertyEvidence names each property and, for a broken one, how the
// behavior that breaks it goes on forever.
func (render renderer) propertyEvidence(r *verify.Report) string {
	fair := "with no fairness"
	if len(r.Fairness) > 0 {
		names := make([]string, len(r.Fairness))
		for i, f := range r.Fairness {
			names[i] = render.literal(f.Name)
		}
		fair = "under " + strings.Join(names, ", ")
	}
	var parts []string
	for _, p := range r.Properties {
		switch {
		case p.Holds:
			parts = append(parts, fmt.Sprintf("%s holds", render.literal(p.Name)))
		case p.Stutters:
			parts = append(parts, fmt.Sprintf("%s broken: stops after %s", render.literal(p.Name), steps(p.Steps)))
		case p.Loop > 0:
			parts = append(parts, fmt.Sprintf("%s broken: loops back to state %d after %s", render.literal(p.Name), p.Loop, steps(p.Steps)))
		default:
			parts = append(parts, fmt.Sprintf("%s not checked", render.literal(p.Name)))
		}
	}
	return strings.Join(parts, ", ") + ", " + fair
}

func fairnessOK(r *verify.Report) bool {
	return count(r.Fairness, func(f verify.Fair) bool { return f.InNext }) == len(r.Fairness)
}

func (render renderer) fairnessEvidence(r *verify.Report) string {
	var parts []string
	for _, f := range r.Fairness {
		kind := "weak"
		if f.Strong {
			kind = "strong"
		}
		switch {
		case f.InNext:
			parts = append(parts, fmt.Sprintf("%s: %s, on %s", render.literal(f.Name), kind, render.literal(f.Action)))
		case f.Action != "":
			parts = append(parts, fmt.Sprintf("%s: %s isn't a Next step", render.literal(f.Name), render.literal(f.Action)))
		default:
			parts = append(parts, fmt.Sprintf("%s: not a fairness condition", render.literal(f.Name)))
		}
	}
	return strings.Join(parts, ", ")
}

func bugsOK(r *verify.Report) bool {
	return count(r.Bugs, func(g verify.Bug) bool { return g.Caught }) == len(r.Bugs)
}

func (render renderer) bugEvidence(r *verify.Report) string {
	var parts []string
	for _, g := range r.Bugs {
		if g.Caught {
			parts = append(parts, fmt.Sprintf("%s: %s violated after %s; %s", render.text(g.Label), render.literal(g.Violated), steps(g.Steps), EscapeText(g.ReplayStatus().Label)))
		} else {
			parts = append(parts, render.text(g.Label)+": not caught; "+EscapeText(g.ReplayStatus().Label))
		}
	}
	return strings.Join(parts, ", ")
}

func (render renderer) bugReplayEvidence(r *verify.Report) string {
	var parts []string
	for _, g := range r.Bugs {
		if g.Replay != nil && g.Replay.Required {
			parts = append(parts, EscapeText(g.Label+": "+g.Replay.Status+". "+g.Replay.Message))
		}
	}
	return strings.Join(parts, "; ")
}

func agreementResult(a verify.Agreement) string {
	if a.Passed {
		return "code reaches the model's states"
	}
	return "code and model differ"
}

func agreementEvidence(a verify.Agreement) string {
	if a.States == 0 && !a.Passed {
		return "not explored"
	}
	return fmt.Sprintf("%s states, depth %d", thousands(a.States), a.Depth)
}

func codeResult(c verify.Code) string {
	if c.Passed {
		if len(c.Functions) == 0 {
			return "no functions verified"
		}
		return fmt.Sprintf("proved: %d of %d functions verified", len(c.Functions), len(c.Functions))
	}
	if len(c.Errors) == 1 {
		return "1 verification error"
	}
	return fmt.Sprintf("%d verification errors", len(c.Errors))
}

func conformanceResult(c conformance.Result, coverage verify.Coverage) string {
	switch {
	case coverage.Qualification() == "tested in every state":
		return "tested against the model: every reachable state, no step outside it"
	case coverage.Sampled:
		return "tested (sampled) against the model: no step outside it"
	case c.Passed && coverage.Checked:
		return "tested against the model: no step outside it"
	case c.BadStart != "" || c.BadStep != nil:
		return "the code left the model"
	case c.Exhaustive && int64(c.States) < c.ModelStates:
		return "the code misses states the model reaches"
	}
	return "couldn't be checked"
}

func conformanceEvidence(c conformance.Result) string {
	if c.Tried != nil {
		return fmt.Sprintf("%s steps recorded, %s of %s model states visited", thousands(int64(c.Steps)), thousands(int64(c.States)), thousands(c.ModelStates))
	}
	if int64(c.States) > c.ModelStates {
		return fmt.Sprintf("%d runs, %s steps, %d states visited, more than the model's %s", c.Runs, thousands(int64(c.Steps)), c.States, thousands(c.ModelStates))
	}
	return fmt.Sprintf("%d runs, %s steps, %d of %s model states visited", c.Runs, thousands(int64(c.Steps)), c.States, thousands(c.ModelStates))
}

// triedEvidence names what a driver never tried, and where.
func (render renderer) triedEvidence(t conformance.Tried) string {
	if render.explicit {
		switch {
		case t.Untried != "" && t.In != "":
			return render.literal(t.Untried) + " in " + render.literal(t.In)
		case t.Untried != "":
			return render.literal(t.Untried)
		default:
			return render.text(t.Message)
		}
	}
	switch {
	case t.Untried != "" && t.In != "":
		return strings.ReplaceAll(fmt.Sprintf("`%s` in `%s`", t.Untried, t.In), "|", "\\|")
	case t.Untried != "":
		return strings.ReplaceAll("`"+t.Untried+"`", "|", "\\|")
	}
	return strings.ReplaceAll(firstLine(t.Message), "|", "\\|")
}

func codeEvidence(c verify.Code) string {
	s := fmt.Sprintf("%d with contracts", len(c.Contracts))
	if c.Overflow {
		s += ", overflow checked"
	}
	if len(c.Unverified) > 0 {
		s += fmt.Sprintf(", not verified: %s", strings.Join(c.Unverified, ", "))
	}
	return s
}

func (render renderer) buildResult(b verify.Build) string {
	parts := make([]string, len(b.Steps))
	for i, s := range b.Steps {
		parts[i] = render.value(s.Name)
		if !b.Passed {
			parts[i] += " " + mark(s.Passed)
		}
	}
	return strings.Join(parts, ", ")
}

func (render renderer) failures(r *verify.Report) []string {
	var out []string
	switch {
	case r.RatificationMatches():
	case r.Ratified != nil:
		out = append(out, fmt.Sprintf("Ratification: the lock's statements or bounds no longer match the proposal %s ratified (%s)", render.value("@"+r.Ratified.By), render.literal(short(r.Ratified.Proposal))))
	default:
		out = append(out, "Ratification: "+render.journalText(r.Journal.Problem))
	}
	for _, p := range r.Pins {
		switch {
		case p.Error != "":
			out = append(out, fmt.Sprintf("Pinned statement %s: %s", render.literal(p.Name), render.text(p.Error)))
		case !p.Match:
			out = append(out, fmt.Sprintf("Pinned statement %s changed: its text no longer matches what was ratified", render.literal(p.Name)))
		case p.LayoutMoved():
			out = append(out, fmt.Sprintf("Layout of pinned statement %s moved: its text is the ratified text, and %s", render.literal(p.Name), render.layoutMove(p)))
		}
	}
	if !r.Design.Passed && r.Design.Message != "" {
		out = append(out, "TLC: "+render.text(r.Design.Message))
	}
	for _, t := range r.TLAPS {
		if !t.Proved {
			out = append(out, fmt.Sprintf("TLAPS didn't prove %s at every size: %s", render.literal(t.Invariant), render.text(t.Message)))
		}
	}
	for _, w := range r.Witnesses {
		if !w.Reached {
			out = append(out, fmt.Sprintf("Witness %s: %s", render.literal(w.Name), render.text(w.Message)))
		}
	}
	for _, p := range r.Properties {
		if !p.Holds {
			out = append(out, fmt.Sprintf("Property %s: %s", render.literal(p.Name), render.text(p.Message)))
		}
	}
	for _, f := range r.Fairness {
		if !f.InNext {
			out = append(out, fmt.Sprintf("Fairness %s: %s", render.literal(f.Name), render.text(f.Message)))
		}
	}
	for _, g := range r.Bugs {
		if !g.Caught {
			out = append(out, fmt.Sprintf("Known bug %s: %s", render.literal(g.Name), render.text(g.Message)))
		}
		if g.Replay != nil && g.Replay.Required && !g.Replay.Passed && !r.ModelOnly {
			out = append(out, fmt.Sprintf("Bug replay %s: %s. %s", render.literal(g.Name), EscapeText(g.Replay.Status), EscapeText(g.Replay.Message)))
		}
	}
	// An application's checked attempts say what failed one size larger
	// themselves, by invocation, so it's said once (#881).
	if l := r.Larger; l != nil && l.Required && !l.Passed && !pythonApplicationLargerFailed(r.Application) {
		message := "One size larger: " + render.text(l.Message)
		if !hasComponentEvidence(r) {
			message += ". The explorer names its bounds, so the code must hold at every size, and something in it stops at the bounds."
		}
		out = append(out, message)
	}
	if a := r.Agreement; a != nil && !a.Passed {
		out = append(out, "Agreement: "+render.text(a.Message))
	}
	if c := r.Conformance; c != nil && !c.Passed {
		msg := "Conformance: " + render.text(c.Message)
		if c.BadStep != nil {
			msg += fmt.Sprintf(". From %s to %s", render.literal(c.BadStep.From), render.literal(c.BadStep.To))
		}
		if c.BadStart != "" {
			msg += fmt.Sprintf(". The run started in %s", render.literal(c.BadStart))
		}
		out = append(out, msg)
	}
	if c := r.Conformance; c != nil && c.Tried != nil && !c.Tried.Passed {
		out = append(out, "Every step tried: "+render.text(c.Tried.Message)+". "+render.triedEvidence(*c.Tried))
	}
	if r.Application != nil {
		out = append(out, render.pythonApplicationFailures(r.Application)...)
	}
	if c := r.Code; c != nil {
		for _, e := range c.Errors {
			out = append(out, render.value(c.Verifier)+": "+render.text(e))
		}
	}
	if !r.Build.Passed && !r.ModelOnly {
		if render.explicit {
			out = append(out, "Build: "+render.literal(r.Build.Output))
		} else {
			out = append(out, "Build:\n\n```\n"+r.Build.Output+"\n```")
		}
	}
	out = append(out, componentContractFailures(r)...)
	return append(out, componentProofFailures(r)...)
}

func count[T any](xs []T, ok func(T) bool) int {
	n := 0
	for _, x := range xs {
		if ok(x) {
			n++
		}
	}
	return n
}

func mark(ok bool) string {
	if ok {
		return "✅"
	}
	return "❌"
}

func steps(n int) string {
	if n == 1 {
		return "1 step"
	}
	return strconv.Itoa(n) + " steps"
}

func (render renderer) bounds(m map[string]string) string {
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Strings(names)
	parts := make([]string, len(names))
	for i, k := range names {
		parts[i] = render.literal(k + " = " + m[k])
	}
	return strings.Join(parts, ", ")
}

func thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// short trims a sha256 pin to 12 hex digits for display.
func short(pin string) string {
	if h, ok := strings.CutPrefix(pin, "sha256:"); ok && len(h) > 12 {
		return "sha256:" + h[:12]
	}
	return pin
}

func shortImage(ref string) string {
	if name, digest, ok := strings.Cut(ref, "@"); ok {
		return name + "@" + short(digest)
	}
	return ref
}

// firstLine is a message's first line, for a table cell.
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
