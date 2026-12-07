package dashboard

import (
	"encoding/json"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/statechart"
)

func TestProjection944SavedVolumeRecovery(t *testing.T) {
	collectSooner944(t)
	tc, _ := reader603Tools(t)
	ws := t.TempDir()
	reader603Workspace(t, ws)
	include := strings.Replace(reader603Include, "====", "\\* "+strings.Repeat("x", 32<<20)+"\n====", 1)
	reader603Write(t, filepath.Join(ws, "Helper603.tla"), include)
	base, _, err := formalize.Check(t.Context(), ws, tc)
	if err != nil {
		t.Fatal(err)
	}
	authority := (formalize.Request{Previous: base}).CheckContext()
	reader603Write(t, filepath.Join(ws, "view.json"), strings.ReplaceAll(reader603View, "Working", "Revised"))
	p, report, err := formalize.CheckWithContext(t.Context(), ws, tc, authority)
	if err != nil {
		t.Fatal(err)
	}
	p.Baseline = authority.Baseline
	result := &formalize.Result{Proposal: p, Report: report, CheckContext: &authority}
	f := saved897FixtureFor(t, result)
	if len(f.payload) > statechart.MaxEvidenceBytes || len(f.companions) == 0 {
		t.Fatal("saved result did not use bounded companions")
	}
	var wire formalize.Result
	if err := json.Unmarshal(f.payload, &wire); err != nil || wire.Proposal.Reader.ComparisonRef == nil {
		t.Fatal("missing saved volume reference", err)
	}
	// A companion's exact bytes, not a newly calculated seal, decide recovery.
	for _, mode := range []string{"missing", "changed"} {
		t.Run(mode, func(t *testing.T) {
			var decoded formalize.Result
			if err := json.Unmarshal(f.payload, &decoded); err != nil {
				t.Fatal(err)
			}
			err := decoded.ResolveEvidence(func(name string) ([]byte, error) {
				b := f.companions[name]
				if mode == "missing" {
					return nil, nil
				}
				return append(append([]byte{}, b...), ' '), nil
			})
			if err == nil {
				t.Fatal("damaged saved companion was accepted")
			}
		})
	}
	// The dashboard reads the companions from the fixture's GitHub, not
	// from here (#979).
	f.companions = nil
	f.s.prepare()
	f.refresh(t)
	saved := saved897Healthy(t, f.s, f.ref, result).SavedDraft
	saved897Evidence(t, f.s, saved, f.payload)
	f.stop()
	cold := f.restart(t, saved897Author)
	saved897Evidence(t, cold, saved, f.payload)
}

func TestProjection944SavedQuestionRecovery(t *testing.T) {
	collectSooner944(t)
	tc, _ := reader603Tools(t)
	ws := t.TempDir()
	draft := preview639Draft(t, 1, nil)
	include := strings.Replace(reader603Include, "====", "\\* "+strings.Repeat("x", 32<<20)+"\n====", 1)
	for j := range 2 {
		preview639Input(draft, 0, j)["model"].(map[string]any)["includes"] = map[string]string{"Helper603.tla": include}
	}
	preview639Write(t, ws, draft)
	p := preview639Checked(t, ws, tc)
	result := &formalize.Result{Proposal: p, CheckContext: &formalize.CheckContext{}}
	f := saved897FixtureFor(t, result)
	if len(f.payload) > statechart.MaxEvidenceBytes || len(f.companions) != 2 {
		t.Fatal("complete questions did not retain independently fitting alternatives")
	}
	for name, b := range f.companions {
		if len(b) > statechart.MaxEvidenceBytes || !formalize.EvidenceCompanion(name) {
			t.Fatal("unbounded or unexpected preview companion", name)
		}
	}
	// The dashboard reads the companions from the fixture's GitHub, not
	// from here (#979).
	f.companions = nil
	f.s.prepare()
	f.refresh(t)
	saved := saved897Healthy(t, f.s, f.ref, result).SavedDraft
	saved897Evidence(t, f.s, saved, f.payload)
	f.stop()
	cold := f.restart(t, saved897Author)
	saved897Healthy(t, cold, f.ref, result)
	saved897Evidence(t, cold, saved, f.payload)
}

// collectSooner944 has the collector run at half its usual growth until the
// test ends (#979). A draft's 32 MiB source appears four times in its
// proposal, and the shared helpers decode the dashboard's whole state more
// than once, so at the usual growth the heap could reach twice the most these
// tests hold at once.
func collectSooner944(t *testing.T) {
	old := debug.SetGCPercent(50)
	t.Cleanup(func() { debug.SetGCPercent(old) })
}

// stop lets the warm server go before a restart starts the cold one, as a
// restarted dashboard's old process has, keeping only its cache directory.
// Both together held every source of the draft twice over (#979).
func (f *saved897Fixture) stop() {
	f.s = &Server{Cache: f.s.Cache}
}
