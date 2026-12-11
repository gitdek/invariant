package verify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/gitdek/invariant/internal/gobra"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/toolchain"
)

// Language is the part of the gate that depends on the implementation's
// language; the design checks don't. Verify proves the code against its
// contracts, and returns nil when the language has no proof path for the
// code. Check builds and tests the code in a sandbox and collects its
// evidence of matching the model (D-0024).
type Language interface {
	Verify(ctx context.Context, pkg string) (*Code, error)
	Check(ctx context.Context, p *project.Project) (Build, Evidence, error)
}

// Evidence ties code to its model. A state machine is explored from its
// initial state (Go); other code is run by a conformance driver, which
// records what it does (TypeScript, Python).
type Evidence struct {
	Exploration *Exploration
	Traces      []byte
	Message     string // why there's no evidence, when there isn't
}

// Exploration is the implementation's state space, explored from its initial
// state.
type Exploration struct {
	OK      bool
	States  int64
	Depth   int
	Message string // why exploration failed, when it did
	// Unfinished means it ran out of time, which one size larger claims
	// nothing and fails nothing.
	Unfinished bool
}

func languageFor(p *project.Project, tc toolchain.Toolchain) (Language, error) {
	switch p.Manifest.Language {
	case "", "go":
		return Go{GobraImage: tc.GobraImage, GoImage: tc.GoImage}, nil
	case "typescript", "python":
		if p.Manifest.Conformance == "" {
			return nil, fmt.Errorf("a %s project needs a conformance driver in its manifest", p.Manifest.Language)
		}
		if p.Manifest.Language == "typescript" {
			if len(p.Manifest.Existing) > 0 {
				return ExistingTypeScript{}, nil
			}
			return TypeScript{Image: tc.NodeImage}, nil
		}
		return Python{Image: tc.PythonImage}, nil
	default:
		return nil, fmt.Errorf("language %q isn't supported (see decisions/D-0024-checking-typescript-and-python.md)", p.Manifest.Language)
	}
}

// Go verifies a package with Gobra, with overflow checks on. It builds,
// tests and explores the package's module in a container from GoImage, on a
// throwaway copy, with no network and none of the host's environment.
type Go struct {
	GobraImage string
	GoImage    string
}

func (g Go) Verify(ctx context.Context, pkg string) (*Code, error) {
	res, err := gobra.Run(ctx, g.GobraImage, pkg, true)
	if err != nil {
		return nil, err
	}
	return &Code{
		Verifier: "Gobra", Passed: res.Passed, Functions: res.Functions, Contracts: res.Contracts,
		Unverified: res.Unverified, Overflow: res.Overflow, Errors: res.Errors,
		Members: res.Members,
	}, nil
}

// agreementTest explores the implementation the way TLC explores the model:
// breadth first from Init, following Successors.
const agreementTest = `package %s

// Written by Invariant's gate for the agreement check. Not part of the project.

import (
	"fmt"
	"testing"
)

func TestInvariantAgreement(t *testing.T) {
	start := Init()
	seen := map[State]bool{start: true}
	depth := 0
	for frontier := []State{start}; len(frontier) > 0; depth++ {
		var next []State
		for _, s := range frontier {
			for _, u := range Successors(s) {
				if !seen[u] {
					seen[u] = true
					next = append(next, u)
				}
			}
		}
		frontier = next
		if len(seen) > 10000000 {
			t.Fatal("more than ten million states")
		}
	}
	fmt.Printf("invariant-agreement states=%%d depth=%%d\n", len(seen), depth)
}
`

