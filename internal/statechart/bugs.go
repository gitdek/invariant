package statechart

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/tlc"
)

// BugCheck is checker-owned evidence, never a field of the supplied view.
// Invariants and Planted come from evaluating the captured model at the exact
// trace states, including states outside its correct reachable graph.
type BugCheck struct {
	Name        string            `json:"name"`
	Label       string            `json:"label"`
	Caught      bool              `json:"caught"`
	Outcome     string            `json:"outcome"`
	Violated    string            `json:"violated,omitempty"`
	Message     string            `json:"message,omitempty"`
	Trace       *tlc.TraceFile    `json:"trace,omitempty"`
	Source      Source            `json:"source"`
	Snapshot    BugSnapshot       `json:"snapshot"`
	Invariants  []map[string]bool `json:"invariants,omitempty"`
	Planted     []int             `json:"planted,omitempty"`
	LoopPlanted bool              `json:"loop_planted,omitempty"`
	Code        string            `json:"code,omitempty"`
}

type BugSnapshot struct {
	Model    string            `json:"model_sha256"`
	View     string            `json:"view_sha256"`
	Includes map[string]string `json:"includes"`
}

type BugPath struct {
	BugCheck
	Says           string              `json:"says"`
	Expect         string              `json:"expect"`
	RuleSays       string              `json:"rule_says"`
	Status         string              `json:"status"`
	Kind           string              `json:"kind,omitempty"`
	Shortest       bool                `json:"shortest,omitempty"`
	States         []BugState          `json:"states,omitempty"`
	Rules          []project.Statement `json:"violated_rule_words,omitempty"`
	CheckMessage   string              `json:"check_message,omitempty"`
	EvaluationCode string              `json:"evaluation_code,omitempty"`
}

type BugState struct {
	Index         int      `json:"index"`
	ID            string   `json:"id"`
	Label         string   `json:"label"`
	Action        string   `json:"action"`
	ActionSays    string   `json:"action_says"`
	Planted       bool     `json:"planted"`
	ViolatedRules []string `json:"violated_rules"`
}

func (p *BugPath) UnmarshalJSON(data []byte) error {
	type path BugPath
	var out path
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := d.Decode(&out); err != nil {
		return err
	}
	*p = BugPath(out)
	return nil
}

func bugHash(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }

func bugStatements(lock project.Lock) (map[string]project.Statement, []string) {
	statements := map[string]project.Statement{}
	var invariants []string
	for _, s := range lock.Statements {
		statements[s.Name] = s
		if s.Kind == project.Invariant {
			invariants = append(invariants, s.Name)
		}
	}
	slices.Sort(invariants)
	return statements, invariants
}

func bugSourceError(b BugCheck, lock project.Lock, source Source) error {
	bad := func(s string) error { return fmt.Errorf("known bug %s: %s", b.Name, s) }
	statements, invariants := bugStatements(lock)
	st := statements[b.Name]
	if st.Kind != project.Bug || b.Label == "" {
		return bad("missing locked bug or check identity")
	}
	if b.Source.Module != source.Module || b.Source.TLC != source.TLC || b.Source.Tool != source.Tool ||
		b.Source.Config.Specification != "Invariant_BuggySpec" || !maps.Equal(b.Source.Config.Constants, lock.Bounds) {
		return bad("check source, bounds or tool identity differs")
	}
	if !hash.MatchString(b.Snapshot.Model) || !hash.MatchString(b.Snapshot.View) {
		return bad("missing captured source hashes")
	}
	for _, h := range b.Snapshot.Includes {
		if !hash.MatchString(h) {
			return bad("invalid include hash")
		}
	}
	cfg := b.Source.Config
	if statements[st.Expect].Kind == project.Property {
		if len(cfg.Invariants) != 0 || !slices.Equal(cfg.Properties, []string{st.Expect}) {
			return bad("property check configuration differs")
		}
	} else {
		names := slices.Clone(cfg.Invariants)
		slices.Sort(names)
		if statements[st.Expect].Kind != project.Invariant || len(cfg.Properties) != 0 || !slices.Equal(names, invariants) {
			return bad("invariant check configuration differs")
		}
	}
	return nil
}

