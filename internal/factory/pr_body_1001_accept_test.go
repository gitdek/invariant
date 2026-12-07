package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/gitdek/invariant/internal/github"
	"github.com/gitdek/invariant/internal/plumbing"
	"github.com/gitdek/invariant/internal/receipt"
	"github.com/gitdek/invariant/internal/synth"
	"github.com/gitdek/invariant/internal/verify"
)

const bodyCeiling1001 = 65536

func boundedBody1001(t *testing.T, body string, issue int) {
	t.Helper()
	if !utf8.ValidString(body) {
		t.Error("pull request body is not valid UTF-8")
	}
	if n := utf8.RuneCountInString(body); n >= bodyCeiling1001 {
		t.Errorf("pull request body has %d characters; want fewer than %d", n, bodyCeiling1001)
	}
	if !strings.HasPrefix(body, fmt.Sprintf("Closes #%d.\n\n", issue)) {
		t.Error("pull request lost its whole leading closing line")
	}
	for _, tag := range []string{"details", "pre"} {
		if strings.Count(body, "<"+tag+">") != strings.Count(body, "</"+tag+">") {
			t.Errorf("shortening left an unclosed %s block", tag)
		}
	}
}

func containsBody1001(t *testing.T, body string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(body, want) {
			t.Errorf("pull request body lacks %q", want)
		}
	}
}

func shortened1001(t *testing.T, body, section string) {
	t.Helper()
	lower := strings.ToLower(body)
	if !strings.Contains(lower, strings.ToLower(section)) ||
		!(strings.Contains(lower, "shorten") || strings.Contains(lower, "omitt") || strings.Contains(lower, "left out") || strings.Contains(lower, "truncat")) {
		t.Errorf("body must say which detail was shortened (%s)", section)
	}
	if !strings.Contains(lower, "github") || !strings.Contains(lower, "limit") {
		t.Error("shortening notice must explain GitHub's length limit")
	}
}

func report1001(detail string) *verify.Report {
	return &verify.Report{
		Project: "body budget", Passed: true, Assurance: "unchecked",
		Design: verify.Design{Passed: true, Outcome: "passed"},
		Build:  verify.Build{Passed: true},
		Pins:   []verify.Pin{{Name: "EveryState", Kind: "invariant", Says: detail, Match: true}},
	}
}

