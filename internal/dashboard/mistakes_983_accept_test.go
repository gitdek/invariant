package dashboard

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gitdek/invariant/internal/factory"
	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/github"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/statechart"
)

func mistake983Visible(t *testing.T, source string, rows []formalize.Mistake) {
	t.Helper()
	// The preformatted serialized record is already available on the base;
	// it cannot stand in for the human-readable mistake/disposition display.
	visible := regexp.MustCompile(`(?is)<pre\b[^>]*>.*?</pre>`).ReplaceAllString(source, "")
	visible = regexp.MustCompile(`(?s)<[^>]*>`).ReplaceAllString(visible, " ")
	visible = strings.Join(strings.Fields(html.UnescapeString(visible)), " ")
	last := -1
	for i, row := range rows {
		word := strings.Join(strings.Fields(row.Says), " ")
		at := strings.Index(visible, word)
		if at < 0 {
			t.Errorf("evidence page has no readable mistake %q outside raw JSON", row.Says)
			continue
		}
		if at <= last {
			t.Error("mistake record changed its order")
		}
		last = at
		end := len(visible)
		if i+1 < len(rows) {
			if next := strings.Index(visible[at+len(word):], strings.Join(strings.Fields(rows[i+1].Says), " ")); next >= 0 {
				end = at + len(word) + next
			}
		}
		paired := visible[at:end]
		for _, bug := range row.Bugs {
			if !strings.Contains(paired, bug) {
				t.Errorf("%q is not paired with bug %q", row.Says, bug)
			}
		}
		if row.Reason != "" && !strings.Contains(paired, strings.Join(strings.Fields(row.Reason), " ")) {
			t.Errorf("%q is not paired with its reason for planting none", row.Says)
		}
	}
	if strings.Contains(source, "<script>") || strings.Contains(source, "<!-- hidden983 -->") || strings.Contains(source, `href="https://example.invalid/mistake983"`) {
		t.Error("mistake words became executable or linked markup")
	}
}

