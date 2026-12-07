package statechart

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/tla"
	"github.com/gitdek/invariant/internal/tlc"
)

// GraphDumper is the existing graph runner boundary. The runner retains its
// admission budget, resource limits, isolation and joined cancellation cleanup.
type GraphDumper interface {
	DumpGraph(context.Context, string, string, tlc.Config) (*tlc.GraphResult, error)
}

// EvaluateRules asks TLC for every locked invariant's value at every supplied
// state. The caller supplies the same immutable module snapshot used to dump
// graph. Replay output supplies only the matrix; it never replaces that graph.
func EvaluateRules(ctx context.Context, runner GraphDumper, dir string, graph tlc.GraphResult, lock project.Lock) (matrix map[string]map[string]bool, err error) {
	return evaluateRules(ctx, runner, dir, graph, lock, "", nil, nil)
}

func plantedField(invariants []string) string {
	name := "InvariantReaderPlantedAction"
	for slices.Contains(invariants, name) {
		name += "X"
	}
	return name
}

func evaluateRules(ctx context.Context, runner GraphDumper, dir string, graph tlc.GraphResult, lock project.Lock, bug string, next map[string]string, replayBytes *int) (matrix map[string]map[string]bool, err error) {
	defer func() {
		if cause := context.Cause(ctx); cause != nil {
			matrix, err = nil, cause
		}
	}()
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	states, err := validateGraph(ctx, graph)
	if err != nil {
		return nil, err
	}
	invariants, err := validateLock(graph, lock)
	if err != nil {
		return nil, err
	}
	if err := workLimit(Input{Graph: graph, Lock: lock}, nil, invariants); err != nil {
		return nil, err
	}
	actionField := plantedField(invariants)
	if bug != "" {
		invariants = append(invariants, actionField)
	}
	src, err := os.ReadFile(filepath.Join(dir, graph.Module+".tla"))
	if err != nil {
		return nil, fmt.Errorf("statechart source: %w", err)
	}
	module, err := tla.ModuleName(string(src))
	if err != nil || module != graph.Module {
		return nil, refuse("invalid_evidence", "source module differs from graph")
	}
	includes, err := tla.Siblings(dir, graph.Module+".tla")
	if err != nil {
		return nil, fmt.Errorf("statechart source: %w", err)
	}
	model, err := tla.Read(string(src), includes)
	if err != nil {
		return nil, refuse("invalid_evidence", "source can't be read as TLC reads it: "+err.Error())
	}
	for _, statement := range lock.Statements {
		pin, err := model.PinHash(statement.Name, project.Model)
		if err != nil || pin != statement.SHA256 {
			return nil, refuse("invalid_evidence", "source does not match locked pin for "+statement.Name)
		}
	}
	variables := slices.Sorted(maps.Keys(graph.Graph.States[0].Values))
	declared := model.Variables()
	for _, name := range declared {
		if !slices.Contains(variables, name) {
			return nil, refuse("invalid_evidence", "source variable missing from graph: "+name)
		}
	}
	values := map[string]map[string]string{}
	for _, id := range slices.Sorted(maps.Keys(states)) {
		s := states[id]
		values[id] = map[string]string{}
		for _, name := range variables {
			value, err := canonicalValue(s.Values[name])
			if err != nil {
				return nil, &Refusal{Code: "invalid_evidence", Message: "invalid TLA+ value for " + name + ": " + err.Error(), States: []string{s.ID}}
			}
			values[id][name] = value
		}
	}
	matrix = map[string]map[string]bool{}
	if len(invariants) == 0 {
		for id := range states {
			matrix[id] = map[string]bool{}
		}
		return matrix, nil
	}
	if runner == nil {
		return nil, refuse("invalid_evidence", "invariant evaluation requires a TLC graph runner")
	}
	f, err := replayFile(dir)
	if err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(f.Name())
		return nil, err
	}
	defer func() {
		if cleanup := os.Remove(f.Name()); cleanup != nil {
			matrix, err = nil, errors.Join(err, cleanup)
		}
	}()
	replay := strings.TrimSuffix(filepath.Base(f.Name()), ".tla")
	fresh := func(suffix string) string {
		name := replay + suffix
		for strings.Contains(string(src), name) {
			name += "X"
		}
		return name
	}
	idVar, rulesVar := fresh("Identity"), fresh("Rules")
	init, stay, spec := fresh("Init"), fresh("Stay"), fresh("Spec")
	cfg := tlc.Config{Specification: spec, Constants: maps.Clone(graph.Config.Constants)}
	// TLC prints model values as bare names, which need declarations to be
	// expressions in a module. Private constants bind those exact values while
	// preserving every original constant and avoiding source-name collisions.
	modelValues := map[string]string{}
	for _, s := range states {
		for _, value := range s.Values {
			replaceModelValues(value, func(name string) string {
				modelValues[name] = ""
				return name
			})
		}
	}
	aliases := []string{}
	for i, name := range slices.Sorted(maps.Keys(modelValues)) {
		if cfg.Constants == nil {
			cfg.Constants = map[string]string{}
		}
		alias := fresh(fmt.Sprintf("Value%d", i))
		modelValues[name] = alias
		aliases = append(aliases, alias)
		if bug == "" {
			cfg.Constants[alias] = name
		} else {
			if cfg.Later == nil {
				cfg.Later = map[string]string{}
			}
			cfg.Later[alias] = name
		}
	}
	allVars := append(slices.Clone(variables), idVar, rulesVar)
	tuple := "<<" + strings.Join(allVars, ", ") + ">>"
	fields := make([]string, len(invariants))
	for i, name := range invariants {
		fields[i] = name + " |-> " + name
	}
	generate := func(ids []string) string {
		var b strings.Builder
		// TLC supplies :> and @@ in the syntax TLC uses to print finite functions.
		fmt.Fprintf(&b, "---- MODULE %s ----\nEXTENDS %s, TLC\n", replay, graph.Module)
		if len(aliases) > 0 {
			fmt.Fprintf(&b, "CONSTANTS %s\n", strings.Join(aliases, ", "))
		}
		fmt.Fprintf(&b, "VARIABLES %s, %s\n%s ==\n", idVar, rulesVar, init)
		for _, id := range ids {
			b.WriteString("    \\/ /\\ " + idVar + " = " + strconv.Quote(id) + "\n")
			for _, name := range variables {
				value := oneLine(replaceModelValues(states[id].Values[name], func(name string) string { return modelValues[name] }))
				fmt.Fprintf(&b, "       /\\ %s = (%s)\n", name, value)
			}
			row := slices.Clone(fields)
			if bug != "" {
				expression := "FALSE"
				if target, ok := next[id]; ok {
					parts := []string{bug}
					for _, name := range variables {
						value := oneLine(replaceModelValues(states[target].Values[name], func(name string) string { return modelValues[name] }))
						parts = append(parts, name+"' = ("+value+")")
					}
					expression = "ENABLED (" + strings.Join(parts, " /\\ ") + ")"
				}
				row[len(row)-1] = actionField + " |-> (" + expression + ")"
			}
			fmt.Fprintf(&b, "       /\\ %s = [%s]\n", rulesVar, strings.Join(row, ", "))
		}
		fmt.Fprintf(&b, "%s == UNCHANGED %s\n%s == %s /\\ [][%s]_%s\n====\n", stay, tuple, spec, init, stay, tuple)
		return b.String()
	}
	// Keep TLC's parser and initial-state enumeration bounded. Count every
	// complete module and configuration before starting any replay batch.
	ids := slices.Sorted(maps.Keys(states))
	const batchSize = 1000
	configBytes := len("SPECIFICATION " + cfg.Specification + "\n")
	for name, value := range cfg.Constants {
		configBytes += len("CONSTANT " + name + " = " + value + "\n")
	}
	for name, value := range cfg.Later {
		configBytes += len("CONSTANT " + name + " = " + value + "\n")
	}
	total := 0
	for start := 0; start < len(ids); start += batchSize {
		if err := context.Cause(ctx); err != nil {
			return nil, err
		}
		total += len(generate(ids[start:min(start+batchSize, len(ids))])) + configBytes
	}
	if replayBytes != nil {
		*replayBytes += total
		total = *replayBytes
	}
	if total > MaxReplayBytes {
		return nil, sizeRefusal(graphSource(graph), len(states), nil, "evidence_volume", "replay_bytes", "replay_modules_and_configurations", "projection", "bytes", total, MaxReplayBytes)
	}
	for start := 0; start < len(ids); start += batchSize {
		batch := ids[start:min(start+batchSize, len(ids))]
		want := map[string]bool{}
		for _, id := range batch {
			want[id] = true
		}
		if err := os.WriteFile(f.Name(), []byte(generate(batch)), 0600); err != nil {
			return nil, err
		}
		if err := context.Cause(ctx); err != nil {
			return nil, err
		}
		got, err := runner.DumpGraph(ctx, dir, replay, cloneConfig(cfg))
		if err != nil {
			return nil, fmt.Errorf("statechart invariant replay: %w", err)
		}
		if err := context.Cause(ctx); err != nil {
			return nil, err
		}
		if got == nil {
			return nil, refuse("invalid_evidence", "TLC returned no invariant replay")
		}
		if _, err := validateGraph(ctx, *got); err != nil {
			return nil, err
		}
		if got.Module != replay || got.Config.Specification != spec || !maps.Equal(got.Config.Constants, cfg.Constants) || !maps.Equal(got.Config.Later, cfg.Later) ||
			len(got.Config.Invariants) != 0 || len(got.Config.Properties) != 0 || got.Tool != graph.Tool || got.Run.Version != graph.Run.Version {
			return nil, refuse("invalid_evidence", "invariant replay configuration or tool provenance differs")
		}
		if got.StateCount != len(batch) || len(got.Graph.Initial) != len(batch) || got.StepCount != len(batch) {
			return nil, refuse("invalid_evidence", "invariant replay must contain exactly one initial snapshot and unchanged step per concrete state")
		}
		loops := map[string]bool{}
		for _, step := range got.Graph.Steps {
			if step.From != step.To || loops[step.From] {
				return nil, refuse("invalid_evidence", "invariant replay has a changed or duplicate successor")
			}
			loops[step.From] = true
		}
		for _, s := range got.Graph.States {
			id, err := strconv.Unquote(s.Values[idVar])
			ok := want[id]
			if err != nil || !ok || matrix[id] != nil || len(s.Values) != len(variables)+2 {
				return nil, refuse("invalid_evidence", "missing, duplicate or unknown replay identity or variables")
			}
			for _, name := range variables {
				value, exists := s.Values[name]
				canonical, err := canonicalValue(value)
				if !exists || err != nil || canonical != values[id][name] {
					return nil, &Refusal{Code: "invalid_evidence", Message: "replay changed variable " + name, States: []string{id}}
				}
			}
			row, err := booleanRecord(s.Values[rulesVar], invariants)
			if err != nil {
				return nil, &Refusal{Code: "invalid_evidence", Message: err.Error(), States: []string{id}}
			}
			for _, name := range graph.Config.Invariants {
				if !row[name] {
					return nil, &Refusal{Code: "invalid_evidence", Message: "replay contradicts successful invariant check " + name, States: []string{id}}
				}
			}
			matrix[id] = row
		}
	}
	return matrix, nil
}