// triedTest is Invariant's harness for a Go explorer that reports every
// step it tries (D-0082, D-0090). It explores breadth first from Init, calls
// Try in every state it reaches, and follows each step Try reports,
// refusals included. With $INVARIANT_TRACES set, it writes what it found
// there, as a driver on the harness does, for the gate to check every
// attempt. It always prints how many states it reached, and how deep.
const triedTest = `package %s

// Written by Invariant's gate, which explores the code through Try. Not part
// of the project.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

func TestInvariantAgreement(t *testing.T) {
	// Attempts go to the file as they're made, so memory holds only the
	// states, however many steps the code has.
	var w *bufio.Writer
	if out := os.Getenv("INVARIANT_TRACES"); out != "" {
		f, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		w = bufio.NewWriterSize(f, 1<<20)
		w.WriteString(` + "`" + `{"attempts":[` + "`" + `)
	}
	write := func(v any, first bool) {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if !first {
			w.WriteByte(',')
		}
		w.Write(b)
	}
	nodes := []State{Init()}
	index := map[State]int{nodes[0]: 0}
	levels := []int{1}
	attempts := 0
	for i := 0; i < len(nodes); i++ {
		Try(nodes[i], func(step string, args []any, next State) {
			j, seen := index[next]
			if !seen {
				j = len(nodes)
				index[next] = j
				nodes = append(nodes, next)
				levels = append(levels, levels[i]+1)
			}
			if w != nil {
				if args == nil {
					args = []any{}
				}
				write([]any{i, step, args, j}, attempts == 0)
			}
			attempts++
		})
		if len(nodes) > 10000000 {
			t.Fatal("more than ten million states")
		}
	}
	if w != nil {
		w.WriteString(` + "`" + `],"init":[0],"states":[` + "`" + `)
		for i, s := range nodes {
			write(Abstract(s), i == 0)
		}
		w.WriteString("]}")
		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}
	}
	fmt.Printf("invariant-agreement states=%%d depth=%%d\n", len(nodes), levels[len(levels)-1])
}
`

// declaresTry finds an explorer's Try, which reports every step it tries.
var declaresTry = regexp.MustCompile(`(?m)^func Try\(`)

// triesSteps says whether a Go package's explorer reports every step it
// tries, through Try, rather than only the states it reaches, through
// Successors (D-0090).
func triesSteps(pkg string) bool {
	entries, err := os.ReadDir(pkg)
	if err != nil {
		return false
	}
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(pkg, n)); err == nil && declaresTry.Match(b) {
			return true
		}
	}
	return false
}

// explorerTest is the test the gate writes into a Go package to explore it:
// the harness for an explorer with Try, and the agreement check for one with
// Successors.
func explorerTest(pkg, name string) string {
	if triesSteps(pkg) {
		return fmt.Sprintf(triedTest, name)
	}
	return fmt.Sprintf(agreementTest, name)
}

// sandboxScript runs inside the container. Markers separate the steps.
// Docker carries a container's stdout and stderr apart, and doesn't keep
// their order when it merges them, so every sandbox script starts by sending
// its stderr to its stdout: all of a step's output then comes before its
// marker (#124).
const sandboxScript = `exec 2>&1
cd /src
go vet ./... ; echo "@@invariant vet=$?"
go test -count=1 ./... ; echo "@@invariant test=$?"
` + agreementStep

// agreementStep runs the gate's harness in the package, alone. The package's
// own tests ran in the step before. They aren't compiled into this one,
// where a TestMain or an init of theirs would run in the harness's process,
// and could print a result of its own or rewrite the recording the harness
// wrote (#818). The sandbox works on a copy, so removing them changes
// nothing a person keeps.
const agreementStep = `rm -f "./$PKG"/*_test.go && cp /agree/zz_invariant_agreement_test.go "./$PKG/" && go test -count=1 -run '^TestInvariantAgreement$' -v "./$PKG" ; echo "@@invariant agree=$?"
`

var (
	marker   = regexp.MustCompile(`(?m)@@invariant (\w+)=(\d+)$`)
	explored = regexp.MustCompile(`(?m)^invariant-agreement states=(\d+) depth=(\d+)$`)
)

// agreement reads the harness's result from the agreement step's output: how
// many states it reached, and how deep. The harness prints it once, on a
// line of its own, so output that holds it twice, or inside another line,
// holds no result the gate takes.
func agreement(out string) (states int64, depth int, ok bool) {
	found := explored.FindAllStringSubmatch(strings.ReplaceAll(out, "\r\n", "\n"), -1)
	if len(found) != 1 {
		return 0, 0, false
	}
	states, _ = strconv.ParseInt(found[0][1], 10, 64)
	depth, _ = strconv.Atoi(found[0][2])
	return states, depth, true
}

func (g Go) Check(ctx context.Context, p *project.Project) (Build, Evidence, error) {
	return recordingBytes(g.checkRecording(ctx, p))
}

func (g Go) checkRecording(ctx context.Context, p *project.Project) (Build, recordedEvidence, error) {
	b, e, rec, err := g.checkRecordingPackage(ctx, p.Dir, p.CodeDir())
	return b, recordedEvidence{Evidence: Evidence{Exploration: &e}, recording: rec}, err
}

