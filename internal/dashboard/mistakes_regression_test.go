package dashboard

import (
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/formalize"
)

func TestMistakeEvidenceWithoutReceipt(t *testing.T) {
	rows := []formalize.Mistake{
		{Says: "Losing <script>the handoff</script>.", Reason: "No handoff is modeled."},
		{Says: "Resetting\ntoo soon.", Reason: "No reset is modeled."},
	}
	model := &formalize.Proposal{Draft: formalize.Draft{Name: "Handoff", Mistakes: rows}}
	page := makePreview(previewEvidence{Repo: "o/r", Issue: 983, Fork: "F1",
		Option: formalize.Option{ID: "A", Says: "Keep the handoff.", Preview: &formalize.Preview{Model: model}}})
	mistake983Visible(t, string(page.html), rows)
	if strings.Contains(string(page.html), "Already checked") || page.presentation.Status != "invalid_preview" {
		t.Fatal("an unchecked preview claimed checked evidence")
	}
}
