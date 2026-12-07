// Package verify runs every check the gate requires on one project and
// reports what each check established.
package verify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gitdek/invariant/internal/conformance"
	"github.com/gitdek/invariant/internal/gobra"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/tla"
	"github.com/gitdek/invariant/internal/tlc"
	"github.com/gitdek/invariant/internal/toolchain"
)

// Report records checks, lock data and independently supplied component proofs,
// conformance, runtime tests and assertions, and unverified declared assumptions.
// AttributeComponentProofs, AttributeComponentConformance,
// AttributeComponentRuntime and AttributeComponentAssumptions each replace or
// clear only their own kind after validating incoming and retained evidence on a
// detached inventory. Invalid or stale evidence leaves the report unchanged.
// Attribution owns nested values and canonically fingerprints them, including
// after JSON decoding, while preserving meaningful sequence order. Runtime
// tests and assertions qualify independently from actual outcomes and matching
// provenance; process success alone establishes neither. JSON retains all kinds;
// Markdown renders component proof coverage with a declared-assumptions footer.
// Attribution adds no discovery, instrumentation, execution or gate connection;
// supplied data does not attest that a tool ran or that an assumption holds.
type Report struct {
	Project  string `json:"project"`
	Passed   bool   `json:"passed"`
	Decision string `json:"decision"`
	// Ratified says who ratified a factory project, and Proposal hashes what
	// its lock holds now. The two must agree.
	Ratified *project.Ratification `json:"ratified,omitempty"`
	Proposal string                `json:"proposal,omitempty"`
	// Journal is the ratification a lock ratified by hand names instead, as
	// the journal of the repository the project is in records it, when that
	// repository keeps one (D-0204, D-0208). It must name what the lock
	// holds now, too.
	Journal *JournalRatification `json:"journal,omitempty"`
	// ModelOnly marks a check of the model alone, with no code and no build,
	// as the factory runs on a draft before anyone ratifies it.
	ModelOnly bool              `json:"model_only,omitempty"`
	Bounds    map[string]string `json:"bounds"`
	Pins      []Pin             `json:"pins"`
	Design    Design            `json:"design"`
	Witnesses []Witness         `json:"witnesses"`
	Bugs      []Bug             `json:"bugs"`
	// Properties and Fairness are the liveness checks (D-0069): each
	// temporal property under the ratified fairness, and each fairness
	// statement's action as a step the model takes.
	Properties []Property `json:"properties,omitempty"`
	Fairness   []Fair     `json:"fairness,omitempty"`
	// TLAPS proves the ratified invariants the manifest selects at every
	// size, from the model alone (#360). It's evidence of its own: it
	// says nothing of the code, and TLC's check within the bounds stands
	// beside it.
	TLAPS []TLAPSProof `json:"tlaps,omitempty"`
	// Code-level evidence: agreement for a state machine explored from its
	// initial state, conformance for code run by a driver, and a proof when
	// the language has a verifier for the code.
	Agreement   *Agreement          `json:"agreement,omitempty"`
	Conformance *conformance.Result `json:"conformance,omitempty"`
	Code        *Code               `json:"code,omitempty"`
	// Components attributes supplied proofs, assumptions, conformance and runtime
	// tests and assertions independently in an explicit inventory. Legacy checks
	// and other evidence kinds cannot establish component proof coverage.
	Components  *ComponentEvidence       `json:"components,omitempty"`
	Application *PythonApplicationReport `json:"application,omitempty"`
	// Larger is agreement again, one size past the bounds, for code whose
	// explorer names its bounds (D-0068). For a Go project whose explorer
	// can't be made larger, it claims nothing and says why (#960).
	Larger *Larger `json:"larger,omitempty"`
	// Existing is the code an existing-code project checked, as it was
	// (D-0054). The fingerprint covers it, so a receipt names that code.
	Existing []ExistingCode `json:"existing,omitempty"`
	// FileSelection names how Go or TypeScript's staging root supplies
	// files: "git" or "directory". Older and model-only reports omit it.
	FileSelection string `json:"file_selection,omitempty"`
	// Assurance records what successful code checks established: "proved",
	// "tested against the model", or "unchecked" (D-0024). Explicit components
	// use "component evidence", with each proof recorded separately.
	Assurance string    `json:"assurance"`
	Build     Build     `json:"build"`
	Toolchain Toolchain `json:"toolchain"`
	// TLCAttempts is operational history, excluded from the evidence fingerprint.
	TLCAttempts []tlc.Attempt `json:"tlc_attempts,omitempty"`

	// Reader is explanatory evidence with an independent identity.
	Reader *Reader `json:"reader,omitempty"`

	// Agent names the coding agent that wrote the code, and nothing else
	// about it (#179): the one the project's manifest records, or the one
	// that built it, where synthesis or the factory knows it. The gate
	// checks the code whoever wrote it, so the fingerprint leaves it out.
	Agent       string `json:"agent,omitempty"`
	Fingerprint string `json:"fingerprint"`
	GeneratedAt string `json:"generated_at"`
}

// Pin compares a ratified statement's pinned hash with its text today,
// including everything the statement depends on.
type Pin struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Says  string `json:"says"`
	Want  string `json:"want"`
	Got   string `json:"got,omitempty"`
	Match bool   `json:"match"`
	Error string `json:"error,omitempty"`
	// Layout compares the statement's layout pin with where its tokens,
	// and those of everything it depends on, are today (#814). A report
	// from before layout pins has none, and neither has a pin of a model
	// the gate can't read.
	Layout *LayoutPin `json:"layout,omitempty"`
}