func TestMistakeEvidencePages983(t *testing.T) {
	proposalRows := []formalize.Mistake{
		{Says: "Advancing at the wrong moment | before the check.", Bugs: []string{"Bad"}},
		{Says: "Losing λ <script>literal</script> & [handoff](https://example.invalid/mistake983).", Reason: "No handoff is modeled <!-- hidden983 -->; assess this omission."},
	}
	amendRows := []formalize.Mistake{
		{Says: "Amendment: advancing before checking.", Bugs: []string{"Bad"}},
		{Says: "Amendment: losing the handoff.", Reason: "This amendment omits the handoff fault."},
	}
	makeCandidate := func(rows []formalize.Mistake) *formalize.Proposal {
		// Bind the comparison to the exact candidate snapshot, as the reader
		// validates it, while retaining the known bug named by these rows.
		candidate := bugComparisonSide(t, 1, "")
		candidate.Name = "Proposal " + project.ProposalHash(candidate.Lock.Bounds, candidate.Lock.Statements) + " with view " + reader631Hash([]byte(candidate.View))[:19]
		c, err := statechart.Compare(bugComparisonSide(t, 2, "Earlier rules"), candidate)
		if err != nil {
			t.Fatal(err)
		}
		p := comparison717Proposal(t, c)
		p.Mistakes = rows
		if err := p.ValidateReader(); err != nil {
			t.Fatal(err)
		}
		return p
	}
	proposal := makeCandidate(proposalRows)
	amendment := makeCandidate(amendRows)
	amendment.Target = &formalize.Target{Dir: "examples/reader", Previous: "#571", Amends: proposal.Hash, Manifest: proposal.Manifest()}
	tc, _ := reader603Tools(t)
	ws := t.TempDir()
	d := preview639Draft(t, 1, nil)
	optionRows := [][]formalize.Mistake{
		{{Says: "Option A: losing the handoff.", Reason: "A omits this fault; review the omission."},
			{Says: "Option A: resetting too early.", Reason: "A models no reset fault."}},
		{{Says: "Option B: losing the handoff.", Reason: "B omits this fault; review the omission."},
			{Says: "Option B: resetting too early.", Reason: "B models no reset fault."}},
	}
	for i := range optionRows {
		preview639Input(d, 0, i)["model"].(map[string]any)["mistakes"] = optionRows[i]
	}
	preview639Write(t, ws, d)
	options := preview639Checked(t, ws, tc)
	s := preview639Server(t, options, "owner/project", 983)
	r := s.Repos[0]
	const at = "2026-11-05T12:00:00Z"
	for i, p := range []*formalize.Proposal{proposal, amendment} {
		number := 984 + i
		r.src.issues = append(r.src.issues, github.Issue{Number: number, Title: "Review the mistake record", State: "open", CreatedAt: at, Labels: []github.Label{{Name: factory.LabelProposal}}})
		r.src.comments[number] = cachedComments{comments: []github.Comment{{ID: int64(number), CreatedAt: at, User: github.User{Login: "factory[bot]"}, Body: marker(t, factory.Marker{Kind: factory.KindProposal, Proposal: p})}}}
	}
	var snap Snapshot
	if err := json.Unmarshal(preview639Snapshot(t, s), &snap); err != nil {
		t.Fatal(err)
	}
	checkPages := func(server *Server, snapshot Snapshot) {
		for _, is := range snapshot.Issues {
			if is.Waiting == nil {
				continue
			}
			check := func(p *ReaderPresentation, rows []formalize.Mistake) {
				if p == nil {
					t.Fatal("mistake record lost its evidence page")
				}
				res := reader631GET(server, "GET", p.Page, "")
				if res.Code != http.StatusOK {
					t.Fatalf("evidence page HTTP %d", res.Code)
				}
				mistake983Visible(t, res.Body.String(), rows)
			}
			switch is.Number {
			case 984:
				check(is.Waiting.Reader, proposalRows)
			case 985:
				check(is.Waiting.Reader, amendRows)
			case 983:
				if len(is.Waiting.Forks) != 1 || len(is.Waiting.Forks[0].Options) != 2 {
					t.Fatal("lost modeled options")
				}
				for i, o := range is.Waiting.Forks[0].Options {
					check(o.Reader, optionRows[i])
				}
			}
		}
	}
	checkPages(s, snap)
	cold := &Server{Cache: s.Cache, Repos: []*Repo{{Name: r.Name}}}
	cold.loadSnapshot()
	res := reader631GET(cold, "GET", "/api/state.json", "")
	if res.Code != http.StatusOK {
		t.Fatalf("restart HTTP %d", res.Code)
	}
	var restored Snapshot
	if err := json.Unmarshal(res.Body.Bytes(), &restored); err != nil {
		t.Fatal(err)
	}
	if len(restored.Issues) != len(snap.Issues) {
		t.Fatal("restart lost issue cards")
	}
	checkPages(cold, restored)
	// Ordinary evidence assertions above always run. Exercise the actual card
	// DOM as well on machines configured for the repository's browser suite.
	mistake983BrowserCards(t, s, snap)
}

