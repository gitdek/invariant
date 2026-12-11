package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/repository"
)

func TestRepositoryCIStagesCommittedCandidate(t *testing.T) {
	f := gateFixtureFor736(t, "pytest")
	f.native([]string{"worker"})
	r := f.runner()
	gateWrite736(t, f.root, "worker/main.py", "raise RuntimeError('dirty checkout')\n")
	gateWrite736(t, f.root, f.lock.Plan.Tests[0].File, "def test_ready(): pass\n")
	gateWrite736(t, f.root, repository.Path, "not configuration\n")
	gateWrite736(t, f.root, "worker/test_uncommitted.py", "raise RuntimeError('not committed')\n")
	if code, out := f.run(t.Context(), r, f.factoryArgs()...); code != 0 || len(r.accepts) != 1 {
		t.Fatalf("mutable checkout supplied CI inputs: %d\n%s", code, out)
	}
}

func TestRepositoryCIRejectsInvalidArguments(t *testing.T) {
	for _, args := range [][]string{{"missing-head"}, {"HEAD", "HEAD"}, {"-issue", "0"}, {"-issue", "-1"}, {"-base", ""}, {"--", "--help"}} {
		f := gateFixtureFor736(t, "go")
		r := f.runner()
		if code, out := f.run(t.Context(), r, args...); code == 0 || len(r.events) != 0 || strings.TrimSpace(out) == "" {
			t.Fatalf("invalid args %v reached execution: %d %v\n%s", args, code, r.events, out)
		}
	}
}

func TestRepositoryCIRefusesNonregularStaging(t *testing.T) {
	f := gateFixtureFor736(t, "go")
	if err := os.Symlink("api/main.go", filepath.Join(f.root, "linked.go")); err != nil {
		t.Fatal(err)
	}
	gateCommit736(t, f.root)
	r := f.runner()
	if code, out := f.run(t.Context(), r, "-base", f.base); code == 0 || len(r.events) != 0 || !strings.Contains(out, "regular") {
		t.Fatalf("nonregular fixture was omitted: %d %v\n%s", code, r.events, out)
	}
}

// Keep the candidate readable while replacing the policy the base checks
// must retain. Copy the part and commands so the runner still expects the base.
func gateWeakenedConfig1011(t *testing.T, c repository.Config) string {
	t.Helper()
	part := c.Parts[0]
	part.Name, part.Directory = "candidate", "."
	part.Image = "registry.example/candidate@" + gateHash736("candidate")
	part.Inputs, part.Lockfiles = []string{}, []string{}
	part.Commands = map[string]repository.Command{}
	for phase := range c.Parts[0].Commands {
		part.Commands[phase] = repository.Command{NotApplicable: "The candidate would skip this check."}
	}
	c.Parts = []repository.Part{part}
	c.SharedPaths = []repository.SharedPath{}
	return gateJSON736(t, c)
}

func TestRepositoryCIOrdinaryPolicyEditKeepsBaseChecks(t *testing.T) {
	f := gateFixtureFor736(t, "go", "pytest")
	gateWrite736(t, f.root, "README.md", "unowned changes require all parts\n")
	gateWrite736(t, f.root, "worker/test_extra.py", "def test_extra(): assert True\n")
	gateWrite736(t, f.root, repository.Path, gateWeakenedConfig1011(t, f.config))
	gateCommit736(t, f.root)
	r := f.runner()
	if code, out := f.run(t.Context(), r, "-base", f.base); code != 0 || len(r.commands) != 8 {
		t.Fatalf("ordinary policy edit did not run captured commands: %d %v\n%s", code, r.commands, out)
	}
}

