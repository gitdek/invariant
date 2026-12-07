package plumbing

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gitdek/invariant/internal/toolchain"
)

const (
	SandboxShards       = 8
	SandboxTimeout      = 12 * time.Minute
	SandboxShardTimeout = 10 * time.Minute
	// A check that owns internal/verify gets an hour, 55 minutes of it for
	// the tests (#883). The package's tests are the acceptance tests of every
	// Python plan so far, and at the sandbox's four CPUs a run of them took
	// 17 minutes alone on 2026-11-13, 21 with internal/plumbing's and 24
	// with the eight other packages one plan touched, against the 25 a run
	// had. A limit is there to end a run that hangs, not to fail one that's
	// working.
	SandboxVerifyTimeout      = 60 * time.Minute
	SandboxVerifyShardTimeout = 55 * time.Minute
	// A check that owns internal/factory, internal/plumbing or, since #968,
	// internal/dashboard gets half an
	// hour, 25 minutes of it for the tests (#487). In the sandbox, with no
	// other running, a check of the three packages #947's draft touched
	// took 3 minutes 16 seconds on 2026-11-19, internal/factory's 428 tests
	// 7.9 minutes of test time among them; beside three other sandboxes the
	// same check didn't reach its acceptance tests in its twelve.
	// internal/plumbing's tests took 58.5 minutes of test time on 11-13, at
	// least 7.3 minutes at eight workers.
	SandboxLongTimeout      = 30 * time.Minute
	SandboxLongShardTimeout = 25 * time.Minute
	SandboxStartupAllowance = time.Minute
	SandboxCleanupAllowance = 15 * time.Second
)

// sandboxBudget is a check's whole-run and shared test-phase limits.
type sandboxBudget struct{ run, tests time.Duration }

// builtinBudgets is the test budget Invariant's built-in Go profile gives a
// package of its own whose tests need more than the ordinary ten minutes, as
// a part of another repository declares test_minutes (#487). A check gets
// the longest budget among the packages it selects.
var builtinBudgets = map[string]sandboxBudget{
	"internal/verify":   {SandboxVerifyTimeout, SandboxVerifyShardTimeout},
	"internal/factory":  {SandboxLongTimeout, SandboxLongShardTimeout},
	"internal/plumbing": {SandboxLongTimeout, SandboxLongShardTimeout},
	// Since #968, which took #963's check for one that ran out of time. The
	// kernel had killed it at the container's memory limit (#979). The
	// package's whole check took 1 minute 33 seconds on 2026-12-07, but with
	// its heaviest tests together its container still filled its 4 GiB and
	// swapped 2.9 GiB, and seven times that check, the margin the table
	// gives internal/factory, is within a minute of the ordinary twelve.
	"internal/dashboard": {SandboxLongTimeout, SandboxLongShardTimeout},
}

// PlanCheckToolTimeout is how long a planning agent's check tool may take
// with Invariant's built-in profile: the longest built-in check, with its
// startup and cleanup reserves. The plan, and so the budget its check
// selects, isn't known when the agent starts.
func PlanCheckToolTimeout() time.Duration {
	longest := SandboxTimeout
	for _, b := range builtinBudgets {
		longest = max(longest, b.run)
	}
	return longest + SandboxStartupAllowance + SandboxCleanupAllowance
}

// sandboxMemory is the memory a check's container may use, as Docker's
// --memory takes it, and sandboxMemoryWords is the same limit as a person
// reads it. The runner names it when the kernel kills a process (#979).
const (
	sandboxMemory      = "4g"
	sandboxMemoryWords = "4 GiB"
)

//go:embed sandbox_runner.py
var sandboxRunner string

//go:embed sandbox_compile_helper.go.txt
var sandboxCompileHelper string

// goStandingTests is what both Go compiler helpers leave to the compiler.
// Each is built with it beside it, as standing.go (#858, #859).
//
//go:embed go_standing_tests.go.txt
var goStandingTests string

// sandboxGit is git configuration every process in the sandbox gets from
// its environment, which git reads even when a test blanks its global and
// system config: no background maintenance or garbage collection. A commit
// otherwise starts git's maintenance detached, and it writes into the
// test's repository while the test's temporary directory is being removed
// (#687).
var sandboxGit = []string{"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=maintenance.auto", "GIT_CONFIG_VALUE_0=false", "GIT_CONFIG_KEY_1=gc.auto", "GIT_CONFIG_VALUE_1=0"}

