package dashboard

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gitdek/invariant/internal/verify"
)

// A deploy that changes how pages are drawn gives the same evidence another
// identity. A restart then draws each page again from its intact evidence,
// under the identity it has now, and serves the last snapshot at once; it
// waits for GitHub only when evidence is missing, damaged, doesn't match its
// card or is obsolete (#674). An older renderer is played by giving the kept
// card the identity that renderer gave the same evidence, drawn with other
// posters or none, and keeping the evidence under it, as the older dashboard
// did. Nothing else is mocked.

// redraw674Kept is a dashboard that read one project's receipt archive and
// kept its snapshot, and the project's card as it kept it.
func redraw674Kept(t *testing.T) (*Server, *Repo, reader631Fixture, Project) {
	t.Helper()
	f := reader631FixtureFor(t, 3, "Ready")
	r := reader631Repo(t, "owner/redraw", strings.Repeat("d", 40), 674, []reader631Fixture{f}, reader631Archive(t, []reader631Fixture{f}, nil))
	s := &Server{Repos: []*Repo{r}, Cache: t.TempDir()}
	reader631Load(t, s, r)
	p := readerRecoveryProject(t, redraw674Saved(t, s), r.Name, f.Dir)
	if p.Reader.Status != "chart" || p.Poster == nil || p.ReaderEvidence == "" {
		t.Fatalf("the kept card needs a chart, posters and its evidence's digest: %+v", p)
	}
	return s, r, f, p
}

// redraw674Saved is the snapshot the dashboard kept on disk.
func redraw674Saved(t *testing.T, s *Server) Snapshot {
	t.Helper()
	gz, err := os.ReadFile(s.snapshotFile())
	if err != nil {
		t.Fatal(err)
	}
	js, err := gunzip(gz)
	if err != nil {
		t.Fatal(err)
	}
	var snap Snapshot
	if err := json.Unmarshal(js, &snap); err != nil {
		t.Fatal(err)
	}
	return snap
}

// redraw674Older gives the kept card the identity an older renderer gave the
// same evidence, drawn with other posters, or with none and so without the
// sentence about them, and keeps the evidence under that identity in place of
// the current one. edit may change the older card, or the record kept under
// its identity, before it's saved. It returns the older card.
func redraw674Older(t *testing.T, s *Server, posters bool, edit func(card *Project, record *readerEvidence)) Project {
	t.Helper()
	snap := redraw674Saved(t, s)
	if len(snap.Projects) != 1 {
		t.Fatalf("the fixture keeps one project: %+v", snap.Projects)
	}
	card := snap.Projects[0]
	key := strings.TrimPrefix(card.Reader.Fingerprint, "sha256:")
	b, err := os.ReadFile(s.readerFile(key))
	if err != nil {
		t.Fatal(err)
	}
	var e, record readerEvidence
	if decodeReaderJSON(b, &e) != nil || decodeReaderJSON(b, &record) != nil {
		t.Fatal("the kept evidence doesn't decode")
	}
	status, message, svg := e.checked()
	poster, still := "", ""
	if posters {
		poster, still = `<svg xmlns="http://www.w3.org/2000/svg"><title>An older poster</title></svg>`, `<svg xmlns="http://www.w3.org/2000/svg"><title>An older still</title></svg>`
		message = readerPosterNote(message)
		if message != card.Reader.Message {
			t.Fatalf("the fixture's words aren't the ones the card shows: %q", message)
		}
	}
	reader := *card.Reader
	reader.Status, reader.Message = status, message
	card.Reader = &reader
	if edit != nil {
		edit(&card, &record)
	}
	older := strings.TrimPrefix(readerHash(readerJSON(struct {
		Evidence                       readerEvidence
		Status, Message, SVG, Template string
		Poster, Still                  string `json:",omitempty"`
		BugPanels                      string `json:",omitempty"`
	}{e, card.Reader.Status, card.Reader.Message, svg, readerIdentityTemplate, poster, still, ""})), "sha256:")
	if older == key {
		t.Fatal("the older renderer must give the evidence another identity")
	}
	base := "/reader/" + older
	card.Reader.Fingerprint, card.Reader.Page, card.Reader.SVG = "sha256:"+older, base+".html?h=0123456789abcdef", base+".svg"
	card.Poster = nil
	if posters {
		card.Poster = &PosterLinks{Animated: base + ".poster.svg", Still: base + ".still.svg"}
	}
	reader631Write(t, s.readerFile(older), readerJSON(record))
	if err := os.Remove(s.readerFile(key)); err != nil {
		t.Fatal(err)
	}
	snap.Projects[0] = card
	gz, err := gzipped(reader631JSON(t, snap))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.writeSnapshot(gz); err != nil {
		t.Fatal(err)
	}
	return card
}

