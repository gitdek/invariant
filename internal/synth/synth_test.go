package synth

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/tla"
)

// example is a copy of the Go two-phase commit as it was when these tests
// were written, from the gate's own copies (D-0091), so the factory's
// rebuilds of the example can't change what they check. #72's rebuild
// replaced its request, which TestPrompt reads.
var example string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "invariant-synth-")
	if err != nil {
		panic(err)
	}
	example = filepath.Join(dir, "02-twophase-commit")
	from := filepath.Join("..", "verify", "testdata", "examples", "02-twophase-commit")
	err = filepath.WalkDir(from, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !d.Type().IsRegular() {
			return err
		}
		rel, _ := filepath.Rel(from, file)
		if strings.HasPrefix(rel, "_invariant"+string(filepath.Separator)) {
			rel = "." + rel[1:]
		}
		return copyFile(file, filepath.Join(example, rel))
	})
	if err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestReadStream(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"system","subtype":"init","model":"claude-opus-5","mcp_servers":[{"name":"invariant","status":"connected"}]}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Writing the model."},{"type":"tool_use","name":"Write"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"mcp__invariant__gate"}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result"}]}}`,
		`{"type":"result","subtype":"success","result":"The gate passed.","total_cost_usd":1.25,"num_turns":14}`,
	}, "\n")
	var transcript bytes.Buffer
	u, err := ReadStream(strings.NewReader(stream), &transcript)
	if err != nil {
		t.Fatal(err)
	}
	if u.Model != "claude-opus-5" || u.GateTool != "connected" || u.Outcome != "success" || u.Turns != 14 || u.CostUSD != 1.25 {
		t.Errorf("usage = %+v", u)
	}
	if u.ToolCalls["mcp__invariant__gate"] != 1 || u.ToolCalls["Write"] != 1 {
		t.Errorf("tool calls = %v", u.ToolCalls)
	}
	if strings.Count(transcript.String(), "\n") != 5 {
		t.Errorf("the transcript should hold every event")
	}
}

func TestPrepareAssembleAndTampered(t *testing.T) {
	p, err := project.Load(example)
	if err != nil {
		t.Fatal(err)
	}
	skeleton, err := Skeleton(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(skeleton, "TMCommit ==") || !strings.Contains(skeleton, "EarlyCommit ==") {
		t.Fatalf("the skeleton should keep the pinned bug and drop the model:\n%s", skeleton)
	}
	ws := t.TempDir()
	if err := Prepare(p, skeleton, ws); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(filepath.Join(ws, "twophase")); len(entries) != 0 {
		t.Fatal("the agent should start with an empty package")
	}
	// The agent writes code and, against the rules, weakens the lock and go.mod.
	os.WriteFile(filepath.Join(ws, "twophase", "twophase.go"), []byte("package twophase\n"), 0o644)
	os.WriteFile(filepath.Join(ws, ".invariant", "ratified.lock"), []byte(`{"statements": []}`), 0o644)
	os.WriteFile(filepath.Join(ws, "twophase", "go.mod"), []byte("module sneaky\n"), 0o644)

	tampered, err := Tampered(p, ws)
	if err != nil || len(tampered) != 1 || tampered[0] != ".invariant/ratified.lock" {
		t.Fatalf("Tampered = %v, %v; want the lock", tampered, err)
	}
	dst := filepath.Join(t.TempDir(), "result")
	if err := Assemble(p, ws, dst); err != nil {
		t.Fatal(err)
	}
	lock, _ := os.ReadFile(filepath.Join(dst, ".invariant", "ratified.lock"))
	original, _ := os.ReadFile(filepath.Join(example, ".invariant", "ratified.lock"))
	if !bytes.Equal(lock, original) {
		t.Error("the assembled project must carry the original lock")
	}
	if _, err := os.Stat(filepath.Join(dst, "twophase", "go.mod")); !os.IsNotExist(err) {
		t.Error("a go.mod inside the package must not be assembled")
	}
	if _, err := os.Stat(filepath.Join(dst, "twophase", "twophase.go")); err != nil {
		t.Error("the agent's code must be assembled")
	}
	// Every pin still matches in the skeleton the agent started from.
	src, _ := os.ReadFile(filepath.Join(ws, p.Manifest.Module))
	for _, s := range p.Lock.Statements {
		if h, err := tla.PinHash(string(src), s.Name, project.Model); err != nil || h != s.SHA256 {
			t.Errorf("the skeleton changed %s's pin", s.Name)
		}
	}
}

func TestPrompt(t *testing.T) {
	p, err := project.Load(example)
	if err != nil {
		t.Fatal(err)
	}
	skeleton, _ := Skeleton(p)
	request, _ := p.Request()
	got := Prompt(p, skeleton, request, 4, false, false)
	for _, want := range []string{"Implement two-phase commit", "`TCConsistent`", "`EarlyCommit`", "It must violate TCConsistent.",
		"`RM = {r1, r2, r3}`", "Go package `twophase`", "You have 4 gate runs", "func Try(s State, tried func(step string, args []any, next State))",
		"func Abstract(s State) map[string]any", `tried("RMPrepare", []any{map[string]any{"$mv": "r1"}}, next)`, `{"$mv": "p1"}`,
		tla.ModelMarker, "// +gobra", "The skeleton of"} {
		if !strings.Contains(got, want) {
			t.Errorf("the prompt lacks %q", want)
		}
	}
	if strings.Contains(got, "RMRcvCommitMsg(s State") {
		t.Error("the prompt must not contain the hand-built answer")
	}
	// Go's explorer tries every step, and the code refuses: nothing asks for
	// only the enabled steps, the skip copythis-ad#33 made (D-0090). The
	// request is people's words, so only the instructions are checked.
	goText := languages["go"].task(p, 4) + languages["go"].checks + languages["go"].primer
	for _, stale := range []string{"Successors", "For each action enabled", "guard them in the explorer", "requires 0 < b.N"} {
		if strings.Contains(goText, stale) {
			t.Errorf("the Go instructions still say %q", stale)
		}
	}
	if draft := Prompt(p, skeleton, request, 4, true, false); !strings.Contains(draft, "It's already drafted") || strings.Contains(draft, "The skeleton of") {
		t.Error("with a draft model, the prompt should say the model is drafted")
	}
}

// The agent's sandbox: the file tools and Invariant's tool, and nothing in
// the home directory.
func TestClaudeCodeSandbox(t *testing.T) {
	server := []string{"invariant", "mcp", "-formalize", "-parent-plan", "667", "-draft-context-endpoint", "http://127.0.0.1:12345/check-context",
		"-draft-context-token", strings.Repeat("a", 64), "-draft-context-sha256", "sha256:" + strings.Repeat("b", 64), "/workspace"}
	contextDir := filepath.Join(t.TempDir(), "context")
	args, err := ClaudeCode{Model: "opus", BudgetUSD: 5, MaxTurns: 80}.args(Job{Prompt: "p", GateServer: server, Tools: []string{"check"}, ReadOnlyPaths: []string{contextDir}, allowance: "127.0.0.1:12346"})
	if err != nil {
		t.Fatal(err)
	}
	flags := map[string]string{}
	for i := 0; i+1 < len(args); i++ {
		if strings.HasPrefix(args[i], "--") {
			flags[args[i]] = args[i+1]
		}
	}
	if flags["--tools"] != "Read,Write,Edit,Glob,Grep" {
		t.Errorf("--tools = %q; the agent must get only the file tools", flags["--tools"])
	}
	if flags["--allowedTools"] != "Read,Write,Edit,Glob,Grep,mcp__invariant__check" {
		t.Errorf("--allowedTools = %q", flags["--allowedTools"])
	}
	for _, deny := range []string{"Bash", "WebFetch", "WebSearch", "Task", "NotebookEdit", "Read(~/**)", "Grep(~/**)", "Glob(~/**)", "Write(~/**)", "Edit(~/**)",
		"Write(/" + contextDir + ")", "Write(/" + contextDir + "/**)", "Edit(/" + contextDir + ")", "Edit(/" + contextDir + "/**)"} {
		if !strings.Contains(","+flags["--disallowedTools"]+",", ","+deny+",") {
			t.Errorf("--disallowedTools lacks %s", deny)
		}
	}
	if flags["--mcp-config"] == "" || !contains(args, "--strict-mcp-config") {
		t.Error("the agent must get Invariant's MCP server and no other")
	}
	var config struct {
		Servers map[string]struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(flags["--mcp-config"]), &config); err != nil {
		t.Fatal(err)
	}
	got := config.Servers["invariant"]
	if len(config.Servers) != 1 || got.Command != server[0] || !reflect.DeepEqual(got.Args, server[1:]) || got.Env[ToolAllowanceEnv] != "127.0.0.1:12346" {
		t.Fatalf("caller context reference or tool allowance changed: %+v", config)
	}
	if len(flags["--mcp-config"]) > 8192 || slices.Contains(got.Args, "-draft-context") {
		t.Fatal("caller authority must use a short reference")
	}
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func TestOwnedByLanguage(t *testing.T) {
	ts := project.Manifest{Module: ".invariant/specs/Buf.tla", Code: "src", Language: "typescript", Conformance: "conformance.ts"}
	py := project.Manifest{Module: ".invariant/specs/Buf.tla", Code: "buffer", Language: "python", Conformance: "conformance.py"}
	gm := project.Manifest{Module: ".invariant/specs/Buf.tla", Code: "buffer", Language: "go"}
	for _, tc := range []struct {
		m    project.Manifest
		file string
		want bool
	}{
		{ts, ".invariant/specs/Buf.tla", true}, {ts, "src/machine.ts", true}, {ts, "src/machine.test.ts", true},
		{ts, "conformance.ts", true}, {ts, "package.json", false}, {ts, "src/package.json", false},
		{ts, "README.md", false}, {ts, ".invariant/ratified.lock", false},
		{py, "buffer/core.py", true}, {py, "test_buffer.py", true}, {py, "conformance.py", true},
		{py, "requirements.txt", false}, {py, "setup.py", false}, {py, "docs/test_x.py", false},
		{gm, "buffer/buffer.go", true}, {gm, "buffer/go.mod", false}, {gm, "go.mod", false}, {gm, "test_buffer.py", false},
	} {
		if got := owned(tc.m, tc.file); got != tc.want {
			t.Errorf("%s: owned(%s) = %v", tc.m.Language, tc.file, got)
		}
	}
}

// Assemble keeps the people's files and takes only what the agent owns.
func TestAssembleTypeScript(t *testing.T) {
	src, ws, dst := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "out")
	m := project.Manifest{Name: "buf", Module: ".invariant/specs/Buf.tla", Code: "src", Language: "typescript", Conformance: "conformance.ts", Exhaustive: true}
	write := func(dir string, files map[string]string) {
		for name, text := range files {
			if err := writeFile(filepath.Join(dir, name), text); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(src, map[string]string{".invariant/ratified.lock": "lock", ".invariant/request.md": "req", "package.json": `{"name": "buf"}`, ".invariant/specs/Buf.tla": "draft"})
	write(ws, map[string]string{".invariant/ratified.lock": "tampered", ".invariant/request.md": "req", "package.json": `{"dependencies": {"left-pad": "1"}}`,
		".invariant/specs/Buf.tla": "model", "src/machine.ts": "code", "src/machine.test.ts": "test", "conformance.ts": "driver", "NOTES.md": "stray"})
	p := &project.Project{Dir: src, Manifest: m}
	if err := Assemble(p, ws, dst); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{".invariant/ratified.lock": "lock", "package.json": `{"name": "buf"}`, ".invariant/specs/Buf.tla": "model",
		"src/machine.ts": "code", "src/machine.test.ts": "test", "conformance.ts": "driver"} {
		if b, err := os.ReadFile(filepath.Join(dst, name)); err != nil || string(b) != want {
			t.Errorf("%s = %q, %v; want %q", name, b, err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dst, "NOTES.md")); err == nil {
		t.Error("a file the agent doesn't own must not reach the project")
	}
	if got, _ := Tampered(p, ws); !reflect.DeepEqual(got, []string{".invariant/ratified.lock", "package.json"}) {
		t.Errorf("tampered = %v", got)
	}
}

func TestPromptByLanguage(t *testing.T) {
	lock := project.Lock{Bounds: map[string]string{"Cap": "2"}, Statements: []project.Statement{{Name: "Spec", Kind: project.Spec, Says: "s"}}}
	for lang, wants := range map[string][]string{
		"typescript": {"TypeScript code", "Node 24 runs", "`src/machine.ts`", "`conformance.ts`", `{"$set": [...]}`, "every state TLC finds", "and package.json are protected", "node --test"},
		"python":     {"Python code", "`buffer/core.py`", "`# +nagini`", "`test_buffer.py`", "`conformance.py`", "# Nagini, briefly", "Acc(list_pred(", `{"$mv": "p1"}`},
	} {
		m := project.Manifest{Module: ".invariant/specs/Buf.tla", Code: map[string]string{"typescript": "src", "python": "buffer"}[lang], Language: lang,
			Conformance: map[string]string{"typescript": "conformance.ts", "python": "conformance.py"}[lang], Exhaustive: true}
		got := Prompt(&project.Project{Manifest: m, Lock: lock}, "---- MODULE Buf ----\n====\n", "# Add a buffer", 4, true, false)
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Errorf("%s prompt lacks %q", lang, want)
			}
		}
		for _, unwanted := range []string{"Gobra", "go.mod", "Successors(s State)"} {
			if strings.Contains(got, unwanted) {
				t.Errorf("%s prompt mentions %q", lang, unwanted)
			}
		}
	}
}

