package statechart

import (
	"cmp"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"
)

// SVG renders the complete checked ordinary chart and its report as standalone
// SVG. It performs no I/O and never mutates the receiver, including its maps.
// Callers own evidence checking and must not mutate the result during a call.
// Invalid structure or unrepresentable text returns an error and no SVG.
func (c *Result) SVG() (string, error) {
	return c.svg(nil)
}

func (c *Result) svg(marks *comparisonSVG) (string, error) {
	if err := validateSVG(c); err != nil {
		return "", err
	}
	data, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("statechart SVG: cannot preserve result: %w", err)
	}
	// JSON would replace invalid UTF-8 and escape XML-forbidden controls. Check
	// original strings, including map keys and metadata-only temporal values.
	if err := validateSVGText(reflect.ValueOf(*c)); err != nil {
		return "", err
	}
	l := layoutSVG(c)
	heading := svgHeading
	if marks != nil {
		if marks.side == "candidate" {
			heading = "Candidate: " + marks.name + "\nComplete new chart; green additions and amber changes."
		} else {
			heading = "Baseline: " + marks.name + "\nComplete captured chart; red dashed removals and amber changes."
		}
		l.width = max(l.width, measureSVGText(heading).width+2*svgMargin)
	}
	l.layoutReport(svgReport(c, l.index, l.number))
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" role="img" aria-labelledby="chart-title" aria-describedby="chart-description" viewBox="0 0 %g %g" width="%g" height="%g" font-family="monospace" font-size="14" fill="#17212b">`, l.width, l.height, l.width, l.height)
	b.WriteString(`<title id="chart-title">Bounded reader statechart</title><desc id="chart-description">Every checked chart state, initial and visible directed arrow, followed by bounds, rule wording, state qualifications, hidden occurrences, independent counts, provenance and temporal trace facts. This bounded model view adds no proof claim.</desc>`)
	b.WriteString(`<metadata id="statechart-data">`)
	b.WriteString(svgEscape(string(data)))
	b.WriteString(`</metadata><defs><marker id="chart-arrowhead" viewBox="0 0 10 10" refX="10" refY="5" markerWidth="10" markerHeight="10" markerUnits="userSpaceOnUse" orient="auto"><path d="M 0 0 L 10 5 L 0 10 Z" fill="#34495e"/></marker></defs>`)
	fmt.Fprintf(&b, `<rect x="0" y="0" width="%g" height="%g" fill="#ffffff"/>`, l.width, l.height)
	writeSVGText(&b, measureSVGText(heading), svgMargin, svgMargin)
	for i, a := range c.Arrows {
		route := l.arrows[i]
		attrs, color := marks.annotation("", arrowID(a))
		fmt.Fprintf(&b, `<g id="arrow-%d" data-from="%s" data-to="%s" data-label="%s"%s><title>%s</title>`, i+1, svgEscape(a.From), svgEscape(a.To), svgEscape(a.Label), attrs, svgEscape(a.Label))
		fmt.Fprintf(&b, `<desc>State %d to state %d; %s.</desc>`, l.number[l.index[a.From]], l.number[l.index[a.To]], svgCount(a.Count, "concrete step occurrence"))
		writeSVGColoredPath(&b, route.path, color)
		fmt.Fprintf(&b, `<circle cx="%g" cy="%g" r="3" fill="%s"/>`, route.fromX, route.fromY, color)
		writeSVGRect(&b, route.label, "#ffffff", "none")
		writeSVGText(&b, route.text, route.label.x+svgPadding/2, route.label.y+svgPadding/2)
		b.WriteString(`</g>`)
	}
	for i, s := range c.States {
		n := l.nodes[i]
		attrs, color := marks.annotation(s.ID, arrowIdentity{})
		fmt.Fprintf(&b, `<g id="state-%d" data-state-id="%s"%s><title>%s</title>`, i+1, svgEscape(s.ID), attrs, svgEscape(s.Label))
		fill := "#f0f6fa"
		if len(s.ViolatedRules) > 0 {
			fill = "#fff0e8"
		}
		writeSVGRect(&b, n.svgBox, fill, color)
		writeSVGText(&b, n.text, n.x+svgPadding, math.FMA(n.height-n.text.height, 0.5, n.y))
		b.WriteString(`</g>`)
	}
	for i, id := range c.Initial {
		n := l.nodes[l.index[id]]
		y := math.FMA(n.height, 0.5, n.y)
		fmt.Fprintf(&b, `<g id="initial-%d" data-initial="%s"><title>Initial state %d</title>`, i+1, svgEscape(id), l.number[l.index[id]])
		fmt.Fprintf(&b, `<circle cx="40" cy="%g" r="5" fill="#34495e"/>`, y)
		writeSVGPath(&b, fmt.Sprintf("M 40 %g L %g %g", y, n.x, y))
		writeSVGText(&b, measureSVGText("Initial"), 8, y-svgLineHeight-svgPadding/2)
		b.WriteString(`</g>`)
	}
	b.WriteString(`<g id="chart-report">`)
	for _, t := range l.report {
		writeSVGText(&b, t.text, t.x, t.y)
	}
	b.WriteString(`</g></svg>`)
	if len(c.Report.BugPaths) > 0 {
		paths, err := BugPathsSVG(c.Report.BugPaths)
		if err != nil {
			return "", err
		}
		return StackSVG(b.String(), paths)
	}
	return b.String(), nil
}

