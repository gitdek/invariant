package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/synth"
	"github.com/gitdek/invariant/internal/tla"
	"github.com/gitdek/invariant/internal/toolchain"
)

// Intended production seam: modeledGateTool(p, workspace, toolchain, maxRuns,
// logPath) returns the very mcp.Tool installed by mcpCmd. It extracts the current
// closure without substituting verification, project staging or log writing.
// verifyCmd already has its own preparation seam, verifyToolchain.
func init() {
	if os.Getenv("CLI946_DOCKER") != "1" {
		return
	}
	args := os.Args[1:]
	all := " " + strings.Join(args, " ") + " "
	if len(args) > 0 && args[0] == "run" && strings.Contains(all, " gobra946 ") {
		mounts := map[string]string{}
		report := ""
		for i, arg := range args[:len(args)-1] {
			if arg == "-v" || arg == "--volume" {
				parts := strings.Split(args[i+1], ":")
				if len(parts) >= 2 {
					mounts[parts[1]] = parts[0]
				}
			}
			if arg == "-g" {
				report = args[i+1]
			}
		}
		if host := mounts[report]; report != "" && host != "" {
			if err := os.WriteFile(filepath.Join(host, "stats.json"), []byte(cli946TimeoutStats), 0644); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(91)
			}
		}
		fmt.Print(cli946TimeoutOutput)
		os.Exit(1)
	}
	if len(args) > 0 && args[0] == "run" && strings.Contains(all, " go946 ") {
		fmt.Print("@@invariant vet=0\n@@invariant test=0\ninvariant-agreement states=3 depth=3\n@@invariant agree=0\n")
		os.Exit(0)
	}
	os.Exit(reader603Docker(args))
}
func cli946Fixture(t *testing.T) (string, toolchain.Toolchain) {
	t.Helper()
	tc, _ := reader603Tools(t)
	tc.GobraImage = "gobra946"
	tc.GoImage = "go946"
	bin := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nexport CLI946_DOCKER=1\nexec '" + strings.ReplaceAll(exe, "'", "'\"'\"'") + "' \"$@\"\n"
	path := filepath.Join(bin, "docker")
	reader603Write(t, path, script)
	if err := os.Chmod(path, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	dir := t.TempDir()
	m := project.Manifest{Name: "timeout diagnostics", Module: ".invariant/specs/Reader603.tla", Code: "tiny", Language: "go"}
	lock := project.Lock{Decision: "timeout-fixture", Bounds: map[string]string{"Limit": "2"}, Statements: []project.Statement{{Name: "Spec", Kind: project.Spec, Says: "Advance, reset or poll."}, {Name: "Safe", Kind: project.Invariant, Says: "The count stays in bounds."}}}
	for i := range lock.Statements {
		h, err := tla.PinHashWith(reader603Model, map[string]string{"Helper603.tla": reader603Include}, lock.Statements[i].Name, project.Model)
		if err != nil {
			t.Fatal(err)
		}
		lock.Statements[i].SHA256 = h
	}
	for name, body := range map[string]string{
		".invariant/invariant.json": string(reader603JSON(t, m)), ".invariant/ratified.lock": string(reader603JSON(t, lock)),
		".invariant/request.md": "Build the tiny example.", ".invariant/specs/Reader603.tla": reader603Model, ".invariant/specs/Helper603.tla": reader603Include,
		"go.mod":          "module example/tiny\n\ngo 1.27.1\n",
		"tiny/tiny.go":    cli946TimeoutSource,
		"tiny/explore.go": "package tiny\ntype State int\nfunc Init() State {return 0}\nfunc Successors(s State) []State {return []State{(s+1)%3}}\n",
	} {
		reader603Write(t, filepath.Join(dir, name), body)
	}
	return dir, tc
}
func cli946Diagnostic(t *testing.T, text string) {
	t.Helper()
	for _, want := range []string{"Gobra", "tiny.go", "Branches", "(*Alpha).Start", "252ms", "(Beta).Start", "355ms", "Inc", "197ms", "package initialization", "6ms"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q:\n%s", want, text)
		}
	}
	if !strings.Contains(strings.ToLower(text), "unfinished") && !strings.Contains(text, "did not terminate") {
		t.Errorf("lost unfinished status:\n%s", text)
	}
	if strings.Contains(text, "Successors") {
		t.Errorf("unselected explorer reported as pending:\n%s", text)
	}
}
func TestGobra946CIGateNamesUnfinishedProof(t *testing.T) {
	dir, tc := cli946Fixture(t)
	old := verifyToolchain
	verifyToolchain = func(context.Context) (toolchain.Toolchain, error) { return tc, nil }
	t.Cleanup(func() { verifyToolchain = old })
	stdout, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer stdout.Close()
	stderr, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer stderr.Close()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = stdout, stderr
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	outDir := filepath.Join(t.TempDir(), "gate")
	code := verifyCmd(t.Context(), []string{"-out", outDir, dir})
	os.Stdout, os.Stderr = oldOut, oldErr
	if code != 2 {
		t.Errorf("timeout must remain a gate error (2), got %d", code)
	}
	text, err := os.ReadFile(stderr.Name())
	if err != nil {
		t.Fatal(err)
	}
	cli946Diagnostic(t, string(text))
	if strings.Contains(string(text), dir) {
		t.Fatal("gate diagnostic exposed host source path")
	}
	if _, err := os.Stat(filepath.Join(outDir, "receipt.json")); !os.IsNotExist(err) {
		t.Fatalf("timeout acquired a failed-Code receipt: %v", err)
	}
}
func TestGobra946AgentGateNamesUnfinishedProof(t *testing.T) {
	dir, tc := cli946Fixture(t)
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "gate.jsonl")
	tool := modeledGateTool(p, dir, tc, 4, log)
	if tool.Name != "gate" {
		t.Fatalf("wrong modeled tool: %s", tool.Name)
	}
	text, isError := tool.Call(t.Context(), json.RawMessage(`{}`))
	if !isError || !strings.Contains(text, "The gate couldn't run") {
		t.Fatalf("timeout changed tool outcome: %t %s", isError, text)
	}
	cli946Diagnostic(t, text)
	if !strings.Contains(text, "Gate run 1 of 4") {
		t.Fatal("timeout stopped consuming the run allowance")
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	var run synth.GateRun
	if err := json.Unmarshal(b, &run); err != nil {
		t.Fatal(err)
	}
	if run.Passed || run.Run != 1 {
		t.Fatalf("wrong timeout run record: %+v", run)
	}
	cli946Diagnostic(t, strings.Join(run.Failed, "\n"))
}

