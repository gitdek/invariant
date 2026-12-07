package verify

import (
	"fmt"
	"strings"

	"github.com/gitdek/invariant/internal/gobra"
	"github.com/gitdek/invariant/internal/tlc"
)

// Feedback explains a report to the factory: what failed, and enough detail
// to repair it. It's what the gate tool returns during synthesis.
func Feedback(r *Report) string {
	var b strings.Builder
	var failed []string
	section := func(title string, lines ...string) {
		failed = append(failed, title)
		fmt.Fprintf(&b, "\n## %s\n\n%s\n", title, strings.Join(lines, "\n"))
	}
	switch {
	case r.RatificationMatches():
	case r.Ratified != nil:
		section("Ratification", fmt.Sprintf("The lock's statements or bounds no longer match the proposal @%s ratified. Restore the lock.", r.Ratified.By))
	default:
		section("Ratification", fmt.Sprintf("The lock isn't what a person ratified in the journal: %s. Restore the lock.", r.Journal.Problem))
	}
	for _, p := range r.Pins {
		switch {
		case p.Error != "":
			section("Pinned statement "+p.Name, "It can't be read: "+p.Error+". It's ratified: restore it exactly.")
		case !p.Match:
			section("Pinned statement "+p.Name, "Its text, or the text of a definition it depends on, changed. "+
				"It's ratified, so you may not edit it: restore it exactly as it was.")
		case p.LayoutMoved():
			section("Layout of pinned statement "+p.Name, "Its text is the ratified text, and a token of it, or of a definition it depends on, moved: "+LayoutMoveText(p)+". "+
				"TLA+ reads a bulleted list of /\\ or \\/ by the columns its items start in, so where each token sits is ratified too. "+
				"Put every line back exactly where it was.")
		}
	}
	d := r.Design
	switch d.Outcome {
	case "passed":
	case "violated":
		section("Design: TLC", fmt.Sprintf("Invariant %s is violated. The shortest behavior that violates it:", d.Violated), traceText(d.Trace))
	case "deadlock":
		section("Design: TLC", "A reachable state has no successor, so the system can deadlock. The behavior that reaches it:", traceText(d.Trace))
	default:
		section("Design: TLC", "TLC couldn't check the model:", d.Message)
	}
	for _, w := range r.Witnesses {
		if !w.Reached {
			section("Witness "+w.Name, fmt.Sprintf("It says: %s. %s. The model must be able to reach it.", w.Says, w.Message))
		}
	}
	for _, p := range r.Properties {
		switch {
		case p.Holds:
		case len(p.Behavior) == 0:
			section("Property "+p.Name, fmt.Sprintf("It says: %s. %s.", p.Says, p.Message))
		case p.Stutters:
			section("Property "+p.Name, fmt.Sprintf("It says: %s. Under the fairness statements, TLC found a behavior that breaks it: it reaches the last state below and stays there forever. "+
				"The fairness allows that only where none of its actions can happen, so the model must be able to make progress there.", p.Says), traceText(p.Behavior))
		default:
			section("Property "+p.Name, fmt.Sprintf("It says: %s. Under the fairness statements, TLC found a behavior that breaks it: from the last state below, it returns to state %d and repeats forever.", p.Says, p.Loop), traceText(p.Behavior))
		}
	}
	for _, f := range r.Fairness {
		if !f.InNext {
			section("Fairness "+f.Name, fmt.Sprintf("It says: %s. %s.", f.Says, f.Message))
		}
	}
	for _, bug := range r.Bugs {
		if bug.Replay != nil && bug.Replay.Required && !bug.Replay.Passed && !r.ModelOnly {
			section("Bug replay "+bug.Name, bug.Replay.Status+". "+bug.Replay.Message)
		}
		if !bug.Caught {
			section("Known bug "+bug.Name, fmt.Sprintf("It says: %s. With %s added to Next, TLC must find %s violated. Instead: %s.",
				bug.Says, bug.Name, bug.Expect, bug.Message))
		}
	}
	if l := r.Larger; l != nil && l.Required && !l.Passed {
		section("One size larger", "The explorer names its bounds, so the code must hold at every size. With every bound one size larger, "+
			l.Message+". Something in the code stops at the bounds: sizes must be parameters, and only the explorer may use the bounds.")
	}
	if a := r.Agreement; a != nil && !a.Passed {
		section("Agreement", "Exploring the Go code from Init with Successors must reach exactly the states TLC reaches in the model. "+
			a.Message+".")
	}
	if c := r.Conformance; c != nil && !c.Passed {
		lines := []string{c.Message + "."}
		if c.BadStart != "" {
			lines = append(lines, "The first state of a run: "+c.BadStart)
		}
		if c.BadStep != nil {
			lines = append(lines, "From: "+c.BadStep.From, "To:   "+c.BadStep.To, "No action of the model makes that step.")
		}
		section("Conformance", lines...)
	}
	if c := r.Conformance; c != nil && c.Tried != nil && !c.Tried.Passed {
		lines := []string{"The driver must try every step the model's Next names, with every argument, in every state it reaches, and record each attempt, refusals included. It may leave a step untried only where the environment's bounds alone rule it out: a size the code takes, such as a capacity, doesn't count, so try the step there and let the code refuse it.", c.Tried.Message + "."}
		if c.Tried.Untried != "" {
			lines = append(lines, "Never tried: "+c.Tried.Untried)
		}
		if c.Tried.In != "" {
			lines = append(lines, "In: "+c.Tried.In)
		}
		section("Every step tried", lines...)
	}
	if c := r.Code; c != nil && !c.Passed {
		section("Code: "+c.Verifier, c.Errors...)
	}
	if !r.Build.Passed && !r.ModelOnly {
		section("Build: go vet and go test", "```", lastLines(r.Build.Output, 60), "```")
	}
	properties := ""
	progress := ""
	if r.Code != nil {
		progress = gobra.Progress(r.Code.Members)
	}
	if len(r.Properties) > 0 {
		properties = " every property held under the fairness,"
	}
	if len(failed) == 0 && r.ModelOnly {
		return fmt.Sprintf("The model checks out. TLC explored %d states (depth %d) and found no invariant violated and no deadlock, "+
			"every witness was reached,%s and every known bug was caught.", d.DistinctStates, d.Depth, properties) + progress + bugReplayFeedback(r) + tlcAttemptsFeedback(r.TLCAttempts)
	}
	if len(failed) == 0 {
		return fmt.Sprintf("The gate passed. Every check passed: TLC explored %d states (depth %d), every witness was reached,%s "+
			"every known bug was caught, the code-level evidence holds (%s), and the build is green.",
			d.DistinctStates, d.Depth, properties, r.Assurance) + progress + bugReplayFeedback(r) + tlcAttemptsFeedback(r.TLCAttempts)
	}
	return fmt.Sprintf("The gate failed. What to fix: %s.\n%s", strings.Join(failed, "; "), b.String()) + progress + bugReplayFeedback(r) + tlcAttemptsFeedback(r.TLCAttempts)
}

