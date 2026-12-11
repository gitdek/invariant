package factory

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/tlc"
)

// Exercise the complete comment composer, including its marker and closing,
// with rendering fixtures large enough to overflow before witness compaction.
func TestCompactWitnessComments1005FitAndKeepEveryWitness(t *testing.T) {
	display := func(prefix string) *statechart.Display {
		d := &statechart.Display{Mode: "paths_only", Reason: "The complete projected chart exceeds its limit.",
			Original: statechart.DisplayScope{Bounds: map[string]string{"Limit": "501"}, Counts: map[string]int64{"tlc_states": 502}, Coverage: "complete"},
			Shown:    statechart.DisplayScope{Bounds: map[string]string{"Limit": "501"}, Coverage: "selected_paths"},
			Source:   statechart.Source{Module: "Witness1005", Config: tlc.Config{Specification: "Spec", Constants: map[string]string{"Limit": "501"}}}}
		for i := range 32 {
			p := statechart.ReachabilityPath{Name: fmt.Sprintf("%sWitness%02d", prefix, i), Says: "Reach <done> | safely & literally.\nKeep `these` words.", Source: d.Source,
				Trace: &tlc.TraceFile{Module: d.Source.Module}}
			for j := range 300 {
				p.States = append(p.States, statechart.BugState{Index: j + 1, Label: "Repeated reader state with a long explanatory label", Action: "Advance", ActionSays: "Advance to the next numbered occurrence"})
				p.Trace.States = append(p.Trace.States, tlc.TraceState{Index: j + 1, Action: "Advance", TLA: map[string]string{"n": fmt.Sprint(j)}})
			}
			d.Paths = append(d.Paths, p)
		}
		return d
	}
	base, candidate := display("Baseline"), display("Candidate")
	lock := project.Lock{Bounds: candidate.Original.Bounds, Statements: []project.Statement{{Name: "Spec", Kind: project.Spec, Says: "Advance within the original bounds."}}}
	p := &formalize.Proposal{Draft: formalize.Draft{Name: "Many checked witnesses", Module: "Witness1005", Bounds: lock.Bounds, Statements: lock.Statements},
		Hash: "sha256:" + strings.Repeat("a", 64), Reader: &formalize.Reader{Version: 1, Display: candidate}}
	comparison := &statechart.Comparison{Version: 1,
		Baseline:    statechart.ComparisonSnapshot{Name: "Captured baseline", Lock: lock, Display: base},
		Candidate:   statechart.ComparisonSnapshot{Name: "Proposed candidate", Lock: lock, Display: candidate},
		Unavailable: &statechart.ComparisonUnavailable{Code: "too_large", Message: "No full graphs; no behavioral delta is established."}}
	const link = "https://example.test/draft/owner/repo/1005/commit/digest"
	const evidence = "\nComplete checked evidence: [saved record](" + link + ").\n"
	for _, compared := range []bool{false, true} {
		p.Reader.Comparison = nil
		paths := candidate.Paths
		full := candidate.Markdown()
		if compared {
			p.Reader.Comparison = comparison
			paths = append(append([]statechart.ReachabilityPath{}, base.Paths...), candidate.Paths...)
			full = comparison.Markdown()
		}
		before, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if len(full) <= maxComment || strings.Count(full, "flowchart TD") != len(paths) || !strings.Contains(full, "300#46;") {
			t.Fatal("fixture must retain every complete long path and exceed the comment limit")
		}
		m := Marker{Kind: KindProposal, Proposal: p, ProposalRef: review911Reference}
		body := proposalCommentWithEvidence(p, nil, m, evidence)
		if len(body) > maxComment || !completeComment(body, m) {
			t.Fatalf("comparison=%t: compact witness comment is %d bytes (limit %d)", compared, len(body), maxComment)
		}
		visible := readerCommentWithEvidence(p, evidence)
		if strings.Contains(visible, "flowchart TD") || strings.Contains(visible, "Repeated reader state") {
			t.Fatal("compact witness report still expands the numbered paths")
		}
		for _, path := range paths {
			if strings.Count(visible, "| "+path.Name+" |") != 1 {
				t.Errorf("witness %s must have exactly one compact row", path.Name)
			}
		}
		for _, want := range []string{statechart.TableLiteral(candidate.Paths[0].Says), "300 states", "Limit = 501", "selected", "saved record"} {
			if !strings.Contains(visible, want) {
				t.Errorf("compact report omits %q", want)
			}
		}
		if compared {
			at := strings.Index(visible, "Candidate: Proposed candidate")
			if at < 0 || !strings.Contains(visible[:at], "| BaselineWitness00 |") || !strings.Contains(visible[at:], "| CandidateWitness00 |") {
				t.Fatal("comparison witness rows lost their side's heading")
			}
		}
		for _, want := range []string{link, "/invariant ratify aaaaaaaaaaaa", "/invariant revise", lock.Statements[0].Says} {
			if !strings.Contains(body, want) {
				t.Errorf("complete comment omits %q", want)
			}
		}
		after, err := json.Marshal(p)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatal("compaction changed retained evidence", err)
		}
		if got := readerCommentWithEvidence(p, ""); !strings.Contains(got, full) {
			t.Fatal("inline report lost complete witness paths")
		}
	}
}
