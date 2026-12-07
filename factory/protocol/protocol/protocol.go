// +gobra

package protocol

// Package protocol implements the factory's issue protocol, as modeled in
// .invariant/specs/IssueProtocol.tla, for one issue. Every operation decides
// for itself whether it runs: where the model's action can't run, it returns
// false and changes nothing.

// Kinds of the factory's latest post.
const (
	KindNone        = 0
	KindAsked       = 1
	KindProposed    = 2
	KindStuck       = 3
	KindUnsupported = 4
	KindRatified    = 5
	KindPROpen      = 6
	KindFailed      = 7
	KindMerged      = 8
	KindClosed      = 9
)

// NoActor is DirectedBy before anyone has directed the factory.
const NoActor = 0

// NoP is a lock that holds no proposal. Proposals are numbered from 1.
const NoP = 0

// NoHead is no head commit. Heads are numbered from 1.
const NoHead = 0

// CI's gate result on a head.
const (
	GateNone    = 0
	GatePending = 1
	GatePass    = 2
	GateFail    = 3
)

// Scope of the pull request.
const (
	ScopeOne  = 0
	ScopeMany = 1
)

// Who merged the pull request.
const (
	Nobody    = 0
	ByFactory = 1
	ByOther   = 2
)

// Why the issue's latest failure happened.
const (
	FailNone        = 0
	FailStopped     = 1
	FailLimit       = 2
	FailGate        = 3
	FailCI          = 4
	FailUnmergeable = 5
)

// Provenance and pending command for the current modeled failed draft.
const (
	OriginNone = 0
	OriginGate = 1
	OriginCI   = 2
)

const (
	IntentNone    = 0
	IntentWatch   = 1
	IntentRebuild = 2
	IntentAgain   = 3
)

// Closed rebuild reasons extend the existing rebuild outcome marker.
const (
	RebuiltClosedGate = 6
	RebuiltClosedCI   = 7
)

// MaxStops is how many builds of an issue may stop partway before the
// factory refuses another.
const MaxStops = 2

// Actor is someone who comments on the issue.
type Actor struct {
	ID     int
	Writer bool
	Bot    bool
}

// Director says whether a directs the factory: a person with write access,
// not a bot.
// @ decreases
// @ pure
func (a Actor) Director() bool {
	return a.Writer && !a.Bot
}

// Draft is a post the factory can make: questions, a proposal, stuck or
// unsupported. Open holds the questions it asks, NOpen how many, and P the
// proposal it makes.
type Draft struct {
	Kind  int
	Open  []bool
	NOpen int
	P     int
}

// Issue is what the factory knows of one issue. Open holds its open
// questions and NOpen how many. HeadGate is CI's result on the pull
// request's current head. RebuiltAfter is the failure a writer's retry last
// built the ratified proposal again after, FailNone once the issue is
// drafted again, someone pushes to its pull request or the base branch's
// lock moves: only the model's RebuildsOwnFailures and its witnesses read it.
type Issue struct {
	// ModeledProposal is configuration, not a bound. NoP keeps the ordinary
	// plan API; a modeled caller supplies its proposal identity before use.
	ModeledProposal int
	// Provenance is retired with this draft, including on someone else's merge.
	DraftOrigin  int
	GitHubClosed bool
	RetryIntent  int
	Kind         int
	Open         []bool
	NOpen        int
	Proposal     int
	Amends       int
	Base         int
	Ratified     int
	RatifiedBase int
	Head         int
	HeadGate     int
	PrLock       int
	Scope        int
	MergedBy     int
	MergedHead   int
	DirectedBy   int
	Stops        int
	Failure      int
	RebuiltAfter int
}

// NewIssue is an issue with no post yet, among the given number of questions.
// @ requires 0 <= questions
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == questions
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> !i.Open[j]
// @ ensures i.Kind == KindNone && i.NOpen == 0 && i.Proposal == NoP && i.Amends == NoP && i.Base == NoP
// @ ensures i.Ratified == NoP && i.RatifiedBase == NoP && i.Head == NoHead && i.HeadGate == GateNone
// @ ensures i.PrLock == NoP && i.Scope == ScopeOne && i.MergedBy == Nobody && i.MergedHead == NoHead
// @ ensures i.DirectedBy == NoActor && i.Stops == 0 && i.Failure == FailNone && i.RebuiltAfter == FailNone
// @ ensures i.ModeledProposal == NoP && i.DraftOrigin == OriginNone && !i.GitHubClosed && i.RetryIntent == IntentNone
func NewIssue(questions int) (i *Issue) {
	i = &Issue{
		Kind:         KindNone,
		Open:         make([]bool, questions),
		NOpen:        0,
		Proposal:     NoP,
		Amends:       NoP,
		Base:         NoP,
		Ratified:     NoP,
		RatifiedBase: NoP,
		Head:         NoHead,
		HeadGate:     GateNone,
		PrLock:       NoP,
		Scope:        ScopeOne,
		MergedBy:     Nobody,
		MergedHead:   NoHead,
		DirectedBy:   NoActor,
		Stops:        0,
		Failure:      FailNone,
		RebuiltAfter: FailNone,
	}
	return i
}

