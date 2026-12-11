package plumbing

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gitdek/invariant/internal/repository"
)

// Reuse #468's captured repository and container-boundary fake. Production
// still owns admission, cache reads, installation, verification and publication.
type cacheFixture1012 struct {
	runner   *runner468
	preparer DependencyPreparer
	snapshot *repository.Snapshot
	part     repository.Part
	first    DependencyArtifact
	record   string
	original []byte
}

func cache1012(t *testing.T, language string) *cacheFixture1012 {
	t.Helper()
	f := &cacheFixture1012{part: part468(language, "."), runner: newRunner468(t)}
	_, f.snapshot = snapshot468(t, []repository.Part{f.part}, files468(language, "."))
	f.preparer = DependencyPreparer{CacheDir: t.TempDir(), Platform: "linux/amd64", Timeout: 10 * time.Second, Runner: f.runner}
	f.runner.installHook = func(_ context.Context, q DependencyRequest) (DependencyArtifact, error) {
		return f.install(q), nil
	}
	f.first = prepare468(t, f.preparer, f.snapshot, f.part.Name).Artifacts()[f.part.Name]
	f.record = filepath.Join(f.preparer.CacheDir, strings.TrimPrefix(f.first.Key, "sha256:")+".json")
	var err error
	f.original, err = os.ReadFile(f.record)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *cacheFixture1012) install(q DependencyRequest) DependencyArtifact {
	// A fresh installation may have a different immutable ID for the same recipe.
	a := cloneArtifact468(DependencyArtifact{Image: hash468("1012 environment:" + q.Token), Base: q.Image, BaseImage: baseID468, Platform: q.Platform, Key: q.Key, Inputs: q.Inputs, Complete: true})
	f.runner.mu.Lock()
	f.runner.images[a.Image] = cloneArtifact468(a)
	f.runner.mu.Unlock()
	return a
}

func recordEquals1012(t *testing.T, f *cacheFixture1012, want []byte) {
	t.Helper()
	got, err := os.ReadFile(f.record)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("cache record changed before verified publication: read=%v got=%s want=%s", err, got, want)
	}
}

func cleaned1012(t *testing.T, f *cacheFixture1012) {
	t.Helper()
	for _, q := range f.runner.installs {
		if !cleaned468(f.runner, q.Token) {
			t.Errorf("installation resources were not cleaned: %s", q.Token)
		}
		if _, err := os.Lstat(q.SourceDir); !os.IsNotExist(err) {
			t.Errorf("installation staging survived cleanup: %s: %v", q.SourceDir, err)
		}
	}
}

// Obtain inspection errors through the real Docker adapter, replacing only
// its executable. This makes the acceptance tests run on the base code and
// exercise Docker's classification as well as the preparer's error handling.
// The stub admits exactly the existing `docker image inspect <identity>` call.
func dockerError1012(t *testing.T, a DependencyArtifact, mode string) error {
	t.Helper()
	stdout, stderr, status := "[]", "Error response from daemon: No such image: "+a.Image, 1
	switch mode {
	case "absent":
	case "daemon unavailable":
		stderr = "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?"
	case "wrong image named":
		stderr = "Error response from daemon: No such image: " + hash468("another image")
	case "ambiguous diagnostic":
		stderr = "Docker connection failed while checking whether the response was No such image: " + a.Image
	case "empty successful inspection":
		stderr, status = "", 0
	case "malformed inspection":
		stdout, stderr, status = "not JSON", "", 0
	case "missing base evidence":
		evidence := cloneArtifact468(a)
		evidence.Image = ""
		label, err := json.Marshal(evidence)
		if err != nil {
			t.Fatal(err)
		}
		info := dependencyImage{ID: a.Image, OS: "linux", Architecture: "amd64"}
		info.Config.Labels = map[string]string{dependencyLabel: base64.StdEncoding.EncodeToString(label)}
		info.RootFS.Layers = []string{hash468("base layer"), hash468("installation layer")}
		data, err := json.Marshal([]dependencyImage{info})
		if err != nil {
			t.Fatal(err)
		}
		stdout, stderr, status = string(data), "", 0
	default:
		t.Fatalf("unknown Docker fixture mode %q", mode)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "calls")
	script := "#!/bin/sh\nset -eu\n" +
		"[ \"$#\" -eq 3 ] && [ \"$1\" = image ] && [ \"$2\" = inspect ] || exit 91\n" +
		"printf '%s\\n' \"$3\" >> " + quote(log) + "\n" +
		"if [ \"$3\" = " + quote(a.Image) + " ]; then\n" +
		"printf '%s\\n' " + quote(stdout) + "\n" +
		"printf '%s\\n' " + quote(stderr) + " >&2\n" +
		fmt.Sprintf("exit %d\nfi\n", status)
	if mode == "missing base evidence" {
		script += "if [ \"$3\" = " + quote(a.Base) + " ]; then\n" +
			"printf '[]\\n'\n" +
			"printf '%s\\n' " + quote("Error response from daemon: No such image: "+a.Base) + " >&2\nexit 1\nfi\n"
	}
	script += "exit 92\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, err := (&DockerDependencyRunner{}).Inspect(ctx, a.Image, a.Platform)
	if err == nil || ctx.Err() != nil {
		t.Fatalf("Docker fixture %q must complete an inspection error, got %v (context %v)", mode, err, ctx.Err())
	}
	calls, readErr := os.ReadFile(log)
	want := a.Image + "\n"
	if mode == "missing base evidence" {
		want += a.Base + "\n"
	}
	if readErr != nil || string(calls) != want {
		t.Fatalf("inspection did not reach the intended Docker boundary: calls=%q want=%q error=%v", calls, want, readErr)
	}
	return err
}

