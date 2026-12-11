package statechart_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/tlc"
)

func TestCompactDisplay1005EscapesEachWitnessScope(t *testing.T) {
	p := statechart.ReachabilityPath{Name: "Reached | <target>\n`literal`", Says: "Keep <words> & | `quotes`.\nNext line.",
		Source: statechart.Source{Config: tlc.Config{Constants: map[string]string{"Original": `"<one>|two"`}}},
		States: []statechart.BugState{{Index: 1, Label: "First"}, {Index: 2, Label: "Last"}}}
	d := &statechart.Display{Mode: "paths_only", Paths: []statechart.ReachabilityPath{p},
		Original: statechart.DisplayScope{Bounds: p.Source.Config.Constants, Coverage: "complete"},
		Shown:    statechart.DisplayScope{Bounds: p.Source.Config.Constants, Coverage: "selected_paths"}}
	before, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	compact := d.CompactMarkdown()
	row := "| " + statechart.TableLiteral(p.Name) + " | " + statechart.TableLiteral(p.Says) + " | " + statechart.TableLiteral(`Original = "<one>|two"`) + " | 2 states |"
	if strings.Count(compact, row) != 1 || strings.Contains(compact, "flowchart TD") || !strings.Contains(compact, "Complete numbered paths are in the saved record") {
		t.Fatalf("compact witness lost literal row or saved-path context: %s", compact)
	}
	full := d.Markdown()
	if !strings.Contains(full, "flowchart TD") || !strings.Contains(full, "1#46; First") || !strings.Contains(full, "2#46; Last") {
		t.Fatal("full witness lost numbered occurrences", full)
	}
	svg, err := d.SVG()
	if err != nil || strings.Count(svg, "data-witness-index=") != 2 {
		t.Fatal("native witness lost occurrences", err)
	}
	after, err := json.Marshal(d)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("rendering changed witness evidence", err)
	}
	if statechart.CompactPathsMarkdown(nil) != "" {
		t.Fatal("empty witness selection gained a table")
	}
}
