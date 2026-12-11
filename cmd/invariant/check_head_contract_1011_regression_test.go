package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/gitdek/invariant/internal/repository"
)

func runHeadContractCheck1011(t *testing.T, f *gateFixture736, command, head string) (int, string, []string) {
	t.Helper()
	if command == "check-macos" {
		var out bytes.Buffer
		code := runMacOSCheck(t.Context(), []string{"-C", f.root, "-base", f.base, head}, "darwin", &out)
		return code, out.String(), nil
	}
	r := f.runner()
	code, out := f.run(t.Context(), r, "-base", f.base, head)
	return code, out, r.events
}

// A contract unchanged from the merge base can still differ from the
// resolved authority base. Its declared files must then load at the head.
func TestHeadContractUsesResolvedBase1011(t *testing.T) {
	for _, command := range []string{"check-repository", "check-macos"} {
		t.Run(command, func(t *testing.T) {
			f := gateFixtureFor736(t, "go")
			f.config.CurrentState = []string{"README.md"}
			gateWrite736(t, f.root, repository.Path, gateJSON736(t, f.config))
			common := gateCommit736(t, f.root)
			if err := os.Remove(filepath.Join(f.root, "README.md")); err != nil {
				t.Fatal(err)
			}
			head := gateCommit736(t, f.root)
			gateGit736(t, f.root, "checkout", "--detach", common)
			f.config.CurrentState = []string{}
			gateWrite736(t, f.root, repository.Path, gateJSON736(t, f.config))
			f.base = gateCommit736(t, f.root)
			code, out, ran := runHeadContractCheck1011(t, f, command, head)
			requireHeadRefusal1011(t, code, out, "README.md", ran)
		})
	}
}

// Replacing the contract with a link or directory is a changed entry,
// not a deletion that can bypass the loader's compatibility check.
func TestHeadContractRefusesNonregularChanges1011(t *testing.T) {
	for _, command := range []string{"check-repository", "check-macos"} {
		for _, kind := range []string{"link", "directory"} {
			t.Run(command+"/"+kind, func(t *testing.T) {
				f := gateFixtureFor736(t, "go")
				file := filepath.Join(f.root, filepath.FromSlash(repository.Path))
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
				problem := "not a regular file"
				if kind == "link" {
					if err := os.Symlink("../README.md", file); err != nil {
						t.Fatal(err)
					}
					problem = "symbolic link"
				} else {
					gateWrite736(t, f.root, repository.Path+"/child", "not a contract\n")
				}
				head := gateCommit736(t, f.root)
				code, out, ran := runHeadContractCheck1011(t, f, command, head)
				requireHeadRefusal1011(t, code, out, problem, ran)
			})
		}
	}
}
