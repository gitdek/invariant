package protocol

import "fmt"

// The model's bounds, each set of model values as its size.
const (
	Actors          = 3
	Writers         = 2
	Bots            = 1
	Questions       = 2
	Proposals       = 2
	Heads           = 2
	ModeledProposal = 2
)

// Values of DirectedBy: NoActor, or the actor's index plus one. alice is the
// director: invbot writes but is a bot, and mallory has no write access.
const (
	ByAlice   = 1
	ByMallory = 2
	ByInvbot  = 3
)

// Proposals, as locks.
const (
	P1 = 1
	P2 = 2
)

// Head commits.
const (
	H1 = 1
	H2 = 2
)

// State mirrors the spec's variables one to one. Open[i] is question f(i+1);
// Gate[i] is CI's result on head h(i+1).
type State struct {
	Kind           int8
	Open           [Questions]bool
	Proposal       int8
	Amends         int8
	Base           int8
	Ratified       int8
	RatifiedBase   int8
	Head           int8
	Gate           [Heads]int8
	PrLock         int8
	Scope          int8
	MergedBy       int8
	MergedHead     int8
	DirectedBy     int8
	Stops          int8
	Failure        int8
	RebuiltAfter   int8
	DraftOrigin    int8
	GitHubClosed   bool
	RetryIntent    int8
	RebuildReceipt rebuildReceipt
}

// A one-transition audit belongs to the explorer, not the system. It records
// actual pre-rebuild facts and is forgotten when the replacement build runs.
type rebuildReceipt struct {
	Present, Eligible, Closed, Merged bool
	Intent                            int8
	Proposal, Ratification, Basis     int8
}

var (
	kindNames     = []string{"none", "asked", "proposed", "stuck", "unsupported", "ratified", "pr_open", "failed", "merged", "closed"}
	gateNames     = []string{"none", "pending", "pass", "fail"}
	scopeNames    = []string{"one", "many"}
	mergedByNames = []string{"nobody", "factory", "other"}
	failureNames  = []string{"none", "stopped", "limit", "gate", "ci", "unmergeable"}
	rebuildNames  = []string{"none", "stopped", "limit", "gate", "ci", "unmergeable", "closed-gate", "closed-ci"}
	originNames   = []string{"none", "gate", "ci"}
	intentNames   = []string{"none", "watch", "rebuild", "again"}
)

// actor is the a-th of the model's actors. The first Writers-Bots are
// directors, and the last Bots are bots with write access.
func actor(a int) Actor {
	bot := a >= Actors-Bots
	return Actor{ID: a + 1, Writer: a < Writers-Bots || bot, Bot: bot}
}

func actorName(a int) string {
	switch a {
	case 0:
		return "alice"
	case 1:
		return "mallory"
	case 2:
		return "invbot"
	}
	return fmt.Sprintf("a%d", a+1)
}

// Encoding caches are used by the sequential explorer only. Once published,
// their maps and every nested value are immutable, like cached action arguments.
// The keys are complete value records, so later states cannot change a snapshot.
var modelValues = map[string]map[string]any{}

func cachedValue[K comparable](cache map[K]map[string]any, key K, encode func(K) map[string]any) map[string]any {
	if value, ok := cache[key]; ok {
		return value
	}
	value := encode(key)
	cache[key] = value
	return value
}

func mv(name string) map[string]any {
	return cachedValue(modelValues, name, func(name string) map[string]any {
		return map[string]any{"$mv": name}
	})
}

func lockValue(l int) map[string]any {
	if l == NoP {
		return mv("NoP")
	}
	return mv(fmt.Sprintf("p%d", l))
}

func headValue(h int) map[string]any {
	if h == NoHead {
		return mv("NoHead")
	}
	return mv(fmt.Sprintf("h%d", h))
}

func directedValue(d int) map[string]any {
	if d == NoActor {
		return mv("NoActor")
	}
	return mv(actorName(d - 1))
}

func openSet(open [Questions]bool) map[string]any {
	set := []any{}
	for q := 0; q < Questions; q++ {
		if open[q] {
			set = append(set, mv(fmt.Sprintf("f%d", q+1)))
		}
	}
	return map[string]any{"$set": set}
}

