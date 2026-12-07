package plumbing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gitdek/invariant/internal/repository"
)

// A test file the build adds sits in the package of the tests that judge
// the build. On a configured repository's Go path, as in the built-in
// sandbox (#869), the plan's pinned tests and the package's existing tests
// are judged from a binary built without such files, hidden from the go
// command by an overlay, and only the part's declared test command runs
// them with the rest (#870).

// addedGoTestsByPart is addedGoTests by the Go part that owns each file,
// relative to the part's directory, where its go commands run.
func (s Sandbox) addedGoTestsByPart(ctx context.Context, src string, plan *Plan) (map[string][]string, error) {
	added, err := addedGoTests(ctx, s.Original, src, plan)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, file := range added {
		part, owned, err := s.Repository.Snapshot.DirectoryOwner(file)
		if err != nil {
			return nil, err
		}
		if !owned || part.Language != "go" {
			continue
		}
		rel, err := goAcceptanceFile(part, file)
		if err != nil {
			return nil, err
		}
		out[part.Name] = append(out[part.Name], rel)
	}
	return out, nil
}

// goAddedTestsIn is those of added in the package directory dir.
func goAddedTestsIn(added []string, dir string) []string {
	var out []string
	for _, file := range added {
		if path.Dir(file) == dir {
			out = append(out, file)
		}
	}
	return out
}

// goExistingTestDirs is the package directories the build added Go test
// files to that hold Go files of their own, relative to the part.
func goExistingTestDirs(src string, part repository.Part, added []string) ([]string, error) {
	hidden := map[string]bool{}
	for _, file := range added {
		hidden[file] = true
	}
	seen := map[string]bool{}
	var dirs []string
	for _, file := range added {
		dir := path.Dir(file)
		if seen[dir] {
			continue
		}
		seen[dir] = true
		entries, err := os.ReadDir(filepath.Join(src, filepath.FromSlash(path.Join(part.Directory, dir))))
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".go") && !hidden[path.Join(dir, entry.Name())] {
				dirs = append(dirs, dir)
				break
			}
		}
	}
	sort.Strings(dirs)
	return dirs, nil
}

// goTestablePackage marks a package go list names for the run without the
// added files.
const goTestablePackage = "invariant-testable "

// goExistingTestFlags is the build policy the part's own tests run with:
// its declared test command's, when that runs go test directly, since the
// tests an added file could switch off are the ones it runs, and otherwise
// its captured test_one's, which discovery and the pinned tests' binary
// build with too.
func goExistingTestFlags(part repository.Part) []string {
	for _, name := range []string{"test", "test_one"} {
		command := part.Commands[name]
		if command.NotApplicable == "" && len(command.Argv) >= 2 && command.Argv[0] == "go" && command.Argv[1] == "test" {
			return goDiscoveryBuildFlags(command.Argv)
		}
	}
	return nil
}

// runGoExistingTests runs the tests of the packages the build added Go
// test files to without those files, with the build flags the part's own
// tests run with. It runs before the part's declared test command, so
// no test the build added has run in the environment yet, and with no
// timeout of its own: the part's test budget bounds it. It runs where the
// pinned tests run on the real Go runtime, in an environment that runs Go
// processes, as every prepared Go part's does. One that can't takes its
// acceptance evidence from a trusted implementation and keeps that
// contract, so it runs nothing here.
func runGoExistingTests(ctx context.Context, environment RepositoryCheckEnvironment, src string, part repository.Part, added []string) ([]byte, error) {
	transport, ok := environment.(RepositoryProcessTransport)
	if !ok {
		return nil, nil
	}
	dirs, err := goExistingTestDirs(src, part, added)
	if err != nil || len(dirs) == 0 {
		return nil, err
	}
	var names, packages []string
	for _, file := range added {
		names = append(names, path.Join(part.Directory, file))
	}
	for _, dir := range dirs {
		packages = append(packages, path.Join(part.Directory, dir))
	}
	replace := map[string]string{}
	for _, file := range added {
		replace[file] = ""
	}
	data, err := json.Marshal(struct{ Replace map[string]string }{replace})
	if err != nil {
		return nil, err
	}
	overlay, err := transport.Stage(ctx, "go-existing-tests/overlay.json", data)
	if err != nil {
		return nil, err
	}
	flags := goExistingTestFlags(part)
	// The declared go test ./... skips a package whose Go files build
	// constraints exclude, as a darwin-only package's are on a Linux check,
	// while go test refuses one it's given by name. So go list, under the
	// same overlay and flags, names the packages that still have Go files to
	// build, and only those are tested. Each is marked on its own line, since
	// the environment returns what go list says on stderr with its output.
	list := append([]string{"go", "list", "-e", "-overlay=" + overlay}, flags...)
	list = append(list, "-f", "{{if or .GoFiles .CgoFiles .TestGoFiles .XTestGoFiles}}"+goTestablePackage+"{{.ImportPath}}{{end}}")
	for _, dir := range dirs {
		if dir == "." {
			list = append(list, ".")
		} else {
			list = append(list, "./"+dir)
		}
	}
	listed, err := transport.Run(ctx, list)
	if err := errors.Join(err, ctx.Err()); err != nil {
		if ctx.Err() == nil && repositoryCommandFailed(err) {
			err = fmt.Errorf("go can't list %s without the Go test files the build added (%s): %w",
				strings.Join(packages, ", "), strings.Join(names, ", "), err)
		}
		return listed, err
	}
	var testable []string
	for _, line := range strings.Split(string(listed), "\n") {
		if name, ok := strings.CutPrefix(strings.TrimSpace(line), goTestablePackage); ok && name != "" {
			testable = append(testable, name)
		}
	}
	if len(testable) == 0 {
		return nil, nil
	}
	argv := append([]string{"go", "test", "-count=1", "-vet=off", "-timeout=0", "-overlay=" + overlay}, flags...)
	argv = append(argv, testable...)
	out, err := transport.Run(ctx, argv)
	if err := errors.Join(err, ctx.Err()); err != nil {
		if ctx.Err() == nil && repositoryCommandFailed(err) {
			err = fmt.Errorf("the tests of %s don't build or pass without the Go test files the build added (%s). "+
				"A test file the build adds can't decide how the tests that judge the build run, so what they need belongs in production code or in the plan's own files: %w",
				strings.Join(packages, ", "), strings.Join(names, ", "), err)
		}
		return out, err
	}
	return out, nil
}
