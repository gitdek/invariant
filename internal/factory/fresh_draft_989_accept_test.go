package factory

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/repository"
	"github.com/gitdek/invariant/internal/setup"
)

// new989 is #742's configured fixture, with the factory acting as its App's
// bot, as a watcher does: only the bot's posts carry state, and the bot
// opens a ratified plan's steps.
func new989(t *testing.T, goCache string) *fixture742 {
	t.Helper()
	x := new742(t, "pytest", false, goCache)
	const bot = "invariant-code-factory[bot]"
	x.r.f.Self, x.r.gh.me = bot, bot
	return x
}

// step989 has a plan of issues ratified on #1 open its one step's issue, as
// a watcher does, and drafts that step on the ratifier's authority. It
// returns the step's issue.
func step989(t *testing.T, x *fixture742) int {
	t.Helper()
	x.r.gh.open(1, "gitdek", "Return every value", "Return each value the worker needs.")
	plan := nestedRatification(x.r, 1, nestedIssuePlan("configured values", "Return seven"))
	workOn(t, x.r.f, plan)
	n := 2
	if body := x.r.gh.issues[n].Body; kindLine(body) != "plumbing" || !strings.Contains(body, "invariant-plan #1") {
		t.Fatalf("#%d isn't the plan's plumbing step:\n%s", n, body)
	}
	x.r.poll()
	p := x.r.expect(n, KindProposal, LabelProposal)
	if p.Marker.Proposal == nil || p.Marker.Proposal.Plan == nil || p.Marker.Proposal.Hash != x.plan.Hash() {
		t.Fatalf("the step didn't propose the captured plan: %+v", p.Marker)
	}
	if last := x.planner.requests[len(x.planner.requests)-1]; last.ParentPlan != 1 {
		t.Fatalf("the step was drafted as no plan's step: parent %d", last.ParentPlan)
	}
	return n
}

// moveBase989 commits a change to the base branch after a plan captured it.
func moveBase989(t *testing.T, x *fixture742, change string) {
	t.Helper()
	moved := x.config
	moved.TrustedPaths = append(slices.Clone(moved.TrustedPaths), "docs/")
	x.changeBranch("main", func(root string) {
		switch change {
		case "gate pin":
			workflow, err := setup.Workflow(strings.Repeat("b", 40))
			if err != nil {
				t.Fatal(err)
			}
			write742(t, root, setup.WorkflowPath, workflow)
		case "contract":
			write742(t, root, repository.Path, json742(t, moved))
		case "contract removed":
			if err := os.Remove(filepath.Join(root, repository.Path)); err != nil {
				t.Fatal(err)
			}
		case "gate removed":
			if err := os.Remove(filepath.Join(root, setup.WorkflowPath)); err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatalf("no base change %q", change)
		}
	})
	if change == "contract" {
		// The fixture's processes check the plan's execution digest, so a
		// draft afresh is expected to bind the moved contract.
		x.config, x.base = moved, git(t, x.clone.Dir, "rev-parse", "origin/main")
		x.bindDraft()
	}
}

// revise989 has a writer revise issue n and returns the factory's answer,
// which must be a stuck post answering that revision, held for a person.
func revise989(t *testing.T, x *fixture742, n int) (Post, string) {
	t.Helper()
	c := x.r.gh.say(n, "gitdek", "/invariant revise")
	x.r.poll()
	p := x.r.expect(n, KindStuck, LabelHumanReview)
	if !slices.Contains(p.Marker.ReplyTo, c.ID) {
		t.Fatalf("no post answered the revision %d; the latest answers %v:\n%s", c.ID, p.Marker.ReplyTo, p.Comment.Body)
	}
	return p, strings.Split(p.Comment.Body, "<!-- invariant:")[0]
}

// The ending of a draft refused because the base moved after its plan
// captured the repository's authority, on the fixture's base branch.
const moved989 = "\n\nA revision keeps the authority the plan captured, so it would be refused the same way. " +
	"To draft this issue afresh on `main` as it is now, say what you'd like in a comment, then comment `/invariant solve`. " +
	"A fresh draft reads the issue and its comments, but not the earlier plan or its answers."

// The ending of every other draft that couldn't be made.
const revise989Ending = "\n\nSay what you'd like in a comment, then comment `/invariant revise` to try again."