// draftChoice is one of the model's Drafts.
type draftChoice struct {
	kind int
	open [Questions]bool
	p    int
}

// drafts lists every draft the factory can post.
func drafts() []draftChoice {
	var out []draftChoice
	for m := 1; m < 1<<Questions; m++ {
		c := draftChoice{kind: KindAsked, p: NoP}
		for q := 0; q < Questions; q++ {
			c.open[q] = m&(1<<q) != 0
		}
		out = append(out, c)
	}
	for p := 1; p <= Proposals; p++ {
		out = append(out, draftChoice{kind: KindProposed, p: p})
	}
	out = append(out, draftChoice{kind: KindStuck, p: NoP}, draftChoice{kind: KindUnsupported, p: NoP})
	return out
}

// draft is c as the code takes it, with questions of its own.
func (c draftChoice) draft() Draft {
	d := Draft{Kind: c.kind, Open: make([]bool, Questions), P: c.p}
	for q := 0; q < Questions; q++ {
		d.Open[q] = c.open[q]
		if c.open[q] {
			d.NOpen++
		}
	}
	return d
}

func (c draftChoice) value() map[string]any {
	return map[string]any{"kind": kindNames[c.kind], "open": openSet(c.open), "p": lockValue(c.p)}
}

// toIssue makes the code's value from s.
func toIssue(s State) *Issue {
	i := NewIssue(Questions)
	for q := 0; q < Questions; q++ {
		i.Open[q] = s.Open[q]
		if s.Open[q] {
			i.NOpen++
		}
	}
	i.Kind = int(s.Kind)
	i.Proposal = int(s.Proposal)
	i.Amends = int(s.Amends)
	i.Base = int(s.Base)
	i.Ratified = int(s.Ratified)
	i.RatifiedBase = int(s.RatifiedBase)
	i.Head = int(s.Head)
	if s.Head != NoHead {
		i.HeadGate = int(s.Gate[s.Head-1])
	}
	i.PrLock = int(s.PrLock)
	i.Scope = int(s.Scope)
	i.MergedBy = int(s.MergedBy)
	i.MergedHead = int(s.MergedHead)
	i.DirectedBy = int(s.DirectedBy)
	i.Stops = int(s.Stops)
	i.Failure = int(s.Failure)
	i.RebuiltAfter = int(s.RebuiltAfter)
	i.ModeledProposal = ModeledProposal
	i.DraftOrigin = int(s.DraftOrigin)
	i.GitHubClosed = s.GitHubClosed
	i.RetryIntent = int(s.RetryIntent)
	return i
}

// readBack is s after the code's step to i. CI's results on heads other than
// the current one are the explorer's own: a pull request forgotten clears
// them all.
func readBack(s State, i *Issue) State {
	t := s
	t.Kind = int8(i.Kind)
	for q := 0; q < Questions; q++ {
		t.Open[q] = i.Open[q]
	}
	t.Proposal = int8(i.Proposal)
	t.Amends = int8(i.Amends)
	t.Base = int8(i.Base)
	t.Ratified = int8(i.Ratified)
	t.RatifiedBase = int8(i.RatifiedBase)
	t.Head = int8(i.Head)
	if i.Head == NoHead {
		t.Gate = [Heads]int8{}
	} else {
		t.Gate[i.Head-1] = int8(i.HeadGate)
	}
	t.PrLock = int8(i.PrLock)
	t.Scope = int8(i.Scope)
	t.MergedBy = int8(i.MergedBy)
	t.MergedHead = int8(i.MergedHead)
	t.DirectedBy = int8(i.DirectedBy)
	t.Stops = int8(i.Stops)
	t.Failure = int8(i.Failure)
	t.RebuiltAfter = int8(i.RebuiltAfter)
	t.DraftOrigin = int8(i.DraftOrigin)
	t.GitHubClosed = i.GitHubClosed
	t.RetryIntent = int8(i.RetryIntent)
	return t
}

// Init is the model's initial state.
func Init() State {
	return readBack(State{}, NewIssue(Questions))
}

