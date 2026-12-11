// Package gobra runs the Gobra verifier on a Go package and reads its result.
package gobra

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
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

// Result is what one Gobra run established.
type Result struct {
	Passed bool
	Errors []string // "twophase.go:97:9: Postcondition might not hold."
	// Functions lists every function in the package, and Contracts the ones
	// that carry a Gobra contract. Gobra checks all of them, including the
	// bounds of every index, whether or not they carry a contract.
	Functions []string
	Contracts []string
	// Unverified lists functions Gobra never sees: those in files without the
	// // +gobra header, or every one when Run refused the package before
	// Gobra ran. The receipt says so.
	Unverified []string
	Overflow   bool     // integer overflow was checked too
	Members    []Member // diagnostic progress, not proof evidence
}

var (
	errorLine = regexp.MustCompile(`Error at: </work/([^>]+)> (.*)`)
	summary   = regexp.MustCompile(`Gobra found (\d+) errors?`)
)

// Parse reads Gobra's output.
func Parse(out string, exitCode int) Result {
	var r Result
	for _, m := range errorLine.FindAllStringSubmatch(out, -1) {
		r.Errors = append(r.Errors, m[1]+": "+strings.TrimSpace(m[2]))
	}
	s := summary.FindStringSubmatch(out)
	found := -1
	if s != nil {
		found, _ = strconv.Atoi(s[1])
	}
	// A run without Gobra's summary fails, even at exit 0: a run whose
	// verification was skipped, as --noVerify skips it, says so and exits 0
	// with no summary (#974).
	r.Passed = exitCode == 0 && found == 0
	if !r.Passed && len(r.Errors) == 0 {
		r.Errors = []string{"Gobra did not report a result:\n" + lastLines(withoutFrames(out), 15)}
	}
	return r
}

// withoutFrames is Gobra's output without the frames of a Java stack
// trace. When Gobra stops on an exception, what it says is in the
// exception's own lines and its log lines, and the frames that follow them
// say nothing about the code under proof, but they fill the end of its
// output: the last lines alone were frames, and an agent saw no cause.
func withoutFrames(out string) string {
	var kept []string
	for _, l := range strings.Split(out, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "at ") || strings.HasPrefix(t, "... ") && (strings.HasSuffix(t, " more") || strings.HasSuffix(t, "frames omitted")) {
			continue
		}
		kept = append(kept, l)
	}
	return strings.Join(kept, "\n")
}

// Header marks a file for Gobra. When any file in a package carries it,
// Gobra verifies only those files; the rest are plain Go, such as the
// exploration code the agreement check runs.
const Header = "// +gobra"

// Timeout caps one Gobra run. A proof that doesn't finish by then fails,
// rather than holding up the gate, and whoever called it, for good: one
// that looped held an agent's gate call for most of an hour.
var Timeout = 20 * time.Minute

// PackageTimeout leaves Gobra time to write its report before the container
// backstop. This deliberately gives the proof thirty seconds less time.
var PackageTimeout = 19*time.Minute + 30*time.Second

// Run verifies the package in dir with the Gobra image, which is pinned by
// digest and published for linux/amd64 only. It runs with no network, and
// for Timeout at most.
//
// Run is the only place Invariant starts Gobra, so it reads every file it
// would give Gobra first, and refuses the package if one passes Gobra
// options (optionsMark), supplies assumptions (#974), differs from the Go
// the sandbox builds, or is excluded by that build (#991). Then Gobra never
// runs: no container starts, the result names every refused site, and
// every function is one Gobra never saw.
func Run(ctx context.Context, image, dir string, overflow bool) (Result, error) {
	files, skipped, err := sources(dir)
	if err != nil {
		return Result{}, err
	}
	refused, err := sourceRefusals(dir, files)
	if err != nil {
		return Result{}, err
	}
	if len(refused) > 0 {
		return unseen(dir, append(append([]string(nil), files...), skipped...), refused), nil
	}
	report, err := os.MkdirTemp("", "invariant-gobra-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(report)
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	args := []string{"run", "--rm", "--network", "none", "--platform", "linux/amd64", "-v", dir + ":/work:ro", "-v", report + ":/report", image}
	if overflow {
		args = append(args, "--overflow")
	}
	args = append(args, "--packageTimeout", strconv.FormatFloat(PackageTimeout.Seconds(), 'f', -1, 64)+"s", "-g", "/report", "-i")
	for _, f := range files {
		args = append(args, "/work/"+f)
	}
	var out bytes.Buffer
	cmd := toolchain.Docker(ctx, args...)
	cmd.Stdout, cmd.Stderr = &out, &out
	code := 0
	runErr := cmd.Run()
	if runErr != nil {
		code = -1
		var exit *exec.ExitError
		if errors.As(runErr, &exit) {
			code = exit.ExitCode()
		}
	}
	// Statistics are optional diagnostics, including when the run was killed
	// or the report was interrupted halfway through being written.
	stats, _ := readStatistics(report)
	r, err := ParseRun(dir, out.String(), stats, code)
	r.Overflow = overflow
	if ctx.Err() != nil {
		r.Passed = false
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return r, fmt.Errorf("Gobra didn't finish within %s: simplify the contracts, or split the function whose proof runs long: %w%s", Timeout, ctx.Err(), timeoutDetails(out.String(), r.Members))
		}
		return r, fmt.Errorf("running Gobra: %w%s", ctx.Err(), timeoutDetails(out.String(), r.Members))
	}
	if runErr != nil {
		var exit *exec.ExitError
		if !errors.As(runErr, &exit) {
			return r, fmt.Errorf("running Gobra: %w", runErr)
		}
	}
	return r, err
}