// LayoutPin compares a statement's layout pin with its layout today. Want is
// the lock's layout pin, ratified or, when Migrated, added by migration; it's
// empty when the lock pins no layout yet, and then nothing is compared.
// Moved says where the layout first moved, when the gate could read the
// model as it was ratified.
type LayoutPin struct {
	Want     string    `json:"want,omitempty"`
	Migrated bool      `json:"migrated,omitempty"`
	Got      string    `json:"got"`
	Match    bool      `json:"match"`
	Moved    *tla.Move `json:"moved,omitempty"`
}

// LayoutHolds says whether the statement's layout is as its lock pins it:
// it is, or the lock pins no layout yet, or the report is from before
// layout pins.
func (p Pin) LayoutHolds() bool {
	return p.Layout == nil || p.Layout.Want == "" || p.Layout.Match
}

// LayoutMoved says whether the statement's tokens are the ratified ones and
// one of them moved: a failure of its own, apart from a changed text.
func (p Pin) LayoutMoved() bool { return p.Match && !p.LayoutHolds() }

// Design is TLC's check of every ratified invariant within the bounds.
type Design struct {
	Passed          bool        `json:"passed"`
	Outcome         string      `json:"outcome"`
	Spec            string      `json:"spec"`
	Invariants      []string    `json:"invariants"`
	Violated        string      `json:"violated,omitempty"`
	Message         string      `json:"message,omitempty"`
	DistinctStates  int64       `json:"distinct_states"`
	StatesGenerated int64       `json:"states_generated"`
	Depth           int         `json:"depth"`
	Trace           []tlc.State `json:"trace,omitempty"` // the counterexample, when there is one
}

// Witness shows a ratified witness is reachable, so the invariants aren't
// holding only because the model can't do anything.
type Witness struct {
	Name    string         `json:"name"`
	Says    string         `json:"says"`
	Reached bool           `json:"reached"`
	Steps   int            `json:"steps,omitempty"` // the shortest behavior that reaches it
	Message string         `json:"message,omitempty"`
	Trace   *tlc.TraceFile `json:"trace,omitempty"`
}

// Bug shows the invariants catch a ratified bug: with the bug's action added
// to Next, TLC must find the expected invariant violated.
type Bug struct {
	Name           string             `json:"name"`  // the bug's TLA+ action
	Label          string             `json:"label"` // the same name in kebab case, for files and receipts
	Says           string             `json:"says"`
	Expect         string             `json:"expect"`
	Caught         bool               `json:"caught"`
	Outcome        string             `json:"outcome"`
	Violated       string             `json:"violated,omitempty"`
	Steps          int                `json:"steps,omitempty"`
	Trace          string             `json:"trace,omitempty"` // file under traces/, when written
	Counterexample *tlc.TraceFile     `json:"counterexample,omitempty"`
	Message        string             `json:"message,omitempty"`
	CodeBehavior   string             `json:"code_behavior,omitempty"`
	Replay         *BugReplayEvidence `json:"replay,omitempty"`
}

// Agreement compares the implementation's state space with the model's:
// exploring the code from its initial state must reach exactly the states TLC
// found, at the same depth.
type Agreement struct {
	Passed     bool   `json:"passed"`
	States     int64  `json:"states"`
	Depth      int    `json:"depth"`
	WantStates int64  `json:"want_states"`
	WantDepth  int    `json:"want_depth"`
	Message    string `json:"message,omitempty"`
}

// Code is the code-level verifier's result.
type Code struct {
	Verifier   string         `json:"verifier"`
	Passed     bool           `json:"passed"`
	Functions  []string       `json:"functions"`
	Contracts  []string       `json:"contracts"`
	Unverified []string       `json:"unverified,omitempty"` // functions the verifier never saw
	Overflow   bool           `json:"overflow_checked"`
	Errors     []string       `json:"errors,omitempty"`
	Members    []gobra.Member `json:"members,omitempty"` // diagnostics, excluded from the fingerprint
}

// Build is the language's own static checks and tests, such as go vet and
// go test, run in a sandbox.
type Build struct {
	Passed bool        `json:"passed"`
	Steps  []BuildStep `json:"steps"`
	Output string      `json:"output,omitempty"`
}

// BuildStep is one build or test command.
type BuildStep struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
}

// Toolchain records exactly what did the checking.
type Toolchain struct {
	TLC                string                        `json:"tlc"`
	TLCRelease         string                        `json:"tlc_release"`
	TLCJarSHA256       string                        `json:"tlc_jar_sha256"`
	JavaImage          string                        `json:"java_image"`
	GobraImage         string                        `json:"gobra_image,omitempty"`
	GoImage            string                        `json:"go_image,omitempty"`
	NodeImage          string                        `json:"node_image,omitempty"`
	PythonImage        string                        `json:"python_image,omitempty"`
	PythonDependencies *toolchain.PythonDependencies `json:"python_dependencies,omitempty"`
	NaginiRecipe       string                        `json:"nagini_recipe,omitempty"`
	DepsBase           string                        `json:"deps_base,omitempty"`   // where an existing-code project's dependencies image starts
	DepsRecipe         string                        `json:"deps_recipe,omitempty"` // the recipe, manifest and lockfile it was built from
	Go                 string                        `json:"go,omitempty"`
	TLAPS              *TLAPSTool                    `json:"tlaps,omitempty"` // the TLAPS sandbox, when a proof ran in it (#360)
}

