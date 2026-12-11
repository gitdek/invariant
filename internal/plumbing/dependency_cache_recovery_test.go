package plumbing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDependencyDockerAbsenceDiagnostic(t *testing.T) {
	image := hash468("missing environment")
	diagnostic := "Error response from daemon: No such image: " + image
	for _, tc := range []struct {
		name, output string
		status       int
		missing      bool
	}{
		{"daemon diagnostic", diagnostic, 1, true},
		{"array before diagnostic", "[]\n" + diagnostic, 1, true},
		{"array after diagnostic", diagnostic + "\n[]", 1, true},
		{"client diagnostic", "Error: No such image: " + image, 1, true},
		{"success with diagnostic", diagnostic, 0, false},
		{"identity suffix", diagnostic + "0", 1, false},
		{"identity prefix", strings.TrimSuffix(diagnostic, image) + image[:20], 1, false},
		{"quoted diagnostic", "checking response: " + diagnostic, 1, false},
		{"extra failure", diagnostic + "\nCannot connect to the Docker daemon", 1, false},
		{"malformed output", "not JSON\n" + diagnostic, 1, false},
		{"nonempty result", "[{}]\n" + diagnostic, 1, false},
		{"repeated diagnostic", diagnostic + "\n" + diagnostic, 1, false},
		{"no diagnostic", "[]", 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin := t.TempDir()
			quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
			script := "#!/bin/sh\n[ \"$#\" -eq 3 ] && [ \"$1\" = image ] && [ \"$2\" = inspect ] && [ \"$3\" = " + quote(image) + " ] || exit 91\n" +
				"printf '%s\\n' " + quote(tc.output) + " >&2\n" + fmt.Sprintf("exit %d\n", tc.status)
			if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			_, err := (&DockerDependencyRunner{}).Inspect(t.Context(), image, "linux/amd64")
			if err == nil || errors.Is(err, ErrDependencyImageNotFound) != tc.missing {
				t.Fatalf("absence classification = %v, want missing=%v", err, tc.missing)
			}
			if tc.status != 0 && !strings.Contains(err.Error(), tc.output) {
				t.Fatalf("inspection lost Docker's diagnostic: %v", err)
			}
		})
	}
}

func TestDependencyDockerInterruptedAbsenceDiagnostic(t *testing.T) {
	for _, deadline := range []bool{false, true} {
		t.Run(fmt.Sprintf("deadline=%v", deadline), func(t *testing.T) {
			bin := t.TempDir()
			marker := filepath.Join(bin, "started")
			image := hash468("interrupted inspection")
			quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
			script := "#!/bin/sh\nprintf '%s\\n' 'Error response from daemon: No such image: " + image + "' >&2\n" +
				": > " + quote(marker) + "\nexec sleep 30\n"
			if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := (&DockerDependencyRunner{}).Inspect(ctx, image, "linux/amd64")
				done <- err
			}()
			tick := time.NewTicker(5 * time.Millisecond)
			defer tick.Stop()
			for {
				if _, err := os.Stat(marker); err == nil {
					break
				}
				select {
				case err := <-done:
					t.Fatalf("inspection did not emit its diagnostic: %v", err)
				case <-tick.C:
				}
			}
			want := context.DeadlineExceeded
			if !deadline {
				want = context.Canceled
				cancel()
			}
			select {
			case err := <-done:
				if !errors.Is(err, want) || errors.Is(err, ErrDependencyImageNotFound) {
					t.Fatalf("interrupted inspection classified as absence: %v", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("inspection did not stop after interruption")
			}
		})
	}
}

func TestDependencyCacheAbsenceDoesNotOverrideInterruption(t *testing.T) {
	for _, mode := range []string{"canceled context", "joined cancellation", "joined deadline"} {
		t.Run(mode, func(t *testing.T) {
			f := cache1012(t, "go")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			want := context.Canceled
			if mode == "joined deadline" {
				want = context.DeadlineExceeded
			}
			f.runner.inspectHook = func(DependencyArtifact) (DependencyArtifact, error) {
				if mode == "canceled context" {
					cancel()
					return DependencyArtifact{}, ErrDependencyImageNotFound
				}
				return DependencyArtifact{}, errors.Join(ErrDependencyImageNotFound, want)
			}
			session, err := f.preparer.Prepare(ctx, f.snapshot, []string{f.part.Name})
			if session != nil || !errors.Is(err, want) || len(f.runner.installs) != 1 {
				t.Fatalf("absence overrode interruption: session=%v error=%v installs=%d", session, err, len(f.runner.installs))
			}
			recordEquals1012(t, f, f.original)
		})
	}
}

func TestDependencyCacheConcurrentRecovery(t *testing.T) {
	for _, failSecond := range []bool{false, true} {
		t.Run(fmt.Sprintf("second fails=%v", failSecond), func(t *testing.T) {
			f := cache1012(t, "go")
			f.runner.mu.Lock()
			delete(f.runner.images, f.first.Image)
			f.runner.mu.Unlock()
			type installation struct {
				request DependencyRequest
				release chan error
			}
			entered := make(chan installation, 2)
			f.runner.installHook = func(ctx context.Context, q DependencyRequest) (DependencyArtifact, error) {
				a := f.install(q)
				i := installation{q, make(chan error, 1)}
				entered <- i
				select {
				case err := <-i.release:
					return a, err
				case <-ctx.Done():
					return a, ctx.Err()
				}
			}
			type outcome struct {
				session *DependencySession
				err     error
			}
			done := make(chan outcome, 2)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			for range 2 {
				go func() {
					session, err := f.preparer.Prepare(ctx, f.snapshot, []string{f.part.Name})
					done <- outcome{session, err}
				}()
			}
			installs := []installation{}
			for range 2 {
				select {
				case i := <-entered:
					installs = append(installs, i)
				case <-ctx.Done():
					t.Fatal("concurrent recovery did not reach both private installations")
				}
			}
			if installs[0].request.Token == installs[1].request.Token || installs[0].request.SourceDir == installs[1].request.SourceDir {
				t.Fatal("recoveries shared private installation resources")
			}
			recordEquals1012(t, f, f.original)
			var published DependencyArtifact
			for n, i := range installs {
				var installErr error
				if n == 1 && failSecond {
					installErr = errors.New("concurrent installation failed")
				}
				i.release <- installErr
				select {
				case result := <-done:
					if installErr != nil {
						if result.session != nil || !errors.Is(result.err, installErr) {
							t.Fatalf("failed recovery succeeded: %+v", result)
						}
					} else {
						if result.err != nil || result.session == nil {
							t.Fatalf("concurrent recovery failed: %v", result.err)
						}
						published = result.session.Artifacts()[f.part.Name]
					}
				case <-ctx.Done():
					t.Fatal("concurrent recovery did not finish")
				}
				data, err := json.Marshal(published)
				if err != nil {
					t.Fatal(err)
				}
				recordEquals1012(t, f, data)
			}
			later := prepare468(t, f.preparer, f.snapshot, f.part.Name).Artifacts()[f.part.Name]
			if len(f.runner.installs) != 3 || !reflect.DeepEqual(later, published) {
				t.Fatalf("concurrent recovery did not publish reusable evidence: %+v", later)
			}
			cleaned1012(t, f)
		})
	}
}