// postDraft makes draft d the issue's latest post, against the base branch's
// current lock, and forgets any pull request. The issue takes d's questions.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ requires len(d.Open) == len(i.Open)
// @ requires forall j int :: { &d.Open[j] } 0 <= j && j < len(d.Open) ==> acc(&d.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(d.Open[j])
// @ ensures i.Kind == d.Kind && i.NOpen == d.NOpen && i.Proposal == d.P
// @ ensures d.Kind == KindProposed ==> i.Amends == old(i.Base)
// @ ensures d.Kind != KindProposed ==> i.Amends == NoP
// @ ensures i.Ratified == NoP && i.RatifiedBase == NoP && i.Head == NoHead && i.HeadGate == GateNone
// @ ensures i.PrLock == NoP && i.Scope == ScopeOne && i.MergedBy == Nobody && i.MergedHead == NoHead
// @ ensures i.Failure == FailNone && i.RebuiltAfter == FailNone
// @ ensures i.Base == old(i.Base) && i.DirectedBy == old(i.DirectedBy) && i.Stops == old(i.Stops)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures !i.GitHubClosed && i.RetryIntent == IntentNone
// @ ensures i.DraftOrigin == OriginNone
func (i *Issue) postDraft(d Draft) {
	i.Kind = d.Kind
	i.Open = d.Open
	i.NOpen = d.NOpen
	i.Proposal = d.P
	if d.Kind == KindProposed {
		i.Amends = i.Base
	} else {
		i.Amends = NoP
	}
	i.Ratified = NoP
	i.RatifiedBase = NoP
	i.Head = NoHead
	i.HeadGate = GateNone
	i.PrLock = NoP
	i.Scope = ScopeOne
	i.MergedBy = Nobody
	i.MergedHead = NoHead
	i.Failure = FailNone
	i.RebuiltAfter = FailNone
	i.DraftOrigin = OriginNone
	i.GitHubClosed = false
	i.RetryIntent = IntentNone
}

// Solve takes the issue at a director's word and posts draft d. It runs when
// there's no post yet, the factory is stuck, the issue is unsupported, the
// pull request was closed, or a build stopped.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ requires len(d.Open) == len(i.Open)
// @ requires forall j int :: { &d.Open[j] } 0 <= j && j < len(d.Open) ==> acc(&d.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures ok == (a.Director() && (old(i.Kind) == KindNone || old(i.Kind) == KindStuck || old(i.Kind) == KindUnsupported || old(i.Kind) == KindClosed || (old(i.Kind) == KindFailed && old(i.Head) == NoHead)))
// @ ensures !ok ==> forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures !ok ==> i.Kind == old(i.Kind) && i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends)
// @ ensures !ok ==> i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate)
// @ ensures !ok ==> i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead)
// @ ensures !ok ==> i.DirectedBy == old(i.DirectedBy) && i.Failure == old(i.Failure) && i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures ok ==> forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(d.Open[j])
// @ ensures ok ==> i.Kind == d.Kind && i.NOpen == d.NOpen && i.Proposal == d.P && i.DirectedBy == a.ID
// @ ensures ok && d.Kind == KindProposed ==> i.Amends == old(i.Base)
// @ ensures ok && d.Kind != KindProposed ==> i.Amends == NoP
// @ ensures ok ==> i.Ratified == NoP && i.RatifiedBase == NoP && i.Head == NoHead && i.HeadGate == GateNone
// @ ensures ok ==> i.PrLock == NoP && i.Scope == ScopeOne && i.MergedBy == Nobody && i.MergedHead == NoHead
// @ ensures ok ==> i.Failure == FailNone && i.RebuiltAfter == FailNone
// @ ensures i.Base == old(i.Base) && i.Stops == old(i.Stops)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures ok ==> !i.GitHubClosed && i.RetryIntent == IntentNone
// @ ensures ok ==> i.DraftOrigin == OriginNone
// @ ensures !ok ==> i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) Solve(a Actor, d Draft) (ok bool) {
	if !a.Director() {
		return false
	}
	if !(i.Kind == KindNone || i.Kind == KindStuck || i.Kind == KindUnsupported || i.Kind == KindClosed || (i.Kind == KindFailed && i.Head == NoHead)) {
		return false
	}
	i.postDraft(d)
	i.DirectedBy = a.ID
	return true
}

// Revise posts draft d in place of the factory's latest post, at a
// director's word. It runs when the factory asked, proposed, got stuck or
// found the issue unsupported, the pull request was closed, or a build
// stopped.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ requires len(d.Open) == len(i.Open)
// @ requires forall j int :: { &d.Open[j] } 0 <= j && j < len(d.Open) ==> acc(&d.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures ok == (a.Director() && (old(i.Kind) == KindAsked || old(i.Kind) == KindProposed || old(i.Kind) == KindStuck || old(i.Kind) == KindUnsupported || old(i.Kind) == KindClosed || (old(i.Kind) == KindFailed && old(i.Head) == NoHead)))
// @ ensures !ok ==> forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures !ok ==> i.Kind == old(i.Kind) && i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends)
// @ ensures !ok ==> i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate)
// @ ensures !ok ==> i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead)
// @ ensures !ok ==> i.DirectedBy == old(i.DirectedBy) && i.Failure == old(i.Failure) && i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures ok ==> forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(d.Open[j])
// @ ensures ok ==> i.Kind == d.Kind && i.NOpen == d.NOpen && i.Proposal == d.P && i.DirectedBy == a.ID
// @ ensures ok && d.Kind == KindProposed ==> i.Amends == old(i.Base)
// @ ensures ok && d.Kind != KindProposed ==> i.Amends == NoP
// @ ensures ok ==> i.Ratified == NoP && i.RatifiedBase == NoP && i.Head == NoHead && i.HeadGate == GateNone
// @ ensures ok ==> i.PrLock == NoP && i.Scope == ScopeOne && i.MergedBy == Nobody && i.MergedHead == NoHead
// @ ensures ok ==> i.Failure == FailNone && i.RebuiltAfter == FailNone
// @ ensures i.Base == old(i.Base) && i.Stops == old(i.Stops)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures ok ==> !i.GitHubClosed && i.RetryIntent == IntentNone
// @ ensures ok ==> i.DraftOrigin == OriginNone
// @ ensures !ok ==> i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) Revise(a Actor, d Draft) (ok bool) {
	if !a.Director() {
		return false
	}
	if !(i.Kind == KindAsked || i.Kind == KindProposed || i.Kind == KindStuck || i.Kind == KindUnsupported || i.Kind == KindClosed || (i.Kind == KindFailed && i.Head == NoHead)) {
		return false
	}
	i.postDraft(d)
	i.DirectedBy = a.ID
	return true
}

