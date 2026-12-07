package statechart

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"
)

func (p BugPath) lines() []string {
	lines := []string{"Known bug " + p.Label + " (" + p.Name + ")", p.Says,
		"Expected rule: " + p.Expect + "; violated: " + p.Violated, p.RuleSays,
		"Check outcome: " + p.Outcome + fmt.Sprintf("; caught: %t", p.Caught)}
	if p.Status == "diagnostic" {
		lines = append(lines, p.Code+": "+p.Message)
	} else if p.Shortest {
		lines = append(lines, "TLC's shortest breadth-first safety counterexample within the checked bounds.")
	} else {
		lines = append(lines, "TLC looping temporal counterexample within the checked bounds.")
	}
	if p.Trace != nil {
		lines = append(lines, "Original check: "+p.Trace.Check)
		if p.Trace.Loop > 0 {
			lines = append(lines, fmt.Sprintf("Loop back to step %d forever.", p.Trace.Loop))
		}
		if p.Trace.Stutters {
			lines = append(lines, "Stutter at the final step forever.")
		}
		if p.LoopPlanted {
			lines = append(lines, "Planted closing action: "+p.Says)
		}
	}
	for _, rule := range p.Rules {
		lines = append(lines, "Violated rule "+rule.Name+": "+rule.Says)
	}
	lines = append(lines, "Checked bounds")
	for _, name := range slices.Sorted(maps.Keys(p.Source.Config.Constants)) {
		lines = append(lines, name+" = "+p.Source.Config.Constants[name])
	}
	config, _ := json.Marshal(p.Source.Config)
	lines = append(lines, "Module: "+p.Source.Module, "Check configuration: "+string(config), "TLC: "+p.Source.TLC,
		"Java image: "+p.Source.Tool.Image, "TLC jar SHA-256: "+p.Source.Tool.JarSHA256,
		"Model: "+p.Snapshot.Model, "View: "+p.Snapshot.View)
	for _, name := range slices.Sorted(maps.Keys(p.Snapshot.Includes)) {
		lines = append(lines, "Include "+name+": "+p.Snapshot.Includes[name])
	}
	return lines
}

// CompactBugPathsMarkdown summarizes each known-bug path in one row, for a
// compact publication whose caller links the complete saved record, where
// BugPathsMarkdown's complete paths stay (#992). No path keeps no bytes.
func CompactBugPathsMarkdown(paths []BugPath) string {
	return compactPathsMarkdown("", paths)
}

// compactPathsMarkdown introduces a side's rows by that side's name, as
// comparisonPathsMarkdown does its complete paths, or as a chart's own.
func compactPathsMarkdown(side string, paths []BugPath) string {
	if len(paths) == 0 {
		return ""
	}
	heading := "\n**Known-bug counterexamples**\n\n"
	if side != "" {
		heading = "\n" + side + " known-bug counterexamples:\n\n"
	}
	return heading + BugPathRows(paths) + "\n"
}