// redraw674Rewrite changes the kept card in the snapshot on disk.
func redraw674Rewrite(t *testing.T, s *Server, edit func(*Project)) {
	t.Helper()
	snap := redraw674Saved(t, s)
	edit(&snap.Projects[0])
	gz, err := gzipped(reader631JSON(t, snap))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.writeSnapshot(gz); err != nil {
		t.Fatal(err)
	}
}

// redraw674URLs are every address a card links: its page, image and posters.
func redraw674URLs(p Project) []string {
	urls := []string{p.Reader.Page, p.Reader.SVG}
	if p.Poster != nil {
		urls = append(urls, p.Poster.Animated, p.Poster.Still)
	}
	return urls
}

func TestARestartRedrawsPagesAnOlderRendererDrew674(t *testing.T) {
	for _, posters := range []bool{true, false} {
		t.Run(fmt.Sprintf("older posters %t", posters), func(t *testing.T) {
			s, r, f, now := redraw674Kept(t)
			kept := redraw674Saved(t, s)
			older := redraw674Older(t, s, posters, nil)

			// Its first read of GitHub can keep its copy of the repository's
			// reads, as loadSources gives it on an actual restart.
			copied := *r
			cold := &Server{Cache: s.Cache, Repos: []*Repo{&copied}}
			cold.loadSnapshot()
			if w := reader631GET(cold, "GET", "/api/state.json", ""); w.Code != 200 {
				t.Fatalf("a restart after a change to how pages are drawn served %d: %s", w.Code, w.Body.String())
			}
			served := cache730State(t, cold)
			got := readerRecoveryProject(t, served, r.Name, f.Dir)
			if *got.Reader != *now.Reader || !reflect.DeepEqual(got.Poster, now.Poster) || got.ReaderEvidence != now.ReaderEvidence {
				t.Fatalf("the redrawn card isn't the current renderer's:\n got %+v %+v\nwant %+v %+v", got.Reader, got.Poster, now.Reader, now.Poster)
			}
			if !reflect.DeepEqual(served.Totals, kept.Totals) || got.States != now.States || got.Fingerprint != now.Fingerprint || got.Passed != now.Passed {
				t.Fatalf("redrawing changed what the snapshot counts: %+v", served.Totals)
			}
			// The links resolve, to exactly the current renderer's bytes and
			// entity tags, and the page names the redrawn images.
			reader631Chart(t, cold, reader631Presentation(*got.Reader), f.Report.Reader.Chart)
			for _, url := range redraw674URLs(now) {
				want, w := reader631GET(s, "GET", url, ""), reader631GET(cold, "GET", url, "")
				if w.Code != 200 || w.Body.String() != want.Body.String() || w.Header().Get("ETag") != want.Header().Get("ETag") {
					t.Fatalf("%s doesn't serve the current renderer's bytes: %d", url, w.Code)
				}
			}
			page := reader631GET(cold, "GET", now.Reader.Page, "").Body.String()
			for _, url := range redraw674URLs(older) {
				if w := reader631GET(cold, "GET", url, ""); w.Code != 404 {
					t.Fatalf("the older identity still serves %s: %d", url, w.Code)
				}
				if strings.Contains(page, strings.TrimPrefix(older.Reader.Fingerprint, "sha256:")) {
					t.Fatal("the redrawn page links the older identity")
				}
			}
			// The evidence is kept under its identity now, and the snapshot
			// saved at the restart names it, so the next restart restores it
			// as it is, and so does the first read of GitHub.
			if _, err := os.Stat(cold.readerFile(strings.TrimPrefix(now.Reader.Fingerprint, "sha256:"))); err != nil {
				t.Fatalf("the redrawn page's evidence isn't kept under its identity: %v", err)
			}
			if p := readerRecoveryProject(t, redraw674Saved(t, cold), r.Name, f.Dir); *p.Reader != *now.Reader || !reflect.DeepEqual(p.Poster, now.Poster) {
				t.Fatalf("the saved snapshot still names the older identity: %+v", p.Reader)
			}
			again := &Server{Cache: s.Cache, Repos: []*Repo{{Name: r.Name}}}
			again.loadSnapshot()
			if p := readerRecoveryProject(t, cache730State(t, again), r.Name, f.Dir); *p.Reader != *now.Reader {
				t.Fatalf("the next restart changed the redrawn card: %+v", p.Reader)
			}
			if err := cold.readReceipts(t.Context(), &copied); err != nil {
				t.Fatal(err)
			}
			if copied.src.receipts.retry {
				t.Fatal("a redrawn page's evidence was read again from GitHub")
			}
			if p := readerRecoveryProject(t, cold.assemble(time.Now()), r.Name, f.Dir); *p.Reader != *now.Reader || p.ReaderEvidence != now.ReaderEvidence {
				t.Fatalf("the first read of GitHub lost the redrawn card: %+v", p.Reader)
			}
		})
	}
}

