package repository

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDraftDocumentsNeedNoCheckContract(t *testing.T) {
	root := repo461(t, nil)
	write461(t, root, Path, `{"current_state":["SPEC.md","README.md"],"parts":"not a check contract"}`)
	commit := commit461(t, root)
	d, err := ReadDraftDocuments(t.Context(), root, commit)
	if err != nil || len(d.Documents) != 2 || len(d.Omissions) != 0 || d.Commit != commit {
		t.Fatalf("context-only capture: %+v, %v", d, err)
	}
	if _, err := Load(t.Context(), root, commit); err == nil {
		t.Fatal("fixture unexpectedly supplies repository-check authority")
	}
	write461(t, root, "SPEC.md", "Changed source\n")
	commit461(t, root)
	d, err = ReadDraftDocuments(t.Context(), root, commit)
	if err != nil || string(d.Documents[0].Text) != "The current application.\n" {
		t.Fatalf("capture followed HEAD: %+v, %v", d, err)
	}
}

func TestDraftManifestLimitsAndMalformedDeclarations(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		omitted    bool
	}{
		{"inclusive", `{"current_state":["SPEC.md"]}` + strings.Repeat(" ", DraftDocumentLimit-len(`{"current_state":["SPEC.md"]}`)), false},
		{"too large", `{"current_state":["SPEC.md"]}` + strings.Repeat(" ", DraftDocumentLimit), true},
		{"duplicate key", `{"current_state":[],"current_state":["SPEC.md"]}`, true},
		{"null entry", `{"current_state":[null]}`, true},
		{"invalid UTF-8", "{\"current_state\":[]}\xff", true},
		{"control", "{\"current_state\":[]}\x00", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := repo461(t, nil)
			write461(t, root, Path, tc.text)
			d, err := ReadDraftDocuments(t.Context(), root, commit461(t, root))
			if err != nil {
				t.Fatal(err)
			}
			if tc.omitted {
				if len(d.Documents) != 0 || len(d.Omissions) != 1 || d.Omissions[0].Path != Path || d.Omissions[0].Reason == "" {
					t.Fatalf("manifest omission lost: %+v", d)
				}
			} else if len(d.Documents) != 1 || len(d.Omissions) != 0 {
				t.Fatalf("inclusive manifest limit: %+v", d)
			}
		})
	}
}

func TestDraftDocumentsStopOnGitFailures(t *testing.T) {
	root := repo461(t, nil)
	write461(t, root, Path, `{"current_state":["SPEC.md"]}`)
	commit := commit461(t, root)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := ReadDraftDocuments(ctx, root, commit); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation became omission: %v", err)
	}
	if d, err := ReadDraftDocuments(t.Context(), root, strings.Repeat("f", 40)); err == nil || d != nil {
		t.Fatalf("bad commit became context: %+v, %v", d, err)
	}
	oid := git461(t, root, "rev-parse", commit+":SPEC.md")
	if err := os.Remove(filepath.Join(root, ".git", "objects", oid[:2], oid[2:])); err != nil {
		t.Fatal(err)
	}
	if d, err := ReadDraftDocuments(t.Context(), root, commit); err == nil || d != nil {
		t.Fatalf("missing blob became an omitted file: %+v, %v", d, err)
	}
}
