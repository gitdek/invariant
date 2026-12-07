package plumbing

import (
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/repository"
)

// #859 is #858 on a configured repository's Go path. Its compiler helper
// reads the compiler's errors from source too, so it can't read what a
// compiler directive does. In the pinned acceptance file that stays a
// refusal. In a test file the plan didn't write, the compiler is asked: the
// package's tests are compiled without the pinned file, with the
// invocation's own build flags, and a package that compiles has had its
// directives checked. These run the configured check with the real Go
// compiler, as #604's tests do.
func TestConfiguredGoLeavesStandingDirectivesToTheCompiler859(t *testing.T) {
	cache := t.TempDir()
	const standing = "api/nested/standing_test.go"
	embeds := func(name string) string {
		return "package fixture\n\nimport (\n\t_ \"embed\"\n\t\"testing\"\n)\n\n//go:embed " + name + "\nvar data859 string\n\n" +
			"func TestStanding859(t *testing.T) {\n\tif data859 == \"\" {\n\t\tt.Fatal(\"nothing embedded\")\n\t}\n}\n"
	}
	fixture := func(t *testing.T, test string, pinned repositoryCase582) *repositoryFixture582 {
		t.Helper()
		files := map[string]string{"api/nested/data.txt": "embedded\n"}
		if test != "" {
			files[standing] = test
		}
		return newRepositoryFixture582(t, cache, []repositoryCase582{pinned}, true, files, nil)
	}
	// refused runs the planning check and wants the pinned test refused,
	// with every one of wants in what it says.
	refused := func(t *testing.T, f *repositoryFixture582, wants ...string) string {
		t.Helper()
		r, problem, _ := f.run(t.Context(), true)
		if problem == "" || r.Passed() {
			t.Fatalf("the plan qualified: %s", r.Summary())
		}
		compilerNoCompletion604(t, r, f.plan.Tests[0])
		said := result515(t, r, f.plan.Tests[0]).Reason
		for _, want := range wants {
			if !strings.Contains(said, want) {
				t.Fatalf("the refusal doesn't say %q: %s\n%s", want, said, r.Summary())
			}
		}
		return said
	}

	t.Run("a standing test file embeds a file", func(t *testing.T) {
		f := fixture(t, embeds("data.txt"), compilerCase604("nested"))
		base := compilerBase604(t, f)
		compilerRecord604(t, base, f.plan, f.plan.Tests[0], "Future604")

		// The build adds the API, and the standing test still runs beside
		// the acceptance test, in the part's declared test command.
		compilerFix604(t, f)
		r, _, err := f.run(t.Context(), false)
		if err != nil || !r.Passed() {
			t.Fatalf("the build's change did not pass: %v\n%s", err, r.Summary())
		}
		repositoryResult582(t, r, f.plan.Tests[0], "passed", "new API executed 604")
		if status484(t, r, "api", "test") != "passed" {
			t.Fatalf("the part's tests, the standing one among them, did not pass:\n%s", r.Summary())
		}
	})

	t.Run("the pinned file holds the directive", func(t *testing.T) {
		pinned := compilerCase604("nested")
		pinned.source = "package fixture\nimport (_ \"embed\"; \"testing\")\n//go:embed data.txt\nvar data859 string\n" +
			"func TestReady(t *testing.T) { if Future604() != 7 || data859 == \"\" { t.Fatal(\"API value\") } }\n"
		f := fixture(t, "", pinned)
		said := refused(t, f, "nested/runtime_accept_test.go", "test compiler directive is outside API attribution", "//go:embed data.txt")
		if strings.Contains(said, "without the pinned file") {
			t.Errorf("the compiler was asked about the pinned file: %s", said)
		}
	})

	t.Run("a standing directive doesn't compile", func(t *testing.T) {
		f := fixture(t, embeds("absent.txt"), compilerCase604("nested"))
		refused(t, f, "nested/standing_test.go", "//go:embed absent.txt",
			"don't compile without the pinned file", "no matching files found")
	})

	t.Run("a standing test function has no body", func(t *testing.T) {
		f := fixture(t, "package fixture\n\nimport \"testing\"\n\nfunc bodiless859() int\n\n"+
			"func TestStanding859(t *testing.T) {\n\tif bodiless859() != 0 {\n\t\tt.Fatal(\"wrong result\")\n\t}\n}\n", compilerCase604("nested"))
		refused(t, f, "nested/standing_test.go", "test function has no body",
			"don't compile without the pinned file", "missing function body")
	})

	// The helper compiles the standing tests with the invocation's own
	// build flags: here a tag that alone keeps the embedded file's test in.
	t.Run("the invocation's build flags", func(t *testing.T) {
		tagged := "//go:build tag859\n\n" + embeds("data.txt")
		for _, c := range []struct {
			name, data string
			qualifies  bool
		}{{"with its file", "embedded\n", true}, {"without its file", "", false}} {
			t.Run(c.name, func(t *testing.T) {
				files := map[string]string{standing: tagged}
				if c.data != "" {
					files["api/nested/data.txt"] = c.data
				}
				f := newRepositoryFixture582(t, cache, []repositoryCase582{compilerCase604("nested")}, true, files, func(config *repository.Config) {
					config.Parts[0].Commands["test_one"] = repository.Command{Argv: []string{"go", "test", "-tags=tag859", "./...", "-run", "^{test}$", "-count=1", "-v=false", "-timeout=0"}}
				})
				if c.qualifies {
					compilerRecord604(t, compilerBase604(t, f), f.plan, f.plan.Tests[0], "Future604")
					return
				}
				refused(t, f, "nested/standing_test.go", "//go:embed data.txt", "no matching files found")
			})
		}
	})
}
