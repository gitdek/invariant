package dashboard

import (
	"encoding/json/jsontext"
	"fmt"
	"html/template"
	"maps"
	"slices"
	"strings"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/statechart"
)

// Only the shared native renderer creates this markup, after the caller has
// validated the saved record. Path panels stay visible beside a poster or a
// limited correct chart, rather than living only in a folded JSON record.
func readerBugPanels(paths []statechart.BugPath) template.HTML {
	if len(paths) == 0 {
		return ""
	}
	svg, err := statechart.BugPathsSVG(paths)
	return bugPanelSection(svg, err)
}

func bugPanelSection(svg string, err error) template.HTML {
	if err != nil || svg == "" || len(svg) > statechart.MaxEvidenceBytes {
		return ""
	}
	return template.HTML(`<section><h2>Checked known-bug paths</h2><div style="overflow:auto">` + svg + `</div></section>`)
}

func proposalBugPanels(p *formalize.Proposal) template.HTML {
	if p == nil || p.Reader == nil {
		return ""
	}
	r := p.Reader
	if r.Comparison != nil {
		// Each side's paths sit under its own name: the baseline's are the
		// captured model's, never part of the candidate a person ratifies.
		return bugPanelSection(r.Comparison.BugPathsSVG())
	}
	paths := r.Chart.BugPaths()
	if r.Limitation != nil {
		paths = r.Limitation.BugPaths
	}
	if r.Display != nil {
		paths = r.Display.BugPaths
	}
	return readerBugPanels(paths)
}

// A scoped native image already includes its paths. Saved draft pages only
// link that image and still use proposalBugPanels for their inline panels.
func proposalScopedDisplay(p *formalize.Proposal) bool {
	if p == nil || p.Reader == nil {
		return false
	}
	r := p.Reader
	return r.Display != nil || r.Comparison != nil && (r.Comparison.Baseline.Display != nil || r.Comparison.Candidate.Display != nil)
}

func proposalHasBugPaths(p *formalize.Proposal) bool {
	if p == nil {
		return false
	}
	if r := p.Reader; r != nil {
		if r.Display != nil && len(r.Display.BugPaths) > 0 {
			return true
		}
		if len(r.Chart.BugPaths()) > 0 || r.Limitation != nil && len(r.Limitation.BugPaths) > 0 {
			return true
		}
		if c := r.Comparison; c != nil {
			for _, s := range []statechart.ComparisonSnapshot{c.Candidate, c.Baseline} {
				if len(s.Chart.BugPaths()) > 0 || s.Limitation != nil && len(s.Limitation.BugPaths) > 0 {
					return true
				}
			}
		}
	}
	for _, f := range p.Forks {
		for _, o := range f.Options {
			if o.Preview != nil && proposalHasBugPaths(o.Preview.Model) {
				return true
			}
		}
	}
	return false
}

