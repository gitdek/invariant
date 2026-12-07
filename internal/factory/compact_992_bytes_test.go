package factory

import (
	"context"
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/statechart"
)

// #992 gave a known-bug path a row in a compact comment, and let an
// amendment leave TLA+ to its saved record when it didn't fit. Neither
// changes a comment that has no known-bug path and fits. Each digest here
// is of a comment's visible text as the factory published it before #992,
// with each commit and saved-record digest, which differ from run to run,
// replaced by the same word.
var bytes992 = map[string]string{
	"compact amendment":  "788c06f8490cff67e815dfbbb3e24e2277b8382fb30ed4c1badadacc2e3caf2b",
	"compact proposal":   "655aee1038e44049fe86ce240e6c0c066c072299655322d0f291e28777ddb40b",
	"compact question":   "41acbb8923288da9d9789a343f8b48ba92cc0a537999952b7bd0459914bce5eb",
	"complete amendment": "d06b5e9c81efac93e0ca6a25ec662aa68cfcd249d1d0049a36686f751d192ee6",
	"complete proposal":  "00024f9863144cc6f18f19a1e869c0291641dbe0ca70141ed841e2268de72f12",
	"complete question":  "0b8e2bd85e9c68dead6c30973cef60b98bfcb1d1ee35bed0224f4c1eec6628f4",
}

var hex992 = regexp.MustCompile(`\b[0-9a-f]{40}([0-9a-f]{24})?\b`)

// visible992 is a post's visible text, with what differs from run to run
// replaced.
func visible992(body string) string {
	return hex992.ReplaceAllString(reader603Visible(body), "HEX")
}

// pathless992 says whether a draft has no known-bug path anywhere a comment
// shows one.
func pathless992(p *formalize.Proposal) bool {
	reader := func(r *formalize.Reader) bool {
		if r == nil {
			return true
		}
		if len(r.Chart.BugPaths()) > 0 || r.Limitation != nil && len(r.Limitation.BugPaths) > 0 {
			return false
		}
		if c := r.Comparison; c != nil {
			for _, s := range []statechart.ComparisonSnapshot{c.Baseline, c.Candidate} {
				if len(s.Chart.BugPaths()) > 0 || s.Limitation != nil && len(s.Limitation.BugPaths) > 0 {
					return false
				}
			}
		}
		return true
	}
	for _, f := range p.Forks {
		for _, o := range f.Options {
			if o.Preview != nil && o.Preview.Model != nil && !reader(o.Preview.Model.Reader) {
				return false
			}
		}
	}
	return reader(p.Reader)
}

func TestCompact992CommentsWithNoKnownBugPathKeepTheirBytes(t *testing.T) {
	tc, _ := reader603Tools(t)
	got := map[string]string{}
	publish := func(name, kind, label, project string, form Formalizer, r *rig) {
		t.Helper()
		if r == nil {
			r = compact911Rig(t)
		}
		r.f.Formalizer = form
		body := "/invariant solve"
		if project != "" {
			body = "Project: " + project + "\n" + body
		}
		r.gh.open(992, "gitdek", "Keep the bytes", body)
		r.poll()
		post := r.expect(992, kind, label)
		_, res, _, _ := compact911Hydrate(t, r, 992, post.Comment.Body)
		if !pathless992(res.Proposal) {
			t.Fatalf("the %s fixture has a known-bug path", name)
		}
		got[name] = visible992(post.Comment.Body)
	}
	// A compact amendment, as #911's review publishes it.
	old := compact911Buffer(t, formalize.Request{}, false).Proposal
	r := compact911Rig(t)
	dir, work := "examples/buffer", t.TempDir()
	git(t, work, "clone", "--quiet", r.origin, ".")
	if err := old.Write(filepath.Join(work, dir), "original", &project.Ratification{Issue: 571, By: "gitdek", Proposal: old.Hash}); err != nil {
		t.Fatal(err)
	}
	git(t, work, "add", "-A")
	git(t, work, "-c", "user.name=Seed", "-c", "user.email=seed@example.com", "commit", "--quiet", "-m", "seed every statement kind")
	git(t, work, "push", "--quiet", "origin", "HEAD:main")
	var amended *formalize.Result
	publish("compact amendment", KindProposal, LabelProposal, dir, reader603Formalizer{run: func(_ context.Context, q formalize.Request, _ string) (*formalize.Result, error) {
		amended = compact911Buffer(t, q, true)
		return amended, nil
	}}, r)
	// A compact proposal and a compact question, as #911's review has them.
	publish("compact proposal", KindProposal, LabelProposal, "", &markerCapacityFormalizer{result: compact911Check(t, tc, "incompressible", formalize.CheckContext{})}, nil)
	var question *formalize.Proposal
	publish("compact question", KindForks, LabelAsking, "", reader603Formalizer{run: func(_ context.Context, q formalize.Request, _ string) (*formalize.Result, error) {
		question = review911Question(t, tc, q.CheckContext())
		return &formalize.Result{Proposal: question}, nil
	}}, nil)

	// The same drafts, complete.
	p := amended.Proposal
	got["complete amendment"] = visible992(amendmentComment(p, amended.Report, amended.Changes, Marker{Kind: KindProposal, Proposal: p, Agent: "claude-code"}))
	fresh := compact911Buffer(t, formalize.Request{}, false)
	got["complete proposal"] = visible992(proposalComment(fresh.Proposal, fresh.Report, Marker{Kind: KindProposal, Proposal: fresh.Proposal, Agent: "claude-code"}))
	got["complete question"] = visible992(previewForksComment(question.Forks, Marker{Kind: KindForks, Forks: question.Forks, Proposal: question, Agent: "claude-code"}))

	for name, want := range bytes992 {
		sum := fmt.Sprintf("%x", sha256.Sum256([]byte(got[name])))
		if sum != want {
			t.Errorf("the %s has other bytes than it had before #992: sha256 %s, want %s:\n%s", name, sum, want, got[name])
		}
	}
	if strings.Contains(strings.Join([]string{got["compact amendment"], got["compact proposal"], got["compact question"]}, ""), "known-bug path") {
		t.Error("a comment with no known-bug path speaks of one")
	}
}