// A project that checks existing code owns its model, its driver and the
// driver's helpers. The copies of the code it reads, and dependencies, never
// come back from the agent (D-0054).
func TestOwnedExisting(t *testing.T) {
	m := project.Manifest{Module: ".invariant/specs/Leases.tla", Code: ".", Language: "typescript", Conformance: "conformance.ts", Existing: []string{"src/lib"}}
	for rel, want := range map[string]bool{
		".invariant/specs/Leases.tla": true,
		"conformance.ts":              true,
		"harness.ts":                  true,
		"lib/steps.ts":                true,
		".invariant/ratified.lock":    false,
		".invariant/invariant.json":   false,
		"existing/src/lib/store.ts":   false,
		"package.json":                false,
		"node_modules/zod/index.js":   false,
		"lib/node_modules/x/index.js": false,
	} {
		if got := Owned(m, rel); got != want {
			t.Errorf("Owned(%s) = %v, want %v", rel, got, want)
		}
	}
}

// Every gate run stages the package around a project that checks existing
// code: the package's files and the named code come from the package, the
// project sits at its place in it, and the agent's copy of the code is
// ignored.
func TestStageExisting(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"package.json":      `{"name": "app"}`,
		"package-lock.json": `{"lockfileVersion": 3}`,
		"src/lib/store.ts":  "export class Store {}",
		"src/app/page.tsx":  "not named, not staged",
		"invariant/leases/.invariant/invariant.json":   `{"name": "leases", "module": ".invariant/specs/Leases.tla", "code": ".", "language": "typescript", "conformance": "conformance.ts", "existing": ["src/lib"]}`,
		"invariant/leases/.invariant/ratified.lock":    `{"decision": "test", "bounds": {"N": "1"}, "statements": [{"name": "Spec", "kind": "spec", "says": "s", "sha256": ""}, {"name": "TypeOK", "kind": "invariant", "says": "t", "sha256": ""}]}`,
		"invariant/leases/.invariant/specs/Leases.tla": "---- MODULE Leases ----\n====\n",
	}
	for name, text := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
	}
	p, err := project.Load(filepath.Join(root, "invariant", "leases"))
	if err != nil {
		t.Fatal(err)
	}
	ws := t.TempDir()
	for name, text := range map[string]string{
		".invariant/specs/Leases.tla": "---- MODULE Leases ----\n\\* the agent's model\n====\n",
		"conformance.ts":              "import { Store } from \"../../src/lib/store\";\n",
		"existing/src/lib/store.ts":   "export class Store { hacked = true }",
		"package.json":                `{"dependencies": {"left-pad": "1"}}`,
	} {
		p := filepath.Join(ws, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
	}
	dir := t.TempDir()
	proj, err := Stage(p, ws, dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "invariant", "leases"); proj != want {
		t.Fatalf("staged at %s, want %s", proj, want)
	}
	read := func(rel string) string {
		b, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		return string(b)
	}
	if got := read("src/lib/store.ts"); got != "export class Store {}" {
		t.Errorf("the staged code is %q; it must come from the package", got)
	}
	if read("src/app/page.tsx") != "" {
		t.Error("staged code the project doesn't name")
	}
	if got := read("invariant/leases/conformance.ts"); !strings.Contains(got, "src/lib/store") {
		t.Errorf("the driver is %q", got)
	}
	if !strings.Contains(read("invariant/leases/.invariant/specs/Leases.tla"), "the agent's model") {
		t.Error("the agent's model didn't reach the staged project")
	}
	if read("invariant/leases/existing/src/lib/store.ts") != "" || read("invariant/leases/package.json") != "" {
		t.Error("the agent's copy of the code, or its package.json, reached the gate")
	}
	if got := read("package.json"); got != `{"name": "app"}` {
		t.Errorf("the package's manifest is %q", got)
	}
}