type ordinaryChoice struct {
	step string
	args []any
	op   func(*Issue) bool
}

// Immutable argument encodings are shared across states. Every operation is
// still called for every bounded choice, including choices that it refuses.
var ordinaryChoices = makeOrdinaryChoices()

func makeOrdinaryChoices() []ordinaryChoice {
	var choices []ordinaryChoice
	do := func(step string, args []any, op func(*Issue) bool) {
		choices = append(choices, ordinaryChoice{step: step, args: args, op: op})
	}
	ds := drafts()
	for a := 0; a < Actors; a++ {
		act, av := actor(a), mv(actorName(a))
		for _, c := range ds {
			d := c.draft()
			do("Solve", []any{av, c.value()}, func(i *Issue) bool { return i.Solve(act, d) })
			do("Revise", []any{av, c.value()}, func(i *Issue) bool { return i.Revise(act, d) })
		}
		do("Retry", []any{av}, func(i *Issue) bool { return i.Retry(act) })
		do("Rebuild", []any{av}, func(i *Issue) bool { return i.Rebuild(act) })
		do("PostModeledRetry", []any{av}, func(i *Issue) bool { return i.PostModeledRetry(act) })
		for q := 0; q < Questions; q++ {
			qv := mv(fmt.Sprintf("f%d", q+1))
			for _, c := range ds {
				d := c.draft()
				do("Choose", []any{av, qv, c.value()}, func(i *Issue) bool { return i.Choose(act, q, d) })
			}
		}
		for p := 1; p <= Proposals; p++ {
			do("Ratify", []any{av, lockValue(p)}, func(i *Issue) bool { return i.Ratify(act, p) })
		}
	}
	for h := 1; h <= Heads; h++ {
		do("Build", []any{headValue(h)}, func(i *Issue) bool { return i.Build(h) })
		do("BuildFailsGate", []any{headValue(h)}, func(i *Issue) bool { return i.BuildFailsGate(h) })
	}
	do("StopBuild", []any{}, (*Issue).StopBuild)
	do("RefuseBuild", []any{}, (*Issue).RefuseBuild)
	for h := 1; h <= Heads; h++ {
		for l := 0; l <= Proposals; l++ {
			for sc := ScopeOne; sc <= ScopeMany; sc++ {
				do("Push", []any{headValue(h), lockValue(l), scopeNames[sc]}, func(i *Issue) bool { return i.Push(h, l, sc) })
			}
		}
	}
	for _, r := range []int{GatePass, GateFail} {
		do("CIGate", []any{gateNames[r]}, func(i *Issue) bool { return i.CIGate(r) })
	}
	do("NoticeFail", []any{}, (*Issue).NoticeFail)
	do("NoticeUnmergeable", []any{}, (*Issue).NoticeUnmergeable)
	do("Merge", []any{}, (*Issue).Merge)
	do("OthersMerge", []any{}, (*Issue).OthersMerge)
	do("OthersClose", []any{}, (*Issue).OthersClose)
	do("GitHubClosesDraft", []any{}, (*Issue).GitHubClosesDraft)
	do("AnswerModeledWatch", []any{}, (*Issue).AnswerModeledWatch)
	do("RebuildClosedDraft", []any{}, func(i *Issue) bool {
		a := Actor{}
		if i.DirectedBy != NoActor {
			a = actor(i.DirectedBy - 1)
		}
		return i.RebuildClosedDraft(a)
	})
	for l := 0; l <= Proposals; l++ {
		do("BaseMoves", []any{lockValue(l)}, func(i *Issue) bool { return i.BaseMoves(l) })
	}
	do("Finished", []any{}, (*Issue).Finished)
	return choices
}

