// Command invariant is the Invariant CLI.
//
//	invariant verify [-out DIR] DIR      run every gate check on a project
//	invariant synthesize [-out DIR] DIR  have a coding agent write the model and code, then gate them
//	invariant formalize [-out DIR] FILE  have a coding agent draft statements for a request
//	invariant watch -repo OWNER/NAME     turn the repository's issues into merged pull requests
//	invariant scope [-base REF] [HEAD]   check that a factory pull request stays in bounds
//	invariant check-repository [HEAD]    run a repository's committed checks and native acceptance
//	invariant check-macos [HEAD]         run the checks of a repository's parts that build on macOS, on macOS
//	invariant ratification -repo R DIR   check a factory project's ratification on GitHub
//	invariant pin DIR                    record the current statement text and layout as ratified
//	invariant pin -layout DIR...         migrate a lock ratified before layout pins
//	invariant trace FILE                 replay a counterexample trace
//	invariant decisions ...              record decisions and ask what rests on them
//	invariant mcp ...                    serve the gate, the check or the decision graph to an agent
//	invariant dashboard -repo OWNER/NAME serve a live view of the factory and its evidence
//	invariant ledger -repo OWNER/NAME    what each of the factory's issues took
//	invariant init [DIR]                 set up another repository's gate
//	invariant new OWNER/NAME             found a new project: repository, checkout, checks and gate
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gitdek/invariant/internal/dashboard"
	"github.com/gitdek/invariant/internal/factory"
	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/github"
	"github.com/gitdek/invariant/internal/mcp"
	"github.com/gitdek/invariant/internal/plumbing"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/receipt"
	"github.com/gitdek/invariant/internal/repository"
	"github.com/gitdek/invariant/internal/scope"
	"github.com/gitdek/invariant/internal/setup"
	"github.com/gitdek/invariant/internal/synth"
	"github.com/gitdek/invariant/internal/tlc"
	"github.com/gitdek/invariant/internal/toolchain"
	"github.com/gitdek/invariant/internal/verify"
)