func TestARestartRefusesDamagedOrMismatchedEvidenceAfterARendererChange674(t *testing.T) {
	other := strings.Repeat("f", 64)
	for _, tc := range []struct {
		name    string
		edit    func(*Project, *readerEvidence)
		links   func(*Project)
		damaged bool
	}{
		{name: "damaged", damaged: true},
		{name: "another receipt's report", edit: func(_ *Project, e *readerEvidence) {
			// It validates, as a receipt of its own: only the card's digest
			// tells it from the evidence the card was drawn from.
			e.Report.Decision = "another receipt's decision"
			e.Report.Fingerprint = verify.Fingerprint(*e.Report)
		}},
		{name: "another commit", edit: func(_ *Project, e *readerEvidence) { e.Commit = strings.Repeat("e", 40) }},
		{name: "obsolete format", edit: func(_ *Project, e *readerEvidence) { e.Format = "0: an obsolete reader record" }},
		{name: "changed outcome", edit: func(p *Project, _ *readerEvidence) { p.Reader.Status = "too_large" }},
		{name: "changed words", edit: func(p *Project, _ *readerEvidence) {
			p.Reader.Message = "Checked bounded model; an older check said something else. This adds no proof claim."
		}},
		{name: "saved before #674", edit: func(p *Project, _ *readerEvidence) { p.ReaderEvidence = "" }},
		// A card whose links don't name its own identity wasn't published
		// as the dashboard publishes cards.
		{name: "an identity its page doesn't name", links: func(p *Project) { p.Reader.Fingerprint = "sha256:" + other }},
		{name: "a page that isn't one", links: func(p *Project) {
			p.Reader.Page = "/reader/" + strings.TrimPrefix(p.Reader.Fingerprint, "sha256:") + ".svg"
		}},
		{name: "an image of another identity", links: func(p *Project) { p.Reader.SVG = "/reader/" + other + ".svg" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, r, f, _ := redraw674Kept(t)
			older := redraw674Older(t, s, true, tc.edit)
			if tc.damaged {
				reader631Write(t, s.readerFile(strings.TrimPrefix(older.Reader.Fingerprint, "sha256:")), []byte("corrupt reader cache entry"))
			}
			if tc.links != nil {
				redraw674Rewrite(t, s, tc.links)
			}
			cold := &Server{Cache: s.Cache, Repos: []*Repo{{Name: r.Name}}}
			cold.loadSnapshot()
			if w := reader631GET(cold, "GET", "/api/state.json", ""); w.Code != 503 || len(cold.state) != 0 {
				t.Fatalf("a restart served the last snapshot over evidence it must refuse: %d", w.Code)
			}
			for _, url := range redraw674URLs(older) {
				if w := reader631GET(cold, "GET", url, ""); w.Code != 404 {
					t.Fatalf("refused evidence serves %s: %d", url, w.Code)
				}
			}
			// As before #674: the project keeps a diagnostic without results,
			// and the first read of GitHub reads its archive again.
			bad := readerRecoveryProject(t, cold.assemble(time.Now()), r.Name, f.Dir)
			readerRecoveryNoResults(t, bad)
			if bad.Reader.Status != "cached_evidence" || !cold.Repos[0].src.receipts.retry {
				t.Fatalf("refused evidence lost its diagnostic or its retry: %+v", bad.Reader)
			}
		})
	}
}