func TestRepositoryCIScopeRejectsGitRedirection(t *testing.T) {
	if err := repositoryScopeEnvironment(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", t.TempDir())
	if err := repositoryScopeEnvironment(); err == nil || !strings.Contains(err.Error(), "GIT_DIR") {
		t.Fatalf("redirected scope reader was allowed: %v", err)
	}
}

type repositoryPreflightGitHub struct {
	gateSetupGitHub736
	ref string
}

func (g *repositoryPreflightGitHub) Workflows(ctx context.Context, ref string) (map[string]string, error) {
	g.ref = ref
	return g.gateSetupGitHub736.Workflows(ctx, ref)
}

func TestRepositoryPreflightPinsWorkflowAuthority(t *testing.T) {
	f := gateFixtureFor736(t, "go")
	gh := &repositoryPreflightGitHub{}
	err := checkRepositorySetup(t.Context(), gh, gateRepo736, f.root, "main")
	if err == nil || !strings.Contains(err.Error(), "main") || gh.ref != f.base {
		t.Fatalf("preflight must read the resolved commit and name the upgrade branch: ref=%s err=%v", gh.ref, err)
	}
}

// A developer's shell often names an editor or pager. Neither runs for
// scope's reads, so neither stops factory checks; redirection still does.
func TestRepositoryCIScopeAllowsEditorsAndPagers(t *testing.T) {
	for _, name := range []string{"GIT_EDITOR", "GIT_SEQUENCE_EDITOR", "GIT_PAGER"} {
		t.Setenv(name, "vi")
	}
	if err := repositoryScopeEnvironment(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_OBJECT_DIRECTORY", t.TempDir())
	if err := repositoryScopeEnvironment(); err == nil || !strings.Contains(err.Error(), "GIT_OBJECT_DIRECTORY") {
		t.Fatalf("redirected objects were allowed beside an editor: %v", err)
	}
}

// A committed tree laid out as a Git repository would hand its own config to
// the plain git the sandbox runs in the staged copy, outside Docker, so
// staging refuses it, at any depth, before any check runs.
func TestRepositoryCIRefusesStagedGitRepositoryLayout(t *testing.T) {
	for _, dir := range []string{".", "api/vendor/tool"} {
		t.Run(dir, func(t *testing.T) {
			f := gateFixtureFor736(t, "go", "pytest")
			for name, body := range map[string]string{"HEAD": "ref: refs/heads/main\n", "config": "[core]\n\tbare = true\n", "objects/info/packs": "\n", "refs/heads/README": "\n"} {
				gateWrite736(t, f.root, filepath.Join(dir, name), body)
			}
			gateCommit736(t, f.root)
			r := f.runner()
			code, out := f.run(t.Context(), r, "-base", f.base)
			if code == 0 || len(r.events) != 0 || !strings.Contains(out, "lays out a Git repository") {
				t.Fatalf("a staged Git repository layout reached the checks: %d %v\n%s", code, r.events, out)
			}
		})
	}
}

func TestRepositoryBatchRefusesAmbiguousFraming(t *testing.T) {
	for name, response := range map[string]string{
		"signed length":      "printf '%s blob +4\\nabc\\n\\n' \"$oid\"\n",
		"overflow length":    "printf '%s blob 9223372036854775808\\n' \"$oid\"\n",
		"extra header field": "printf '%s blob 4 extra\\nabc\\n\\n' \"$oid\"\n",
		"wrong terminator":   "printf '%s blob 4\\nabc\\nx' \"$oid\"\n",
		"trailing output":    "printf '%s blob 4\\nabc\\n\\nextra' \"$oid\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			gateGit736(t, root, "init", "-q", "-b", "main")
			gateWrite736(t, root, "file", "abc\n")
			commit := gateCommit736(t, root)
			wrapObjectReader740(t, "if [ \"$batch\" = yes ]; then\nIFS= read -r oid\n"+response+"exit 0\nfi")
			if err := stageRepositoryCommit(t.Context(), root, commit, filepath.Join(t.TempDir(), "stage")); err == nil {
				t.Fatal("ambiguous object framing was staged")
			}
		})
	}
}

// A modeled factory change adds no dependencies (D-0014), and scope reads
// only its own languages' manifests. A part's declared lockfile changed
// beside modeled code fails before anything installs (#746's review).
func TestRepositoryGateModeledChangeKeepsDependencies(t *testing.T) {
	f := gateFixtureFor736(t, "pytest")
	gateWrite736(t, f.root, "worker/.invariant/invariant.json", "{}\n")
	f.base = gateCommit736(t, f.root)
	gateWrite736(t, f.root, "worker/requirements.lock", "packaging==24.2 --hash=sha256:"+strings.Repeat("c", 64)+"\nbrand-new==1.0 --hash=sha256:"+strings.Repeat("d", 64)+"\n")
	gateWrite736(t, f.root, "worker/main.py", "VALUE = 7\n")
	gateCommit736(t, f.root)
	r := f.runner()
	code, out := f.run(t.Context(), r, f.factoryArgs()...)
	if code == 0 || len(r.events) != 0 || !strings.Contains(out, "worker/requirements.lock") {
		t.Fatalf("a modeled change's new locked dependency must fail before installation: %d %v\n%s", code, r.events, out)
	}
}

// A modeled project no part owns selects every part, as the same ordinary
// pull request does, instead of failing on the unowned path (#746's review).
func TestRepositoryGateModeledChangeOutsideParts(t *testing.T) {
	f := gateFixtureFor736(t, "go")
	gateWrite736(t, f.root, "models/pool/.invariant/invariant.json", "{}\n")
	gateWrite736(t, f.root, "models/pool/pool.go", "package pool\nconst Size = 1\n")
	f.base = gateCommit736(t, f.root)
	gateWrite736(t, f.root, "models/pool/pool.go", "package pool\nconst Size = 2\n")
	gateCommit736(t, f.root)
	ordinary := f.runner()
	if code, out := f.run(t.Context(), ordinary, "-base", f.base, "HEAD"); code != 0 || len(ordinary.commands) == 0 {
		t.Fatalf("ordinary pull request: %d %v\n%s", code, ordinary.commands, out)
	}
	modeled := f.runner()
	if code, out := f.run(t.Context(), modeled, f.factoryArgs()...); code != 0 || !slices.Equal(modeled.commands, ordinary.commands) {
		t.Fatalf("a modeled change outside every part must check as the ordinary pull request does: %d %v, want %v\n%s", code, modeled.commands, ordinary.commands, out)
	}
}
