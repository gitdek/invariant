package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gitdek/invariant/internal/gobra"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/tlc"
	"github.com/gitdek/invariant/internal/toolchain"
)

// Larger is the check one size past the bounds (D-0068): TLC and agreement
// again, with every bound that has a next size one bigger. A project whose
// explorer names its bounds has its code split from its environment, so its
// code must agree there too: when TLC finishes one size larger, a code that
// disagrees fails the gate, because it carries a bound. When TLC can't
// finish, or finds a problem in the model there, nothing is claimed or
// failed. Nor is it when the gate can't make a Go explorer one size larger,
// and Message says why (#960).
type Larger struct {
	Passed     bool              `json:"passed"`
	Required   bool              `json:"required,omitempty"` // TLC finished one size larger, so the code must agree
	Bounds     map[string]string `json:"bounds"`
	States     int64             `json:"states,omitempty"`
	Depth      int               `json:"depth,omitempty"`
	WantStates int64             `json:"want_states,omitempty"`
	WantDepth  int               `json:"want_depth,omitempty"`
	Message    string            `json:"message,omitempty"`
}

// EverySize says whether a receipt may claim the code at every size: it's
// proved, and it agrees with the model one size past the bounds too.
func (r *Report) EverySize() bool {
	return r.CodeAssurance() == "proved" && r.Larger != nil && r.Larger.Passed
}

// Claim is what the report says of the code, in the receipt's words:
// "proved", "proved at every size", "tested against the model", or "unchecked".
func (r *Report) Claim() string {
	if r.EverySize() {
		return "proved at every size"
	}
	return r.CodeAssurance()
}

var (
	numberBound = regexp.MustCompile(`^\d+$`)
	setBound    = regexp.MustCompile(`^\{\s*([A-Za-z_]\w*(?:\s*,\s*[A-Za-z_]\w*)*)\s*\}$`)
	numbered    = regexp.MustCompile(`^([A-Za-z_]+?)(\d+)$`)
)

// largerBounds is every bound one size larger, where it has a next size: a
// number plus one, or a set of numbered model values, such as {p1, p2}, with
// the next one added. sizes are the new sizes of those bounds, for the
// explorer's constants.
func largerBounds(bounds map[string]string) (larger map[string]string, sizes map[string]int) {
	larger, sizes = map[string]string{}, map[string]int{}
	for name, v := range bounds {
		v = strings.TrimSpace(v)
		larger[name] = v
		if numberBound.MatchString(v) {
			n, err := strconv.Atoi(v)
			if err == nil && n < 1<<20 {
				larger[name], sizes[name] = strconv.Itoa(n+1), n+1
			}
			continue
		}
		m := setBound.FindStringSubmatch(v)
		if m == nil {
			continue
		}
		elems := strings.Split(m[1], ",")
		prefix, next := "", 0
		for i, e := range elems {
			e = strings.TrimSpace(e)
			elems[i] = e
			p := numbered.FindStringSubmatch(e)
			if p == nil || (i > 0 && p[1] != prefix) {
				prefix = ""
				break
			}
			prefix = p[1]
			if k, _ := strconv.Atoi(p[2]); k >= next {
				next = k + 1
			}
		}
		if prefix == "" {
			continue
		}
		elems = append(elems, prefix+strconv.Itoa(next))
		larger[name], sizes[name] = "{"+strings.Join(elems, ", ")+"}", len(elems)
	}
	return larger, sizes
}

// environmentLarger is the environment's numeric bounds, each one larger:
// every number the lock bounds except the sizes the code takes as
// parameters. Sets of model values stay as they are, since the states a
// driver reached belong to them (D-0085).
func environmentLarger(bounds map[string]string, parameters []string) map[string]string {
	skip := map[string]bool{}
	for _, name := range parameters {
		skip[name] = true
	}
	out := map[string]string{}
	for name, v := range bounds {
		v = strings.TrimSpace(v)
		if skip[name] || !numberBound.MatchString(v) {
			continue
		}
		if n, err := strconv.Atoi(v); err == nil {
			out[name] = strconv.Itoa(n + 1)
		}
	}
	return out
}