func TestARestartWithTheSameRendererChangesNothing674(t *testing.T) {
	s, r, f, now := redraw674Kept(t)
	kept := redraw674Saved(t, s)
	readers := redraw674Files(t, filepath.Join(s.Cache, "readers"))
	cold := &Server{Cache: s.Cache, Repos: []*Repo{{Name: r.Name}}}
	cold.loadSnapshot()
	served := cache730State(t, cold)
	if !reflect.DeepEqual(served.Projects, kept.Projects) || !reflect.DeepEqual(served.Totals, kept.Totals) {
		t.Fatalf("a restart with the same renderer changed the kept cards:\n got %+v\nwant %+v", served.Projects, kept.Projects)
	}
	reader631Chart(t, cold, reader631Presentation(*now.Reader), f.Report.Reader.Chart)
	for _, url := range redraw674URLs(now) {
		want, w := reader631GET(s, "GET", url, ""), reader631GET(cold, "GET", url, "")
		if w.Code != 200 || w.Body.String() != want.Body.String() || w.Header().Get("ETag") != want.Header().Get("ETag") {
			t.Fatalf("%s changed across a restart: %d", url, w.Code)
		}
	}
	if !reflect.DeepEqual(redraw674Files(t, filepath.Join(s.Cache, "readers")), readers) {
		t.Fatal("a restart with the same renderer rewrote reader evidence")
	}
}

// A card without a chart has no image or posters, and its page is drawn
// again the same way, with no image link to carry (#674). A restart doesn't
// recompute the identity an older renderer gave a page, so here it's any
// other one.
func TestARestartRedrawsACardWithoutAChart674(t *testing.T) {
	f := reader631FixtureFor(t, 3, "Ready")
	delete(f.Files, ".invariant/view.json")
	f.Report.Reader.Chart = nil
	f.Report.Reader.Unavailable = &verify.ReaderDiagnostic{Code: "missing_view", Message: "No reader chart is available. Supply .invariant/view.json and verify again."}
	f.bind(t)
	r := reader631Repo(t, "owner/redraw", strings.Repeat("d", 40), 674, []reader631Fixture{f}, reader631Archive(t, []reader631Fixture{f}, nil))
	s := &Server{Repos: []*Repo{r}, Cache: t.TempDir()}
	reader631Load(t, s, r)
	now := readerRecoveryProject(t, redraw674Saved(t, s), r.Name, f.Dir)
	if now.Reader.Status != "missing_view" || now.Reader.SVG != "" || now.Poster != nil || now.ReaderEvidence == "" {
		t.Fatalf("the kept card needs no chart and its evidence's digest: %+v %+v", now.Reader, now.Poster)
	}
	key := strings.TrimPrefix(now.Reader.Fingerprint, "sha256:")
	other := strings.TrimPrefix(readerHash([]byte("an older renderer drew "+key)), "sha256:")
	b, err := os.ReadFile(s.readerFile(key))
	if err != nil {
		t.Fatal(err)
	}
	reader631Write(t, s.readerFile(other), b)
	if err := os.Remove(s.readerFile(key)); err != nil {
		t.Fatal(err)
	}
	older := "/reader/" + other + ".html?h=0123456789abcdef"
	redraw674Rewrite(t, s, func(p *Project) { p.Reader.Fingerprint, p.Reader.Page = "sha256:"+other, older })
	cold := &Server{Cache: s.Cache, Repos: []*Repo{{Name: r.Name}}}
	cold.loadSnapshot()
	if w := reader631GET(cold, "GET", "/api/state.json", ""); w.Code != 200 {
		t.Fatalf("a restart after a change to how a card without a chart is drawn served %d", w.Code)
	}
	if got := readerRecoveryProject(t, cache730State(t, cold), r.Name, f.Dir); *got.Reader != *now.Reader || got.Poster != nil || got.ReaderEvidence != now.ReaderEvidence {
		t.Fatalf("the redrawn card isn't the current one:\n got %+v\nwant %+v", got.Reader, now.Reader)
	}
	if w, want := reader631GET(cold, "GET", now.Reader.Page, ""), reader631GET(s, "GET", now.Reader.Page, ""); w.Code != 200 || w.Body.String() != want.Body.String() {
		t.Fatalf("the redrawn page isn't the current one: %d", w.Code)
	}
	if w := reader631GET(cold, "GET", older, ""); w.Code != 404 {
		t.Fatalf("the older identity still serves its page: %d", w.Code)
	}
}