func bugReplayFeedback(r *Report) string {
	if len(r.Bugs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\nKnown bug evidence:\n")
	for _, bug := range r.Bugs {
		model := "not caught in the model"
		if bug.Caught {
			model = "caught in the model"
		}
		fmt.Fprintf(&b, "- %s: %s; %s\n", bug.Name, model, bug.ReplayStatus().Label)
	}
	return b.String()
}

func tlcAttemptsFeedback(attempts []tlc.Attempt) string {
	if len(attempts) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\nTLC resource history (excluded from the evidence fingerprint):\n")
	for _, a := range attempts {
		kind := "attempt"
		if a.Attempt > 1 {
			kind = "retry"
		}
		fmt.Fprintf(&b, "- %s, module %s, %s %d: memory %d MiB, heap %d MiB; %s",
			a.Check, a.Module, kind, a.Attempt, a.MemoryBytes/(1<<20), a.HeapBytes/(1<<20), a.Outcome)
		if a.Range != nil {
			fmt.Fprintf(&b, "; range %s [%d,%d)", a.Range.Kind, a.Range.Start, a.Range.Start+a.Range.Count)
		}
		if a.ParentCheck != "" {
			fmt.Fprintf(&b, "; parent %s attempt %d", a.ParentCheck, a.ParentAttempt)
		}
		if a.Split {
			b.WriteString("; split into ordinary halves after memory exhaustion")
		}
		if a.Message != "" {
			fmt.Fprintf(&b, ": %s", a.Message)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// Failed names the checks a report failed.
func Failed(r *Report) []string {
	var out []string
	if !r.RatificationMatches() {
		out = append(out, "ratification")
	}
	for _, p := range r.Pins {
		switch {
		case !p.Match:
			out = append(out, "pin "+p.Name)
		case p.LayoutMoved():
			out = append(out, "layout "+p.Name)
		}
	}
	if !r.Design.Passed {
		out = append(out, "design")
	}
	for _, w := range r.Witnesses {
		if !w.Reached {
			out = append(out, "witness "+w.Name)
		}
	}
	for _, p := range r.Properties {
		if !p.Holds {
			out = append(out, "property "+p.Name)
		}
	}
	for _, f := range r.Fairness {
		if !f.InNext {
			out = append(out, "fairness "+f.Name)
		}
	}
	for _, b := range r.Bugs {
		if !b.Caught {
			out = append(out, "bug "+b.Name)
		}
		if b.Replay != nil && b.Replay.Required && !b.Replay.Passed && !r.ModelOnly {
			out = append(out, "bug replay "+b.Name+": "+b.Replay.Status)
		}
	}
	if l := r.Larger; l != nil && l.Required && !l.Passed {
		out = append(out, "one size larger")
	}
	if r.Agreement != nil && !r.Agreement.Passed {
		out = append(out, "agreement")
	}
	if r.Conformance != nil && !r.Conformance.Passed {
		out = append(out, "conformance")
	}
	if r.Conformance != nil && r.Conformance.Tried != nil && !r.Conformance.Tried.Passed {
		out = append(out, "every step tried")
	}
	if r.Code != nil && !r.Code.Passed {
		out = append(out, "code")
	}
	if !r.Build.Passed && !r.ModelOnly {
		out = append(out, "build")
	}
	return out
}

func traceText(trace []tlc.State) string {
	var b strings.Builder
	for _, s := range trace {
		fmt.Fprintf(&b, "%d. %s\n", s.Index, s.Action)
		for _, v := range s.Vars {
			fmt.Fprintf(&b, "     %s = %s\n", v.Name, v.Value)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// LayoutMoveText says where a statement's layout moved: the definition and
// the first line that moved, when the gate could read the model as it was
// ratified, or else that it couldn't.
func LayoutMoveText(p Pin) string {
	if p.Layout != nil && p.Layout.Moved != nil {
		return "the first line that moved is in " + p.Layout.Moved.String()
	}
	return "the gate couldn't read the model as it was ratified to say which line, as in a clone without the repository's history"
}
