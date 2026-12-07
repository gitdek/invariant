package synth

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gitdek/invariant/internal/toolchain"
)

// Codex runs OpenAI's Codex CLI headlessly, with codex exec, its documented
// headless mode, on @gitdek's own Codex account (D-0028, D-0128). It takes
// every job Claude Code takes, under the same rules and limits (#153).
//
// Its home, CODEX_HOME, is one of its own, where its sign-in lives, and a
// run ignores any configuration there, so nothing of the user's own Codex
// settings, servers or history applies. Its only tools are its own and
// Invariant's MCP server, with only the job's tools on it. Codex's apps and
// plugins, which reach the services connected to the account, are off, and
// so is its web search.
// Its sandbox writes only in the workspace, with no network (D-0014), and
// a reviewer's reads only, with no server (D-0087). Its commands get only
// the environment's core variables, not its keys or tokens.
//
// Its agent has a shell, so its commands run under a permission profile of
// Codex's own (D-0138): they read only the workspace, the system's own
// files and the toolchains it names, write only in the workspace and the
// system's temporary directories, and reach no network. Everything else is
// denied, the home directory included, and Codex's home with its sign-in
// is kept there. Codex's own connection to its service, and Invariant's
// server, aren't sandboxed, so the agent still thinks and checks its work.
// Codex runs that share a sign-in go one at a time, whichever process runs
// them, since they can break each other's token refresh.
type Codex struct {
	Binary string // the codex CLI
	Home   string // CODEX_HOME: its sign-in, and nothing of the user's own configuration
	Model  string // -m; empty leaves Codex's own
	// Effort is Codex's reasoning effort, in the words D-0114 uses for
	// Claude Code's, from low to max, its highest. A job that names its
	// own effort, as a build's fallback run does, thinks at that instead
	// (D-0125).
	Effort string
	// MaxTurns caps the agent's steps, since codex exec keeps no cap of its
	// own: each message, command, file change or tool call is one.
	MaxTurns int
	// ToolTimeout is how long a call to Invariant's tool may take, in
	// seconds. A gate run takes minutes.
	ToolTimeout int
	// Reads are what its commands may read beyond the workspace and the
	// system's own files: the toolchains they build with (D-0138).
	Reads []string
	// GoModCache is Go's module cache, which its commands read to build Go
	// without the network.
	GoModCache string
	// wait is how a run waits before it tries its provider again, or nil
	// for the timer (#261).
	wait func(context.Context, time.Duration) error
}

// WithProviderWait returns c with wait in place of the timer a run waits on
// before it tries its provider again, as a test does to keep the minutes
// short; nil restores the timer. The waits the run asks for are the same.
func (c Codex) WithProviderWait(wait func(context.Context, time.Duration) error) Backend {
	c.wait = wait
	return c
}

// codexTurn lets one of this process's Codex runs go at a time (D-0138).
var codexTurn = make(chan struct{}, 1)

// turn waits for a run's turn (D-0138, D-0154): this process's first, then
// a lock on a file in Codex's home, which every process whose runs share
// that sign-in takes, a second watcher's or a synthesize run by hand. The
// lock goes with the file, so a process that dies gives it up. While it
// waits, it checks that the run's work is still wanted, and stops waiting
// when it isn't (#677). release gives the turn back.
func (c Codex) turn(ctx context.Context) (release func(), err error) {
	ticks, stop := wantedTicks(ctx)
	defer stop()
	for taken := false; !taken; {
		select {
		case codexTurn <- struct{}{}:
			taken = true
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticks:
			if err := StillWanted(ctx); err != nil {
				return nil, err
			}
		}
	}
	f, err := c.lockHome(ctx, ticks)
	if err != nil {
		<-codexTurn
		return nil, err
	}
	return func() { f.Close(); <-codexTurn }, nil
}

