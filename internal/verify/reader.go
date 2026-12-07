package verify

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/tlc"
)

// Reader explains the checked bounded model. Its identity and diagnostics
// never participate in the gate's verdict or verification fingerprint.
type Reader struct {
	Preview              statechart.Preview            `json:"preview,omitzero"`
	Version              int                           `json:"version"`
	Fingerprint          string                        `json:"fingerprint"`
	Inputs               ReaderInputs                  `json:"inputs"`
	Chart                *statechart.Result            `json:"chart,omitempty"`
	Display              *statechart.Display           `json:"display,omitempty"`
	Limitation           *statechart.Limitation        `json:"limitation,omitempty"`
	Unavailable          *ReaderDiagnostic             `json:"unavailable,omitempty"`
	Comparison           *statechart.Comparison        `json:"comparison,omitempty"`
	ComparisonDiagnostic *ReaderDiagnostic             `json:"comparison_diagnostic,omitempty"`
	ComparisonRef        *statechart.EvidenceReference `json:"comparison_ref,omitempty"`
	FinalSHA256          string                        `json:"final_sha256,omitempty"`
}

type ReaderInputs struct {
	Module   string            `json:"module"`
	Model    string            `json:"model_sha256"`
	View     string            `json:"view_sha256"`
	Includes map[string]string `json:"includes"`
}

type ReaderDiagnostic struct {
	Code    string             `json:"code"`
	Message string             `json:"message"`
	Source  *statechart.Source `json:"source,omitempty"`
}

// ValidateDisplay binds the additive reader evidence to original gate results.
func (r *Report) ValidateDisplay(lock project.Lock, view []byte) error {
	if r.Reader == nil || r.Reader.Display == nil {
		return nil
	}
	rr, d := r.Reader, r.Reader.Display
	if rr.Chart != nil {
		return fmt.Errorf("display attached beside an available full chart")
	}
	snapshot := statechart.BugSnapshot{Model: rr.Inputs.Model, View: rr.Inputs.View, Includes: rr.Inputs.Includes}
	if err := d.Validate(rr.Inputs.Module, lock, snapshot, view); err != nil {
		return err
	}
	complete := r.Design.Passed && r.Design.DistinctStates > 0 && r.Design.StatesGenerated >= r.Design.DistinctStates
	if complete != (d.Original.Coverage == "complete") || complete && (d.Original.Counts["tlc_states"] != r.Design.DistinctStates || d.Original.Counts["tlc_generated_states"] != r.Design.StatesGenerated) {
		return fmt.Errorf("display original counts or coverage differ from the design check")
	}
	if rr.Limitation != nil {
		if err := rr.Limitation.ValidateSource(rr.Inputs.Module, lock, r.Design.DistinctStates); err != nil {
			return err
		}
		a, _ := json.Marshal(d.BugPaths)
		b, _ := json.Marshal(rr.Limitation.BugPaths)
		if string(a) != string(b) {
			return fmt.Errorf("display and original known-bug paths differ")
		}
	}
	return r.ValidateWitnessChecks()
}

func (r *Report) ValidateWitnessChecks() error {
	if r.Reader == nil || r.Reader.Display == nil {
		return nil
	}
	rr, d := r.Reader, r.Reader.Display
	seen := map[string]bool{}
	for _, path := range d.Paths {
		if !maps.Equal(path.Source.Config.Constants, r.Bounds) || path.Snapshot.Model != rr.Inputs.Model || path.Snapshot.View != rr.Inputs.View || !maps.Equal(path.Snapshot.Includes, rr.Inputs.Includes) {
			return fmt.Errorf("display witness source differs from the receipt")
		}
		found := false
		for _, w := range r.Witnesses {
			if w.Name != path.Name || !w.Reached || w.Says != path.Says {
				continue
			}
			a, _ := json.Marshal(w.Trace)
			b, _ := json.Marshal(path.Trace)
			found = string(a) == string(b)
		}
		if !found || seen[path.Name] {
			return fmt.Errorf("display witness differs from its original check")
		}
		seen[path.Name] = true
	}
	return r.ValidateBugChecks()
}

type readerSnapshot struct {
	reader Reader
	view   []byte
	lock   project.Lock
	dir    string
}

type readerCompletionKey struct{}

// The application gate calls the model gate before checking code. Keep its
// snapshot alive and defer explanatory work until the entire gate finishes.
type readerCompletion struct {
	compute         func()
	cleanup         func()
	view            []byte
	viewErr         error
	comparison      []byte
	comparisonErr   error
	comparisonFiles map[string][]byte
}

func completeReader(ctx context.Context, p *project.Project, gate func(context.Context) (*Report, error)) (*Report, error) {
	c := &readerCompletion{}
	// Validate the original file before application staging can turn a link
	// into a regular copy. Reader input errors remain explanatory only.
	c.view, c.viewErr = readReaderView(p.Dir)
	c.comparison, c.comparisonErr = readReaderFile(p.Dir, ".invariant/comparison.json")
	c.comparisonFiles = captureComparisonFiles(p.Dir)
	defer func() {
		if c.cleanup != nil {
			c.cleanup()
		}
	}()
	r, err := gate(context.WithValue(ctx, readerCompletionKey{}, c))
	if err == nil && r != nil && c.compute != nil {
		c.compute()
	}
	return r, err
}

