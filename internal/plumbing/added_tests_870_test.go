package plumbing

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitdek/invariant/internal/repository"
	"github.com/gitdek/invariant/internal/toolchain"
)

// #870 is #869 on a configured repository's Go path. A test file the build
// adds sits in the package of the tests that judge the build, so the plan's
// pinned test and the package's existing tests are judged from a binary
// built without it, hidden from the go command by an overlay, while the
// part's declared test command still runs the build's own regression
// tests. These run the configured check with the real Go compiler, as
// #604's and #859's tests do.
func TestConfiguredGoJudgesWithoutAddedTestFiles870(t *testing.T) {
	cache := t.TempDir()
	const added = "api/nested/zz_regression_test.go"

	// The audit's first case: an added file's initializer sets what the
	// pinned test reads, so the pinned test passes though the build left
	// the value wrong.
	t.Run("an added file's initializer passes the pinned test", func(t *testing.T) {
		f := newRepositoryFixture582(t, cache, []repositoryCase582{repositoryControl582()}, false, nil, nil)
		write468(t, f.candidate, "api/nested/value.go", "package fixture\n\nvar Value = 0\n")
		write468(t, f.candidate, added, "package fixture\n\nvar _ = func() bool { Value = 7; return true }()\n")
		r, _, err := f.run(t.Context(), false)
		if err != nil {
			t.Fatalf("the check didn't finish: %v\n%s", err, r.Summary())
		}
		if r.Passed() {
			t.Fatalf("an added file's initializer passed the pinned test:\n%s", r.Summary())
		}
		repositoryResult582(t, r, f.plan.Tests[0], "failed", "needs seven")
	})

	// The audit's first case again, by a helper the pinned test calls that
	// only an added file declares: the pinned test's package doesn't build
	// without it, and the check says so.
	t.Run("a helper only an added file declares", func(t *testing.T) {
		pinned := repositoryCase582{"api", "nested", "TestReady", repositorySource582(`if render()!="7" {t.Fatal("render is wrong")}`, "")}
		f := newRepositoryFixture582(t, cache, []repositoryCase582{pinned}, false, nil, nil)
		write468(t, f.candidate, added, "package fixture\n\nfunc render() string { return \"7\" }\n")
		r, _, err := f.run(t.Context(), false)
		if err != nil {
			t.Fatalf("the check didn't finish: %v\n%s", err, r.Summary())
		}
		if r.Passed() {
			t.Fatalf("a helper only an added file declares passed the pinned test:\n%s", r.Summary())
		}
		got := result515(t, r, f.plan.Tests[0])
		for _, want := range []string{added, "without the Go test files the build added", "undefined: render"} {
			if got.Status != "failed" || !strings.Contains(got.Reason, want) {
				t.Fatalf("want the pinned test failed, saying %q: %+v\n%s", want, got, r.Summary())
			}
		}
	})

	// The audit's second case, and an existing test that needs what only
	// an added file declares: the package's own tests run without the
	// added files, before the part's declared test command.
	existing := map[string]string{
		"api/other/code.go":        "package other\n\nfunc Double(n int) int { return n * 2 }\n\nfunc half(n int) int { return n / 2 }\n",
		"api/other/double_test.go": "package other\n\nimport \"testing\"\n\nfunc TestDouble(t *testing.T) {\n\tif Double(2) != 4 || half(4) != 2 {\n\t\tt.Fatal(\"double is wrong\")\n\t}\n}\n",
	}
	other := func(t *testing.T, files map[string]string, edit func(*repository.Config)) *repositoryFixture582 {
		t.Helper()
		f := newRepositoryFixture582(t, cache, []repositoryCase582{repositoryControl582()}, true, files, edit)
		p := n503Clone(t, f.plan)
		p.Files = append(p.Files, "api/other/code.go")
		f.plan = n503Read(t, p, f.sandbox.Repository.Snapshot)
		write468(t, f.candidate, "api/nested/value.go", "package fixture\nconst Value=7\n")
		return f
	}
	failedTest := func(t *testing.T, f *repositoryFixture582, wants ...string) {
		t.Helper()
		r, _, err := f.run(t.Context(), false)
		if err != nil {
			t.Fatalf("the check didn't finish: %v\n%s", err, r.Summary())
		}
		if r.Passed() || status484(t, r, "api", "test") != "failed" {
			t.Fatalf("the part's tests passed:\n%s", r.Summary())
		}
		said := strings.Join(r.Problems, "\n") + "\n" + r.Output
		for _, want := range append([]string{"the tests of api/other", "api/other/zz_regression_test.go", "without the Go test files the build added"}, wants...) {
			if !strings.Contains(said, want) {
				t.Fatalf("the check doesn't say %q:\n%s\n%s", want, r.Summary(), r.Output)
			}
		}
	}
	t.Run("an added file switches an existing test off", func(t *testing.T) {
		f := other(t, existing, nil)
		write468(t, f.candidate, "api/other/code.go", "package other\n\nfunc Double(n int) int { return n * 3 }\n\nfunc half(n int) int { return n / 2 }\n")
		write468(t, f.candidate, "api/other/zz_regression_test.go", "package other\n\nimport \"os\"\n\nvar _ = func() bool { os.Exit(0); return true }()\n")
		failedTest(t, f, "double is wrong")
	})
	t.Run("an existing test needs what only an added file declares", func(t *testing.T) {
		f := other(t, existing, nil)
		write468(t, f.candidate, "api/other/code.go", "package other\n\nfunc Double(n int) int { return n * 2 }\n")
		write468(t, f.candidate, "api/other/zz_regression_test.go", "package other\n\nfunc half(n int) int { return n / 2 }\n")
		failedTest(t, f, "undefined: half")
	})
	// The existing tests an added file can switch off are the ones the
	// part's declared test command runs, so the run without the added
	// files builds with that command's flags: here a tag only it sets.
	t.Run("an added file switches off an existing test behind the declared command's tag", func(t *testing.T) {
		tagged := map[string]string{
			"api/other/code.go":        existing["api/other/code.go"],
			"api/other/double_test.go": "//go:build tag870\n\n" + existing["api/other/double_test.go"],
		}
		f := other(t, tagged, func(config *repository.Config) {
			config.Parts[0].Commands["test"] = repository.Command{Argv: []string{"go", "test", "-tags=tag870", "./...", "-count=1", "-timeout=20s"}}
		})
		write468(t, f.candidate, "api/other/code.go", "package other\n\nfunc Double(n int) int { return n * 3 }\n\nfunc half(n int) int { return n / 2 }\n")
		write468(t, f.candidate, "api/other/zz_regression_test.go", "package other\n\nimport \"os\"\n\nvar _ = func() bool { os.Exit(0); return true }()\n")
		failedTest(t, f, "double is wrong")
	})
	// A package whose Go files build constraints exclude, as a darwin-only
	// package's are on a Linux check, is one the declared go test ./...
	// skips without a word. The run without the added files skips it too,
	// where go test given its directory would refuse it, having no Go files
	// to build.
	t.Run("an added file in a package build constraints exclude", func(t *testing.T) {
		excluded := map[string]string{}
		for name, body := range existing {
			excluded[name] = "//go:build never870\n\n" + body
		}
		f := other(t, excluded, nil)
		write468(t, f.candidate, "api/other/zz_regression_test.go", "//go:build never870\n\npackage other\n\nimport \"testing\"\n\nfunc TestRegression870(t *testing.T) {}\n")
		r, _, err := f.run(t.Context(), false)
		if err != nil {
			t.Fatalf("the check didn't finish: %v\n%s", err, r.Summary())
		}
		if !r.Passed() {
			t.Fatalf("a correct build that added a test file to a package build constraints exclude failed the check:\n%s\n%s", r.Summary(), r.Output)
		}
		repositoryResult582(t, r, f.plan.Tests[0], "passed", "real completion 582")
	})

	// The build's own regression tests still run, in the part's declared
	// test command, and the pinned test still passes beside them.
	t.Run("the build's own regression tests", func(t *testing.T) {
		for _, c := range []struct {
			name, body string
			passes     bool
		}{{"pass", "if Value != 7 {\n\t\tt.Fatal(\"regression 870 failed\")\n\t}", true}, {"fail", "t.Fatal(\"regression 870 ran\")", false}} {
			t.Run(c.name, func(t *testing.T) {
				f := newRepositoryFixture582(t, cache, []repositoryCase582{repositoryControl582()}, true, nil, nil)
				f.candidateValue(7)
				write468(t, f.candidate, added, "package fixture\n\nimport \"testing\"\n\nfunc TestRegression870(t *testing.T) {\n\t"+c.body+"\n}\n")
				r, _, err := f.run(t.Context(), false)
				if err != nil {
					t.Fatalf("the check didn't finish: %v\n%s", err, r.Summary())
				}
				if c.passes {
					if !r.Passed() {
						t.Fatalf("a passing regression test failed the check:\n%s\n%s", r.Summary(), r.Output)
					}
					repositoryResult582(t, r, f.plan.Tests[0], "passed", "real completion 582")
					return
				}
				if r.Passed() || status484(t, r, "api", "test") != "failed" || !strings.Contains(r.Output, "regression 870 ran") {
					t.Fatalf("the build's failing regression test didn't run:\n%s\n%s", r.Summary(), r.Output)
				}
			})
		}
	})
}