// Choose answers open question q at a director's word. Answering the last
// open question posts draft d; otherwise d is unused.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ requires 0 <= q && q < len(i.Open)
// @ requires len(d.Open) == len(i.Open)
// @ requires forall j int :: { &d.Open[j] } 0 <= j && j < len(d.Open) ==> acc(&d.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures ok == (a.Director() && old(i.Kind) == KindAsked && old(i.Open[q]))
// @ ensures !ok ==> forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures !ok ==> i.Kind == old(i.Kind) && i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends)
// @ ensures !ok ==> i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate)
// @ ensures !ok ==> i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead)
// @ ensures !ok ==> i.DirectedBy == old(i.DirectedBy) && i.Failure == old(i.Failure) && i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures ok ==> i.DirectedBy == a.ID
// @ ensures ok && old(i.NOpen) > 1 ==> !i.Open[q] && i.NOpen == old(i.NOpen) - 1
// @ ensures ok && old(i.NOpen) > 1 ==> forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) && j != q ==> i.Open[j] == old(i.Open[j])
// @ ensures ok && old(i.NOpen) > 1 ==> i.Kind == old(i.Kind) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends)
// @ ensures ok && old(i.NOpen) > 1 ==> i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate)
// @ ensures ok && old(i.NOpen) > 1 ==> i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead)
// @ ensures ok && old(i.NOpen) > 1 ==> i.Failure == old(i.Failure) && i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures ok && old(i.NOpen) <= 1 ==> forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(d.Open[j])
// @ ensures ok && old(i.NOpen) <= 1 ==> i.Kind == d.Kind && i.NOpen == d.NOpen && i.Proposal == d.P
// @ ensures ok && old(i.NOpen) <= 1 && d.Kind == KindProposed ==> i.Amends == old(i.Base)
// @ ensures ok && old(i.NOpen) <= 1 && d.Kind != KindProposed ==> i.Amends == NoP
// @ ensures ok && old(i.NOpen) <= 1 ==> i.Ratified == NoP && i.RatifiedBase == NoP && i.Head == NoHead && i.HeadGate == GateNone
// @ ensures ok && old(i.NOpen) <= 1 ==> i.PrLock == NoP && i.Scope == ScopeOne && i.MergedBy == Nobody && i.MergedHead == NoHead
// @ ensures ok && old(i.NOpen) <= 1 ==> i.Failure == FailNone && i.RebuiltAfter == FailNone
// @ ensures i.Base == old(i.Base) && i.Stops == old(i.Stops)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures ok && old(i.NOpen) <= 1 ==> !i.GitHubClosed && i.RetryIntent == IntentNone
// @ ensures ok && old(i.NOpen) <= 1 ==> i.DraftOrigin == OriginNone
// @ ensures !ok || old(i.NOpen) > 1 ==> i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) Choose(a Actor, q int, d Draft) (ok bool) {
	if !a.Director() || i.Kind != KindAsked || !i.Open[q] {
		return false
	}
	if i.NOpen > 1 {
		i.Open[q] = false
		i.NOpen = i.NOpen - 1
	} else {
		i.postDraft(d)
	}
	i.DirectedBy = a.ID
	return true
}

// Ratify ratifies proposal p at a director's word. It runs only when p is
// the current proposal, no question is open, and the base branch still holds
// the lock p amends.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == (a.Director() && old(i.Kind) == KindProposed && old(i.NOpen) == 0 && p == old(i.Proposal) && old(i.Base) == old(i.Amends))
// @ ensures ok ==> i.Kind == KindRatified && i.Ratified == p && i.RatifiedBase == old(i.Base) && i.DirectedBy == a.ID
// @ ensures !ok ==> i.Kind == old(i.Kind) && i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.DirectedBy == old(i.DirectedBy)
// @ ensures i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends) && i.Base == old(i.Base)
// @ ensures i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate) && i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope)
// @ ensures i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead) && i.Stops == old(i.Stops) && i.Failure == old(i.Failure)
// @ ensures i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) Ratify(a Actor, p int) (ok bool) {
	if !a.Director() || i.Kind != KindProposed || i.NOpen != 0 || p != i.Proposal || i.Base != i.Amends {
		return false
	}
	i.Kind = KindRatified
	i.Ratified = p
	i.RatifiedBase = i.Base
	i.DirectedBy = a.ID
	return true
}

// Build builds the ratified proposal and opens a pull request at head h,
// unless builds have already stopped partway MaxStops times.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ requires h != NoHead
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == (old(i.Kind) == KindRatified && old(i.Stops) < MaxStops)
// @ ensures ok ==> i.Kind == KindPROpen && i.Head == h && i.HeadGate == GatePending && i.PrLock == old(i.Ratified) && i.Scope == ScopeOne
// @ ensures !ok ==> i.Kind == old(i.Kind) && i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate) && i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope)
// @ ensures i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends) && i.Base == old(i.Base)
// @ ensures i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead)
// @ ensures i.DirectedBy == old(i.DirectedBy) && i.Stops == old(i.Stops) && i.Failure == old(i.Failure)
// @ ensures i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures ok ==> !i.GitHubClosed && i.RetryIntent == IntentNone
// @ ensures ok ==> i.DraftOrigin == OriginNone
// @ ensures !ok ==> i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) Build(h int) (ok bool) {
	if i.Kind != KindRatified || i.Stops >= MaxStops {
		return false
	}
	i.Kind = KindPROpen
	i.Head = h
	i.HeadGate = GatePending
	i.PrLock = i.Ratified
	i.Scope = ScopeOne
	i.DraftOrigin = OriginNone
	i.GitHubClosed = false
	i.RetryIntent = IntentNone
	return true
}