func replayFile(dir string) (*os.File, error) {
	for {
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(filepath.Join(dir, "InvariantReader"+hex.EncodeToString(nonce[:])+".tla"), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
		if os.IsExist(err) {
			continue
		}
		return f, err
	}
}

// EvaluateBugs replays fixed snapshots, never the bug search. Every snapshot is
// an initial with an unchanged successor in this private evaluation graph;
// neither its membership nor its counts enter the correct model's chart.
func EvaluateBugs(ctx context.Context, runner GraphDumper, dir string, source Source, lock project.Lock, checks []BugCheck) []BugCheck {
	out := slices.Clone(checks)
	_, invariants := bugStatements(lock)
	actionField := plantedField(invariants)
	states, cells, inputBytes, replayBytes := 0, 0, 0, 0
	for i := range out {
		b := &out[i]
		b.Invariants, b.Planted, b.LoopPlanted = nil, nil, false
		if !b.Caught || b.Trace == nil || len(b.Trace.States) == 0 {
			continue
		}
		if err := bugTraceError(*b, lock, source); err != nil {
			continue
		}
		n := len(b.Trace.States)
		encoded, _ := json.Marshal(b)
		states += n
		cells += n * (len(invariants) + 1)
		inputBytes += len(encoded)
		if n > MaxStates || states > MaxConcreteStates || cells > MaxInvariantCells || inputBytes > MaxInputBytes {
			b.Code, b.Message = "work_limit", fmt.Sprintf("Independent counterexample evaluation exceeds reader work limits: %d trace states (drawing limit %d), %d total states, %d cells, %d input bytes.", n, MaxStates, states, cells, inputBytes)
			continue
		}
		cfg := tlc.Config{Constants: maps.Clone(lock.Bounds)}
		for _, s := range lock.Statements {
			if s.Kind == project.Spec {
				cfg.Specification = s.Name
			}
		}
		g := tlc.GraphResult{Module: source.Module, Config: cfg, Tool: source.Tool,
			Run: tlc.Result{Outcome: tlc.Passed, Version: source.TLC, Depth: 1, DistinctStates: int64(n), StatesGenerated: int64(2 * n)}, StateCount: n, StepCount: n}
		next := map[string]string{}
		for j, s := range b.Trace.States {
			id := strconv.Itoa(j + 1)
			g.Graph.States = append(g.Graph.States, tlc.GraphState{ID: id, Label: "Trace state " + id, Values: s.TLA})
			g.Graph.Initial = append(g.Graph.Initial, id)
			g.Graph.Steps = append(g.Graph.Steps, tlc.GraphStep{From: id, To: id, Action: "Stay"})
			if j+1 < n {
				next[id] = strconv.Itoa(j + 2)
			}
		}
		if b.Trace.Loop > 0 {
			next[strconv.Itoa(n)] = strconv.Itoa(b.Trace.Loop)
		}
		if b.Trace.Stutters {
			next[strconv.Itoa(n)] = strconv.Itoa(n)
		}
		matrix, err := evaluateRules(ctx, runner, dir, g, lock, b.Name, next, &replayBytes)
		if err != nil {
			b.Code, b.Message = "evaluation_failed", err.Error()
			continue
		}
		for j := range n {
			row := matrix[strconv.Itoa(j+1)]
			if row[actionField] {
				if j+1 < n {
					b.Planted = append(b.Planted, j+2)
				} else {
					b.LoopPlanted = true
				}
			}
			delete(row, actionField)
			b.Invariants = append(b.Invariants, row)
		}
	}
	return out
}

var wrapped = regexp.MustCompile(`\s*\n\s*`)

// oneLine is a TLC value on a single line. TLC wraps a long value over
// several lines, and a continuation line that starts left of its junction
// list's bullet would end that list, so the replay module wouldn't parse
// (#636). A printed TLA+ string never spans lines, so only TLC's own
// wrapping changes, and the replay's typed comparison ignores it.
func oneLine(value string) string { return wrapped.ReplaceAllString(value, " ") }

var valueToken = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|[A-Za-z_][A-Za-z0-9_]*`)

func replaceModelValues(value string, replace func(string) string) string {
	var b strings.Builder
	end := 0
	for _, loc := range valueToken.FindAllStringIndex(value, -1) {
		word := value[loc[0]:loc[1]]
		b.WriteString(value[end:loc[0]])
		if word[0] != '"' && word != "TRUE" && word != "FALSE" && !strings.HasPrefix(strings.TrimSpace(value[loc[1]:]), "|->") {
			word = replace(word)
		}
		b.WriteString(word)
		end = loc[1]
	}
	b.WriteString(value[end:])
	return b.String()
}

var booleanField = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*\|->\s*(TRUE|FALSE)$`)