func TestDependencyCacheRecoversPrunedImages1012(t *testing.T) {
	for _, language := range []string{"go", "python", "typescript"} {
		t.Run(language, func(t *testing.T) {
			f := cache1012(t, language)
			missing := dockerError1012(t, f.first, "absent")
			var installDeadline time.Time
			verifiedReplacement := false
			f.runner.installHook = func(ctx context.Context, q DependencyRequest) (DependencyArtifact, error) {
				recordEquals1012(t, f, f.original)
				installDeadline, _ = ctx.Deadline()
				if q.Token == f.runner.installs[0].Token || q.SourceDir == f.runner.installs[0].SourceDir {
					t.Error("recovery reused mutable installation resources")
				}
				if !reflect.DeepEqual(tree468(t, q.SourceDir), files468(language, ".")) {
					t.Error("recovery did not stage the captured dependency inputs")
				}
				return f.install(q), nil
			}
			f.runner.inspectHook = func(a DependencyArtifact) (DependencyArtifact, error) {
				if a.Image == f.first.Image {
					// Wrapping must not erase a definite not-found result.
					return DependencyArtifact{}, fmt.Errorf("cached environment: %w", missing)
				}
				recordEquals1012(t, f, f.original)
				verifiedReplacement = true
				return a, nil
			}
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			wantDeadline, _ := ctx.Deadline()
			session, err := f.preparer.Prepare(ctx, f.snapshot, []string{f.part.Name})
			if err != nil || session == nil {
				t.Fatalf("confirmed missing cached image must rebuild: %v", err)
			}
			second := session.Artifacts()[f.part.Name]
			if len(f.runner.installs) != 2 || !verifiedReplacement || second.Image == f.first.Image || !second.Complete || second.Key != f.first.Key {
				t.Fatalf("recovery did not install and verify exactly one new image: installs=%d inspected=%v artifact=%+v", len(f.runner.installs), verifiedReplacement, second)
			}
			if !installDeadline.Equal(wantDeadline) {
				t.Errorf("recovery changed the original caller deadline: got %v want %v", installDeadline, wantDeadline)
			}
			data, err := os.ReadFile(f.record)
			if err != nil {
				t.Fatal(err)
			}
			var published DependencyArtifact
			if err := json.Unmarshal(data, &published); err != nil || !reflect.DeepEqual(published, second) {
				t.Fatalf("recovery did not publish the verified replacement: %s, %v", data, err)
			}
			f.runner.inspectHook = nil
			// A new preparer must read the replacement record, not process memory.
			later := DependencyPreparer{CacheDir: f.preparer.CacheDir, Platform: f.preparer.Platform, Runner: f.runner}
			third := prepare468(t, later, f.snapshot, f.part.Name).Artifacts()[f.part.Name]
			if len(f.runner.installs) != 2 || !reflect.DeepEqual(third, second) {
				t.Fatalf("later preparation did not reuse the new record: installs=%d got=%+v want=%+v", len(f.runner.installs), third, second)
			}
			cleaned1012(t, f)
		})
	}
}