// Sandbox runs a checkout's checks on a throwaway copy of it, in the
// pinned Go image, with no network and none of the host's environment
// (D-0014). The host's module cache is mounted read-only, so the
// repository's own dependencies build offline. Repository opts into captured
// repository checks instead, with prepared dependencies and no host caches.
type Sandbox struct {
	Image    string // the Go image, pinned by digest
	ModCache string // the host's module cache, as go env GOMODCACHE
	// Checks sends a build's checks to its watcher's queue. Direct sandbox
	// checks, including the real-image budget checks, leave it nil.
	Checks *CheckClient
	// Repository is explicit execution policy supplied by the trusted caller.
	// Nil retains Invariant's built-in Go selection and scheduling.
	Repository *RepositoryChecks
	// stage is set only by builder registration, which retains Original and
	// the plan. Direct callers supply an already admitted candidate tree.
	stage bool
	// Cache is a build cache kept between one build's runs, so each run
	// doesn't compile everything again. Empty, each run starts cold.
	Cache string
	// Original is the checkout a build started from, which tells the tests
	// the build added from the ones it may not edit. Empty, gofmt checks
	// every test in the packages the change touches.
	Original string
	// These overrides may shorten the production budgets, never extend them.
	Timeout      time.Duration
	ShardTimeout time.Duration
	// acceptanceOnly is set by Check alone: a plan's check compiles only the
	// packages that hold its acceptance tests, and its test phase runs only
	// those tests before their replay (#487). What it decides never read the
	// other tests of the packages the plan touches, which a build's checks
	// run.
	acceptanceOnly bool
}

// TestResult identifies a test independently of other packages and phases.
// Status is passed, failed, skipped, refused, running, killed, or not_run;
// Shard identifies one of the eight queue workers in the ordinary test phase.
// A killed test's process ended by a signal the runner didn't send, which
// one of Result's Killed says.
type TestResult struct {
	Package string `json:"package"`
	Name    string `json:"name"`
	Phase   string `json:"phase"`
	Status  string `json:"status"`
	Shard   int    `json:"shard,omitempty"`
	File    string `json:"file,omitempty"`

	// ElapsedSeconds is measured by the test runner; nil means unmeasured.
	ElapsedSeconds *float64 `json:"elapsed_seconds,omitempty"`

	Part      string                        `json:"part,omitempty"`
	Framework string                        `json:"framework,omitempty"`
	Selector  string                        `json:"selector,omitempty"`
	Reason    string                        `json:"reason,omitempty"`
	Kind      string                        `json:"kind,omitempty"`
	Evidence  *RepositoryAcceptanceEvidence `json:"evidence,omitempty"`
}

// identity is the acceptance test a result is evidence for. A native
// result's label is display text, so only the full tuple selects its test.
func (r TestResult) identity() string {
	return Test{Name: r.Name, File: r.File, Part: r.Part, Framework: r.Framework, Selector: r.Selector}.Identity()
}

// Result is what one run found.
type Result struct {
	Gofmt            []string        // files gofmt would change
	Vet              bool            // go vet passed
	Tests            bool            // the tests of every package the change touches passed
	Accepted         map[string]bool // each acceptance test, as file:Name, and whether it passed
	Output           string          // the whole run, for the transcript and the agent
	DeadlineExceeded bool
	Interrupted      bool
	TimedOut         bool // a phase exhausted its budget before the whole-run deadline
	TestResults      []TestResult
	// Killed is every process of the run that a signal the runner didn't
	// send ended, such as a test binary the kernel killed when the
	// container ran out of memory (#979).
	Killed         []Kill
	CommandResults []CommandResult // non-nil for captured repository checks
	Problems       []string        // phase, build and worker failures retained in summaries
	// RunBudget and TestBudget are the limits the check ran under: its
	// whole run's and its shared test phase's, after any shorter override
	// (#487). Zero where no check started.
	RunBudget  time.Duration
	TestBudget time.Duration
	// AcceptanceOnly says the test phase ran only the plan's acceptance
	// tests, as a plan's check runs it, not the other tests of the packages
	// the plan touches (#487).
	AcceptanceOnly bool
}

// Kill is a process the runner started, a test binary, gofmt or a go
// command, that ended by a signal the runner didn't send. Inside the
// container that is most often the kernel's SIGKILL at the container's
// memory limit (#979). The runner doesn't watch the processes those start:
// a killed test2json, which go tool runs, reads as an interrupted
// conversion, a killed child of a test as the test's failure, and a killed
// compiler, linker or vet under go as go's own failure (#993's review).
type Kill struct {
	Phase   string `json:"phase"`
	Program string `json:"program"`
	// Package, Name and Shard are the test the process ran, if it ran one.
	Package    string `json:"package,omitempty"`
	Name       string `json:"name,omitempty"`
	Shard      int    `json:"shard,omitempty"`
	Signal     int    `json:"signal"`
	SignalName string `json:"signal_name,omitempty"`
	// MemoryLimit is the container's, as a person reads it.
	MemoryLimit string `json:"memory_limit,omitempty"`
	// OutOfMemory says the container's count of processes the kernel
	// killed for memory rose while the process ran.
	OutOfMemory bool `json:"out_of_memory,omitempty"`
}

