package dashboard

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gitdek/invariant/internal/github"
)

// The page says when a step waits for one of its watcher's agent slots
// (#958): its card says what it waits for and which steps hold the slots,
// with no clock, and the header counts it apart from the steps running and
// those waiting for Codex's turn. A page reading a watcher that records no
// such wait shows what it showed before. Like the other browser checks, it
// uses an installed browser.
func TestThePageSaysAStepWaitsForASlot958(t *testing.T) {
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
		t.Skip("browser check unavailable: set INVARIANT_DASHBOARD_BROWSER to an installed Chromium executable")
	}
	for _, c := range []struct {
		name   string
		record bool
		turns  bool // every step holding a slot waits for Codex's turn
		expect string
	}{
		{"a watcher that records the waits", true, false, `{
			headline: "Building #944 · waiting for Codex's turn on #945 · waiting for a slot on #933, #934 and #947",
			chip: "1 running, 1 waiting its turn, 3 waiting for a slot",
			slotCards: ["#933", "#934", "#947"],
			running: "#944",
			turns: {"#945": "Waiting for Codex's turn, which #944's build holds."},
			fleet: "working",
		}`},
		{"a watcher built before #958", false, false, `{
			headline: "Building #944 · drafting #933, #934 and #947 · waiting for Codex's turn on #945",
			chip: "4 running, 1 waiting its turn",
			slotCards: [],
			running: "#944",
			turns: {"#945": "Waiting for Codex's turn, which #944's build holds."},
			fleet: "working",
		}`},
		{"a watcher whose every step waits", true, true, `{
			headline: "Waiting for Codex's turn on #944 and #945 · waiting for a slot on #933, #934 and #947",
			chip: "2 waiting their turn, 3 waiting for a slot",
			slotCards: ["#933", "#934", "#947"],
			running: "",
			turns: {"#944": "Waiting for Codex's turn. Its time starts", "#945": "Waiting for Codex's turn. Its time starts"},
			fleet: "waiting its turn",
		}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			work, at := t.TempDir(), slot958At()
			slot958Watcher(t, work, at, os.Getpid(), c.record)
			if c.turns {
				slot958AllWaitTheirTurn(t, work, at)
			}
			s := slot958Server(work)
			s.Cache, s.Log = t.TempDir(), t.Logf
			r := s.Repos[0]
			for _, n := range []int{944, 945, 933, 934, 947} {
				r.src.issues = append(r.src.issues, github.Issue{Number: n, Title: fmt.Sprintf("Issue %d", n), State: "open", Body: "Kind: plumbing\n\n/invariant solve",
					User: person948, AuthorAssociation: "OWNER", CreatedAt: at.Add(-time.Hour).Format(time.RFC3339), Labels: []github.Label{{Name: "invariant"}}})
			}
			now := at.Add(90 * time.Minute)
			live, err := s.LiveJSON(now)
			if err != nil {
				t.Fatal(err)
			}
			script := fmt.Sprintf("const fixture = %s;\nconst live = %s;\nconst expect = %s;\n", reader631JSON(t, s.assemble(now)), live, c.expect) + page958BrowserCheck
			handler := s.Handler()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/page-958-check.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, script)
				case "/":
					recorder := httptest.NewRecorder()
					handler.ServeHTTP(recorder, r)
					for name, values := range recorder.Header() {
						w.Header()[name] = values
					}
					w.WriteHeader(recorder.Code)
					fmt.Fprint(w, strings.Replace(recorder.Body.String(), `<script src="/app.js`, `<script src="/page-958-check.js"></script><script src="/app.js`, 1))
				default:
					handler.ServeHTTP(w, r)
				}
			}))
			defer server.Close()
			out, err := browserDOM(t, browser, server.URL+"/", 20000)
			if err != nil || !strings.Contains(string(out), `data-page958="passed"`) {
				i := strings.Index(string(out), `data-page958="`)
				t.Fatalf("page browser check: %v\n%s", err, string(out)[max(i, 0):min(max(i, 0)+600, len(out))])
			}
		})
	}
}