// BugPathRows gives each path one row: the bug, the rule it must break, the
// rule TLC found broken, whether it was caught, and the path's length and
// ending. A path that wasn't drawn gives its diagnostic, whole. Every cell
// is literal text.
func BugPathRows(paths []BugPath) string {
	if len(paths) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("| Known bug | Must break | TLC found broken | Caught | Path |\n| :-- | :-- | :-- | :-- | :-- |\n")
	for _, p := range paths {
		broken, caught := p.Violated, "no"
		if broken == "" {
			broken = "none"
		}
		if p.Caught {
			caught = "yes"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", TableLiteral(p.Name), TableLiteral(p.Expect), TableLiteral(broken), caught, TableLiteral(p.summary()))
	}
	return b.String()
}

// summary is a path's length and how it ends, or why it wasn't drawn. It
// branches on the status first: an uncaught check can keep a real trace, and
// it still draws nothing.
func (p BugPath) summary() string {
	if p.Status != "path" {
		return "not drawn: " + p.Code + ": " + p.Message
	}
	states := fmt.Sprintf("%d states", len(p.States))
	if len(p.States) == 1 {
		states = "1 state"
	}
	switch {
	case p.Shortest:
		return states + ", TLC's shortest safety counterexample"
	case p.Trace != nil && p.Trace.Stutters:
		return states + ", then a stutter at the last step forever"
	case p.Trace != nil && p.Trace.Loop > 0:
		return states + fmt.Sprintf(", then a loop back to step %d forever", p.Trace.Loop)
	}
	return states
}

// BugPathsMarkdown keeps every occurrence. Complete comments, receipts and
// the saved record carry it; a compact publication has a row per path.
func BugPathsMarkdown(paths []BugPath) string {
	var b strings.Builder
	for _, p := range paths {
		b.WriteString("\n**Known-bug counterexample**\n\n")
		for _, line := range p.lines() {
			b.WriteString(TableLiteral(line) + "\n\n")
		}
		if p.Status != "path" {
			continue
		}
		b.WriteString("```mermaid\nflowchart TD\n")
		for i, s := range p.States {
			label := fmt.Sprintf("%d. %s", s.Index, s.Label)
			if len(s.ViolatedRules) > 0 {
				label += "; violates " + strings.Join(s.ViolatedRules, ", ")
			}
			fmt.Fprintf(&b, "    b%d[\"%s\"]\n", i+1, mermaidLiteral(label))
			if i > 0 {
				fmt.Fprintf(&b, "    b%d -->|\"%s\"| b%d\n", i, mermaidLiteral(s.ActionSays), i+1)
			}
		}
		if p.Trace != nil {
			ending, target := "loop", p.Trace.Loop
			if p.Trace.Stutters {
				ending, target = "stutter", len(p.States)
			}
			if p.LoopPlanted {
				ending += ": " + p.Says
			}
			if target > 0 {
				fmt.Fprintf(&b, "    b%d -->|\"%s\"| b%d\n", len(p.States), mermaidLiteral(ending), target)
			}
		}
		b.WriteString("```\n\n")
	}
	return b.String()
}

// BugPathsSVG uses the native text metrics and literal escaping. The graph
// projection and each trace have separate capacity checks and separate panels.
func BugPathsSVG(paths []BugPath) (string, error) {
	if len(paths) == 0 {
		return "", nil
	}
	if err := validateSVGText(reflect.ValueOf(paths)); err != nil {
		return "", err
	}
	var body strings.Builder
	y, width := float64(svgMargin), 0.0
	for _, p := range paths {
		if p.Status != "path" && p.Status != "diagnostic" || p.Status == "diagnostic" && (len(p.States) != 0 || p.Shortest || p.Code == "" || p.Message == "") {
			return "", fmt.Errorf("invalid known-bug path status for %s", p.Name)
		}
		if p.Status == "path" {
			if !p.Caught || p.Code != "" || p.Kind != "safety" && p.Kind != "temporal" || p.Shortest != (p.Kind == "safety") {
				return "", fmt.Errorf("invalid known-bug qualification for %s", p.Name)
			}
			if p.Trace == nil || len(p.States) == 0 || len(p.States) != len(p.Trace.States) || len(p.States) > MaxStates {
				return "", fmt.Errorf("incomplete or oversized known-bug path %s", p.Name)
			}
			fmt.Fprintf(&body, `<g data-bug-path="%s">`, svgEscape(p.Name))
		} else {
			body.WriteString(`<g>`)
		}
		for _, line := range p.lines() {
			t := measureSVGText(line)
			writeSVGText(&body, t, svgMargin, y)
			y += t.height + 8
			width = max(width, t.width+2*svgMargin)
		}
		var nodes []svgBox
		for i, s := range p.States {
			if s.Index != i+1 {
				return "", fmt.Errorf("invalid known-bug numbering")
			}
			label := fmt.Sprintf("%d. %s", s.Index, s.Label)
			if i > 0 {
				label += "\n" + s.ActionSays
			}
			if len(s.ViolatedRules) > 0 {
				label += "\nViolated rules: " + strings.Join(s.ViolatedRules, ", ")
			}
			t := measureSVGText(label)
			box := svgBox{x: svgNodeX, y: y + svgMargin, width: t.width + 2*svgPadding, height: t.height + 2*svgPadding}
			if i > 0 {
				previous := nodes[i-1]
				writeSVGPath(&body, fmt.Sprintf("M %g %g L %g %g", box.x+svgPadding, previous.y+previous.height, box.x+svgPadding, box.y))
			}
			fmt.Fprintf(&body, `<g data-trace-index="%d">`, s.Index)
			fill := "#f0f6fa"
			if len(s.ViolatedRules) > 0 {
				fill = "#fff0e8"
			}
			writeSVGRect(&body, box, fill, "#34495e")
			writeSVGText(&body, t, box.x+svgPadding, box.y+svgPadding)
			body.WriteString(`</g>`)
			nodes = append(nodes, box)
			y = box.y + box.height
			width = max(width, box.x+box.width+3*svgMargin)
		}
		if len(nodes) > 0 && (p.Trace.Loop > 0 || p.Trace.Stutters) {
			target := p.Trace.Loop
			if p.Trace.Stutters {
				target = len(nodes)
			}
			if target < 1 || target > len(nodes) {
				return "", fmt.Errorf("invalid known-bug loop target")
			}
			from, to := nodes[len(nodes)-1], nodes[target-1]
			lane := width - svgMargin
			fromY, toX := math.FMA(from.height, 0.5, from.y), math.FMA(to.width, 0.5, to.x)
			writeSVGPath(&body, fmt.Sprintf("M %g %g L %g %g L %g %g L %g %g L %g %g", from.x+from.width, fromY, lane, fromY, lane, to.y-svgPadding, toX, to.y-svgPadding, toX, to.y))
		}
		body.WriteString(`</g>`)
		y += 2 * svgMargin
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" role="img" viewBox="0 0 %g %g" width="%g" height="%g" font-family="monospace" font-size="14" fill="#17212b"><title>Checked known-bug counterexamples</title><defs><marker id="chart-arrowhead" viewBox="0 0 10 10" refX="10" refY="5" markerWidth="10" markerHeight="10" markerUnits="userSpaceOnUse" orient="auto"><path d="M 0 0 L 10 5 L 0 10 Z" fill="#34495e"/></marker></defs>%s</svg>`, width, y, width, y, body.String()), nil
}

func (l *Limitation) SVG() (string, error) {
	if l == nil || len(l.BugPaths) == 0 {
		return "", nil
	}
	if err := l.Validate(); err != nil {
		return "", err
	}
	text, err := TextSVG([]string{l.Description()})
	if err != nil {
		return "", err
	}
	paths, err := BugPathsSVG(l.BugPaths)
	if err != nil {
		return "", err
	}
	return StackSVG(text, paths)
}

// BugPathsSVG keeps independently fitting paths when the combined comparison
// or either correct chart is unavailable. The comparison itself stays limited.
func (c *Comparison) BugPathsSVG() (string, error) {
	var parts []string
	for i, s := range []ComparisonSnapshot{c.Candidate, c.Baseline} {
		paths := s.Chart.BugPaths()
		if s.Limitation != nil {
			paths = s.Limitation.BugPaths
		}
		if s.Display != nil {
			paths = s.Display.BugPaths
		}
		if len(paths) == 0 {
			continue
		}
		side := "Candidate"
		if i == 1 {
			side = "Baseline"
		}
		lines := []string{side + ": " + s.Name}
		if s.Limitation != nil {
			lines = append(lines, s.Limitation.Description())
		}
		title, err := TextSVG(lines)
		if err != nil {
			return "", err
		}
		svg, err := BugPathsSVG(paths)
		if err != nil {
			return "", err
		}
		parts = append(parts, title, svg)
	}
	if len(parts) == 0 {
		return "", nil
	}
	svg, err := StackSVG(parts...)
	if err == nil && len(svg) > MaxEvidenceBytes {
		return "", fmt.Errorf("independent comparison paths require %d SVG bytes, exceeding %d", len(svg), MaxEvidenceBytes)
	}
	return svg, err
}