func svgEscape(s string) string {
	var b strings.Builder
	// All dynamic strings have already been checked for XML 1.0 characters.
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func writeSVGText(b *strings.Builder, t svgText, x, y float64) {
	b.WriteString(`<text xml:space="preserve">`)
	for i, line := range t.lines {
		if i > 0 {
			b.WriteString("&#xA;")
		}
		fmt.Fprintf(b, `<tspan x="%g" y="%g">%s</tspan>`, x, math.FMA(float64(i), svgLineHeight, y+svgFontSize), svgEscape(line))
	}
	b.WriteString(`</text>`)
}

func writeSVGRect(b *strings.Builder, r svgBox, fill, stroke string) {
	fmt.Fprintf(b, `<rect x="%g" y="%g" width="%g" height="%g" rx="4" fill="%s" stroke="%s" stroke-width="2"/>`, r.x, r.y, r.width, r.height, fill, stroke)
}

func writeSVGPath(b *strings.Builder, d string) {
	writeSVGColoredPath(b, d, "#34495e")
}

func writeSVGColoredPath(b *strings.Builder, d, color string) {
	fmt.Fprintf(b, `<path d="%s" fill="none" stroke="%s" stroke-width="2" stroke-linejoin="round" marker-end="url(#chart-arrowhead)"/>`, d, color)
}

func validateSVG(c *Result) error {
	bad := func(s string) error { return fmt.Errorf("statechart SVG: %s", s) }
	if c == nil {
		return bad("nil result")
	}
	if c.Version != 1 {
		return bad("unsupported result version")
	}
	if len(c.States) == 0 || len(c.States) > MaxStates || len(c.Initial) == 0 {
		return bad("requires states within supported capacity and at least one initial")
	}
	states := map[string]bool{}
	owners := map[string]string{}
	initialMembers := map[string]bool{}
	for _, s := range c.States {
		if strings.TrimSpace(s.ID) == "" || strings.TrimSpace(s.Label) == "" || states[s.ID] || len(s.Members) == 0 {
			return bad("empty or duplicate state identity, label or membership")
		}
		states[s.ID] = true
		for _, id := range s.Members {
			if strings.TrimSpace(id) == "" || owners[id] != "" {
				return bad("empty or repeated concrete state membership")
			}
			owners[id] = s.ID
		}
		for _, id := range s.InitialMembers {
			if owners[id] != s.ID || initialMembers[id] {
				return bad("unknown or repeated initial member")
			}
			initialMembers[id] = true
		}
	}
	if len(owners) > MaxConcreteStates {
		return bad("concrete membership exceeds supported capacity")
	}
	initial := map[string]bool{}
	for _, id := range c.Initial {
		if !states[id] || initial[id] {
			return bad("unknown or duplicate initial state")
		}
		initial[id] = true
	}
	for _, s := range c.States {
		if initial[s.ID] != (len(s.InitialMembers) > 0) {
			return bad("initial states disagree with concrete initial membership")
		}
	}
	type key struct{ from, label, to string }
	seen := map[key]bool{}
	counts := [2]int64{}
	for group, arrows := range [][]Arrow{c.Arrows, c.Report.Hidden} {
		for _, a := range arrows {
			k := key{a.From, a.Label, a.To}
			if !states[a.From] || !states[a.To] || strings.TrimSpace(a.Label) == "" || seen[k] {
				return bad("unknown arrow endpoint, empty label or duplicate arrow bucket")
			}
			seen[k] = true
			if a.Count <= 0 || a.Count != len(a.Members) || (len(a.HidingRules) > 0) != (group == 1) {
				return bad("arrow count, membership or hiding rules disagree")
			}
			for _, step := range a.Members {
				if owners[step.From] != a.From || owners[step.To] != a.To || strings.TrimSpace(step.Action) == "" {
					return bad("arrow occurrence disagrees with chart membership")
				}
			}
			counts[group] += int64(a.Count)
		}
	}
	if err := validateHiding(c, c.Report.Hidden); err != nil {
		return fmt.Errorf("statechart SVG: %w", err)
	}
	want := map[string]int64{
		"chart_states": int64(len(c.States)), "chart_arrows": int64(len(c.Arrows)),
		"chart_arrows_before_hiding": int64(len(seen)), "tlc_states": int64(len(owners)),
		"tlc_initial_states": int64(len(initialMembers)), "shown_steps": counts[0],
		"hidden_steps": counts[1], "tlc_steps": counts[0] + counts[1],
	}
	for _, name := range slices.Sorted(maps.Keys(want)) {
		n, ok := c.Report.Counts[name]
		if !ok || n != want[name] {
			return bad("report count disagrees with chart: " + name)
		}
	}
	if c.Report.Counts["tlc_generated_states"] < want["tlc_steps"]+want["tlc_initial_states"] {
		return bad("inconsistent generated state count")
	}
	if c.Report.ArrowTarget != ArrowTarget || c.Report.OverArrowTarget != (len(c.Arrows) > c.Report.ArrowTarget) {
		return bad("inconsistent advisory arrow target")
	}
	return nil
}

// Result's dynamic values come from JSON-decoded temporal traces. Marshal has
// already rejected cycles and non-JSON numbers; pointers in those values are
// not part of a computed Result. Reflection also checks metadata-only strings.
func validateSVGText(v reflect.Value) error {
	switch v.Kind() {
	case reflect.String:
		s := v.String()
		if !utf8.ValidString(s) {
			return fmt.Errorf("statechart SVG: text is not UTF-8")
		}
		for _, r := range s {
			if r != '\t' && r != '\n' && r != '\r' && (r < 0x20 || r == 0xfffe || r == 0xffff) {
				return fmt.Errorf("statechart SVG: XML 1.0 cannot represent U+%04X", r)
			}
		}
	case reflect.Interface:
		if !v.IsNil() {
			return validateSVGText(v.Elem())
		}
	case reflect.Struct:
		for i := range v.NumField() {
			field := v.Field(i)
			if (v.Type() == reflect.TypeFor[BugCheck]() || v.Type() == reflect.TypeFor[ReachabilityPath]()) && v.Type().Field(i).Name == "Trace" {
				if field.IsNil() {
					continue
				}
				field = field.Elem()
			}
			if err := validateSVGText(field); err != nil {
				return err
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			if err := validateSVGText(v.Index(i)); err != nil {
				return err
			}
		}
	case reflect.Map:
		it := v.MapRange()
		for it.Next() {
			if err := validateSVGText(it.Key()); err != nil {
				return err
			}
			if err := validateSVGText(it.Value()); err != nil {
				return err
			}
		}
	case reflect.Pointer:
		return fmt.Errorf("statechart SVG: temporal values must be JSON data")
	}
	return nil
}

// svgReport lists states and arrows in the drawing's reading order, with the
// numbers the drawing shows. index and number are the layout's: each state's
// position in c.States and its reading number by that position.
func svgReport(c *Result, index map[string]int, number []int) []string {
	r := c.Report
	out := []string{
		"Bounded model report",
		"This chart describes the complete explored model within the supplied bounds. It adds no proof claim.",
		"State violations are invariant facts; temporal violations remain trace facts, not state qualifications.",
		"Unavailable actions occur elsewhere in the graph but at no member of that state, before hiding.",
		fmt.Sprintf("Visible arrows: %d. Advisory target: %d. Over advisory target: %t. All arrows are drawn.", len(c.Arrows), r.ArrowTarget, r.OverArrowTarget),
		"Checked bounds (configuration constants)",
	}
	if len(r.Source.Config.Constants) == 0 {
		out = append(out, "No constants supplied.")
	}
	for _, name := range slices.Sorted(maps.Keys(r.Source.Config.Constants)) {
		out = append(out, name+" = "+r.Source.Config.Constants[name])
	}
	if c.Preview.IsZero() {
		out = append(out, "Locked rules (verbatim wording)")
	} else {
		out = append(out, c.Preview.Description(), "Candidate rules (verbatim wording)")
		for _, fork := range slices.Sorted(maps.Keys(c.Preview.Choices)) {
			out = append(out, "Previously authorized choice: "+fork+" = "+c.Preview.Choices[fork])
		}
	}
	for _, rule := range r.Rules {
		out = append(out, rule.Name+" ("+rule.Kind+")", rule.Says, "SHA-256: "+rule.SHA256)
		if rule.Expect != "" {
			out = append(out, "Expected violation: "+rule.Expect)
		}
	}
	states := make([]State, len(c.States))
	for i, s := range c.States {
		states[number[i]-1] = s
	}
	// Validation has already checked that every arrow joins two chart states.
	reading := func(id string) int { return number[index[id]] }
	out = append(out, "State qualifications")
	for i, s := range states {
		out = append(out, fmt.Sprintf("State %d: ", i+1)+s.Label,
			"Concrete members: "+svgList(s.Members), "Initial members: "+svgList(s.InitialMembers),
			"Violated invariant rules: "+svgList(s.ViolatedRules), "Unavailable model actions: "+svgList(s.UnavailableActions))
	}
	for group, arrows := range [][]Arrow{c.Arrows, r.Hidden} {
		name := "Visible"
		if group == 1 {
			name = "Hidden"
		}
		out = append(out, name+" arrow occurrences (duplicates retained)")
		if len(arrows) == 0 {
			out = append(out, "None.")
		}
		// Stable: arrows between the same two states keep their result order.
		arrows = slices.Clone(arrows)
		slices.SortStableFunc(arrows, func(a, b Arrow) int {
			return cmp.Or(cmp.Compare(reading(a.From), reading(b.From)), cmp.Compare(reading(a.To), reading(b.To)))
		})
		for i, a := range arrows {
			out = append(out, fmt.Sprintf("%s arrow %d: state %d -> state %d; %s", name, i+1, reading(a.From), reading(a.To), svgCount(a.Count, "concrete occurrence")), a.Label)
			if group == 1 {
				out = append(out, "Hiding view rules: "+svgList(a.HidingRules))
			}
			for j, step := range a.Members {
				out = append(out, fmt.Sprintf("Occurrence %d: ", j+1)+step.From+" -- "+step.Action+" --> "+step.To)
			}
		}
	}
	out = append(out, "Independent counts and their meanings")
	keys := map[string]bool{}
	for k := range r.Counts {
		keys[k] = true
	}
	for k := range r.CountMeanings {
		keys[k] = true
	}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		value := "not supplied"
		if n, ok := r.Counts[k]; ok {
			value = fmt.Sprint(n)
		}
		out = append(out, k+" = "+value, r.CountMeanings[k])
	}
	out = append(out, "Provenance", "Module: "+r.Source.Module, "TLC: "+r.Source.TLC,
		"Specification: "+r.Source.Config.Specification,
		"Graph-run invariant checks: "+svgList(r.Source.Config.Invariants),
		"Graph-run temporal property checks: "+svgList(r.Source.Config.Properties),
		"Java image: "+r.Source.Tool.Image, "TLC jar SHA-256: "+r.Source.Tool.JarSHA256,
		"Temporal counterexamples (trace facts only)")
	if len(r.Temporal) == 0 {
		out = append(out, "No temporal counterexamples supplied.")
	}
	for i, trace := range r.Temporal {
		out = append(out, fmt.Sprintf("Trace %d; check: ", i+1)+trace.Check,
			"Violated property: "+trace.Violated, "Module: "+trace.Module, "TLC: "+trace.TLC,
			fmt.Sprintf("Loop back to trace state: %d (0 means none). Stutters at the last state: %t.", trace.Loop, trace.Stutters))
		for _, s := range trace.States {
			out = append(out, fmt.Sprintf("Trace state %d; action: ", s.Index)+s.Action, "Changed variables: "+svgList(s.Changed))
			for _, k := range slices.Sorted(maps.Keys(s.TLA)) {
				out = append(out, k+" = "+s.TLA[k])
			}
			// The enclosing result has already been marshaled successfully.
			data, _ := json.Marshal(s.Vars)
			out = append(out, "Trace values (JSON): "+string(data))
		}
	}
	return out
}

func svgList(values []string) string {
	if len(values) == 0 {
		return "none"
	}
	return strings.Join(values, ", ")
}

func svgCount(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

type comparisonSVG struct {
	side   string
	name   string
	states map[string]string
	arrows map[arrowIdentity]string
}

func (m *comparisonSVG) annotation(state string, arrow arrowIdentity) (string, string) {
	if m == nil {
		return "", "#34495e"
	}
	change := m.arrows[arrow]
	if state != "" {
		change = m.states[state]
	}
	attrs := ` data-comparison-side="` + m.side + `"`
	color := "#34495e"
	if change != "" {
		attrs += ` data-change="` + change + `"`
	}
	switch change {
	case "added":
		color = "#18743b"
	case "removed":
		color = "#b42318"
		attrs += ` stroke-dasharray="8 5"`
	case "changed":
		color = "#825600"
	}
	return attrs, color
}

func (c *Comparison) SVG() (string, error) {
	if err := c.Validate(); err != nil {
		return "", err
	}
	return c.svg()
}

func (c *Comparison) svg() (string, error) {
	report, err := TextSVG(c.reportLines())
	if err != nil {
		return "", err
	}
	parts := []string{report}
	if c.Volume() != nil {
		paths, err := c.BugPathsSVG()
		if err != nil {
			return "", err
		}
		if paths != "" {
			return StackSVG(report, paths)
		}
		return report, nil
	}
	for i, s := range []ComparisonSnapshot{c.Candidate, c.Baseline} {
		if s.Display != nil {
			svg, err := s.Display.SVG()
			if err != nil {
				return "", err
			}
			if svg != "" {
				parts = append(parts, svg)
			}
			continue
		}
		if s.Chart == nil {
			if s.Limitation != nil && len(s.Limitation.BugPaths) > 0 {
				svg, err := s.Limitation.SVG()
				if err != nil {
					return "", err
				}
				parts = append(parts, svg)
			}
			continue
		}
		m := &comparisonSVG{side: "candidate", name: s.Name, states: map[string]string{}, arrows: map[arrowIdentity]string{}}
		states, arrows, change := c.Visible.AddedStates, c.Visible.AddedArrows, "added"
		if i == 1 {
			m.side = "baseline"
			states, arrows, change = c.Visible.RemovedStates, c.Visible.RemovedArrows, "removed"
		}
		for _, s := range states {
			m.states[s.ID] = change
		}
		for _, a := range arrows {
			m.arrows[arrowID(a)] = change
		}
		for _, s := range c.Visible.ChangedStates {
			m.states[s.After.ID] = "changed"
		}
		for _, a := range c.Visible.ChangedArrows {
			m.arrows[arrowID(a.After)] = "changed"
		}
		svg, err := s.Chart.svg(m)
		if err != nil {
			return "", err
		}
		parts = append(parts, svg)
	}
	return StackSVG(parts...)
}

// TextSVG uses the native renderer's literal text layout for provenance and
// qualifications shared by comparison and receipt presentations.
func TextSVG(lines []string) (string, error) {
	if err := validateSVGText(reflect.ValueOf(lines)); err != nil {
		return "", err
	}
	l := svgLayout{}
	l.layoutReport(lines)
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %g %g" width="%g" height="%g" font-family="monospace" font-size="14" fill="#17212b">`, l.width, l.height, l.width, l.height)
	fmt.Fprintf(&b, `<rect width="%g" height="%g" fill="#ffffff"/>`, l.width, l.height)
	for _, t := range l.report {
		writeSVGText(&b, t.text, t.x, t.y)
	}
	b.WriteString(`</svg>`)
	return b.String(), nil
}

// StackSVG composes native documents without scripts, external references or
// duplicate IDs. Only documents generated by this package belong here.
func StackSVG(parts ...string) (string, error) {
	var body strings.Builder
	width, height := 0.0, 0.0
	for i, part := range parts {
		d := xml.NewDecoder(strings.NewReader(part))
		tok, err := d.Token()
		if err != nil {
			return "", err
		}
		root, ok := tok.(xml.StartElement)
		if !ok || root.Name.Local != "svg" {
			return "", fmt.Errorf("expected native SVG root")
		}
		w, h := 0.0, 0.0
		for _, a := range root.Attr {
			if a.Name.Local == "viewBox" {
				if _, err := fmt.Sscanf(a.Value, "0 0 %f %f", &w, &h); err != nil {
					return "", err
				}
			}
		}
		if w <= 0 || h <= 0 {
			return "", fmt.Errorf("invalid native SVG dimensions")
		}
		// Decode and re-encode so only ID attributes and local references change.
		var content strings.Builder
		e := xml.NewEncoder(&content)
		prefix := fmt.Sprintf("panel%d-", i)
		depth := 0
		for {
			t, err := d.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				return "", err
			}
			if el, ok := t.(xml.StartElement); ok {
				depth++
				// The enclosing native root supplies SVG's namespace. Removing
				// repeated declarations also makes nested compositions valid XML.
				el.Name.Space = ""
				attrs := el.Attr[:0]
				for _, a := range el.Attr {
					if a.Name.Local != "xmlns" && a.Name.Space != "xmlns" {
						attrs = append(attrs, a)
					}
				}
				el.Attr = attrs
				for j, a := range el.Attr {
					switch a.Name.Local {
					case "id", "aria-labelledby", "aria-describedby":
						el.Attr[j].Value = prefix + a.Value
					case "marker-end":
						el.Attr[j].Value = strings.ReplaceAll(a.Value, "url(#", "url(#"+prefix)
					}
				}
				t = el
			}
			if end, ok := t.(xml.EndElement); ok {
				if depth == 0 {
					break
				}
				depth--
				end.Name.Space = ""
				t = end
			}
			if err := e.EncodeToken(t); err != nil {
				return "", err
			}
		}
		if err := e.Flush(); err != nil {
			return "", err
		}
		fmt.Fprintf(&body, `<g transform="translate(0 %g)">%s</g>`, height, content.String())
		width = max(width, w)
		height += h
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" role="img" viewBox="0 0 %g %g" width="%g" height="%g" font-family="monospace" font-size="14" fill="#17212b">%s</svg>`, width, height, width, height, body.String()), nil
}