// Run verifies the project in dir. When outDir isn't empty, it writes each
// counterexample to outDir/traces as JSON.
func Run(ctx context.Context, dir, outDir string, tc toolchain.Toolchain, options ...Options) (*Report, error) {
	return gate(ctx, dir, outDir, tc, false, options...)
}

// RunModel checks the project's model alone: its pins, TLC, the witnesses and
// the known bugs. The factory runs it on a draft before asking anyone to
// ratify the draft's statements.
func RunModel(ctx context.Context, dir string, tc toolchain.Toolchain, options ...Options) (*Report, error) {
	return gate(ctx, dir, "", tc, true, options...)
}

// ErrComponents rejects explicit code modes without an execution adapter.
var ErrComponents = errors.New("component verification is not supported yet")

// ErrPythonApplication is retained for callers of the earlier discovery API.
var ErrPythonApplication = errors.New("existing Python application execution is not supported yet")

// Check loads the project at dir and says whether the gate can verify its
// code, before verification tools run. Sampled existing Python uses the same
// preflight as prepared sessions; unsupported modes never reach tool setup.
func Check(dir string) error {
	p, err := project.Load(dir)
	if err != nil {
		return err
	}
	if isPythonApplication(p) {
		return pythonApplicationPreflight(p)
	}
	if p.Manifest.Components != nil {
		return ErrComponents
	}
	return nil
}

func gate(ctx context.Context, dir, outDir string, tc toolchain.Toolchain, model bool, options ...Options) (*Report, error) {
	o, err := gateOptions(options)
	if err != nil {
		return nil, err
	}
	r, err := gateSelected(ctx, dir, outDir, tc, model, nil, false, o, nil)
	if err != nil {
		return nil, err
	}
	return r, nil
}

// The gate retains one admitted immutable image for ordinary and larger runs.
func gateWithPythonDependencies(ctx context.Context, dir, outDir string, tc toolchain.Toolchain, deps *toolchain.PythonDependencies) (*Report, error) {
	r, err := gateSelected(ctx, dir, outDir, tc, false, deps, true, Options{}, nil)
	if err != nil {
		return nil, err
	}
	return r, nil
}

