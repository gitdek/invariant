package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/repository"
)

// Use the existing command fixtures: Git, the contract loader, ownership,
// scope and command orchestration are real; only external checks are faked.
// No Docker, network access or macOS host is needed.
func badHeadContract1011(t *testing.T, c repository.Config, kind string) (string, string) {
	t.Helper()
	var object map[string]any
	if err := json.Unmarshal([]byte(gateJSON736(t, c)), &object); err != nil {
		t.Fatal(err)
	}
	switch kind {
	case "unknown part field":
		object["parts"].([]any)[0].(map[string]any)["future_test_minutes_1011"] = 30
		return gateJSON736(t, object), `unknown field "future_test_minutes_1011"`
	case "unknown root field":
		object["future_contract_option_1011"] = true
		return gateJSON736(t, object), `unknown field "future_contract_option_1011"`
	case "malformed JSON":
		return `{"version":`, "EOF"
	case "unsupported version":
		object["version"] = 999
		return gateJSON736(t, object), "unsupported version 999"
	case "missing declared file":
		object["agent_rules"] = []string{"missing-head-rules-1011.md"}
		return gateJSON736(t, object), "missing-head-rules-1011.md"
	default:
		t.Fatalf("unknown fixture kind %q", kind)
		return "", ""
	}
}