func readerHash(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }

// Read the optional view before any checks start. The model and includes are
// already captured in dir, which supplies every subsequent TLC check.
func snapshotReader(p *project.Project, dir string, model []byte, completion *readerCompletion) readerSnapshot {
	s := readerSnapshot{dir: dir, lock: p.Lock, reader: Reader{Version: 1,
		Inputs: ReaderInputs{Module: p.ModuleName(), Model: readerHash(model), Includes: map[string]string{}}}}
	var comparison []byte
	var comparisonErr error
	var comparisonFiles map[string][]byte
	if completion != nil {
		comparison, comparisonErr = completion.comparison, completion.comparisonErr
		comparisonFiles = completion.comparisonFiles
	} else {
		comparison, comparisonErr = readReaderFile(p.Dir, ".invariant/comparison.json")
		comparisonFiles = captureComparisonFiles(p.Dir)
	}
	s.reader.Comparison, s.reader.ComparisonDiagnostic = CapturedComparison(comparison, comparisonErr, p.Lock, func(name string) ([]byte, error) {
		b, ok := comparisonFiles[name]
		if !ok {
			return nil, fmt.Errorf("missing or unsafe %s companion", name)
		}
		return b, nil
	})
	entries, err := os.ReadDir(dir)
	if err != nil {
		s.reader.Unavailable = &ReaderDiagnostic{Code: "reader_inputs", Message: err.Error()}
		return s
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".tla") || entry.Name() == p.ModuleName()+".tla" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			s.reader.Unavailable = &ReaderDiagnostic{Code: "reader_inputs", Message: err.Error()}
			return s
		}
		s.reader.Inputs.Includes[entry.Name()] = readerHash(data)
	}
	if completion != nil {
		s.view, err = completion.view, completion.viewErr
	} else {
		s.view, err = readReaderView(p.Dir)
	}
	if err != nil {
		code, message := "reader_inputs", err.Error()
		if os.IsNotExist(err) {
			code, message = "missing_view", "No reader chart is available. Supply .invariant/view.json and verify again."
		}
		s.reader.Unavailable = &ReaderDiagnostic{Code: code, Message: message}
		return s
	}
	s.reader.Inputs.View = readerHash(s.view)
	return s
}

// Keep this fixed input inside the project, without following symbolic links
// or accepting hard links. The opened file must be the regular file inspected.
func readReaderView(dir string) ([]byte, error) {
	return readReaderFile(dir, ".invariant/view.json")
}