// StopBuild records a build that started and stopped before it made a pull
// request.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == (old(i.Kind) == KindRatified && old(i.Stops) < MaxStops)
// @ ensures ok ==> i.Kind == KindFailed && i.Stops == old(i.Stops) + 1 && i.Failure == FailStopped
// @ ensures !ok ==> i.Kind == old(i.Kind) && i.Stops == old(i.Stops) && i.Failure == old(i.Failure)
// @ ensures i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends) && i.Base == old(i.Base)
// @ ensures i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate)
// @ ensures i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead)
// @ ensures i.DirectedBy == old(i.DirectedBy)
// @ ensures i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures ok ==> !i.GitHubClosed && i.RetryIntent == IntentNone
// @ ensures ok ==> i.DraftOrigin == OriginNone
// @ ensures !ok ==> i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) StopBuild() (ok bool) {
	if i.Kind != KindRatified || i.Stops >= MaxStops {
		return false
	}
	i.Kind = KindFailed
	i.Stops = i.Stops + 1
	i.Failure = FailStopped
	i.DraftOrigin = OriginNone
	i.GitHubClosed = false
	i.RetryIntent = IntentNone
	return true
}

// RefuseBuild refuses to start another build once MaxStops builds have
// stopped partway, and posts that the build failed.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == (old(i.Kind) == KindRatified && old(i.Stops) == MaxStops)
// @ ensures ok ==> i.Kind == KindFailed && i.Failure == FailLimit
// @ ensures !ok ==> i.Kind == old(i.Kind) && i.Failure == old(i.Failure)
// @ ensures i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends) && i.Base == old(i.Base)
// @ ensures i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate)
// @ ensures i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead)
// @ ensures i.DirectedBy == old(i.DirectedBy) && i.Stops == old(i.Stops)
// @ ensures i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures ok ==> !i.GitHubClosed && i.RetryIntent == IntentNone
// @ ensures ok ==> i.DraftOrigin == OriginNone
// @ ensures !ok ==> i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) RefuseBuild() (ok bool) {
	if i.Kind != KindRatified || i.Stops != MaxStops {
		return false
	}
	i.Kind = KindFailed
	i.Failure = FailLimit
	i.DraftOrigin = OriginNone
	i.GitHubClosed = false
	i.RetryIntent = IntentNone
	return true
}

// BuildFailsGate records a build whose code failed the gate in the factory's
// own run: it opens a draft pull request at head h and posts that the build
// failed.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ requires h != NoHead
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == (old(i.Kind) == KindRatified && old(i.Stops) < MaxStops)
// @ ensures ok ==> i.Kind == KindFailed && i.Head == h && i.HeadGate == GatePending && i.PrLock == old(i.Ratified) && i.Scope == ScopeOne
// @ ensures ok ==> i.Failure == FailGate
// @ ensures !ok ==> i.Kind == old(i.Kind) && i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate) && i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope)
// @ ensures !ok ==> i.Failure == old(i.Failure)
// @ ensures i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends) && i.Base == old(i.Base)
// @ ensures i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead)
// @ ensures i.DirectedBy == old(i.DirectedBy) && i.Stops == old(i.Stops)
// @ ensures i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures ok ==> !i.GitHubClosed && i.RetryIntent == IntentNone
// @ ensures ok && old(i.Ratified) == old(i.ModeledProposal) ==> i.DraftOrigin == OriginGate
// @ ensures ok && old(i.Ratified) != old(i.ModeledProposal) ==> i.DraftOrigin == OriginNone
// @ ensures !ok ==> i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) BuildFailsGate(h int) (ok bool) {
	if i.Kind != KindRatified || i.Stops >= MaxStops {
		return false
	}
	i.Kind = KindFailed
	i.Head = h
	i.HeadGate = GatePending
	i.PrLock = i.Ratified
	i.Scope = ScopeOne
	i.Failure = FailGate
	i.DraftOrigin = OriginNone
	if i.Ratified == i.ModeledProposal {
		i.DraftOrigin = OriginGate
	}
	i.GitHubClosed = false
	i.RetryIntent = IntentNone
	return true
}

// Push records someone pushing head h to the pull request, with lock l and
// scope sc.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ requires h != NoHead
// @ requires sc == ScopeOne || sc == ScopeMany
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == (!old(i.GitHubClosed) && (old(i.Kind) == KindPROpen || old(i.Kind) == KindFailed) && old(i.Head) != NoHead && h != old(i.Head))
// @ ensures ok ==> i.Head == h && i.HeadGate == GatePending && i.PrLock == l && i.Scope == sc
// @ ensures !ok ==> i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate) && i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope)
// @ ensures i.Kind == old(i.Kind) && i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends) && i.Base == old(i.Base)
// @ ensures i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead)
// @ ensures i.DirectedBy == old(i.DirectedBy) && i.Stops == old(i.Stops) && i.Failure == old(i.Failure)
// @ ensures ok ==> i.RebuiltAfter == FailNone
// @ ensures !ok ==> i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) Push(h int, l int, sc int) (ok bool) {
	if i.GitHubClosed {
		return false
	}
	if !(i.Kind == KindPROpen || i.Kind == KindFailed) || i.Head == NoHead || h == i.Head {
		return false
	}
	i.Head = h
	i.HeadGate = GatePending
	i.PrLock = l
	i.Scope = sc
	i.RebuiltAfter = FailNone
	return true
}

