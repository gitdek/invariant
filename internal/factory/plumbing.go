package factory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/gitdek/invariant/factory/protocol/protocol"
	"github.com/gitdek/invariant/factory/recovery/recovery"
	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/github"
	"github.com/gitdek/invariant/internal/plumbing"
	"github.com/gitdek/invariant/internal/synth"
)

// Plumbing issues (D-0105). An issue marked Kind: plumbing gets a plan in
// place of statements. Its ratification records the plan and adds its
// acceptance tests, its build writes only the files the plan names, a second
// agent reviews the change against the plan, and a change to the trusted
// base waits for a person to merge it. The protocol is the same: a plan's
// hash takes a proposal's place, and its record takes a lock's.

// PlanBuilder builds a ratified plan in a checkout of its branch.
// plumbing.Builder is the real one.
type PlanBuilder interface {
	Build(ctx context.Context, root string, n int, out string) (*plumbing.BuildResult, error)
}

// invariantRepository is the repository with the built-in Go profile. Other
// repositories supply committed execution and gate authority.
const invariantRepository = "gitdek/invariant"

// plansPlumbing says whether the unconfigured built-in profile is available.
func (f *Factory) plansPlumbing() bool {
	return strings.EqualFold(f.Repository, invariantRepository)
}

// isPlan says whether a marker's project is a plumbing plan's record.
func isPlan(project string) bool { return strings.HasPrefix(project, plumbing.LockDir+"/") }

// trustedProject says a project's directory lies in the trusted base, so
// everything its pull request changes does too, as with the factory's own
// proved cores under factory/, and only a person merges it (D-0109).
func trustedProject(dir string) bool {
	return dir != "" && !isPlan(dir) && plumbing.Trusted(dir+"/")
}

// Ordinary says whether an issue's text names one change for the factory
// to make, in a Kind:, Project: or Code: line. A writer's /invariant solve
// has the factory draft that change, and the planner proposes a plan of
// issues itself if it can't fit one pull request. Text with none of those
// lines is a request to formalize from scratch, or a PRD for /invariant
// plan (#900).
func Ordinary(body string) bool {
	return kindLine(body) != "" || projectLine(body) != "" || len(codeLines(body)) > 0
}

// kindLine reads an issue's Kind: line, such as Kind: plumbing.
func kindLine(body string) string {
	fenced := false
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		if name, kind, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(name), "kind") {
			return strings.ToLower(strings.Trim(strings.TrimSpace(kind), "`"))
		}
	}
	return ""
}

// lockFileOf is where a ratified proposal is recorded: a project's lock, or
// a plan's record.
func lockFileOf(project string) string {
	if isPlan(project) {
		return project
	}
	return project + "/.invariant/ratified.lock"
}

// lockAt is the ratified proposal at a pull request's head, as the protocol
// sees it: the hash it records, when what's recorded hashes to that.
func lockAt(project string, b []byte, err error) string {
	if !isPlan(project) {
		return headLock(b, err)
	}
	if err != nil {
		return "no ratified plan"
	}
	l, err := plumbing.ReadLock(b)
	if err != nil {
		return "a plan that isn't the one it records: " + err.Error()
	}
	return l.Ratified.Proposal
}

// planBase exports the base branch for a plumbing issue's planner to read
// and check its plan against.
func (f *Factory) planBase(ctx context.Context) (string, error) {
	if err := f.Repo.Fetch(ctx); err != nil {
		return "", err
	}
	return f.planBaseAt(ctx, "origin/"+f.Base)
}

func (f *Factory) planBaseAt(ctx context.Context, ref string) (string, error) {
	root, err := os.MkdirTemp("", "invariant-plan-base-")
	if err != nil {
		return "", err
	}
	if err := f.Repo.Export(ctx, ref, []string{"."}, root); err != nil {
		os.RemoveAll(root)
		return "", err
	}
	return root, nil
}

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// planSlug is a branch name's ending, from a plan's name.
func planSlug(name string) string {
	s := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(s) > 40 {
		s = strings.TrimRight(s[:40], "-")
	}
	if s == "" {
		s = "plan"
	}
	return s
}