func gateSelected(ctx context.Context, dir, outDir string, tc toolchain.Toolchain, model bool, deps *toolchain.PythonDependencies, selected bool, options Options, budget *tlc.Budget) (report *Report, err error) {
	dir, err = filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	p, err := project.Load(dir)
	if err != nil {
		return nil, err
	}
	if !model && isPythonApplication(p) {
		if len(p.Manifest.TLAPS) > 0 {
			return nil, ErrTLAPSApplication
		}
		return completeReader(ctx, p, func(ctx context.Context) (*Report, error) {
			return runPythonApplication(ctx, p, outDir, tc, options)
		})
	}
	if !model && p.Manifest.Components != nil {
		return nil, ErrComponents
	}
	raw, err := os.ReadFile(p.ModulePath())
	if err != nil {
		return nil, err
	}
	src := string(raw)
	var lang Language
	if !model {
		if lang, err = languageFor(p, tc); err != nil {
			return nil, err
		}
	}
	if name, err := tla.ModuleName(src); err != nil || name != p.ModuleName() {
		return nil, fmt.Errorf("%s: the MODULE header must name %s", p.Manifest.Module, p.ModuleName())
	}
	work, err := os.MkdirTemp("", "invariant-")
	if err != nil {
		return nil, err
	}
	completion, _ := ctx.Value(readerCompletionKey{}).(*readerCompletion)
	if completion != nil {
		completion.cleanup = func() { os.RemoveAll(work) }
	} else {
		defer os.RemoveAll(work)
	}

	modelDir, err := stage(work, "model-snapshot", p, src, "")
	if err != nil {
		return nil, err
	}
	reader := snapshotReader(p, modelDir, raw, completion)
	// The modules beside the model are read from the snapshot every check
	// runs on, so a pin covers what TLC is given (#812).
	includes, err := tla.Siblings(modelDir, p.ModuleName()+".tla")
	if err != nil {
		return nil, err
	}

	r := &Report{
		Project:   p.Manifest.Name,
		Decision:  p.Lock.Decision,
		ModelOnly: model,
		Bounds:    p.Lock.Bounds,
		Pins:      checkPins(src, includes, p.Lock.Statements),
		Toolchain: Toolchain{TLCRelease: toolchain.TLCRelease, TLCJarSHA256: toolchain.TLCJarSHA256, JavaImage: tc.JavaImage},
		// The gate reads only the project, so it names the agent its manifest
		// records, if any (#179).
		Agent: p.Manifest.Agent,
	}
	ratification(ctx, r, p.Dir, p.Lock)
	nameMoves(ctx, r.Pins, src, includes, p.Dir, options.Ratified, p.Lock)
	var stagingRoot string
	switch lang.(type) {
	case Go:
		stagingRoot, err = moduleRoot(p.Dir, p.CodeDir())
		if err != nil {
			return nil, err
		}
		r.Toolchain.GobraImage, r.Toolchain.GoImage, r.Toolchain.Go = tc.GobraImage, tc.GoImage, goVersion(ctx)
	case TypeScript:
		stagingRoot = p.Dir
		r.Toolchain.NodeImage = tc.NodeImage
	case ExistingTypeScript:
		root, _, err := PackageRoot(dir)
		if err != nil {
			return nil, err
		}
		stagingRoot = root
		if r.Existing, err = HashExisting(root, p.Manifest.Existing); err != nil {
			return nil, err
		}
		pkg, errP := os.ReadFile(filepath.Join(root, "package.json"))
		lock, errL := os.ReadFile(filepath.Join(root, "package-lock.json"))
		if err := errors.Join(errP, errL); err != nil {
			return nil, err
		}
		r.Toolchain.DepsBase, r.Toolchain.DepsRecipe = toolchain.NodeDepsBase, toolchain.DepsRecipe(pkg, lock)
	case Python:
		r.Toolchain.PythonImage = tc.PythonImage
		if !selected {
			deps, err = toolchain.PythonDepsImage(ctx, p.Dir)
			if err != nil {
				return nil, err
			}
		}
		image := tc.PythonImage
		if deps != nil {
			image = deps.Image
		}
		lang = Python{Image: image, prepared: true}
		r.Toolchain.PythonDependencies = deps
		if proved, _, err := naginiSources(p.CodeDir()); err == nil && len(proved) > 0 {
			r.Toolchain.NaginiRecipe = toolchain.NaginiRecipe()
		}
	}
	if stagingRoot != "" {
		inGit, err := stagingInGit(stagingRoot, false)
		if err != nil {
			return nil, err
		}
		r.FileSelection = "directory"
		if inGit {
			r.FileSelection = "git"
		}
	}
	if budget == nil {
		budget, err = tlcBudget(ctx, options.TLCParallel)
		if err != nil {
			return nil, err
		}
	}
	runner := tlc.Runner{Image: tc.JavaImage, Jar: tc.TLCJar, Budget: budget, CheckRoot: work}
	defer func() { r.TLCAttempts = budget.Attempts() }()
	defer func() {
		if report != nil && err == nil {
			compute := func() { r.Reader = reader.compute(ctx, runner, r.Design, r.Bugs, r.Witnesses, r.Toolchain.TLC) }
			if completion != nil {
				completion.compute = compute
			} else {
				compute()
			}
		}
	}()
	cfg := tlc.Config{Specification: p.SpecName(), Constants: p.Lock.Bounds, Invariants: p.Invariants()}
	witnesses, bugs := p.Of(project.Witness), p.Of(project.Bug)
	r.Witnesses = make([]Witness, len(witnesses))
	r.Bugs = make([]Bug, len(bugs))
	properties, fairness := p.Of(project.Property), p.Of(project.Fairness)
	if len(properties) > 0 {
		r.Properties = make([]Property, len(properties))
	}
	if len(fairness) > 0 {
		r.Fairness = make([]Fair, len(fairness))
	}
	isProperty := map[string]bool{}
	for _, s := range properties {
		isProperty[s.Name] = true
	}
	// Fairness stated in the spec itself would be missing from the bug
	// checks and unchecked, so a project with properties states it only in
	// fairness statements.
	unfairSpec := ""
	if len(properties) > 0 && specFairness(src, includes, p) {
		unfairSpec = "the spec states fairness itself. State it in fairness statements instead, so every check uses it and the gate can check it"
	}
	var evidence recordedEvidence

	// Independent checks wait for TLC capacity without cancelling each other.
	// Each goroutine writes only its own part of the report.
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
	)
	spawn := func(check func() error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := check(); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
		}()
	}

	spawn(func() error {
		d, err := stage(work, "design", p, src, "")
		if err != nil {
			return err
		}
		res, err := runner.Check(ctx, d, p.ModuleName(), cfg)
		if err != nil {
			return err
		}
		r.Toolchain.TLC = res.Version
		r.Design = Design{
			Passed: res.Outcome == tlc.Passed, Outcome: string(res.Outcome), Spec: cfg.Specification,
			Invariants: cfg.Invariants, Violated: res.Invariant, Message: res.Message,
			DistinctStates: res.DistinctStates, StatesGenerated: res.StatesGenerated, Depth: res.Depth,
			Trace: res.Trace,
		}
		return nil
	})

	for i, w := range witnesses {
		spawn(func() error {
			name, never := "Witness_"+w.Name, "Invariant_Never_"+w.Name
			wrapper := fmt.Sprintf("---- MODULE %s ----\nEXTENDS %s\n%s == ~%s\n====\n", name, p.ModuleName(), never, w.Name)
			d, err := stage(work, name, p, src, wrapper)
			if err != nil {
				return err
			}
			res, err := runner.Check(ctx, d, name, tlc.Config{Specification: cfg.Specification, Constants: cfg.Constants, Invariants: []string{never}})
			if err != nil {
				return err
			}
			out := Witness{Name: w.Name, Says: w.Says}
			switch {
			case res.Outcome == tlc.Violated && res.Invariant == never:
				out.Reached, out.Steps = true, len(res.Trace)-1
				retainWitnessTrace(&out, res, p.ModuleName())
			case res.Outcome == tlc.Passed:
				out.Message = "no reachable state satisfies it, so the invariants may hold vacuously"
			default:
				out.Message = describe(res)
			}
			r.Witnesses[i] = out
			return nil
		})
	}

	for i, s := range properties {
		spawn(func() error {
			if unfairSpec != "" {
				r.Properties[i] = Property{Name: s.Name, Label: kebab(s.Name), Says: s.Says, Message: unfairSpec}
				return nil
			}
			name := "Property_" + s.Name
			wrapper := fmt.Sprintf("---- MODULE %s ----\nEXTENDS %s\n%s\n====\n", name, p.ModuleName(), fairSpec("Invariant_FairSpec", cfg.Specification, p.FairnessNames()))
			d, err := stage(work, name, p, src, wrapper)
			if err != nil {
				return err
			}
			res, err := runner.Check(ctx, d, name, tlc.Config{Specification: "Invariant_FairSpec", Constants: cfg.Constants, Properties: []string{s.Name}})
			if err != nil {
				return err
			}
			out := propertyResult(s, res)
			defer func() { r.Properties[i] = out }()
			if outDir != "" && len(res.Trace) > 0 {
				out.Trace = out.Label + ".json"
				return writeTrace(filepath.Join(outDir, "traces", out.Trace), res, p.ModuleName(), "property "+out.Label)
			}
			return nil
		})
	}

	for i, f := range fairness {
		spawn(func() error {
			c, err := fairnessOf(src, includes, f.Name)
			if err != nil {
				r.Fairness[i] = Fair{Name: f.Name, Says: f.Says, Message: err.Error()}
				return nil
			}
			name := "Fairness_" + f.Name
			wrapper := fmt.Sprintf("---- MODULE %s ----\nEXTENDS %s\nInvariant_WithAction == Init /\\ [][Next \\/ %s]_vars\nInvariant_InNext == %s\n====\n",
				name, p.ModuleName(), c.steps(), c.inNext())
			d, err := stage(work, name, p, src, wrapper)
			if err != nil {
				return err
			}
			res, err := runner.Check(ctx, d, name, tlc.Config{Specification: "Invariant_WithAction", Constants: cfg.Constants, Properties: []string{"Invariant_InNext"}})
			if err != nil {
				return err
			}
			r.Fairness[i] = fairResult(f, c, res)
			return nil
		})
	}

	for i, b := range bugs {
		spawn(func() error {
			out := Bug{Name: b.Name, Label: kebab(b.Name), Says: b.Says, Expect: b.Expect, CodeBehavior: b.CodeBehavior}
			if driverBugReplay(p, b) {
				out.Replay = &BugReplayEvidence{Required: true, Status: "replay-unavailable", Message: "No checked counterexample is available."}
			}
			defer func() { r.Bugs[i] = out }()
			if isProperty[b.Expect] {
				return checkPropertyBug(ctx, &out, b, work, outDir, p, src, runner, cfg, unfairSpec)
			}
			// The bug runs alongside the model: every behavior the model allows,
			// plus the bug's own steps.
			name := "Bug_" + b.Name
			wrapper := fmt.Sprintf("---- MODULE %s ----\nEXTENDS %s\nInvariant_BuggySpec == Init /\\ [][Next \\/ %s]_vars\n====\n", name, p.ModuleName(), b.Name)
			d, err := stage(work, name, p, src, wrapper)
			if err != nil {
				return err
			}
			res, err := runner.Check(ctx, d, name, tlc.Config{Specification: "Invariant_BuggySpec", Constants: cfg.Constants, Invariants: cfg.Invariants})
			if err != nil {
				return err
			}
			out.Outcome, out.Violated = string(res.Outcome), res.Invariant
			retainBugTrace(&out, res, p.ModuleName())
			prepareBugReplay(ctx, &out, b, p, modelDir, runner, cfg, res, project.Invariant)
			if res.Outcome == tlc.Violated && res.Invariant == b.Expect {
				out.Caught, out.Steps = true, len(res.Trace)-1
			} else {
				out.Message = "expected " + b.Expect + " to be violated; " + describe(res)
			}
			if outDir != "" && len(res.Trace) > 0 {
				out.Trace = out.Label + ".json"
				return writeTrace(filepath.Join(outDir, "traces", out.Trace), res, p.ModuleName(), "known bug "+out.Label)
			}
			return nil
		})
	}

	if !model && len(p.Manifest.TLAPS) > 0 {
		spawn(func() (err error) {
			r.TLAPS, r.Toolchain.TLAPS, err = proveTLAPS(ctx, work, p, src, includes)
			return err
		})
	}

	if !model {
		spawn(func() (err error) {
			r.Code, err = lang.Verify(ctx, p.CodeDir())
			return err
		})
		spawn(func() (err error) {
			r.Build, evidence, err = checkRecorded(ctx, lang, p)
			return err
		})
	}

	// One size past the bounds (D-0068), for Go code whose explorer names
	// its bounds, and for code whose exhaustive TypeScript or Python driver
	// does (D-0076). TLC and the exploration run beside everything else.
	var (
		larger        map[string]string
		largerTLC     *tlc.Result
		largerCode    *Exploration
		largerError   string
		largerRefusal string
	)
	var exploreLarger func() (Exploration, error)
	if !model {
		var sizes map[string]int
		larger, sizes = largerBounds(p.Lock.Bounds)
		switch l := lang.(type) {
		case Go:
			// The explorer is found by what the package declares, whatever
			// its files are named, and its bounds in its own files. Where the
			// gate can't make them one size larger, in the package or in the
			// sandbox's copy of it, it claims nothing there, and the receipt
			// says why (#960).
			if _, reason := goLarger(p.CodeDir(), sizes); reason != "" {
				largerError = reason
			} else {
				exploreLarger = func() (Exploration, error) { return l.exploreLarger(ctx, p.Dir, p.CodeDir(), sizes) }
			}
		case TypeScript:
			if bounds, err := os.ReadFile(filepath.Join(p.Dir, boundsFile(p))); err == nil && Explores(p) && declaresBounds(bounds, sizes) {
				exploreLarger = func() (Exploration, error) { return countLarger(ctx, l.Image, "node", p, sizes) }
			}
		case Python:
			if bounds, err := os.ReadFile(filepath.Join(p.Dir, boundsFile(p))); err == nil && Explores(p) && declaresBounds(bounds, sizes) {
				exploreLarger = func() (Exploration, error) { return countLarger(ctx, l.Image, "python", p, sizes) }
			}
		}
		// A driver counts only once TLC has finished one size larger: its
		// count costs more than Go's exploration, and it says nothing
		// without TLC's.
		_, isGo := lang.(Go)
		after := !isGo
		if exploreLarger != nil {
			spawn(func() error {
				d, err := stage(work, "larger", p, src, "")
				if err != nil {
					return err
				}
				res, err := runner.CheckWithin(ctx, d, p.ModuleName(), tlc.Config{Specification: cfg.Specification, Constants: larger, Invariants: cfg.Invariants}, largerTimeout)
				if err != nil {
					mu.Lock()
					largerError = fmt.Sprintf("TLC didn't finish one size larger within %s: %v", largerTimeout, err)
					mu.Unlock()
					return nil
				}
				largerTLC = &res
				if after && res.Outcome == tlc.Passed {
					e, err := exploreLarger()
					if err != nil {
						return err
					}
					largerCode = &e
				}
				return nil
			})
			if !after {
				spawn(func() error {
					e, err := exploreLarger()
					if refused := (*largerRefused)(nil); errors.As(err, &refused) {
						mu.Lock()
						largerRefusal = refused.reason
						mu.Unlock()
						return nil
					}
					if err != nil {
						return err
					}
					largerCode = &e
					return nil
				})
			}
		}
	}

	wg.Wait()
	defer func() { err = errors.Join(err, evidence.recording.close(), evidence.replay.close()) }()
	if ctx.Err() != nil {
		return r, ctx.Err()
	}
	if !model {
		if err := executeCommandReplays(ctx, r, evidence.replay, runner, modelDir); err != nil {
			return r, err
		}
	}
	if firstErr != nil {
		return r, firstErr
	}
	if model {
		r.Passed = r.Design.Passed && modelPassed(r)
		r.Fingerprint = Fingerprint(*r)
		r.GeneratedAt = time.Now().UTC().Format(time.RFC3339)
		return r, nil
	}
	if evidence.Exploration != nil {
		a := agree(r.Design, *evidence.Exploration)
		r.Agreement = &a
	}
	// A Go explorer with Try records its attempts as it explores, and they're
	// checked as a driver's are (D-0090).
	if evidence.Exploration == nil || evidence.recording != nil || evidence.Traces != nil {
		c := conformance.Result{ModelStates: r.Design.DistinctStates, Message: evidence.Message}
		if evidence.recording != nil || evidence.Traces != nil {
			d, err := stage(work, "conformance", p, src, "")
			if err != nil {
				return nil, err
			}
			// A driver that explores completely, and records its attempts,
			// is checked for trying every step (D-0082, D-0085).
			var model *conformance.Model
			if Explores(p) {
				model = &conformance.Model{Larger: environmentLarger(p.Lock.Bounds, p.Manifest.Parameters)}
				if model.Steps, err = modelSteps(src, includes); err != nil {
					model.Problem = err.Error()
				}
			}
			if evidence.recording != nil {
				c, err = evidence.recording.check(ctx, runner, d, p.ModuleName(), p.Lock.Bounds, modelVariables(src, includes), r.Design.DistinctStates, model)
			} else {
				c, err = conformance.Check(ctx, runner, d, p.ModuleName(), p.Lock.Bounds, modelVariables(src, includes), r.Design.DistinctStates, evidence.Traces, model)
			}
			if err != nil {
				return nil, err
			}
		}
		// An exhaustive driver has seen every state the code can reach. With
		// every step a Next step, visiting every state the model reaches means
		// the code and the model reach exactly the same states.
		if c.Exhaustive = Explores(p); c.Exhaustive && c.Passed && int64(c.States) < c.ModelStates {
			c.Passed = false
			c.Message = fmt.Sprintf("the driver explores every state the code can reach, and it reached %d of the model's %d", c.States, c.ModelStates)
		}
		r.Conformance = &c
	}
	r.Assurance = r.CodeAssurance()
	r.Passed = r.Design.Passed && r.Build.Passed && (r.Agreement != nil || r.Conformance != nil)
	if r.Agreement != nil {
		r.Passed = r.Passed && r.Agreement.Passed
	}
	if r.Conformance != nil {
		r.Passed = r.Passed && r.Conformance.Passed
		if t := r.Conformance.Tried; t != nil {
			r.Passed = r.Passed && t.Passed
		}
	}
	if r.Code != nil {
		r.Passed = r.Passed && r.Code.Passed
	}
	replaysOK := activateBugReplays(r)
	r.Passed = r.Passed && modelPassed(r) && replaysOK
	// A refusal in the sandbox's copy claims nothing, as one in the package
	// does, unless TLC has already said why there (#960).
	if largerRefusal != "" && largerError == "" && (largerTLC == nil || largerTLC.Outcome == tlc.Passed) {
		largerTLC, largerCode, largerError = nil, nil, largerRefusal
	}
	if larger != nil && (largerTLC != nil || largerError != "") {
		r.Larger = compareLarger(larger, largerTLC, largerCode, largerError)
		// Code split from its environment must agree one size larger too,
		// once TLC can say what that is.
		if r.Larger.Required && !r.Larger.Passed {
			r.Passed = false
		}
	}
	r.Fingerprint = Fingerprint(*r)
	r.GeneratedAt = time.Now().UTC().Format(time.RFC3339)
	return r, nil
}

