package statechart

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/tlc"
)

// Display is explanatory evidence when the original complete chart cannot be
// drawn. Its scopes never replace the lock or the original check result.
type Display struct {
	Mode      string             `json:"mode"`
	Requested json.RawMessage    `json:"requested_bounds,omitempty"`
	Original  DisplayScope       `json:"original"`
	Shown     DisplayScope       `json:"shown"`
	Chart     *Result            `json:"chart,omitempty"`
	Paths     []ReachabilityPath `json:"paths,omitempty"`
	BugPaths  []BugPath          `json:"bug_paths,omitempty"`
	Reason    string             `json:"reason"`
	Source    Source             `json:"source"`
	Snapshot  BugSnapshot        `json:"snapshot"`
}

type DisplayScope struct {
	Bounds   map[string]string `json:"bounds"`
	Counts   map[string]int64  `json:"counts,omitempty"`
	Coverage string            `json:"coverage"`
}

func (d *Display) UnmarshalJSON(data []byte) error {
	type display Display
	var out display
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&out); err != nil {
		return err
	}
	*d = Display(out)
	return nil
}

func requestedDisplay(view []byte, module string, lock project.Lock) (json.RawMessage, map[string]string, string) {
	original := lock.Bounds
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(view, &fields)
	raw := fields["display_bounds"]
	var bounds map[string]string
	if len(raw) == 0 {
		return nil, nil, "No display bounds were requested."
	}
	if json.Unmarshal(raw, &bounds) != nil || len(bounds) != len(original) || len(bounds) == 0 {
		return raw, nil, "Display bounds must be a separate complete constant map of nonempty strings."
	}
	for name := range original {
		if strings.TrimSpace(bounds[name]) == "" {
			return raw, nil, "Display bounds have missing, unknown or empty constants."
		}
	}
	// Apply the ordinary lock's constant validation before writing TLC config;
	// a display value must not add directives or constrain exploration.
	small := lock
	small.Bounds = bounds
	if err := project.Validate(project.Manifest{Module: module, Code: "."}, small); err != nil {
		return raw, nil, "Invalid display bounds: " + err.Error()
	}
	if maps.Equal(bounds, original) {
		return raw, nil, "Display bounds are unchanged from the original checking bounds."
	}
	return raw, bounds, ""
}

// ViewRefusal distinguishes a dishonest or invalid mapping from an unavailable
// exploration. Neither scope can turn such a refusal into a fallback success.
func ViewRefusal(err error) bool {
	var refusal *Refusal
	if !errors.As(err, &refusal) {
		return false
	}
	switch refusal.Code {
	case "invalid_view", "evaluation", "unmapped_state", "unmapped_step", "unreachable_chart", "partial_arrow", "empty_outgoing":
		return true
	}
	return false
}

// ReadDisplay makes at most one independent exploration at requested bounds.
// The ordinary reader performs the invariant replay and all view checks.
func ReadDisplay(ctx context.Context, runner GraphDumper, dir, module string, lock project.Lock, view []byte, d *Display, try bool) (*Display, error) {
	if cause := context.Cause(ctx); cause != nil {
		return nil, cause
	}
	if _, err := parseView(ctx, view); err != nil {
		if cause := context.Cause(ctx); cause != nil {
			return nil, cause
		}
		return nil, err
	}
	raw, bounds, why := requestedDisplay(view, module, lock)
	d.Requested = raw
	d.Mode = "paths_only"
	d.Shown = DisplayScope{Bounds: maps.Clone(lock.Bounds), Coverage: "none"}
	if len(d.Paths) > 0 {
		d.Shown.Coverage = "selected_paths"
	}
	for _, p := range d.BugPaths {
		if p.Status == "path" {
			d.Shown.Coverage = "selected_paths"
		}
	}
	if bounds != nil && try {
		small := lock
		small.Bounds = bounds
		chart, limitation, err := read(ctx, runner, dir, module, small, view, -1, MaxStates)
		if cause := context.Cause(ctx); cause != nil {
			return nil, cause
		}
		if ViewRefusal(err) {
			return nil, fmt.Errorf("display bounds %s: %w", displayBounds(bounds), err)
		}
		switch {
		case err != nil:
			why = "Display exploration unavailable."
		case limitation != nil:
			why = "Display exploration unavailable: " + limitation.Description()
		case chart != nil:
			d.Mode, d.Chart = "smaller_bound", chart
			d.Shown = DisplayScope{Bounds: maps.Clone(bounds), Counts: displayCounts(chart.Report.Counts), Coverage: "complete"}
		}
	} else if bounds != nil {
		why = "The original design did not complete successfully; no smaller chart was attempted."
	}
	if why != "" {
		d.Reason += " " + why
	}
	if cause := context.Cause(ctx); cause != nil {
		return nil, cause
	}
	if err := d.CheckVolume(); err != nil {
		return nil, err
	}
	return d, nil
}

