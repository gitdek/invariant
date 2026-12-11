package statechart

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

func displayBounds(bounds map[string]string) string {
	var values []string
	for _, name := range slices.Sorted(maps.Keys(bounds)) {
		values = append(values, name+" = "+bounds[name])
	}
	return strings.Join(values, ", ")
}

func (d *Display) Label() string {
	if !d.Drawable() {
		return "nothing to show"
	}
	if d.Mode == "smaller_bound" {
		return "smaller-bound chart"
	}
	return "paths only"
}

func scopeLines(name string, s DisplayScope) []string {
	out := []string{name + " bounds: " + displayBounds(s.Bounds), name + " coverage: " + s.Coverage}
	for _, key := range slices.Sorted(maps.Keys(s.Counts)) {
		out = append(out, fmt.Sprintf("%s %s: %d", name, key, s.Counts[key]))
	}
	return out
}

func (d *Display) Lines() []string {
	out := []string{"Display mode: " + d.Label(), d.Reason}
	if !d.Drawable() {
		out = append(out, "There are no witness or known-bug entries to show in paths only mode.")
	}
	out = append(out, scopeLines("Original", d.Original)...)
	out = append(out, scopeLines("Display", d.Shown)...)
	out = append(out, "Original module: "+d.Source.Module, "Original TLC: "+d.Source.TLC,
		"Original Java image: "+d.Source.Tool.Image, "Original TLC jar SHA-256: "+d.Source.Tool.JarSHA256,
		"Model: "+d.Snapshot.Model, "View: "+d.Snapshot.View)
	for _, name := range slices.Sorted(maps.Keys(d.Snapshot.Includes)) {
		out = append(out, "Include "+name+": "+d.Snapshot.Includes[name])
	}
	return append(out, "Display evidence adds no proof claim and does not change verification bounds or verdicts.")
}

func (d *Display) Markdown() string        { return d.markdown(false) }
func (d *Display) CompactMarkdown() string { return d.markdown(true) }

func (d *Display) markdown(compact bool) string {
	var b strings.Builder
	for _, line := range d.Lines() {
		b.WriteString(TableLiteral(line) + "\n\n")
	}
	if d.Chart != nil {
		if compact {
			b.WriteString(d.Chart.CompactMarkdown())
		} else {
			b.WriteString(d.Chart.Markdown())
		}
	}
	if compact {
		b.WriteString(CompactPathsMarkdown(d.Paths))
		b.WriteString(CompactBugPathsMarkdown(d.BugPaths))
	} else {
		b.WriteString(PathsMarkdown(d.Paths))
		b.WriteString(BugPathsMarkdown(d.BugPaths))
	}
	return b.String()
}

func (d *Display) Drawable() bool {
	return d != nil && (d.Chart != nil || len(d.Paths) > 0 || len(d.BugPaths) > 0)
}

// The empty selection has no image, so refresh removes an older chart.
func (d *Display) SVG() (string, error) {
	if !d.Drawable() {
		return "", nil
	}
	text, err := TextSVG(d.Lines())
	if err != nil {
		return "", err
	}
	parts := []string{text}
	if d.Chart != nil {
		svg, err := d.Chart.SVG()
		if err != nil {
			return "", err
		}
		parts = append(parts, svg)
	}
	paths, err := PathsSVG(d.Paths)
	if err != nil {
		return "", err
	}
	bugs, err := BugPathsSVG(d.BugPaths)
	if err != nil {
		return "", err
	}
	if paths != "" {
		parts = append(parts, paths)
	}
	if bugs != "" {
		parts = append(parts, bugs)
	}
	return StackSVG(parts...)
}

func (s ComparisonSnapshot) displayLines() []string {
	if s.Display != nil {
		return s.Display.Lines()
	}
	if s.Chart == nil {
		original := DisplayScope{Bounds: s.Lock.Bounds, Coverage: "unknown"}
		shown := DisplayScope{Bounds: s.Lock.Bounds, Coverage: "none"}
		if s.Limitation != nil {
			for _, p := range s.Limitation.BugPaths {
				if p.Status == "path" {
					shown.Coverage = "selected_paths"
				}
			}
		}
		out := []string{"Display mode: unavailable (historical limitation)"}
		out = append(out, scopeLines("Original", original)...)
		return append(out, scopeLines("Display", shown)...)
	}
	scope := DisplayScope{Bounds: s.Lock.Bounds, Coverage: "complete"}
	scope.Counts = displayCounts(s.Chart.Report.Counts)
	out := []string{"Display mode: full chart"}
	out = append(out, scopeLines("Original", scope)...)
	return append(out, scopeLines("Display", scope)...)
}

// PreviousDisplaySVG is only for validating receipts drawn before #1005.
// Empty displays used the paths-only label and had no additional empty note.
func (c *Comparison) PreviousDisplaySVG() (string, error) {
	if (c.Baseline.Display == nil || c.Baseline.Display.Drawable()) &&
		(c.Candidate.Display == nil || c.Candidate.Display.Drawable()) {
		return c.SVG()
	}
	if err := c.Validate(); err != nil {
		return "", err
	}
	lines := c.reportLines()
	at := 2 + len(c.Qualifications())
	old := append([]string(nil), lines[:at]...)
	for _, s := range []ComparisonSnapshot{c.Baseline, c.Candidate} {
		old = append(old, lines[at:at+5]...)
		at += 5
		n := len(s.displayLines())
		if s.Display != nil && !s.Display.Drawable() {
			old = append(old, "Display mode: paths only", s.Display.Reason)
			old = append(old, lines[at+3:at+n]...)
		} else {
			old = append(old, lines[at:at+n]...)
		}
		at += n
		n = len(s.Includes) + 1 + len(s.Lock.Bounds)
		if s.Limitation != nil {
			n++
		}
		old = append(old, lines[at:at+n]...)
		at += n
	}
	old = append(old, lines[at:]...)
	report, err := TextSVG(old)
	if err != nil {
		return "", err
	}
	parts := []string{report}
	if c.Volume() != nil {
		paths, err := c.BugPathsSVG()
		if err != nil {
			return "", err
		}
		if paths == "" {
			return report, nil
		}
		return StackSVG(report, paths)
	}
	// An empty display implies unavailable deltas. The other side may still
	// have a full chart, whose comparison identity must remain in the image.
	for i, s := range []ComparisonSnapshot{c.Candidate, c.Baseline} {
		var svg string
		var err error
		switch {
		case s.Display != nil:
			svg, err = s.Display.SVG()
		case s.Chart != nil:
			side := "candidate"
			if i == 1 {
				side = "baseline"
			}
			svg, err = s.Chart.svg(&comparisonSVG{side: side, name: s.Name})
		case s.Limitation != nil && len(s.Limitation.BugPaths) > 0:
			svg, err = s.Limitation.SVG()
		}
		if err != nil {
			return "", err
		}
		if svg != "" {
			parts = append(parts, svg)
		}
	}
	return StackSVG(parts...)
}