// Unedited captures supplied in issue #946, from Gobra image
// ghcr.io/viperproject/gobra@sha256:775879e8483561186291653d4c8a818c222eafd38f4b50a42d4b8873eebc9481.
// docker run --rm --cpus 2 --network none --platform linux/amd64
//   -v SRC:/work:ro -v REPORT:/report IMAGE --overflow
//   --packageTimeout T -g /report -i /work/tiny.go
// Finished: T=1170s, exit 0, 12 seconds wall time.
// Timeout: T=40s, exit 1, 45 seconds wall time.

const cli946TimeoutSource = `// +gobra
package tiny

type Alpha struct{ n int }

type Beta struct{ n int }

// @ requires acc(a)
// @ ensures acc(a)
func (a *Alpha) Start() { a.n = 1 }

// @ ensures r == b.n
func (b Beta) Start() (r int) { return b.n }

// @ requires 0 <= x && x < 100
// @ ensures r == x + 1
func Inc(x int) (r int) { return x + 1 }

// Expensive on purpose: Silicon explores each branch separately, 2^24 paths.
// @ ensures 0 <= r && r <= 24
func Branches(b0, b1, b2, b3, b4, b5, b6, b7, b8, b9, b10, b11, b12, b13, b14, b15, b16, b17, b18, b19, b20, b21, b22, b23 bool) (r int) {
	if b0 {
		r += 1
	}
	if b1 {
		r += 1
	}
	if b2 {
		r += 1
	}
	if b3 {
		r += 1
	}
	if b4 {
		r += 1
	}
	if b5 {
		r += 1
	}
	if b6 {
		r += 1
	}
	if b7 {
		r += 1
	}
	if b8 {
		r += 1
	}
	if b9 {
		r += 1
	}
	if b10 {
		r += 1
	}
	if b11 {
		r += 1
	}
	if b12 {
		r += 1
	}
	if b13 {
		r += 1
	}
	if b14 {
		r += 1
	}
	if b15 {
		r += 1
	}
	if b16 {
		r += 1
	}
	if b17 {
		r += 1
	}
	if b18 {
		r += 1
	}
	if b19 {
		r += 1
	}
	if b20 {
		r += 1
	}
	if b21 {
		r += 1
	}
	if b22 {
		r += 1
	}
	if b23 {
		r += 1
	}
	return r
}
`