// check builds, tests and explores a Go package. An explorer with Try also
// records every step it tried, which the gate checks against the model.
func (g Go) check(ctx context.Context, projectDir, pkg string) (Build, Exploration, []byte, error) {
	b, e, rec, err := g.checkRecordingPackage(ctx, projectDir, pkg)
	b, evidence, err := recordingBytes(b, recordedEvidence{recording: rec}, err)
	return b, e, evidence.Traces, err
}

func (g Go) checkRecordingPackage(ctx context.Context, projectDir, pkg string) (Build, Exploration, *recording, error) {
	root, err := moduleRoot(projectDir, pkg)
	if err != nil {
		return Build{}, Exploration{}, nil, err
	}
	rel, err := filepath.Rel(root, pkg)
	if err != nil {
		return Build{}, Exploration{}, nil, err
	}
	name, err := packageName(pkg)
	if err != nil {
		return Build{}, Exploration{}, nil, err
	}
	work, err := os.MkdirTemp("", "invariant-go-")
	if err != nil {
		return Build{}, Exploration{}, nil, err
	}
	defer os.RemoveAll(work)
	src, agreeDir, out := filepath.Join(work, "src"), filepath.Join(work, "agree"), filepath.Join(work, "out")
	if err := copyTree(root, src); err != nil {
		return Build{}, Exploration{}, nil, err
	}
	if err := os.MkdirAll(agreeDir, 0o755); err != nil {
		return Build{}, Exploration{}, nil, err
	}
	if err := os.MkdirAll(out, 0o777); err != nil {
		return Build{}, Exploration{}, nil, err
	}
	tries := triesSteps(pkg)
	if err := os.WriteFile(filepath.Join(agreeDir, "zz_invariant_agreement_test.go"), []byte(explorerTest(pkg, name)), 0o644); err != nil {
		return Build{}, Exploration{}, nil, err
	}
	if err := pulled(ctx, g.GoImage); err != nil {
		return Build{}, Exploration{}, nil, err
	}
	var buf bytes.Buffer
	args := []string{"run", "--rm", "--network", "none", "--memory", "2g", "--pids-limit", "512",
		"-e", "GOTOOLCHAIN=local", "-e", "GOFLAGS=-mod=readonly", "-e", "GOCACHE=/tmp/gocache", "-e", "HOME=/tmp",
		"-e", "CGO_ENABLED=0", "-e", "PKG=" + filepath.ToSlash(rel)}
	if tries {
		args = append(args, "-e", "INVARIANT_TRACES=/out/traces.json")
	}
	args = append(args, "-v", src+":/src", "-v", agreeDir+":/agree:ro", "-v", out+":/out", "-w", "/src", g.GoImage, "sh", "-c", sandboxScript)
	cmd := toolchain.Docker(ctx, args...)
	cmd.Stdout, cmd.Stderr = &buf, &buf
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return Build{}, Exploration{}, nil, fmt.Errorf("running the Go sandbox: %w", err)
		}
	}
	b, e, err := parseSandbox(buf.String(), tries)
	if err != nil || !tries || !e.OK {
		return b, e, nil, err
	}
	traces, err := takeRecording(ctx, filepath.Join(out, "traces.json"))
	if err != nil {
		if ctx.Err() != nil {
			return b, e, nil, ctx.Err()
		}
		e = Exploration{Message: "the explorer's attempts weren't written: " + err.Error()}
		return b, e, nil, nil
	}
	return b, e, traces, nil
}

// section is one step of a sandbox run: its output and exit code.
type section struct {
	out  string
	code int
}

// splitMarkers splits a sandbox's output at markers like "@@invariant name=0",
// each closing the step before it. A marker ends its line wherever it starts
// on it: text before it on its line, from a step whose output doesn't end
// with a newline, belongs to the step it closes.
func splitMarkers(out string, want int) ([]section, error) {
	marks := marker.FindAllStringSubmatchIndex(out, -1)
	if len(marks) != want {
		return nil, fmt.Errorf("the sandbox didn't finish:\n%s", lastLines(out, 20))
	}
	sections := make([]section, len(marks))
	for i, m := range marks {
		start := 0
		if i > 0 {
			start = marks[i-1][1]
		}
		code, _ := strconv.Atoi(out[m[4]:m[5]])
		sections[i] = section{strings.TrimSpace(out[start:m[0]]), code}
	}
	return sections, nil
}

