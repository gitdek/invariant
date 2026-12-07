package synth

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/project"
)

// The driver's review lists every file that declares the explorer, whatever
// its build constraints. A gate on another machine builds the files for its
// own architecture, so a review that read only the files this machine builds
// would never name the step file that gate explores, and for an explorer
// without Try the review is the only check of its steps (D-0522, #960).
func TestTheReviewListsTheExplorerForEveryArchitecture960(t *testing.T) {
	const approves = `{"approved":true,"text":"I read the explorer and its operation bindings."}`
	source, err := os.ReadFile("../../examples/03-log-buffer/logbuffer/explore.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(source), "func Try(") != 1 {
		t.Fatal("the fixture must contain the Try declaration to move")
	}
	files := map[string]string{
		"explore.go":     strings.Replace(string(source), "func Try(", "func tryEvery(", 1),
		"steps_amd64.go": "package logbuffer\n\n// Try is every step, as an amd64 build explores it.\nvar Try = tryEvery\n",
		"steps_arm64.go": "package logbuffer\n\n// Try is every step, as an arm64 build explores it.\nvar Try = tryEvery\n",
	}
	dir := filepath.Join(t.TempDir(), "project")
	if err := copyDir("../../examples/03-log-buffer", dir); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, "logbuffer", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"logbuffer/explore.go", "logbuffer/steps_amd64.go", "logbuffer/steps_arm64.go"}
	if got, err := reviewFiles(p); err != nil || !slices.Equal(got, want) {
		t.Fatalf("reviewFiles = %q, %v; want every file that declares the explorer, %q", got, err, want)
	}
	named := map[string]string{}
	for name, body := range files {
		named["logbuffer/"+name] = body
	}
	b := &review933Backend{t: t, summary: approves, outcome: "success", files: named}
	r, err := ReviewDriver(t.Context(), b, dir, filepath.Join(t.TempDir(), "review.jsonl"))
	if err != nil || b.calls != 1 || r == nil || r.Of != "explorer" || !review933Approved(t, r) {
		t.Fatalf("the explorer wasn't reviewed with every file that declares it: result=%+v error=%v calls=%d", r, err, b.calls)
	}
}
