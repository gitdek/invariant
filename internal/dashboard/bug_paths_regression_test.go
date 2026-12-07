package dashboard

import (
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/verify"
)

func TestKnownBugReceiptRejectsSwappedOriginalTrace(t *testing.T) {
	f := dashboard669Fixture(t)
	e := receipt723Evidence(t, f)
	original := verify.Fingerprint(*f.Report)
	e.Report.Bugs[0].Counterexample, e.Report.Bugs[1].Counterexample = e.Report.Bugs[1].Counterexample, e.Report.Bugs[0].Counterexample
	if verify.Fingerprint(*e.Report) != original {
		t.Fatal("explanation entered verification identity")
	}
	status, _, svg := e.checked()
	if status != "snapshot_mismatch" || svg != "" {
		t.Fatal("swapped original traces supplied a checked path", status)
	}
}

func TestKnownBugRecoveryRejectsResealedForeignSnapshot(t *testing.T) {
	f := dashboard669Limited(t)
	r := reader631Repo(t, "owner/path-binding", strings.Repeat("8", 40), 669, []reader631Fixture{f}, reader631Archive(t, []reader631Fixture{f}, nil))
	s := &Server{Repos: []*Repo{r}, Cache: t.TempDir()}
	_ = reader631Load(t, s, r)
	e := receipt723Evidence(t, f)
	e.Repo = r.Name
	e.Report.Reader.Limitation.BugPaths[0].Snapshot.Model = "sha256:" + strings.Repeat("9", 64)
	copyReader := *e.Report.Reader
	copyReader.Fingerprint = ""
	e.Report.Reader.Fingerprint = readerHash(readerJSON(struct {
		Reader verify.Reader `json:"reader"`
		Lock   project.Lock  `json:"lock"`
	}{copyReader, e.Lock}))
	e.Artifacts.JSON = reader631JSON(t, e.Report.Reader)
	p := s.keepReader(e)
	if p.Status != "snapshot_mismatch" || p.SVG != "" {
		t.Fatal("foreign path became current evidence", p)
	}
	cold := &Server{Cache: s.Cache, Repos: []*Repo{{Name: r.Name}}}
	cold.loadSnapshot()
	page := reader631GET(cold, "GET", p.Page, "")
	if page.Code == 200 && strings.Contains(page.Body.String(), `data-bug-path=`) {
		t.Fatal("restart fabricated a path from rejected evidence")
	}
}
