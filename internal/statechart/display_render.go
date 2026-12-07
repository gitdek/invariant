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
	b.WriteString(PathsMarkdown(d.Paths))
	if compact {
		b.WriteString(CompactBugPathsMarkdown(d.BugPaths))
	} else {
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
