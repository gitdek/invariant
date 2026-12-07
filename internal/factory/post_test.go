package factory

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"html"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/verify"
)

// A legacy post without a reader or mistake record stays under GitHub's
// limit: the marker is gzipped, and a long post drops its collapsed detail.
func TestPostsFitInAComment(t *testing.T) {
	model := strings.Repeat("Next == \\/ Write(p) \\/ Ship \\/ ShipFail\n", 3000) // about 130 KB of TLA+
	m := Marker{Kind: KindProposal, Proposal: &formalize.Proposal{Hash: "sha256:abc", Draft: formalize.Draft{Name: "big"}, ModuleText: model}}
	body := "Here's what I propose.\n\n<details>\n<summary>What changes, in TLA+</summary>\n\n```tla\n" + model + "```\n\n</details>\n\nTo ratify exactly this, comment `/invariant ratify abc`."
	out := post("proposal for ratification", body, m)
	if len(out) > maxComment {
		t.Fatalf("the post is %d characters", len(out))
	}
	if strings.Contains(out, "<details>") || !strings.Contains(out, "To ratify exactly this") || !strings.Contains(out, "GitHub limits") {
		t.Errorf("the post didn't drop its detail and keep the rest:\n%s", out[:min(len(out), 400)])
	}
	got, ok := DecodeMarker(out)
	if !ok || got.Proposal == nil || got.Proposal.ModuleText != model {
		t.Fatal("the marker didn't survive")
	}
	m.Proposal.Mistakes = []formalize.Mistake{{Says: "A listed mistake.", Reason: "No bug planted for this case."}}
	body += mistakeComment(m.Proposal)
	out = post("proposal for ratification", body, m)
	if completeComment(out, m) || !strings.Contains(out, body) {
		t.Fatal("adding a mistake record allowed an oversized decision to be clipped")
	}
}

func TestMistakeCommentPreservesLiteralRows(t *testing.T) {
	p := &formalize.Proposal{Draft: formalize.Draft{Mistakes: []formalize.Mistake{
		{Says: "  Skip `Cap` | after\n\tthe check & retry.  ", Bugs: []string{"PutWhenFull", "PutOnRetry"}},
		{Says: "Follow [this](https://example.invalid) <script> &lt;now&gt;.", Reason: "No handoff <!-- hidden -->\n  is modeled."},
	}}}
	body := mistakeComment(p)
	lines := strings.Split(body, "\n")
	for _, m := range p.Mistakes {
		found := false
		for _, line := range lines {
			if !strings.HasPrefix(line, "| "+tableLiteral(m.Says)+" | ") {
				continue
			}
			found = true
			decoded := html.UnescapeString(line)
			if !strings.Contains(decoded, m.Says) || !strings.Contains(decoded, m.Reason) {
				t.Errorf("literal wording changed: %s", line)
			}
			for _, bug := range m.Bugs {
				if !strings.Contains(decoded, bug) {
					t.Errorf("row lost bug %s", bug)
				}
			}
		}
		if !found {
			t.Errorf("missing row for %q", m.Says)
		}
	}
	for _, active := range []string{"<script>", "<!-- hidden -->", "[this](https://example.invalid)", "`Cap`", "&lt;now&gt;"} {
		if strings.Contains(body, active) {
			t.Errorf("literal text became markup: %s", active)
		}
	}
	p.Mistakes = nil
	if got := mistakeComment(p); got != "" {
		t.Errorf("legacy proposal gained a mistake section: %s", got)
	}
}

func TestOversizedMistakesRefuseAmendmentsAndOptions(t *testing.T) {
	base := bufferProposal(t)
	checkedBufferReader(t, base)
	p := *base
	p.Mistakes = []formalize.Mistake{{Says: "A mistake at the handoff.", Reason: strings.Repeat("The complete omission reason. ", maxComment/16)}}
	amend := p
	amend.Target = &formalize.Target{Dir: "examples/buffer", Previous: "#1", Amends: base.Hash, Manifest: base.Manifest()}
	forks := []formalize.Fork{{ID: "F1", Question: "When to hand off?", Options: []formalize.Option{
		{ID: "A", Says: "Keep the buffer.", Preview: &formalize.Preview{Fork: "F1", Option: "A", Model: &p}},
		{ID: "B", Says: "Hand off now.", Preview: &formalize.Preview{Fork: "F1", Option: "B", Model: base}},
	}}}
	question := &formalize.Proposal{Draft: formalize.Draft{Forks: forks}}
	for _, compact := range []bool{false, true} {
		am := Marker{Kind: KindProposal, Proposal: &amend}
		fm := Marker{Kind: KindForks, Proposal: question, Forks: forks}
		evidence := ""
		if compact {
			am.ProposalRef, fm.ProposalRef = review911Reference, review911Reference
			evidence = review911Evidence
		}
		optionBody := forksComment(forks, fm)
		if compact {
			optionBody = compactForksComment(forks, fm, evidence)
		}
		for _, post := range []struct {
			body   string
			marker Marker
		}{
			{amendmentCommentWithEvidence(&amend, nil, nil, am, evidence), am},
			{optionBody, fm},
		} {
			if completeComment(post.body, post.marker) || !strings.Contains(post.body, tableLiteral(p.Mistakes[0].Reason)) {
				t.Errorf("compact=%v kind=%s: oversized omission was clipped or publishable", compact, post.marker.Kind)
			}
		}
	}
}

// Markers from before they were gzipped still read, and a marker that
// would unzip to something huge doesn't.
func TestMarkersOldAndHostile(t *testing.T) {
	old := "<!-- invariant:" + base64.StdEncoding.EncodeToString([]byte(`{"kind":"pr","pr":7}`)) + " -->"
	if m, ok := DecodeMarker("◉ **Invariant** · pull request\n\n" + old); !ok || m.Kind != KindPR || m.PR != 7 {
		t.Errorf("an old marker: %+v %v", m, ok)
	}
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	w.Write([]byte(`{"kind":"pr","note":"`))
	w.Write(bytes.Repeat([]byte("a"), maxMarker+10))
	w.Write([]byte(`"}`))
	w.Close()
	if _, ok := DecodeMarker("<!-- invariant:z:" + base64.StdEncoding.EncodeToString(z.Bytes()) + " -->"); ok {
		t.Error("a marker that unzips past the limit was read")
	}
}

// A proposal with properties says they held, and under what.
func TestCheckedSaysPropertiesHeld(t *testing.T) {
	r := &verify.Report{Design: verify.Design{DistinctStates: 5188},
		Witnesses:  []verify.Witness{{Name: "Merged", Reached: true}},
		Properties: []verify.Property{{Name: "CommandsAnswered", Holds: true}, {Name: "Settled", Holds: true}},
		Fairness:   []verify.Fair{{Name: "FairAct", InNext: true}},
		Bugs:       []verify.Bug{{Name: "PostWithoutLooking", Caught: true}}}
	want := "TLC explored 5,188 states and found no violation and no deadlock, the witness was reached, all 2 properties held under the fairness, and the known bug `PostWithoutLooking` was caught."
	if got := checked(r); got != want {
		t.Errorf("checked =\n%s\nwant\n%s", got, want)
	}
}
