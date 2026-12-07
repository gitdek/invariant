package factory

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/gitdek/invariant/internal/github"
	"github.com/gitdek/invariant/internal/plumbing"
	"github.com/gitdek/invariant/internal/synth"
	"github.com/gitdek/invariant/internal/verify"
)

func assertPullRequestBudget(t *testing.T, body string) {
	t.Helper()
	if !utf8.ValidString(body) || utf8.RuneCountInString(body) > 65535 {
		t.Fatalf("invalid pull request body: valid UTF-8=%v, characters=%d", utf8.ValidString(body), utf8.RuneCountInString(body))
	}
	for _, tag := range []string{"details", "pre"} {
		if strings.Count(body, "<"+tag+">") != strings.Count(body, "</"+tag+">") {
			t.Errorf("unbalanced %s in shortened body", tag)
		}
	}
}

func TestPullRequestBudgetCompetingDetail(t *testing.T) {
	// Facts leave too little room for either of the already capped sections.
	// All three prose sections must shorten, including their Markdown wrappers.
	m := Marker{Project: strings.Repeat("p", 63500), Replaces: 12}
	res := &plumbing.BuildResult{
		Summary: strings.Repeat("Summary <details>界 & `quoted` ", 1000),
		Review:  strings.Repeat("Review <pre>界 & `quoted` ", 1000),
		Fallback: &synth.Fallback{
			Effort: "high", Why: strings.Repeat("Diagnostic <details>界 & `quoted` ", 5000),
		},
	}
	body := planPullRequestBodyWithEvidence(Thread{Issue: github.Issue{Number: 7}}, m, res, nil, strings.Repeat("a", 40))
	assertPullRequestBudget(t, body)
	for _, want := range []string{
		"Closes #7.\n\n", "- **Plan:** `" + m.Project + "`",
		"It replaces #12", "at `high` effort (D-0125).",
		"Fallback diagnostic detail shortened", "Run summary detail shortened", "Review detail shortened",
		"result.json", strings.Repeat("a", 40),
	} {
		if !strings.Contains(body, want) {
			t.Errorf("shortened body lacks %q", runePrefix(want, 100))
		}
	}
	if strings.Contains(body, "<details>") || !strings.Contains(body, "&lt;") {
		t.Error("prose excerpts must escape markup before fitting the budget")
	}
}

func TestModeledPullRequestBudgetCompetingReceiptAndDiagnostic(t *testing.T) {
	res := &synth.Result{
		Final: &verify.Report{Passed: false, Pins: []verify.Pin{{Says: strings.Repeat("receipt detail ", 8000)}}},
		Review: &synth.Review{
			Text: "Review starts here. Findings still need a person.",
		},
		Fallback: &synth.Fallback{Effort: "high", Why: strings.Repeat("診断<&> ", 20000)},
	}
	body := pullRequestBodyWithEvidence(Thread{Issue: github.Issue{Number: 7}}, Marker{Project: "example"}, res, nil, nil, strings.Repeat("b", 40))
	assertPullRequestBudget(t, body)
	for _, want := range []string{
		"Receipt detail shortened", "Fallback diagnostic detail shortened", "Review starts here.",
		"This build stays a draft for a person", "the final gate failed", "gate/receipt.md", strings.Repeat("b", 40),
	} {
		if !strings.Contains(body, want) {
			t.Errorf("shortened body lacks %q", want)
		}
	}
	if strings.Index(body, "Review starts here.") > strings.Index(body, "- **Project:**") {
		t.Error("held review moved below the build facts")
	}
}

func TestPullRequestCapsKeepUTF8(t *testing.T) {
	// The 6,000-byte cap falls inside a multibyte character without a newline.
	text := "x" + strings.Repeat("界", 3000)
	thread := Thread{Issue: github.Issue{Number: 7}}
	modeled := pullRequestBody(thread, Marker{}, &synth.Result{Review: &synth.Review{Text: text}}, nil, nil)
	planned := planPullRequestBody(thread, Marker{}, &plumbing.BuildResult{Summary: text, Review: text}, nil)
	for _, body := range []string{modeled, planned} {
		assertPullRequestBudget(t, body)
		if strings.ContainsRune(body, utf8.RuneError) || !strings.Contains(body, "the rest is in the build's log") {
			t.Error("the existing cap must cut at a rune boundary and retain its notice")
		}
	}
}

func TestPullRequestIndispensableFactsCannotBeClipped(t *testing.T) {
	thread := Thread{Issue: github.Issue{Number: 7}}
	path := "outside/" + strings.Repeat("界", 65535)
	for _, body := range []string{
		pullRequestBody(thread, Marker{}, &synth.Result{Tampered: []string{path}}, nil, nil),
		planPullRequestBody(thread, Marker{}, &plumbing.BuildResult{Changes: plumbing.Changes{Outside: []string{path}}}, nil),
	} {
		if !strings.Contains(body, path) {
			t.Error("an indispensable path was clipped")
		}
		if err := checkPullRequestBody(body); err == nil || !strings.Contains(err.Error(), "indispensable") {
			t.Errorf("unpublishable body must be refused locally: %v", err)
		}
	}
}

func TestFakePullRequestBodyLimit(t *testing.T) {
	r := newRig(t)
	fitting := strings.Repeat("界", 65535)
	pr, err := r.gh.CreatePullRequest(t.Context(), github.NewPullRequest{Head: "main", Base: "main", Body: fitting})
	if err != nil {
		t.Fatalf("fake refused a fitting Unicode body: %v", err)
	}
	for _, body := range []string{fitting + "a", "bad UTF-8: \xff"} {
		if _, err := r.gh.CreatePullRequest(t.Context(), github.NewPullRequest{Head: "main", Base: "main", Body: body}); err == nil {
			t.Error("fake accepted an invalid creation")
		}
		if _, err := r.gh.DescribePullRequest(t.Context(), pr.Number, body); err == nil {
			t.Error("fake accepted an invalid description update")
		}
		if len(r.gh.prs) != 1 || r.gh.prBody(pr.Number) != fitting {
			t.Error("refused request changed the fake's pull requests")
		}
	}
	if _, err := r.gh.DescribePullRequest(t.Context(), pr.Number, fitting); err != nil {
		t.Fatalf("fake refused a fitting description update: %v", err)
	}
}
