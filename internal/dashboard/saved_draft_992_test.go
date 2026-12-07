package dashboard

import (
	"html"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/factory"
	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/project"
)

// A compact comment can leave TLA+ to its saved record: an amendment's, in
// part or whole, a proposal's statements, and each alternative's. The
// saved-draft page shows all of it as TLA+, not only inside the raw result
// (#992).

const saved992Before = `---- MODULE Saved992 ----
EXTENDS Naturals
CONSTANT Top
VARIABLE n

Limit == 3

Init == n = 0

Next == n' = n + 1

Spec == Init /\ [][Next]_n

Small == n <= Limit

Gone == n < 10 /\ n # 11
====
`

const saved992After = `---- MODULE Saved992 ----
EXTENDS Naturals
CONSTANT Top
VARIABLE n

Init == n = 0

Next == n' = n + 1

Spec == Init /\ [][Next]_n

Cap == 4

Small == n <= Cap

Fresh == n >= 0 /\ n < 100
====
`

func saved992Draft(t *testing.T, model string, names ...string) *formalize.Proposal {
	t.Helper()
	p := &formalize.Proposal{ModuleText: model, Draft: formalize.Draft{Name: "saved992", Slug: "saved992", Module: "Saved992", Package: "saved992",
		Bounds: map[string]string{"Top": "3"}, Statements: []project.Statement{{Name: "Spec", Kind: project.Spec, Says: "It counts up."}}}}
	for _, name := range names {
		p.Statements = append(p.Statements, project.Statement{Name: name, Kind: project.Invariant, Says: name + " holds."})
	}
	if err := p.Pin(); err != nil {
		t.Fatal(err)
	}
	return p
}

func saved992Page(t *testing.T, p *formalize.Proposal, questions []Question) string {
	t.Helper()
	ref := factory.DraftReference{Version: 1, Repository: "owner/saved", Issue: 992, Step: "draft-issue", Commit: strings.Repeat("b", 40), SHA256: "sha256:" + strings.Repeat("c", 64), ProposalHash: p.Hash}
	page, err := makeSavedDraft(ref, []byte(`{"saved":992}`), &formalize.Result{Proposal: p}, nil, readerPage{}, questions)
	if err != nil {
		t.Fatal(err)
	}
	return string(page.html)
}

// section is the text of a page's TLA+ section with this heading.
func saved992Section(t *testing.T, page, heading string) string {
	t.Helper()
	at := strings.Index(page, "<h2>"+heading+"</h2>")
	if at < 0 {
		t.Fatalf("the page has no %q section:\n%s", heading, page)
	}
	end := strings.Index(page[at:], "</section>")
	return html.UnescapeString(page[at : at+end])
}

func TestSavedDraft992PageShowsTheTLAACompactCommentLeavesToIt(t *testing.T) {
	old := saved992Draft(t, saved992Before, "Small", "Gone")
	amended := saved992Draft(t, saved992After, "Small", "Fresh")
	amended.Target = &formalize.Target{Dir: "examples/saved992", Previous: "#1", Amends: old.Hash,
		Baseline: &formalize.Current{ModuleText: old.ModuleText, Lock: project.Lock{Bounds: old.Bounds, Statements: old.Statements}}}
	page := saved992Page(t, amended, nil)
	changes := saved992Section(t, page, "What changes, in TLA+")
	for _, want := range []string{
		"<code>Small</code> · changed</h3><p>Before:</p><pre>Small == n <= Limit</pre><p>After:</p><pre>Small == n <= Cap</pre>",
		"<code>Cap</code> · added, a definition statements depend on</h3><p>After:</p><pre>Cap == 4</pre>",
		"<code>Fresh</code> · added</h3><p>After:</p><pre>Fresh == n >= 0 /\\ n < 100</pre>",
		"<code>Gone</code> · removed</h3><p>Before:</p><pre>Gone == n < 10 /\\ n # 11</pre>",
		"<code>Limit</code> · removed, a definition statements depended on</h3><p>Before:</p><pre>Limit == 3</pre>",
	} {
		if !strings.Contains(changes, want) {
			t.Errorf("the amendment's TLA+ lacks %q:\n%s", want, changes)
		}
	}
	if strings.Contains(page, "Small == n <= Limit") || !strings.Contains(page, "Small == n &lt;= Limit") {
		t.Error("the page doesn't escape the TLA+ it shows")
	}
	if strings.Contains(page, "<h2>The statements in TLA+</h2>") {
		t.Error("an amendment's page shows a new proposal's statements")
	}

	// A new proposal's page shows its statements, as its complete comment
	// does.
	fresh := saved992Draft(t, saved992After, "Small", "Fresh")
	pinned, err := fresh.Pinned()
	if err != nil {
		t.Fatal(err)
	}
	if got := saved992Section(t, saved992Page(t, fresh, nil), "The statements in TLA+"); !strings.Contains(got, "<pre>"+pinned+"</pre>") {
		t.Errorf("the proposal's page lacks its statements in TLA+:\n%s", got)
	}

	// Each alternative's page section shows that alternative's statements.
	question := &formalize.Proposal{Draft: formalize.Draft{Name: "saved992"}}
	alternative := saved992Draft(t, saved992Before, "Small", "Gone")
	q := Question{ID: "F1", Question: "Which bound?", Options: []Choice{{ID: "a", Says: "Keep it.", Preview: &formalize.Preview{Fork: "F1", Option: "a", Model: alternative}}}}
	text := html.UnescapeString(saved992Page(t, question, []Question{q}))
	want, err := alternative.Pinned()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "<h4>This alternative's statements in TLA+</h4><pre data-record-tla>"+want+"</pre>") {
		t.Errorf("an alternative's section lacks its statements in TLA+:\n%s", text)
	}
}

// A question asked on an amending issue carries the project's target and
// baseline, as every draft for it does, and changes nothing itself. Its page
// shows each alternative's statements, never every ratified statement as
// removed.
func TestSavedDraft992QuestionOnAnAmendmentChangesNothing(t *testing.T) {
	old := saved992Draft(t, saved992Before, "Small", "Gone")
	asked := &formalize.Proposal{Draft: formalize.Draft{Name: "saved992", Forks: []formalize.Fork{{ID: "F1", Question: "Which bound?", Options: []formalize.Option{{ID: "a", Says: "Keep it."}}}}}}
	if err := asked.Amend(&formalize.Current{Dir: "examples/saved992", ModuleText: old.ModuleText, Lock: project.Lock{Bounds: old.Bounds, Statements: old.Statements}, Manifest: project.Manifest{Name: "saved992"}}); err != nil {
		t.Fatal(err)
	}
	if asked.Target == nil || asked.Target.Baseline == nil {
		t.Fatal("the fixture isn't a question on an amending issue")
	}
	alternative := saved992Draft(t, saved992After, "Small", "Fresh")
	q := Question{ID: "F1", Question: "Which bound?", Options: []Choice{{ID: "a", Says: "Keep it.", Preview: &formalize.Preview{Fork: "F1", Option: "a", Model: alternative}}}}
	page := saved992Page(t, asked, []Question{q})
	if strings.Contains(page, "<h2>What changes, in TLA+</h2>") || strings.Contains(page, "· removed") {
		t.Errorf("a question's page shows an amendment's changes:\n%s", page)
	}
	if !strings.Contains(html.UnescapeString(page), "<h4>This alternative's statements in TLA+</h4>") {
		t.Errorf("a question's page lacks its alternative's statements in TLA+:\n%s", page)
	}
}