const usage = `Invariant proves code against statements people ratified.

Usage:
  invariant verify [-out DIR] [-tlc-parallel N] PROJECT
                                               run every gate check and print the receipt
  invariant synthesize [-out DIR] PROJECT      have a coding agent write the model and code, then gate them
  invariant formalize [-out DIR] REQUEST.md    have a coding agent draft statements for a request
  invariant watch -repo OWNER/NAME [-once] [-app-id ID] [-agent A] [-language L] [-lease D] [-parallel N] [-check-parallel N]
                                               turn the repository's issues into merged pull requests
  invariant scope [-C DIR] [-base REF] [-issue N] [HEAD]
                                               check that a factory pull request stays in bounds
  invariant check-repository [-C DIR] [-base REF] [-issue N -repo OWNER/NAME] [HEAD]
                                               run committed repository checks and native acceptance
  invariant check-macos [-C DIR] [-base REF] [HEAD]
                                               run the committed checks of the parts that build on macOS, on macOS
  invariant ratification -repo OWNER/NAME PROJECT|PLAN...
                                               check factory projects' and plans' ratifications on GitHub
  invariant decisions COMMAND ...              record decisions and ask what rests on them
  invariant mcp [-decisions [-write]] ...      serve the gate, the check or the decision graph to a coding agent;
                                               invariant mcp -h lists its forms
  invariant pin PROJECT                        record the statements' current text and layout as ratified
  invariant pin -layout PROJECT...             give locks ratified before layout pins their layout pins,
                                               from the commit that recorded each one's ratification
  invariant trace FILE                         replay a counterexample trace
  invariant dashboard -repo OWNER/NAME [-repo OWNER/NAME]... [-work DIR]... [-addr HOST:PORT]
                                               serve a live view of the factory and its evidence
  invariant ledger -repo OWNER/NAME [-json]    what each of the factory's issues took: time, comments, spend
  invariant init [-repo OWNER/NAME] [-invariant COMMIT] [-projects DIR] [DIR]
                                               set up another repository's gate
  invariant new OWNER/NAME [-dir DIR] [-public] [-language go] [-spec FILE] [-invariant COMMIT]
                                               found a new project: its repository, checkout, starter, checks and gate
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var code int
	switch cmd, args := os.Args[1], os.Args[2:]; cmd {
	case "verify":
		code = verifyCmd(ctx, args)
	case "pin":
		code = pinCmd(args)
	case "trace":
		code = traceCmd(args)
	case "synthesize":
		code = synthesizeCmd(ctx, args)
	case "formalize":
		code = formalizeCmd(ctx, args)
	case "watch":
		code = watchCmd(ctx, args)
	case "scope":
		code = scopeCmd(ctx, args)
	case "check-repository":
		code = checkRepositoryCmd(ctx, args)
	case "check-macos":
		code = checkMacOSCmd(ctx, args)
	case "ratification":
		code = ratificationCmd(ctx, args)
	case "mcp":
		code = mcpCmd(ctx, args)
	case "dashboard":
		code = dashboardCmd(ctx, args)
	case "init":
		code = initCmd(args)
	case "new":
		code = newCmd(ctx, args)
	case "ledger":
		code = ledgerCmd(ctx, args)
	case "decisions":
		code = decisionsCmd(ctx, args)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "invariant: unknown command %q\n\n%s", cmd, usage)
		code = 2
	}
	os.Exit(code)
}

var verifyToolchain = toolchain.Ensure

func verifyCmd(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	out := fs.String("out", "", "write receipt.md, receipt.json, reader.json, reader.svg and traces/ to this directory")
	tlcParallel := fs.Int("tlc-parallel", 0, "lower the automatic TLC concurrency limit (0 selects automatically from Docker CPU and memory)")
	fs.Parse(args)
	if *tlcParallel < 0 {
		fmt.Fprintln(os.Stderr, "invariant: -tlc-parallel must not be negative")
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	// What needs no tools comes first, so a project the gate refuses says
	// why without Docker or TLC.
	if err := verify.Check(fs.Arg(0)); err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	tc, err := verifyToolchain(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	r, err := verify.Run(ctx, fs.Arg(0), *out, tc, verify.Options{TLCParallel: *tlcParallel})
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	md := receipt.Markdown(r)
	fmt.Print(md)
	if *out != "" {
		if err := receipt.Write(*out, r); err != nil {
			fmt.Fprintln(os.Stderr, "invariant:", err)
			return 2
		}
	}
	if !r.Passed {
		return 1
	}
	return 0
}

// asksForHelp says a command's one argument asks for help rather than
// naming a path, so pin -h and trace -h print the usage and succeed.
func asksForHelp(args []string) bool {
	return len(args) == 1 && (args[0] == "-h" || args[0] == "-help" || args[0] == "--help")
}

func pinCmd(args []string) int {
	if asksForHelp(args) {
		fmt.Print(usage)
		return 0
	}
	if len(args) > 0 && args[0] == "-layout" {
		return pinLayoutCmd(context.Background(), args[1:])
	}
	if len(args) != 1 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	p, err := project.Load(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	pinned := p.Lock.LayoutState()
	changed, err := p.Pin()
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	switch {
	case len(changed) > 0:
		fmt.Printf("Pinned the current text of: %s.\n", strings.Join(changed, ", "))
		if pinned != project.LayoutRatified {
			fmt.Println("The lock now pins every statement's layout with its text, and its proposal covers both (#814).")
		}
		fmt.Println("Pinning records a ratification. The decision it ratifies is recorded with `invariant decisions decide`.")
	case pinned == project.LayoutUnpinned:
		fmt.Println("Every pin already matches the statements' text. The lock pins no layout yet: `invariant pin -layout " + args[0] + "` adds its layout pins from the model at the commit that recorded its ratification, which needs no new ratification (#814).")
	default:
		fmt.Println("Every pin and layout pin already matches the statements.")
	}
	// A lock ratified by hand holds only for the proposal its decision's
	// ratify line names, so the person needs its hash (D-0208).
	if p.Lock.Ratified == nil {
		fmt.Println(pinHint(context.Background(), args[0], p.Lock.Decision, project.ProposalHash(p.Lock.Bounds, p.Lock.Statements)))
	}
	return 0
}

// pinLayoutCmd migrates the locks of projects ratified before layout pins
// (#814): each gains the layout pin of every statement, from the model at
// the commit that recorded its ratification, which changes no pin and no
// proposal. A lock that already pins its layouts is left as it is.
func pinLayoutCmd(ctx context.Context, dirs []string) int {
	if len(dirs) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	code := 0
	for _, dir := range dirs {
		p, err := project.Load(dir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "invariant: %s: %v\n", dir, err)
			code = 2
			continue
		}
		if state := p.Lock.LayoutState(); state != project.LayoutUnpinned {
			fmt.Printf("%s: the lock already pins its statements' layouts (%s).\n", dir, state)
			continue
		}
		commit, err := p.MigrateLayouts(ctx)
		if err != nil {
			fmt.Printf("❌ %s: %v\n", dir, err)
			code = 1
			continue
		}
		fmt.Printf("✅ %s: pinned the layout of %d statements, from the model at %s, which recorded the lock's ratification. Its pins and proposal are unchanged.\n", dir, len(p.Lock.Statements), commit)
	}
	return code
}

func traceCmd(args []string) int {
	if asksForHelp(args) {
		fmt.Print(usage)
		return 0
	}
	if len(args) != 1 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	b, err := os.ReadFile(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	var f tlc.TraceFile
	if err := json.Unmarshal(b, &f); err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	fmt.Printf("%s · %s", f.Module, f.Check)
	if f.Violated != "" {
		fmt.Printf(" · %s violated", f.Violated)
	}
	fmt.Println()
	for _, s := range f.States {
		fmt.Printf("\n%d  %s\n", s.Index, s.Action)
		names := make([]string, 0, len(s.TLA))
		for name := range s.TLA {
			names = append(names, name)
		}
		sort.Strings(names)
		changed := map[string]bool{}
		for _, c := range s.Changed {
			changed[c] = true
		}
		for _, name := range names {
			marker := "   "
			if changed[name] {
				marker = " * "
			}
			fmt.Printf("%s%s = %s\n", marker, name, s.TLA[name])
		}
	}
	switch {
	case f.Loop > 0:
		fmt.Printf("\nThen back to %d, forever.\n", f.Loop)
	case f.Stutters:
		fmt.Printf("\nThen nothing more happens, forever.\n")
	}
	return 0
}

func synthesizeCmd(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("synthesize", flag.ExitOnError)
	out := fs.String("out", "out/synthesis", "where the result, its receipt and the logs go")
	agent := fs.String("agent", "codex", "the coding agent that writes the model and code: codex, or claude-code to run Claude Code")
	model := fs.String("model", "opus", "the model Claude Code uses")
	effort := fs.String("effort", "max", "how hard Claude Code thinks: low, medium, high, xhigh or max")
	fallback := fs.String("fallback-effort", "xhigh", "the effort the agent runs at once more when the loop guard stops its first run, if it's below -effort; empty never runs it again")
	budget := fs.Float64("budget", 5, "cap on the agent's estimated cost for the run, in USD (claude --max-budget-usd)")
	turns := fs.Int("max-turns", 80, "cap on the agent's turns")
	runs := fs.Int("gate-runs", 4, "the most gate runs the agent gets: one attempt and three repairs")
	timeout := fs.Duration("timeout", 40*time.Minute, "wall-clock cap on the agent's run")
	claude := fs.String("claude", "claude", "the Claude Code CLI")
	cx := addCodexFlags(fs)
	draft := fs.Bool("draft", false, "start from the module's drafted model instead of a skeleton of the pinned definitions")
	fs.Parse(args)
	if !validAgent(*agent) {
		fmt.Fprintf(os.Stderr, "invariant: -agent is codex or claude-code, the coding agents Invariant can run, not %q\n", *agent)
		return 2
	}
	if !validEffort(*effort) {
		fmt.Fprintf(os.Stderr, "invariant: -effort is low, medium, high, xhigh or max, not %q\n", *effort)
		return 2
	}
	if err := cx.valid(); err != nil {
		fmt.Fprintf(os.Stderr, "invariant: %v\n", err)
		return 2
	}
	if *fallback != "" && !validEffort(*fallback) {
		fmt.Fprintf(os.Stderr, "invariant: -fallback-effort is empty, low, medium, high, xhigh or max, not %q\n", *fallback)
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	tc, err := toolchain.Ensure(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	var backend synth.Backend = synth.ClaudeCode{Binary: *claude, Model: *model, BudgetUSD: *budget, MaxTurns: *turns, Effort: *effort}
	top := *effort
	if *agent == "codex" {
		if backend, err = cx.ready(ctx, *cx.effort); err != nil {
			fmt.Fprintln(os.Stderr, "invariant:", err)
			return 2
		}
		top = *cx.effort
	}
	r, err := synth.Synthesize(ctx, synth.Options{
		Project: fs.Arg(0), Out: *out, Binary: self, GateRuns: *runs, Timeout: *timeout, Toolchain: tc, KeepModel: *draft,
		Backend:        backend,
		FallbackEffort: fallbackEffort(top, *fallback),
	})
	if r != nil && r.Final != nil {
		md := receipt.Markdown(r.Final)
		summary := synth.Summary(r) + md
		fmt.Print(summary)
		if err := os.WriteFile(filepath.Join(*out, "synthesis.md"), []byte(summary), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "invariant:", err)
			return 2
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		var outputErr *os.PathError
		if errors.As(err, &outputErr) {
			return 2
		}
		if r == nil || r.Final == nil {
			return 2
		}
	}
	if !r.Final.Passed {
		return 1
	}
	return 0
}

// mcpCmd serves the gate as an MCP tool for a synthesis agent. Every run
// checks a project assembled from the ratified project's protected files and
// the workspace's model and code, so the agent can't move the goalposts.
func mcpCmd(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	ratified := fs.String("ratified", "", "the original project, whose protected files every gate run uses")
	formal := fs.Bool("formalize", false, "serve the check tool to a formalizing agent, instead of the gate")
	maxRuns := fs.Int("max-runs", 4, "the most gate runs to allow")
	logPath := fs.String("log", "", "append a line per gate run to this file")
	graph := fs.Bool("decisions", false, "serve the decision graph's tools for the checkout at -C")
	dir := fs.String("C", ".", "with -decisions: the checkout")
	storePath := fs.String("store", "", "with -decisions: the store (default: the one on this machine)")
	write := fs.Bool("write", false, "with -decisions: let the agent record decisions and links; it never ratifies")
	plan := fs.Bool("plan", false, "serve the check tool to an agent drafting a plumbing plan, with the repository under WORKSPACE/repo")
	pipes := fs.Bool("plumbing", false, "serve the test tool to an agent building issue -issue's ratified plan, from the checkout at -ratified")
	issue := fs.Int("issue", 0, "with -plumbing: the issue whose plan is built")
	cache := fs.String("cache", "", "with -plan or -plumbing: a Go build cache to keep between test runs")
	checkQueue := fs.String("check-queue", "", "with -plan or -plumbing: the caller's check queue endpoint")
	checkBuild := fs.String("check-build", "", "with -plan or -plumbing: the registration on the check queue")
	issues := fs.Bool("issues", false, "serve the check tool to an agent drafting a PRD's plan of issues in WORKSPACE")
	parentPlan := fs.Int("parent-plan", 0, "with draft checks: the caller-authenticated parent plan's issue, or zero for an ordinary issue")
	draftEndpoint := fs.String("draft-context-endpoint", "", "with -formalize: caller draft context's loopback endpoint")
	draftToken := fs.String("draft-context-token", "", "with -formalize: caller draft context's bearer credential")
	draftSHA256 := fs.String("draft-context-sha256", "", "with -formalize: digest of the captured caller draft context")
	fs.Parse(args)
	reference := formalize.CheckContextReference{Endpoint: *draftEndpoint, Token: *draftToken, SHA256: *draftSHA256}
	if reference != (formalize.CheckContextReference{}) && (!*formal || *graph || *issues || *plan || *pipes || *ratified != "") {
		fmt.Fprintln(os.Stderr, "invariant: caller draft context requires -formalize alone")
		return 2
	}
	if (*checkQueue != "" || *checkBuild != "") && ((!*pipes && !*plan) || *checkQueue == "" || *checkBuild == "") {
		fmt.Fprintln(os.Stderr, "invariant: a check queue needs -plan or -plumbing, -check-queue and -check-build")
		return 2
	}
	if *graph {
		return decisionsMCP(ctx, *dir, *storePath, *write)
	}
	if *issues && fs.NArg() == 1 {
		server := mcp.Server{Name: "invariant", Version: "0.6", Tools: []mcp.Tool{issuesTool(fs.Arg(0), *maxRuns, *logPath, *parentPlan)}}
		if err := server.Serve(ctx, os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "invariant:", err)
			return 1
		}
		return 0
	}
	if (*plan || *pipes) && fs.NArg() == 1 {
		var sb plumbing.Sandbox
		var err error
		if *checkQueue != "" {
			sb.Checks = &plumbing.CheckClient{Address: *checkQueue, Build: *checkBuild}
		} else {
			sb, err = sandbox(ctx, *cache)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "invariant:", err)
			return 2
		}
		tool := planTool(fs.Arg(0), sb, *maxRuns, *logPath, *parentPlan)
		if *pipes {
			if *ratified == "" || *issue == 0 {
				fmt.Fprintln(os.Stderr, "usage: invariant mcp -plumbing -ratified CHECKOUT -issue N [-max-runs N] [-log FILE] [-cache DIR] WORKSPACE")
				return 2
			}
			tool = testTool(*ratified, *issue, fs.Arg(0), sb, *maxRuns, *logPath)
		}
		server := mcp.Server{Name: "invariant", Version: "0.5", Tools: []mcp.Tool{tool}}
		if err := server.Serve(ctx, os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "invariant:", err)
			return 1
		}
		return 0
	}
	if fs.NArg() != 1 || (*ratified == "") == !*formal {
		fmt.Fprintln(os.Stderr, "usage: invariant mcp (-ratified PROJECT | -formalize) [-max-runs N] [-log FILE] WORKSPACE\n       invariant mcp -decisions [-C DIR] [-store FILE] [-write]")
		return 2
	}
	ws := fs.Arg(0)
	var authority formalize.CheckContext
	if *formal {
		var err error
		authority, err = formalize.LoadCheckContext(ctx, reference, *parentPlan)
		if err != nil {
			fmt.Fprintln(os.Stderr, "invariant:", err)
			return 2
		}
	}
	tc, err := toolchain.Ensure(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	if *formal {
		server := mcp.Server{Name: "invariant", Version: "0.4", Tools: []mcp.Tool{checkTool(ws, tc, *maxRuns, *logPath, *parentPlan, authority)}}
		if err := server.Serve(ctx, os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "invariant:", err)
			return 1
		}
		return 0
	}
	p, err := project.Load(*ratified)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	server := mcp.Server{Name: "invariant", Version: "0.2", Tools: []mcp.Tool{modeledGateTool(p, ws, tc, *maxRuns, *logPath)}}
	if err := server.Serve(ctx, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 1
	}
	return 0
}

func modeledGateTool(p *project.Project, ws string, tc toolchain.Toolchain, maxRuns int, logPath string) mcp.Tool {
	calls := toolCalls("gate", maxRuns)
	return mcp.Tool{
		Name: "gate",
		Description: fmt.Sprintf("Run every check of Invariant's gate on your model and code. It reports what failed, "+
			"with TLC counterexamples and verifier errors. You have %d runs in total.", maxRuns),
		Schema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
		Call: func(ctx context.Context, _ json.RawMessage) (string, bool) {
			runs, err := calls(ctx)
			if err != nil {
				return "The gate couldn't count this run against your allowance, so it didn't run: " + err.Error(), true
			}
			if runs == 0 {
				return fmt.Sprintf("No gate runs left: you've used all %d.", maxRuns), true
			}
			dir, err := os.MkdirTemp("", "invariant-gate-")
			if err != nil {
				return "The gate couldn't start: " + err.Error(), true
			}
			defer os.RemoveAll(dir)
			proj, err := synth.Stage(p, ws, dir)
			if err != nil {
				return "The gate couldn't assemble your project: " + err.Error(), true
			}
			// The gate runs on a copy, so where a pinned statement's layout
			// moved is named from the ratified project (#814).
			r, err := verify.Run(ctx, proj, "", tc, verify.Options{Ratified: p.Dir})
			if err != nil {
				// The agent works on its own copy, not the gate's, and the
				// build's record, which keeps this log, is public (#922).
				err = verify.Public(err)
				if logPath != "" {
					synth.LogGateRun(logPath, synth.GateRun{Run: runs, Failed: []string{"couldn't run: " + err.Error()}, At: time.Now().UTC().Format(time.RFC3339)})
				}
				return fmt.Sprintf("The gate couldn't run: %v\n\n(Gate run %d of %d.)", err, runs, maxRuns), true
			}
			if logPath != "" {
				synth.LogGateRun(logPath, synth.GateRun{Run: runs, Passed: r.Passed, Failed: verify.Failed(r), At: time.Now().UTC().Format(time.RFC3339)})
			}
			return verify.Feedback(r) + fmt.Sprintf("\n\n(Gate run %d of %d.)", runs, maxRuns), false
		},
	}
}

// sandbox is where plumbing's tests run: the pinned Python image with the
// pinned Go toolchain, and this machine's module cache read-only.
func sandbox(ctx context.Context, cache string) (plumbing.Sandbox, error) {
	out, err := exec.CommandContext(ctx, "go", "env", "GOMODCACHE").Output()
	if err != nil {
		return plumbing.Sandbox{}, fmt.Errorf("finding the module cache: %w", err)
	}
	image, err := toolchain.PlumbingImage(ctx)
	if err != nil {
		return plumbing.Sandbox{}, err
	}
	return plumbing.Sandbox{Image: image, ModCache: strings.TrimSpace(string(out)), Cache: cache}, nil
}

// toolCalls counts a tool's calls, of the most max it allows, before each
// does any work: it returns which call one is, or 0 when none are left. A
// provider retry starts the server again for the same run (#261), so a run
// that starts it names where it keeps its tool calls, in the server's
// environment, and every server for the run counts there. Without that, as
// for a server run by hand, the server counts its own.
func toolCalls(tool string, max int) func(context.Context) (int, error) {
	if address := os.Getenv(synth.ToolAllowanceEnv); address != "" {
		return func(ctx context.Context) (int, error) { return synth.TakeToolCall(ctx, address, tool, max) }
	}
	var mu sync.Mutex
	n := 0
	return func(context.Context) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		if n >= max {
			return 0, nil
		}
		n++
		return n, nil
	}
}

// planTool checks the plan an agent drafts for a plumbing issue (D-0105):
// it holds together, and its acceptance tests fail on the code as it is,
// or its plan of issues holds together.
func planTool(ws string, sb plumbing.Sandbox, maxRuns int, logPath string, parentPlan int) mcp.Tool {
	calls := toolCalls("check", maxRuns)
	description := "Check the plan in plan.json and its acceptance tests under tests/ against the repository in repo/: the plan holds together, and every acceptance test fails on the code as it is. "
	if parentPlan == 0 {
		description += "Or check the plan of issues in issues.json against the plan-of-issues rules. "
	} else {
		description += formalize.StepPlanProblem(parentPlan) + " "
	}
	return mcp.Tool{
		Name:        "check",
		Description: fmt.Sprintf("%sYou have %d checks in total.", description, maxRuns),
		Schema:      map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
		Call: func(ctx context.Context, _ json.RawMessage) (string, bool) {
			runs, err := calls(ctx)
			if err != nil {
				return "The check couldn't be counted against your allowance, so it didn't run: " + err.Error(), true
			}
			if runs == 0 {
				return fmt.Sprintf("No checks left: you've used all %d.", maxRuns), true
			}
			if problem := checkStepDraft(ws, parentPlan, runs, maxRuns, logPath); problem != "" {
				return problem, true
			}
			if _, err := os.Stat(filepath.Join(ws, "plan.json")); err != nil {
				if _, err := os.Stat(filepath.Join(ws, "issues.json")); err == nil {
					return checkIssues(ws, runs, maxRuns, logPath), false
				}
				if _, err := os.Stat(filepath.Join(ws, "proposal.json")); err == nil {
					return fmt.Sprintf("There's no plan.json or issues.json, and proposal.json asks questions or says the issue is unsupported, so there's nothing to check. "+
						"If that's what you mean to send, you're done.\n\n(Check %d of %d.)", runs, maxRuns), false
				}
			}
			c, err := plumbing.Check(ctx, ws, filepath.Join(ws, "repo"), sb)
			if err != nil {
				return fmt.Sprintf("The plan couldn't be checked: %v\n\n(Check %d of %d.)", err, runs, maxRuns), true
			}
			if logPath != "" {
				run := synth.GateRun{Run: runs, Passed: c.Problem == "", At: time.Now().UTC().Format(time.RFC3339)}
				if c.Problem != "" {
					run.Failed = []string{c.Problem}
				}
				synth.LogGateRun(logPath, run)
			}
			return c.Feedback() + fmt.Sprintf("\n\n(Check %d of %d.)", runs, maxRuns), false
		},
	}
}

// issuesTool checks the plan of issues an agent drafts for a PRD (#112): it
// holds together as a plan a person can ratify.
func issuesTool(ws string, maxRuns int, logPath string, parentPlan int) mcp.Tool {
	calls := toolCalls("check", maxRuns)
	return mcp.Tool{
		Name: "check",
		Description: fmt.Sprintf("Check the plan of issues in issues.json: it has a name, a summary and 1 to %d issues, each with a title and a whole body that's "+
			"modeled, with a Project: line, or plumbing, with a Kind: plumbing line, and carries no /invariant command. You have %d checks in total.", formalize.MaxIssues, maxRuns),
		Schema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
		Call: func(ctx context.Context, _ json.RawMessage) (string, bool) {
			runs, err := calls(ctx)
			if err != nil {
				return "The check couldn't be counted against your allowance, so it didn't run: " + err.Error(), true
			}
			if runs == 0 {
				return fmt.Sprintf("No checks left: you've used all %d.", maxRuns), true
			}
			if problem := checkStepDraft(ws, parentPlan, runs, maxRuns, logPath); problem != "" {
				return problem, true
			}
			if _, err := os.Stat(filepath.Join(ws, "issues.json")); err != nil {
				if _, err := os.Stat(filepath.Join(ws, "proposal.json")); err == nil {
					return fmt.Sprintf("There's no issues.json, and proposal.json asks questions or says the issue is unsupported, so there's nothing to check. "+
						"If that's what you mean to send, you're done.\n\n(Check %d of %d.)", runs, maxRuns), false
				}
			}
			return checkIssues(ws, runs, maxRuns, logPath), false
		},
	}
}

func checkStepDraft(ws string, parentPlan, run, maxRuns int, logPath string) string {
	if err := formalize.CheckStepDraft(ws, parentPlan); err != nil {
		if logPath != "" {
			synth.LogGateRun(logPath, synth.GateRun{Run: run, Failed: []string{err.Error()}, At: time.Now().UTC().Format(time.RFC3339)})
		}
		return fmt.Sprintf("The draft can't be proposed: %v\n\n(Check %d of %d.)", err, run, maxRuns)
	}
	return ""
}

func checkIssues(ws string, run, maxRuns int, logPath string) string {
	plan, err := formalize.ReadIssues(ws)
	if logPath != "" {
		r := synth.GateRun{Run: run, Passed: err == nil, At: time.Now().UTC().Format(time.RFC3339)}
		if err != nil {
			r.Failed = []string{err.Error()}
		}
		synth.LogGateRun(logPath, r)
	}
	if err != nil {
		return fmt.Sprintf("The plan can't be proposed yet: %v.\n\n(Check %d of %d.)", err, run, maxRuns)
	}
	return fmt.Sprintf("The plan holds together: each of its %d issues has a title and a body that's modeled or plumbing, and none carries a command.\n\n(Check %d of %d.)",
		len(plan.Issues), run, maxRuns)
}

// testTool runs a plumbing build's checks for its agent: the ratified plan
// and its acceptance tests from the checkout at root, and the agent's
// changes to named files and regressions admitted by captured conventions.
func testTool(root string, n int, ws string, sb plumbing.Sandbox, maxRuns int, logPath string) mcp.Tool {
	// The original checkout tells the tests the agent adds from the ones it
	// may not edit, which never fail its formatting (#298).
	sb.Original = root
	calls := toolCalls("test", maxRuns)
	description := "Run gofmt on the files the change touches, go vet ./..., the tests of every package it touches, and the acceptance tests, on your changes to the plan's files and allowed new regression tests, in a sandbox with no network."
	if sb.Repository != nil || sb.Checks != nil {
		description = "Run the build's configured repository checks on staged changes to the plan's files and allowed new regression tests, offline. Report command or test failures and unfinished acceptance evidence."
	}
	return mcp.Tool{
		Name:        "test",
		Description: fmt.Sprintf("%s You have %d runs in total.", description, maxRuns),
		Schema:      map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
		Call: func(ctx context.Context, _ json.RawMessage) (string, bool) {
			runs, err := calls(ctx)
			if err != nil {
				return "The test run couldn't be counted against your allowance, so it didn't run: " + err.Error(), true
			}
			if runs == 0 {
				return fmt.Sprintf("No test runs left: you've used all %d.", maxRuns), true
			}
			lock, err := plumbing.ReadLockFile(root, n)
			if err != nil {
				return "The ratified plan can't be read: " + err.Error(), true
			}
			staged, err := os.MkdirTemp("", "invariant-plumbing-test-")
			if err != nil {
				return "The test run couldn't start: " + err.Error(), true
			}
			defer os.RemoveAll(staged)
			if err := plumbing.Stage(ctx, root, ws, &lock.Plan, staged); err != nil {
				return "Your changes couldn't be staged: " + err.Error(), true
			}
			r, err := sb.Run(ctx, staged, &lock.Plan)
			if err != nil {
				return fmt.Sprintf("The tests couldn't run: %v\n%s\n%s\n\n(Test run %d of %d.)", err, r.Summary(), r.Tail(8000), runs, maxRuns), true
			}
			if logPath != "" {
				synth.LogGateRun(logPath, synth.GateRun{Run: runs, Passed: r.Passed(), Failed: r.Failing(), At: time.Now().UTC().Format(time.RFC3339)})
			}
			return r.Summary() + "\n" + r.Tail(8000) + fmt.Sprintf("\n\n(Test run %d of %d.)", runs, maxRuns), false
		},
	}
}

// checkTool runs the gate's model checks on a formalizing agent's draft.
func checkTool(ws string, tc toolchain.Toolchain, maxRuns int, logPath string, parentPlan int, staged ...formalize.CheckContext) mcp.Tool {
	calls := toolCalls("check", maxRuns)
	authority := formalize.CheckContext{ParentPlan: parentPlan}
	if len(staged) > 0 {
		authority = staged[0]
	}
	session := formalize.NewCheckSession(authority)
	return mcp.Tool{
		Name: "check",
		Description: fmt.Sprintf("Pin the statements in proposal.json and run the gate's model checks on your draft: TLC, "+
			"the witnesses and the known bugs, then check view.json and compute its reader chart or size limitation and any required comparison against the captured baseline. With caller issue text, every modeled candidate must record every item in the issue's marked mistakes lists, and each recorded entry must occur in the issue or one person's comment, comparing words with whitespace collapsed. Missing and invented entries are all named, including for each option. Editable request and context files supply no authority. Legacy baselines missing a view require baseline/view.json at their original bounds. A fixed captured amendment view that refuses must be repaired in the project's saved .invariant/view.json in a separate change, followed by a new amendment issue; revising this issue cannot capture a view-only fix. Successful complete baseline checks are reused only in this checker session; candidate checks and comparisons run each time. It reports what failed, with counterexamples and view repair details. You have %d checks in total.", maxRuns),
		Schema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
		Call: func(ctx context.Context, _ json.RawMessage) (string, bool) {
			runs, err := calls(ctx)
			if err != nil {
				return "The check couldn't be counted against your allowance, so it didn't run: " + err.Error(), true
			}
			if runs == 0 {
				return fmt.Sprintf("No checks left: you've used all %d.", maxRuns), true
			}
			if problem := checkStepDraft(ws, parentPlan, runs, maxRuns, logPath); problem != "" {
				return problem, true
			}
			record := func(passed bool, failed ...string) {
				if logPath != "" {
					synth.LogGateRun(logPath, synth.GateRun{Run: runs, Passed: passed, Failed: failed, At: time.Now().UTC().Format(time.RFC3339)})
				}
			}
			p, r, err := session.Check(ctx, ws, tc)
			switch {
			case err != nil:
				record(false, "draft: "+err.Error())
				return fmt.Sprintf("The draft can't be checked: %v\n\n(Check %d of %d.)", err, runs, maxRuns), true
			case p.HasPreviews():
				record(true)
				return p.PreviewFeedback() + fmt.Sprintf("\n\n(Check %d of %d.)", runs, maxRuns), false
			case r == nil:
				record(true)
				return fmt.Sprintf("proposal.json asks questions or says the issue is unsupported (%d forks), so there's nothing "+
					"to model-check. If that's what you mean to send, you're done.\n\n(Check %d of %d.)", len(p.Forks), runs, maxRuns), false
			}
			record(r.Passed, verify.Failed(r)...)
			feedback := verify.Feedback(r)
			if p.Reader != nil {
				feedback += "\n\n" + p.ReaderFeedback()
			}
			return feedback + fmt.Sprintf("\n\n(Check %d of %d.)", runs, maxRuns), false
		},
	}
}

func formalizeCmd(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("formalize", flag.ExitOnError)
	out := fs.String("out", "out/formalize", "where the draft, the transcript and the check log go")
	agent := fs.String("agent", "codex", "the coding agent that drafts the statements: codex, or claude-code to run Claude Code")
	model := fs.String("model", "opus", "the model Claude Code uses")
	effort := fs.String("effort", "max", "how hard Claude Code thinks: low, medium, high, xhigh or max")
	budget := fs.Float64("budget", 3, "cap on the agent's estimated cost for the run, in USD (claude --max-budget-usd)")
	turns := fs.Int("max-turns", 60, "cap on the agent's turns")
	checks := fs.Int("checks", 4, "the most model checks the agent gets")
	timeout := fs.Duration("timeout", 25*time.Minute, "wall-clock cap on the agent's run")
	claude := fs.String("claude", "claude", "the Claude Code CLI")
	cx := addCodexFlags(fs)
	fs.Parse(args)
	if !validAgent(*agent) {
		fmt.Fprintf(os.Stderr, "invariant: -agent is codex or claude-code, the coding agents Invariant can run, not %q\n", *agent)
		return 2
	}
	if !validEffort(*effort) {
		fmt.Fprintf(os.Stderr, "invariant: -effort is low, medium, high, xhigh or max, not %q\n", *effort)
		return 2
	}
	if err := cx.valid(); err != nil {
		fmt.Fprintf(os.Stderr, "invariant: %v\n", err)
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	text, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	title, body, _ := strings.Cut(strings.TrimSpace(string(text)), "\n")
	req := formalize.Request{Repo: "local", Issue: 0, Title: strings.TrimLeft(title, "# "), Body: body, Author: "you"}
	tc, err := toolchain.Ensure(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	var backend synth.Backend = synth.ClaudeCode{Binary: *claude, Model: *model, BudgetUSD: *budget, MaxTurns: *turns, Effort: *effort}
	if *agent == "codex" {
		if backend, err = cx.ready(ctx, *cx.effort); err != nil {
			fmt.Fprintln(os.Stderr, "invariant:", err)
			return 2
		}
	}
	f := formalize.Formalizer{Backend: backend, Binary: self, CheckRuns: *checks, Timeout: *timeout, Toolchain: tc}
	r, err := f.Formalize(ctx, req, *out)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	fmt.Printf("%s, %d turns, about $%.2f by the agent's own estimate. Checks: %d.\n\n", r.Usage.Model, r.Usage.Turns, r.Usage.CostUSD, len(r.CheckRuns))
	switch p := r.Proposal; {
	case r.Problem != "":
		fmt.Println("No usable draft:", r.Problem)
		return 1
	case p.Unsupported != "":
		fmt.Println("Unsupported:", p.Unsupported)
	case len(p.Forks) > 0:
		for _, fork := range p.Forks {
			fmt.Printf("%s. %s\n", fork.ID, fork.Question)
			for _, o := range fork.Options {
				fmt.Printf("   %s. %s\n", o.ID, o.Says)
			}
		}
	default:
		fmt.Printf("Proposal %s for %s, within %v:\n", p.Hash, p.Name, p.Bounds)
		for _, s := range p.Statements {
			fmt.Printf("  %-12s %-9s %s\n", s.Name, s.Kind, s.Says)
		}
		fmt.Printf("\nChecked: TLC explored %d states; witnesses and known bugs as above. Draft in %s.\n", r.Report.Design.DistinctStates, *out)
	}
	return 0
}

func watchCmd(ctx context.Context, args []string) int {
	return watchWithFactory(ctx, args, nil)
}

// watchWithFactory shares flag validation with an injected startup, before
// credentials, tools or the repository are opened.
func watchWithFactory(ctx context.Context, args []string, start func(context.Context, *factory.Factory) int) int {
	// Keep the same factory from startup onward, so a signal during setup
	// closes admission before any work can start.
	f := &factory.Factory{}
	logger := log.New(os.Stderr, "invariant: ", log.LstdFlags)
	drains := make(chan os.Signal, 1)
	signal.Notify(drains, syscall.SIGUSR1)
	stopSignals, signalsDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(signalsDone)
		for {
			select {
			case <-drains:
				f.Drain()
				logger.Print("drain requested; admitted work will finish before the watcher stops")
			case <-stopSignals:
				return
			}
		}
	}()
	defer func() {
		signal.Stop(drains)
		close(stopSignals)
		<-signalsDone
	}()
	fs := flag.NewFlagSet("watch", flag.ExitOnError)
	repo := fs.String("repo", "", "the repository to watch, as owner/name")
	fs.StringVar(&f.DashboardURL, "dashboard-url", "", "HTTP(S) base of a dashboard serving this repository; enables compact modeled comments")
	every := fs.Duration("every", time.Minute, "how often to poll GitHub")
	once := fs.Bool("once", false, "poll once and exit")
	base := fs.String("base", "main", "the branch pull requests merge into")
	projects := fs.String("projects", "examples", "the directory new projects go in")
	language := fs.String("language", "go", "the code's language when an issue has no language label: go, typescript or python")
	cache, _ := os.UserCacheDir()
	work := fs.String("work", filepath.Join(cache, "invariant", "watch"), "where the clone, transcripts and logs go")
	agent := fs.String("agent", "codex", "the coding agent that drafts and builds an issue when neither it nor its project picks one: codex or claude-code")
	allowed := fs.String("agents", "codex", "the coding agents this watcher may run, comma-separated. It never runs Claude Code's CLI unless it's named here, as codex,claude-code")
	model := fs.String("model", "opus", "the model Claude Code uses")
	effort := fs.String("effort", "max", "how hard Claude Code thinks: low, medium, high, xhigh or max")
	fallback := fs.String("fallback-effort", "xhigh", "the effort a build's agent runs at once more when the loop guard stops its first run, if it's below -effort; empty never runs it again")
	fbudget := fs.Float64("formalize-budget", 3, "cap on a formalization's estimated cost, in USD")
	budget := fs.Float64("budget", 5, "cap on a synthesis's estimated cost, in USD")
	turns := fs.Int("max-turns", 80, "cap on an agent's turns")
	runs := fs.Int("gate-runs", 4, "the most gate runs a synthesis gets")
	timeout := fs.Duration("timeout", 40*time.Minute, "wall-clock cap on an agent's run")
	claude := fs.String("claude", "claude", "the Claude Code CLI")
	cx := addCodexFlags(fs)
	appID := fs.Int64("app-id", 0, "the factory's GitHub App; without one, the factory acts as whoever gh is logged in as")
	home, _ := os.UserHomeDir()
	appKey := fs.String("app-key", filepath.Join(home, ".config", "invariant", "factory.pem"), "the App's private key")
	leaseFor := fs.Duration("lease", 15*time.Minute, "how long the watcher's lease on the repository lasts, renewed once half has gone: over 2m and at least three polls; 0 watches without one")
	parallel := fs.Int("parallel", 3, "agent slots for drafts and builds, including reviews and repairs; commands and polling continue while full, even with 1")
	checkParallel := fs.Int("check-parallel", 1, "how many plumbing build sandbox checks may run at once, independently of -parallel and agents")
	fs.Parse(args)
	if err := factory.ValidateDashboardURL(f.DashboardURL); err != nil {
		fmt.Fprintf(os.Stderr, "invariant: %v\n", err)
		return 2
	}
	if !validAgent(*agent) {
		fmt.Fprintf(os.Stderr, "invariant: -agent is codex or claude-code, the coding agents Invariant can run, not %q\n", *agent)
		return 2
	}
	may, err := mayRun(*allowed, *agent)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invariant: %v\n", err)
		return 2
	}
	if !validEffort(*effort) {
		fmt.Fprintf(os.Stderr, "invariant: -effort is low, medium, high, xhigh or max, not %q\n", *effort)
		return 2
	}
	if err := cx.valid(); err != nil {
		fmt.Fprintf(os.Stderr, "invariant: %v\n", err)
		return 2
	}
	if *fallback != "" && !validEffort(*fallback) {
		fmt.Fprintf(os.Stderr, "invariant: -fallback-effort is empty, low, medium, high, xhigh or max, not %q\n", *fallback)
		return 2
	}
	if *repo == "" || fs.NArg() != 0 || *parallel < 1 || formalize.Languages[*language] == "" || (*leaseFor > 0 && (*leaseFor < 3*(*every) || *leaseFor <= 2*time.Minute)) {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	if *checkParallel < 1 {
		fmt.Fprintln(os.Stderr, "invariant: -check-parallel must be positive")
		return 2
	}
	f.Repository, f.Base, f.Projects, f.Language = *repo, *base, *projects, *language
	f.Work, f.Log = filepath.Join(*work, filepath.FromSlash(*repo), "issues"), logger.Printf
	f.Agent, f.LeaseFor, f.Parallel = *agent, *leaseFor, *parallel
	if start != nil {
		return start(ctx, f)
	}
	fail := func(err error) int { logger.Print(err); return 2 }
	checkQueue, err := plumbing.NewCheckQueue(*checkParallel)
	if err != nil {
		return fail(err)
	}
	defer checkQueue.Close()
	stopChecks := context.AfterFunc(ctx, func() { checkQueue.Close() })
	defer stopChecks()

	gh := github.Client{Repo: *repo}
	dir := filepath.Join(*work, filepath.FromSlash(*repo))
	clone := factory.Clone{Dir: filepath.Join(dir, "clone"), Remote: "https://github.com/" + *repo + ".git"}
	var bot, actor string
	if *appID != 0 {
		// The factory acts as its App's bot (D-0041): it comments, pushes and
		// merges with the App's installation token. Reading the repository
		// still uses your git credentials.
		app := &github.App{ID: *appID, KeyPath: *appKey, Repo: *repo}
		id, err := app.Identity(ctx)
		if err != nil {
			return fail(fmt.Errorf("the factory's App: %w", err))
		}
		if _, err := app.Token(ctx); err != nil {
			return fail(err)
		}
		gh.Token, clone.Token = app.Token, app.Token
		bot, actor = id.Login, id.Login
		clone.Name, clone.Email = id.Login, id.Email()
	} else {
		me, err := gh.Viewer(ctx)
		if err != nil {
			return fail(fmt.Errorf("gh must be logged in: %w", err))
		}
		actor = me.Login
		clone.Name, clone.Email = me.Name, fmt.Sprintf("%d+%s@users.noreply.github.com", me.ID, me.Login)
		if clone.Name == "" {
			clone.Name = me.Login
		}
	}
	// The factory merges only once invariant/gate passes, and with a merge
	// commit, so it doesn't start on a repository where its pull requests
	// never could merge.
	if err := clone.Ensure(ctx); err != nil {
		return fail(err)
	}
	if err := clone.Fetch(ctx); err != nil {
		return fail(err)
	}
	if err := checkRepositorySetup(ctx, gh, *repo, clone.Dir, "origin/"+*base); err != nil {
		return fail(err)
	}
	// Projects go where the repository's committed contract reserves them,
	// or its own checks would run over them (#937).
	if err := checkWatchProjects(ctx, clone.Dir, "origin/"+*base, *projects); err != nil {
		return fail(err)
	}
	// It runs whichever coding agent an issue or its project picks, among
	// the ones it may run, so it doesn't start unless it can run each one it
	// may be asked for: its own, and every one it may run that a project's
	// manifest names on the base branch (#153). It checks only the agents it
	// may run, so it never starts Claude Code's CLI unless -agents names it
	// (#207).
	codex := cx.backend(*cx.effort)
	known := map[string]setup.Agent{"claude-code": setup.ClaudeCode(*claude), "codex": setup.Codex(*cx.binary, *cx.home, codex.Probe)}
	checks := map[string]setup.Agent{}
	for _, name := range may {
		checks[name] = known[name]
	}
	if err := checkAgents(ctx, clone, *base, *agent, checks); err != nil {
		return fail(err)
	}
	// Another agent it may run runs for an issue only where it's ready:
	// Codex only where it's set up and its sandbox holds (D-0138). Otherwise
	// an issue that picks it is answered, as one that picks an agent the
	// watcher can't run is (#173).
	ready := []string{*agent}
	for _, name := range may {
		if name == *agent {
			continue
		}
		if err := setup.CheckAgents(ctx, []string{name}, checks); err != nil {
			logger.Printf("%s isn't ready, so issues that pick it are answered: %v", name, err)
			continue
		}
		ready = append(ready, name)
	}
	tc, err := toolchain.Ensure(ctx)
	if err != nil {
		return fail(err)
	}
	self, err := os.Executable()
	if err != nil {
		return fail(err)
	}
	sb, err := sandbox(ctx, "")
	if err != nil {
		return fail(err)
	}
	// Each request supplies its committed snapshot. The template retains only
	// host-owned dependency state, shared by planning, builds and repairs.
	f.RepositoryDependencies = plumbing.DependencyPreparer{
		CacheDir: filepath.Join(dir, "dependencies"), Platform: dependencyPlatform(),
	}
	// Each coding agent runs every role for the issues it takes: drafting,
	// building, and a plumbing plan's build and its review (#173). A
	// plumbing issue's plan is built with tests, not proofs, and a second
	// agent reviews it (D-0105). Only builds fall back (D-0125). Every draft
	// and build keeps its agent's public activity in its run's directory
	// before its workspace is cleaned up, for the dashboard's card once the
	// step has ended (#269).
	claudeCode := func(budget float64) synth.ClaudeCode {
		return synth.ClaudeCode{Binary: *claude, Model: *model, BudgetUSD: budget, MaxTurns: *turns, Effort: *effort}
	}
	backends := map[string][2]synth.Backend{"claude-code": {claudeCode(*fbudget), claudeCode(*budget)}, "codex": {codex, codex}}
	top := map[string]string{"claude-code": *effort, "codex": *cx.effort}
	runners := map[string]factory.Runners{}
	for _, name := range ready {
		drafts := dashboard.RecordActivity(backends[name][0], logger.Printf)
		builds := dashboard.RecordActivity(backends[name][1], logger.Printf)
		runners[name] = factory.Runners{
			Formalizer: formalize.Formalizer{Backend: drafts, Binary: self, CheckRuns: 4, Timeout: *timeout, Toolchain: tc, Sandbox: sb},
			Builder: factory.Synthesis{Options: synth.Options{Backend: builds, Binary: self, GateRuns: *runs, Timeout: *timeout, Toolchain: tc,
				FallbackEffort: fallbackEffort(top[name], *fallback)}},
			Plumbing: plumbing.Builder{Backend: builds, Reviewer: drafts, Binary: self, TestRuns: *runs + 2, Timeout: *timeout, Sandbox: sb, Checks: checkQueue,
				FallbackEffort: fallbackEffort(top[name], *fallback)},
		}
	}
	own, others := runners[*agent], map[string]factory.Runners{}
	for name, r := range runners {
		if name != *agent {
			others[name] = r
		}
	}
	f.Repository, f.GitHub, f.Repo = *repo, gh, clone
	f.Base, f.Projects, f.Check, f.Language, f.Self = *base, *projects, "invariant/gate", *language, bot
	f.Work, f.Log = filepath.Join(dir, "issues"), logger.Printf
	f.Agent, f.Formalizer, f.Builder, f.Plumbing, f.Agents = *agent, own.Formalizer, own.Builder, own.Plumbing, others
	f.Holder, f.LeaseFor, f.Parallel = factory.NewHolder(), *leaseFor, *parallel
	if err := f.Prepare(ctx); err != nil {
		return fail(err)
	}
	// What the factory is doing goes in a status file for the dashboard
	// (D-0049). It holds no secrets: the process, the repository, the
	// watcher's name on its lease, which the page follows, the account it
	// posts as, whose markers alone the page reads (#666), and the steps in
	// hand, each of which the page shows (D-0113), with the coding agent it
	// runs (#179) and the run's directory (#236). Issue, doing and since name
	// the longest-running step that's doing something. It also holds the
	// agent steps that ended last, with when they really ended, which outlive
	// the watcher: the next one starts from them (#269).
	statusPath := dashboard.StatusPath(*work, *repo)
	status := dashboard.Status{PID: os.Getpid(), Repo: *repo, Holder: f.Holder, Login: actor, Started: time.Now().UTC(), Every: every.Seconds(), Limit: timeout.Seconds()}
	if previous, err := dashboard.ReadStatus(statusPath); err != nil {
		logger.Printf("status: %v", err)
	} else if previous.Repo == *repo {
		status.Finished = previous.Finished
	}
	var statusMu sync.Mutex
	writeStatus := func(steps []dashboard.Step) {
		status.Update(steps, time.Now().UTC())
		if err := dashboard.WriteStatus(statusPath, status); err != nil {
			logger.Printf("status: %v", err)
		}
	}
	f.Activity = func(steps []factory.Step) {
		statusMu.Lock()
		defer statusMu.Unlock()
		writeStatus(statusSteps(steps))
	}
	f.Finished = func(s factory.Step) {
		statusMu.Lock()
		defer statusMu.Unlock()
		// Finished is heard under the factory's lock, so the steps still
		// running are the ones last written, less the one that ended. Its
		// agent ran under this watcher's limit.
		steps := make([]dashboard.Step, 0, len(status.Steps)+1)
		for _, step := range status.Steps {
			if step.Issue != s.Issue {
				steps = append(steps, step)
			}
		}
		ended := s.Ended.UTC()
		writeStatus(append(steps, dashboard.Step{Issue: s.Issue, Doing: s.Doing, Since: s.Since.UTC(), Agent: s.Agent, Run: s.Run, Ended: &ended, Limit: status.Limit}))
	}
	f.Activity(nil)
	// A watcher that stops says so, and leaves the steps that ended last for
	// the dashboard and the watcher after it.
	defer func() {
		statusMu.Lock()
		defer statusMu.Unlock()
		status.PID = 0
		writeStatus(nil)
	}()
	logger.Printf("watching %s as @%s; commits by %s <%s>", *repo, actor, clone.Name, clone.Email)
	if *once {
		// The poll's steps can run on after it returns, so it waits for them.
		err := f.Poll(ctx)
		f.Wait()
		if err != nil {
			return fail(err)
		}
		return 0
	}
	if err := f.Watch(ctx, *every); err != nil && ctx.Err() == nil {
		return fail(err)
	}
	return 0
}

// statusSteps is the running steps as the watcher's status file records
// them for the dashboard: each step's issue, what it's doing and since when,
// its agent and run, and, while it waits for one of the watcher's agent
// slots, since when it has waited and the issues whose steps hold the
// slots (#958). The factory takes that wait away in the same change that
// gives the step its slot, so the write that follows records it no more.
func statusSteps(steps []factory.Step) []dashboard.Step {
	running := make([]dashboard.Step, 0, len(steps))
	for _, s := range steps {
		step := dashboard.Step{Issue: s.Issue, Doing: s.Doing, Since: s.Since.UTC(), Agent: s.Agent, Run: s.Run}
		if s.Slot != nil {
			step.Slot = &dashboard.SlotWait{Since: s.Slot.Since.UTC(), Holders: slices.Clone(s.Slot.Holders)}
		}
		running = append(running, step)
	}
	return running
}

func scopeCmd(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("scope", flag.ExitOnError)
	base := fs.String("base", "origin/main", "the ref the pull request merges into")
	dir := fs.String("C", ".", "the git repository")
	issue := fs.Int("issue", 0, "the issue the pull request answers; only its ratification may amend an existing project")
	fs.Parse(args)
	head := "HEAD"
	if fs.NArg() == 1 {
		head = fs.Arg(0)
	}
	r, err := scope.Check(ctx, *dir, *base, head, *issue)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	if !r.OK() {
		fmt.Printf("❌ Out of scope:\n- %s\n", strings.Join(r.Problems, "\n- "))
		return 1
	}
	kind := "changes"
	if r.New {
		kind = "adds"
	}
	fmt.Printf("✅ In scope: it %s one project, %s, in %d files.\n", kind, r.Project, len(r.Files))
	return 0
}

func ratificationCmd(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("ratification", flag.ExitOnError)
	repo := fs.String("repo", os.Getenv("GITHUB_REPOSITORY"), "the repository ratifying comments must be in, as owner/name")
	fs.Parse(args)
	if fs.NArg() == 0 || *repo == "" {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	gh := github.Client{Repo: *repo}
	code := 0
	for _, dir := range fs.Args() {
		// A plumbing plan's record is checked the same way (D-0105).
		if plumbing.LockIssue(filepath.ToSlash(dir)) != 0 {
			b, err := os.ReadFile(dir)
			var lock *plumbing.Lock
			if err == nil {
				lock, err = plumbing.ReadLock(b)
			}
			if err == nil {
				err = settled(ctx, func() error { return factory.VerifyPlan(ctx, gh, *repo, *lock) })
			}
			if err != nil {
				fmt.Printf("❌ %s: %v\n", dir, err)
				code = 1
				continue
			}
			fmt.Printf("✅ %s: ratified by @%s on #%d (%s)\n", dir, lock.Ratified.By, lock.Ratified.Issue, lock.Ratified.Comment)
			continue
		}
		p, err := project.Load(dir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "invariant: %s: %v\n", dir, err)
			code = 2
			continue
		}
		// Only a new ratification changes a layout pin: a migrated one is
		// held to the commits that recorded the lock's proposal (#814).
		if err := project.CheckLayouts(ctx, dir, p.Lock); err != nil {
			fmt.Printf("❌ %s: its layout pins: %v\n", dir, err)
			code = 1
			continue
		}
		r := p.Lock.Ratified
		switch {
		case r == nil:
			hand, err := handRatified(ctx, dir, p.Lock)
			if err != nil {
				fmt.Printf("❌ %s: %v\n", dir, err)
				code = 1
				continue
			}
			fmt.Printf("✅ %s: ratified by hand by %s, as %s records (%s)%s\n", dir, hand.By, p.Lock.Decision, hand.Proposal, layoutNote(p.Lock))
		default:
			if err := settled(ctx, func() error { return factory.VerifyRatification(ctx, gh, *repo, p.Lock) }); err != nil {
				fmt.Printf("❌ %s: %v\n", dir, err)
				code = 1
				continue
			}
			fmt.Printf("✅ %s: ratified by @%s on #%d (%s)%s\n", dir, r.By, r.Issue, r.Comment, layoutNote(p.Lock))
		}
	}
	return code
}

// layoutNote says how a lock the ratification check passed pins its
// statements' layouts (#814).
func layoutNote(l project.Lock) string {
	switch l.LayoutState() {
	case project.LayoutRatified:
		return ", layout ratified"
	case project.LayoutMigrated:
		return ", layout migrated from the commit that recorded it"
	}
	return ", layout not pinned yet"
}

// ratificationWait is how long the ratification check waits before it asks
// GitHub again, times the number of tries so far.
var ratificationWait = 2 * time.Second

// settled runs check, and runs it again, at most twice more, when GitHub
// failed for a moment. The check reads one ratifying comment for every lock
// and plan, on every change, so one request GitHub couldn't answer in time
// failed CI's gate on a change that touched no lock (#827). A refusal, or an
// answer that doesn't ratify, is never asked for twice.
func settled(ctx context.Context, check func() error) error {
	var err error
	for try := 1; try <= 3; try++ {
		if err = check(); err == nil || !github.Transient(err) || try == 3 {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(time.Duration(try) * ratificationWait):
		}
	}
	return err
}

// agentDoor serves the agent's door on a loopback address (D-0066), with a
// new token written where only this account can read it.
func agentDoor(addr, dir string, s *dashboard.Server) (*http.Server, error) {
	host, _, err := net.SplitHostPort(addr)
	if ip := net.ParseIP(host); err != nil || (host != "localhost" && (ip == nil || !ip.IsLoopback())) {
		return nil, fmt.Errorf("the agent's door must be on a loopback address, not %q", addr)
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(b)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "agent.token")
	os.Remove(path)
	if err := os.WriteFile(path, []byte(token+"\n"), 0o600); err != nil {
		return nil, err
	}
	log.Printf("invariant: the agent's door is on %s, and its token is in %s", addr, path)
	return &http.Server{Addr: addr, Handler: s.AgentHandler(token), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: time.Minute, MaxHeaderBytes: 16 << 10}, nil
}

func dashboardCmd(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("dashboard", flag.ExitOnError)
	var repos []string
	fs.Func("repo", "a repository to show, as owner/name; repeat it to show more. The first is Invariant's own", func(v string) error {
		repos = append(repos, v)
		return nil
	})
	addr := fs.String("addr", "127.0.0.1:8484", "where to serve the page. Keep it on localhost, and share it through a tunnel")
	every := fs.Duration("every", 30*time.Second, "how often to read GitHub")
	base := fs.String("base", "main", "the branch the factory merges into")
	cache, _ := os.UserCacheDir()
	var works []string
	fs.Func("work", "a watcher's work directory, where it writes what it's doing; repeat it for each watcher, and the page follows the one that holds the lease, or else the one that's working (default "+filepath.Join(cache, "invariant", "watch")+")", func(v string) error {
		works = append(works, v)
		return nil
	})
	team := fs.String("access-team", "", "the Cloudflare Access team domain in front of /act, such as puglisij.cloudflareaccess.com. Without it, there's no /act")
	aud := fs.String("access-aud", "", "the AUD tag of the Access application that protects /act")
	agentAddr := fs.String("agent-addr", "", "serve the agent's door on this loopback address, such as 127.0.0.1:8485: a coding agent acting for @gitdek posts through the same narrow check as /act. The tunnel never publishes it. Empty turns it off")
	var emails []string
	fs.Func("access-email", "an email that may post commands from /act; repeat it for more", func(v string) error {
		emails = append(emails, v)
		return nil
	})
	fs.Parse(args)
	if len(repos) == 0 || fs.NArg() != 0 || (*team != "") != (*aud != "") || (*team != "" && len(emails) == 0) {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	if len(works) == 0 {
		works = []string{filepath.Join(cache, "invariant", "watch")}
	}
	logger := log.New(os.Stderr, "invariant: ", log.LstdFlags)
	s := &dashboard.Server{Branch: *base, Cache: filepath.Join(cache, "invariant", "dashboard"), Work: works[0], Works: works, Every: *every, Log: logger.Printf}
	if *team != "" {
		s.Access = &dashboard.Access{Team: *team, Audience: *aud, Emails: emails}
		logger.Printf("/act lets %s post commands, behind Cloudflare Access", strings.Join(emails, ", "))
	}
	if *agentAddr != "" {
		door, err := agentDoor(*agentAddr, filepath.Join(cache, "invariant", "dashboard"), s)
		if err != nil {
			logger.Print(err)
			return 1
		}
		go door.ListenAndServe()
		defer door.Close()
	}
	for _, r := range repos {
		s.Repos = append(s.Repos, &dashboard.Repo{Name: r, GitHub: github.Client{Repo: r}, Status: dashboard.StatusPath(works[0], r)})
	}
	// State graphs come from TLC, so they need Docker. Without it, the page
	// still shows everything else.
	if tc, err := toolchain.Ensure(ctx); err != nil {
		logger.Printf("no state graphs: %v", err)
	} else {
		s.Runner = &tlc.Runner{Image: tc.JavaImage, Jar: tc.TLCJar}
	}
	s.Start(ctx)
	srv := &http.Server{Addr: *addr, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: time.Minute, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 16 << 10}
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shut)
	}()
	logger.Printf("serving the dashboard for %s at http://%s", strings.Join(repos, " and "), *addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Print(err)
		return 2
	}
	return 0
}

// initCmd sets up another repository for the factory (D-0054): it writes the
// gate workflow, pinned to one commit of Invariant, and prints the steps only
// a person can take, filled in for the repository.
func initCmd(args []string) int {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	repo := fs.String("repo", "", "the repository, as owner/name, for the steps this prints (default: the one its origin remote names on GitHub)")
	ref := fs.String("invariant", buildCommit(), "the full commit of Invariant the repository's gate builds")
	force := fs.Bool("force", false, "replace a different gate workflow")
	projects := fs.String("projects", repository.DefaultProjectsDirectory, "the repository-relative directory reserved for modeled projects")
	fs.Parse(args)
	dir := "."
	switch fs.NArg() {
	case 0:
	case 1:
		dir = fs.Arg(0)
	default:
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	if *ref == "" {
		fmt.Fprintln(os.Stderr, noCommitToPin)
		return 2
	}
	if _, err := setup.Workflow(*ref); err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	if err := setup.CheckInitPaths(dir); err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	selectedProjects, guidance, err := setup.InitProjects(dir, *projects)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	// The gate's macOS job is written only for a retained contract with a
	// part that builds on macOS: a draft declares none (#929).
	macos, err := setup.InitMacOS(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	path, err := setup.WriteFor(dir, *ref, *force, len(macos) > 0)
	if err != nil {
		if errors.Is(err, setup.ErrExists) {
			err = fmt.Errorf("%w; manually upgrade using invariant init -invariant %s in a separate directory, review and merge its check-repository, scope and project/plan ratification steps with your custom workflow, then commit it to the base branch", err, *ref)
			if len(macos) > 0 {
				err = fmt.Errorf("%w. Copy %s into that directory first, so init writes the %s job for the parts that build on macOS too", err, repository.Path, setup.MacOSCheck)
			}
		}
		if path != "" {
			err = fmt.Errorf("%s: %w", path, err)
		}
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	kept, unresolved, err := setup.WriteRepositoryWithProjects(dir, selectedProjects)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant: .invariant/repository.json:", err)
		return 2
	}
	if kept {
		fmt.Println("Kept existing .invariant/repository.json unchanged, including with -force.")
	} else {
		fmt.Println("Drafted .invariant/repository.json from checkout evidence without running repository commands.")
		if len(unresolved) > 0 {
			fmt.Printf("Unresolved requirements (%d):\n", len(unresolved))
			for _, issue := range unresolved {
				fmt.Printf("- %s\n", issue)
			}
		}
	}
	if *repo == "" {
		*repo = originRepo(dir)
	}
	fmt.Printf("\nThe gate owns modeled projects in %q. Repository checks use private copies without this directory. Conformance drivers keep their .ts imports because the gate runs them with its TypeScript toolchain and Node's explicit file extensions. Application TypeScript and ESLint configuration is left untouched.\n", selectedProjects)
	for _, advice := range guidance {
		fmt.Println(advice)
	}
	if *repo == "" {
		*repo = "OWNER/NAME"
	}
	language := ""
	for _, f := range projectFiles {
		if _, err := os.Stat(filepath.Join(dir, f.name)); err == nil {
			language = " -language " + f.language
			break
		}
	}
	// A contract with a part that builds on macOS gets the gate's macOS job,
	// and both jobs are required.
	onMac, require := "", "Require invariant/gate on main, and allow merge commits. GitHub then refuses any merge the gate didn't pass, yours included. app_id 15368 is GitHub Actions, so only the workflow's own check counts. The factory merges with a merge commit:"
	if len(macos) > 0 {
		onMac = fmt.Sprintf(" Its %s job builds, vets and tests the parts the contract says build on macOS (%s) on a hosted macOS runner, since Linux skips the files only macOS builds.", setup.MacOSCheck, strings.Join(macos, ", "))
		require = "Require invariant/gate and " + setup.MacOSCheck + " on main, and allow merge commits. GitHub then refuses any merge either job didn't pass, yours included. app_id 15368 is GitHub Actions, so only the workflow's own checks count. The factory merges with a merge commit once invariant/gate passes. Until " + setup.MacOSCheck + " has passed too, GitHub refuses that merge, and the factory leaves the pull request for a person:"
	}
	// The commands aren't indented, so the heredoc still ends when it's
	// pasted.
	fmt.Printf(`Wrote %s. CI will build Invariant at %s and run its gate on every pull request.%[7]s