func TestDependencyCacheOnlyRecoversConfirmedAbsence1012(t *testing.T) {
	for _, mode := range []string{
		"daemon unavailable", "wrong image named", "ambiguous diagnostic",
		"empty successful inspection", "malformed inspection", "missing base evidence",
		"unclassified error", "deadline", "cancellation", "disagreeing evidence",
		"corrupt record", "incomplete record", "mismatched record", "absent",
	} {
		t.Run(mode, func(t *testing.T) {
			f := cache1012(t, "go")
			var inspectionErr error
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			switch mode {
			case "unclassified error":
				inspectionErr = errors.New("No such image: " + f.first.Image)
			case "deadline":
				inspectionErr = context.DeadlineExceeded
			case "cancellation":
				inspectionErr = context.Canceled
			case "disagreeing evidence":
			case "corrupt record", "incomplete record", "mismatched record":
				// Even with definite image absence, invalid records are refused.
				inspectionErr = dockerError1012(t, f.first, "absent")
				data := []byte("{invalid JSON")
				if mode != "corrupt record" {
					a := cloneArtifact468(f.first)
					if mode == "incomplete record" {
						a.Complete = false
					} else {
						a.Key = hash468("wrong recipe")
					}
					var err error
					data, err = json.Marshal(a)
					if err != nil {
						t.Fatal(err)
					}
				}
				if err := os.WriteFile(f.record, data, 0o600); err != nil {
					t.Fatal(err)
				}
				f.original = data
			default:
				inspectionErr = dockerError1012(t, f.first, mode)
			}
			f.runner.inspectHook = func(a DependencyArtifact) (DependencyArtifact, error) {
				if a.Image != f.first.Image {
					return a, nil
				}
				if mode == "disagreeing evidence" {
					a.BaseImage = hash468("unrelated base")
					return a, nil
				}
				if mode == "cancellation" {
					cancel()
				}
				return DependencyArtifact{}, inspectionErr
			}
			session, err := f.preparer.Prepare(ctx, f.snapshot, []string{f.part.Name})
			if mode == "absent" {
				if err != nil || session == nil || len(f.runner.installs) != 2 || session.Artifacts()[f.part.Name].Image == f.first.Image {
					t.Fatalf("a definite missing-image result must rebuild: session=%v installs=%d error=%v", session, len(f.runner.installs), err)
				}
				return
			}
			if err == nil || session != nil || len(f.runner.installs) != 1 {
				t.Fatalf("%s must fail without installing: session=%v installs=%d error=%v", mode, session, len(f.runner.installs), err)
			}
			if (mode == "deadline" || mode == "cancellation") && !errors.Is(err, inspectionErr) {
				t.Errorf("lost context failure: %v", err)
			}
			recordEquals1012(t, f, f.original)
		})
	}
}

func TestDependencyCacheRecoveryVerifiesBeforePublication1012(t *testing.T) {
	for _, mode := range []string{"failed installation", "changed inputs", "disagreeing replacement", "missing replacement"} {
		t.Run(mode, func(t *testing.T) {
			f := cache1012(t, "go")
			missing := dockerError1012(t, f.first, "absent")
			f.runner.installHook = func(_ context.Context, q DependencyRequest) (DependencyArtifact, error) {
				recordEquals1012(t, f, f.original)
				a := f.install(q)
				if mode == "failed installation" {
					return a, errors.New("installation failed after producing complete-looking output")
				}
				if mode == "changed inputs" {
					if err := os.WriteFile(filepath.Join(q.SourceDir, "go.sum"), []byte("rewritten lock"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				return a, nil
			}
			f.runner.inspectHook = func(a DependencyArtifact) (DependencyArtifact, error) {
				if a.Image == f.first.Image {
					return DependencyArtifact{}, missing
				}
				recordEquals1012(t, f, f.original)
				if mode == "missing replacement" {
					return DependencyArtifact{}, dockerError1012(t, a, "absent")
				}
				if mode == "disagreeing replacement" {
					a.Inputs["go.sum"] = hash468("wrong lock")
				}
				return a, nil
			}
			session, err := f.preparer.Prepare(t.Context(), f.snapshot, []string{f.part.Name})
			if err == nil || session != nil {
				t.Fatalf("unverified recovery produced a session: %v", err)
			}
			if len(f.runner.installs) != 2 {
				t.Fatalf("recovery must attempt exactly one new installation: got %d total installs, want 2", len(f.runner.installs))
			}
			recordEquals1012(t, f, f.original)
			cleaned1012(t, f)
			f.runner.installHook = func(_ context.Context, q DependencyRequest) (DependencyArtifact, error) {
				return f.install(q), nil
			}
			f.runner.inspectHook = func(a DependencyArtifact) (DependencyArtifact, error) {
				if a.Image == f.first.Image {
					return DependencyArtifact{}, missing
				}
				return a, nil
			}
			good := prepare468(t, f.preparer, f.snapshot, f.part.Name).Artifacts()[f.part.Name]
			later := prepare468(t, f.preparer, f.snapshot, f.part.Name).Artifacts()[f.part.Name]
			if len(f.runner.installs) != 3 || good.Image == f.first.Image || !reflect.DeepEqual(good, later) {
				t.Fatalf("failed recovery poisoned later preparation: installs=%d recovered=%+v reused=%+v", len(f.runner.installs), good, later)
			}
			cleaned1012(t, f)
		})
	}
}