// String says what was killed and by which signal. For SIGKILL, or when
// the kernel killed a process for memory while it ran, it names the
// container's memory limit, and it says the kernel killed this process
// only for SIGKILL when the kernel's count rose.
func (k Kill) String() string {
	s := k.words()
	if rest, ok := strings.CutPrefix(s, "the "); ok {
		s = "The " + rest
	}
	return s + "."
}

// words is String in the middle of a sentence.
func (k Kill) words() string {
	var what string
	switch {
	case k.Name != "" && k.Program == "test2json":
		what = "test2json, reading the output of " + k.Package + "/" + k.Name + ","
	case k.Name != "":
		what = "the test binary running " + k.Package + "/" + k.Name
	default:
		what = k.Program + ", in the " + k.Phase + " phase,"
	}
	if k.Shard != 0 {
		what = strings.TrimSuffix(what, ",") + fmt.Sprintf(" in shard %d", k.Shard)
		if strings.HasPrefix(what, "test2json") {
			what += ","
		}
	}
	signal := fmt.Sprintf("signal %d", k.Signal)
	if k.SignalName != "" {
		signal += " (" + k.SignalName + ")"
	}
	limit := "the container's memory limit"
	if k.MemoryLimit != "" {
		limit = "the container's " + k.MemoryLimit + " memory limit"
	}
	s := what + " was killed by " + signal
	switch {
	case k.OutOfMemory && k.Signal == int(syscall.SIGKILL):
		s += ": the kernel killed it when the sandbox's processes reached " + limit
	case k.OutOfMemory:
		// The kernel kills for memory only with SIGKILL, so the process it
		// killed was another one (#993's review).
		s += ", which the runner didn't send, while the kernel killed another of the sandbox's processes at " + limit
	case k.Signal == int(syscall.SIGKILL):
		s += ", which the runner didn't send; the kernel sends it when the sandbox's processes reach " + limit
	default:
		s += ", which the runner didn't send"
	}
	return s
}

// Passed says whether everything passed.
func (r Result) Passed() bool {
	if r.DeadlineExceeded || r.Interrupted || r.TimedOut || len(r.Killed) > 0 || len(r.Problems) > 0 || len(r.Gofmt) > 0 {
		return false
	}
	if r.CommandResults == nil && (!r.Vet || !r.Tests) {
		return false
	}
	for _, command := range r.CommandResults {
		if command.Status != "passed" && command.Status != "skipped" {
			return false
		}
	}
	if r.CommandResults == nil {
		for _, ok := range r.Accepted {
			if !ok {
				return false
			}
		}
	} else if len(r.missingEvidence()) > 0 {
		return false
	}
	for _, test := range r.TestResults {
		// Built-in Go runs keep their rule: a passing acceptance test may
		// skip a subtest. Configured acceptance needs every record passed.
		if r.CommandResults != nil && test.Phase == "accept" {
			if _, expected := r.Accepted[test.identity()]; !expected || test.Status != "passed" || test.Kind != "test" {
				return false
			}
		}
		if test.Status != "passed" && test.Status != "skipped" {
			return false
		}
	}
	return true
}

// missingEvidence is every configured acceptance identity without a
// unique runtime pass, including those no result names at all. Accepted's
// keys retain the expected identities; its booleans never supply evidence.
func (r Result) missingEvidence() []string {
	counts := map[string]int{}
	passed := map[string]bool{}
	for _, result := range r.TestResults {
		if result.Phase == "accept" {
			counts[result.identity()]++
			passed[result.identity()] = result.Status == "passed" && result.Kind == "test"
		}
	}
	var out []string
	for identity := range r.Accepted {
		if counts[identity] != 1 || !passed[identity] {
			out = append(out, identity)
		}
	}
	return out
}