// pulled makes sure an image is on this machine before a sandbox runs in it.
// docker run would pull it itself, but it writes the pull's progress into the
// sandbox's own output, where it would be read as the first step's.
func pulled(ctx context.Context, image string) error {
	if exec.CommandContext(ctx, "docker", "image", "inspect", image).Run() == nil {
		return nil
	}
	out, err := exec.CommandContext(ctx, "docker", "pull", "--quiet", image).CombinedOutput()
	if err != nil {
		return fmt.Errorf("pulling %s: %w: %s", image, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// parseSandbox reads the Go sandbox's output. tries says whether the
// explorer reports its attempts through Try.
func parseSandbox(out string, tries bool) (Build, Exploration, error) {
	s, err := splitMarkers(out, 3)
	if err != nil {
		return Build{}, Exploration{}, err
	}
	vetOut, vet := s[0].out, s[0].code
	testOut, test := s[1].out, s[1].code
	agreeOut, agreed := s[2].out, s[2].code
	b := Build{Steps: []BuildStep{{Name: "go vet", Passed: vet == 0}, {Name: "go test", Passed: test == 0}}}
	b.Passed = vet == 0 && test == 0
	b.Output = strings.TrimSpace(vetOut + "\n" + testOut)
	var e Exploration
	if states, depth, ok := agreement(agreeOut); ok && agreed == 0 {
		e.OK, e.States, e.Depth = true, states, depth
	} else {
		e.Message = exploreProblem(tries) + ":\n" + lastLines(agreeOut, 20)
	}
	return b, e, nil
}

// exploreProblem says what a package must export for the gate to explore it.
func exploreProblem(tries bool) string {
	if tries {
		return "couldn't explore the implementation. The package must export Init() State, " +
			"Try(State, func(step string, args []any, next State)) and Abstract(State) map[string]any, with State comparable"
	}
	return "couldn't explore the implementation. The package must export Init() State and " +
		"Successors(State) []State, with State comparable"
}

// moduleRoot finds the directory holding pkg's go.mod, within the project.
func moduleRoot(projectDir, pkg string) (string, error) {
	for dir := pkg; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		if dir == projectDir || dir == filepath.Dir(dir) {
			return "", fmt.Errorf("no go.mod between %s and %s; each project is its own Go module (D-0020)", pkg, projectDir)
		}
	}
}

func packageName(pkg string) (string, error) {
	entries, err := os.ReadDir(pkg)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if n := e.Name(); strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") {
			f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(pkg, n), nil, parser.PackageClauseOnly)
			if err != nil {
				return "", err
			}
			return f.Name.Name, nil
		}
	}
	return "", fmt.Errorf("no Go files in %s", pkg)
}

// copyTree copies a module for the sandbox, leaving out version control and
// build output. In a work tree, Git selects the files; elsewhere the whole
// directory supplies them.
func copyTree(from, to string) error {
	selected, err := stagingFiles(from, copyTreeExcluded, false)
	if err != nil {
		return err
	}
	for _, rel := range selected.Dirs {
		if err := os.MkdirAll(filepath.Join(to, filepath.FromSlash(rel)), 0o755); err != nil {
			return err
		}
	}
	for _, rel := range selected.Files {
		info, err := stagingPath(from, rel)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("staging %s: not a regular file", rel)
		}
		b, err := os.ReadFile(filepath.Join(from, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}
		if err := writeStaged(filepath.Join(to, filepath.FromSlash(rel)), b); err != nil {
			return err
		}
	}
	return nil
}

func copyTreeExcluded(name string, directory bool) bool {
	return name == ".git" || directory && (name == "out" || name == "bin")
}