func TestModeledPullRequestBodyBudget1001(t *testing.T) {
	thread := Thread{Issue: github.Issue{Number: 1001}}
	marker := Marker{Project: "examples/budget", Hash: "sha256:123456789abc"}
	result := &synth.Result{
		Final: report1001(""), Usage: synth.Usage{Backend: "fixture", Turns: 3},
		GateRuns: []synth.GateRun{{Run: 2, Passed: true}},
	}
	// This is the established small-body format. Receipt rendering remains
	// the receipt package's responsibility, independently of this budget.
	prefix := "Closes #1001.\n\n" +
		"◉ Written by Invariant for #1001, against the statements ratified there.\n\n" +
		"- **Project:** `examples/budget`\n- **Ratified proposal:** `sha256:123456789abc`\n" +
		"- **Synthesis:** fixture, 3 turns, the gate passed on run 2\n\n"
	for _, target := range []int{0, bodyCeiling1001 - 1, bodyCeiling1001} {
		result.Final = report1001("")
		if target > 0 {
			n := target - utf8.RuneCountInString(prefix+receipt.Markdown(result.Final))
			if n <= 0 {
				t.Fatal("boundary fixture has no room for receipt detail")
			}
			result.Final.Pins[0].Says = strings.Repeat("界", n)
		}
		want := prefix + receipt.Markdown(result.Final)
		body := pullRequestBody(thread, marker, result, nil, nil)
		boundedBody1001(t, body, 1001)
		if target < bodyCeiling1001 {
			if body != want {
				t.Errorf("a fitting body changed (target %d characters)", target)
			}
		} else {
			shortened1001(t, body, "receipt")
			containsBody1001(t, body, "gate/receipt.md", "result.json")
		}
	}

	for _, held := range []bool{false, true} {
		for _, passed := range []bool{false, true} {
			t.Run(fmt.Sprintf("held=%v/passed=%v", held, passed), func(t *testing.T) {
				res := &synth.Result{
					Final:    report1001(strings.Repeat("Complete receipt detail. ", 4000)),
					Usage:    synth.Usage{Backend: "fixture", Turns: 7},
					GateRuns: []synth.GateRun{{Run: 1, Passed: true}, {Run: 2, Passed: passed}},
					Tampered: []string{"ratified.lock", "Budget.tla"},
					Review:   &synth.Review{Approved: !held, Of: "explorer", Text: "Review begins here. " + strings.Repeat("Finding. ", 2000), Usage: synth.Usage{Outcome: "success"}},
				}
				res.Final.Passed = passed
				m := marker
				m.Agent = "fixture-agent"
				before, err := json.Marshal(res)
				if err != nil {
					t.Fatal(err)
				}
				if utf8.RuneCountInString(receipt.Markdown(res.Final)) < bodyCeiling1001 {
					t.Fatal("fixture receipt alone must exceed GitHub's limit")
				}
				body := pullRequestBody(thread, m, res, nil, []string{"internal/factory/comments.go"})
				boundedBody1001(t, body, 1001)
				containsBody1001(t, body,
					"- **Project:** `examples/budget`\n- **Ratified proposal:** `sha256:123456789abc`\n",
					"- **Trusted base:** it changes `internal/factory/comments.go`, so a person merges it\n",
					"- **Agents:** built and reviewed by `fixture-agent`\n",
					"- **Discarded:** the agent edited protected files (ratified.lock, Budget.tla), and its edits were thrown away\n",
					"Review begins here.", "gate/receipt.md", "result.json")
				gate := "the gate passed on run 1"
				if !passed {
					gate = "the final gate failed, after 2 runs"
				}
				containsBody1001(t, body, "- **Synthesis:** fixture, 7 turns, "+gate+"\n")
				shortened1001(t, body, "receipt")
				if held {
					containsBody1001(t, body, "This build stays a draft for a person because its review reported a problem or could not finish.")
					if strings.Index(body, "Review begins here.") > strings.Index(body, "- **Project:**") {
						t.Error("held review must still lead the project metadata")
					}
				}
				after, err := json.Marshal(res)
				if err != nil || string(after) != string(before) {
					t.Error("shortening presentation changed the saved receipt or review")
				}
			})
		}
	}
}

func TestPlumbingPullRequestBodyBudget1001(t *testing.T) {
	thread := Thread{Issue: github.Issue{Number: 1001}}
	m := Marker{Project: ".invariant/plans/issue-1001.json", Hash: "sha256:123456789abc"}
	small := &plumbing.BuildResult{Summary: "Everything passed.", Usage: synth.Usage{Backend: "fixture", Turns: 2}}
	want := "Closes #1001.\n\n" +
		"◉ Built by Invariant for #1001, to the plan ratified there. It's plumbing: tested, not proved (D-0105).\n\n" +
		"- **Plan:** `.invariant/plans/issue-1001.json`, `sha256:123456789abc`\n" +
		"- **Build:** fixture, 2 turns, 0 test runs\n\n**The factory's own run:** Everything passed."
	if got := planPullRequestBody(thread, m, small, nil); got != want {
		t.Error("a fitting built-in plumbing body changed")
	}

	for _, native := range []bool{false, true} {
		t.Run(fmt.Sprintf("configured=%v", native), func(t *testing.T) {
			marker := m
			marker.Agent, marker.Replaces = "fixture-agent", 990
			res := &plumbing.BuildResult{
				Passed: true, Approved: true, Summary: "Everything passed.",
				Review:   "Review begins here. VERDICT: approve",
				Usage:    synth.Usage{Backend: "fixture", Turns: 2},
				TestRuns: []synth.GateRun{{Run: 1, Passed: true}},
				Changes:  plumbing.Changes{Written: []string{"page/page.go"}, Outside: []string{"unplanned.go"}},
			}
			section := "diagnostic"
			if native {
				p := proposal503(t)
				// Escaping expands this table. The budget applies to the final
				// rendered body, not the unescaped plan fields.
				p.Plan.Tests[0].Says = strings.Repeat("<&>", 8000)
				marker.Proposal = p
				section = "check"
				if utf8.RuneCountInString(configuredBuildChecks(res, p.Plan)) < bodyCeiling1001 {
					t.Fatal("configured-check fixture must exceed the body limit after escaping")
				}
			} else {
				res.Fallback = &synth.Fallback{Effort: "high", Why: strings.Repeat("Diagnostic界 ", 9000)}
			}
			before, err := json.Marshal(res)
			if err != nil {
				t.Fatal(err)
			}
			body := planPullRequestBody(thread, marker, res, []string{"policy/guard.txt"})
			boundedBody1001(t, body, 1001)
			containsBody1001(t, body,
				"It replaces #990, a failed draft of the same plan, which a writer's retry had the factory close and build again (#271).",
				"- **Plan:** `.invariant/plans/issue-1001.json`, `sha256:123456789abc`\n",
				"- **Agents:** built and reviewed by `fixture-agent`\n",
				"- **Build:** fixture, 2 turns, 1 test runs\n",
				"- **Written:** `page/page.go`\n",
				"- **Thrown away:** the agent also changed `unplanned.go`, outside the plan and its regression-test allowance\n",
				"- **Trusted base:** it changes `policy/guard.txt`, so a person merges it\n",
				"Review begins here. VERDICT: approve", "result.json")
			if !native {
				containsBody1001(t, body, "The loop guard stopped the agent's first run, so the build ran it once more, at `high` effort (D-0125).")
			}
			shortened1001(t, body, section)
			after, err := json.Marshal(res)
			if err != nil || string(after) != string(before) {
				t.Error("shortening changed the retained plumbing result")
			}
		})
	}
}