const page958BrowserCheck = `
(() => {
  fixture.slices ||= [];
  const errors = [];
  addEventListener("error", (e) => errors.push(e.message));
  addEventListener("unhandledrejection", (e) => errors.push(String(e.reason)));
  const json = (v) => new Response(JSON.stringify(v), {status: 200, headers: {"Content-Type": "application/json"}});
  window.fetch = (url) => {
    if (url === "/api/state.json") return Promise.resolve(json(fixture));
    if (String(url).includes("/api/live.json")) return Promise.resolve(json(live));
    return Promise.reject(new Error("unexpected fixture request: " + url));
  };
  const later = window.setTimeout.bind(window);
  const pause = () => new Promise((resolve) => later(resolve, 10));
  async function until(test, label) {
    for (let i = 0; i < 400; i++) { if (test()) return; await pause(); }
    throw new Error("timed out: " + label() + (errors.length ? "; the page threw: " + errors.join("; ") : ""));
  }
  const assert = (ok, label) => { if (!ok) throw new Error(label()); };
  const text = (el) => (typeof el === "string" ? document.querySelector(el) : el)?.textContent.replace(/\s+/g, " ").trim() || "";
  const cards = () => [...document.querySelectorAll("#live-cards .livestep")];
  const card = (n) => cards().find((el) => text(el.querySelector(".live-title .n")) === n);
  async function check() {
    await until(() => card("#944") && card("#945"), () => "the live cards, not: " + cards().map((el) => text(el.querySelector(".live-title"))).join("; "));
    await until(() => text("#headline") === expect.headline, () => "the headline says: " + text("#headline"));
    await until(() => text("#nowmeta").includes(expect.chip), () => "the header counts: " + text("#nowmeta"));
    assert(!/steps running/.test(text("#nowmeta")), () => "the header counts steps that wait as running: " + text("#nowmeta"));
    for (const n of expect.slotCards) {
      await until(() => card(n), () => n + "'s card");
      const waiting = card(n);
      assert(waiting.classList.contains("waiting") && text(waiting.querySelector(".live-title")).startsWith("Waiting to draft " + n), () => n + "'s card is headed: " + text(waiting.querySelector(".live-title")));
      assert(text(waiting.querySelector(".live-word")) === "Waiting", () => n + "'s card is marked: " + text(waiting.querySelector(".live-word")));
      assert(text(waiting.querySelector(".live-now")).startsWith("Waiting for an agent slot, which #944's build and #945's draft hold. Its time starts when its run does · waiting"), () => n + "'s card says: " + text(waiting.querySelector(".live-now")));
      assert(!waiting.querySelector(".dial").getClientRects().length, () => n + "'s card shows a clock");
    }
    assert(cards().length === 2 + expect.slotCards.length, () => "the cards are: " + cards().map((el) => text(el.querySelector(".live-title"))).join("; "));
    if (expect.running) {
      const running = card(expect.running);
      assert(!running.classList.contains("waiting") && /\d/.test(text(running.querySelector(".dial .big"))), () => expect.running + "'s running card has no clock");
    }
    for (const [n, says] of Object.entries(expect.turns)) {
      assert(card(n).classList.contains("waiting") && text(card(n).querySelector(".live-now")).startsWith(says), () => n + "'s card says: " + text(card(n).querySelector(".live-now")));
    }
    const system = [...document.querySelectorAll("#fleet .system")].find((el) => text(el.querySelector("h3")) === "invariant");
    assert(system && text(system.querySelector(".state")) === expect.fleet, () => "Invariant's watcher in the fleet: " + text(system?.querySelector(".state")));
  }
  addEventListener("load", () => check().then(() => { document.body.dataset.page958 = "passed"; }, (e) => { document.body.dataset.page958 = "failed: " + e.message; }));
})();
`