// CIGate records CI's gate result r, GatePass or GateFail, on the pull
// request's current head.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ requires r == GatePass || r == GateFail
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == (!old(i.GitHubClosed) && (old(i.Kind) == KindPROpen || old(i.Kind) == KindFailed) && old(i.Head) != NoHead && old(i.HeadGate) == GatePending)
// @ ensures ok ==> i.HeadGate == r
// @ ensures !ok ==> i.HeadGate == old(i.HeadGate)
// @ ensures i.Kind == old(i.Kind) && i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends) && i.Base == old(i.Base)
// @ ensures i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.Head == old(i.Head) && i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope)
// @ ensures i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead) && i.DirectedBy == old(i.DirectedBy)
// @ ensures i.Stops == old(i.Stops) && i.Failure == old(i.Failure)
// @ ensures i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) CIGate(r int) (ok bool) {
	if i.GitHubClosed {
		return false
	}
	if !(i.Kind == KindPROpen || i.Kind == KindFailed) || i.Head == NoHead || i.HeadGate != GatePending {
		return false
	}
	i.HeadGate = r
	return true
}

// NoticeFail posts that the pull request failed CI's gate.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == (!old(i.GitHubClosed) && old(i.Kind) == KindPROpen && old(i.HeadGate) == GateFail)
// @ ensures ok ==> i.Kind == KindFailed && i.Failure == FailCI
// @ ensures !ok ==> i.Kind == old(i.Kind) && i.Failure == old(i.Failure)
// @ ensures i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends) && i.Base == old(i.Base)
// @ ensures i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate)
// @ ensures i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead)
// @ ensures i.DirectedBy == old(i.DirectedBy) && i.Stops == old(i.Stops)
// @ ensures i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures ok && old(i.DraftOrigin) != OriginNone ==> i.DraftOrigin == OriginCI
// @ ensures !ok || old(i.DraftOrigin) == OriginNone ==> i.DraftOrigin == old(i.DraftOrigin)
// @ ensures i.GitHubClosed == old(i.GitHubClosed) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) NoticeFail() (ok bool) {
	if i.GitHubClosed {
		return false
	}
	if i.Kind != KindPROpen || i.HeadGate != GateFail {
		return false
	}
	i.Kind = KindFailed
	i.Failure = FailCI
	if i.DraftOrigin != OriginNone {
		i.DraftOrigin = OriginCI
	}
	return true
}

// NoticeUnmergeable posts that the pull request passed CI's gate but changes
// more than its one project or has a lock other than the ratified proposal.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == (!old(i.GitHubClosed) && old(i.Kind) == KindPROpen && old(i.HeadGate) == GatePass && (old(i.Scope) != ScopeOne || old(i.PrLock) != old(i.Ratified)))
// @ ensures ok ==> i.Kind == KindFailed && i.Failure == FailUnmergeable
// @ ensures !ok ==> i.Kind == old(i.Kind) && i.Failure == old(i.Failure)
// @ ensures i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends) && i.Base == old(i.Base)
// @ ensures i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate)
// @ ensures i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead)
// @ ensures i.DirectedBy == old(i.DirectedBy) && i.Stops == old(i.Stops)
// @ ensures i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) NoticeUnmergeable() (ok bool) {
	if i.GitHubClosed {
		return false
	}
	if i.Kind != KindPROpen || i.HeadGate != GatePass || (i.Scope == ScopeOne && i.PrLock == i.Ratified) {
		return false
	}
	i.Kind = KindFailed
	i.Failure = FailUnmergeable
	return true
}

// Retry reopens a failed pull request at a director's word, or builds a
// stopped build's ratified proposal again with the stop limit reset.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == (old(i.RetryIntent) == IntentNone && !old(i.GitHubClosed) && a.Director() && old(i.Kind) == KindFailed)
// @ ensures ok && old(i.Head) == NoHead ==> i.Kind == KindRatified && i.Stops == 0
// @ ensures ok && old(i.Head) != NoHead ==> i.Kind == KindPROpen && i.Stops == old(i.Stops)
// @ ensures ok ==> i.Failure == FailNone && i.DirectedBy == a.ID
// @ ensures !ok ==> i.Kind == old(i.Kind) && i.Stops == old(i.Stops) && i.Failure == old(i.Failure) && i.DirectedBy == old(i.DirectedBy)
// @ ensures i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends) && i.Base == old(i.Base)
// @ ensures i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate)
// @ ensures i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead)
// @ ensures ok && old(i.Head) == NoHead ==> i.RebuiltAfter == FailNone
// @ ensures !ok || old(i.Head) != NoHead ==> i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) Retry(a Actor) (ok bool) {
	if i.RetryIntent != IntentNone {
		return false
	}
	if i.GitHubClosed {
		return false
	}
	if !a.Director() || i.Kind != KindFailed {
		return false
	}
	if i.Head == NoHead {
		i.Kind = KindRatified
		i.Stops = 0
		i.RebuiltAfter = FailNone
	} else {
		i.Kind = KindPROpen
	}
	i.Failure = FailNone
	i.DirectedBy = a.ID
	return true
}