// The run without the added files builds as the part's own tests do: with
// the declared test command's build flags when it runs go test directly,
// and otherwise with test_one's. Neither command has been through Select's
// validation when no pinned test selected it.
func TestGoExistingTestFlags870(t *testing.T) {
	for _, c := range []struct {
		name      string
		test, one []string
		want      []string
	}{
		{"the declared test command's", []string{"go", "test", "-tags=tag870", "-race", "./...", "-count=1"}, []string{"go", "test", "./...", "-run", "^{test}$", "-tags", "one"}, []string{"-tags=tag870", "-race"}},
		{"test_one's, when the declared command isn't go test", []string{"make", "test"}, []string{"go", "test", "./...", "-run", "^{test}$", "-tags", "one"}, []string{"-tags", "one"}},
		{"two dashes", []string{"go", "test", "--tags", "a,b", "--mod=vendor", "./..."}, nil, []string{"--tags", "a,b", "--mod=vendor"}},
		{"a value flag at the end", []string{"go", "test", "./...", "-p", "2", "-tags"}, nil, []string{"-p", "2"}},
		{"what follows -args", []string{"go", "test", "./...", "-args", "-tags", "x"}, nil, nil},
		{"neither runs go test", []string{"make", "test"}, nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			part := repository.Part{Commands: map[string]repository.Command{"test": {Argv: c.test}, "test_one": {NotApplicable: "No single test."}}}
			if c.one != nil {
				part.Commands["test_one"] = repository.Command{Argv: c.one}
			}
			if got := goExistingTestFlags(part); !slices.Equal(got, c.want) {
				t.Fatalf("want %q, got %q", c.want, got)
			}
		})
	}
}