// CodeAssurance derives assurance from successful results, even when an older
// report's recorded label is stale. Other gate failures don't erase evidence.
func (r *Report) CodeAssurance() string {
	switch {
	case r.Components != nil && r.Components.Inventory.Mode == "explicit":
		return "component evidence"
	case r.ModelOnly:
		return ""
	case r.Code != nil && r.Code.Passed && len(r.Code.Functions) > 0:
		return "proved"
	case r.Application != nil && r.Application.tested():
		return "tested against the model"
	case r.Agreement != nil && r.Agreement.Passed, r.Conformance != nil && r.Conformance.Passed:
		return "tested against the model"
	default:
		return "unchecked"
	}
}

// modelPassed says whether the checks every run makes, code or not, passed:
// the pins, the ratification, the witnesses and the known bugs.
func modelPassed(r *Report) bool {
	ok := r.RatificationMatches()
	for _, pin := range r.Pins {
		ok = ok && pin.Match && pin.LayoutHolds()
	}
	for _, w := range r.Witnesses {
		ok = ok && w.Reached
	}
	for _, b := range r.Bugs {
		ok = ok && b.Caught
	}
	for _, p := range r.Properties {
		ok = ok && p.Holds
	}
	for _, f := range r.Fairness {
		ok = ok && f.InNext
	}
	for _, t := range r.TLAPS {
		ok = ok && t.Proved
	}
	return ok
}