func mistake983BrowserCards(t *testing.T, s *Server, snap Snapshot) {
	t.Helper()
	browser := os.Getenv("INVARIANT_DASHBOARD_BROWSER")
	if browser == "" {
		for _, name := range []string{"chromium", "chromium-browser", "google-chrome"} {
			if p, err := exec.LookPath(name); err == nil {
				browser = p
				break
			}
		}
	}
	if browser == "" {
		t.Log("card DOM assertions need INVARIANT_DASHBOARD_BROWSER; HTTP evidence assertions ran")
		return
	}
	// Make every fixture card fresh, so the page's ordinary age fold doesn't
	// hide it while checking its own mistake record.
	for i := range snap.Issues {
		if snap.Issues[i].Waiting != nil {
			snap.Issues[i].Waiting.Since = time.Now().Add(-time.Hour)
		}
	}
	script := "const fixture = " + string(reader603JSON(t, snap)) + ";\n" + mistake983BrowserScript
	handler := s.Handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mistakes-check.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, script)
		case "/", "/act":
			q := r.Clone(r.Context())
			q.URL.Path = "/"
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, q)
			for name, values := range recorder.Header() {
				w.Header()[name] = values
			}
			body := recorder.Body.String()
			if r.URL.Path == "/act" {
				body = strings.Replace(body, "<body", `<body data-act="owner"`, 1)
			}
			body = strings.Replace(body, `<script src="/app.js`, `<script src="/mistakes-check.js"></script><script src="/app.js`, 1)
			w.WriteHeader(recorder.Code)
			fmt.Fprint(w, body)
		default:
			handler.ServeHTTP(w, r)
		}
	}))
	defer server.Close()
	for _, path := range []string{"/", "/act"} {
		out, err := browserDOM(t, browser, server.URL+path, 20000)
		if err != nil || !strings.Contains(string(out), `data-mistakes983="passed"`) {
			report := string(out)
			if i := strings.Index(report, `data-mistakes983="`); i >= 0 {
				report = report[i:min(len(report), i+1500)]
			}
			t.Errorf("%s mistake cards: %v\n%s", path, err, report)
		}
	}
}

const mistake983BrowserScript = `
(() => {
  localStorage.clear();
  fixture.decisions ||= {}; fixture.decisions.latest ||= []; fixture.slices ||= [];
  const originalFetch = window.fetch.bind(window);
  window.fetch = (url, options) => String(url).includes("/api/state.json")
    ? Promise.resolve(new Response(JSON.stringify(fixture), {headers: {"Content-Type": "application/json"}}))
    : originalFetch(url, options);
  const assert = (ok, why) => { if (!ok) throw new Error(why); };
  const words = (s) => String(s).replace(/\s+/g, " ").trim();
  async function check() {
    for (let n = 0; n < 300 && document.querySelectorAll("#inbox .need").length < 3; n++) await new Promise(r => setTimeout(r, 20));
    for (const issue of fixture.issues.filter(i => i.waiting)) {
      const card = [...document.querySelectorAll("#inbox .need")].find(c => c.dataset.issue === issue.repo + "#" + issue.number);
      assert(card, "missing card " + issue.number);
      // A native detail is a readable record, unlike JSON hidden in a script
      // or fetched from an evidence page after leaving this card.
      card.querySelectorAll("details").forEach(d => d.open = true);
      const w = issue.waiting;
      const candidates = w.kind === "forks" ? w.forks.flatMap(f => f.options.map(o => ({o, p: o.preview.model}))) : [{p: w.proposal}];
      for (const {o, p} of candidates) {
        const area = o ? [...card.querySelectorAll(".alternative")].find(el => el.querySelector(".id")?.textContent.trim() === o.id) : card;
        assert(area, "option missing from card");
        const text = words(area.innerText), rows = p.mistakes || [];
        let last = -1;
        for (let i = 0; i < rows.length; i++) {
          const row = rows[i], at = text.indexOf(words(row.says));
          assert(at > last, "missing or reordered mistake: " + row.says);
          let end = i + 1 < rows.length ? text.indexOf(words(rows[i+1].says), at + 1) : text.length;
          if (end < 0) end = text.length;
          const paired = text.slice(at, end);
          for (const bug of row.bugs || []) assert(paired.includes(bug), "missing paired bug: " + bug);
          if (row.reason) assert(paired.includes(words(row.reason)), "missing paired omission reason");
          last = at;
        }
        assert(!area.querySelector("script") && !area.querySelector('a[href="https://example.invalid/mistake983"]'), "active mistake markup");
      }
      if (w.kind === "proposal") {
        const command = "/invariant ratify " + w.hash;
        assert([...card.querySelectorAll("button")].some(b => b.dataset.cmd === command || b.dataset.actConfirm === command), "ratify command changed");
      } else {
        assert(card.querySelectorAll(".opt").length === 2, "choose controls changed");
      }
    }
  }
  addEventListener("load", () => check().then(
    () => document.body.dataset.mistakes983 = "passed",
    e => document.body.dataset.mistakes983 = "failed: " + e.message));
})();
`