func goVersion(ctx context.Context) string {
	out, err := exec.CommandContext(ctx, "go", "env", "GOVERSION").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// Conformance runs: how many, how long, and from which seed. Fixed, so a
// receipt's numbers are reproducible.
const (
	conformanceRuns  = 1000
	conformanceSteps = 40
	conformanceSeed  = 1
)

// TypeScript runs a project's tests and its conformance driver in a Node
// container. Node 24 runs .ts files directly, so nothing is installed and
// nothing needs the network. There's no proof path yet (D-0024: Dafny, later).
type TypeScript struct{ Image string }

func (TypeScript) Verify(context.Context, string) (*Code, error) { return nil, nil }

func (t TypeScript) Check(ctx context.Context, p *project.Project) (Build, Evidence, error) {
	return recordingBytes(t.checkRecording(ctx, p))
}

func (t TypeScript) checkRecording(ctx context.Context, p *project.Project) (Build, recordedEvidence, error) {
	return runConformanceRecording(ctx, t.Image, p, []string{"node --test"}, `exec 2>&1
cd /src
node --test ; echo "@@invariant test=$?"
node "$DRIVER" ; echo "@@invariant conform=$?"
`)
}

// Python runs a project's tests and its conformance driver in a Python
// container, with its admitted application libraries. Files marked # +nagini are
// proved with Nagini (D-0031), once the gate has refused any that holds
// arithmetic the pinned Nagini models apart from Python (#380), imports
// anything its package holds (#383), or supplies assumptions (#974); the
// rest are tested against the model.
type Python struct {
	Image    string
	prepared bool
}

func (Python) Verify(ctx context.Context, pkg string) (*Code, error) {
	proved, plain, err := naginiSources(pkg)
	if err != nil || len(proved) == 0 {
		return nil, err
	}
	return runNagini(ctx, toolchain.NaginiImage, pkg, proved, plain)
}

func (py Python) Check(ctx context.Context, p *project.Project) (Build, Evidence, error) {
	if len(p.Manifest.Existing) > 0 {
		return checkPythonApplication(ctx, p)
	}
	return recordingBytes(py.checkRecording(ctx, p))
}

func (py Python) checkRecording(ctx context.Context, p *project.Project) (Build, recordedEvidence, error) {
	if !py.prepared {
		deps, err := toolchain.PythonDepsImage(ctx, p.Dir)
		if err != nil {
			return Build{}, recordedEvidence{}, err
		}
		if deps != nil {
			py.Image = deps.Image
		}
	}
	return checkPythonImageRecording(ctx, py.Image, p)
}

func checkPythonImage(ctx context.Context, image string, p *project.Project) (Build, Evidence, error) {
	return recordingBytes(checkPythonImageRecording(ctx, image, p))
}

func checkPythonImageRecording(ctx context.Context, image string, p *project.Project) (Build, recordedEvidence, error) {
	return runConformanceRecording(ctx, image, p, []string{"compileall", "unittest"}, `exec 2>&1
cd /src
/usr/local/bin/python -S -s -P /runtime/invariant_python.py compileall > /dev/null ; echo "@@invariant compile=$?"
/usr/local/bin/python -S -s -P /runtime/invariant_python.py unittest ; echo "@@invariant test=$?"
/usr/local/bin/python -S -s -P /runtime/invariant_python.py driver ; echo "@@invariant conform=$?"
`)
}

// -I also ignores PYTHONHASHSEED. These interpreters instead start with no
// site processing, no user site and no implicit script/cwd path, under the
// gate's explicit environment. Only then does this trusted runner add paths.
const pythonLauncher = `import os, sys, runpy
from importlib.machinery import PathFinder

trusted = list(sys.path) + ["/runtime"]
application = ["/src", os.path.dirname(os.path.join("/src", os.environ["DRIVER"]))]
libraries = ["` + toolchain.PythonLibrary + `"]
sys.path[:] = list(dict.fromkeys(trusted + application + libraries))

# Path order alone lets a regular dependency package defeat an application
# namespace. Search each trust group separately, accepting its namespace spec
# before considering lower-priority groups, including for nested imports.
class ApplicationFinder:
    @classmethod
    def find_spec(cls, fullname, path=None, target=None):
        paths = sys.path if path is None else path
        groups = [[], [], []]
        for entry in paths:
            absolute = os.path.abspath(entry)
            if any(absolute == root or absolute.startswith(root + "/") for root in trusted):
                groups[0].append(entry)
            elif any(absolute == root or absolute.startswith(root + "/") for root in application):
                groups[1].append(entry)
            else:
                groups[2].append(entry)
        for group in groups:
            spec = PathFinder.find_spec(fullname, group, target)
            if spec is not None:
                return spec
        return None

sys.meta_path[:] = [ApplicationFinder if finder is PathFinder else finder for finder in sys.meta_path]
mode = sys.argv[1]
if mode == "compileall":
    sys.argv = ["compileall", "-q", "/src"]
    runpy.run_module("compileall", run_name="__main__")
elif mode == "unittest":
    sys.argv = ["unittest", "discover", "-s", "/src", "-p", "test_*.py"]
    runpy.run_module("unittest", run_name="__main__")
elif mode == "driver":
    driver = os.path.join("/src", os.environ["DRIVER"])
    sys.argv = [driver]
    runpy.run_path(driver, run_name="__main__")
elif mode == "replay":
    runpy.run_path("/runtime/invariant_replay.py", run_name="__main__")
else:
    raise ValueError("unknown Python check mode")
`

func writePythonLauncher(runtime string) error {
	return os.WriteFile(filepath.Join(runtime, "invariant_python.py"), []byte(pythonLauncher), 0o644)
}

// runConformance runs a project's build steps and then its conformance
// driver, in image, on a throwaway copy, with no network and none of the
// host's environment. The driver writes its runs to $INVARIANT_TRACES.
func runConformance(ctx context.Context, image string, p *project.Project, steps []string, script string) (Build, Evidence, error) {
	return recordingBytes(runConformanceRecording(ctx, image, p, steps, script))
}

func runConformanceRecording(ctx context.Context, image string, p *project.Project, steps []string, script string) (build Build, evidence recordedEvidence, err error) {
	work, err := os.MkdirTemp("", "invariant-run-")
	if err != nil {
		return Build{}, recordedEvidence{}, err
	}
	var replay *commandReplaySource
	defer func() {
		// A container can leave files here that the gate's user can't
		// remove, as root's __pycache__ on Linux. The workspace isn't
		// evidence, so failing to remove it fails nothing.
		os.RemoveAll(work)
		evidence.replay = replay
		if err != nil {
			err = errors.Join(err, evidence.recording.close())
		}
	}()
	src, out, runtime := filepath.Join(work, "src"), filepath.Join(work, "out"), filepath.Join(work, "runtime")
	if err := copyTree(p.Dir, src); err != nil {
		return Build{}, recordedEvidence{}, err
	}
	// Python finds the nagini_contracts stand-in first, so proved cores run,
	// and both languages find Invariant's own harness (D-0085).
	if err := writeNaginiRuntime(runtime); err != nil {
		return Build{}, recordedEvidence{}, err
	}
	if err := writeHarness(src, runtime, p); err != nil {
		return Build{}, recordedEvidence{}, err
	}
	if err := writePythonLauncher(runtime); err != nil {
		return Build{}, recordedEvidence{}, err
	}
	if err := os.MkdirAll(out, 0o777); err != nil {
		return Build{}, recordedEvidence{}, err
	}
	if err := pulled(ctx, image); err != nil {
		return Build{}, recordedEvidence{}, err
	}
	if replay, err = keepCommandReplay(p, src, image, filepath.ToSlash(p.Manifest.Conformance)); err != nil {
		return Build{}, recordedEvidence{}, err
	}
	var buf bytes.Buffer
	args := []string{"run", "--rm", "--network", "none", "--memory", "2g", "--pids-limit", "512"}
	if p.Manifest.Language == "python" {
		args = append(args, "--platform", "linux/amd64")
	}
	args = append(args,
		"-e", "HOME=/tmp", "-e", "PYTHONHASHSEED=0", "-v", runtime+":/runtime:ro",
		"-e", "DRIVER="+filepath.ToSlash(p.Manifest.Conformance),
		"-e", "INVARIANT_TRACES=/out/traces.json",
		"-e", fmt.Sprintf("INVARIANT_RUNS=%d", conformanceRuns), "-e", fmt.Sprintf("INVARIANT_STEPS=%d", conformanceSteps),
		"-e", fmt.Sprintf("INVARIANT_SEED=%d", conformanceSeed),
		"-v", src+":/src", "-v", out+":/out", "-w", "/src", image, "/bin/sh", "-c", script)
	cmd := toolchain.Docker(ctx, args...)
	cmd.Stdout, cmd.Stderr = &buf, &buf
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return Build{}, recordedEvidence{}, fmt.Errorf("running the sandbox: %w", err)
		}
	}
	sections, err := splitMarkers(buf.String(), len(steps)+1)
	if err != nil {
		return Build{}, recordedEvidence{}, err
	}
	var b Build
	var output []string
	b.Passed = true
	for i, name := range steps {
		ok := sections[i].code == 0
		b.Steps = append(b.Steps, BuildStep{Name: name, Passed: ok})
		b.Passed = b.Passed && ok
		output = append(output, sections[i].out)
	}
	b.Output = strings.TrimSpace(strings.Join(output, "\n"))
	driver := sections[len(steps)]
	failed := recordedEvidence{Evidence: Evidence{Message: "the conformance driver failed:\n" + lastLines(driver.out, 30)}}
	if driver.code != 0 {
		return b, failed, nil
	}
	traces, err := takeRecording(ctx, filepath.Join(out, "traces.json"))
	if err != nil {
		if ctx.Err() != nil {
			return b, recordedEvidence{}, ctx.Err()
		}
		return b, failed, nil
	}
	return b, recordedEvidence{recording: traces}, nil
}
