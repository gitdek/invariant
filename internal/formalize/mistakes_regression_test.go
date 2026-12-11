package formalize

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestMistakeListBlocks(t *testing.T) {
	for _, test := range []struct {
		name, body string
		want       []string
	}{
		{"setext", "Mistakes worth guarding against\n====\n\n- Losing the handoff.", []string{"Losing the handoff."}},
		{"closing heading marks", "## More mistakes ##\n\n+ Losing the handoff.", []string{"Losing the handoff."}},
		{"loose list", "Mistakes:\n\n1) Losing the handoff.\n\n2) Resetting\n   too soon.\n\nOther prose.\n- Not a mistake.", []string{"Losing the handoff.", "Resetting too soon."}},
		{"lazy continuation", "# Mistakes\n- Losing the\nhandoff.\n\n## Requirements\n- Keep going.", []string{"Losing the handoff."}},
		{"fences", "~~~~text\nMistakes:\n- An example.\n~~~\n## Mistakes\n- Still an example.\n~~~~\n\nMistakes:\n- Losing the handoff.", []string{"Losing the handoff."}},
		{"indented example", "    Mistakes:\n    - An example.\n\n\tMistakes:\n\t- Another example.", nil},
		{"paragraph label", "The discussion covers\nmistakes:\n- An ordinary list.", nil},
		{"intervening block", "# Mistakes\n\n> Risk discussion.\n\n- An ordinary list.", nil},
		{"word boundary", "# Nonmistakes\n- An ordinary list.", nil},
		{"list after rule", "# Mistakes\n\n---\n\n- An ordinary list.", nil},
		{"several markers", "Mistakes:\n- Losing the handoff.\n\n## More MISTAKES\n\n2. Resetting too soon.", []string{"Losing the handoff.", "Resetting too soon."}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := listedMistakes(test.body); !reflect.DeepEqual(got, test.want) {
				t.Fatalf("listedMistakes = %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestMistakeSourceBoundaries(t *testing.T) {
	d := Draft{Mistakes: []Mistake{{Says: "Losing the handoff.", Reason: "No handoff is modeled."}}}
	for _, test := range []struct {
		name  string
		issue *IssueText
		pass  bool
	}{
		{"no caller text", nil, true},
		{"empty caller text", &IssueText{}, false},
		{"issue prose", &IssueText{Body: "Avoid Losing the\thandoff."}, true},
		{"one comment", &IssueText{Thread: []Message{{Body: "Losing\nthe handoff."}}}, true},
		{"separate comments", &IssueText{Thread: []Message{{Body: "Losing the"}, {Body: "handoff."}}}, false},
		{"body and comment", &IssueText{Body: "Losing the", Thread: []Message{{Body: "handoff."}}}, false},
		{"changed word", &IssueText{Body: "Losing a handoff."}, false},
		{"changed case", &IssueText{Body: "losing the handoff."}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := d.checkMistakes(test.issue)
			if (err == nil) != test.pass {
				t.Fatalf("checkMistakes = %v, want pass %t", err, test.pass)
			}
		})
	}
}

func TestMistakeSessionOwnsIssueText(t *testing.T) {
	req := Request{Body: "Mistakes:\n- Losing the handoff.", Thread: []Message{{Body: "Resetting too soon."}}}
	c := req.CheckContext()
	s := NewCheckSession(c)
	req.Thread[0].Body = "Changed request."
	c.Issue.Body = "Changed context."
	c.Issue.Thread[0].Body = "Changed comment."
	d := Draft{Mistakes: []Mistake{
		{Says: "Losing the handoff.", Reason: "No handoff is modeled."},
		{Says: "Resetting too soon.", Reason: "No reset is modeled."},
	}}
	if err := d.checkMistakes(s.authority.Issue); err != nil {
		t.Fatal(err)
	}
	d.Mistakes = []Mistake{{Says: "Invented failure."}}
	err := errors.Join(d.validateMistakes(), d.checkMistakes(s.authority.Issue))
	for _, word := range []string{"Losing the handoff.", "Invented failure.", "needs bugs or a nonblank reason"} {
		if err == nil || !strings.Contains(err.Error(), word) {
			t.Errorf("diagnostic %v omits %q", err, word)
		}
	}
}

func TestMistakeRepeatedItemsNeedSeparateEntries(t *testing.T) {
	issue := &IssueText{Body: "Mistakes:\n- Losing the handoff.\n- Losing the handoff."}
	row := Mistake{Says: "Losing the handoff.", Reason: "No handoff is modeled."}
	d := Draft{Mistakes: []Mistake{row}}
	if err := d.checkMistakes(issue); err == nil || !strings.Contains(err.Error(), row.Says) {
		t.Fatalf("the second listed item was not reported: %v", err)
	}
	d.Mistakes = append(d.Mistakes, row)
	if err := d.checkMistakes(issue); err != nil {
		t.Fatal(err)
	}
}

func TestMistakeRequestWithoutIssueText(t *testing.T) {
	if c := (Request{ParentPlan: 667}).CheckContext(); c.Issue != nil {
		t.Fatal("a context-only caller gained issue text")
	}
	for _, req := range []Request{
		{Repo: "o/r", Issue: 983},
		{Body: "An issue without a marked list."},
		{Thread: []Message{{Body: "A person's comment."}}},
	} {
		if c := req.CheckContext(); c.Issue == nil {
			t.Fatal("caller issue text was lost")
		}
	}
}
