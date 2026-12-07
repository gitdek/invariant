package factory

import (
	"errors"
	"math"
	"strings"
	"testing"
)

// Once synthesis passed, reviewer provider exhaustion preserves the result
// and spend in a held draft. Revise still requires closing it first (#933).
func TestAProviderStoppedReviewKeepsTheBuild(t *testing.T) {
	r := newRig(t)
	const last = "claude stopped: error_during_execution: API Error: 529 overloaded_error (attempt 4)"
	r.build.review = "The review didn't finish: " + last
	r.f.Builder = providerFailedBuilder{fakeBuilder: r.build,
		err: errors.New("the review's run failed: the review: claude-code provider unavailable after 4 attempts: " + last)}
	ratified(t, r)
	p := r.expect(1, KindFailed, LabelHumanReview)
	if p.Marker.Failure != FailGate || p.Marker.PR == 0 || p.Marker.Agent != "claude-code" || math.Abs(p.Marker.Spend-0.30) > 1e-9 {
		t.Errorf("marker = %+v; want a held draft, with the build's agent and $0.30 spend", p.Marker)
	}
	if !strings.Contains(p.Comment.Body, last) || !strings.Contains(p.Comment.Body, "without rebuilding") {
		t.Errorf("the post:\n%s", p.Comment.Body)
	}
	for _, post := range r.gh.posts(1) {
		if post.Marker.Kind != KindRatified {
			continue
		}
		step := buildStepName(post)
		state, commit, err := r.f.Repo.Run(t.Context(), 1, step)
		if err != nil || state != RunDone {
			t.Fatalf("the build's run is %v, %v; want its saved result", state, err)
		}
		var saved builtResult
		if err := r.f.loadResult(t.Context(), commit, &saved); err != nil {
			t.Fatal(err)
		}
		if saved.Result == nil || !reviewHeld(saved.Result) || !strings.Contains(saved.Result.Review.Text, last) || !saved.Result.Final.Passed {
			t.Fatalf("the saved result lost the hold or passing gate: %+v", saved)
		}
	}
	r.gh.say(1, "gitdek", "/invariant revise")
	r.poll()
	r.expect(1, KindNote, LabelHumanReview)
	pr := r.gh.prs[p.Marker.PR]
	if pr == nil || !pr.Draft {
		t.Fatalf("the held draft is missing: %+v", pr)
	}
	pr.State = "closed"
	r.poll()
	r.expect(1, KindClosed)
	r.gh.say(1, "gitdek", "/invariant revise")
	r.poll()
	r.expect(1, KindProposal, LabelProposal)
	if len(r.gh.prs) != 1 || len(r.gh.merged) != 0 || len(r.build.built) != 1 {
		t.Errorf("pull requests = %v, merged = %v, builds = %v; want only the original draft", r.gh.prs, r.gh.merged, r.build.built)
	}
}