Next:

1. Commit the workflow and push it. The factory can't change CI, so a person does. The projects directory needn't exist: the factory makes it with the first project.

2. %[8]s

gh api -X PUT repos/%[3]s/branches/main/protection --input - <<'EOF'
%[5]s
EOF
gh api -X PATCH repos/%[3]s -F allow_merge_commit=true

3. Run the factory. It acts as you, through gh:

invariant watch -repo %[3]s -projects %[6]s%[4]s

4. Optionally, have it act as its own bot, through a GitHub App: set one up as https://github.com/gitdek/invariant/blob/main/docs/factory-app.md says, add %[3]s to its installation, and add -app-id with the App's ID to the command above.
`, setup.WorkflowPath, (*ref)[:12], *repo, language, setup.ProtectionFor(len(macos) > 0), shellQuoteProjects(selectedProjects), onMac, require)
	fmt.Println("\nReview .invariant/repository.json and complete every unresolved requirement, including ownership, toolchains and all six check fields. Remove the draft-only unresolved field only after completing it. Commit the reviewed configuration to the base branch; check-repository reads committed base evidence. The generated gate runs configured repository checks, scope, project and plan ratification, and modeled verification. External plumbing remains disabled until the reviewed contract and capable gate are committed on the authoritative base. Configured issues then use native Go, pytest, Vitest and Jest tests under captured repository rules; trusted changes stay drafts for a person. Without a committed contract, intake runs no agent and creates no branch. To upgrade an existing gate, generate this pinned template with invariant init in a separate directory, review and merge these steps with your custom workflow, and commit the result to the base branch; init never replaces a different workflow without -force.")
	return 0
}

func shellQuoteProjects(dir string) string {
	if strings.IndexFunc(dir, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_./-", r))
	}) < 0 {
		return dir
	}
	return "'" + strings.ReplaceAll(dir, "'", "'\"'\"'") + "'"
}

// noCommitToPin is what init and new say when -invariant has no default: the
// binary records no commit of Invariant for the gate to build.
const noCommitToPin = "invariant: this binary doesn't know which commit of Invariant it was built from, so there's no commit to pin the gate to, and it wrote nothing. " +
	"go run records none, and neither does a build from a checkout with changes. " +
	"Build invariant from a clean checkout of a commit that's on GitHub, or pass -invariant with a full commit hash."

// projectFiles tell a repository's language by the file at its root. The
// first one there decides.
var projectFiles = []struct{ name, language string }{
	{"go.mod", "go"}, {"package.json", "typescript"}, {"pyproject.toml", "python"},
}

// originRepo is the repository on GitHub that dir's origin remote names, as
// owner/name, or "" when it names none there.
func originRepo(dir string) string {
	out, err := exec.Command("git", "-C", dir, "remote", "get-url", "origin").Output()
	if err != nil {
		return ""
	}
	return setup.GitHubRepo(strings.TrimSpace(string(out)))
}

// buildCommit is the commit this binary was built from, when go build
// recorded one from a clean checkout.
func buildCommit() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	var rev string
	for _, s := range info.Settings {
		switch {
		case s.Key == "vcs.revision":
			rev = s.Value
		case s.Key == "vcs.modified" && s.Value == "true":
			return ""
		}
	}
	return rev
}

// ledgerCmd prints what each of the factory's issues took (D-0048, 5.4):
// its factory time, the time it waited on people, their comments, the
// agents' estimated spend and the gate runs synthesis used. It reads them
// from the factory's own posts, so older issues show what was recorded.
func ledgerCmd(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("ledger", flag.ExitOnError)
	repo := fs.String("repo", "", "the repository, as owner/name")
	asJSON := fs.Bool("json", false, "print JSON instead of a table")
	fs.Parse(args)
	if *repo == "" || fs.NArg() != 0 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	gh := github.Client{Repo: *repo}
	all, err := gh.Issues(ctx, "")
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant:", err)
		return 2
	}
	var issues []github.Issue
	for _, is := range all {
		if factory.Takes(is) {
			issues = append(issues, is)
		}
	}
	sort.Slice(issues, func(i, j int) bool { return issues[i].Number < issues[j].Number })
	type row struct {
		Issue  int             `json:"issue"`
		Title  string          `json:"title"`
		State  string          `json:"state"`
		Merged bool            `json:"merged"`
		Took   factory.Numbers `json:"numbers"`
	}
	var rows []row
	for _, is := range issues {
		comments, err := gh.Comments(ctx, is.Number)
		if err != nil {
			fmt.Fprintln(os.Stderr, "invariant:", err)
			return 2
		}
		t := factory.ThreadFrom(is, comments, "")
		post, ok := t.State()
		if !ok {
			continue
		}
		end := time.Now()
		if is.State == "closed" {
			end, _ = time.Parse(time.RFC3339, post.Comment.CreatedAt)
		}
		n := factory.NumbersOf(t, end)
		if post.Marker.Numbers != nil {
			n = *post.Marker.Numbers
		}
		rows = append(rows, row{Issue: is.Number, Title: is.Title, State: post.Marker.Kind, Merged: post.Marker.Kind == factory.KindMerged, Took: n})
	}
	if *asJSON {
		b, _ := json.MarshalIndent(rows, "", "  ")
		fmt.Println(string(b))
		return 0
	}
	fmt.Printf("%-6s %-10s %9s %9s %8s %8s %6s  %s\n", "ISSUE", "STATE", "FACTORY", "PEOPLE", "COMMENTS", "SPEND", "GATE", "TITLE")
	for _, r := range rows {
		spend := "-"
		if r.Took.SpendUSD > 0 {
			spend = fmt.Sprintf("$%.2f", r.Took.SpendUSD)
		}
		fmt.Printf("#%-5d %-10s %9s %9s %8d %8s %6d  %s\n", r.Issue, r.State, clock(r.Took.FactorySeconds), clock(r.Took.PeopleSeconds), r.Took.PeopleComments, spend, r.Took.GateRuns, r.Title)
	}
	return 0
}

// clock is a duration as hours and minutes, or minutes and seconds.
func clock(secs int) string {
	if secs >= 3600 {
		return fmt.Sprintf("%dh%02dm", secs/3600, secs%3600/60)
	}
	return fmt.Sprintf("%dm%02ds", secs/60, secs%60)
}

// efforts are the efforts Claude Code takes, from the least to the most.
var efforts = []string{"low", "medium", "high", "xhigh", "max"}

// codexEfforts are the efforts Codex takes, lowest first: Claude Code's, and
// ultra, gpt-6-astra's highest (#207).
var codexEfforts = append(slices.Clone(efforts), "ultra")

// validEffort says whether e is an effort Claude Code takes.
func validEffort(e string) bool { return slices.Contains(efforts, e) }

// checkAgents checks that the watcher can run each coding agent it may be
// asked for: own, its own, and every one a project's manifest names on base.
// can is how it checks each agent it can run (#153).
func checkAgents(ctx context.Context, clone factory.Clone, base, own string, can map[string]setup.Agent) error {
	if err := clone.Fetch(ctx); err != nil {
		return err
	}
	ref := "origin/" + base
	paths, err := clone.Manifests(ctx, ref)
	if err != nil {
		return err
	}
	need := []string{own}
	for _, p := range paths {
		b, err := clone.Show(ctx, ref, p)
		if err != nil {
			return err
		}
		var m project.Manifest
		if json.Unmarshal(b, &m) != nil || m.Agent == "" {
			continue
		}
		// An agent Invariant knows but this watcher wasn't told to run, such
		// as Claude Code beside Codex alone, isn't checked or run: each issue
		// of that project is answered (#207). One it doesn't know still
		// stops it.
		if _, ok := can[m.Agent]; ok || !validAgent(m.Agent) {
			need = append(need, m.Agent)
		}
	}
	return setup.CheckAgents(ctx, need, can)
}

// agents are the coding agents Invariant can run, by the names -agent
// takes (#153). Codex is every command's default, and Claude Code runs only
// where it's asked for (#207).
var agents = []string{"codex", "claude-code"}

// mayRun reads -agents, the coding agents a watcher may run, which must
// include its own (#207). A watcher never runs one that isn't named.
func mayRun(list, own string) ([]string, error) {
	var may []string
	for _, name := range strings.Split(list, ",") {
		name = strings.TrimSpace(name)
		if name == "" || slices.Contains(may, name) {
			continue
		}
		if !validAgent(name) {
			return nil, fmt.Errorf("-agents names %q, but the coding agents Invariant can run are codex and claude-code", name)
		}
		may = append(may, name)
	}
	if !slices.Contains(may, own) {
		return nil, fmt.Errorf("-agent is %s, which -agents doesn't name, so this watcher may not run it: add it, as -agents %s", own, strings.Join(append(may, own), ","))
	}
	return may, nil
}

// codexFlags are the flags a command runs Codex with (#153, D-0138): on
// gpt-6-astra at ultra, its highest reasoning, unless told otherwise
// (#207).
type codexFlags struct {
	binary, home, model, effort *string
	steps                       *int
}

func addCodexFlags(fs *flag.FlagSet) codexFlags {
	config, _ := os.UserConfigDir()
	return codexFlags{
		binary: fs.String("codex", "codex", "the Codex CLI, for an issue or project that picks Codex"),
		home:   fs.String("codex-home", filepath.Join(config, "invariant", "codex"), "Codex's own home, where the factory's Codex signs in; keep it in your home directory, which its commands can't read"),
		model:  fs.String("codex-model", "gpt-6-astra", "the model Codex uses; empty leaves Codex's own"),
		effort: fs.String("codex-effort", "ultra", "how hard Codex thinks: low, medium, high, xhigh, max or ultra, its highest"),
		steps:  fs.Int("codex-steps", 400, "cap on a Codex run's steps: its messages, commands, file changes and tool calls"),
	}
}

// valid refuses a Codex effort Codex doesn't take.
func (f codexFlags) valid() error {
	if !slices.Contains(codexEfforts, *f.effort) {
		return fmt.Errorf("-codex-effort is low, medium, high, xhigh, max or ultra, not %q", *f.effort)
	}
	return nil
}

// backend is Codex's backend at effort. Its commands may read Go's own
// files and module cache, as go env names them, to build Go offline.
func (f codexFlags) backend(effort string) synth.Codex {
	c := synth.Codex{Binary: *f.binary, Home: *f.home, Model: *f.model, Effort: effort, MaxTurns: *f.steps}
	if out, err := exec.Command("go", "env", "GOROOT", "GOMODCACHE").Output(); err == nil {
		if env := strings.Split(strings.TrimSpace(string(out)), "\n"); len(env) == 2 {
			c.Reads, c.GoModCache = []string{env[0]}, env[1]
		}
	}
	return c
}

// ready is Codex's backend at effort, once it's set up, signed in, and its
// sandbox holds (D-0138).
func (f codexFlags) ready(ctx context.Context, effort string) (synth.Backend, error) {
	c := f.backend(effort)
	return c, setup.CheckAgents(ctx, []string{"codex"}, map[string]setup.Agent{"codex": setup.Codex(*f.binary, *f.home, c.Probe)})
}

// validAgent says whether a is a coding agent Invariant can run.
func validAgent(a string) bool { return slices.Contains(agents, a) }

// fallbackEffort is the effort a build runs its agent at once more when the
// loop guard stops its first run, at effort (D-0125): fallback, when it's
// below effort, and otherwise none.
func fallbackEffort(effort, fallback string) string {
	if fallback == "" || slices.Index(codexEfforts, fallback) >= slices.Index(codexEfforts, effort) {
		return ""
	}
	return fallback
}