type bodyBuilder1001 struct{ base *fakeBuilder }

func (b bodyBuilder1001) Build(ctx context.Context, dir, out string, amend bool) (*synth.Result, error) {
	r, err := b.base.Build(ctx, dir, out, amend)
	if err != nil {
		return r, err
	}
	r.Final.Pins = report1001(strings.Repeat("Full retained statement detail. ", 4000)).Pins
	r.Review = &synth.Review{Approved: true, Of: "explorer", Text: "Review begins here. " + strings.Repeat("Full retained review. ", 1000), Usage: synth.Usage{Outcome: "success"}}
	return r, nil
}

// This wrapper observes the real publication boundary independently of any
// changes the builder makes to the repository's shared fake.
type bodyGitHub1001 struct {
	GitHub
	created, described []string
}

func (g *bodyGitHub1001) CreatePullRequest(ctx context.Context, pr github.NewPullRequest) (github.PullRequest, error) {
	g.created = append(g.created, pr.Body)
	if !utf8.ValidString(pr.Body) || utf8.RuneCountInString(pr.Body) >= bodyCeiling1001 {
		return github.PullRequest{}, fmt.Errorf("GitHub rejected the oversized body")
	}
	return g.GitHub.CreatePullRequest(ctx, pr)
}

func (g *bodyGitHub1001) DescribePullRequest(ctx context.Context, n int, body string) (github.PullRequest, error) {
	g.described = append(g.described, body)
	if !utf8.ValidString(body) || utf8.RuneCountInString(body) >= bodyCeiling1001 {
		return github.PullRequest{}, fmt.Errorf("GitHub rejected the oversized description update")
	}
	return g.GitHub.DescribePullRequest(ctx, n, body)
}

