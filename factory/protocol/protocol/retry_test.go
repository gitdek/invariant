// +gobra

package protocol

import (
	"reflect"
	"testing"
)

// Use identities and a question capacity unrelated to the exploration bounds.
func failedModeledDraft(t *testing.T) (*Issue, Actor) {
	t.Helper()
	i := NewIssue(7)
	i.ModeledProposal = 2053
	a := Actor{ID: 17, Writer: true}
	if !i.BaseMoves(2039) || !i.Solve(a, Draft{Kind: KindProposed, Open: make([]bool, 7), P: 2053}) ||
		!i.Ratify(a, 2053) || !i.BuildFailsGate(4093) {
		t.Fatal("could not create modeled failed draft")
	}
	return i, a
}

func TestClosedDraftRetryOutcomes(t *testing.T) {
	for _, ciFailure := range []bool{false, true} {
		for _, reportedClose := range []bool{false, true} {
			for _, outcome := range []string{"merge", "fail", "stop"} {
				t.Run(outcome, func(t *testing.T) {
					i, a := failedModeledDraft(t)
					if ciFailure {
						if !i.PostModeledRetry(a) || !i.AnswerModeledWatch() || !i.CIGate(GateFail) || !i.NoticeFail() {
							t.Fatal("watch and CI failure refused")
						}
					}
					// Dirty every replaceable part of the draft's evidence.
					if !i.Push(4099, 2027, ScopeMany) || !i.CIGate(GateFail) || !i.GitHubClosesDraft() {
						t.Fatal("could not close draft")
					}
					if reportedClose && !i.OthersClose() {
						t.Fatal("close report refused")
					}
					if i.RebuildClosedDraft(a) || i.Kind == KindRatified {
						t.Fatal("close alone authorized rebuild")
					}
					i.Stops = MaxStops
					if !i.PostModeledRetry(a) || i.RetryIntent != IntentRebuild || !i.RebuildClosedDraft(a) {
						t.Fatal("post-close retry refused")
					}
					if i.Kind != KindRatified || i.Proposal != 2053 || i.Ratified != 2053 || i.RatifiedBase != 2039 || i.Amends != 2039 || i.Stops != 0 ||
						i.Head != NoHead || i.HeadGate != GateNone || i.PrLock != NoP || i.Scope != ScopeOne || i.MergedBy != Nobody || i.MergedHead != NoHead ||
						i.DraftOrigin != OriginNone || i.GitHubClosed || i.RetryIntent != IntentNone {
						t.Fatalf("replacement did not start clean with the same ratification: %+v", i)
					}
					switch outcome {
					case "merge":
						if !i.Build(4111) || !i.CIGate(GatePass) || !i.Merge() {
							t.Fatal("replacement did not merge")
						}
					case "fail":
						if !i.BuildFailsGate(4111) || i.DraftOrigin != OriginGate || i.RetryIntent != IntentNone {
							t.Fatal("replacement failed draft retained old authority")
						}
					case "stop":
						if !i.StopBuild() || i.Head != NoHead {
							t.Fatal("replacement did not stop cleanly")
						}
					}
				})
			}
		}
	}
}

func TestPendingWatchNeedsAnotherRetry(t *testing.T) {
	i, a := failedModeledDraft(t)
	if !i.PostModeledRetry(a) || i.RetryIntent != IntentWatch || !i.GitHubClosesDraft() || i.RetryIntent != IntentWatch {
		t.Fatal("close changed posting-time intent")
	}
	if i.RebuildClosedDraft(a) || i.Retry(a) || !i.AnswerModeledWatch() || i.Kind != KindClosed || i.RetryIntent != IntentAgain || i.Head != 4093 {
		t.Fatal("pending watch was not answered closed with another retry required")
	}
	if i.RebuildClosedDraft(a) || !i.PostModeledRetry(a) || !i.RebuildClosedDraft(a) {
		t.Fatal("only the later retry should rebuild")
	}
}

func TestModeledRetryRefusalsAndRetirement(t *testing.T) {
	i, a := failedModeledDraft(t)
	before := *i
	for _, unauthorized := range []Actor{{ID: 18}, {ID: 19, Writer: true, Bot: true}} {
		if i.PostModeledRetry(unauthorized) || !reflect.DeepEqual(*i, before) {
			t.Fatal("unauthorized retry changed the issue")
		}
	}
	if i.Rebuild(a) || i.RebuildClosedDraft(a) || !reflect.DeepEqual(*i, before) {
		t.Fatal("open modeled draft was rebuilt")
	}
	if !i.GitHubClosesDraft() || !i.PostModeledRetry(a) {
		t.Fatal("retry setup refused")
	}
	before = *i
	if i.RebuildClosedDraft(Actor{ID: 20, Writer: true}) || !reflect.DeepEqual(*i, before) {
		t.Fatal("retry accepted with the wrong author")
	}
	if !i.OthersMerge() || i.DraftOrigin != OriginNone || i.GitHubClosed || i.RetryIntent != IntentNone || i.RebuildClosedDraft(a) {
		t.Fatal("someone else's merge left rebuild authority")
	}
	i, a = failedModeledDraft(t)
	if !i.OthersClose() || !i.PostModeledRetry(a) || !i.Revise(a, Draft{Kind: KindProposed, Open: make([]bool, 7), P: 2063}) ||
		i.DraftOrigin != OriginNone || i.GitHubClosed || i.RetryIntent != IntentNone || i.RebuildClosedDraft(a) {
		t.Fatal("new proposal retained the previous draft's retry")
	}
	i, a = failedModeledDraft(t)
	if !i.Retry(a) || !i.CIGate(GatePass) || !i.Merge() || i.DraftOrigin != OriginNone || i.GitHubClosed || i.RetryIntent != IntentNone {
		t.Fatal("ordinary watch and merge did not retire provenance")
	}
}

func TestOrdinaryPlanRebuildStillWorks(t *testing.T) {
	i := NewIssue(0)
	a := Actor{ID: 17, Writer: true}
	if !i.Solve(a, Draft{Kind: KindProposed, P: 1}) || !i.Ratify(a, 1) || !i.BuildFailsGate(4093) || !i.Rebuild(a) || !i.Build(4099) {
		t.Fatal("ordinary plan Rebuild API changed")
	}
	if !i.CIGate(GateFail) || !i.NoticeFail() || i.Rebuild(a) {
		t.Fatal("CI failure authorized plan rebuild")
	}
	if !i.OthersClose() || i.PostModeledRetry(a) || i.RebuildClosedDraft(a) {
		t.Fatal("unrelated closure authorized modeled rebuild")
	}
}

func TestGroupedOutcomes(t *testing.T) {
	// Solve-to-stuck can succeed without changing a state that is already stuck.
	// Other leaves refuse there; those refusals must not add duplicate outcomes.
	s := Init()
	s.Kind, s.DirectedBy = KindStuck, ByAlice
	seen := map[State]bool{}
	ordinarySelf, wait := false, false
	Try(s, func(step string, args []any, next State) {
		if len(args) != 0 {
			t.Fatal("group has leaf arguments")
		}
		switch step {
		case "OrdinaryStep":
			if seen[next] {
				t.Fatal("duplicate group outcome")
			}
			seen[next] = true
			ordinarySelf = ordinarySelf || next == s
		case "Wait":
			wait = next == s
		default:
			t.Fatalf("unexpected leaf or removed group: %s", step)
		}
	})
	if !ordinarySelf || !wait {
		t.Fatal("lost a successful self-loop")
	}
}