const cli946TimeoutOutput = "Gobra 0.1.0-SNAPSHOT (<revision>@<branch>)\n(c) Copyright ETH Zurich 2012 - 2026\n18:30:03.557 [main] INFO viper.gobra.Gobra - Verifying package .. - tiny [18:30:03]\n18:30:43.812 [main] ERROR viper.gobra.Gobra - The verification of package .. - tiny timed out after 40 seconds.\n18:30:43.837 [main] ERROR viper.gobra.Gobra - The verification of member .. - tiny.Branches(bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool) did not terminate\n18:30:43.839 [main] INFO viper.gobra.Gobra - Writing report to /report/stats.json\n18:30:43.873 [main] INFO viper.gobra.Gobra - The verification of 1 member timed out.\n18:30:45.003 [Thread-0] INFO viper.gobra.Gobra - Writing report to /report/stats.json\n18:30:45.008 [ForkJoinPool-3-worker-2] ERROR viper.silicon.verifier.DefaultMainVerifier-00 - An exception was thrown while verifying method `Branches_6d28568e_F`.\n"

const cli946TimeoutStats = `[
  {
    "id": ".. - tiny.*Alpha.Start()",
    "pkgId": ".. - tiny",
    "pkg": "tiny",
    "name": "tiny.*Alpha.Start",
    "args": "()",
    "nodeType": "MethodDeclaration",
    "trusted": false,
    "abstract": false,
    "viperMembers": [
      {
        "name": "Start_6d28568e_PMAlpha",
        "taskName": ".. - tiny",
        "time": 252,
        "nodeType": "Method",
        "success": true,
        "cached": false,
        "fromImport": false,
        "hasBody": true,
        "verified": true
      }
    ],
    "dependencies": [

    ]
  }, 
  {
    "id": ".. - tiny.Inc(int)",
    "pkgId": ".. - tiny",
    "pkg": "tiny",
    "name": "tiny.Inc",
    "args": "(int)",
    "nodeType": "FunctionDeclaration",
    "trusted": false,
    "abstract": false,
    "viperMembers": [
      {
        "name": "Inc_6d28568e_F",
        "taskName": ".. - tiny",
        "time": 197,
        "nodeType": "Method",
        "success": true,
        "cached": false,
        "fromImport": false,
        "hasBody": true,
        "verified": true
      }
    ],
    "dependencies": [

    ]
  }, 
  {
    "id": ".. - tiny.Branches(bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool)",
    "pkgId": ".. - tiny",
    "pkg": "tiny",
    "name": "tiny.Branches",
    "args": "(bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool)",
    "nodeType": "FunctionDeclaration",
    "trusted": false,
    "abstract": false,
    "viperMembers": [
      {
        "name": "Branches_6d28568e_F",
        "taskName": ".. - tiny",
        "time": 0,
        "nodeType": "Method",
        "success": true,
        "cached": false,
        "fromImport": false,
        "hasBody": true,
        "verified": false
      }
    ],
    "dependencies": [

    ]
  }, 
  {
    "id": ".. - tiny.Beta.Start()",
    "pkgId": ".. - tiny",
    "pkg": "tiny",
    "name": "tiny.Beta.Start",
    "args": "()",
    "nodeType": "MethodDeclaration",
    "trusted": false,
    "abstract": false,
    "viperMembers": [
      {
        "name": "Start_6d28568e_MBeta",
        "taskName": ".. - tiny",
        "time": 355,
        "nodeType": "Method",
        "success": true,
        "cached": false,
        "fromImport": false,
        "hasBody": true,
        "verified": true
      }
    ],
    "dependencies": [

    ]
  }, 
  {
    "id": ".. - tiny... - tiny_package_init",
    "pkgId": ".. - tiny",
    "pkg": "tiny",
    "name": "tiny... - tiny_package_init",
    "args": "",
    "nodeType": "Package",
    "trusted": false,
    "abstract": false,
    "viperMembers": [
      {
        "name": "$INIT_6d28568e_c33ee64f",
        "taskName": ".. - tiny",
        "time": 6,
        "nodeType": "Method",
        "success": true,
        "cached": false,
        "fromImport": false,
        "hasBody": true,
        "verified": true
      }
    ],
    "dependencies": [

    ]
  }
]
`