// This is deliberately narrower than ParseValue: rule evidence is exactly a
// record of unique names and booleans, with no lossy conversion of duplicates.
func booleanRecord(text string, names []string) (map[string]bool, error) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "[") || !strings.HasSuffix(text, "]") {
		return nil, fmt.Errorf("invariant evidence is not a boolean record")
	}
	row := map[string]bool{}
	for _, field := range strings.Split(text[1:len(text)-1], ",") {
		m := booleanField.FindStringSubmatch(strings.TrimSpace(field))
		if m == nil || !slices.Contains(names, m[1]) {
			return nil, fmt.Errorf("unknown or nonboolean invariant field %q", field)
		}
		if _, exists := row[m[1]]; exists {
			return nil, fmt.Errorf("duplicate invariant field %s", m[1])
		}
		row[m[1]] = m[2] == "TRUE"
	}
	if len(row) != len(names) {
		return nil, fmt.Errorf("incomplete invariant record")
	}
	return row, nil
}

var replayToken = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|<<|>>|\|->|:>|@@|\.\.|-?[0-9]+|[A-Za-z_][A-Za-z0-9_]*|[{}\[\](),]`)

// Replay can change TLC's model-value order and line wrapping. Compare typed
// values, sorting sets and mapping entries but retaining tuple order and every
// quoted byte. ParseValue's plain data loses these type distinctions. Intervals
// stay compact even when their cardinality is much larger than the state graph.
func canonicalValue(text string) (string, error) {
	p := replayValueParser{}
	end := 0
	for _, loc := range replayToken.FindAllStringIndex(text, -1) {
		if strings.TrimSpace(text[end:loc[0]]) != "" {
			return "", fmt.Errorf("invalid TLA+ value at offset %d", end)
		}
		p.tokens = append(p.tokens, text[loc[0]:loc[1]])
		end = loc[1]
	}
	if strings.TrimSpace(text[end:]) != "" {
		return "", fmt.Errorf("invalid TLA+ value at offset %d", end)
	}
	v, err := p.value()
	if err != nil {
		return "", err
	}
	if p.i != len(p.tokens) {
		return "", fmt.Errorf("unexpected value token %q", p.tokens[p.i])
	}
	return v, nil
}

type replayValueParser struct {
	tokens []string
	i      int
}

func (p *replayValueParser) take(token string) bool {
	if p.i < len(p.tokens) && p.tokens[p.i] == token {
		p.i++
		return true
	}
	return false
}

func (p *replayValueParser) value() (string, error) {
	if p.i == len(p.tokens) {
		return "", fmt.Errorf("expected a TLA+ value")
	}
	token := p.tokens[p.i]
	p.i++
	switch token {
	case "{", "<<":
		end := "}"
		if token == "<<" {
			end = ">>"
		}
		var members []string
		if !p.take(end) {
			for {
				v, err := p.value()
				if err != nil {
					return "", err
				}
				members = append(members, v)
				if p.take(end) {
					break
				}
				if !p.take(",") {
					return "", fmt.Errorf("expected , or %s", end)
				}
			}
		}
		if token == "{" {
			members = unique(members)
			// An enumerated integer set and TLC's interval notation denote the
			// same set. Normalize contiguous members without expanding ranges.
			numbers := make([]int64, 0, len(members))
			for _, member := range members {
				n, err := strconv.ParseInt(member, 10, 64)
				if err != nil {
					break
				}
				numbers = append(numbers, n)
			}
			if len(numbers) > 0 && len(numbers) == len(members) {
				slices.Sort(numbers)
				contiguous := true
				for i := 1; i < len(numbers); i++ {
					if numbers[i] != numbers[i-1]+1 {
						contiguous = false
					}
				}
				if contiguous {
					return fmt.Sprintf("%d..%d", numbers[0], numbers[len(numbers)-1]), nil
				}
			}
		}
		return token + strings.Join(members, ",") + end, nil
	case "[", "(":
		end, arrow, separator := "]", "|->", ","
		if token == "(" {
			end, arrow, separator = ")", ":>", "@@"
		} else if p.take(end) {
			return "[]", nil
		}
		entries := map[string]string{}
		for {
			var key string
			if token == "[" {
				if p.i == len(p.tokens) || !identifier.MatchString(p.tokens[p.i]) {
					return "", fmt.Errorf("expected record field")
				}
				key = p.tokens[p.i]
				p.i++
			} else {
				var err error
				key, err = p.value()
				if err != nil {
					return "", err
				}
			}
			if !p.take(arrow) {
				return "", fmt.Errorf("expected %s", arrow)
			}
			v, err := p.value()
			if err != nil {
				return "", err
			}
			if _, exists := entries[key]; exists {
				return "", fmt.Errorf("duplicate mapping key %s", key)
			}
			entries[key] = v
			if p.take(end) {
				break
			}
			if !p.take(separator) {
				return "", fmt.Errorf("expected %s or %s", separator, end)
			}
		}
		var members []string
		for _, key := range slices.Sorted(maps.Keys(entries)) {
			members = append(members, key+arrow+entries[key])
		}
		return token + strings.Join(members, separator) + end, nil
	}
	if token[0] == '"' || identifier.MatchString(token) {
		return token, nil
	}
	lo, err := strconv.ParseInt(token, 10, 64)
	if err != nil {
		return "", fmt.Errorf("expected a value, got %q", token)
	}
	if !p.take("..") {
		return strconv.FormatInt(lo, 10), nil
	}
	if p.i == len(p.tokens) {
		return "", fmt.Errorf("expected interval endpoint")
	}
	hi, err := strconv.ParseInt(p.tokens[p.i], 10, 64)
	if err != nil {
		return "", fmt.Errorf("invalid interval endpoint %q", p.tokens[p.i])
	}
	p.i++
	if hi < lo {
		return "{}", nil
	}
	return fmt.Sprintf("%d..%d", lo, hi), nil
}