// The first restart of a dashboard that keeps digests, on a snapshot saved
// before it did, names each card's evidence once the card is restored as it
// was, so the next change to how pages are drawn is redrawn at once (#674).
func TestASnapshotSavedBefore674NamesItsEvidenceAtItsFirstRestart674(t *testing.T) {
	s, r, f, now := redraw674Kept(t)
	redraw674Rewrite(t, s, func(p *Project) { p.ReaderEvidence = "" })
	cold := &Server{Cache: s.Cache, Repos: []*Repo{{Name: r.Name}}}
	cold.loadSnapshot()
	if p := readerRecoveryProject(t, cache730State(t, cold), r.Name, f.Dir); *p.Reader != *now.Reader || p.ReaderEvidence != now.ReaderEvidence {
		t.Fatalf("the restored card doesn't name its evidence: %q", p.ReaderEvidence)
	}
	if p := readerRecoveryProject(t, redraw674Saved(t, cold), r.Name, f.Dir); p.ReaderEvidence != now.ReaderEvidence {
		t.Fatalf("the snapshot saved at the restart doesn't name its evidence: %q", p.ReaderEvidence)
	}
	redraw674Older(t, s, true, nil)
	again := &Server{Cache: s.Cache, Repos: []*Repo{{Name: r.Name}}}
	again.loadSnapshot()
	if w := reader631GET(again, "GET", "/api/state.json", ""); w.Code != 200 {
		t.Fatalf("the next change to how pages are drawn served %d", w.Code)
	}
	if p := readerRecoveryProject(t, cache730State(t, again), r.Name, f.Dir); *p.Reader != *now.Reader {
		t.Fatalf("the redrawn card isn't the current one: %+v", p.Reader)
	}
}

// redraw674Files is each file in dir, by name.
func redraw674Files(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = string(b)
	}
	return out
}

// redraw674Elder gives a proposal comparison or option preview card another
// identity, as an older renderer would have, with links to match, and keeps
// its record under that identity in place of the current one. It returns the
// older presentation.
func redraw674Elder(t *testing.T, s *Server, p *ReaderPresentation, posters **PosterLinks) ReaderPresentation {
	t.Helper()
	key := strings.TrimPrefix(p.Fingerprint, "sha256:")
	file := cache730FileName(s, *p)
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	other := strings.TrimPrefix(readerHash([]byte("an older renderer drew "+key)), "sha256:")
	base := "/reader/" + other
	p.Fingerprint, p.Page = "sha256:"+other, base+".html"
	if p.SVG != "" {
		p.SVG = base + ".svg"
	}
	if *posters != nil {
		*posters = &PosterLinks{Animated: base + ".poster.svg", Still: base + ".still.svg"}
	}
	reader631Write(t, cache730FileName(s, *p), b)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	return *p
}

// redraw674ElderProposals gives every comparison and option card in snap an
// older identity with redraw674Elder, and returns the older presentations.
func redraw674ElderProposals(t *testing.T, s *Server, snap *Snapshot) []ReaderPresentation {
	t.Helper()
	var older []ReaderPresentation
	for i := range snap.Issues {
		w := snap.Issues[i].Waiting
		if w == nil {
			continue
		}
		if w.Reader != nil {
			older = append(older, redraw674Elder(t, s, w.Reader, &w.Posters))
		}
		for j := range w.Forks {
			for k := range w.Forks[j].Options {
				if o := &w.Forks[j].Options[k]; o.Reader != nil {
					older = append(older, redraw674Elder(t, s, o.Reader, &o.Posters))
				}
			}
		}
	}
	return older
}