func bugTraceError(b BugCheck, lock project.Lock, source Source) error {
	if err := bugSourceError(b, lock, source); err != nil {
		return err
	}
	bad := func(s string) error { return fmt.Errorf("known bug %s: %s", b.Name, s) }
	statements, _ := bugStatements(lock)
	st := statements[b.Name]
	tr := b.Trace
	if tr == nil || len(tr.States) == 0 {
		return bad("the check retained no counterexample")
	}
	if tr.Module != source.Module || tr.Check != "known bug "+b.Label || tr.TLC != source.TLC ||
		(tr.Violated != b.Violated && !(b.Outcome == string(tlc.PropertyViolated) && tr.Violated == "")) {
		return bad("counterexample module, check, rule or TLC identity differs")
	}
	var variables []string
	for i, s := range tr.States {
		if s.Index != i+1 || s.Action == "" || len(s.TLA) == 0 {
			return bad("broken trace numbering or incomplete state")
		}
		names := slices.Sorted(maps.Keys(s.TLA))
		if i == 0 {
			variables = names
		} else if !slices.Equal(variables, names) {
			return bad("trace variable sets differ")
		}
		for name, value := range s.TLA {
			if !identifier.MatchString(name) || strings.TrimSpace(value) == "" {
				return bad("invalid trace variable")
			}
		}
	}
	if b.Outcome == string(tlc.Violated) {
		if statements[b.Violated].Kind != project.Invariant || tr.Loop != 0 || tr.Stutters {
			return bad("invalid finite invariant counterexample")
		}
	} else if b.Outcome == string(tlc.PropertyViolated) {
		if statements[st.Expect].Kind != project.Property || tr.Loop < 0 || tr.Loop > len(tr.States) || (tr.Loop > 0) == tr.Stutters {
			return bad("invalid temporal ending")
		}
	} else {
		return bad("check did not produce a safety or temporal counterexample")
	}
	return nil
}

func bugEvaluationError(b BugCheck, lock project.Lock) error {
	_, invariants := bugStatements(lock)
	if len(b.Invariants) != len(b.Trace.States) {
		return fmt.Errorf("invariant evaluation does not cover every trace state")
	}
	for _, row := range b.Invariants {
		if len(row) != len(invariants) {
			return fmt.Errorf("incomplete or foreign invariant evidence")
		}
		for _, name := range invariants {
			if _, ok := row[name]; !ok {
				return fmt.Errorf("missing invariant %s", name)
			}
		}
	}
	previous := 1
	for _, i := range b.Planted {
		if i <= previous || i > len(b.Trace.States) {
			return fmt.Errorf("invalid planted-action arrival index")
		}
		previous = i
	}
	if b.LoopPlanted && b.Trace.Loop == 0 && !b.Trace.Stutters {
		return fmt.Errorf("planted closing action without a temporal ending")
	}
	if len(b.Planted) == 0 && !b.LoopPlanted {
		return fmt.Errorf("no evaluated planted action in the counterexample")
	}
	if b.Outcome == string(tlc.Violated) && b.Invariants[len(b.Invariants)-1][b.Violated] {
		return fmt.Errorf("violated invariant holds at the final trace state")
	}
	return nil
}

func bugPathDiagnostic(p *BugPath, code, message string) {
	p.Status, p.Code, p.Message = "diagnostic", code, message
	p.Kind, p.Shortest, p.States = "", false, nil
}