// planBranch picks the branch for a ratified plan, and the ref to start
// from: a branch an earlier attempt pushed with this plan picks up where it
// stopped, and one left from a different plan gets a numbered successor.
func (f *Factory) planBranch(ctx context.Context, n int, p *formalize.Proposal) (branch, from string, err error) {
	for i := 1; ; i++ {
		branch = fmt.Sprintf("invariant/issue-%d-%s", n, planSlug(p.Plan.Name))
		if i > 1 {
			branch += fmt.Sprintf("-%d", i)
		}
		if _, err := f.Repo.RevParse(ctx, "origin/"+branch); err != nil {
			return branch, "origin/" + f.Base, nil
		}
		if b, err := f.Repo.Show(ctx, "origin/"+branch, plumbing.LockPath(n)); err == nil {
			if l, err := plumbing.ReadLock(b); err == nil && l.Ratified.Proposal == p.Hash {
				return branch, "origin/" + branch, nil
			}
		}
	}
}

// commitPlan pushes a plan's ratification: its record and its acceptance
// tests, on the issue's branch. Then it says so on the issue.
func (f *Factory) commitPlan(ctx context.Context, t Thread, state Post, c Command) (Post, error) {
	n, p := t.Issue.Number, state.Marker.Proposal
	if _, err := f.planRepository(ctx, p.Plan); err != nil {
		return Post{}, err
	}
	branch, from, err := f.planBranch(ctx, n, p)
	if err != nil {
		return Post{}, err
	}
	named := p.Hash
	if !matches(c.Args, p.Hash) {
		named = "the proposal " + strings.Join(c.Args, " ")
	}
	before, after := f.ratifyStep(t, state, c, named, "")
	if err := f.allowed(ctx, n, "ratify "+named, before, after); err != nil {
		return Post{}, err
	}
	wt, err := f.Repo.Worktree(ctx, branch, from)
	if err != nil {
		return Post{}, err
	}
	defer f.Repo.RemoveWorktree(ctx, wt)
	lock := plumbing.Lock{Ratified: plumbing.Ratification{By: c.By, At: c.At, Issue: n, Comment: c.URL, Proposal: p.Hash}, Plan: *p.Plan}
	if err := lock.Write(wt); err != nil {
		return Post{}, err
	}
	// What's committed must be exactly what was proposed.
	if written, err := plumbing.ReadLockFile(wt, n); err != nil || written.Plan.Hash() != p.Hash {
		return Post{}, fmt.Errorf("the plan written for ratification isn't the proposal %s: %v", p.Hash, err)
	}
	msg := fmt.Sprintf("Ratify the plan for #%d\n\nRatified by @%s in %s.\nPlan %s.", n, c.By, c.URL, p.Hash)
	_, err = f.Repo.Commit(ctx, wt, ".", msg, append(p.Plan.TestFiles(), plumbing.LockPath(n))...)
	switch {
	case errors.Is(err, ErrNothingToCommit) && from == "origin/"+branch:
	case err != nil && !errors.Is(err, ErrNothingToCommit):
		return Post{}, err
	default:
		if err := f.recovers(ctx, n, "push the ratification", f.canPushRatification(ratifying(false))); err != nil {
			return Post{}, err
		}
		if err := f.Repo.Push(ctx, wt, branch); err != nil {
			return Post{}, err
		}
	}
	if err := f.recovers(ctx, n, "say it's ratified", f.canPost(ratifying(true), recovery.Ratify)); err != nil {
		return Post{}, err
	}
	m := Marker{Kind: KindRatified, ReplyTo: []int64{c.Comment}, Answers: state.Marker.Answers, Proposal: p,
		Project: plumbing.LockPath(n), Branch: branch, Hash: p.Hash}
	posted, err := f.GitHub.PostComment(ctx, n, planRatifiedComment(c.By, branch, n, p, m))
	if err != nil {
		return Post{}, err
	}
	return Post{Comment: posted, Marker: m}, f.status(ctx, n, LabelBuilding)
}