// A proposal's comparison and its options' previews are drawn again the same
// way. Their records are checked against the card itself, so the identity an
// older renderer gave a page needn't be recomputed: here it's any other one.
func TestARestartRedrawsProposalAndOptionPages674(t *testing.T) {
	s, c, _ := cache730Fixture(t)
	snap := cache730Snapshot(t, s)
	refs := cache730Refs(snap)
	if len(refs) != 3 {
		t.Fatalf("the fixture has a comparison and two options: %+v", refs)
	}
	bodies := cache730Bodies(t, s, refs)
	older := redraw674ElderProposals(t, s, &snap)
	if len(older) != len(refs) {
		t.Fatalf("gave %d of %d pages an older identity", len(older), len(refs))
	}
	gz, err := gzipped(readerJSON(snap))
	if err != nil {
		t.Fatal(err)
	}
	s.saveSnapshot(gz)

	cold := &Server{Cache: s.Cache, Repos: []*Repo{{Name: c.Repo}}}
	cold.loadSnapshot()
	got := cache730State(t, cold)
	if !reflect.DeepEqual(cache730Refs(got), refs) {
		t.Fatalf("the redrawn pages aren't the current renderer's:\n got %+v\nwant %+v", cache730Refs(got), refs)
	}
	cache730SameBodies(t, cold, bodies)
	for _, p := range older {
		for _, url := range []string{p.Page, p.SVG} {
			if url != "" {
				if w := reader631GET(cold, "GET", url, ""); w.Code != 404 {
					t.Fatalf("the older identity still serves %s: %d", url, w.Code)
				}
			}
		}
	}
	// Each page was built once, and its record written once under its
	// identity now; the older files went when the restored snapshot was
	// saved. The next restart restores them as they are.
	cache730DiskMatches(t, cold, got)
	cache730WantWork(t, cold, [3]uint64{1, 2, 3})
	// Once written, a redrawn page's record is let go, as every written
	// record is (#979).
	cold.proposals.mu.Lock()
	for _, entry := range cold.proposals.entries {
		if entry.record != nil || entry.saved != cold.proposalFile(entry) {
			t.Errorf("a redrawn page kept its record after writing it to %q", entry.saved)
		}
	}
	cold.proposals.mu.Unlock()
	again := &Server{Cache: s.Cache, Repos: []*Repo{{Name: c.Repo}}}
	again.loadSnapshot()
	if !reflect.DeepEqual(cache730Refs(cache730State(t, again)), refs) {
		t.Fatal("the next restart changed a redrawn page")
	}
	cache730WantWork(t, again, [3]uint64{1, 2, 0})

	// A record that isn't the one its card shows still gets the isolated
	// diagnostic, whatever identity the card names.
	snap = cache730State(t, again)
	w := cache730Issue(t, &snap, c.Repo, 730).Waiting
	key := strings.TrimPrefix(w.Reader.Fingerprint, "sha256:")
	other := cache730Clone(t, c)
	other.Proposal.Name += " another record"
	redraw674Elder(t, s, w.Reader, &w.Posters)
	reader631Write(t, again.comparisonFile(strings.TrimPrefix(w.Reader.Fingerprint, "sha256:")), readerJSON(other))
	if gz, err = gzipped(readerJSON(snap)); err != nil {
		t.Fatal(err)
	}
	s.saveSnapshot(gz)
	damaged := &Server{Cache: s.Cache, Repos: []*Repo{{Name: c.Repo}}}
	damaged.loadSnapshot()
	restored := cache730State(t, damaged)
	if d := cache730Issue(t, &restored, c.Repo, 730).Waiting.Reader; d == nil || d.Status != "cached_evidence" || d.SVG != "" || "sha256:"+key == d.Fingerprint {
		t.Fatalf("a record that isn't its card's was redrawn: %+v", d)
	}

	// Nor is the card's own record drawn again when it draws another
	// outcome than the card shows: the comparison waits for its next check.
	snap = cache730State(t, again)
	w = cache730Issue(t, &snap, c.Repo, 730).Waiting
	key = strings.TrimPrefix(w.Reader.Fingerprint, "sha256:")
	reader631Write(t, again.comparisonFile(key), readerJSON(c))
	redraw674Elder(t, s, w.Reader, &w.Posters)
	w.Reader.Status = "too_large"
	if gz, err = gzipped(readerJSON(snap)); err != nil {
		t.Fatal(err)
	}
	s.saveSnapshot(gz)
	outcome := &Server{Cache: s.Cache, Repos: []*Repo{{Name: c.Repo}}}
	outcome.loadSnapshot()
	restored = cache730State(t, outcome)
	if d := cache730Issue(t, &restored, c.Repo, 730).Waiting.Reader; d == nil || d.Status != "cached_evidence" || "sha256:"+key == d.Fingerprint {
		t.Fatalf("a record that draws another outcome than its card was redrawn: %+v", d)
	}
}