func TestFactoryPublishesBoundedBodies1001(t *testing.T) {
	r := newRig(t)
	r.f.Builder = bodyBuilder1001{base: r.build}
	g := &bodyGitHub1001{GitHub: r.gh}
	r.f.GitHub = g
	post := ratified(t, r)
	if len(g.created) != 1 {
		t.Fatalf("wanted one pull request creation, got %d", len(g.created))
	}
	body := g.created[0]
	boundedBody1001(t, body, 1)
	if post.Marker.PR == 0 || r.gh.prs[post.Marker.PR] == nil {
		t.Fatal("the completed build was stranded without a pull request")
	}
	refs := strings.Fields(git(t, r.origin, "for-each-ref", "--format=%(refname)", "refs/invariant/runs/1/"))
	var buildRef string
	for _, ref := range refs {
		if strings.Contains(ref, "/build-") {
			if buildRef != "" {
				t.Fatal("fixture unexpectedly has two builds")
			}
			buildRef = ref
		}
	}
	if buildRef == "" {
		t.Fatal("completed build has no saved run")
	}
	commit := strings.TrimSpace(git(t, r.origin, "rev-parse", buildRef))
	if !strings.Contains(body, buildRef) && !strings.Contains(body, commit) {
		t.Error("shortening notice does not identify the exact saved build run or result commit")
	}
	containsBody1001(t, body, "result.json", "gate/receipt.md", "Review begins here.")
	var saved struct {
		Result *synth.Result `json:"result"`
	}
	if err := json.Unmarshal([]byte(git(t, r.origin, "show", buildRef+":result.json")), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Result == nil || saved.Result.Final == nil || saved.Result.Review == nil {
		t.Fatal("saved result lost its report or review")
	}
	if utf8.RuneCountInString(receipt.Markdown(saved.Result.Final)) < bodyCeiling1001 ||
		saved.Result.Final.Pins[0].Says != strings.Repeat("Full retained statement detail. ", 4000) ||
		saved.Result.Review.Text != "Review begins here. "+strings.Repeat("Full retained review. ", 1000) {
		t.Error("saved evidence was clipped along with the pull request")
	}
}

func TestFactoryBoundsRecoveredDescriptions1001(t *testing.T) {
	for _, recovered := range []bool{false, true} {
		for _, factsTooLong := range []bool{false, true} {
			t.Run(fmt.Sprintf("recovered=%v/factsTooLong=%v", recovered, factsTooLong), func(t *testing.T) {
				x := newTrust695(t)
				_, code, branch, ratified := x.candidate(t, []string{"policy/guard.txt"}, map[string]string{"policy/guard.txt": "Changed policy.\n"}, nil)
				if recovered {
					if err := x.c.PushCommit(t.Context(), code, branch); err != nil {
						t.Fatal(err)
					}
					if _, err := x.g.CreatePullRequest(t.Context(), github.NewPullRequest{Head: branch, Base: "main", Draft: true, Body: "Earlier description."}); err != nil {
						t.Fatal(err)
					}
				}
				res := &plumbing.BuildResult{
					Passed: true, Approved: true, Tests: 1, Summary: "Checks passed.", Review: "Review begins here. VERDICT: approve",
					Changes:  plumbing.Changes{Written: []string{"policy/guard.txt"}},
					Fallback: &synth.Fallback{Effort: "high", Why: strings.Repeat("Diagnostic detail. ", 5000)},
				}
				if factsTooLong {
					res.Changes.Outside = []string{"outside/" + strings.Repeat("x", bodyCeiling1001)}
				}
				built := builtResult{Plumbing: res}
				result, err := x.r.f.saveResult(t.Context(), built, "complete build result", code)
				if err != nil {
					t.Fatal(err)
				}
				g := &bodyGitHub1001{GitHub: x.g}
				x.r.f.GitHub = g
				next := ratified.Marker.carried()
				next.Kind = KindFailed
				err = x.r.f.publishPlan(t.Context(), x.thread(t), ratified, result, built, next, 0)
				if factsTooLong {
					if err == nil {
						t.Error("indispensable facts that cannot fit must be refused locally")
					}
					if len(g.created)+len(g.described) != 0 {
						t.Error("publication sent a body despite its indispensable facts exceeding the limit")
					}
					if recovered {
						for n := range x.g.prs {
							if x.g.prBody(n) != "Earlier description." {
								t.Error("refusal replaced the existing description")
							}
						}
					}
					return
				}
				if err != nil {
					t.Fatalf("bounded publication failed: %v", err)
				}
				var body string
				if recovered {
					if len(g.created) != 0 || len(g.described) != 1 {
						t.Fatalf("recovery must update once without creating a duplicate: creates=%d updates=%d", len(g.created), len(g.described))
					}
					body = g.described[0]
				} else {
					if len(g.created) != 1 || len(g.described) != 0 {
						t.Fatalf("fresh publication must create once: creates=%d updates=%d", len(g.created), len(g.described))
					}
					body = g.created[0]
				}
				boundedBody1001(t, body, 1)
				shortened1001(t, body, "diagnostic")
				containsBody1001(t, body, "`policy/guard.txt`", "so a person merges it", "Review begins here.", "result.json")
				if !strings.Contains(body, result) && !strings.Contains(body, runRef(1, buildStepName(ratified))) {
					t.Error("plumbing notice does not locate the exact saved result")
				}
				if len(x.g.prs) != 1 || len(x.g.calls) != 0 || len(x.g.merged) != 0 {
					t.Error("budgeting changed the trusted draft's publication hold")
				}
				for n, pr := range x.g.prs {
					if !pr.Draft || x.g.prBody(n) != body {
						t.Error("trusted work must keep its draft and its bounded description")
					}
				}
			})
		}
	}
}