// readStatistics confines the container's output to its report directory.
// A pipe must never hold up return or cleanup after a timeout or cancellation.
func readStatistics(dir string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.OpenFile("stats.json", os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("stats.json in Gobra's report directory isn't a regular file")
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	return b, nil
}

// sources splits the package's non-test Go files into the ones Gobra
// verifies and the ones it skips.
func sources(dir string) (verified, skipped []string, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	var all []string
	for _, e := range entries {
		if n := e.Name(); strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") {
			all = append(all, n)
		}
	}
	if len(all) == 0 {
		return nil, nil, fmt.Errorf("no Go files in %s", dir)
	}
	sort.Strings(all)
	for _, n := range all {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			return nil, nil, err
		}
		if HasHeader(string(b)) {
			verified = append(verified, n)
		} else {
			skipped = append(skipped, n)
		}
	}
	if len(verified) == 0 {
		return all, nil, nil
	}
	return verified, skipped, nil
}

// HasHeader says whether a Go file's source carries Header on a line of its
// own, marking it for Gobra.
func HasHeader(src string) bool {
	for _, line := range strings.Split(src, "\n") {
		if strings.TrimSpace(line) == Header {
			return true
		}
	}
	return false
}

// optionsMark opens a list of Gobra's options written in a file. The pinned
// Gobra adds the options of every ##(…) on a line of a file it's given to
// its own command line, wherever the mark is: in code, an ordinary comment,
// or a string, raw or not. Some options switch its checks off. With
// ##(--disablePureFunctsTerminationRequirement) in a comment, a pure
// function that never ends can ensure false, a function that calls it
// proves assert false, and Gobra, run as Run runs it, finds 0 errors. So
// Run refuses the mark anywhere in a file it gives Gobra (#974). With a
// space, as ## (, it's no mark, and Gobra reads no options from it.
const optionsMark = "##("

// sourceRefusals reads each of files, the ones Run gives Gobra, and refuses
// options, assumptions, changes to executable Go and build exclusions.
func sourceRefusals(dir string, files []string) ([]string, error) {
	contents := make(map[string][]byte)
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			return nil, err
		}
		contents[f] = b
	}
	calls := packageGhostCalls(contents)
	var refused []string
	for _, f := range files {
		b := contents[f]
		refused = append(refused, inFileOptions(f, b)...)
		assumptions := assumptionRefusals(f, b)
		refused = append(refused, assumptions...)
		// Preserve the existing diagnostics for source already refused by
		// the assumption reader, including its lexical ambiguity refusals.
		if len(assumptions) == 0 {
			refused = append(refused, sourceEquivalence(f, b, calls[f])...)
		}
		refused = append(refused, buildRefusals(dir, f)...)
	}
	return refused, nil
}

// inFileOptions refuses each line of src, the bytes of the file called name,
// that holds optionsMark, as name:line. It reads the bytes, not Go's tokens,
// so it finds the mark in code, a comment or a string alike.
func inFileOptions(name string, src []byte) []string {
	var refused []string
	for i, line := range bytes.Split(src, []byte("\n")) {
		if bytes.Contains(line, []byte(optionsMark)) {
			refused = append(refused, fmt.Sprintf("%s:%d: refused before Gobra runs: ##( passes options to Gobra, which can switch its checks off, so the gate refuses it anywhere in a file Gobra reads", name, i+1))
		}
	}
	return refused
}

// unseen is the result of a package Run refused: it fails with the
// refusals, and names every function in files as one Gobra never saw. A
// file Go can't parse names none, and the package's build fails on it.
func unseen(dir string, files, refused []string) Result {
	sort.Strings(files)
	r := Result{Errors: refused}
	for _, f := range files {
		if all, _, err := functions(dir, []string{f}); err == nil {
			r.Unverified = append(r.Unverified, all...)
		}
	}
	return r
}

// functions names every function declared in files, and those whose doc
// comment carries a Gobra annotation: a line starting //@, or // @ once
// gofmt has reformatted it. Gobra reads both.
func functions(dir string, files []string) (all, withContract []string, err error) {
	fset := token.NewFileSet()
	for _, name := range files {
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.ParseComments)
		if err != nil {
			return nil, nil, err
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			all = append(all, fn.Name.Name)
			if fn.Doc != nil {
				for _, c := range fn.Doc.List {
					if strings.HasPrefix(c.Text, "//@") || strings.HasPrefix(c.Text, "// @") {
						withContract = append(withContract, fn.Name.Name)
						break
					}
				}
			}
		}
	}
	return all, withContract, nil
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