func displayCounts(counts map[string]int64) map[string]int64 {
	out := map[string]int64{}
	for _, name := range []string{"tlc_states", "tlc_generated_states", "tlc_steps"} {
		if n, ok := counts[name]; ok {
			out[name] = n
		}
	}
	return out
}

func (d *Display) Validate(module string, lock project.Lock, snapshot BugSnapshot, view []byte) error {
	if d == nil {
		return nil
	}
	bad := func() error {
		return fmt.Errorf("display evidence differs from its captured sources, scopes or coverage")
	}
	raw, bounds, _ := requestedDisplay(view, module, lock)
	if !comparisonEqual(d.Requested, raw) || !comparisonEqual(d.Snapshot, snapshot) || d.Source.Module != module ||
		!maps.Equal(d.Original.Bounds, lock.Bounds) || !maps.Equal(d.Source.Config.Constants, lock.Bounds) || d.Reason == "" {
		return bad()
	}
	if d.Original.Coverage != "complete" && d.Original.Coverage != "unknown" {
		return bad()
	}
	if _, err := validateLock(tlc.GraphResult{Config: d.Source.Config}, lock); err != nil {
		return err
	}
	if d.Original.Coverage == "complete" && d.Original.Counts["tlc_states"] < 1 {
		return bad()
	}
	if d.Original.Coverage == "unknown" && len(d.Original.Counts) != 0 {
		return bad()
	}
	for _, n := range d.Original.Counts {
		if n < 0 {
			return bad()
		}
	}
	seen := map[string]bool{}
	states, inputBytes := 0, len(view)
	for _, p := range d.Paths {
		if seen[p.Name] {
			return bad()
		}
		seen[p.Name] = true
		if p.Trace == nil {
			return bad()
		}
		states += len(p.Trace.States)
		encoded, _ := json.Marshal(p.Trace)
		inputBytes += len(encoded)
		if states > MaxConcreteStates || inputBytes > MaxInputBytes {
			return bad()
		}
		if err := p.Validate(lock, d.Source, snapshot, view); err != nil {
			return err
		}
	}
	if err := ValidateBugPaths(context.Background(), d.BugPaths, lock, d.Source, snapshot, view); err != nil {
		return err
	}
	switch d.Mode {
	case "smaller_bound":
		c := d.Chart
		if c == nil || bounds == nil || d.Original.Coverage != "complete" || d.Shown.Coverage != "complete" ||
			!maps.Equal(d.Shown.Bounds, bounds) || !maps.Equal(c.Report.Source.Config.Constants, bounds) || c.Report.Source.Module != module ||
			c.Report.Source.Tool != d.Source.Tool || c.Report.Source.TLC != d.Source.TLC ||
			!maps.Equal(d.Shown.Counts, displayCounts(c.Report.Counts)) || c.Report.Counts["tlc_states"] > MaxStates || len(c.Report.BugPaths) != 0 ||
			!comparisonEqual(c.Report.Rules, lock.Statements) {
			return bad()
		}
		if err := validateSVG(c); err != nil {
			return err
		}
	case "paths_only":
		coverage := "none"
		if len(d.Paths) > 0 {
			coverage = "selected_paths"
		}
		for _, p := range d.BugPaths {
			if p.Status == "path" {
				coverage = "selected_paths"
			}
		}
		if d.Chart != nil || !maps.Equal(d.Shown.Bounds, lock.Bounds) || len(d.Shown.Counts) != 0 || d.Shown.Coverage != coverage {
			return bad()
		}
	default:
		return bad()
	}
	return d.CheckVolume()
}

func (d *Display) CheckVolume() error {
	return checkDisplayVolume(d, d.Markdown, d.SVG)
}

func checkDisplayVolume(value any, markdown func() string, render func() (string, error)) error {
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	svg, err := render()
	if err != nil {
		return err
	}
	if len(b)+1 > MaxEvidenceBytes || len(markdown()) > MaxEvidenceBytes || len(svg) > MaxEvidenceBytes {
		return fmt.Errorf("complete display evidence exceeds %d bytes", MaxEvidenceBytes)
	}
	return nil
}

// ReadBugPaths evaluates original counterexamples independently of a reader
// graph, including when that graph could not be obtained.
func ReadBugPaths(ctx context.Context, runner GraphDumper, dir string, source Source, lock project.Lock, view []byte, bugs []BugCheck) ([]BugPath, error) {
	return computeBugPaths(ctx, EvaluateBugs(ctx, runner, dir, source, lock, bugs), lock, source, view)
}
