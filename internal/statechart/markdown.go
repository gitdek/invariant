package statechart

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Mermaid decodes its own entities once. Encode the input's # too, so an
// entity in a literal label cannot become syntax on that pass.
func mermaidLiteral(text string) string {
	var b strings.Builder
	for _, r := range text {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == ' ' {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, "#%d;", r)
		}
	}
	return b.String()
}

// TableLiteral keeps text literal, including newlines and Markdown punctuation.
// Numeric entities preserve the exact wording when decoded once.
func TableLiteral(text string) string {
	var b strings.Builder
	for _, r := range text {
		if strings.ContainsRune("&<>|`*_~[]()#\\\n\r\t", r) {
			fmt.Fprintf(&b, "&#%d;", r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func tableLiteral(text string) string { return TableLiteral(text) }

// BoundsMarkdown renders checked bounds without interpreting source text.
func BoundsMarkdown(bounds map[string]string) string {
	var values []string
	for _, name := range slices.Sorted(maps.Keys(bounds)) {
		values = append(values, tableLiteral(name+" = "+bounds[name]))
	}
	return "Checked bounds: " + strings.Join(values, ", ") + ".\n\n"
}

// Keep the ordinary complete candidate above this annotated comparison. Node
// aliases and styles are generated; source labels pass through the same literal
// encoder as ordinary charts. Removed arrows retain their direction, dashed.
func (c *Comparison) changeMermaid() string {
	return c.changeMermaidWithInitials(false)
}

func (c *Comparison) changeMermaidWithInitials(initials bool) string {
	var b strings.Builder
	b.WriteString("Added and removed annotations (green solid additions; red dashed removals):\n\n```mermaid\nflowchart LR\n")
	edge := 0
	var styles []string
	for side, s := range []ComparisonSnapshot{c.Candidate, c.Baseline} {
		if s.Chart == nil {
			continue
		}
		states, arrows := map[string]string{}, map[arrowIdentity]string{}
		changedStates, changedArrows, change, title := c.Visible.AddedStates, c.Visible.AddedArrows, "added", "Candidate"
		if side == 1 {
			changedStates, changedArrows, change, title = c.Visible.RemovedStates, c.Visible.RemovedArrows, "removed", "Baseline"
		}
		for _, x := range changedStates {
			states[x.ID] = change
		}
		for _, x := range changedArrows {
			arrows[arrowID(x)] = change
		}
		for _, x := range c.Visible.ChangedStates {
			states[x.After.ID] = "changed"
		}
		for _, x := range c.Visible.ChangedArrows {
			arrows[arrowID(x.After)] = "changed"
		}
		fmt.Fprintf(&b, "    subgraph side%d[\"%s\"]\n", side, title)
		aliases := map[string]string{}
		for i, x := range s.Chart.States {
			alias := fmt.Sprintf("c%d_s%d", side, i)
			aliases[x.ID] = alias
			label := x.Label
			if states[x.ID] != "" {
				label = states[x.ID] + ": " + label
			}
			fmt.Fprintf(&b, "        %s[\"%s\"]\n", alias, mermaidLiteral(label))
			if states[x.ID] != "" {
				fmt.Fprintf(&b, "        class %s %s\n", alias, states[x.ID])
			}
		}
		if initials {
			for i, id := range s.Chart.Initial {
				fmt.Fprintf(&b, "        c%d_i%d((\"initial\")) --> %s\n", side, i, aliases[id])
				edge++
			}
		}
		for _, a := range s.Chart.Arrows {
			label := a.Label
			change := arrows[arrowID(a)]
			if change != "" {
				label = change + ": " + label
			}
			if change == "removed" {
				fmt.Fprintf(&b, "        %s -. \"%s\" .-> %s\n", aliases[a.From], mermaidLiteral(label), aliases[a.To])
			} else {
				fmt.Fprintf(&b, "        %s -->|\"%s\"| %s\n", aliases[a.From], mermaidLiteral(label), aliases[a.To])
			}
			color := map[string]string{"added": "#18743b", "removed": "#b42318", "changed": "#825600"}[change]
			if color != "" {
				styles = append(styles, fmt.Sprintf("    linkStyle %d stroke:%s,stroke-width:3px\n", edge, color))
			}
			edge++
		}
		b.WriteString("    end\n")
	}
	b.WriteString("    classDef added fill:#effaf1,stroke:#18743b,stroke-width:3px\n    classDef removed fill:#fff1ef,stroke:#b42318,stroke-width:3px,stroke-dasharray:8 5\n    classDef changed fill:#fff8dd,stroke:#825600,stroke-width:3px\n")
	for _, style := range styles {
		b.WriteString(style)
	}
	b.WriteString("```\n\n")
	return b.String()
}

// Markdown renders only the supplied chart and report, without changing them.
func (c *Result) Markdown() string {
	return c.markdown(false)
}

// CompactMarkdown keeps every state, initial and labeled arrow, and a row
// for each known-bug path. The caller links the complete saved record for
// occurrence evidence, provenance and the complete paths.
func (c *Result) CompactMarkdown() string {
	return c.markdown(true)
}

func (c *Result) markdown(compact bool) string {
	var b strings.Builder
	if !c.Preview.IsZero() {
		b.WriteString(TableLiteral(c.Preview.Description()) + "\n\n")
	}
	aliases, labels := map[string]string{}, map[string]string{}
	b.WriteString("```mermaid\nstateDiagram-v2\n")
	for i, state := range c.States {
		aliases[state.ID], labels[state.ID] = fmt.Sprintf("s%d", i), state.Label
		fmt.Fprintf(&b, "    state \"%s\" as %s\n", mermaidLiteral(state.Label), aliases[state.ID])
	}
	for _, id := range c.Initial {
		fmt.Fprintf(&b, "    [*] --> %s\n", aliases[id])
	}
	for _, arrow := range c.Arrows {
		fmt.Fprintf(&b, "    %s --> %s: %s\n", aliases[arrow.From], aliases[arrow.To], mermaidLiteral(arrow.Label))
	}
	if compact {
		b.WriteString("```\n\n")
		fmt.Fprintf(&b, "%d chart states, %d initials, %d visible arrows; %d TLC states, %d TLC steps (%d shown, %d hidden). This explains the bounded model; it adds no proof claim.\n",
			len(c.States), len(c.Initial), len(c.Arrows), c.Report.Counts["tlc_states"], c.Report.Counts["tlc_steps"], c.Report.Counts["shown_steps"], c.Report.Counts["hidden_steps"])
		if c.Report.OverArrowTarget {
			fmt.Fprintf(&b, "\nThe chart exceeds the advisory target of %d visible arrows; every arrow is retained.\n", c.Report.ArrowTarget)
		}
		for _, fork := range slices.Sorted(maps.Keys(c.Preview.Choices)) {
			fmt.Fprintf(&b, "\nPreviously authorized choice: %s = %s.\n", tableLiteral(fork), tableLiteral(c.Preview.Choices[fork]))
		}
		b.WriteString(CompactBugPathsMarkdown(c.Report.BugPaths))
		return b.String()
	}
	b.WriteString("```\n\n| State | Unavailable model actions | Violated invariants |\n| :-- | :-- | :-- |\n")
	for _, state := range c.States {
		fmt.Fprintf(&b, "| %s | %s | %s |\n", tableLiteral(state.Label), tableLiteral(strings.Join(state.UnavailableActions, ", ")), tableLiteral(strings.Join(state.ViolatedRules, ", ")))
	}
	b.WriteString("\nUnavailable means the action occurs elsewhere in the reachable graph but at no member of this chart state, before hiding.\n\n| Checked rule | Kind | Exact wording |\n| :-- | :-- | :-- |\n")
	for _, rule := range c.Report.Rules {
		fmt.Fprintf(&b, "| %s | %s | %s |\n", tableLiteral(rule.Name), tableLiteral(rule.Kind), tableLiteral(rule.Says))
	}
	b.WriteString("\n| Count | Value | Meaning |\n| :-- | --: | :-- |\n")
	for _, count := range []struct{ key, title string }{
		{"tlc_states", "TLC states"}, {"tlc_steps", "TLC steps"}, {"tlc_generated_states", "Generated states"},
		{"tlc_initial_states", "Initial TLC states"}, {"chart_states", "Chart states"}, {"chart_arrows", "Visible arrows"},
		{"chart_arrows_before_hiding", "Arrows before hiding"}, {"shown_steps", "Shown steps"}, {"hidden_steps", "Hidden steps"},
	} {
		fmt.Fprintf(&b, "| %s | %d | %s |\n", count.title, c.Report.Counts[count.key], tableLiteral(c.Report.CountMeanings[count.key]))
	}
	if c.Report.OverArrowTarget {
		fmt.Fprintf(&b, "\nThe chart exceeds the advisory target of %d visible arrows; every arrow is retained.\n", c.Report.ArrowTarget)
	}
	b.WriteString("\n**Hidden steps**\n")
	if len(c.Report.Hidden) == 0 {
		b.WriteString("\nNone.\n")
	} else {
		b.WriteString("\n| From | Reader label | To | Model step occurrences | Hiding rules |\n| :-- | :-- | :-- | :-- | :-- |\n")
		for _, arrow := range c.Report.Hidden {
			var steps []string
			for _, step := range arrow.Members {
				steps = append(steps, step.From+" → "+step.Action+" → "+step.To)
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", tableLiteral(labels[arrow.From]), tableLiteral(arrow.Label), tableLiteral(labels[arrow.To]), tableLiteral(strings.Join(steps, "; ")), tableLiteral(strings.Join(arrow.HidingRules, ", ")))
		}
	}
	fmt.Fprintf(&b, "\nComputed from %s by %s. This explains the bounded model; it adds no proof claim.\n", tableLiteral(c.Report.Source.Module), tableLiteral(c.Report.Source.TLC))
	if !c.Preview.IsZero() {
		for _, fork := range slices.Sorted(maps.Keys(c.Preview.Choices)) {
			fmt.Fprintf(&b, "\nPreviously authorized choice: %s = %s.\n", tableLiteral(fork), tableLiteral(c.Preview.Choices[fork]))
		}
		fmt.Fprintf(&b, "\nJava image: %s. TLC jar SHA-256: %s.\n", tableLiteral(c.Report.Source.Tool.Image), tableLiteral(c.Report.Source.Tool.JarSHA256))
	}
	b.WriteString(BugPathsMarkdown(c.Report.BugPaths))
	return b.String()
}