// One deploy draws every kind of page differently at once. A restart then
// serves a merged project's page, a proposal's comparison and its options'
// previews at once, each under its identity now. Nothing the restored
// snapshot or any page it serves links names an older identity, and every
// link resolves, followed from the snapshot through each page it reaches.
func TestARestartRedrawsEveryKindOfPageAtOnceAndEveryLinkResolves674(t *testing.T) {
	s, c, _ := cache730Fixture(t)
	f := reader631FixtureFor(t, 3, "Ready")
	r := reader631Repo(t, "owner/redraw", strings.Repeat("d", 40), 674, []reader631Fixture{f}, reader631Archive(t, []reader631Fixture{f}, nil))
	s.Repos = append(s.Repos, r)
	if err := s.readReceipts(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	cache730Snapshot(t, s)
	refs := cache730Refs(cache730State(t, s))
	if len(refs) != 4 {
		t.Fatalf("the fixture has a project's page, a comparison and two options: %+v", refs)
	}
	bodies := cache730Bodies(t, s, refs)
	project := redraw674Older(t, s, true, nil)
	snap := redraw674Saved(t, s)
	older := append(redraw674ElderProposals(t, s, &snap), *project.Reader)
	if len(older) != len(refs) {
		t.Fatalf("gave %d of %d pages an older identity", len(older), len(refs))
	}
	gz, err := gzipped(reader631JSON(t, snap))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.writeSnapshot(gz); err != nil {
		t.Fatal(err)
	}

	copied := *r
	cold := &Server{Cache: s.Cache, Repos: []*Repo{{Name: c.Repo}, &copied}}
	cold.loadSnapshot()
	restored := cache730State(t, cold)
	if got := cache730Refs(restored); !reflect.DeepEqual(got, refs) {
		t.Fatalf("the restart didn't serve every page as it's drawn now:\n got %+v\nwant %+v", got, refs)
	}
	cache730SameBodies(t, cold, bodies)
	link := regexp.MustCompile(`/reader/[0-9a-f]{64}\.(?:html|json|svg|poster\.svg|still\.svg)(?:\?h=[0-9a-f]{16})?`)
	state := reader631GET(cold, "GET", "/api/state.json", "").Body.String()
	stale := func(where, body string) {
		for _, p := range older {
			if key := strings.TrimPrefix(p.Fingerprint, "sha256:"); strings.Contains(body, key) {
				t.Fatalf("%s names the older identity %s", where, key)
			}
		}
	}
	stale("the restored snapshot", state)
	followed, next := map[string]bool{}, link.FindAllString(state, -1)
	for len(next) > 0 {
		url := next[0]
		next = next[1:]
		if followed[url] {
			continue
		}
		followed[url] = true
		w := reader631GET(cold, "GET", url, "")
		if w.Code != 200 {
			t.Fatalf("%s doesn't resolve after the restart: %d", url, w.Code)
		}
		stale(url, w.Body.String())
		next = append(next, link.FindAllString(w.Body.String(), -1)...)
	}
	// The links followed reach every page, image and poster the cards name.
	var named []string
	posters := func(p *PosterLinks) {
		if p != nil {
			named = append(named, p.Animated, p.Still)
		}
	}
	for _, p := range refs {
		named = append(named, p.Page)
		if p.SVG != "" {
			named = append(named, p.SVG)
		}
	}
	for _, p := range restored.Projects {
		posters(p.Poster)
	}
	for _, is := range restored.Issues {
		if w := is.Waiting; w != nil {
			posters(w.Posters)
			for _, q := range w.Forks {
				for _, o := range q.Options {
					posters(o.Posters)
				}
			}
		}
	}
	for _, url := range named {
		if !followed[url] {
			t.Fatalf("no link reached %s", url)
		}
	}
	t.Logf("followed %d links from the restored snapshot, %d of them named by its cards", len(followed), len(named))
	for _, p := range older {
		for _, url := range []string{p.Page, p.SVG} {
			if url != "" {
				if w := reader631GET(cold, "GET", url, ""); w.Code != 404 {
					t.Fatalf("the older identity still serves %s: %d", url, w.Code)
				}
			}
		}
	}
}
