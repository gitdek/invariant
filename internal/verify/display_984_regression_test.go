package verify_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/verify"
)

func TestDisplay984RejectsRecombinedScopesAndPaths(t *testing.T) {
	tc := paths984Tools(t)
	dir := paths984BugProject(t)
	view := strings.Replace(reader944PartitionView(502), `"version":1`, `"version":1,"display_bounds":{"Limit":"2"}`, 1)
	reader615Write(t, filepath.Join(dir, ".invariant/view.json"), view)
	r := reader615Run(t, dir, tc, true)
	if r.Reader == nil || r.Reader.Display == nil {
		t.Fatalf("missing original display evidence: %+v", r.Reader)
	}
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.ValidateDisplay(p.Lock, []byte(view)); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*verify.Report){
		"original count":        func(r *verify.Report) { r.Reader.Display.Original.Counts["tlc_states"] = 3 },
		"display scope":         func(r *verify.Report) { r.Reader.Display.Shown.Bounds["Limit"] = "3" },
		"witness trace":         func(r *verify.Report) { r.Reader.Display.Paths[0].Trace.States[1].TLA["n"] = "2" },
		"bug scope":             func(r *verify.Report) { r.Reader.Display.BugPaths[0].Source.Config.Constants["Limit"] = "2" },
		"stripped original bug": func(r *verify.Report) { r.Reader.Limitation.BugPaths = nil },
	} {
		t.Run(name, func(t *testing.T) {
			var copy verify.Report
			if err := json.Unmarshal(reader615JSON(t, r), &copy); err != nil {
				t.Fatal(err)
			}
			edit(&copy)
			if err := copy.ValidateDisplay(p.Lock, []byte(view)); err == nil {
				t.Fatal("recombined display evidence was accepted")
			}
			if verify.Fingerprint(copy) != r.Fingerprint {
				t.Fatal("explanatory evidence entered verification identity")
			}
		})
	}
}

func TestDisplay984HistoricalWitnessDoesNotAcquireTrace(t *testing.T) {
	const old = `{"name":"Reached","says":"Can reach it.","reached":true,"steps":1}`
	var w verify.Witness
	if err := json.Unmarshal([]byte(old), &w); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(w)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != old {
		t.Fatalf("historical witness changed: %s", b)
	}
}
