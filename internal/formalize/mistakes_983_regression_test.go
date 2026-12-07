package formalize

import (
	"reflect"
	"strings"
	"testing"
)

func TestMistakeMarkdownBoundaries983(t *testing.T) {
	for _, test := range []struct {
		name, body string
		want       []string
	}{
		{"loose list", "## Mistakes\n\n- Losing an item.\n\n- Resetting\n  too early.\n\nA separate paragraph.\n\n- Not a mistake.", []string{"Losing an item.", "Resetting too early."}},
		{"lazy continuation", "Mistakes:\n- Losing an item\nduring handoff.\n- Resetting too early.", []string{"Losing an item during handoff.", "Resetting too early."}},
		{"setext", "Mistakes worth guarding against\n===\n\n1) Losing an item.\n2) Resetting too early.", []string{"Losing an item.", "Resetting too early."}},
		{"CRLF", "  ### MISTAKES ###\r\n\r\n  + Losing an item.\r\n    During handoff.\r\n", []string{"Losing an item. During handoff."}},
		{"fence length and kind", "````text\n```\nMistakes:\n- In an example.\n~~~\n````\n\nMistakes:\n- Losing an item.", []string{"Losing an item."}},
		{"tilde fence", "~~~text\n## Mistakes\n- In an example.\n~~~~\n\n## Mistakes\n- Losing an item.", []string{"Losing an item."}},
		{"other list after rule", "## Mistakes\n- Losing an item.\n\n---\n\n- A separate list.", []string{"Losing an item."}},
		{"prose colon", "This paragraph mentions\nmistakes:\n- An ordinary list.", nil},
		{"quoted label", "> Mistakes:\n\n- An ordinary list.", nil},
		{"indented code", "    Mistakes:\n    - An example.", nil},
		{"label word boundary", "## Unmistakess\n- An ordinary list.", nil},
		{"intervening paragraph", "## Mistakes\n\nRead this first.\n\n- An ordinary list.", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := listedMistakes(test.body); !reflect.DeepEqual(got, test.want) {
				t.Fatalf("listed mistakes = %q, want %q", got, test.want)
			}
		})
	}
}

func TestMistakeSourcesStaySeparate983(t *testing.T) {
	issue := &IssueText{Body: "Mistakes:\n- Losing an item.", Thread: []Message{
		{By: "one", Body: "Resetting"}, {By: "two", Body: "too early."},
	}}
	rows := []Mistake{
		{Says: "losing an item.", Reason: "No bug."},
		{Says: "Losing an item!", Reason: "No bug."},
		{Says: "Resetting too early.", Reason: "No bug."},
	}
	err := issue.validateMistakes(rows)
	if err == nil {
		t.Fatal("accepted changed words and an entry assembled across comments")
	}
	for _, words := range []string{"losing an item.", "Losing an item!", "Resetting too early.", "missing listed mistake: Losing an item."} {
		if !strings.Contains(err.Error(), words) {
			t.Errorf("refusal omits %q: %v", words, err)
		}
	}
	issue.Thread = append(issue.Thread, Message{Body: "Resetting\ttoo\n early."})
	rows = []Mistake{{Says: "Losing an item.", Reason: "No bug."}, rows[2]}
	if err := issue.validateMistakes(rows); err != nil {
		t.Fatalf("words from a single comment refused: %v", err)
	}
}

func TestMistakeSessionCapture983(t *testing.T) {
	req := Request{Body: "Mistakes:\n- Losing an item.", Thread: []Message{{Body: "Resetting too early."}}}
	authority := req.CheckContext()
	session := NewCheckSession(authority)
	req.Thread[0].Body = "Invented in the caller's slice."
	authority.Issue.Body = "Invented in the context."
	authority.Issue.Thread[0].Body = "Invented in the context slice."
	rows := []Mistake{{Says: "Losing an item.", Reason: "No bug."}, {Says: "Resetting too early.", Reason: "No bug."}}
	if err := session.authority.Issue.validateMistakes(rows); err != nil {
		t.Fatalf("session lost captured issue or comment: %v", err)
	}
	if err := session.authority.Issue.validateMistakes([]Mistake{{Says: authority.Issue.Thread[0].Body, Reason: "No bug."}}); err == nil ||
		!strings.Contains(err.Error(), "Losing an item.") || !strings.Contains(err.Error(), authority.Issue.Thread[0].Body) {
		t.Fatalf("caller mutation changed session authority: %v", err)
	}
}

func TestMistakeCallerWithoutIssue983(t *testing.T) {
	for _, req := range []Request{{}, {ParentPlan: 667}} {
		if c := req.CheckContext(); c.Issue != nil {
			t.Fatal("a caller without an issue gained text authority")
		}
	}
	if c := (Request{Issue: 983}).CheckContext(); c.Issue == nil {
		t.Fatal("an identified issue with an empty body lost text authority")
	}
}
