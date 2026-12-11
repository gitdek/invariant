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

	"github.com/gitdek/invariant/internal/statechart"
)

func TestDisplay1005ProjectTilesBrowser(t *testing.T) {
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
	f := reader963Limited(t, "projected_states")
	r := f.Report.Reader
	r.Display = &statechart.Display{Mode: "paths_only", Reason: r.Limitation.Description(), Source: r.Limitation.Source,
		Snapshot: statechart.BugSnapshot{Model: r.Inputs.Model, View: r.Inputs.View, Includes: r.Inputs.Includes},
		Original: statechart.DisplayScope{Bounds: f.Lock.Bounds, Counts: map[string]int64{"tlc_states": f.Report.Design.DistinctStates, "tlc_generated_states": f.Report.Design.StatesGenerated}, Coverage: "complete"},
		Shown:    statechart.DisplayScope{Bounds: f.Lock.Bounds, Coverage: "none"}}
	f.bind(t)
	s, _, _ := receipt723Load(t, f, nil)
	snap := s.assemble(time.Now())
	empty := snap.Projects[0]
	if empty.Reader == nil || !empty.Reader.emptyDisplay() || empty.Reader.Status != "paths_only" || empty.Reader.SVG != "" {
		t.Fatalf("archive did not expose an empty display: %+v", empty.Reader)
	}
	snap.Projects = nil
	for i, mode := range []string{"paths_only", "paths_only", "smaller_bound"} {
		p := empty
		p.Name, p.Dir, p.Model = fmt.Sprintf("Display %d", i), fmt.Sprintf("examples/display-%d", i), fmt.Sprintf("model-%d", i)
		pres := *p.Reader
		pres.Status = mode
		if i == 1 {
			pres.Message = "paths only. Original and display scope in evidence."
		} else if i == 2 {
			pres.Message = "smaller-bound chart. Original and display scope in evidence."
		}
		p.Reader = &pres
		snap.Projects = append(snap.Projects, p)
	}
	team := newAccessTeam(t)
	owner := team.token(t, team.key, "RS256", team.claims(nil))
	s.Access = team.access()
	script := fmt.Sprintf("const fixture = %s;\n", reader631JSON(t, snap)) + display1005BrowserCheck
	handler := s.Handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/display-check.js" {
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, script)
			return
		}
		if r.URL.Path == "/" || r.URL.Path == "/act" {
			r.Header.Set("Cf-Access-Jwt-Assertion", owner)
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, r)
			for name, values := range recorder.Header() {
				w.Header()[name] = values
			}
			w.WriteHeader(recorder.Code)
			fmt.Fprint(w, strings.Replace(recorder.Body.String(), `<script src="/app.js`, `<script src="/display-check.js"></script><script src="/app.js`, 1))
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	for _, page := range []string{"/", "/act"} {
		t.Run(page, func(t *testing.T) {
			out, err := browserDOM(t, browser, server.URL+page, 20000)
			if err != nil || !strings.Contains(string(out), `data-display-check="passed"`) {
				t.Fatalf("display project tiles browser check: %v\n%s", err, out)
			}
		})
	}
}

const display1005BrowserCheck = `
(() => {
  localStorage.clear();
  fixture.decisions.latest ||= [];
  fixture.slices ||= [];
  const evidenceFetch = window.fetch.bind(window);
  const json = (v) => new Response(JSON.stringify(v), {headers: {"Content-Type": "application/json"}});
  window.fetch = (url) => {
    if (url.startsWith("/reader/")) return evidenceFetch(url);
    if (url === "/api/state.json") return Promise.resolve(json(fixture));
    if (url === "/act/api/untaken.json") return Promise.resolve(json([]));
    if (url.includes("/api/live.json")) return Promise.resolve(json({steps: []}));
    return Promise.reject(new Error("unexpected request: " + url));
  };
  const assert = (ok, label) => { if (!ok) throw new Error(label); };
  const pause = () => new Promise((resolve) => setTimeout(resolve, 10));
  async function run() {
    for (let i = 0; i < 200 && document.querySelectorAll("#projects .tile").length !== 3; i++) await pause();
    assert((location.pathname === "/act") === !!document.body.dataset.act, "page mode");
    const tiles = [...document.querySelectorAll("#projects .tile")];
    assert(tiles.length === 3, "project tiles missing");
    const labels = ["Nothing to show", "Paths only", "Smaller-bound chart"];
    for (let i = 0; i < tiles.length; i++) {
      const tile = tiles[i], reader = fixture.projects[i].reader;
      assert(tile.querySelector(".none-head")?.textContent === labels[i], "display label changed");
      assert(tile.getAttribute("aria-label").includes(labels[i]), "accessible display label changed");
      assert(tile.getAttribute("href") === reader.page && tile.title === reader.message, "evidence link or message changed");
      assert(!tile.querySelector("img,picture,source,svg"), "scoped tile advertised a chart teaser");
      assert(tile.textContent.includes("Original and display scope"), "scope explanation missing");
      if (i === 0) {
        assert(!tile.querySelector(".none-n,.none-l"), "empty display retained a state-count teaser");
        assert(!/paths only/i.test(tile.textContent + tile.getAttribute("aria-label")), "empty display advertises paths");
      } else {
        assert(tile.querySelector(".none-n")?.textContent === new Intl.NumberFormat("en-US").format(fixture.projects[i].states), "nonempty display lost state count");
        assert(tile.querySelector(".none-l")?.textContent === "original checked states", "state count lost original scope");
      }
    }
    const response = await evidenceFetch(tiles[0].href);
    assert(response.ok, "empty display evidence page unavailable");
    const page = new DOMParser().parseFromString(await response.text(), "text/html");
    assert(page.body.textContent.includes("nothing to show"), "empty evidence page label missing");
    assert(page.body.textContent.includes("coverage complete") && page.body.textContent.includes("coverage none"), "empty evidence page lost scopes");
    assert(!page.querySelector(".chart img,.chart svg,.chart picture,.chart source") && ![...page.querySelectorAll("a")].some((a) => a.getAttribute("href").includes(".svg")), "empty evidence page advertised an image");
    document.body.dataset.displayCheck = "passed";
  }
  addEventListener("DOMContentLoaded", () => run().catch((error) => {
    document.body.dataset.displayCheck = "failed";
    const report = document.createElement("pre");
    report.textContent = error.stack;
    document.body.append(report);
  }));
})();
`