func computeBugPaths(ctx context.Context, checks []BugCheck, lock project.Lock, source Source, data []byte) ([]BugPath, error) {
	if len(checks) == 0 {
		return nil, nil
	}
	v, err := parseView(ctx, data)
	if err != nil {
		return nil, err
	}
	// Detach nested JSON trace values without rounding integers.
	b, err := json.Marshal(checks)
	if err != nil {
		return nil, err
	}
	var detached []BugCheck
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(&detached); err != nil {
		return nil, err
	}
	statements, invariants := bugStatements(lock)
	var paths []BugPath
	states, cells, inputBytes := 0, 0, len(data)
	for _, check := range detached {
		if err := context.Cause(ctx); err != nil {
			return nil, err
		}
		st := statements[check.Name]
		rule := statements[check.Violated]
		if rule.Name == "" {
			rule = statements[st.Expect]
		}
		p := BugPath{BugCheck: check, Says: st.Says, Expect: st.Expect, RuleSays: rule.Says, CheckMessage: check.Message, EvaluationCode: check.Code}
		paths = append(paths, p)
		out := &paths[len(paths)-1]
		if !check.Caught {
			code := "uncaught"
			if check.Outcome == "error" || check.Outcome == "" {
				code = "check_failed"
			}
			message := check.Message
			if message == "" {
				message = "The check did not catch the expected rule: " + check.Outcome
			}
			bugPathDiagnostic(out, code, message)
			continue
		}
		if check.Code != "" {
			bugPathDiagnostic(out, check.Code, check.Message)
			continue
		}
		if check.Trace == nil || len(check.Trace.States) == 0 {
			bugPathDiagnostic(out, "missing_trace", "The caught check retained no TLC counterexample.")
			continue
		}
		if err := bugTraceError(check, lock, source); err != nil {
			bugPathDiagnostic(out, "invalid_evidence", err.Error())
			continue
		}
		if check.Snapshot.View != bugHash(data) {
			bugPathDiagnostic(out, "invalid_evidence", "Counterexample view differs from the captured view.")
			continue
		}
		if check.Violated != st.Expect {
			bugPathDiagnostic(out, "invalid_evidence", "Caught check differs from its expected rule.")
			continue
		}
		if err := bugEvaluationError(check, lock); err != nil {
			bugPathDiagnostic(out, "evaluation", err.Error())
			continue
		}
		encoded, _ := json.Marshal(check)
		states += len(check.Trace.States)
		cells += len(check.Trace.States) * len(invariants)
		inputBytes += len(encoded)
		if len(check.Trace.States) > MaxStates || states > MaxConcreteStates || cells > MaxInvariantCells || inputBytes > MaxInputBytes {
			bugPathDiagnostic(out, "too_large", fmt.Sprintf("Complete counterexample needs %d drawn states (limit %d); independent path work totals %d states, %d invariant cells and %d input bytes (limits %d, %d, %d).", len(check.Trace.States), MaxStates, states, cells, inputBytes, MaxConcreteStates, MaxInvariantCells, MaxInputBytes))
			continue
		}
		out.Status, out.Kind = "path", "safety"
		out.Shortest = check.Outcome == string(tlc.Violated)
		if !out.Shortest {
			out.Kind = "temporal"
		}
		for i, s := range check.Trace.States {
			r, err := match(ctx, v.state, environment{vars: s.TLA})
			if err != nil {
				bugPathDiagnostic(out, "evaluation", err.Error())
				break
			}
			label := fmt.Sprintf("TLC state %d", s.Index)
			if r != nil {
				label = r.label
			}
			falseRules := []string{}
			for _, name := range invariants {
				if !check.Invariants[i][name] {
					falseRules = append(falseRules, name)
				}
			}
			key, _ := json.Marshal([]any{label, falseRules})
			x := BugState{Index: s.Index, ID: "state-" + base64.RawURLEncoding.EncodeToString(key), Label: label,
				Action: s.Action, ActionSays: s.Action, Planted: slices.Contains(check.Planted, s.Index), ViolatedRules: falseRules}
			if i > 0 {
				r, err := match(ctx, v.step, environment{from: check.Trace.States[i-1].TLA, to: s.TLA, action: s.Action})
				if err != nil {
					bugPathDiagnostic(out, "evaluation", err.Error())
					break
				}
				if r != nil {
					x.ActionSays = r.label
				}
			}
			if x.Planted {
				x.ActionSays = st.Says
			}
			out.States = append(out.States, x)
		}
		if out.Status == "path" {
			names := map[string]bool{check.Violated: true}
			for _, s := range out.States {
				for _, name := range s.ViolatedRules {
					names[name] = true
				}
			}
			for _, name := range slices.Sorted(maps.Keys(names)) {
				out.Rules = append(out.Rules, statements[name])
			}
		}
		if out.Status == "path" {
			panel := []BugPath{*out}
			jsonBytes, _ := json.MarshalIndent(panel, "", "  ")
			svg, err := BugPathsSVG(panel)
			if err != nil {
				bugPathDiagnostic(out, "render", err.Error())
				continue
			}
			for _, size := range []struct {
				name  string
				bytes int
			}{
				{"indented_json", len(jsonBytes) + 1}, {"markdown", len(BugPathsMarkdown(panel))}, {"svg", len(svg)},
			} {
				if size.bytes > MaxEvidenceBytes {
					bugPathDiagnostic(out, "output_limit", fmt.Sprintf("Complete counterexample %s requires %d bytes, exceeding the output limit %d.", size.name, size.bytes, MaxEvidenceBytes))
					break
				}
			}
		}
	}
	return paths, nil
}

// ValidateBugPaths binds saved evaluations and their derived display back to
// the captured sources. Historical records with no paths remain unchanged.
func ValidateBugPaths(ctx context.Context, paths []BugPath, lock project.Lock, source Source, snapshot BugSnapshot, view []byte) error {
	if len(paths) == 0 {
		return nil
	}
	checks := make([]BugCheck, len(paths))
	seen := map[string]bool{}
	count := 0
	for _, s := range lock.Statements {
		if s.Kind == project.Bug {
			count++
		}
	}
	if count != len(paths) {
		return fmt.Errorf("saved reader does not retain every known-bug check")
	}
	for i, p := range paths {
		if seen[p.Name] || p.Snapshot.Model != snapshot.Model || p.Snapshot.View != snapshot.View || !maps.Equal(p.Snapshot.Includes, snapshot.Includes) {
			return fmt.Errorf("known-bug evidence has duplicate checks or different captured sources")
		}
		seen[p.Name] = true
		if err := bugSourceError(p.BugCheck, lock, source); err != nil {
			return err
		}
		checks[i] = p.BugCheck
		// Keep the original check/evaluation message separate from a derived
		// mapping or capacity diagnostic, which is recomputed on recovery.
		checks[i].Code, checks[i].Message = p.EvaluationCode, p.CheckMessage
	}
	got, err := computeBugPaths(ctx, checks, lock, source, view)
	if err != nil {
		return err
	}
	a, _ := json.Marshal(paths)
	b, _ := json.Marshal(got)
	if !bytes.Equal(a, b) {
		return fmt.Errorf("known-bug paths differ from the captured trace evaluations and view")
	}
	return nil
}

func (c *Result) BugPaths() []BugPath {
	if c == nil {
		return nil
	}
	return c.Report.BugPaths
}

func BugSourceSnapshot(model, view string, includes map[string]string) BugSnapshot {
	s := BugSnapshot{Model: bugHash([]byte(model)), View: bugHash([]byte(view)), Includes: map[string]string{}}
	for name, text := range includes {
		s.Includes[name] = bugHash([]byte(text))
	}
	return s
}