// runPlanBuild records a plan's build, runs it, and commits what it wrote
// on top of the branch, without pushing it, as runBuild does for a project,
// and returns the same. The issue's agent builds it, and no other (#173),
// and the run's record and its result name it (#179).
func (f *Factory) runPlanBuild(ctx context.Context, t Thread, ratified Post, step string) (string, string, *plumbing.BuildResult, error, error) {
	n, m := t.Issue.Number, ratified.Marker
	agent, run, ok := f.buildAgent(m)
	switch {
	case !ok:
		return "", "", nil, cantRun(agent), nil
	case run.Plumbing == nil:
		return "", "", nil, fmt.Errorf("this watcher can't build plumbing with %s", agent), nil
	}
	release, err := f.agentSlot(ctx, n)
	if err != nil {
		return "", "", nil, nil, err
	}
	defer release()
	f.logf("#%d: building %s", n, m.Project) // admitted (#747)
	if err := f.Repo.Fetch(ctx); err != nil {
		return "", "", nil, nil, err
	}
	// A retry's build of a plan starts its own branch from the plan's
	// ratification, until it has pushed its code there (#271). A clone that
	// can't reach that commit any more, once the draft's branch is gone,
	// can't build it, and says so for a person (D-0220).
	from := "origin/" + m.Branch
	if _, err := f.Repo.RevParse(ctx, from); err != nil && m.From != "" {
		if _, err := f.Repo.RevParse(ctx, m.From); err != nil {
			return "", agent, nil, ratificationGone{fmt.Sprintf("`%s`, the commit with the plan's ratification that this build starts from, is gone", m.From)}, nil
		}
		from = m.From
	}
	data, err := f.Repo.Show(ctx, from, m.Project)
	if err != nil {
		return "", "", nil, nil, err
	}
	lock, err := plumbing.ReadLock(data)
	if err != nil {
		return "", agent, nil, err, nil
	}
	snapshot, err := f.lockedRepository(ctx, m, &lock.Plan)
	if err != nil {
		return "", "", nil, nil, err
	}
	ctx = plumbing.WithRepositoryRuntime(ctx, snapshot, f.RepositoryDependencies)
	wt, err := f.Repo.Worktree(ctx, m.Branch, from)
	if err != nil {
		return "", "", nil, nil, err
	}
	defer f.Repo.RemoveWorktree(ctx, wt)
	out, err := f.newRun(n, "build")
	if err != nil {
		return "", "", nil, nil, err
	}
	if err := f.recovers(ctx, n, "start the build's agent run", f.canStartRun(building(RunNone, false, false), recovery.Build)); err != nil {
		return "", "", nil, nil, err
	}
	if err := f.Repo.Record(ctx, n, step, fmt.Sprintf("the build of #%d's plan by %s", n, agent)); err != nil {
		return "", "", nil, nil, err
	}
	f.runsAgent(n, agent, out)
	checks := plumbing.WithCheckStatus(ctx, func(waiting bool) {
		f.checkStatus(n, filepath.Base(out), waiting)
	})
	checks, closed := f.whileOpen(checks, n)
	res, runErr := run.Plumbing.Build(checks, wt, n, out)
	if closed() {
		return "", "", nil, nil, errIssueClosed
	}
	// As for a project: a watcher that lost the lease drops the run, and one
	// that took it back in a new tenure records its result, and its next
	// step publishes it, if the build still stands.
	if !f.holds() {
		return "", "", nil, nil, errLeaseLost
	}
	ctx, resumed := f.resumed(ctx)
	// As for a project, the run's error, summary and review name the paths on
	// this machine as localPaths does. The summary quotes the agent run's
	// error.
	runErr = localError(runErr, f.Work)
	if res == nil {
		if resumed {
			if err := f.recordWhy(ctx, n, stoppedStep(step), unavailable{Error: noResultError(runErr), Agent: agent}); err != nil {
				return "", "", nil, nil, err
			}
			return "", "", nil, nil, errResumed
		}
		return "", agent, nil, runErr, nil
	}
	res.Summary, res.Review = localPaths(res.Summary, f.Work), localPaths(res.Review, f.Work)
	// A build whose agent's provider, or its review's, never let it finish
	// stopped partway, as for a project: no result, nothing published, and
	// a record of why (#261).
	why := localPaths(res.ProviderError, f.Work)
	if why == "" && synth.ProviderUnavailable(runErr) {
		why = runErr.Error()
	}
	if why != "" {
		res.ProviderError = why
		if err := f.recordUnavailable(ctx, n, step, unavailable{Error: why, Agent: agent, Spend: res.Spend, GateRuns: len(res.TestRuns)}); err != nil {
			return "", "", nil, nil, err
		}
		if resumed {
			return "", "", nil, nil, errResumed
		}
		return "", agent, res, runErr, nil
	}
	verdict := "It passed every test, and the review approves it."
	switch {
	case res.AgentError != "":
		verdict = "Its agent's last run ended with an error, so the build failed."
	case !res.Passed:
		verdict = "It didn't pass every test."
	case !res.Approved:
		verdict = "It passed every test, but the review asks for changes."
	}
	msg := fmt.Sprintf("Implement #%d: %s\n\nWritten by Invariant to the plan ratified in the previous commit. %s", n, t.Issue.Title, verdict)
	code, err := f.Repo.Commit(ctx, wt, ".", msg, res.Changes.Written...)
	if errors.Is(err, ErrNothingToCommit) {
		code, err = f.Repo.RevParse(ctx, m.Branch)
	}
	if err != nil {
		return "", "", nil, nil, err
	}
	saved := builtResult{Plumbing: res, Agent: agent}
	if runErr != nil {
		saved.Error = runErr.Error()
	}
	result, err := f.saveResult(ctx, saved, fmt.Sprintf("invariant: the result of the build for #%d by %s", n, agent), code)
	if err != nil {
		return "", "", nil, nil, err
	}
	if why, err := f.supersededAfterBuild(ctx, n, ratified); err != nil {
		return "", "", nil, nil, err
	} else if why != current {
		return "", "", nil, nil, f.finishSuperseded(ctx, n, why, step, result)
	}
	if err := f.recovers(ctx, n, "record the build's result", f.canFinishRun(building(RunRecorded, false, false), recovery.Build)); err != nil {
		return "", "", nil, nil, err
	}
	if err := f.Repo.Finish(ctx, n, step, result); err != nil {
		return "", "", nil, nil, err
	}
	if resumed {
		return "", "", nil, nil, errResumed
	}
	return result, agent, res, runErr, nil
}

