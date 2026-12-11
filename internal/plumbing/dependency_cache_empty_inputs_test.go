package plumbing

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/repository"
)

func TestDependencyCacheRequiresExplicitEmptyInputs1012(t *testing.T) {
	for _, language := range []string{"go", "python", "typescript"} {
		t.Run(language, func(t *testing.T) {
			for _, mode := range []string{"omitted", "null", "empty"} {
				t.Run(mode, func(t *testing.T) {
					part := part468(language, ".")
					part.Inputs, part.Lockfiles = []string{}, []string{}
					part.Commands["install"] = repository.Command{NotApplicable: "Only the standard library is used."}
					_, snapshot := snapshot468(t, []repository.Part{part}, nil)
					r := newRunner468(t)
					p := DependencyPreparer{CacheDir: t.TempDir(), Platform: "linux/amd64", Runner: r}
					first := prepare468(t, p, snapshot, part.Name).Artifacts()[part.Name]
					if first.Inputs == nil || len(first.Inputs) != 0 {
						t.Fatalf("no-install part must have explicit empty input evidence: %+v", first)
					}
					record := filepath.Join(p.CacheDir, strings.TrimPrefix(first.Key, "sha256:")+".json")
					data, err := os.ReadFile(record)
					if err != nil {
						t.Fatal(err)
					}
					var fields map[string]json.RawMessage
					if err := json.Unmarshal(data, &fields); err != nil {
						t.Fatal(err)
					}
					switch mode {
					case "omitted":
						delete(fields, "Inputs")
					case "null":
						fields["Inputs"] = json.RawMessage("null")
					}
					data, err = json.Marshal(fields)
					if err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(record, data, 0o600); err != nil {
						t.Fatal(err)
					}
					r.mu.Lock()
					delete(r.images, first.Image)
					inspections := len(r.inspections)
					r.mu.Unlock()
					session, err := p.Prepare(t.Context(), snapshot, []string{part.Name})
					if mode == "empty" {
						if err != nil || session == nil || len(r.installs) != 2 || len(r.inspections) != inspections+2 {
							t.Fatalf("explicit empty inputs must allow one inspected recovery: session=%v installs=%d inspections=%d error=%v", session, len(r.installs), len(r.inspections), err)
						}
						prepare468(t, p, snapshot, part.Name)
						if len(r.installs) != 2 {
							t.Fatal("recovered empty-input environment was not reused")
						}
						return
					}
					if err == nil || session != nil || len(r.installs) != 1 {
						t.Errorf("%s Inputs must fail without installing: session=%v installs=%d error=%v", mode, session, len(r.installs), err)
					}
					if len(r.inspections) != inspections {
						t.Error("incomplete input evidence reached image inspection")
					}
					got, err := os.ReadFile(record)
					if err != nil || !bytes.Equal(got, data) {
						t.Fatalf("incomplete cache record changed: read=%v got=%s want=%s", err, got, data)
					}
				})
			}
		})
	}
}