// RatificationMatches says whether the lock still holds what was ratified:
// the proposal a ratifying comment names, or the one a person's ratify line
// names in the journal, for a lock ratified by hand. A lock ratified by hand
// in a repository that keeps no journal has nothing here to match, so it
// passes, as it always has.
func (r *Report) RatificationMatches() bool {
	switch {
	case r.Ratified != nil:
		return r.Proposal == r.Ratified.Proposal
	case r.Journal != nil:
		return r.Journal.Problem == "" && r.Proposal == r.Journal.Proposal
	}
	return true
}

// agree compares the implementation's exploration with TLC's.
func agree(d Design, e Exploration) Agreement {
	a := Agreement{States: e.States, Depth: e.Depth, WantStates: d.DistinctStates, WantDepth: d.Depth}
	switch {
	case !e.OK:
		a.Message = e.Message
	case !d.Passed:
		a.Message = "TLC didn't finish checking the model, so there's no state space to compare against"
	case e.States != d.DistinctStates || e.Depth != d.Depth:
		a.Message = fmt.Sprintf("the implementation reaches %d states in %d levels; the model reaches %d in %d",
			e.States, e.Depth, d.DistinctStates, d.Depth)
	default:
		a.Passed = true
	}
	return a
}

// Fingerprint hashes what a report certifies: the statements, bounds,
// results, file selection and verifier pins. Component reference sets are
// canonicalized on a detached copy; invocation arguments, observations and
// diagnostics stay ordered.
// It leaves out Gobra progress, TLC resource history, timestamps, build output and test timings,
// the whole version of the host's Go toolchain, where traces were written, the coding
// agent that wrote the code and where a moved layout moved, which the gate names
// only where it can read the history, so a local run and a CI run of the same
// commit have the same fingerprint.
func Fingerprint(r Report) string {
	r.TLCAttempts = nil
	r.Reader = nil
	if r.Code != nil {
		code := *r.Code
		code.Members = nil
		r.Code = &code
	}
	r.Pins = append([]Pin(nil), r.Pins...)
	for i := range r.Pins {
		if l := r.Pins[i].Layout; l != nil {
			portable := *l
			portable.Moved = nil
			r.Pins[i].Layout = &portable
		}
	}
	if r.Application != nil {
		r.Application = portablePythonApplication(r.Application)
	}
	r.Fingerprint, r.GeneratedAt, r.Build.Output, r.Toolchain.Go, r.Agent = "", "", "", "", ""
	if r.Components != nil {
		r.Components = copyComponentEvidence(*r.Components)
		if r.Components.Inventory.Mode == "explicit" {
			r.Assurance = r.CodeAssurance()
		}
	}
	r.Bugs = append([]Bug(nil), r.Bugs...)
	if r.Witnesses != nil {
		r.Witnesses = append([]Witness{}, r.Witnesses...)
		for i := range r.Witnesses {
			r.Witnesses[i].Trace = nil
		}
	}
	for i := range r.Bugs {
		r.Bugs[i].Trace = ""
		r.Bugs[i].Counterexample = nil
		r.Bugs[i].Replay = portableBugReplay(r.Bugs[i].Replay)
	}
	r.Properties = append([]Property(nil), r.Properties...)
	for i := range r.Properties {
		r.Properties[i].Trace = ""
	}
	// Which backend proved an obligation first depends on timing, so a
	// laptop and CI can differ on it; what was proved can't (#360).
	r.TLAPS = append([]TLAPSProof(nil), r.TLAPS...)
	for i := range r.TLAPS {
		r.TLAPS[i].Provers = nil
	}
	b, _ := r.EvidenceJSON()
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// checkPins compares each ratified statement's pin and layout pin with the
// model's text. The model is read the way TLC reads it, with the modules
// beside it, and one the gate can't read that way matches no pin.
func checkPins(src string, includes map[string]string, statements []project.Statement) []Pin {
	pins := make([]Pin, 0, len(statements))
	model, readErr := tla.Read(src, includes)
	for _, s := range statements {
		pin := Pin{Name: s.Name, Kind: s.Kind, Says: s.Says, Want: s.SHA256}
		if readErr != nil {
			pin.Error = readErr.Error()
		} else if h, err := model.PinHash(s.Name, project.Model); err != nil {
			pin.Error = err.Error()
		} else if layout, err := model.LayoutHash(s.Name, project.Model); err != nil {
			pin.Error = err.Error()
		} else {
			pin.Got = h
			pin.Match = pin.Got == pin.Want
			pin.Layout = &LayoutPin{Want: s.LayoutPin(), Migrated: s.MigratedLayout != "", Got: layout}
			pin.Layout.Match = pin.Layout.Want != "" && pin.Layout.Got == pin.Layout.Want
		}
		pins = append(pins, pin)
	}
	return pins
}

// nameMoves says where the layout of each statement whose tokens match and
// whose layout moved first moved, when the gate can read the model as it
// was ratified: at the commits that recorded the lock's proposal, in the
// history of the repository dir is in or that of ratified, a directory the
// caller names that holds the project as it was ratified, or in ratified's
// model itself. A model names a statement's move only when it lays the
// statement out exactly as the lock pins it, so a copy that isn't the
// ratified one names nothing. The verdict never depends on it: the lock's
// layout pin decides that.
func nameMoves(ctx context.Context, pins []Pin, src string, includes map[string]string, dir, ratified string, lock project.Lock) {
	moved := false
	for _, pin := range pins {
		moved = moved || pin.LayoutMoved()
	}
	if !moved {
		return
	}
	now, err := tla.Read(src, includes)
	if err != nil {
		return
	}
	var candidates []*tla.Model
	for _, d := range []string{dir, ratified} {
		if d == "" {
			continue
		}
		commits, _ := project.RatificationCommits(ctx, d, lock)
		for _, c := range commits {
			if m, err := project.ModelAt(ctx, d, c); err == nil {
				candidates = append(candidates, m)
			}
		}
	}
	if ratified != "" {
		if p, err := project.Load(ratified); err == nil {
			if raw, err := os.ReadFile(p.ModulePath()); err == nil {
				if m, err := p.ReadModel(string(raw)); err == nil {
					candidates = append(candidates, m)
				}
			}
		}
	}
	for i := range pins {
		pin := &pins[i]
		if !pin.LayoutMoved() {
			continue
		}
		for _, m := range candidates {
			if h, err := m.LayoutHash(pin.Name, project.Model); err != nil || h != pin.Layout.Want {
				continue
			}
			if mv, err := now.FirstMove(m, pin.Name, project.Model); err == nil && mv != nil {
				pin.Layout.Moved = mv
				break
			}
		}
	}
}

// modelSteps reads the named steps of the model's Next.
func modelSteps(src string, includes map[string]string) ([]tla.Step, error) {
	m, err := tla.Read(src, includes)
	if err != nil {
		return nil, err
	}
	return m.Steps()
}

// modelVariables names the model's variables, or none for a model the gate
// can't read, which its pins report.
func modelVariables(src string, includes map[string]string) []string {
	m, err := tla.Read(src, includes)
	if err != nil {
		return nil
	}
	return m.Variables()
}

// stage copies the project's TLA+ modules into a fresh directory, with the
// main module replaced by src and, when wrapper isn't empty, a wrapper
// module added. Once captured, the model snapshot supplies every check,
// including property bugs and TLAPS proofs staged by helpers.
func stage(work, name string, p *project.Project, src, wrapper string) (string, error) {
	d := filepath.Join(work, name)
	if err := os.MkdirAll(d, 0o755); err != nil {
		return "", err
	}
	specDir := filepath.Dir(p.ModulePath())
	entries, err := os.ReadDir(specDir)
	if err != nil {
		return "", err
	}
	if name != "model-snapshot" {
		// Preserve ordinary staging directory errors, while every source
		// byte still comes from the captured generation.
		snapshot := filepath.Join(work, "model-snapshot")
		captured, err := os.ReadDir(snapshot)
		if err == nil {
			specDir, entries = snapshot, captured
		} else if !os.IsNotExist(err) {
			return "", err
		}
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tla") {
			b, err := os.ReadFile(filepath.Join(specDir, e.Name()))
			if err != nil {
				return "", err
			}
			if err := os.WriteFile(filepath.Join(d, e.Name()), b, 0o644); err != nil {
				return "", err
			}
		}
	}
	if err := os.WriteFile(filepath.Join(d, p.ModuleName()+".tla"), []byte(src), 0o644); err != nil {
		return "", err
	}
	if wrapper != "" {
		wrapperName, _ := tla.ModuleName(wrapper)
		return d, os.WriteFile(filepath.Join(d, wrapperName+".tla"), []byte(wrapper), 0o644)
	}
	return d, nil
}

func writeTrace(path string, res tlc.Result, module, check string) error {
	f, err := res.TraceFile(module, check)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

func describe(res tlc.Result) string {
	switch res.Outcome {
	case tlc.Violated:
		return "TLC found " + res.Invariant + " violated"
	case tlc.Deadlock:
		return "TLC found a deadlock"
	case tlc.PropertyViolated:
		if res.Property != "" {
			return "TLC found " + res.Property + " violated"
		}
		return "TLC found a behavior that breaks the property"
	case tlc.Passed:
		return "TLC found no violation"
	default:
		return "TLC failed: " + res.Message
	}
}

var wordStart = regexp.MustCompile(`([a-z0-9])([A-Z])`)

// kebab turns EarlyCommit into early-commit.
func kebab(name string) string {
	return strings.ToLower(wordStart.ReplaceAllString(name, "$1-$2"))
}