func requireHeadRefusal1011(t *testing.T, code int, out, problem string, ran []string) {
	t.Helper()
	if code != 1 || len(ran) != 0 {
		t.Errorf("unreadable head must fail before preparation or checks: code=%d ran=%q\n%s", code, ran, out)
	}
	for _, want := range []string{repository.Path, problem} {
		if !strings.Contains(out, want) {
			t.Errorf("head-contract failure must name %q:\n%s", want, out)
		}
	}
	lower := strings.ToLower(out)
	for _, want := range []string{"gate", "pinned", "invariant"} {
		if !strings.Contains(lower, want) {
			t.Errorf("failure must explain the gate's pinned Invariant, missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(lower, "every field") && !strings.Contains(lower, "all fields") {
		t.Errorf("failure must say the pinned Invariant has to read every declared field:\n%s", out)
	}
}

func copyHeadConfig1011(t *testing.T, c repository.Config) repository.Config {
	t.Helper()
	var result repository.Config
	if err := json.Unmarshal([]byte(gateJSON736(t, c)), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func removeHeadFile1011(t *testing.T, root, file string) {
	t.Helper()
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(file))); err != nil {
		t.Fatal(err)
	}
}

func TestCheckRepositoryHeadContract1011(t *testing.T) {
	for _, kind := range []string{"unknown part field", "unknown root field", "malformed JSON", "unsupported version", "missing declared file"} {
		t.Run(kind, func(t *testing.T) {
			f := gateFixtureFor736(t, "go", "pytest")
			body, problem := badHeadContract1011(t, f.config, kind)
			gateWrite736(t, f.root, repository.Path, body)
			gateCommit736(t, f.root)
			// Restoring only the worktree cannot conceal the committed error.
			gateWrite736(t, f.root, repository.Path, gateJSON736(t, f.config))
			r := f.runner()
			code, out := f.run(t.Context(), r, "-base", f.base)
			requireHeadRefusal1011(t, code, out, problem, r.events)
		})
	}

	t.Run("the supplied head is checked even when HEAD is valid", func(t *testing.T) {
		f := gateFixtureFor736(t, "go")
		body, problem := badHeadContract1011(t, f.config, "unknown part field")
		gateWrite736(t, f.root, repository.Path, body)
		bad := gateCommit736(t, f.root)
		gateWrite736(t, f.root, repository.Path, gateJSON736(t, f.config))
		gateCommit736(t, f.root)
		r := f.runner()
		code, out := f.run(t.Context(), r, "-base", f.base, bad)
		requireHeadRefusal1011(t, code, out, problem, r.events)
	})

	t.Run("a planned factory contract edit is also checked", func(t *testing.T) {
		f := gateFixtureFor736(t, "go", "pytest")
		f.native([]string{"api"}, repository.Path)
		body, problem := badHeadContract1011(t, f.config, "unknown part field")
		gateWrite736(t, f.root, repository.Path, body)
		gateCommit736(t, f.root)
		r := f.runner()
		code, out := f.run(t.Context(), r, f.factoryArgs()...)
		requireHeadRefusal1011(t, code, out, problem, r.events)
	})

	for _, failBaseTest := range []bool{false, true} {
		name := "valid edit still runs all base commands"
		if failBaseTest {
			name = "valid edit cannot remove a failing base test"
		}
		t.Run(name, func(t *testing.T) {
			f := gateFixtureFor736(t, "go", "pytest")
			candidate := copyHeadConfig1011(t, f.config)
			candidate.Parts = candidate.Parts[:1]
			candidate.Parts[0].TestMinutes = 55
			for phase := range candidate.Parts[0].Commands {
				candidate.Parts[0].Commands[phase] = repository.Command{NotApplicable: "The head would skip this check."}
			}
			gateWrite736(t, f.root, repository.Path, gateJSON736(t, candidate))
			head := gateCommit736(t, f.root)
			if _, err := repository.Load(t.Context(), f.root, head); err != nil {
				t.Fatalf("fixture must be a readable head contract: %v", err)
			}
			// Invalid uncommitted contents do not replace that readable head.
			gateWrite736(t, f.root, repository.Path, "not JSON\n")
			r := f.runner() // Its argv expectations are still the base's.
			if failBaseTest {
				r.failure = "test"
			}
			code, out := f.run(t.Context(), r, "-base", f.base, head)
			if failBaseTest {
				if code != 1 || !slices.Contains(r.commands, "api/test") || !strings.Contains(out, "test detail736") {
					t.Fatalf("head removed a failing base test: %d %q\n%s", code, r.commands, out)
				}
				return
			}
			want := []string{"api/format", "api/lint", "api/build", "api/test", "worker/format", "worker/lint", "worker/build", "worker/test"}
			if code != 0 || !slices.Equal(r.commands, want) {
				t.Fatalf("valid head replaced base checks: %d %q\n%s", code, r.commands, out)
			}
		})
	}

	t.Run("unchanged contract retains ordinary selection", func(t *testing.T) {
		f := gateFixtureFor736(t, "go", "pytest")
		gateWrite736(t, f.root, "worker/main.py", "VALUE = 7\n")
		head := gateCommit736(t, f.root)
		gateWrite736(t, f.root, repository.Path, "not JSON\n")
		r := f.runner()
		code, out := f.run(t.Context(), r, "-base", f.base, head)
		want := []string{"worker/format", "worker/lint", "worker/build", "worker/test"}
		if code != 0 || !slices.Equal(r.commands, want) {
			t.Fatalf("unchanged contract changed selection: %d %q\n%s", code, r.commands, out)
		}
	})

	for _, deleted := range []string{repository.Path, "README.md"} {
		t.Run("existing behavior when deleting "+deleted, func(t *testing.T) {
			f := gateFixtureFor736(t, "go", "pytest")
			f.config.CurrentState = []string{"README.md"}
			gateWrite736(t, f.root, repository.Path, gateJSON736(t, f.config))
			f.base = gateCommit736(t, f.root)
			removeHeadFile1011(t, f.root, deleted)
			head := gateCommit736(t, f.root)
			r := f.runner()
			code, out := f.run(t.Context(), r, "-base", f.base, head)
			if code != 0 || len(r.commands) != 8 {
				t.Fatalf("deletion must retain the existing base checks: %d %q\n%s", code, r.commands, out)
			}
		})
	}

	for _, valid := range []bool{false, true} {
		name := "invalid first contract"
		if valid {
			name = "valid first contract supplies no execution authority"
		}
		t.Run(name, func(t *testing.T) {
			f := gateFixtureFor736(t, "go")
			removeHeadFile1011(t, f.root, repository.Path)
			f.base = gateCommit736(t, f.root)
			body, problem := badHeadContract1011(t, f.config, "unknown part field")
			if valid {
				body = gateJSON736(t, f.config)
			}
			gateWrite736(t, f.root, repository.Path, body)
			head := gateCommit736(t, f.root)
			r := f.runner()
			code, out := f.run(t.Context(), r, "-base", f.base, head)
			if !valid {
				requireHeadRefusal1011(t, code, out, problem, r.events)
			} else if code != 0 || len(r.events) != 0 || !strings.Contains(out, "modeled-project checks apply") {
				t.Fatalf("first contract enabled head commands: %d %q\n%s", code, r.events, out)
			}
		})
	}
}

func TestCheckMacOSHeadContract1011(t *testing.T) {
	for _, kind := range []string{"unknown part field", "unknown root field", "malformed JSON", "unsupported version", "missing declared file"} {
		t.Run(kind, func(t *testing.T) {
			f := newMacOSFixture929(t, "0")
			base := f.commit()
			body, problem := badHeadContract1011(t, f.config, kind)
			gateWrite736(t, f.root, repository.Path, body)
			f.commit()
			gateWrite736(t, f.root, repository.Path, gateJSON736(t, f.config))
			code, out, ran := f.check("darwin", "-base", base)
			requireHeadRefusal1011(t, code, out, problem, ran)
		})
	}

	t.Run("the supplied head is checked even when HEAD is valid", func(t *testing.T) {
		f := newMacOSFixture929(t, "0")
		base := f.commit()
		body, problem := badHeadContract1011(t, f.config, "unknown part field")
		gateWrite736(t, f.root, repository.Path, body)
		bad := f.commit()
		gateWrite736(t, f.root, repository.Path, gateJSON736(t, f.config))
		f.commit()
		code, out, ran := f.check("darwin", "-base", base, bad)
		requireHeadRefusal1011(t, code, out, problem, ran)
	})

	for _, testExit := range []string{"0", "1"} {
		t.Run("valid edit keeps base macOS test exit "+testExit, func(t *testing.T) {
			f := newMacOSFixture929(t, testExit)
			base := f.commit()
			candidate := copyHeadConfig1011(t, f.config)
			candidate.Parts[0].MacOS = nil
			gateWrite736(t, f.root, repository.Path, gateJSON736(t, candidate))
			head := f.commit()
			if _, err := repository.Load(t.Context(), f.root, head); err != nil {
				t.Fatalf("fixture must be a readable head contract: %v", err)
			}
			gateWrite736(t, f.root, repository.Path, "not JSON\n")
			code, out, ran := f.check("darwin", "-base", base, head)
			wantCode := 0
			if testExit == "1" {
				wantCode = 1
			}
			want := []string{"build|candidate|local|no_token|no_projects", "vet|candidate|local|no_token|no_projects", "test|candidate|local|no_token|no_projects", "self_test|candidate|local|no_token|no_projects"}
			if code != wantCode || !slices.Equal(ran, want) {
				t.Fatalf("valid edit replaced base macOS checks: %d %q\n%s", code, ran, out)
			}
			if testExit == "1" && !strings.Contains(out, "Failed on macOS: app/test.") {
				t.Fatalf("base failure disappeared:\n%s", out)
			}
		})
	}

	for _, mode := range []string{"unchanged", "deleted contract", "deleted declared document"} {
		t.Run(mode, func(t *testing.T) {
			f := newMacOSFixture929(t, "0")
			base := f.commit()
			switch mode {
			case "deleted contract":
				removeHeadFile1011(t, f.root, repository.Path)
			case "deleted declared document":
				removeHeadFile1011(t, f.root, "SPEC.md")
			default:
				gateWrite736(t, f.root, "main.go", "package main\nfunc main() { println(1) }\n")
			}
			head := f.commit()
			if mode == "unchanged" {
				gateWrite736(t, f.root, repository.Path, "not JSON\n")
			}
			code, out, ran := f.check("darwin", "-base", base, head)
			if code != 0 || len(ran) != 4 || !strings.Contains(out, "Everything passed on macOS") {
				t.Fatalf("existing macOS behavior changed: %d %q\n%s", code, ran, out)
			}
		})
	}

	for _, baseKind := range []string{"no macOS parts", "no contract"} {
		for _, valid := range []bool{false, true} {
			name := baseKind + "/invalid head"
			if valid {
				name = baseKind + "/valid head"
			}
			t.Run(name, func(t *testing.T) {
				f := newMacOSFixture929(t, "0")
				if baseKind == "no contract" {
					removeHeadFile1011(t, f.root, repository.Path)
				} else {
					baseConfig := copyHeadConfig1011(t, f.config)
					baseConfig.Parts[0].MacOS = nil
					gateWrite736(t, f.root, repository.Path, gateJSON736(t, baseConfig))
				}
				base := f.commit()
				body, problem := badHeadContract1011(t, f.config, "unknown part field")
				if valid {
					body = gateJSON736(t, f.config)
				}
				gateWrite736(t, f.root, repository.Path, body)
				head := f.commit()
				code, out, ran := f.check("darwin", "-base", base, head)
				if !valid {
					requireHeadRefusal1011(t, code, out, problem, ran)
				} else if code != 0 || len(ran) != 0 || !strings.Contains(out, "nothing was checked here") {
					t.Fatalf("head enabled macOS checks the base doesn't declare: %d %q\n%s", code, ran, out)
				}
			})
		}
	}
}