// noNextSize is why there's no check one size larger when no bound grows.
const noNextSize = "no bound has a next size: one size larger needs a number, or a set of numbered model values such as {p1, p2}"

// goLarger is a Go package's explorer one size larger: the files that
// declare its bounds, by their names in the package, rewritten. The explorer
// is found by what the package declares, whatever its files are named
// (#960): Init with Try or Successors. Its bounds are its own: for each bound
// with a next size, a package-level constant or variable named after it,
// declared once in the explorer's files, with its value written as a number,
// and never assigned there. One of the same name elsewhere in the package is
// the code's, which the explorer may never read, so it's never rewritten.
// reason says why the gate can't make the explorer one size larger, when it
// can't, on one line a receipt can carry.
func goLarger(dir string, sizes map[string]int) (rewritten map[string][]byte, reason string) {
	if len(sizes) == 0 {
		return nil, noNextSize
	}
	const cant = "the explorer can't be made one size larger: "
	files, err := readGoFiles(dir, true)
	if err != nil {
		var e *goSourceError
		if errors.As(err, &e) {
			return nil, cant + e.reason
		}
		return nil, cant + "the code package can't be read"
	}
	explorer := explorerIn(files)
	if !explorer.Whole() {
		return nil, cant + "the code package declares no explorer, Init with Try or Successors"
	}
	own := slices.DeleteFunc(slices.Clone(files), func(f goSource) bool { return !slices.Contains(explorer.Files, f.name) })
	bounds, assigned := goBounds(own, sizes)
	names := slices.Sorted(maps.Keys(sizes))
	var problems []string
	for _, name := range names {
		found := bounds[name]
		switch {
		case len(found) == 0:
			problems = append(problems, "the explorer's files declare no constant or variable named "+name)
		case len(found) > 1:
			problems = append(problems, fmt.Sprintf("the explorer's files declare %s %d times", name, len(found)))
		case found[0].local:
			problems = append(problems, "the explorer's files declare "+name+" only inside a function")
		case found[0].value == nil:
			problems = append(problems, name+"'s value isn't a number written out")
		case assigned[name]:
			// The explorer would run at the size it assigns, whatever the
			// declaration says.
			problems = append(problems, "the explorer's code assigns "+name+", so its declaration isn't its only value")
		case gobra.HasHeader(string(own[found[0].file].src)):
			// Gobra proved the file as it's written. Rewritten, it would be
			// other code than the proof's.
			problems = append(problems, fmt.Sprintf("%s is declared in %s, a file Gobra verifies, which the gate never rewrites (D-0068)", name, own[found[0].file].name))
		}
	}
	if len(problems) > 0 {
		return nil, cant + strings.Join(problems, "; ")
	}
	type edit struct {
		start, end int
		value      string
	}
	edits := map[int][]edit{}
	for _, name := range names {
		c := bounds[name][0]
		f := own[c.file]
		edits[c.file] = append(edits[c.file], edit{f.fset.Position(c.value.Pos()).Offset, f.fset.Position(c.value.End()).Offset, strconv.Itoa(sizes[name])})
	}
	rewritten = map[string][]byte{}
	for i, es := range edits {
		// From the end of the file back, so each edit leaves the ones before
		// it where they were.
		slices.SortFunc(es, func(a, b edit) int { return b.start - a.start })
		src := own[i].src
		for _, e := range es {
			src = slices.Concat(src[:e.start], []byte(e.value), src[e.end:])
		}
		rewritten[own[i].name] = src
	}
	return rewritten, ""
}

// goBound is a constant or variable named after a bound: the file that
// declares it, whether it's declared inside a function, and the number its
// value is written as, if it's written as one.
type goBound struct {
	file  int
	local bool
	value *ast.BasicLit
}