// Rebuild builds the ratified proposal again at a director's word, after the
// build failed its own gate in the factory's run and left a draft pull
// request. The ratification stands; the draft, its head and CI's result
// there are retired, so none of them stands for the next build, and the
// stops are counted afresh.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == (old(i.Ratified) != old(i.ModeledProposal) && a.Director() && old(i.Kind) == KindFailed && old(i.Failure) == FailGate && old(i.Head) != NoHead)
// @ ensures ok ==> i.Kind == KindRatified && i.DirectedBy == a.ID && i.Failure == FailNone && i.Stops == 0 && i.RebuiltAfter == FailGate
// @ ensures ok ==> i.Head == NoHead && i.HeadGate == GateNone && i.PrLock == NoP && i.Scope == ScopeOne && i.MergedBy == Nobody && i.MergedHead == NoHead
// @ ensures !ok ==> i.Kind == old(i.Kind) && i.DirectedBy == old(i.DirectedBy) && i.Failure == old(i.Failure) && i.Stops == old(i.Stops) && i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures !ok ==> i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate) && i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead)
// @ ensures i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends) && i.Base == old(i.Base)
// @ ensures i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures ok ==> !i.GitHubClosed && i.RetryIntent == IntentNone
// @ ensures ok ==> i.DraftOrigin == OriginNone
// @ ensures !ok ==> i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) Rebuild(a Actor) (ok bool) {
	if i.Ratified == i.ModeledProposal {
		return false
	}
	if !a.Director() || i.Kind != KindFailed || i.Failure != FailGate || i.Head == NoHead {
		return false
	}
	i.Kind = KindRatified
	i.DirectedBy = a.ID
	i.Failure = FailNone
	i.Stops = 0
	i.RebuiltAfter = FailGate
	i.Head = NoHead
	i.HeadGate = GateNone
	i.PrLock = NoP
	i.Scope = ScopeOne
	i.MergedBy = Nobody
	i.MergedHead = NoHead
	i.DraftOrigin = OriginNone
	i.GitHubClosed = false
	i.RetryIntent = IntentNone
	return true
}

// Merge merges the pull request, only when CI's gate passed on its current
// head, it changes only its one project, and its lock is the ratified
// proposal.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == (!old(i.GitHubClosed) && old(i.Kind) == KindPROpen && old(i.HeadGate) == GatePass && old(i.Scope) == ScopeOne && old(i.PrLock) == old(i.Ratified))
// @ ensures ok ==> i.Kind == KindMerged && i.MergedBy == ByFactory && i.MergedHead == old(i.Head) && i.Base == old(i.PrLock)
// @ ensures !ok ==> i.Kind == old(i.Kind) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead) && i.Base == old(i.Base)
// @ ensures i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends)
// @ ensures i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate)
// @ ensures i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope) && i.DirectedBy == old(i.DirectedBy)
// @ ensures i.Stops == old(i.Stops) && i.Failure == old(i.Failure)
// @ ensures i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures ok ==> !i.GitHubClosed && i.RetryIntent == IntentNone
// @ ensures ok ==> i.DraftOrigin == OriginNone
// @ ensures !ok ==> i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) Merge() (ok bool) {
	if i.GitHubClosed {
		return false
	}
	if i.Kind != KindPROpen || i.HeadGate != GatePass || i.Scope != ScopeOne || i.PrLock != i.Ratified {
		return false
	}
	i.Kind = KindMerged
	i.MergedBy = ByFactory
	i.MergedHead = i.Head
	i.Base = i.PrLock
	i.DraftOrigin = OriginNone
	i.GitHubClosed = false
	i.RetryIntent = IntentNone
	return true
}

// OthersMerge records someone else merging the pull request.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == ((old(i.Kind) == KindPROpen || old(i.Kind) == KindFailed) && old(i.Head) != NoHead)
// @ ensures ok ==> i.Kind == KindMerged && i.MergedBy == ByOther && i.MergedHead == old(i.Head) && i.Base == old(i.PrLock) && i.Failure == FailNone
// @ ensures !ok ==> i.Kind == old(i.Kind) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead) && i.Base == old(i.Base) && i.Failure == old(i.Failure)
// @ ensures i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends)
// @ ensures i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate)
// @ ensures i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope) && i.DirectedBy == old(i.DirectedBy) && i.Stops == old(i.Stops)
// @ ensures i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures ok ==> !i.GitHubClosed && i.RetryIntent == IntentNone
// @ ensures ok ==> i.DraftOrigin == OriginNone
// @ ensures !ok ==> i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) OthersMerge() (ok bool) {
	if !(i.Kind == KindPROpen || i.Kind == KindFailed) || i.Head == NoHead {
		return false
	}
	i.Failure = FailNone
	i.Kind = KindMerged
	i.MergedBy = ByOther
	i.MergedHead = i.Head
	i.Base = i.PrLock
	i.DraftOrigin = OriginNone
	i.GitHubClosed = false
	i.RetryIntent = IntentNone
	return true
}

// OthersClose records someone else closing the pull request.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == ((old(i.Kind) == KindPROpen || old(i.Kind) == KindFailed) && old(i.Head) != NoHead)
// @ ensures ok ==> i.Kind == KindClosed && i.Failure == FailNone
// @ ensures !ok ==> i.Kind == old(i.Kind) && i.Failure == old(i.Failure)
// @ ensures i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends) && i.Base == old(i.Base)
// @ ensures i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate)
// @ ensures i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead)
// @ ensures i.DirectedBy == old(i.DirectedBy) && i.Stops == old(i.Stops)
// @ ensures i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures ok ==> i.GitHubClosed == (old(i.DraftOrigin) != OriginNone)
// @ ensures !ok ==> i.GitHubClosed == old(i.GitHubClosed)
// @ ensures i.DraftOrigin == old(i.DraftOrigin) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) OthersClose() (ok bool) {
	if !(i.Kind == KindPROpen || i.Kind == KindFailed) || i.Head == NoHead {
		return false
	}
	i.Failure = FailNone
	i.Kind = KindClosed
	i.GitHubClosed = i.DraftOrigin != OriginNone
	return true
}

// BaseMoves records the base branch's lock changing elsewhere, to l.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == (l != old(i.Base))
// @ ensures ok ==> i.Base == l
// @ ensures !ok ==> i.Base == old(i.Base)
// @ ensures i.Kind == old(i.Kind) && i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends)
// @ ensures i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate)
// @ ensures i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead)
// @ ensures i.DirectedBy == old(i.DirectedBy) && i.Stops == old(i.Stops) && i.Failure == old(i.Failure)
// @ ensures ok ==> i.RebuiltAfter == FailNone
// @ ensures !ok ==> i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) BaseMoves(l int) (ok bool) {
	if l == i.Base {
		return false
	}
	i.Base = l
	i.RebuiltAfter = FailNone
	return true
}

