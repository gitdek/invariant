package synth

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewResultRejectsAmbiguousFields(t *testing.T) {
	for _, response := range []string{
		`{"approved":false,"\u0061pproved":true,"text":"Checked."}`,
		`{"approved":true,"text":"Finding.","text":"Checked."}`,
		`{"approved":true,"Approved":false,"text":"Checked."}`,
		`{"approved":true,"text":null}`,
		`{"approved":true,"text":42}`,
		"```json\n{\"approved\":true,\"text\":\"Checked.\"}\n```\ntrailing prose",
	} {
		t.Run(response, func(t *testing.T) {
			var job Job
			r, err := ReviewDriver(t.Context(), reviewer{job: &job, answer: response}, "../../examples/04-api-rate-limiter", filepath.Join(t.TempDir(), "review.jsonl"))
			if err == nil || r == nil || r.Approved || r.Usage.CostUSD != 0.12 || !strings.Contains(r.Text, "didn't finish") {
				t.Fatalf("ambiguous review lost its failure or spend: %+v, %v", r, err)
			}
		})
	}
	approved, text, err := reviewResult("\r\n```json\r\n{\"approved\":true,\"text\":\"Checked.\"}\r\n```\r\n")
	if err != nil || !approved || text != "Checked." {
		t.Fatalf("a single JSON fence with CRLF: %v, %q, %v", approved, text, err)
	}
}

func TestReviewCannotApproveAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var job Job
	r, err := ReviewDriver(ctx, reviewer{job: &job}, "../../examples/04-api-rate-limiter", filepath.Join(t.TempDir(), "review.jsonl"))
	if err == nil || r == nil || r.Approved || r.Usage.CostUSD != 0.12 {
		t.Fatalf("canceled review approved or lost usage: %+v, %v", r, err)
	}
}

func TestExplorerReviewDiscoveryMustComplete(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		fails        bool
	}{
		{"syntax error", "package logbuffer\nfunc Init(\n", true},
		{"incomplete declarations", "package logbuffer\nfunc Init() State { return State{} }\n", true},
		{"comment and methods are not an explorer", "package logbuffer\n/*\nfunc Init() State { return State{} }\nfunc Try() {}\n*/\ntype fixture int\nfunc (fixture) Init() {}\nfunc (fixture) Try() {}\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "project")
			if err := copyDir("../../examples/03-log-buffer", dir); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "logbuffer", "explore.go"), []byte(tc.source), 0o644); err != nil {
				t.Fatal(err)
			}
			var job Job
			r, err := ReviewDriver(t.Context(), reviewer{job: &job}, dir, filepath.Join(t.TempDir(), "review.jsonl"))
			if job.Workspace != "" || (err != nil) != tc.fails {
				t.Fatalf("discovery ran a reviewer or returned the wrong result: %+v, %v", job, err)
			}
			if tc.fails && (r == nil || r.Approved || r.Of != "explorer" || r.Text == "") {
				t.Fatalf("discovery failure lost its hold: %+v", r)
			}
			if !tc.fails && r != nil {
				t.Fatalf("a package with no explorer needs no review: %+v", r)
			}
		})
	}
}

func TestExplorerReviewRequiresTheStagedDeclarations(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "project")
	if err := copyDir("../../examples/03-log-buffer", dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "logbuffer"), filepath.Join(dir, "sources")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("sources", filepath.Join(dir, "logbuffer")); err != nil {
		t.Fatal(err)
	}
	var job Job
	r, err := ReviewDriver(t.Context(), reviewer{job: &job}, dir, filepath.Join(t.TempDir(), "review.jsonl"))
	if err == nil || r == nil || r.Approved || r.Of != "explorer" || job.Workspace != "" {
		t.Fatalf("review ran without the declaration files it names: %+v, %v, %+v", r, err, job)
	}
}