// goBounds finds every constant and variable named after a bound in an
// explorer's files, a function's own included: one there would hide the
// package-level one from the code around it. assigned is each bound the
// files' code assigns, increments or ranges over by name, such as a variable
// set again in init(), which rewriting its declaration wouldn't change.
func goBounds(files []goSource, sizes map[string]int) (found map[string][]goBound, assigned map[string]bool) {
	found, assigned = map[string][]goBound{}, map[string]bool{}
	assigns := func(e ast.Expr) {
		if id, ok := e.(*ast.Ident); ok {
			if _, bound := sizes[id.Name]; bound {
				assigned[id.Name] = true
			}
		}
	}
	for i, f := range files {
		top := map[ast.Decl]bool{}
		for _, d := range f.file.Decls {
			top[d] = true
		}
		ast.Inspect(f.file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				for _, e := range n.Lhs {
					assigns(e)
				}
			case *ast.IncDecStmt:
				assigns(n.X)
			case *ast.RangeStmt:
				assigns(n.Key)
				assigns(n.Value)
			}
			g, ok := n.(*ast.GenDecl)
			if !ok || g.Tok != token.CONST && g.Tok != token.VAR {
				return true
			}
			for _, spec := range g.Specs {
				v, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for j, name := range v.Names {
					if _, bound := sizes[name.Name]; !bound {
						continue
					}
					c := goBound{file: i, local: !top[g]}
					if j < len(v.Values) {
						if lit, ok := v.Values[j].(*ast.BasicLit); ok && lit.Kind == token.INT {
							c.value = lit
						}
					}
					found[name.Name] = append(found[name.Name], c)
				}
			}
			return true
		})
	}
	return found, assigned
}

// boundConst finds a bound's constant in a driver, or a Python core's
// explorer, to change its value: "const Capacity = 2;" in TypeScript, and
// "Capacity = 2" in Python. A Go explorer's are found by goLarger.
func boundConst(name string) *regexp.Regexp {
	return regexp.MustCompile(`(?m)^(\s*(?:export\s+)?(?:const\s+|let\s+)?` + regexp.QuoteMeta(name) +
		`\s*(?::\s*number\s*)?=\s*)(\d+)(\s*;?\s*(?://.*|#.*)?)$`)
}

// declaresBounds says whether a driver declares a constant for each of the
// bounds, named after it, so the gate can make it one size larger.
func declaresBounds(src []byte, sizes map[string]int) bool {
	if len(sizes) == 0 {
		return false
	}
	for name := range sizes {
		if len(boundConst(name).FindAllIndex(src, -1)) != 1 {
			return false
		}
	}
	return true
}

// largerExplorer is a driver's source with its bounds one size larger.
func largerExplorer(src []byte, sizes map[string]int) []byte {
	names := make([]string, 0, len(sizes))
	for n := range sizes {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		src = boundConst(name).ReplaceAll(src, []byte("${1}"+strconv.Itoa(sizes[name])+"${3}"))
	}
	return src
}

// largerRefused is why the gate can't make a Go explorer one size larger in
// the sandbox's copy of its package. It's a check not claimed, with this
// reason, never a gate that fails to finish.
type largerRefused struct{ reason string }

func (e *largerRefused) Error() string { return e.reason }

// agreementOnly runs just the agreement step, in the same sandbox.
const agreementOnly = `exec 2>&1
cd /src
` + agreementStep