// A revision keeps the authority its plan captured, so once a reviewed base
// changes its gate's Invariant pin or its repository contract, every
// revision is refused (gitdek/onair#41). The post says what changed and
// names the command that drafts afresh, not a revision, and a second
// revision gets the same advice without running an agent. A writer's
// /invariant solve then drafts afresh on the moved base, on an ordinary
// plumbing issue and on a plan's step alike. /invariant plan drafts a step
// afresh too, but turns an ordinary issue into a PRD, which drafts a plan of
// issues, so the post never names it (#989).
func TestBaseMovedDraftNamesSolve989(t *testing.T) {
	goCache := t.TempDir()
	for _, tc := range []struct{ issue, change, command string }{
		{"ordinary", "gate pin", "solve"},
		{"ordinary", "contract", "solve"},
		{"ordinary", "gate pin", "plan"},
		{"step", "gate pin", "solve"},
		{"step", "contract", "solve"},
		{"step", "gate pin", "plan"},
	} {
		t.Run(tc.issue+"/"+tc.change+"/"+tc.command, func(t *testing.T) {
			x := new989(t, goCache)
			n := 1
			if tc.issue == "step" {
				n = step989(t, x)
			} else {
				x.start()
			}
			original := x.r.gh.last(n).Marker.Proposal
			moveBase989(t, x, tc.change)
			what := map[string]string{"gate pin": "the committed invariant/gate authority on the current base changed",
				"contract": repository.Path + " on the current base changed or differs from the captured contract"}[tc.change]
			requests := len(x.planner.requests)
			for i := range 2 {
				p, visible := revise989(t, x, n)
				if !reflect.DeepEqual(p.Marker.Proposal, original) {
					t.Fatalf("revision %d lost the plan whose authority it keeps: %+v", i+1, p.Marker.Proposal)
				}
				for _, want := range []string{"`main` changed after this issue's plan captured it", "> " + what, moved989} {
					if strings.Count(visible, want) != 1 {
						t.Errorf("revision %d's post doesn't say %q once:\n%s", i+1, want, visible)
					}
				}
				for _, never := range []string{"/invariant revise", "/invariant plan"} {
					if strings.Contains(visible, never) {
						t.Errorf("revision %d's post suggests %s, which can't draft afresh here:\n%s", i+1, never, visible)
					}
				}
				if len(x.planner.requests) != requests || x.runner.opened != x.runner.closed || x.build.calls != 0 {
					t.Fatalf("revision %d's refusal ran the planner, a check or a build", i+1)
				}
			}
			moved := strings.TrimSpace(git(t, x.r.origin, "rev-parse", "main"))
			var prd *prd989
			if tc.issue == "ordinary" && tc.command == "plan" {
				prd = &prd989{Formalizer: x.r.f.Formalizer}
				x.r.f.Formalizer = prd
			}
			x.r.gh.say(n, "gitdek", "/invariant "+tc.command)
			x.r.poll()
			if prd != nil {
				// An ordinary issue's /invariant plan asks for a plan of
				// issues, not the plumbing plan afresh (#112).
				if len(prd.prds) != 1 || len(x.planner.requests) != requests {
					t.Fatalf("an ordinary issue's /invariant plan drafted %d plans of issues and %d plumbing plans; want one plan of issues", len(prd.prds), len(x.planner.requests)-requests)
				}
				return
			}
			p := x.r.expect(n, KindProposal, LabelProposal)
			if p.Marker.Proposal == nil || p.Marker.Proposal.Plan == nil || p.Marker.Proposal.IssuePlan != nil || p.Marker.Proposal.Plan.Execution == nil {
				t.Fatalf("/invariant %s didn't draft one plumbing plan: %+v", tc.command, p.Marker.Proposal)
			}
			if got := p.Marker.Proposal.Plan.Execution.Base; got != moved {
				t.Fatalf("/invariant %s captured %s, not the moved base %s", tc.command, got, moved)
			}
			if len(x.planner.requests) != requests+1 {
				t.Fatalf("/invariant %s drafted %d times; want once", tc.command, len(x.planner.requests)-requests)
			}
			req := x.planner.requests[requests]
			if req.Previous != nil || len(req.Answers) != 0 {
				t.Fatalf("/invariant %s didn't draft afresh: previous %+v, answers %+v", tc.command, req.Previous, req.Answers)
			}
			if parent := map[string]int{"ordinary": 0, "step": 1}[tc.issue]; req.ParentPlan != parent || req.PRD != "" {
				t.Fatalf("/invariant %s drafted with parent %d and PRD %q; want parent %d and one change", tc.command, req.ParentPlan, req.PRD, parent)
			}
		})
	}
}

// prd989 records the plans of issues it's asked for, drafting none, and
// passes every other request on.
type prd989 struct {
	Formalizer
	prds []formalize.Request
}

func (p *prd989) Formalize(ctx context.Context, req formalize.Request, out string) (*formalize.Result, error) {
	if req.PRD == "" {
		return p.Formalizer.Formalize(ctx, req, out)
	}
	p.prds = append(p.prds, req)
	return &formalize.Result{Problem: "a plan of issues wasn't wanted989"}, nil
}

// Every other draft that couldn't be made keeps its wording, which ends by
// asking for a revision: an ordinary planning failure, and the refusals of
// a revision's authority that a fresh draft would meet too, a contract or a
// gate gone from the current base (#989).
func TestOtherDraftFailuresKeepTheirWording989(t *testing.T) {
	goCache := t.TempDir()
	for _, failure := range []string{"planning failure", "contract removed", "gate removed"} {
		t.Run(failure, func(t *testing.T) {
			x := new989(t, goCache)
			x.start()
			requests := len(x.planner.requests)
			if failure == "planning failure" {
				x.planner.real.Backend = failedRevision742{t: t, problem: "the plan's tests didn't fail on the base989"}
				requests++
			} else {
				moveBase989(t, x, failure)
			}
			_, visible := revise989(t, x, 1)
			if strings.Count(visible, revise989Ending) != 1 || strings.Contains(visible, "/invariant solve") || strings.Contains(visible, "afresh") {
				t.Errorf("a %s's post lost its wording:\n%s", failure, visible)
			}
			what := map[string]string{"planning failure": "the plan's tests didn't fail on the base989",
				"contract removed": repository.Path + " on base", "gate removed": "invariant/gate"}[failure]
			if !strings.Contains(visible, what) {
				t.Errorf("a %s's post doesn't say %q:\n%s", failure, what, visible)
			}
			if len(x.planner.requests) != requests {
				t.Fatalf("a %s ran the planner %d times; want %d", failure, len(x.planner.requests), requests)
			}
		})
	}
}