// Failing is every acceptance test that didn't pass.
func (r Result) Failing() []string {
	var out []string
	if r.CommandResults != nil {
		failing := map[string]bool{}
		for _, result := range r.TestResults {
			if result.Phase == "accept" && result.Status != "passed" {
				failing[result.identity()] = true
			}
		}
		for _, identity := range r.missingEvidence() {
			failing[identity] = true
		}
		for identity := range failing {
			out = append(out, identity)
		}
		sort.Strings(out)
		return out
	}
	for t, ok := range r.Accepted {
		if !ok {
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out
}

var (
	// A marker ends its line wherever it starts on it, after the last line
	// of a step whose output doesn't end with a newline.
	markerLine = regexp.MustCompile(`(?m)@@invariant (\w+)=(\d+)$`)
	gofmtLine  = regexp.MustCompile(`(?m)^@@gofmt (.+)$`)
	testLine   = regexp.MustCompile(`(?m)^\s*--- (PASS|FAIL|SKIP): (Test\w+)`)
)

// Run copies the checkout at root, and runs gofmt, go vet, the tests of
// every package the change touches, and the plan's acceptance tests on the
// copy.
func (s Sandbox) Run(ctx context.Context, root string, plan *Plan) (Result, error) {
	if s.Checks != nil {
		return s.Checks.run(ctx, root)
	}
	if s.Repository != nil {
		return s.runRepository(ctx, root, plan)
	}
	if plan.Native() || plan != nil && plan.Execution != nil {
		result := unstartedAcceptance(plan)
		result.Problems = append(result.Problems, "native acceptance needs captured repository authority and an execution adapter")
		return result, nil
	}
	return s.run(ctx, root, plan, time.Now())
}

func (s Sandbox) run(ctx context.Context, root string, plan *Plan, started time.Time) (result Result, runErr error) {
	// Discovery has the ordinary limit until ownership establishes the
	// exception. Both deadlines count from the same entry time.
	end := started.Add(sandboxLimit(s.Timeout, SandboxTimeout))
	parent := ctx
	ownDeadline := true
	if parentEnd, ok := ctx.Deadline(); ok && parentEnd.Before(end) {
		ownDeadline = false
	}
	ctx, cancel := context.WithDeadline(ctx, end)
	defer cancel()
	report := func() {
		if !ownDeadline && result.DeadlineExceeded {
			result.DeadlineExceeded = false
			result.Interrupted = true
		}
		if ctx.Err() != nil {
			if result.Accepted == nil {
				result = parse(result.Output, plan)
			}
			if ownDeadline && errors.Is(ctx.Err(), context.DeadlineExceeded) {
				result.DeadlineExceeded = true
			} else {
				result.Interrupted = true
			}
			// A deadline is a failed check with partial results, so the test
			// tool can deliver the report even when staging never finished.
			runErr = nil
		}
	}
	names, err := sandboxFiles(ctx, root)
	if err != nil {
		defer report()
		return Result{}, err
	}
	dirs := plan.packagesIn(names)
	if err := ctx.Err(); err != nil {
		defer report()
		return Result{}, err
	}
	timeout, shardTimeout := sandboxBudgets(dirs)
	budget := sandboxBudget{sandboxLimit(s.Timeout, timeout), sandboxLimit(s.ShardTimeout, shardTimeout)}
	end = started.Add(budget.run)
	if parentEnd, ok := parent.Deadline(); ok {
		ownDeadline = !parentEnd.Before(end)
	}
	ctx, cancelRun := context.WithDeadline(parent, end)
	cancel()
	defer cancelRun()
	// Deferred before report, so it runs after report has settled result.
	defer func() {
		result.RunBudget, result.TestBudget, result.AcceptanceOnly = budget.run, budget.tests, s.acceptanceOnly
	}()
	defer report()
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	work, err := os.MkdirTemp("", "invariant-plumbing-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(work)
	src := filepath.Join(work, "src")
	if err := copyCheckoutFiles(ctx, root, src, names); err != nil {
		return Result{}, err
	}
	formatted, err := goFiles(ctx, s.Original, src, plan)
	if err != nil {
		return Result{}, err
	}
	added, err := addedGoTests(ctx, s.Original, src, plan)
	if err != nil {
		return Result{}, err
	}
	// A plan's check names no packages: the runner compiles the ones its
	// acceptance tests are in, and its test phase runs only those tests.
	var pkgs []string
	if !s.acceptanceOnly {
		for _, dir := range dirs {
			pkgs = append(pkgs, "./"+dir)
		}
	}
	// Stage the embedded runner separately from the checkout's code. The
	// config uses arrays, not shell words, for all paths and test names.
	runnerDir, err := os.MkdirTemp(src, ".invariant-runner-")
	if err != nil {
		return Result{}, err
	}
	if err := os.WriteFile(filepath.Join(runnerDir, "runner.py"), []byte(sandboxRunner), 0o600); err != nil {
		return Result{}, err
	}
	if err := os.WriteFile(filepath.Join(runnerDir, "compile.go"), []byte(sandboxCompileHelper), 0o600); err != nil {
		return Result{}, err
	}
	if err := os.WriteFile(filepath.Join(runnerDir, "standing.go"), []byte(goStandingTests), 0o600); err != nil {
		return Result{}, err
	}
	deadline, _ := ctx.Deadline()
	config := struct {
		Packages       []string `json:"packages"`
		Formatted      []string `json:"formatted"`
		Added          []string `json:"added"`
		Acceptance     []Test   `json:"acceptance"`
		Deadline       float64  `json:"deadline"`
		ShardTimeout   float64  `json:"shard_timeout"`
		Workers        int      `json:"workers"`
		AcceptanceOnly bool     `json:"acceptance_only"`
		MemoryLimit    string   `json:"memory_limit"`
	}{pkgs, formatted, added, plan.Tests, float64(deadline.UnixNano()) / 1e9, budget.tests.Seconds(), SandboxShards, s.acceptanceOnly, sandboxMemoryWords}
	data, err := json.Marshal(config)
	if err != nil {
		return Result{}, err
	}
	if err := os.WriteFile(filepath.Join(runnerDir, "config.json"), data, 0o600); err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	// With no network, a container's own hostname isn't in its hosts file,
	// so git, building an identity for a commit, waited five seconds on DNS
	// for every one. The repository's tests make hundreds of commits, and a
	// run of them outlived the agent's 15-minute tool limit (#100). Named
	// localhost, the container resolves itself at once.
	args := []string{"run", "--rm", "--init", "--network", "none", "--hostname", "localhost", "--memory", sandboxMemory, "--pids-limit", "1024",
		"-e", "GOTOOLCHAIN=local", "-e", "GOFLAGS=-mod=readonly -p=1", "-e", "GOMAXPROCS=2", "-e", "GOPROXY=off", "-e", "HOME=/tmp",
		"-e", "CGO_ENABLED=0", "-e", "GOMODCACHE=/gomod", "-e", "GOCACHE=/gocache",
		"-e", "GOFMT_FILES=" + strings.Join(formatted, " "), "-e", "TEST_PKGS=" + strings.Join(pkgs, " "),
		"-v", src + ":/src", "-v", s.ModCache + ":/gomod:ro"}
	for _, e := range sandboxGit {
		args = append(args, "-e", e)
	}
	// The code runs as the user who runs the sandbox, not as root, so what
	// it leaves in the build cache stays that user's to remove.
	if uid, gid := os.Getuid(), os.Getgid(); uid >= 0 && gid >= 0 {
		args = append(args, "--user", fmt.Sprintf("%d:%d", uid, gid))
	}
	cache := s.Cache
	if cache == "" {
		cache = filepath.Join(work, "cache")
	}
	if err := os.MkdirAll(cache, 0o777); err != nil {
		return Result{}, err
	}
	args = append(args, "-v", cache+":/gocache")
	// Docker merges its two output streams without preserving their order.
	// The runner also escapes child diagnostics before emitting any records.
	rel := filepath.Base(runnerDir)
	script := "exec 2>&1\ncd /src || exit 1\nexec python3 " + rel + "/runner.py " + rel + "/config.json\n"
	args = append(args, "-w", "/src", s.Image, "sh", "-c", script)
	var buf bytes.Buffer
	cmd := toolchain.Docker(ctx, args...)
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err = cmd.Run()
	result = parse(buf.String(), plan)
	if result.TestResults == nil && len(markerLine.FindAllStringSubmatch(result.Output, -1)) == 0 {
		result.Interrupted = true
		result.Problems = append(result.Problems, "The sandbox exited before reporting any checks.")
	}
	if result.DeadlineExceeded && ctx.Err() == nil {
		// An inner deadline can finish just before the host's cancellation.
		// Remove the container in that case too, including any descendants.
		for i, arg := range cmd.Args {
			if arg == "--name" && i+1 < len(cmd.Args) {
				cleanup, finish := context.WithTimeout(context.Background(), SandboxCleanupAllowance)
				toolchain.Docker(cleanup, "rm", "--force", cmd.Args[i+1]).Run()
				finish()
				break
			}
		}
	}
	if err != nil {
		result.Interrupted = true
		result.Problems = append(result.Problems, "The sandbox process failed: "+err.Error())
		var exit *exec.ExitError
		if ctx.Err() == nil && !errors.As(err, &exit) {
			return result, fmt.Errorf("running the sandbox: %w", err)
		}
	}
	return result, nil
}

// sandboxBudgets is the longest built-in budget among the packages a check
// selects, each an exact package: a separate child package such as
// internal/verify/pythongate doesn't select its parent's.
func sandboxBudgets(dirs []string) (time.Duration, time.Duration) {
	longest := sandboxBudget{SandboxTimeout, SandboxShardTimeout}
	for _, dir := range dirs {
		if b, ok := builtinBudgets[dir]; ok && b.tests > longest.tests {
			longest = b
		}
	}
	return longest.run, longest.tests
}

func sandboxLimit(override, limit time.Duration) time.Duration {
	if override > 0 && override < limit {
		return override
	}
	return limit
}

// packages is every Go package the change touches, as ./dir: each file's
// nearest directory holding Go files in the candidate, so a change to a
// page a package embeds tests that package, and a package the change
// deletes isn't tested (#298). CI runs every test before anything merges;
// the sandbox runs these, which is quick enough to build against.
func packages(ctx context.Context, src string, plan *Plan) ([]string, error) {
	files, err := sandboxWalk(ctx, src)
	if err != nil {
		return nil, err
	}
	var names []string
	for f := range files {
		names = append(names, f)
	}
	var out []string
	for _, dir := range plan.packagesIn(names) {
		out = append(out, "./"+dir)
	}
	return out, nil
}

// goFiles checks named Go files, the acceptance tests and the regression
// tests the build added in the plan's packages. The staged checkout
// includes those tests without adding them to the ratified plan. A test
// the original checkout holds is one the build may not edit, so it never
// blocks a build (#298). Without the original checkout to tell them apart,
// every test in a touched package is checked.
func goFiles(ctx context.Context, original, src string, plan *Plan) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	add := func(f string) {
		if !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	for f := range plan.Touches(0) {
		if strings.HasSuffix(f, ".go") {
			add(f)
		}
	}
	if original != "" {
		scope, err := checkoutRegressionScope(ctx, original, plan)
		if err != nil {
			return nil, err
		}
		files, err := sandboxWalk(ctx, src)
		if err != nil {
			return nil, err
		}
		var names []string
		for f := range files {
			names = append(names, f)
		}
		// As staging admits them, against the same original inventory.
		for _, f := range scope.Files(names) {
			if strings.HasSuffix(f, ".go") {
				add(f)
			}
		}
		sort.Strings(out)
		return out, nil
	}
	pkgs, err := packages(ctx, src, plan)
	if err != nil {
		return nil, err
	}
	for _, pkg := range pkgs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dir := filepath.Join(src, filepath.FromSlash(pkg))
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if !strings.HasSuffix(entry.Name(), "_test.go") || !entry.Type().IsRegular() {
				continue
			}
			rel, _ := filepath.Rel(src, filepath.Join(dir, entry.Name()))
			add(filepath.ToSlash(rel))
		}
	}
	sort.Strings(out)
	return out, nil
}

// addedGoTests is the Go test files the build added: the ones in src that
// staging admits as regression tests against the original checkout. The
// plan's own files, acceptance tests included, and every file the original
// holds are not among them. The runner judges the plan's acceptance tests
// and the packages' existing tests without these files (#869). Without the
// original checkout, none can be told apart.
func addedGoTests(ctx context.Context, original, src string, plan *Plan) ([]string, error) {
	if original == "" {
		return nil, nil
	}
	scope, err := checkoutRegressionScope(ctx, original, plan)
	if err != nil {
		return nil, err
	}
	files, err := sandboxWalk(ctx, src)
	if err != nil {
		return nil, err
	}
	var names []string
	for f := range files {
		names = append(names, f)
	}
	var out []string
	for _, f := range scope.Files(names) {
		if strings.HasSuffix(f, "_test.go") {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out, nil
}

// parse reads a run's output.
func parse(out string, plan *Plan) Result {
	r := Result{Output: out, Accepted: map[string]bool{}}
	for _, t := range plan.Tests {
		r.Accepted[t.File+":"+t.Name] = false
	}
	for _, m := range gofmtLine.FindAllStringSubmatch(out, -1) {
		r.Gofmt = append(r.Gofmt, strings.TrimPrefix(m[1], "./"))
	}
	codes := map[string][]int{}
	for _, m := range markerLine.FindAllStringSubmatch(out, -1) {
		n, _ := strconv.Atoi(m[2])
		codes[m[1]] = append(codes[m[1]], n)
	}
	r.Vet = len(codes["vet"]) == 1 && codes["vet"][0] == 0
	r.Tests = len(codes["test"]) == 1 && codes["test"][0] == 0
	structured, done := false, false
	results := map[string]TestResult{}
	for _, line := range strings.Split(out, "\n") {
		data, ok := strings.CutPrefix(line, "@@result ")
		if !ok {
			continue
		}
		var event struct {
			TestResult
			Kind       string `json:"kind"`
			Message    string `json:"message"`
			Program    string `json:"program"`
			Signal     int    `json:"signal"`
			SignalName string `json:"signal_name"`
			Memory     string `json:"memory_limit"`
			OOM        bool   `json:"out_of_memory"`
		}
		if json.Unmarshal([]byte(data), &event) != nil {
			continue
		}
		structured = true
		switch event.Kind {
		case "done":
			done = true
		case "deadline":
			r.DeadlineExceeded = true
			if event.Phase != "" {
				r.Problems = append(r.Problems, "Sandbox deadline exceeded during "+event.Phase+".")
			}
		case "interrupted":
			r.Interrupted = true
		case "killed":
			r.Killed = append(r.Killed, Kill{Phase: event.Phase, Program: event.Program, Package: event.Package, Name: event.Name, Shard: event.Shard,
				Signal: event.Signal, SignalName: event.SignalName, MemoryLimit: event.Memory, OutOfMemory: event.OOM})
		case "timeout":
			r.TimedOut = true
		case "problem":
			if event.Status == "timeout" {
				r.TimedOut = true
			}
			var details []string
			for _, part := range []string{event.Phase, event.Package, event.Name} {
				if part != "" {
					details = append(details, part)
				}
			}
			if event.Shard != 0 {
				details = append(details, fmt.Sprintf("shard %d", event.Shard))
			}
			details = append(details, event.Message)
			r.Problems = append(r.Problems, strings.Join(details, ": "))
		case "test":
			if event.Package == "" || event.Name == "" || (event.Phase != "test" && event.Phase != "accept") {
				continue
			}
			switch event.Status {
			case "passed", "failed", "skipped", "refused", "running", "killed", "not_run":
				key := event.Phase + "\x00" + event.Package + "\x00" + event.Name
				results[key] = event.TestResult
			}
		}
	}
	if structured {
		// The new runner's records are separate from all child diagnostics.
		// In particular, an ordinary pass cannot satisfy an acceptance replay.
		r.TestResults = make([]TestResult, 0, len(results))
		var keys []string
		for key := range results {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			t := results[key]
			r.TestResults = append(r.TestResults, t)
			if t.Phase == "accept" {
				accept := t.File + ":" + t.Name
				if _, ok := r.Accepted[accept]; ok {
					r.Accepted[accept] = t.Status == "passed"
				}
			}
		}
		if !done && !r.DeadlineExceeded {
			r.Interrupted = true
		}
		return r
	}
	// Retain the old transcript format for saved results and legacy fixtures.
	passed := map[string]string{}
	for _, m := range testLine.FindAllStringSubmatch(out, -1) {
		passed[m[2]] = m[1]
	}
	for _, t := range plan.Tests {
		// A test the run never reached, as when its package doesn't build,
		// didn't pass.
		r.Accepted[t.File+":"+t.Name] = passed[t.Name] == "PASS"
	}
	return r
}

// summaryNamed is how many passed or skipped tests a summary names when its
// run didn't pass.
const summaryNamed = 100

// Summary says what a run found, for an agent and for a person. It names
// every test that didn't pass, first. A passing run counts its passed and
// skipped tests by phase instead of naming them: a large package has
// thousands, more than an agent's tool result or a pull request holds
// (#408). A run that didn't pass names them after the rest, up to
// summaryNamed. TestResults keeps every record.
func (r Result) Summary() string {
	if r.CommandResults != nil {
		return r.repositorySummary()
	}
	var b strings.Builder
	switch {
	case r.Passed():
		b.WriteString("Everything passed: gofmt, go vet, the tests of every package the change touches, and every acceptance test.\n")
		b.WriteString(r.budgetLines())
	default:
		// A kill is said first, as what it was: not an interruption, an
		// unfinished test or a budget running out (#979).
		for _, k := range r.Killed {
			fmt.Fprintln(&b, k)
		}
		if r.DeadlineExceeded {
			b.WriteString("The sandbox deadline expired; partial results follow.\n")
		}
		if r.Interrupted {
			b.WriteString("The sandbox was interrupted before all checks finished.\n")
		}
		b.WriteString(r.budgetLines())
		if len(r.Gofmt) > 0 {
			fmt.Fprintf(&b, "gofmt would change: %s\n", strings.Join(r.Gofmt, ", "))
		}
		if !r.Vet {
			b.WriteString("go vet failed.\n")
		}
		if !r.Tests && len(r.Killed) > 0 {
			b.WriteString("Some tests failed, were killed, or didn't build.\n")
		} else if !r.Tests {
			b.WriteString("Some tests failed, or didn't build.\n")
		}
		if f := r.Failing(); len(f) > 0 {
			fmt.Fprintf(&b, "Acceptance tests that didn't pass: %s\n", strings.Join(f, ", "))
		}
	}
	for _, problem := range r.Problems {
		fmt.Fprintln(&b, problem)
	}
	name := func(t TestResult) {
		status := t.Status
		if status == "not_run" {
			status = "unstarted (not_run)"
		}
		fmt.Fprintf(&b, "%s %s/%s: %s", t.Phase, t.Package, t.Name, status)
		if t.Shard != 0 {
			fmt.Fprintf(&b, " (shard %d)", t.Shard)
		}
		b.WriteByte('\n')
	}
	var settled []TestResult
	for _, t := range r.TestResults {
		if t.Status == "passed" || t.Status == "skipped" {
			settled = append(settled, t)
		} else {
			name(t)
		}
	}
	if r.Passed() {
		var phases []string
		passed, skipped := map[string]int{}, map[string]int{}
		for _, t := range settled {
			if passed[t.Phase]+skipped[t.Phase] == 0 {
				phases = append(phases, t.Phase)
			}
			if t.Status == "passed" {
				passed[t.Phase]++
			} else {
				skipped[t.Phase]++
			}
		}
		for _, phase := range phases {
			fmt.Fprintf(&b, "%s: %d passed, %d skipped\n", phase, passed[phase], skipped[phase])
		}
		return b.String()
	}
	for i, t := range settled {
		if i == summaryNamed {
			fmt.Fprintf(&b, "…and %d more passed or skipped\n", len(settled)-i)
			break
		}
		name(t)
	}
	return b.String()
}

// budgetLines says which budget a check ran under and, when the budget cut
// it off, that it did (#487). A check that never started says nothing.
func (r Result) budgetLines() string {
	if r.RunBudget <= 0 {
		return ""
	}
	var b strings.Builder
	if r.TestBudget > 0 {
		fmt.Fprintf(&b, "The checks ran under a test budget of %s, inside a whole run of %s.\n", budgetWords(r.TestBudget), budgetWords(r.RunBudget))
	} else {
		fmt.Fprintf(&b, "The checks ran inside a whole run of %s.\n", budgetWords(r.RunBudget))
	}
	if r.AcceptanceOnly {
		b.WriteString("Of the packages the plan touches, only its acceptance tests ran, as a plan's check runs them.\n")
	}
	if r.TimedOut && r.TestBudget > 0 && r.testsStarted() {
		fmt.Fprintf(&b, "The test budget of %s ran out before the tests finished.\n", budgetWords(r.TestBudget))
	}
	if r.DeadlineExceeded {
		fmt.Fprintf(&b, "The whole run's %s ran out before the checks finished.\n", budgetWords(r.RunBudget))
	}
	return b.String()
}

// testsStarted says whether a check's test phase began. Built-in runs time
// out only in it. A configured check's shorter preparer allowance can run
// out before it, when no suite test or acceptance invocation has started.
func (r Result) testsStarted() bool {
	if r.CommandResults == nil {
		return true
	}
	for _, command := range r.CommandResults {
		if command.Phase == "test" && command.Status != "not_run" && command.Status != "skipped" {
			return true
		}
	}
	for _, test := range r.TestResults {
		if test.Phase == "accept" && test.Status != "not_run" {
			return true
		}
	}
	return false
}

// budgetWords is a budget as a person reads it: "25 minutes", or Go's
// duration where it isn't a whole number of minutes.
func budgetWords(d time.Duration) string {
	if d%time.Minute == 0 {
		if d == time.Minute {
			return "1 minute"
		}
		return fmt.Sprintf("%d minutes", d/time.Minute)
	}
	return d.Round(time.Second).String()
}

// Tail is the end of a run's output, which is where failures show, at most
// n bytes.
func (r Result) Tail(n int) string {
	if len(r.Output) <= n {
		return r.Output
	}
	return "…\n" + r.Output[len(r.Output)-n:]
}

// copyCheckout copies a checkout's tracked files and new ones git doesn't
// ignore, which is everything the build could have written. A directory
// that isn't a checkout is copied whole, but for .git.
func copyCheckout(ctx context.Context, root, dst string) error {
	names, err := sandboxFiles(ctx, root)
	if err != nil {
		return err
	}
	return copyCheckoutFiles(ctx, root, dst, names)
}

// sandboxFiles is the regular-file inventory both ownership and copying use.
func sandboxFiles(ctx context.Context, root string) ([]string, error) {
	var names []string
	if exec.CommandContext(ctx, "git", "-C", root, "rev-parse", "--show-prefix").Run() == nil && isTop(ctx, root) {
		out, err := exec.CommandContext(ctx, "git", "-C", root, "ls-files", "-z", "-c", "-o", "--exclude-standard").Output()
		if err != nil {
			return nil, fmt.Errorf("listing the checkout's files: %w", err)
		}
		names = strings.Split(strings.TrimRight(string(out), "\x00"), "\x00")
	} else {
		all, err := sandboxWalk(ctx, root)
		if err != nil {
			return nil, err
		}
		for f := range all {
			names = append(names, f)
		}
	}
	var regular []string
	for _, f := range names {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if f == "" {
			continue
		}
		info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(f)))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.Mode().IsRegular() {
			regular = append(regular, f)
		}
	}
	return regular, nil
}

func copyCheckoutFiles(ctx context.Context, root, dst string, names []string) error {
	for _, f := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		if f == "" {
			continue
		}
		from := filepath.Join(root, filepath.FromSlash(f))
		info, err := os.Lstat(from)
		if errors.Is(err, os.ErrNotExist) {
			continue // deleted in the checkout
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		to := filepath.Join(dst, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if err := copyFileContext(ctx, from, to, info.Mode().Perm()); err != nil {
			return err
		}
	}
	return nil
}

// isTop says whether root is the top of a git checkout, rather than a
// directory inside some other one.
func isTop(ctx context.Context, root string) bool {
	out, err := exec.CommandContext(ctx, "git", "-C", root, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return false
	}
	a, err1 := filepath.EvalSymlinks(strings.TrimSpace(string(out)))
	b, err2 := filepath.EvalSymlinks(root)
	return err1 == nil && err2 == nil && a == b
}

func copyFile(from, to string, perm os.FileMode) error {
	return copyFileContext(context.Background(), from, to, perm)
}

func copyFileContext(ctx context.Context, from, to string, perm os.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, sandboxReader{ctx, in}); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

type sandboxReader struct {
	ctx context.Context
	io.Reader
}

func (r sandboxReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

func sandboxWalk(ctx context.Context, dir string) (map[string]string, error) {
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(name string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return filepath.SkipDir
			}
		} else if entry.Type().IsRegular() {
			rel, _ := filepath.Rel(dir, name)
			files[filepath.ToSlash(rel)] = name
		}
		return nil
	})
	return files, err
}