// exploreLarger explores the package again with its explorer one size
// larger.
func (g Go) exploreLarger(ctx context.Context, projectDir, pkg string, sizes map[string]int) (Exploration, error) {
	root, err := moduleRoot(projectDir, pkg)
	if err != nil {
		return Exploration{}, err
	}
	rel, err := filepath.Rel(root, pkg)
	if err != nil {
		return Exploration{}, err
	}
	name, err := packageName(pkg)
	if err != nil {
		return Exploration{}, err
	}
	work, err := os.MkdirTemp("", "invariant-go-larger-")
	if err != nil {
		return Exploration{}, err
	}
	defer os.RemoveAll(work)
	src, agreeDir := filepath.Join(work, "src"), filepath.Join(work, "agree")
	if err := copyTree(root, src); err != nil {
		return Exploration{}, err
	}
	// The explorer is made larger in the copy, which is what the sandbox
	// builds, by the same rule that chose to run the check. With no bound
	// to make larger, the copy is explored as it is. Git's selection of the
	// files can leave out one the package on disk has, and then the copy
	// may refuse what the package allowed: the check isn't claimed (#960).
	if len(sizes) > 0 {
		copied := filepath.Join(src, rel)
		rewritten, reason := goLarger(copied, sizes)
		if reason != "" {
			return Exploration{}, &largerRefused{"in the sandbox's copy, " + reason}
		}
		for name, b := range rewritten {
			if err := os.WriteFile(filepath.Join(copied, name), b, 0o644); err != nil {
				return Exploration{}, err
			}
		}
	}
	if err := os.MkdirAll(agreeDir, 0o755); err != nil {
		return Exploration{}, err
	}
	// Without $INVARIANT_TRACES, an explorer with Try is only counted.
	if err := os.WriteFile(filepath.Join(agreeDir, "zz_invariant_agreement_test.go"), []byte(explorerTest(pkg, name)), 0o644); err != nil {
		return Exploration{}, err
	}
	if err := pulled(ctx, g.GoImage); err != nil {
		return Exploration{}, err
	}
	var out bytes.Buffer
	cmd := toolchain.Docker(ctx, "run", "--rm", "--network", "none", "--memory", "2g", "--pids-limit", "512",
		"-e", "GOTOOLCHAIN=local", "-e", "GOFLAGS=-mod=readonly", "-e", "GOCACHE=/tmp/gocache", "-e", "HOME=/tmp",
		"-e", "CGO_ENABLED=0", "-e", "PKG="+filepath.ToSlash(rel),
		"-v", src+":/src", "-v", agreeDir+":/agree:ro", "-w", "/src", g.GoImage, "sh", "-c", agreementOnly)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return Exploration{}, fmt.Errorf("running the Go sandbox: %w", err)
		}
	}
	return parseLarger(out.String())
}

// parseLarger reads the output of the sandbox that runs the agreement step
// alone.
func parseLarger(out string) (Exploration, error) {
	s, err := splitMarkers(out, 1)
	if err != nil {
		return Exploration{}, err
	}
	if states, depth, ok := agreement(s[0].out); ok && s[0].code == 0 {
		return Exploration{OK: true, States: states, Depth: depth}, nil
	}
	return Exploration{Message: lastLines(s[0].out, 20)}, nil
}

// countScript runs a TypeScript or Python conformance driver in count mode:
// it explores as always, and writes only how many states it reached, and
// how deep its search went, to $INVARIANT_COUNT.
const countScript = `exec 2>&1
cd /src
/usr/bin/timeout %d %s > /out/driver.log 2>&1 ; echo "@@invariant count=$?"
`

// countTimeout caps a driver's count one size larger. A driver explores
// more slowly than TLC, so it gets twice TLC's time. One that runs out
// claims nothing and fails nothing, as TLC doesn't when it runs out.
const countTimeout = 2 * largerTimeout

// boundsFile is where a TypeScript or Python project's bounds live: at the
// top of its conformance driver, or of its explorer for a Python core.
func boundsFile(p *project.Project) string {
	if p.Manifest.Language == "python" {
		if _, err := os.Stat(filepath.Join(p.CodeDir(), "explore.py")); err == nil {
			return filepath.Join(p.Manifest.Code, "explore.py")
		}
	}
	return p.Manifest.Conformance
}