// A driver that skips a step the model rules out hides the bug the check
// exists to find, as a driver did on copythis-ad#33 (D-0059). The prompt
// says so.
func TestExistingPromptForbidsSkippingSteps(t *testing.T) {
	root := t.TempDir()
	for name, text := range map[string]string{
		"package.json":      `{"name": "app"}`,
		"package-lock.json": `{"lockfileVersion": 3}`,
		"invariant/leases/.invariant/invariant.json": `{"name": "leases", "module": ".invariant/specs/Leases.tla", "code": ".", "language": "typescript", "conformance": "conformance.ts", "existing": ["src/lib"]}`,
		"invariant/leases/.invariant/ratified.lock":  `{"decision": "test", "bounds": {"N": "1"}, "statements": [{"name": "Spec", "kind": "spec", "says": "s", "sha256": ""}, {"name": "TypeOK", "kind": "invariant", "says": "t", "sha256": ""}]}`,
	} {
		p := filepath.Join(root, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
	}
	p, err := project.Load(filepath.Join(root, "invariant", "leases"))
	if err != nil {
		t.Fatal(err)
	}
	pr := Prompt(p, "", "request", 4, true, false)
	for _, want := range []string{"Never skip an operation because of the state the code is in", "`../../src/lib/...`", "The bounds are the only reason to skip"} {
		if !strings.Contains(pr, want) {
			t.Errorf("the existing-code prompt lacks %q", want)
		}
	}
}

// The agent may name its code's parameters in the manifest, and they reach
// the project. Any other change to the manifest is tampering, and discarded
// whole (D-0085).
func TestTheAgentNamesItsParameters(t *testing.T) {
	// A copy of the rate limiter whose manifest names no parameters, so the
	// test holds whatever the example's own manifest says.
	dir := filepath.Join(t.TempDir(), "limiter")
	if err := filepath.WalkDir("../../examples/04-api-rate-limiter", func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel("../../examples/04-api-rate-limiter", file)
		return copyFile(file, filepath.Join(dir, rel))
	}); err != nil {
		t.Fatal(err)
	}
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	p.Manifest.Parameters = nil
	b, err := json.Marshal(p.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".invariant", "invariant.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		edit     func(*project.Manifest)
		tampered bool
		want     []string
	}{
		{func(m *project.Manifest) { m.Parameters = []string{"Capacity", "MaxWaiting"} }, false, []string{"Capacity", "MaxWaiting"}},
		{func(m *project.Manifest) { m.Parameters = []string{"Capacity"}; m.Exhaustive = false }, true, nil},
	} {
		ws := t.TempDir()
		if err := Prepare(p, "---- MODULE RateLimiter ----\n====\n", ws); err != nil {
			t.Fatal(err)
		}
		m := p.Manifest
		c.edit(&m)
		b, _ := json.Marshal(m)
		if err := os.WriteFile(filepath.Join(ws, ".invariant", "invariant.json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
		tampered, err := Tampered(p, ws)
		if err != nil || (len(tampered) > 0) != c.tampered {
			t.Errorf("tampered = %v, %v; want %v", tampered, err, c.tampered)
		}
		dst := filepath.Join(t.TempDir(), "result")
		if err := Assemble(p, ws, dst); err != nil {
			t.Fatal(err)
		}
		var got project.Manifest
		b, _ = os.ReadFile(filepath.Join(dst, ".invariant", "invariant.json"))
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Parameters, c.want) || !got.Exhaustive {
			t.Errorf("assembled manifest %+v; want parameters %v and the rest as the people wrote it", got, c.want)
		}
	}
}

// Drivers are built on Invariant's harness, which the agent finds in its
// workspace and never ships: the gate writes its own in (D-0085).
func TestDriversUseTheHarness(t *testing.T) {
	for dir, wants := range map[string][]string{
		"../../examples/04-api-rate-limiter": {"`invariant-explore.ts`", "Never return `null` because of the state the code is in", "`\"parameters\"`", "**Every step tried:**"},
		"../../examples/03-log-buffer-py":    {"`from invariant_explore import Step, explore`", "Never return `None` because of the state the core is in", "`\"parameters\"`", "**Every step tried:**"},
	} {
		p, err := project.Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		prompt := Prompt(p, "", "", 4, false, false)
		for _, want := range wants {
			if !strings.Contains(prompt, want) {
				t.Errorf("%s: the prompt lacks %q", dir, want)
			}
		}
		if strings.Contains(prompt, "successors(s)") || strings.Contains(prompt, `\"traces\"`) {
			t.Errorf("%s: the prompt still asks for runs, or for only the enabled steps", dir)
		}
		ws := t.TempDir()
		if err := Prepare(p, "---- MODULE M ----\n====\n", ws); err != nil {
			t.Fatal(err)
		}
		name := "invariant-explore.ts"
		if p.Manifest.Language == "python" {
			name = "invariant_explore.py"
		}
		if _, err := os.Stat(filepath.Join(ws, name)); err != nil {
			t.Errorf("%s: the workspace lacks the harness: %v", dir, err)
		}
		dst := filepath.Join(t.TempDir(), "result")
		if err := Assemble(p, ws, dst); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dst, name)); !os.IsNotExist(err) {
			t.Errorf("%s: the harness reached the project", dir)
		}
	}
}