// Bound the complete page too: its folded source record and inline paths may
// together exceed the budget even when each saved companion fits. Keep any
// complete fitting native image available and explain the page limitation.
func boundedBugPage(page readerPage, paths bool) readerPage {
	if !paths {
		return page
	}
	var exceeded []string
	for _, output := range []struct {
		name string
		data []byte
	}{
		{"HTML", page.html}, {"SVG", page.svg}, {"animated poster", page.poster}, {"still poster", page.still},
	} {
		if len(output.data) > statechart.MaxEvidenceBytes {
			exceeded = append(exceeded, fmt.Sprintf("%s requires %d bytes", output.name, len(output.data)))
		}
	}
	if len(exceeded) == 0 {
		return page
	}
	message := "Complete reader output unavailable: " + strings.Join(exceeded, "; ") + fmt.Sprintf("; limit %d bytes. No representation is clipped.", statechart.MaxEvidenceBytes)
	if len(page.svg) > statechart.MaxEvidenceBytes {
		page.svg = nil
	}
	page.poster, page.still, page.posters = nil, nil, nil
	p := &page.presentation
	p.Status, p.Message = "reader_output", message
	const format = "complete known-bug page output limitation v1"
	p.Fingerprint = readerHash(readerJSON([]string{p.Fingerprint, message, format}))
	base := "/reader/" + strings.TrimPrefix(p.Fingerprint, "sha256:")
	p.Page, p.SVG = base+".html", ""
	var image string
	if len(page.svg) > 0 {
		p.SVG = base + ".svg"
		image = `<p>Complete native evidence:</p><a href="` + p.SVG + `">Open SVG</a><img style="max-width:100%;height:auto" src="` + p.SVG + `" alt="Complete checked reader evidence">`
	}
	page.html = []byte(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Reader output limitation</title></head><body><main><h1>Reader output limitation</h1><p>` + template.HTMLEscapeString(message) + `</p>` + image + `</main></body></html>`)
	return page
}

// Presentation wording never replaces a retained limitation or its identity.
func readerNumber(n int) string {
	return strings.TrimSuffix(strings.TrimSuffix(counted(int64(n), "unit"), " units"), " unit")
}

func readerLimitCause(l *statechart.Limitation) string {
	size, view := readerLimitParts(l)
	return size + "; " + view
}

// readerLimitParts is a limitation's measured size against its ceiling, and
// whether the view was checked, as two clauses.
func readerLimitParts(l *statechart.Limitation) (string, string) {
	actual, limit := readerNumber(l.Actual), readerNumber(l.Limit)
	switch l.Kind {
	case "":
		return fmt.Sprintf("%s concrete states exceed the earlier %s-state ceiling", actual, limit), "view not evaluated, fresh check needed for projected states"
	case "projected_states":
		return fmt.Sprintf("%s concrete states yield %s projected states, above the %s-state ceiling", readerNumber(l.ConcreteStates), actual, limit), "view checked"
	case "concrete_states":
		return fmt.Sprintf("%s concrete states exceed the %s-state projection ceiling", actual, limit), "view not evaluated"
	default:
		view := "view not evaluated"
		if l.ViewChecked != nil && *l.ViewChecked {
			view = "view checked"
		}
		representation := strings.ReplaceAll(l.Representation, "_", " ")
		return fmt.Sprintf("%s evidence has %s %s, above the %s %s ceiling", representation, actual, l.Unit, limit, l.Unit), view
	}
}

func readerLimitMessage(l *statechart.Limitation) string {
	return "Chart unavailable: " + readerLimitCause(l) + "."
}

func readerDisplayScope(name string, s statechart.DisplayScope) string {
	var bounds []string
	for _, k := range slices.Sorted(maps.Keys(s.Bounds)) {
		bounds = append(bounds, k+" = "+s.Bounds[k])
	}
	text := name + " " + strings.Join(bounds, ", ") + ": "
	if n, ok := s.Counts["tlc_states"]; ok {
		text += counted(n, "state") + "; "
	}
	return text + "coverage " + s.Coverage
}

func readerDisplayMessage(d *statechart.Display, l *statechart.Limitation) string {
	message := d.Label() + ". " + readerDisplayScope("Original", d.Original) + ". " + readerDisplayScope("Display", d.Shown) + "."
	if l != nil {
		message += " Full chart: " + readerLimitCause(l) + "."
	}
	return message
}

// A comparison's text panels are evidence, not a drawable comparison. Both
// complete sides and the combined representation must fit before showing it.
// Every limited side is named, then any combined overflow. The combined
// measure checks only the views of sides that fit, so beside a limited side
// it says whose view that was.
func comparisonUnavailable(c *statechart.Comparison) string {
	if c == nil || c.Unavailable == nil {
		return ""
	}
	if c.Baseline.Display != nil || c.Candidate.Display != nil {
		var parts []string
		for _, side := range []struct {
			name string
			s    statechart.ComparisonSnapshot
		}{{"Baseline", c.Baseline}, {"Candidate", c.Candidate}} {
			if side.s.Display != nil {
				parts = append(parts, side.name+": "+readerDisplayMessage(side.s.Display, side.s.Limitation))
			} else if side.s.Chart != nil {
				scope := statechart.DisplayScope{Bounds: side.s.Lock.Bounds, Coverage: "complete"}
				parts = append(parts, side.name+": full chart. "+readerDisplayScope("Original", scope)+". "+readerDisplayScope("Display", scope)+".")
			} else {
				original := statechart.DisplayScope{Bounds: side.s.Lock.Bounds, Coverage: "unknown"}
				shown := statechart.DisplayScope{Bounds: side.s.Lock.Bounds, Coverage: "none"}
				limitation := ""
				if l := side.s.Limitation; l != nil {
					limitation = " " + readerLimitMessage(l)
					for _, p := range l.BugPaths {
						if p.Status == "path" {
							shown.Coverage = "selected_paths"
						}
					}
				}
				parts = append(parts, side.name+": unavailable (historical limitation). "+readerDisplayScope("Original", original)+". "+readerDisplayScope("Display", shown)+"."+limitation)
			}
		}
		return "Comparison unavailable. " + strings.Join(parts, " ")
	}
	var causes, fitting []string
	for _, side := range []struct {
		name       string
		limitation *statechart.Limitation
	}{{"baseline", c.Baseline.Limitation}, {"candidate", c.Candidate.Limitation}} {
		if side.limitation != nil {
			causes = append(causes, side.name+" "+readerLimitCause(side.limitation))
		} else {
			fitting = append(fitting, side.name)
		}
	}
	if l := c.Volume(); l != nil {
		size, view := readerLimitParts(l)
		if len(fitting) == 1 {
			view = fitting[0] + " " + view
		}
		causes = append(causes, "combined "+size+"; "+view)
	}
	return "Comparison unavailable: " + strings.Join(causes, "; ") + "."
}

// JSON remains complete, but source text reads literally inside escaped HTML.
// In particular, a name containing < or & must not appear as a JSON escape.
func readerRecord(v any) string {
	var b strings.Builder
	// These are the options json.Indent lays a value out with, into a buffer
	// twice its size. A record can hold every source of a draft several
	// times, so it's laid out straight into b instead, from the compact
	// encoding where the encoder wrote it (#979).
	err := withJSON(v, false, func(compact []byte) error {
		return jsontext.NewEncoder(&b, jsontext.Multiline(true), jsontext.WithIndent("  "),
			jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true),
			jsontext.PreserveRawStrings(true)).WriteValue(compact)
	})
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(b.String(), "\n")
}

type readerDetails struct {
	Notes  []string
	Record string
}

func (d readerDetails) fingerprint() string {
	return readerHash(readerJSON(struct {
		Notes        []string
		RecordSHA256 string
	}{d.Notes, readerTextHash(d.Record)}))
}

type readerComparisonPresentation struct {
	Message string
	Details readerDetails
}

func proposalDetails(e comparisonEvidence) readerDetails {
	d := readerDetails{Record: readerRecord(e.Proposal)}
	if p := e.Proposal; p != nil && p.Reader != nil && p.Reader.Comparison != nil {
		c := p.Reader.Comparison
		d.Notes = append(comparisonSources(c), c.Qualifications()...)
	}
	return d
}

func comparisonSources(c *statechart.Comparison) []string {
	notes := []string{comparisonPageSummary(c),
		"Baseline source identity: " + readerRecord(c.BaselineIdentity),
		"Candidate source identity: " + readerRecord(c.CandidateIdentity),
		"Baseline checking scope: " + readerRecord(c.Baseline.Lock.Bounds),
		"Candidate checking scope: " + readerRecord(c.Candidate.Lock.Bounds)}
	for _, side := range []struct {
		name     string
		snapshot statechart.ComparisonSnapshot
	}{{"Baseline", c.Baseline}, {"Candidate", c.Candidate}} {
		if chart := side.snapshot.Chart; chart != nil {
			notes = append(notes, side.name+" source, configuration and tools: "+readerRecord(chart.Report.Source),
				side.name+" counts: "+readerRecord(chart.Report.Counts))
		} else if limitation := side.snapshot.Limitation; limitation != nil {
			notes = append(notes, side.name+" retained limitation: "+readerRecord(limitation))
		}
	}
	return notes
}