// publishPlan takes a finished plan build to its post, as publish does for
// a project: it pushes the code, opens the pull request, and says how the
// build and the review went.
func (f *Factory) publishPlan(ctx context.Context, t Thread, ratified Post, result string, built builtResult, next Marker, stops int) error {
	n, m, res := t.Issue.Number, ratified.Marker, built.Plumbing
	var runErr error
	if built.Error != "" {
		runErr = errors.New(built.Error)
	}
	next.Spend, next.GateRuns, next.Agent = res.Spend, len(res.TestRuns), built.Agent
	if err := f.Repo.Fetch(ctx); err != nil {
		return err
	}
	code, err := f.Repo.RevParse(ctx, result+"^")
	if err != nil {
		return err
	}
	b, lockErr := f.Repo.Show(ctx, code, m.Project)
	lock, _ := plumbing.ReadLock(b)
	configured := lock != nil && lock.Plan.Native()
	if lock != nil {
		if _, err := f.lockedRepository(ctx, m, &lock.Plan); err != nil {
			return err
		}
	}
	head := "origin/" + m.Branch
	has := false
	// A retry's branch is there only once its code is pushed (#271).
	if _, err := f.Repo.RevParse(ctx, head); err == nil {
		if has, err = f.Repo.Holds(ctx, head, code); err != nil {
			return err
		}
	}
	at := pullRequest{head: code, gate: protocol.GatePending}
	at.lock = lockAt(m.Project, b, lockErr)
	// Scope checks the recorded commit before any publication write, including
	// a push. The branch may still hold only its ratification at this point.
	sc, err := f.Repo.Scope(ctx, "origin/"+f.Base, code, n)
	if err != nil {
		return err
	}
	at.scopeMany = len(sc.Problems) > 0 || sc.Project != m.Project
	ok := res.Built()
	from, to := buildStep(ratified, stops, at)
	if !ok {
		to.kind, to.failure = protocol.KindFailed, FailGate
	}
	if err := f.publicationRepository(ctx, m, lock); err != nil {
		return err
	}
	if err := f.allowed(ctx, n, "open a pull request", from, to); err != nil {
		return err
	}
	if !has {
		if err := f.recovers(ctx, n, "push the code", f.canPushCode(building(RunDone, false, false))); err != nil {
			return err
		}
		if err := f.Repo.PushCommit(ctx, code, m.Branch); err != nil {
			return err
		}
		if err := f.Repo.Fetch(ctx); err != nil {
			return err
		}
	}
	if ok, err := f.stillBuilding(ctx, n, ratified); err != nil || !ok {
		return err
	}
	pr, found, err := f.buildPullRequest(ctx, m.Branch, ratified)
	if err != nil {
		return err
	}
	// Publication may have been recovered after the base moved. Refresh before
	// opening a ready PR or changing an existing draft's state, using its real
	// diff rather than the proposal's display-only Trusted list.
	if err := f.Repo.Fetch(ctx); err != nil {
		return err
	}
	if sha, err := f.Repo.RevParse(ctx, head); err != nil {
		return err
	} else if sha != code {
		return fmt.Errorf("the published branch moved since the build; its current head needs checking")
	}
	sc, err = f.Repo.Scope(ctx, "origin/"+f.Base, code, n)
	if err != nil {
		return err
	}
	at.scopeMany = !sc.OK() || sc.Project != m.Project
	from, to = buildStep(ratified, stops, at)
	if !ok {
		to.kind, to.failure = protocol.KindFailed, FailGate
	}
	if err := f.publicationRepository(ctx, m, lock); err != nil {
		return err
	}
	if err := f.allowed(ctx, n, "publish the checked pull request", from, to); err != nil {
		return err
	}
	held := configured && len(sc.Trusted) > 0
	if configured {
		next = withTrusted(next, sc.Trusted)
	}
	var body string
	if !found || held && pr.State == "open" {
		body = planPullRequestBodyWithEvidence(t, next, res, sc.Trusted, result)
		if err := checkPullRequestBody(body); err != nil {
			return err
		}
	}
	if !found {
		if err := f.recovers(ctx, n, "open a pull request", f.canOpenPullRequest(building(RunDone, true, false), ok && !held)); err != nil {
			return err
		}
		if pr, err = f.GitHub.CreatePullRequest(ctx, github.NewPullRequest{
			Title: t.Issue.Title, Head: m.Branch, Base: f.Base, Draft: !ok || held, Body: body,
		}); err != nil {
			return err
		}
	}
	var refusal error
	if found && ok && !held && pr.State == "open" {
		if pr, refusal, err = f.markReady(ctx, n, ratified, pr); err != nil {
			return err
		}
	}
	next.PR = pr.Number
	if still, err := f.stillBuilding(ctx, n, ratified); err != nil || !still {
		return err
	}
	// A held draft a crash left open may lack this build's handoff, which
	// names the trusted paths a person must review: it gets the description
	// a new one would. Setting it again is harmless, and no other recovered
	// pull request's description is touched.
	if found && held && pr.State == "open" {
		if pr, err = f.GitHub.DescribePullRequest(ctx, pr.Number, body); err != nil {
			return err
		}
	}
	if err := f.recovers(ctx, n, "say how the build went", f.canPost(openedAs(pr), recovery.Build)); err != nil {
		return err
	}
	if refusal != nil {
		return f.unready(ctx, t, ratified, stops, at, pr, refusal, next)
	}
	if !ok {
		if err := f.GitHub.AddLabels(ctx, pr.Number, LabelHumanReview); err != nil {
			return err
		}
		next.Failure = FailGate
		return f.say(ctx, n, planFailedComment(&pr, res, runErr, next), LabelHumanReview)
	}
	next.Kind = KindPR
	if held {
		if err := f.GitHub.AddLabels(ctx, pr.Number, LabelHumanReview); err != nil {
			return err
		}
		return f.say(ctx, n, planPRComment(pr, res, sc.Trusted, next), LabelHumanReview)
	}
	return f.say(ctx, n, planPRComment(pr, res, sc.Trusted, next), LabelPR)
}