// lockHome takes the lock on Codex's home. It tries once a second, since a
// lock that blocks can't be called off, and checks that the run's work is
// still wanted at each of ticks. Processes take it in the order they asked
// (#805): a process's next run takes the lock the instant its last run frees
// it, so without the order another process, trying once a second, would
// wait for that process's whole queue.
func (c Codex) lockHome(ctx context.Context, ticks <-chan time.Time) (*os.File, error) {
	if err := os.MkdirAll(c.Home, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(c.Home, "invariant.lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	// Without a ticket, the lock alone still keeps runs apart.
	place, _ := takeTicket(filepath.Join(c.Home, "invariant-turns"))
	defer place.done()
	for {
		var err error = syscall.EWOULDBLOCK
		if place.first() {
			err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		}
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			f.Close()
			return nil, fmt.Errorf("codex's turn: %w", err)
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-ticks:
			if err := StillWanted(ctx); err != nil {
				f.Close()
				return nil, err
			}
		case <-time.After(time.Second):
		}
	}
}

// A ticket is a process's place in line for Codex's home (#805). It's named
// for when the process asked, and the process holds a lock on it while it
// waits, so a ticket nobody holds is a dead process's.
type ticket struct {
	dir, name string
	f         *os.File
}

// takeTicket joins the line in dir. The ticket is locked before it's renamed
// into place, so no one sees a live ticket unlocked.
func takeTicket(dir string) (*ticket, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	nonce := make([]byte, 8)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	name := fmt.Sprintf("%020d-%d-%x", time.Now().UnixNano(), os.Getpid(), nonce)
	draft := filepath.Join(dir, name+".new")
	f, err := os.OpenFile(draft, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		os.Remove(draft)
		return nil, err
	}
	if err := os.Rename(draft, filepath.Join(dir, name)); err != nil {
		f.Close()
		os.Remove(draft)
		return nil, err
	}
	return &ticket{dir: dir, name: name, f: f}, nil
}

// first says whether no live ticket is older than t, and removes the
// tickets of processes that died waiting. A nil ticket is always first.
func (t *ticket) first() bool {
	if t == nil {
		return true
	}
	entries, err := os.ReadDir(t.dir)
	if err != nil {
		return true
	}
	// ReadDir sorts by name, and names sort by when their process asked.
	for _, e := range entries {
		name := e.Name()
		if name >= t.name {
			break
		}
		if strings.HasSuffix(name, ".new") {
			continue
		}
		path := filepath.Join(t.dir, name)
		other, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			continue
		}
		err = syscall.Flock(int(other.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			os.Remove(path)
		}
		other.Close()
		if err != nil {
			return false
		}
	}
	return true
}

// done leaves the line. The ticket is removed before its lock goes, so no
// one finds it unlocked and takes it for a dead process's.
func (t *ticket) done() {
	if t == nil {
		return
	}
	os.Remove(filepath.Join(t.dir, t.name))
	t.f.Close()
}

// profile is the permission profile Codex's commands run under (D-0138):
// Codex's workspace profile, or its read-only one for a reviewer, with
// everything denied but the system's own files, the workspace and what the
// backend's Reads name. The user's temporary directory, where every
// agent's workspace is, is denied too, so a run reads no other's. Codex's
// minimal files include the shared temporary directories, /tmp among them,
// which its commands may also write.
func (c Codex) profile(readOnly bool, paths ...string) []string {
	base, fs := ":workspace", []string{`":root"="deny"`, `":minimal"="read"`, `":tmpdir"="deny"`}
	if readOnly {
		// The read-only profile reads everything, so once everything is
		// denied, the workspace is named again.
		base, fs = ":read-only", append(fs, `":workspace_roots"="read"`)
	}
	seen := map[string]bool{}
	for _, p := range append(c.reads(), paths...) {
		if seen[p] {
			continue
		}
		seen[p] = true
		fs = append(fs, tomlString(p)+`="read"`)
	}
	return []string{
		"-c", `default_permissions="invariant"`,
		"-c", `permissions.invariant.extends="` + base + `"`,
		"-c", "permissions.invariant.filesystem={" + strings.Join(fs, ", ") + "}",
	}
}

func (c Codex) reads() []string {
	reads := append([]string{}, c.Reads...)
	if c.GoModCache != "" {
		reads = append(reads, c.GoModCache)
	}
	return append(reads, c.codexDirs()...)
}

// codexDirs are where Codex's binary is, as it's run and as it really is.
// Codex runs itself under the profile to read a workspace's instructions,
// so its commands may read it too. A copy run that way can't read Codex's
// sign-in or reach the network any more than they can.
func (c Codex) codexDirs() []string {
	p, err := exec.LookPath(c.Binary)
	if err != nil {
		return nil
	}
	dirs := []string{filepath.Dir(p)}
	if real, err := filepath.EvalSymlinks(p); err == nil && filepath.Dir(real) != dirs[0] {
		dirs = append(dirs, filepath.Dir(real))
	}
	return dirs
}

// commandEnv is what the agent's commands get beyond the environment's core
// variables: a temporary directory of the run's own, tmp, which they may
// write, Go set to build offline, from the module cache, into a build cache
// there, and git kept from the home directory it can't read.
func (c Codex) commandEnv(tmp string) string {
	set := []string{"TMPDIR=" + tomlString(tmp), "GOCACHE=" + tomlString(filepath.Join(tmp, "go-build")), `GOPROXY="off"`, `GOFLAGS="-mod=mod"`, `GOTOOLCHAIN="local"`, `GIT_CONFIG_GLOBAL="/dev/null"`}
	if c.GoModCache != "" {
		set = append(set, "GOMODCACHE="+tomlString(c.GoModCache))
	}
	return "shell_environment_policy.set={" + strings.Join(set, ", ") + "}"
}

func (c Codex) Name() string { return "codex" }

// codexServer is Invariant's MCP server's name in Codex's configuration.
const codexServer = "invariant"

// codexOff are the Codex features no run gets (D-0037, D-0157): its
// apps and plugins, which reach the services connected to the account;
// browsing, computer use and image generation, which reach the network or
// the desktop from outside the sandbox; tool suggestions and skill
// installs, which fetch; and more agents, which would run outside the turn
// (D-0138) and the cap on steps.
var codexOff = []string{"apps", "plugins", "browser_use", "browser_use_external", "in_app_browser", "computer_use",
	"image_generation", "tool_suggest", "skill_mcp_dependency_install", "multi_agent"}

// disabling is codexOff as codex's flags.
func disabling() []string {
	var args []string
	for _, f := range codexOff {
		args = append(args, "--disable", f)
	}
	return args
}

func (c Codex) args(job Job, tmp string) ([]string, error) {
	args := []string{"exec", "--json",
		// Nothing in the Codex home's own configuration applies, and the
		// run keeps no session to resume.
		"--ignore-user-config", "--ephemeral",
		"--skip-git-repo-check",
	}
	args = append(append(args, disabling()...),
		// Codex's own web search runs on its service, outside the sandbox,
		// and Claude Code's agents get no web either (D-0037).
		"-c", `web_search="disabled"`,
		"-C", job.Workspace,
		"-c", `shell_environment_policy.inherit="core"`,
		"-c", c.commandEnv(tmp),
	)
	paths, err := jobReadOnlyPaths(job)
	if err != nil {
		return nil, err
	}
	args = append(args, c.profile(job.ReadOnly, paths...)...)
	if !job.ReadOnly {
		if len(job.GateServer) == 0 {
			return nil, errors.New("codex needs Invariant's MCP server for this job")
		}
		tools := job.Tools
		if len(tools) == 0 {
			tools = []string{"gate"}
		}
		timeout := int64(c.ToolTimeout)
		if timeout <= 0 {
			timeout = 900
		}
		if job.ToolTimeout < 0 {
			// Codex takes a finite duration. An uncut build uses the largest
			// whole-second timer representable by Go's execution clock.
			timeout = max(timeout, int64((1<<63-1)/time.Second))
		} else if job.ToolTimeout > 0 {
			seconds := int64(job.ToolTimeout / time.Second)
			if job.ToolTimeout%time.Second != 0 {
				seconds++
			}
			if seconds > timeout {
				timeout = seconds
			}
		}
		// Codex asks before an MCP call unless the server's tools are
		// approved, and codex exec never asks, so it would refuse every
		// call.
		server := fmt.Sprintf(`mcp_servers.%s={command=%s, args=%s, required=true, default_tools_approval_mode="approve", enabled_tools=%s, startup_timeout_sec=60, tool_timeout_sec=%d}`,
			codexServer, tomlString(job.GateServer[0]), tomlStrings(job.GateServer[1:]), tomlStrings(tools), timeout)
		args = append(args, "-c", server)
		// Codex filters inherited environment, so name both host settings in
		// the server's configuration, including an empty CPU default.
		env := []string{toolchain.ContainerCPUsEnv + "=" + tomlString(os.Getenv(toolchain.ContainerCPUsEnv))}
		if job.allowance != "" {
			env = append(env, ToolAllowanceEnv+"="+tomlString(job.allowance))
		}
		args = append(args, "-c", fmt.Sprintf("mcp_servers.%s.env={%s}", codexServer, strings.Join(env, ", ")))
	}
	if c.Model != "" {
		args = append(args, "-m", c.Model)
	}
	effort := job.Effort
	if effort == "" {
		effort = c.Effort
	}
	if effort != "" {
		args = append(args, "-c", "model_reasoning_effort="+tomlString(effort))
	}
	// The prompt comes last, and exec reads nothing more from its input.
	return append(args, "--", job.Prompt), nil
}

// tomlString is s as a TOML basic string, which JSON's string is.
func tomlString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// tomlStrings is a TOML array of basic strings, which JSON's array of
// strings is.
func tomlStrings(ss []string) string {
	if ss == nil {
		ss = []string{}
	}
	b, _ := json.Marshal(ss)
	return string(b)
}

// codexEnv is the environment codex runs in: the home where its sign-in
// lives, and what it needs to find its tools, and no keys or tokens.
func (c Codex) codexEnv() []string {
	env := []string{"CODEX_HOME=" + c.Home}
	for _, k := range []string{"PATH", "HOME", "USER", "LOGNAME", "TMPDIR", "LANG", "LC_ALL", "TERM"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// Run runs the job, trying again when Codex's provider is briefly
// unavailable (#261). Its attempts share the run's time, its cap on steps
// and its tool calls, and each gives its turn back when it ends, so the
// wait before the next holds up no other run.
func (c Codex) Run(ctx context.Context, job Job) (Usage, error) {
	if c.Home == "" {
		return Usage{}, errors.New("codex needs a home of its own, where its sign-in lives")
	}
	release, err := c.turn(ctx)
	if err != nil {
		return Usage{}, err
	}
	defer func() {
		if release != nil {
			release()
		}
	}()
	// The work may have stopped being wanted while the run waited, and then
	// its agent never starts (#677).
	if err := starting(ctx); err != nil {
		return Usage{}, err
	}
	// The run's time starts now that its first turn has come (D-0154). The
	// waits before its retries and its later turns all count against it.
	ctx, cancel := within(ctx, job)
	defer cancel()
	tools, err := newAllowance(job)
	if err != nil {
		return Usage{}, err
	}
	defer tools.close()
	job.allowance = tools.address()
	first := true
	return retrying(ctx, c.Name(), c.wait,
		func(spent Usage) try {
			defer func() {
				if release != nil {
					release()
					release = nil
				}
			}()
			steps := 0
			if c.MaxTurns > 0 {
				steps = c.MaxTurns - spent.Turns
			}
			before := tools.taken()
			t := c.attempt(ctx, job, steps, first)
			first = false
			tools.reconcile(&t.usage, before)
			return t
		},
		func(ctx context.Context) (err error) {
			release, err = c.turn(ctx)
			return err
		},
		func(total Usage, last error) error {
			if c.MaxTurns > 0 && total.Turns >= c.MaxTurns {
				return fmt.Errorf("%w: all %d of its steps were spent when its provider failed, so it can't try again: %v", ErrTooManyTurns, c.MaxTurns, last)
			}
			return nil
		})
}

// attempt runs codex once, under ctx, the run's deadline, stopping it after
// steps more steps when the run has a cap. The first attempt starts the
// transcript.
func (c Codex) attempt(ctx context.Context, job Job, steps int, first bool) try {
	// The agent's commands get a temporary directory of the attempt's own,
	// which holds their Go build cache, where the profile lets them write.
	// In the workspace, it would count as the agent's work.
	tmp, err := os.MkdirTemp("/tmp", "invariant-codex-")
	if err != nil {
		return try{err: err}
	}
	defer os.RemoveAll(tmp)
	args, err := c.args(job, tmp)
	if err != nil {
		return try{err: err}
	}
	run, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(run, c.Binary, args...)
	cmd.Dir = job.Workspace
	cmd.Env = c.codexEnv()
	// Given an input, exec reads it as more of the prompt.
	cmd.Stdin = nil
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return try{err: err}
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stopWatching, err := startProcessGroup(run, cmd)
	if err != nil {
		// A run whose deadline has passed starts nothing.
		return try{err: err, cut: ctx.Err() != nil}
	}
	defer stopWatching()
	// Codex's events carry no time and no workspace, which the live view
	// needs, so the transcript starts with the workspace, and each event is
	// stamped with when it came (#153).
	if first && job.Transcript != nil {
		start, _ := json.Marshal(map[string]string{"type": "invariant.workspace", "cwd": job.Workspace})
		job.Transcript.Write(append(stamped(start, time.Now()), '\n'))
	}
	usage, failure, readErr := readCodexStream(stdout, job.Transcript, steps, !job.ReadOnly)
	if readErr != nil {
		stop() // stop the agent, rather than wait for it
	}
	waitErr := cmd.Wait()
	usage.Backend, usage.Model = c.Name(), c.Model
	// A required server that doesn't start stops codex before the turn.
	if !job.ReadOnly && usage.GateTool == "" && strings.Contains(stderr.String(), "MCP servers failed") {
		usage.GateTool = "failed"
	}
	var why string
	switch {
	case readErr != nil:
	case usage.Outcome == "success":
		return try{usage: usage}
	case usage.Outcome == "":
		why = fmt.Sprintf("codex ended without finishing its turn: %v\n%s", waitErr, lastLines(stderr.String(), 20))
	default:
		why = "codex stopped: " + usage.Summary
		if diag := lastLines(stderr.String(), 20); diag != "" {
			why += "\n" + diag
		}
	}
	err = readErr
	if err == nil {
		err = errors.New(strings.TrimRight(why, "\n"))
	}
	// Codex fails its turn itself at the first reply that reaches the model's
	// output limit, so that failure is its loop guard's stop, which a build
	// falls back on (D-0257). Only the reason in the failed turn, or else in
	// its last error event, says so, never stderr, and it's never the
	// provider's failure. Like the provider's, it's why the attempt ended,
	// even when the run's deadline passed before the attempt saw it end.
	if readErr == nil && outputLimit(failure) {
		return try{usage: usage, err: fmt.Errorf("%w; %w", ErrOutputLimit, err)}
	}
	// The failed turn's own words, when codex gave any, alone say whether its
	// provider was why: what came before it on stderr is diagnostic only. A
	// provider's failure codex reported is why the attempt ended, even when
	// the run's deadline passed before the attempt saw it end.
	if readErr == nil && failure != "" && transient(failure) {
		return try{usage: usage, err: err, provider: true}
	}
	// Otherwise the run's deadline or its cancellation ended this attempt,
	// whatever codex said as it went.
	if cut := ctx.Err(); cut != nil {
		return try{usage: usage, err: fmt.Errorf("the run was cut off (%w): %w", cut, err), cut: true}
	}
	if failure == "" {
		failure = stderr.String()
	}
	return try{usage: usage, err: err, provider: readErr == nil && transient(failure)}
}

// Probe checks, before the factory runs Codex, that its sandbox holds as
// D-0138 needs: a command under a build's profile writes in its workspace,
// and can't read a file in Codex's home, where its sign-in lives, or one in
// the temporary directory where other runs' workspaces are. It runs no
// agent and spends nothing.
func (c Codex) Probe(ctx context.Context) error {
	if err := c.knowsFeatures(ctx); err != nil {
		return err
	}
	ws, err := os.MkdirTemp("", "invariant-codex-probe-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(ws)
	if err := os.MkdirAll(c.Home, 0o700); err != nil {
		return err
	}
	probe := filepath.Join(c.Home, "sandbox-probe")
	if err := os.WriteFile(probe, []byte("invariant\n"), 0o600); err != nil {
		return err
	}
	defer os.Remove(probe)
	sandbox := func(command ...string) error { return c.sandboxed(ctx, ws, command...) }
	if err := sandbox("/usr/bin/touch", filepath.Join(ws, "written")); err != nil {
		return fmt.Errorf("codex's sandbox didn't run a command under the factory's profile: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws, "written")); err != nil {
		return errors.New("a command in codex's sandbox couldn't write in its workspace")
	}
	// Codex runs itself under the profile to read a workspace's
	// instructions, so it must run there.
	if bin, err := exec.LookPath(c.Binary); err == nil {
		if err := sandbox(bin, "--version"); err != nil {
			return fmt.Errorf("codex can't run itself under the factory's profile, as it does to read a workspace's instructions: %v", err)
		}
	}
	if sandbox("/bin/cat", probe) == nil {
		return fmt.Errorf("a command in codex's sandbox read a file in its home, %s, where its sign-in lives. Keep Codex's home in your home directory, outside the temporary directories its commands may read", c.Home)
	}
	other, err := os.MkdirTemp("", "invariant-codex-probe-other-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(other)
	if err := os.WriteFile(filepath.Join(other, "probe"), []byte("invariant\n"), 0o600); err != nil {
		return err
	}
	if sandbox("/bin/cat", filepath.Join(other, "probe")) == nil {
		return errors.New("a command in codex's sandbox read a file in the temporary directory, where other runs' workspaces are")
	}
	return nil
}

// knowsFeatures checks that this Codex knows every feature a run turns
// off. Codex refuses one it doesn't know, so after an update that drops
// one, every run would fail before it starts (#221). Listing the features
// runs no agent and spends nothing.
func (c Codex) knowsFeatures(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, c.Binary, append(disabling(), "features", "list")...)
	cmd.Env = c.codexEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("codex won't turn off the features the factory's runs turn off, so every run would fail. Update codexOff in internal/synth/codex.go: %s", lastLines(strings.TrimSpace(string(out)), 3))
	}
	return nil
}

// sandboxed runs a command as a build's agent would, under the factory's
// profile with ws as its workspace, through codex sandbox, which runs no
// agent.
func (c Codex) sandboxed(ctx context.Context, ws string, command ...string) error {
	args := append([]string{"sandbox", "-P", "invariant", "-C", ws}, c.profile(false)...)
	cmd := exec.CommandContext(ctx, c.Binary, append(append(args, "--"), command...)...)
	cmd.Env = c.codexEnv()
	return cmd.Run()
}

// ErrTooManyTurns is a Codex run the factory stopped at its cap on steps,
// which codex exec doesn't keep itself.
var ErrTooManyTurns = errors.New("the agent took more steps than its cap allows, so the factory stopped it")

// ErrOutputLimit is a Codex run that ended because a reply reached the
// model's output limit. Codex has no need of Claude Code's guard, which
// counts two such replies in a row: it ends the turn itself at the first,
// for the Responses API's reason, max_output_tokens, and never tries it
// again. So that failure is Codex's loop guard's stop, which a build falls
// back on as it does on ErrThinkingLoop (D-0257).
var ErrOutputLimit = errors.New("the agent's reply ran out of room at the model's output limit, so Codex ended its turn")

// outputLimitReason is the reason Codex gives a turn that failed because a
// reply reached the model's output limit, in its words for an incomplete
// response: "Incomplete response returned, reason: max_output_tokens".
var outputLimitReason = regexp.MustCompile(`(?i)\breason: *max_output_tokens\b`)

// outputLimit says whether failure, the failed turn's message or else the
// last error event's, gives the output limit as its reason (D-0257).
func outputLimit(failure string) bool { return outputLimitReason.MatchString(failure) }

// ReadCodexStream reads codex exec's JSON events, copying each to
// transcript, into the same Usage Claude Code's run gives: its steps, its
// tool calls by kind, whether Invariant's server connected, how the run
// ended, its last message and its tokens. It stops early, with
// ErrTooManyTurns, once the agent takes more than maxTurns steps. gated
// says the run has Invariant's server, which Codex must start before the
// agent's turn does.
func ReadCodexStream(r io.Reader, transcript io.Writer, maxTurns int, gated bool) (Usage, error) {
	u, _, err := readCodexStream(r, transcript, maxTurns, gated)
	return u, err
}

// readCodexStream is ReadCodexStream, with what codex's events said of a
// turn that didn't succeed: the failed turn's message, or else its last
// error event's that isn't only Codex saying it's trying again (#261). It's
// "" when they said nothing.
func readCodexStream(r io.Reader, transcript io.Writer, maxTurns int, gated bool) (Usage, string, error) {
	u := Usage{ToolCalls: map[string]int{}}
	var lastError, lastFailure, failed string
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 1<<20), 64<<20)
	for scanner.Scan() {
		line := scanner.Bytes()
		if transcript != nil {
			transcript.Write(append(stamped(line, time.Now()), '\n'))
		}
		var ev struct {
			Type    string `json:"type"`
			Message string `json:"message"`
			Error   struct {
				Message string `json:"message"`
			} `json:"error"`
			Usage *Tokens `json:"usage"`
			Item  struct {
				Type   string `json:"type"`
				Text   string `json:"text"`
				Server string `json:"server"`
				Tool   string `json:"tool"`
				Status string `json:"status"`
			} `json:"item"`
		}
		if json.Unmarshal(line, &ev) != nil {
			continue
		}
		switch ev.Type {
		case "turn.started":
			// A required server that doesn't start stops the run before
			// the turn does.
			if gated {
				u.GateTool = "connected"
			}
		case "item.completed":
			switch it := ev.Item; it.Type {
			case "agent_message":
				u.Summary = it.Text
			case "reasoning", "todo_list", "error":
				continue // not a step
			case "mcp_tool_call":
				u.ToolCalls["mcp__"+it.Server+"__"+it.Tool]++
			case "command_execution":
				u.ToolCalls["shell"]++
			case "file_change":
				u.ToolCalls["edit"]++
			default:
				u.ToolCalls[it.Type]++
			}
			u.Turns++
			if maxTurns > 0 && u.Turns > maxTurns {
				u.Outcome = "error_max_turns"
				return u, "", ErrTooManyTurns
			}
		case "turn.completed":
			u.Outcome, u.Tokens = "success", ev.Usage
		case "turn.failed":
			u.Outcome, u.Summary, failed = "failed", ev.Error.Message, ev.Error.Message
		case "error":
			lastError = ev.Message
			if !progressNotice(ev.Message) {
				lastFailure = ev.Message
			}
		}
	}
	if u.Outcome == "failed" && u.Summary == "" {
		u.Summary = lastError
	}
	if u.Outcome == "" && lastError != "" {
		u.Summary = lastError
	}
	if failed == "" {
		failed = lastFailure
	}
	return u, failed, scanner.Err()
}

// stamped is a JSON event with when it came, as its first field. Anything
// else is left as it is.
func stamped(line []byte, at time.Time) []byte {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) < 2 || trimmed[0] != '{' {
		return append([]byte{}, line...)
	}
	out := []byte(`{"timestamp":"` + at.UTC().Format(time.RFC3339Nano) + `"`)
	if rest := bytes.TrimSpace(trimmed[1:]); len(rest) > 0 && rest[0] != '}' {
		out = append(out, ',')
	}
	return append(out, trimmed[1:]...)
}

// Tokens is what an agent's run used, where its agent counts tokens rather
// than cost, as Codex does on an account. The cached input is part of the
// input, and the reasoning part of the output.
type Tokens struct {
	Input       int `json:"input_tokens"`
	CachedInput int `json:"cached_input_tokens"`
	Output      int `json:"output_tokens"`
	Reasoning   int `json:"reasoning_output_tokens"`
}

// String says the tokens in a few words.
func (t Tokens) String() string {
	return strconv.Itoa(t.Input) + " tokens in, " + strconv.Itoa(t.Output) + " out"
}