func readReaderFile(dir, name string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var last os.FileInfo
	for _, part := range []string{".invariant", name} {
		info, err := root.Lstat(part)
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("reader view: %s is a symbolic link", part)
		}
		last = info
	}
	if !last.Mode().IsRegular() {
		return nil, fmt.Errorf("reader view: %s is not a regular file", name)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || !os.SameFile(last, info) {
		return nil, fmt.Errorf("reader view: %s changed while opening it", name)
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Nlink > 1 {
		return nil, fmt.Errorf("reader view: %s is a hard link", name)
	}
	return io.ReadAll(f)
}

type readerGraph struct {
	statechart.GraphDumper
	module string
	graph  *tlc.GraphResult
}

func (r *readerGraph) DumpGraph(ctx context.Context, dir, module string, cfg tlc.Config) (*tlc.GraphResult, error) {
	g, err := r.GraphDumper.DumpGraph(ctx, dir, module, cfg)
	if module == r.module && err == nil {
		r.graph = g
	}
	return g, err
}

func (s readerSnapshot) compute(ctx context.Context, runner tlc.Runner, design Design, bugs []Bug, witnesses []Witness, version string) *Reader {
	r := s.reader
	graph := &readerGraph{GraphDumper: runner, module: r.Inputs.Module}
	var readFailure error
	if r.Unavailable == nil && !design.Passed {
		r.Unavailable = &ReaderDiagnostic{Code: "model_check", Message: "No reader chart is available: the design check did not complete successfully."}
	}
	if r.Unavailable == nil {
		var err error
		checks := readerBugChecks(bugs, s.lock, r.Inputs, tlc.GraphTool{}, "")
		r.Chart, r.Limitation, err = statechart.Read(ctx, graph, s.dir, r.Inputs.Module, s.lock, s.view, design.DistinctStates, checks...)
		readFailure = err
		if err != nil {
			code := "reader_computation"
			var refusal *statechart.Refusal
			if errors.As(err, &refusal) {
				code = refusal.Code
			}
			var render *statechart.RenderError
			if errors.As(err, &render) {
				code = "reader_render"
			}
			r.Unavailable = &ReaderDiagnostic{Code: code, Message: err.Error()}
			var readErr *statechart.ReadError
			if errors.As(err, &readErr) {
				r.Unavailable.Source = &readErr.Source
			}
		}
	}
	if r.Chart == nil && len(s.view) > 0 && !statechart.ViewRefusal(readFailure) && context.Cause(ctx) == nil {
		complete := design.Passed && design.DistinctStates > 0 && design.StatesGenerated >= design.DistinctStates
		d := &statechart.Display{Original: statechart.DisplayScope{Bounds: maps.Clone(s.lock.Bounds), Coverage: "unknown"},
			Snapshot: statechart.BugSnapshot{Model: r.Inputs.Model, View: r.Inputs.View, Includes: maps.Clone(r.Inputs.Includes)}}
		d.Source = statechart.Source{Module: r.Inputs.Module, Config: tlc.Config{Specification: design.Spec, Invariants: design.Invariants, Constants: maps.Clone(s.lock.Bounds)}, Tool: tlc.GraphTool{Image: runner.Image}, TLC: version}
		if jar, err := os.ReadFile(runner.Jar); err == nil {
			d.Source.Tool.JarSHA256 = fmt.Sprintf("%x", sha256.Sum256(jar))
		}
		if complete {
			d.Original.Coverage = "complete"
			d.Original.Counts = map[string]int64{"tlc_states": design.DistinctStates, "tlc_generated_states": design.StatesGenerated}
		}
		if g := graph.graph; g != nil {
			d.Source = statechart.Source{Module: g.Module, Config: g.Config, Tool: g.Tool, TLC: g.Run.Version}
			if complete {
				d.Original.Counts["tlc_steps"] = int64(g.StepCount)
			}
		}
		if r.Limitation != nil {
			d.Source = r.Limitation.Source
			d.Reason, d.BugPaths = r.Limitation.Description(), r.Limitation.BugPaths
		} else if r.Unavailable != nil {
			d.Reason = r.Unavailable.Message
		}
		pathStates, pathBytes := 0, len(s.view)
		for _, w := range witnesses {
			if !w.Reached || w.Trace == nil {
				continue
			}
			encoded, _ := json.Marshal(w.Trace)
			pathStates += len(w.Trace.States)
			pathBytes += len(encoded)
			if pathStates > statechart.MaxConcreteStates || pathBytes > statechart.MaxInputBytes {
				d.Reason += " Independent witness paths exceed the reader work or input budget; further paths are not drawn."
				break
			}
			if d.Source.TLC == "" {
				d.Source.TLC = w.Trace.TLC
			}
			cfg := tlc.Config{Specification: design.Spec, Constants: maps.Clone(s.lock.Bounds), Invariants: []string{"Invariant_Never_" + w.Name}}
			p := statechart.ReachabilityPath{Name: w.Name, Says: w.Says, Trace: w.Trace, Source: statechart.Source{Module: r.Inputs.Module, Config: cfg, Tool: d.Source.Tool, TLC: w.Trace.TLC}, Snapshot: d.Snapshot}
			if err := p.Map(ctx, s.view); err == nil {
				d.Paths = append(d.Paths, p)
			} else if statechart.ViewRefusal(err) {
				readFailure = err
				break
			} else {
				d.Reason += " " + err.Error()
			}
		}
		if r.Limitation == nil && len(bugs) > 0 && !statechart.ViewRefusal(readFailure) {
			for _, b := range bugs {
				if d.Source.TLC == "" && b.Counterexample != nil {
					d.Source.TLC = b.Counterexample.TLC
				}
			}
			checks := readerBugChecks(bugs, s.lock, r.Inputs, d.Source.Tool, d.Source.TLC)
			d.BugPaths, readFailure = statechart.ReadBugPaths(ctx, runner, s.dir, d.Source, s.lock, s.view, checks)
		}
		if !statechart.ViewRefusal(readFailure) {
			r.Display, readFailure = statechart.ReadDisplay(ctx, runner, s.dir, r.Inputs.Module, s.lock, s.view, d, complete)
		}
		if readFailure != nil && r.Display == nil {
			code := "reader_computation"
			var refusal *statechart.Refusal
			if errors.As(readFailure, &refusal) {
				code = refusal.Code
			}
			r.Unavailable = &ReaderDiagnostic{Code: code, Message: readFailure.Error()}
			r.Limitation = nil
		}
	}
	if cause := context.Cause(ctx); cause != nil {
		r.Chart, r.Limitation, r.Display = nil, nil, nil
		r.Unavailable = &ReaderDiagnostic{Code: "cancelled", Message: cause.Error()}
	}
	// Input hashes bind exact bytes; the rest binds bounds, says words, pins,
	// tool/configuration provenance and the complete computed contents.
	data, _ := json.Marshal(struct {
		Reader Reader       `json:"reader"`
		Lock   project.Lock `json:"lock"`
	}{r, s.lock})
	r.Fingerprint = readerHash(data)
	// Bind the computed chart and its tools even when rendering must replace
	// it with a diagnostic. A render failure must not erase their identity.
	if r.Chart != nil {
		if _, err := r.Chart.SVG(); err != nil {
			r.Unavailable = &ReaderDiagnostic{Code: "reader_render", Message: err.Error(), Source: &r.Chart.Report.Source}
			r.Chart = nil
		}
	}
	return &r
}