// attempt calls every bounded leaf, even when it will refuse. Only the audit
// receipt and CI results on retired heads are maintained by the explorer.
func attempt(s State, tried func(step string, args []any, next State, ran bool)) {
	initial := toIssue(s)
	for _, c := range ordinaryChoices {
		// Each operation gets independent questions. A draft can adopt its
		// immutable cached question slice; no later operation mutates it.
		i := *initial
		questions := s.Open
		i.Open = questions[:]
		if !c.op(&i) {
			tried(c.step, c.args, s, false)
			continue
		}
		next := readBack(s, &i)
		switch c.step {
		case "Solve", "Revise", "Build", "BuildFailsGate", "StopBuild", "RefuseBuild", "Rebuild", "Merge", "OthersMerge", "BaseMoves":
			next.RebuildReceipt = rebuildReceipt{}
		case "Choose":
			if initial.NOpen == 1 {
				next.RebuildReceipt = rebuildReceipt{}
			}
		case "RebuildClosedDraft":
			next.RebuildReceipt = rebuildReceipt{
				Present: true, Eligible: s.DraftOrigin != OriginNone && s.Ratified == ModeledProposal,
				Closed: s.GitHubClosed, Intent: s.RetryIntent,
				Merged:   s.Kind == KindMerged || s.MergedBy != Nobody,
				Proposal: s.Proposal, Ratification: s.Ratified, Basis: s.RatifiedBase,
			}
		}
		tried(c.step, c.args, next, true)
	}
	tried("Wait", []any{}, s, true)
}

// Try reports every distinct successful outcome of each group named by Next,
// including successful self-loops. It reports a refusal only if the entire
// group refuses, never a separate refusal for each unsuccessful leaf.
func Try(s State, tried func(step string, args []any, next State)) {
	var ordinary []State
	attempt(s, func(step string, args []any, next State, ran bool) {
		if step == "Wait" {
			tried(step, args, next)
			return
		}
		if !ran {
			return
		}
		for _, previous := range ordinary {
			if previous == next {
				return
			}
		}
		ordinary = append(ordinary, next)
	})
	if len(ordinary) == 0 {
		tried("OrdinaryStep", []any{}, s)
	} else {
		for _, next := range ordinary {
			tried("OrdinaryStep", []any{}, next)
		}
	}
}

// Successors preserves the ordinary watcher API and returns Next's outcomes.
func Successors(s State) []State {
	var out []State
	Try(s, func(_ string, _ []any, next State) {
		out = append(out, next)
	})
	return out
}

func rebuildReceiptValue(r rebuildReceipt) map[string]any {
	if !r.Present {
		return mv("NoRebuildReceipt")
	}
	return map[string]any{
		"eligible": r.Eligible, "closed": r.Closed, "intent": intentNames[r.Intent],
		"merged": r.Merged, "proposal": lockValue(int(r.Proposal)),
		"ratification": lockValue(int(r.Ratification)), "basis": lockValue(int(r.Basis)),
	}
}

// Abstract is s in the spec's vocabulary. The returned top-level map is fresh;
// nested encodings are shared, read-only values. Callers must not mutate them.
func Abstract(s State) map[string]any {
	gate := []any{}
	for h := 0; h < Heads; h++ {
		gate = append(gate, []any{headValue(h + 1), gateNames[s.Gate[h]]})
	}
	return map[string]any{
		"state":          kindNames[s.Kind],
		"open":           openSet(s.Open),
		"proposal":       lockValue(int(s.Proposal)),
		"amends":         lockValue(int(s.Amends)),
		"base":           lockValue(int(s.Base)),
		"ratified":       lockValue(int(s.Ratified)),
		"ratifiedBase":   lockValue(int(s.RatifiedBase)),
		"head":           headValue(int(s.Head)),
		"gate":           map[string]any{"$fn": gate},
		"prLock":         lockValue(int(s.PrLock)),
		"scope":          scopeNames[s.Scope],
		"mergedBy":       mergedByNames[s.MergedBy],
		"mergedHead":     headValue(int(s.MergedHead)),
		"directedBy":     directedValue(int(s.DirectedBy)),
		"stops":          int(s.Stops),
		"failure":        failureNames[s.Failure],
		"rebuiltAfter":   rebuildNames[s.RebuiltAfter],
		"draftOrigin":    originNames[s.DraftOrigin],
		"githubClosed":   s.GitHubClosed,
		"retryIntent":    intentNames[s.RetryIntent],
		"rebuildReceipt": rebuildReceiptValue(s.RebuildReceipt),
	}
}
