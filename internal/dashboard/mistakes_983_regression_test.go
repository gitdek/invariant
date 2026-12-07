package dashboard

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gitdek/invariant/internal/factory"
	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/github"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/statechart"
)

func TestMistakePagesFromCheckedCandidates983(t *testing.T) {
	rows := []formalize.Mistake{
		{Says: "Advancing before the handoff.", Bugs: []string{"Bad"}},
		{Says: "Losing <script>literal</script> & [handoff](https://example.invalid/mistake983).", Reason: "No handoff bug <!-- hidden983 -->; assess the omission."},
	}
	// A checked proposal's comparison names the candidate by its statement
	// and view identities, as formalization's comparisonSnapshot does.
	candidate := bugComparisonSide(t, 1, "Candidate")
	candidate.Name = "Proposal " + project.ProposalHash(candidate.Lock.Bounds, candidate.Lock.Statements) + " with view " + reader631Hash([]byte(candidate.View))[:19]
	comparison, err := statechart.Compare(bugComparisonSide(t, 2, "Earlier rules"), candidate)
	if err != nil {
		t.Fatal(err)
	}
	p := comparison717Proposal(t, comparison)
	p.Mistakes = rows
	if err := p.ValidateReader(); err != nil {
		t.Fatal(err)
	}
	amendment := *p
	amendment.Target = &formalize.Target{Dir: "examples/reader", Previous: "#571", Amends: p.Hash, Manifest: p.Manifest()}
	tc, _ := reader603Tools(t)
	ws := t.TempDir()
	draft := preview639Draft(t, 1, nil)
	optionRows := []formalize.Mistake{{Says: rows[0].Says, Reason: "No advance bug."}, rows[1]}
	for i := 0; i < 2; i++ {
		preview639Input(draft, 0, i)["model"].(map[string]any)["mistakes"] = optionRows
	}
	preview639Write(t, ws, draft)
	s := preview639Server(t, preview639Checked(t, ws, tc), "owner/mistakes", 983)
	r := s.Repos[0]
	for i, proposal := range []*formalize.Proposal{p, &amendment} {
		number := 984 + i
		r.src.issues = append(r.src.issues, github.Issue{Number: number, Title: "Review mistakes", State: "open",
			CreatedAt: "2026-11-05T12:00:00Z", Labels: []github.Label{{Name: factory.LabelProposal}}})
		cache730Marker(t, r, number, factory.Marker{Kind: factory.KindProposal, Proposal: proposal})
	}
	var snapshot Snapshot
	if err := json.Unmarshal(preview639Snapshot(t, s), &snapshot); err != nil {
		t.Fatal(err)
	}
	check := func(server *Server, snap Snapshot) {
		t.Helper()
		pages := 0
		page := func(reader *ReaderPresentation, want []formalize.Mistake) {
			t.Helper()
			if reader == nil || reader.Status != "chart" {
				t.Fatalf("missing checked presentation: %+v", reader)
			}
			response := reader631GET(server, "GET", reader.Page, "")
			if response.Code != http.StatusOK {
				t.Fatalf("evidence HTTP %d", response.Code)
			}
			mistake983Visible(t, response.Body.String(), want)
			pages++
		}
		for _, issue := range snap.Issues {
			if w := issue.Waiting; w != nil {
				if issue.Number == 983 {
					for _, fork := range w.Forks {
						for _, option := range fork.Options {
							page(option.Reader, optionRows)
						}
					}
				} else {
					page(w.Reader, rows)
				}
			}
		}
		if pages != 4 {
			t.Fatalf("got %d pages, want proposal, amendment and both options", pages)
		}
	}
	check(s, snapshot)
	cold := &Server{Cache: s.Cache, Repos: []*Repo{{Name: r.Name}}}
	cold.loadSnapshot()
	check(cold, cache730State(t, cold))
	mistake983BrowserCards(t, s, snapshot)
}