// countLarger runs an exhaustive driver again with its bounds one size
// larger, in count mode, and returns what it reached (D-0068, D-0076).
func countLarger(ctx context.Context, image, runner string, p *project.Project, sizes map[string]int) (Exploration, error) {
	work, err := os.MkdirTemp("", "invariant-larger-")
	if err != nil {
		return Exploration{}, err
	}
	defer os.RemoveAll(work)
	src, out := filepath.Join(work, "src"), filepath.Join(work, "out")
	runtime := filepath.Join(work, "runtime")
	if err := copyTree(p.Dir, src); err != nil {
		return Exploration{}, err
	}
	bounds := filepath.Join(src, boundsFile(p))
	b, err := os.ReadFile(bounds)
	if err != nil {
		return Exploration{}, err
	}
	if err := os.WriteFile(bounds, largerExplorer(b, sizes), 0o644); err != nil {
		return Exploration{}, err
	}
	if err := writeNaginiRuntime(runtime); err != nil {
		return Exploration{}, err
	}
	if err := writeHarness(src, runtime, p); err != nil {
		return Exploration{}, err
	}
	if err := writePythonLauncher(runtime); err != nil {
		return Exploration{}, err
	}
	if err := os.MkdirAll(out, 0o777); err != nil {
		return Exploration{}, err
	}
	if err := pulled(ctx, image); err != nil {
		return Exploration{}, err
	}
	var buf bytes.Buffer
	args := []string{"run", "--rm", "--network", "none", "--memory", "2g", "--pids-limit", "512"}
	if runner == "python" {
		args = append(args, "--platform", "linux/amd64")
		runner = "/usr/local/bin/python -S -s -P /runtime/invariant_python.py driver"
	} else {
		runner += ` "$DRIVER"`
	}
	args = append(args,
		"-e", "HOME=/tmp", "-e", "PYTHONHASHSEED=0", "-v", runtime+":/runtime:ro",
		"-e", "DRIVER="+filepath.ToSlash(p.Manifest.Conformance), "-e", "INVARIANT_COUNT=/out/count.json",
		"-v", src+":/src", "-v", out+":/out", "-w", "/src", image, "/bin/sh", "-c", fmt.Sprintf(countScript, int(countTimeout.Seconds()), runner))
	cmd := toolchain.Docker(ctx, args...)
	cmd.Stdout, cmd.Stderr = &buf, &buf
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return Exploration{}, fmt.Errorf("running the sandbox: %w", err)
		}
	}
	s, err := splitMarkers(buf.String(), 1)
	if err != nil {
		return Exploration{}, err
	}
	return countOutcome(out, s[0].code), nil
}

// A driver's log is kept to its last megabyte, and a count is a few bytes.
const (
	driverLogLimit = 1 << 20
	countLimit     = 1 << 16
)

// countOutcome says how the count one size larger went, from the run's exit
// code and what it left in out, the directory the sandbox shared with the
// gate. The driver owns those files, so each is read only as a regular file
// inside that directory: a link out of it, to a file on the host, is never
// followed, and nothing of it reaches the message (#816).
func countOutcome(out string, code int) Exploration {
	var count struct {
		States int64 `json:"states"`
		Depth  int   `json:"depth"`
	}
	switch {
	case code == 124 || code == 143:
		return Exploration{Unfinished: true, Message: fmt.Sprintf("the driver didn't finish counting one size larger within %s", countTimeout)}
	case code != 0:
		log, err := readSandboxOutput(out, "driver.log", driverLogLimit)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return Exploration{Message: "the driver failed one size larger, and its log wasn't read: " + err.Error()}
		}
		return Exploration{Message: "the driver failed one size larger:\n" + lastLines(string(log), 20)}
	}
	raw, err := readSandboxOutput(out, "count.json", countLimit)
	if err != nil || json.Unmarshal(raw, &count) != nil || count.States <= 0 {
		return Exploration{Message: "the driver wrote no count to $INVARIANT_COUNT, as {\"states\": N, \"depth\": D}"}
	}
	return Exploration{OK: true, States: count.States, Depth: count.Depth}
}

// largerTimeout caps TLC's run one size larger. A model that grows past it
// keeps the claim it has within the bounds.
const largerTimeout = 3 * time.Minute

// compareLarger says whether the code agrees with the model one size past
// the bounds.
func compareLarger(bounds map[string]string, model *tlc.Result, code *Exploration, problem string) *Larger {
	l := &Larger{Bounds: bounds, Message: problem}
	switch {
	case model == nil:
	case model.Outcome != tlc.Passed:
		l.Message = "TLC found a problem one size larger: " + describe(*model)
	case code != nil && code.Unfinished:
		l.Message = code.Message
	case code == nil || !code.OK:
		l.Required = true
		l.Message = "couldn't explore the code one size larger"
		if code != nil && code.Message != "" {
			l.Message += ":\n" + code.Message
		}
	default:
		l.Required = true
		l.States, l.Depth, l.WantStates, l.WantDepth = code.States, code.Depth, model.DistinctStates, model.Depth
		l.Passed = code.States == model.DistinctStates && code.Depth == model.Depth
		if !l.Passed {
			l.Message = fmt.Sprintf("one size larger, the code reaches %d states in %d levels, and the model reaches %d in %d", code.States, code.Depth, model.DistinctStates, model.Depth)
		}
	}
	return l
}