// With INVARIANT_CONFIGURED_GO_REAL=1 and the pinned Go image's platform in
// INVARIANT_GO_ACCEPTANCE_PLATFORM, the audit's two cases run through the
// production Docker transport as well, from the already-local pinned image,
// as TestConfiguredGoOfflinePinnedImage610's opt-in does, and so does a
// darwin-only package on the image's Linux. Nothing is pulled.
func TestConfiguredGoJudgesWithoutAddedTestFilesDocker870(t *testing.T) {
	if os.Getenv("INVARIANT_CONFIGURED_GO_REAL") != "1" {
		t.Log("set INVARIANT_CONFIGURED_GO_REAL=1 and INVARIANT_GO_ACCEPTANCE_PLATFORM to run the audit's cases through Docker")
		return
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Fatal("enabled real test requires Docker: ", err)
	}
	platform := os.Getenv("INVARIANT_GO_ACCEPTANCE_PLATFORM")
	if !dependencyPlatform.MatchString(platform) {
		t.Fatal("set INVARIANT_GO_ACCEPTANCE_PLATFORM to the pinned image's explicit Linux platform")
	}
	ctx, done := context.WithTimeout(t.Context(), 15*time.Minute)
	defer done()
	if _, err := inspectDependencyImage(ctx, toolchain.GoImage, platform); err != nil {
		t.Fatal("enabled real test needs a running daemon and the pinned Go base already local; nothing will be pulled: ", err)
	}
	existing := map[string]string{
		"api/other/code.go":        "package other\n\nfunc Double(n int) int { return n * 2 }\n",
		"api/other/double_test.go": "package other\n\nimport \"testing\"\n\nfunc TestDouble(t *testing.T) {\n\tif Double(2) != 4 {\n\t\tt.Fatal(\"double is wrong\")\n\t}\n}\n",
	}
	darwin := map[string]string{}
	for name, body := range existing {
		darwin[name] = "//go:build darwin\n\n" + body
	}
	other := func(t *testing.T, f *repositoryFixture582) {
		p := n503Clone(t, f.plan)
		p.Files = append(p.Files, "api/other/code.go")
		f.plan = n503Read(t, p, f.sandbox.Repository.Snapshot)
		write468(t, f.candidate, "api/nested/value.go", "package fixture\nconst Value=7\n")
	}
	// A case with no failed passes the check.
	for _, c := range []struct {
		name   string
		files  map[string]string
		build  func(*testing.T, *repositoryFixture582)
		failed func(*testing.T, Result, *repositoryFixture582)
	}{
		{"an added file's initializer passes the pinned test", nil, func(t *testing.T, f *repositoryFixture582) {
			write468(t, f.candidate, "api/nested/value.go", "package fixture\n\nvar Value = 0\n")
			write468(t, f.candidate, "api/nested/zz_regression_test.go", "package fixture\n\nvar _ = func() bool { Value = 7; return true }()\n")
		}, func(t *testing.T, r Result, f *repositoryFixture582) {
			repositoryResult582(t, r, f.plan.Tests[0], "failed", "needs seven")
		}},
		{"an added file switches an existing test off", existing, func(t *testing.T, f *repositoryFixture582) {
			other(t, f)
			write468(t, f.candidate, "api/other/code.go", "package other\n\nfunc Double(n int) int { return n * 3 }\n")
			write468(t, f.candidate, "api/other/zz_regression_test.go", "package other\n\nimport \"os\"\n\nvar _ = func() bool { os.Exit(0); return true }()\n")
		}, func(t *testing.T, r Result, f *repositoryFixture582) {
			if status484(t, r, "api", "test") != "failed" || !strings.Contains(r.Output, "double is wrong") {
				t.Fatalf("the switched-off test didn't fail the part's tests:\n%s\n%s", r.Summary(), r.Output)
			}
		}},
		{"an added file in a darwin-only package", darwin, func(t *testing.T, f *repositoryFixture582) {
			other(t, f)
			write468(t, f.candidate, "api/other/zz_regression_test.go", "//go:build darwin\n\npackage other\n\nimport \"testing\"\n\nfunc TestRegression870(t *testing.T) {}\n")
		}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newRepositoryFixture582(t, t.TempDir(), []repositoryCase582{repositoryControl582()}, c.files != nil, c.files, func(config *repository.Config) {
				config.Parts[0].Image = toolchain.GoImage
				config.Parts[0].Commands["install"] = repository.Command{NotApplicable: "Dependency-free offline acceptance fixture."}
			})
			runner := &offlineRunner610{DockerDependencyRunner: &DockerDependencyRunner{}, t: t}
			f.sandbox.Repository.Adapters = nil
			f.sandbox.Repository.Dependencies = DependencyPreparer{CacheDir: t.TempDir(), Platform: platform, Runner: runner}
			defer func() {
				cleanup, done := context.WithTimeout(context.Background(), SandboxCleanupAllowance)
				defer done()
				for _, q := range runner.requests {
					if _, err := dependencyDocker(cleanup, "container", "inspect", q.Token); err == nil {
						t.Error("configured check leaked its container")
						_, _ = dependencyDocker(cleanup, "rm", "-f", q.Token)
					}
					if _, err := os.Stat(q.SourceDir); !errors.Is(err, os.ErrNotExist) {
						t.Error("configured check leaked staging")
					}
				}
			}()
			c.build(t, f)
			r, err := f.sandbox.Run(ctx, f.candidate, f.plan)
			if c.failed == nil {
				if err != nil || !r.Passed() {
					t.Fatalf("want the check to pass: %v\n%s\n%s", err, r.Summary(), r.Output)
				}
				return
			}
			if err != nil || r.Passed() {
				t.Fatalf("want the check to finish and fail: %v\n%s", err, r.Summary())
			}
			c.failed(t, r, f)
		})
	}
}