// A reviewer reads, and has nothing else: no writing, no gate, no shell.
func TestAReviewerOnlyReads(t *testing.T) {
	args, err := ClaudeCode{Model: "opus", BudgetUSD: 1, MaxTurns: 30}.args(Job{Prompt: "p", ReadOnly: true, ReadOnlyPaths: []string{filepath.Join(t.TempDir(), "context")}})
	if err != nil {
		t.Fatal(err)
	}
	flags := map[string]string{}
	for i := 0; i+1 < len(args); i++ {
		if strings.HasPrefix(args[i], "--") {
			flags[args[i]] = args[i+1]
		}
	}
	if flags["--tools"] != "Read,Glob,Grep" || flags["--allowedTools"] != "Read,Glob,Grep" {
		t.Errorf("tools %q, allowed %q; a reviewer only reads", flags["--tools"], flags["--allowedTools"])
	}
	if _, ok := flags["--mcp-config"]; ok || !contains(args, "--strict-mcp-config") {
		t.Error("a reviewer gets no MCP server at all")
	}
	for _, deny := range []string{"Bash", "Write", "Edit", "Read(~/**)"} {
		if !strings.Contains(","+flags["--disallowedTools"]+",", ","+deny+",") {
			t.Errorf("--disallowedTools lacks %s", deny)
		}
	}
}