// Finished holds once the pull request is merged: nothing changes.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ requires acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal) && acc(&i.Amends) && acc(&i.Base)
// @ ensures acc(&i.Ratified) && acc(&i.RatifiedBase) && acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops) && acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == (old(i.Kind) == KindMerged)
// @ ensures i.Kind == old(i.Kind) && i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends) && i.Base == old(i.Base)
// @ ensures i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate)
// @ ensures i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead)
// @ ensures i.DirectedBy == old(i.DirectedBy) && i.Stops == old(i.Stops) && i.Failure == old(i.Failure)
// @ ensures i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures i.ModeledProposal == old(i.ModeledProposal)
// @ ensures i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) Finished() (ok bool) {
	return i.Kind == KindMerged
}

// GitHubClosesDraft records GitHub's human close independently of the factory's
// close report. It never starts a build or upgrades a pending watch request.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal)
// @ requires acc(&i.Amends) && acc(&i.Base) && acc(&i.Ratified) && acc(&i.RatifiedBase)
// @ requires acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops)
// @ requires acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal)
// @ ensures acc(&i.Amends) && acc(&i.Base) && acc(&i.Ratified) && acc(&i.RatifiedBase)
// @ ensures acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops)
// @ ensures acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == ((old(i.Kind) == KindPROpen || old(i.Kind) == KindFailed) && old(i.DraftOrigin) != OriginNone && !old(i.GitHubClosed))
// @ ensures ok ==> i.GitHubClosed
// @ ensures i.ModeledProposal == old(i.ModeledProposal) && i.DraftOrigin == old(i.DraftOrigin) && i.RetryIntent == old(i.RetryIntent) && i.Kind == old(i.Kind)
// @ ensures i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends) && i.Base == old(i.Base)
// @ ensures i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate)
// @ ensures i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead)
// @ ensures i.DirectedBy == old(i.DirectedBy) && i.Stops == old(i.Stops) && i.Failure == old(i.Failure) && i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures !ok ==> i.GitHubClosed == old(i.GitHubClosed)
func (i *Issue) GitHubClosesDraft() (ok bool) {
	if (i.Kind != KindPROpen && i.Kind != KindFailed) || i.DraftOrigin == OriginNone || i.GitHubClosed {
		return false
	}
	i.GitHubClosed = true
	return true
}

// PostModeledRetry accepts a writer's retry for this eligible draft. The caller
// must deliver posting and GitHub-close events in their recorded order; a later
// factory close report does not change the command's original classification.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal)
// @ requires acc(&i.Amends) && acc(&i.Base) && acc(&i.Ratified) && acc(&i.RatifiedBase)
// @ requires acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops)
// @ requires acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal)
// @ ensures acc(&i.Amends) && acc(&i.Base) && acc(&i.Ratified) && acc(&i.RatifiedBase)
// @ ensures acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops)
// @ ensures acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == (a.Director() && old(i.DraftOrigin) != OriginNone && (old(i.Kind) == KindPROpen || old(i.Kind) == KindFailed || old(i.Kind) == KindClosed) && (old(i.RetryIntent) == IntentNone || old(i.RetryIntent) == IntentAgain))
// @ ensures ok ==> i.DirectedBy == a.ID
// @ ensures ok && old(i.GitHubClosed) ==> i.RetryIntent == IntentRebuild
// @ ensures ok && !old(i.GitHubClosed) ==> i.RetryIntent == IntentWatch
// @ ensures i.ModeledProposal == old(i.ModeledProposal) && i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.Kind == old(i.Kind)
// @ ensures i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends) && i.Base == old(i.Base)
// @ ensures i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate)
// @ ensures i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead)
// @ ensures i.Stops == old(i.Stops) && i.Failure == old(i.Failure) && i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures !ok ==> i.DirectedBy == old(i.DirectedBy) && i.RetryIntent == old(i.RetryIntent)
func (i *Issue) PostModeledRetry(a Actor) (ok bool) {
	if !a.Director() || i.DraftOrigin == OriginNone ||
		(i.Kind != KindPROpen && i.Kind != KindFailed && i.Kind != KindClosed) ||
		(i.RetryIntent != IntentNone && i.RetryIntent != IntentAgain) {
		return false
	}
	i.DirectedBy = a.ID
	if i.GitHubClosed {
		i.RetryIntent = IntentRebuild
	} else {
		i.RetryIntent = IntentWatch
	}
	return true
}

// AnswerModeledWatch watches the same open draft. If it has closed since the
// command was posted, the answer requires another retry and leaves it closed.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal)
// @ requires acc(&i.Amends) && acc(&i.Base) && acc(&i.Ratified) && acc(&i.RatifiedBase)
// @ requires acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops)
// @ requires acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal)
// @ ensures acc(&i.Amends) && acc(&i.Base) && acc(&i.Ratified) && acc(&i.RatifiedBase)
// @ ensures acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops)
// @ ensures acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == (old(i.RetryIntent) == IntentWatch && old(i.DraftOrigin) != OriginNone)
// @ ensures ok && old(i.GitHubClosed) ==> i.Kind == KindClosed && i.RetryIntent == IntentAgain
// @ ensures ok && !old(i.GitHubClosed) ==> i.Kind == KindPROpen && i.RetryIntent == IntentNone
// @ ensures ok ==> i.Failure == FailNone
// @ ensures i.ModeledProposal == old(i.ModeledProposal) && i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.NOpen == old(i.NOpen)
// @ ensures i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends) && i.Base == old(i.Base) && i.Ratified == old(i.Ratified)
// @ ensures i.RatifiedBase == old(i.RatifiedBase) && i.Head == old(i.Head) && i.HeadGate == old(i.HeadGate) && i.PrLock == old(i.PrLock)
// @ ensures i.Scope == old(i.Scope) && i.MergedBy == old(i.MergedBy) && i.MergedHead == old(i.MergedHead) && i.DirectedBy == old(i.DirectedBy)
// @ ensures i.Stops == old(i.Stops) && i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures !ok ==> i.Kind == old(i.Kind) && i.RetryIntent == old(i.RetryIntent) && i.Failure == old(i.Failure)
func (i *Issue) AnswerModeledWatch() (ok bool) {
	if i.RetryIntent != IntentWatch || i.DraftOrigin == OriginNone {
		return false
	}
	if i.GitHubClosed {
		i.Kind = KindClosed
		i.RetryIntent = IntentAgain
	} else {
		i.Kind = KindPROpen
		i.RetryIntent = IntentNone
	}
	i.Failure = FailNone
	return true
}