// withTrusted updates a post's presentation without changing a shared proposal
// or the ratified identity. Scope remains the only merge authority.
func withTrusted(m Marker, files []string) Marker {
	if m.Proposal != nil && m.Proposal.Plan != nil {
		proposal, plan := *m.Proposal, *m.Proposal.Plan
		plan.Trusted = append([]string(nil), files...)
		proposal.Plan, m.Proposal = &plan, &proposal
	}
	return m
}

// waitForPerson says a pull request passed everything, but changes the
// trusted base, so a person merges it, whether it builds a plan or a
// project (D-0105, D-0109). watched says a draft is one a writer's retry
// watches as that draft (#371).
func (f *Factory) waitForPerson(ctx context.Context, t Thread, state Post, pr github.PullRequest, at pullRequest, watched bool, trusted []string, next Marker) error {
	n := t.Issue.Number
	from, to := prStep(t, state, at, protocol.KindFailed, protocol.Nobody)
	to.failure = FailTrusted
	if err := f.allowed(ctx, n, fmt.Sprintf("say #%d waits for a person to merge it", pr.Number), from, to); err != nil {
		return err
	}
	// An unwatched draft is outside recovery's merge model, as in unwatched.
	// The protocol still records its existing trusted-base hold.
	if !pr.Draft || watched {
		if err := f.recovers(ctx, n, "say a person merges it", f.canPost(mergingPR(watched, pr, false, false), recovery.Merge)); err != nil {
			return err
		}
	}
	next.Kind, next.Failure = KindFailed, FailTrusted
	return f.say(ctx, n, trustedComment(pr, trusted, next), LabelHumanReview)
}

// trustedAt is what a pull request changes in the trusted base, as the
// scope check the watcher runs before a merge reads its branch now, whether
// it builds a plan or a project (D-0109).
func (f *Factory) trustedAt(ctx context.Context, n int, m Marker) ([]string, error) {
	if err := f.Repo.Fetch(ctx); err != nil {
		return nil, err
	}
	sc, err := f.Repo.Scope(ctx, "origin/"+f.Base, "origin/"+m.Branch, n)
	if err != nil {
		return nil, err
	}
	return sc.Trusted, nil
}