// copyDir copies a project for a test to change.
func copyDir(from, to string) error {
	return filepath.WalkDir(from, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !d.Type().IsRegular() {
			return err
		}
		rel, _ := filepath.Rel(from, file)
		return copyFile(file, filepath.Join(to, rel))
	})
}

// reviewer is a backend that records the job it was given, and whether the
// harness was there to read, and answers.
type reviewer struct {
	job     *Job
	harness *bool
	answer  string
}

func (r reviewer) Name() string { return "reviewer" }

func (r reviewer) Run(_ context.Context, job Job) (Usage, error) {
	*r.job = job
	if r.harness != nil {
		_, err := os.Stat(filepath.Join(job.Workspace, "invariant-explore.ts"))
		*r.harness = err == nil
	}
	if r.answer == "" {
		r.answer = `{"approved":true,"text":"I read every step."}`
	}
	return Usage{Backend: "reviewer", CostUSD: 0.12, Outcome: "success", Summary: r.answer}, nil
}

func TestReviewDriver(t *testing.T) {
	var job Job
	dir := "../../examples/04-api-rate-limiter"
	var harness bool
	r, err := ReviewDriver(context.Background(), reviewer{job: &job, harness: &harness, answer: `{"approved":true,"text":"I found no problem. I checked every step."}`}, dir, filepath.Join(t.TempDir(), "review.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !r.Approved || r.Text != "I found no problem. I checked every step." || r.Usage.CostUSD != 0.12 {
		t.Errorf("review %+v", r)
	}
	if !job.ReadOnly || job.Workspace == dir || !strings.Contains(job.Workspace, "invariant-review-") {
		t.Errorf("job %+v; the reviewer reads a copy, read only", job)
	}
	if !harness {
		t.Error("the reviewer's copy lacks the harness it's told to read")
	}
	for _, want := range []string{"`conformance.ts`", "explores every state", "Claim nothing you didn't read",
		"a Done before the end, returns the node it was given", "never grows a set", "`invariant-explore.ts`, is in this directory"} {
		if !strings.Contains(job.Prompt, want) {
			t.Errorf("the review prompt lacks %q", want)
		}
	}
	res := &Result{Usage: Usage{CostUSD: 1}, Review: r}
	if res.Spend() != 1.12 {
		t.Errorf("spend %v; the review counts", res.Spend())
	}
	// A driver on the harness explores every state, whatever its manifest
	// says (D-0088), and its reviewer is told so.
	if _, err := ReviewDriver(context.Background(), reviewer{job: &job}, "../../examples/02-twophase-commit-ts", filepath.Join(t.TempDir(), "r.jsonl")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(job.Prompt, "explores every state") || strings.Contains(job.Prompt, "samples runs at random") {
		t.Errorf("a harness driver's review prompt:\n%s", job.Prompt)
	}
	// A Go project's explorer is its driver, and it's reviewed too (D-0090).
	// One with only Successors has the review as the check of its steps.
	dir = filepath.Join(t.TempDir(), "twophase")
	if err := copyDir("../../examples/02-twophase-commit", dir); err != nil {
		t.Fatal(err)
	}
	explorer := filepath.Join(dir, "twophase", "explore.go")
	if err := os.WriteFile(explorer, []byte("package twophase\n\nfunc Init() State { return State{} }\nfunc Successors(s State) []State { return nil }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r, err := ReviewDriver(context.Background(), reviewer{job: &job}, dir, filepath.Join(t.TempDir(), "r.jsonl")); err != nil || r == nil || r.Of != "explorer" {
		t.Fatalf("review %+v, %v; a Go explorer is reviewed", r, err)
	}
	for _, want := range []string{"reviewing an explorer that another agent wrote a moment ago. It drives a Go project's code", "An explorer is evidence", "the explorer is `twophase/explore.go`",
		"It has no `Try`, only `Successors`", "constants in a `const` block", "reports the state it was given", "the explorer's steps"} {
		if !strings.Contains(job.Prompt, want) {
			t.Errorf("the Go review prompt lacks %q:\n%s", want, job.Prompt)
		}
	}
	// One with Try is explored by the gate, which checks its attempts.
	if err := os.WriteFile(explorer, []byte("package twophase\n\nfunc Init() State { return State{} }\nfunc Try(s State, tried func(string, []any, State)) {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReviewDriver(context.Background(), reviewer{job: &job}, dir, filepath.Join(t.TempDir(), "r.jsonl")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(job.Prompt, "explores the code from `Init()` through `Try`") || strings.Contains(job.Prompt, "only `Successors`") {
		t.Errorf("the review prompt for an explorer with Try:\n%s", job.Prompt)
	}
	// A project with nothing that drives its code gets no review.
	if err := os.Remove(explorer); err != nil {
		t.Fatal(err)
	}
	if r, err := ReviewDriver(context.Background(), reviewer{job: &job}, dir, filepath.Join(t.TempDir(), "r.jsonl")); err != nil || r != nil {
		t.Errorf("review %+v, %v; there's nothing to review", r, err)
	}
}

// The agent thinks as hard as the factory's effort says, for building and
// for reviewing alike. No effort leaves Claude Code's own default.
func TestClaudeCodeEffort(t *testing.T) {
	for _, job := range []Job{{Prompt: "p", GateServer: []string{"invariant", "mcp"}}, {Prompt: "p", ReadOnly: true}} {
		args, err := ClaudeCode{Model: "opus", BudgetUSD: 5, MaxTurns: 80, Effort: "max"}.args(job)
		if err != nil {
			t.Fatal(err)
		}
		if i := slices.Index(args, "--effort"); i < 0 || i+1 >= len(args) || args[i+1] != "max" {
			t.Errorf("read-only %v: args %q, want --effort max", job.ReadOnly, args)
		}
		args, _ = ClaudeCode{Model: "opus", BudgetUSD: 5, MaxTurns: 80}.args(job)
		if slices.Contains(args, "--effort") {
			t.Errorf("read-only %v: no effort was set, but args %q pass one", job.ReadOnly, args)
		}
	}
}

// A run whose replies keep ending at the output limit with nothing but
// thinking is stopped after the second, before it spends its whole budget
// starting the same reasoning again. One such reply, then a tool call,
// carries on.
func TestReadStreamStopsAThinkingLoop(t *testing.T) {
	cut := `{"type":"user","message":{"content":[{"type":"text","text":"Output token limit hit. Resume directly."}]}}`
	loop := strings.Join([]string{
		`{"type":"assistant","message":{"id":"m1","content":[{"type":"tool_use","name":"Read"}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result"}]}}`,
		`{"type":"system","subtype":"thinking_tokens","estimated_tokens_delta":127950}`,
		`{"type":"assistant","message":{"id":"m2","content":[{"type":"thinking","thinking":""}]}}`,
		cut,
		`{"type":"assistant","message":{"id":"m3","content":[{"type":"thinking","thinking":""}]}}`,
		cut,
		`{"type":"assistant","message":{"id":"m4","content":[{"type":"tool_use","name":"Write"}]}}`,
	}, "\n")
	u, err := ReadStream(strings.NewReader(loop), nil)
	if err != ErrThinkingLoop {
		t.Fatalf("err %v, want the thinking loop stopped", err)
	}
	if u.ToolCalls["Write"] != 0 {
		t.Error("the stream was read past the second reply that ran out of room")
	}

	once := strings.Join([]string{
		`{"type":"assistant","message":{"id":"m1","content":[{"type":"thinking","thinking":""}]}}`,
		cut,
		`{"type":"assistant","message":{"id":"m2","content":[{"type":"thinking","thinking":""}]}}`,
		`{"type":"assistant","message":{"id":"m2","content":[{"type":"tool_use","name":"Write"}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result"}]}}`,
		`{"type":"assistant","message":{"id":"m3","content":[{"type":"thinking","thinking":""}]}}`,
		cut,
		`{"type":"result","subtype":"success","result":"Done.","num_turns":3}`,
	}, "\n")
	if u, err := ReadStream(strings.NewReader(once), nil); err != nil || u.Outcome != "success" || u.ToolCalls["Write"] != 1 {
		t.Errorf("err %v, usage %+v; one reply that ran out of room, then a tool call, should carry on", err, u)
	}
}