// RebuildClosedDraft consumes the pending post-close retry and retires its
// draft. Actor a authenticates the already accepted command's author; it is
// not a new retry. The proposal, ratification and amendment basis stand.
// @ requires acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ requires acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal)
// @ requires acc(&i.Amends) && acc(&i.Base) && acc(&i.Ratified) && acc(&i.RatifiedBase)
// @ requires acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ requires acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops)
// @ requires acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ requires forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures acc(&i.ModeledProposal) && acc(&i.DraftOrigin) && acc(&i.GitHubClosed) && acc(&i.RetryIntent)
// @ ensures acc(&i.Kind) && acc(&i.Open) && acc(&i.NOpen) && acc(&i.Proposal)
// @ ensures acc(&i.Amends) && acc(&i.Base) && acc(&i.Ratified) && acc(&i.RatifiedBase)
// @ ensures acc(&i.Head) && acc(&i.HeadGate) && acc(&i.PrLock) && acc(&i.Scope)
// @ ensures acc(&i.MergedBy) && acc(&i.MergedHead) && acc(&i.DirectedBy) && acc(&i.Stops)
// @ ensures acc(&i.Failure) && acc(&i.RebuiltAfter)
// @ ensures forall j int :: { &i.Open[j] } 0 <= j && j < len(i.Open) ==> acc(&i.Open[j])
// @ ensures len(i.Open) == old(len(i.Open))
// @ ensures forall j int :: { i.Open[j] } 0 <= j && j < len(i.Open) ==> i.Open[j] == old(i.Open[j])
// @ ensures ok == (a.Director() && a.ID == old(i.DirectedBy) && old(i.RetryIntent) == IntentRebuild && old(i.DraftOrigin) != OriginNone && old(i.GitHubClosed) && (old(i.Kind) == KindPROpen || old(i.Kind) == KindFailed || old(i.Kind) == KindClosed) && old(i.Ratified) == old(i.ModeledProposal) && old(i.Ratified) == old(i.Proposal) && old(i.MergedBy) == Nobody)
// @ ensures ok ==> i.Kind == KindRatified && i.Failure == FailNone && i.Stops == 0
// @ ensures ok && old(i.DraftOrigin) == OriginCI ==> i.RebuiltAfter == RebuiltClosedCI
// @ ensures ok && old(i.DraftOrigin) != OriginCI ==> i.RebuiltAfter == RebuiltClosedGate
// @ ensures ok ==> i.DraftOrigin == OriginNone && !i.GitHubClosed && i.RetryIntent == IntentNone
// @ ensures ok ==> i.Head == NoHead && i.HeadGate == GateNone && i.PrLock == NoP && i.Scope == ScopeOne && i.MergedBy == Nobody && i.MergedHead == NoHead
// @ ensures i.ModeledProposal == old(i.ModeledProposal) && i.NOpen == old(i.NOpen) && i.Proposal == old(i.Proposal) && i.Amends == old(i.Amends)
// @ ensures i.Base == old(i.Base) && i.Ratified == old(i.Ratified) && i.RatifiedBase == old(i.RatifiedBase) && i.DirectedBy == old(i.DirectedBy)
// @ ensures !ok ==> i.Kind == old(i.Kind) && i.Failure == old(i.Failure) && i.Stops == old(i.Stops) && i.RebuiltAfter == old(i.RebuiltAfter)
// @ ensures !ok ==> i.DraftOrigin == old(i.DraftOrigin) && i.GitHubClosed == old(i.GitHubClosed) && i.RetryIntent == old(i.RetryIntent) && i.Head == old(i.Head)
// @ ensures !ok ==> i.HeadGate == old(i.HeadGate) && i.PrLock == old(i.PrLock) && i.Scope == old(i.Scope) && i.MergedBy == old(i.MergedBy)
// @ ensures !ok ==> i.MergedHead == old(i.MergedHead)
func (i *Issue) RebuildClosedDraft(a Actor) (ok bool) {
	if !a.Director() || a.ID != i.DirectedBy || i.RetryIntent != IntentRebuild ||
		i.DraftOrigin == OriginNone || !i.GitHubClosed ||
		(i.Kind != KindPROpen && i.Kind != KindFailed && i.Kind != KindClosed) ||
		i.Ratified != i.ModeledProposal || i.Ratified != i.Proposal || i.MergedBy != Nobody {
		return false
	}
	i.Kind = KindRatified
	i.Failure = FailNone
	i.Stops = 0
	if i.DraftOrigin == OriginCI {
		i.RebuiltAfter = RebuiltClosedCI
	} else {
		i.RebuiltAfter = RebuiltClosedGate
	}
	i.DraftOrigin = OriginNone
	i.GitHubClosed = false
	i.RetryIntent = IntentNone
	i.Head = NoHead
	i.HeadGate = GateNone
	i.PrLock = NoP
	i.Scope = ScopeOne
	i.MergedBy = Nobody
	i.MergedHead = NoHead
	return true
}
