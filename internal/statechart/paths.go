package statechart

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/tlc"
)

// ReachabilityPath retains a successful original-bound witness, including
// every repeated state. It makes no claim about actions outside that path.
type ReachabilityPath struct {
	Name     string         `json:"name"`
	Says     string         `json:"says"`
	Trace    *tlc.TraceFile `json:"trace"`
	Source   Source         `json:"source"`
	Snapshot BugSnapshot    `json:"snapshot"`
	States   []BugState     `json:"states"`
}

func (p *ReachabilityPath) Map(ctx context.Context, view []byte) error {
	v, err := parseView(ctx, view)
	if err != nil {
		return err
	}
	if p.Trace == nil || len(p.Trace.States) == 0 || len(p.Trace.States) > MaxStates {
		return fmt.Errorf("witness %s has no complete drawable trace within %d states", p.Name, MaxStates)
	}
	p.States = nil
	var variables []string
	for i, s := range p.Trace.States {
		if s.Index != i+1 || s.Action == "" || len(s.TLA) == 0 {
			return fmt.Errorf("witness %s has an incomplete trace", p.Name)
		}
		names := slices.Sorted(maps.Keys(s.TLA))
		if i == 0 {
			variables = names
		} else if !slices.Equal(variables, names) {
			return fmt.Errorf("witness trace variable sets differ")
		}
		for name, value := range s.TLA {
			if !identifier.MatchString(name) || strings.TrimSpace(value) == "" {
				return fmt.Errorf("invalid witness state")
			}
		}
		r, err := match(ctx, v.state, environment{vars: s.TLA})
		if err != nil {
			return err
		}
		if r == nil {
			return &Refusal{Code: "unmapped_state", Message: "witness state has no view mapping"}
		}
		x := BugState{Index: s.Index, Label: r.label, Action: s.Action, ActionSays: s.Action}
		if i > 0 {
			r, err := match(ctx, v.step, environment{from: p.Trace.States[i-1].TLA, to: s.TLA, action: s.Action})
			if err != nil {
				return err
			}
			if r == nil {
				return &Refusal{Code: "unmapped_step", Message: "witness step has no view mapping"}
			}
			x.ActionSays = r.label
		}
		p.States = append(p.States, x)
	}
	return nil
}

func (p ReachabilityPath) Validate(lock project.Lock, source Source, snapshot BugSnapshot, view []byte) error {
	var statement project.Statement
	for _, s := range lock.Statements {
		if s.Name == p.Name && s.Kind == project.Witness {
			statement = s
		}
	}
	if statement.Name == "" || statement.Says != p.Says || p.Trace == nil || p.Trace.Module != source.Module ||
		p.Trace.Check != "witness "+p.Name || p.Trace.Violated != "Invariant_Never_"+p.Name || p.Trace.Loop != 0 || p.Trace.Stutters ||
		p.Trace.TLC != p.Source.TLC || !comparisonEqual(snapshot, p.Snapshot) || p.Source.Module != source.Module ||
		p.Source.Tool != source.Tool || !maps.Equal(p.Source.Config.Constants, lock.Bounds) || p.Source.Config.Specification != source.Config.Specification ||
		!slices.Equal(p.Source.Config.Invariants, []string{"Invariant_Never_" + p.Name}) || len(p.Source.Config.Properties) != 0 {
		return fmt.Errorf("witness %s differs from its original check and sources", p.Name)
	}
	want := p
	if err := want.Map(context.Background(), view); err != nil {
		return err
	}
	if !comparisonEqual(want, p) {
		return fmt.Errorf("witness path mapping differs from the captured view")
	}
	return nil
}

func (p ReachabilityPath) lines() []string {
	return []string{"Checked reachability: " + p.Name, p.Says, "Selected path at original bounds: " + displayBounds(p.Source.Config.Constants),
		"Every occurrence is numbered; hiding is ignored. Other reachable behavior and action availability are not established by this path.",
		"Module: " + p.Source.Module, "TLC: " + p.Source.TLC, "Java image: " + p.Source.Tool.Image, "TLC jar SHA-256: " + p.Source.Tool.JarSHA256}
}

func PathsMarkdown(paths []ReachabilityPath) string {
	var b strings.Builder
	for _, p := range paths {
		for _, line := range p.lines() {
			b.WriteString(TableLiteral(line) + "\n\n")
		}
		b.WriteString("```mermaid\nflowchart TD\n")
		for i, s := range p.States {
			fmt.Fprintf(&b, "    w%d[\"%s\"]\n", i+1, mermaidLiteral(fmt.Sprintf("%d. %s", s.Index, s.Label)))
			if i > 0 {
				fmt.Fprintf(&b, "    w%d -->|\"%s\"| w%d\n", i, mermaidLiteral(s.ActionSays), i+1)
			}
		}
		b.WriteString("```\n\n")
	}
	return b.String()
}

func CompactPathsMarkdown(paths []ReachabilityPath) string {
	if len(paths) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n**Checked reachability witnesses**\n\nThese selected paths establish no other reachable behavior or action availability. Complete numbered paths are in the saved record.\n\n")
	b.WriteString("| Witness | Locked wording | Original bounds | Path |\n| :-- | :-- | :-- | :-- |\n")
	for _, p := range paths {
		fmt.Fprintf(&b, "| %s | %s | %s | %d states |\n", TableLiteral(p.Name), TableLiteral(p.Says), TableLiteral(displayBounds(p.Source.Config.Constants)), len(p.States))
	}
	b.WriteByte('\n')
	return b.String()
}

func PathsSVG(paths []ReachabilityPath) (string, error) {
	if err := validateSVGText(reflect.ValueOf(paths)); err != nil {
		return "", err
	}
	var parts []string
	for _, p := range paths {
		title, err := TextSVG(p.lines())
		if err != nil {
			return "", err
		}
		var body strings.Builder
		y, width := float64(svgMargin), 0.0
		var previous svgBox
		for i, s := range p.States {
			label := fmt.Sprintf("%d. %s", s.Index, s.Label)
			if i > 0 {
				label += "\n" + s.ActionSays
			}
			t := measureSVGText(label)
			box := svgBox{x: svgNodeX, y: y + svgMargin, width: t.width + 2*svgPadding, height: t.height + 2*svgPadding}
			if i > 0 {
				writeSVGPath(&body, fmt.Sprintf("M %g %g L %g %g", box.x+svgPadding, previous.y+previous.height, box.x+svgPadding, box.y))
			}
			fmt.Fprintf(&body, `<g data-witness-index="%d">`, s.Index)
			writeSVGRect(&body, box, "#f0f6fa", "#34495e")
			writeSVGText(&body, t, box.x+svgPadding, box.y+svgPadding)
			body.WriteString(`</g>`)
			y, width, previous = box.y+box.height, max(width, box.x+box.width+svgMargin), box
		}
		path := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %g %g" font-family="monospace" font-size="14"><defs><marker id="chart-arrowhead" viewBox="0 0 10 10" refX="10" refY="5" markerWidth="10" markerHeight="10" orient="auto"><path d="M 0 0 L 10 5 L 0 10 Z" fill="#34495e"/></marker></defs><g data-witness-path="%s">%s</g></svg>`, width, y+svgMargin, svgEscape(p.Name), body.String())
		parts = append(parts, title, path)
	}
	if len(parts) == 0 {
		return "", nil
	}
	return StackSVG(parts...)
}
