package plumbing

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A process the runner didn't signal is said as killed, with its signal and
// the container's memory limit: never as an interruption, an unfinished test
// or a budget that ran out (#979).

func TestKillIsSaidWithItsSignalAndLimit979(t *testing.T) {
	test := Kill{Phase: "test", Program: "heavy.test", Package: "example.com/m/heavy", Name: "TestBig", Shard: 3,
		Signal: 9, SignalName: "SIGKILL", MemoryLimit: "4 GiB", OutOfMemory: true}
	for _, tc := range []struct {
		name string
		kill func(Kill) Kill
		want string
	}{
		{"out of memory", func(k Kill) Kill { return k },
			"The test binary running example.com/m/heavy/TestBig in shard 3 was killed by signal 9 (SIGKILL): the kernel killed it when the sandbox's processes reached the container's 4 GiB memory limit."},
		{"SIGKILL without the kernel's count", func(k Kill) Kill { k.OutOfMemory = false; return k },
			"The test binary running example.com/m/heavy/TestBig in shard 3 was killed by signal 9 (SIGKILL), which the runner didn't send; the kernel sends it when the sandbox's processes reach the container's 4 GiB memory limit."},
		{"an acceptance test", func(k Kill) Kill {
			k.Phase, k.Package, k.Name, k.Shard = "accept", "example.com/m/contract", "TestPinned", 0
			return k
		},
			"The test binary running example.com/m/contract/TestPinned was killed by signal 9 (SIGKILL): the kernel killed it when the sandbox's processes reached the container's 4 GiB memory limit."},
		{"test2json", func(k Kill) Kill { k.Program = "test2json"; return k },
			"test2json, reading the output of example.com/m/heavy/TestBig in shard 3, was killed by signal 9 (SIGKILL): the kernel killed it when the sandbox's processes reached the container's 4 GiB memory limit."},
		{"go vet", func(k Kill) Kill { k.Phase, k.Program, k.Package, k.Name, k.Shard = "vet", "go", "", "", 0; return k },
			"go, in the vet phase, was killed by signal 9 (SIGKILL): the kernel killed it when the sandbox's processes reached the container's 4 GiB memory limit."},
		{"another signal", func(k Kill) Kill { k.Signal, k.SignalName, k.OutOfMemory = 6, "SIGABRT", false; return k },
			"The test binary running example.com/m/heavy/TestBig in shard 3 was killed by signal 6 (SIGABRT), which the runner didn't send."},
		// The kernel kills for memory only with SIGKILL (#993's review).
		{"another signal while the kernel's count rose", func(k Kill) Kill { k.Signal, k.SignalName = 15, "SIGTERM"; return k },
			"The test binary running example.com/m/heavy/TestBig in shard 3 was killed by signal 15 (SIGTERM), which the runner didn't send, while the kernel killed another of the sandbox's processes at the container's 4 GiB memory limit."},
		{"a signal without a name", func(k Kill) Kill { k.Signal, k.SignalName, k.OutOfMemory = 64, "", false; return k },
			"The test binary running example.com/m/heavy/TestBig in shard 3 was killed by signal 64, which the runner didn't send."},
		{"a limit the record doesn't give", func(k Kill) Kill { k.MemoryLimit = ""; return k },
			"The test binary running example.com/m/heavy/TestBig in shard 3 was killed by signal 9 (SIGKILL): the kernel killed it when the sandbox's processes reached the container's memory limit."},
	} {
		if got := tc.kill(test).String(); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, tc.want)
		}
	}

	// The runner's records, as a run whose test the kernel killed gives them.
	record := func(fields map[string]any) string {
		b, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		return "@@result " + string(b)
	}
	plan := &Plan{Tests: []Test{{Name: "TestPinned", File: "contract/pinned_accept_test.go"}}}
	out := strings.Join([]string{
		record(map[string]any{"kind": "phase", "phase": "vet", "status": "passed"}), "@@invariant vet=0",
		record(map[string]any{"kind": "test", "package": "example.com/m/heavy", "name": "TestBig", "phase": "test", "status": "running", "shard": 3}),
		record(map[string]any{"kind": "killed", "phase": "test", "program": "heavy.test", "package": "example.com/m/heavy", "name": "TestBig", "shard": 3,
			"signal": 9, "signal_name": "SIGKILL", "memory_limit": "4 GiB", "out_of_memory": true}),
		record(map[string]any{"kind": "test", "package": "example.com/m/heavy", "name": "TestBig", "phase": "test", "status": "killed", "shard": 3}),
		record(map[string]any{"kind": "phase", "phase": "test", "status": "failed"}), "@@invariant test=1",
		record(map[string]any{"kind": "test", "package": "example.com/m/contract", "name": "TestPinned", "phase": "accept", "status": "passed", "file": "contract/pinned_accept_test.go"}),
		record(map[string]any{"kind": "phase", "phase": "accept", "status": "passed"}), "@@invariant accept=0",
		record(map[string]any{"kind": "done"}),
	}, "\n")
	r := parse(out, plan)
	if len(r.Killed) != 1 || r.Killed[0] != test {
		t.Fatalf("the killed record was read as %+v, want %+v", r.Killed, test)
	}
	if r.Passed() || r.Interrupted || r.TimedOut || r.DeadlineExceeded || len(r.Problems) > 0 {
		t.Fatalf("a kill was read as something else: %+v", r)
	}
	if len(r.TestResults) != 2 || r.TestResults[1].Name != "TestBig" || r.TestResults[1].Status != "killed" {
		t.Fatalf("the killed test's record: %+v", r.TestResults)
	}
	summary := r.Summary()
	if first, _, _ := strings.Cut(summary, "\n"); first != test.String() {
		t.Fatalf("the summary doesn't start with the kill:\n%s", summary)
	}
	for _, words := range []string{"test example.com/m/heavy/TestBig: killed (shard 3)", "Some tests failed, were killed, or didn't build."} {
		if !strings.Contains(summary, words) {
			t.Errorf("the summary lacks %q:\n%s", words, summary)
		}
	}
	notSaid979(t, summary)

	// A record from before #979 has no kills, and reads as it did.
	if r := parse(strings.Replace(out, record(map[string]any{"kind": "killed", "phase": "test", "program": "heavy.test", "package": "example.com/m/heavy", "name": "TestBig", "shard": 3,
		"signal": 9, "signal_name": "SIGKILL", "memory_limit": "4 GiB", "out_of_memory": true})+"\n", "", 1), plan); r.Killed != nil || r.Passed() ||
		strings.Contains(r.Summary(), "were killed") {
		t.Fatalf("a run without kills: %+v\n%s", r, r.Summary())
	}
}

// notSaid979 fails if text says a kill was something else.
func notSaid979(t *testing.T, text string) {
	t.Helper()
	for _, words := range []string{"interrupted", "unfinished", "did not complete", "timed out", "timeout", "ran out", "deadline"} {
		if strings.Contains(strings.ToLower(text), words) {
			t.Errorf("a kill was said as %q:\n%s", words, text)
		}
	}
}

// killer979 is a test file whose TestKilled starts a subtest and then has
// the kernel kill its process, as it does a process past the container's
// memory limit. With an events file, it first counts the kill there, as the
// kernel counts it in the container's memory events.
func killer979(pkg, events string, healthy bool) string {
	src := "package " + pkg + "\n" + `import ("fmt"; "os"; "syscall"; "testing")
var _ = fmt.Sscanf
`
	if healthy {
		src += "func TestHealthy(t *testing.T) {}\n"
	}
	count := ""
	if events != "" {
		count = counted979(events)
	}
	return src + `func TestKilled(t *testing.T) {
  t.Run("sub", func(t *testing.T) {
    ` + count + `
    if err := syscall.Kill(os.Getpid(), syscall.SIGKILL); err != nil { t.Fatal(err) }
  })
}
`
}

// counted979 is a test's statements that count one kill in events, as the
// kernel counts a process it killed for memory in the container's memory
// events. They need fmt and os.
func counted979(events string) string {
	return `var n int
    b, err := os.ReadFile(` + strconv.Quote(events) + `)
    if err != nil { t.Fatal(err) }
    if _, err := fmt.Sscanf(string(b), "oom_kill %d", &n); err != nil { t.Fatal(err) }
    if err := os.WriteFile(` + strconv.Quote(events) + `, []byte(fmt.Sprintf("oom_kill %d\n", n+1)), 0600); err != nil { t.Fatal(err) }`
}

// memoryEvents979 has the runner read the container's memory events from
// events, a file the test writes, rather than from the cgroup it runs in.
func memoryEvents979(t *testing.T, f *s397Fixture, events string) {
	t.Helper()
	s397Write(t, events, "oom_kill 0\n", 0o600)
	inner := filepath.Join(t.TempDir(), "docker")
	s397Write(t, inner, s397Docker, 0o755)
	s397Write(t, filepath.Join(f.bin, "docker"), `#!/usr/bin/env python3
import glob, os, sys
a = sys.argv[1:]
if a and a[0] == "run":
    for k, v in zip(a, a[1:]):
        if k in ("-v", "--volume") and v.endswith(":/src"):
            runners = glob.glob(os.path.join(v[:-len(":/src")], ".invariant-runner-*", "runner.py"))
            if len(runners) != 1:
                sys.exit("the staged runner is missing")
            text = open(runners[0]).read()
            if "/sys/fs/cgroup/memory.events" not in text:
                sys.exit("the runner no longer reads the container's memory events")
            open(runners[0], "w").write(text.replace("/sys/fs/cgroup/memory.events", `+strconv.Quote(events)+`))
os.execv(sys.executable, [sys.executable, `+strconv.Quote(inner)+`] + a)
`, 0o755)
}

func TestSandboxSaysKilledTestsAsKills979(t *testing.T) {
	for _, counted := range []bool{false, true} {
		name := "a signal"
		if counted {
			name = "the kernel's count of memory kills"
		}
		t.Run(name, func(t *testing.T) {
			f := s397New(t)
			events := ""
			if counted {
				events = filepath.Join(t.TempDir(), "memory.events")
				memoryEvents979(t, f, events)
			}
			f.pkg(t, "heavy", killer979("heavy", events, true))
			f.contract(t, false)
			f.warm(t)
			r := f.run(t, 60*time.Second, 40*time.Second)
			if r.Passed() || r.Interrupted || r.TimedOut || r.DeadlineExceeded {
				t.Fatalf("a killed test was said as something else: %+v\n%s", r, r.Output)
			}
			if len(r.Killed) != 1 {
				t.Fatalf("kills: %+v\n%s", r.Killed, r.Output)
			}
			k := r.Killed[0]
			if k.Phase != "test" || k.Package != "example.com/shards397/heavy" || k.Name != "TestKilled" || k.Shard < 1 || k.Shard > SandboxShards ||
				k.Signal != 9 || k.SignalName != "SIGKILL" || k.MemoryLimit != "4 GiB" || k.OutOfMemory != counted || k.Program == "" {
				t.Fatalf("the kill: %+v", k)
			}
			s397Status(t, r, "heavy", "TestKilled", "test", "killed")
			s397Status(t, r, "heavy", "TestKilled/sub", "test", "killed")
			s397Status(t, r, "heavy", "TestHealthy", "test", "passed")
			s397Status(t, r, "contract", "TestRatified", "accept", "passed")
			summary := r.Summary()
			if !strings.HasPrefix(summary, k.String()+"\n") {
				t.Errorf("the summary doesn't start with the kill:\n%s", summary)
			}
			s397Summary(t, r, "killed by signal 9 (SIGKILL)", "4 GiB memory limit", "heavy/TestKilled: killed")
			notSaid979(t, summary)
		})
	}
}

// A plan's check says an acceptance test the kernel killed was killed, not
// that it didn't complete with failure evidence (#979).
func TestCheckSaysKilledAcceptanceTestsAsKills979(t *testing.T) {
	f := s397New(t)
	events := filepath.Join(t.TempDir(), "memory.events")
	memoryEvents979(t, f, events)
	f.pkg(t, "heavy", "")
	f.accept(t, "heavy", "TestKilled", killer979("heavy", events, false))
	f.warm(t)
	c, err := Check(context.Background(), s397Draft(t, f), f.root, s397Checker(f, 60*time.Second))
	if err != nil || c == nil {
		t.Fatalf("Check: result=%+v, error=%v", c, err)
	}
	s397Status(t, c.Run, "heavy", "TestKilled", "accept", "killed")
	accepted := false
	for _, k := range c.Run.Killed {
		accepted = accepted || k.Phase == "accept" && k.Name == "TestKilled" && k.Signal == 9 && k.OutOfMemory
	}
	if !accepted || c.Run.Interrupted || c.Run.TimedOut || c.Run.DeadlineExceeded {
		t.Fatalf("the acceptance test's kill: %+v", c.Run)
	}
	for _, words := range []string{"the test binary running example.com/shards397/heavy/TestKilled was killed by signal 9 (SIGKILL)", "the container's 4 GiB memory limit",
		"so this run cannot establish that the acceptance tests fail on the code as it is"} {
		if !strings.Contains(c.Problem, words) {
			t.Errorf("the check's problem lacks %q: %s", words, c.Problem)
		}
	}
	notSaid979(t, c.Problem)
}

// The kernel kills for memory only with SIGKILL, so a test binary that dies
// of another signal while the kernel's count rises wasn't its memory kill:
// another of the container's processes was. The record still says the count
// rose, and the words name the limit without saying the kernel killed this
// one (#993's review).
func TestAnotherSignalIsntSaidAsTheKernelsKill979(t *testing.T) {
	f := s397New(t)
	events := filepath.Join(t.TempDir(), "memory.events")
	memoryEvents979(t, f, events)
	f.pkg(t, "heavy", "package heavy\n"+`import ("fmt"; "os"; "syscall"; "testing")
func TestHealthy(t *testing.T) {}
func TestTerminated(t *testing.T) {
    `+counted979(events)+`
    // Go's runtime ends the process with SIGTERM's own action.
    if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil { t.Fatal(err) }
    select {}
}
`)
	f.contract(t, false)
	f.warm(t)
	r := f.run(t, 60*time.Second, 40*time.Second)
	killedElsewhere979(t, r, "TestTerminated", 15, "SIGTERM")
	if r.Interrupted || r.TimedOut || r.DeadlineExceeded {
		t.Fatalf("a killed test was said as something else: %+v\n%s", r, r.Output)
	}
	s397Status(t, r, "heavy", "TestTerminated", "test", "killed")
	s397Status(t, r, "heavy", "TestHealthy", "test", "passed")
	notSaid979(t, r.Summary())
}

// When the kernel kills the test2json reading a test binary's output, the
// binary dies of SIGPIPE at its next write, which isn't the kernel's memory
// kill either. The converter the runner starts is go tool, which exits 1 when
// the test2json it runs is killed, so test2json's own death is no kill record
// (#993's review).
func TestABrokenPipeIsntSaidAsTheKernelsKill979(t *testing.T) {
	f := s397New(t)
	events := filepath.Join(t.TempDir(), "memory.events")
	memoryEvents979(t, f, events)
	f.pkg(t, "heavy", "package heavy\n"+`import ("fmt"; "os"; "os/exec"; "strconv"; "strings"; "syscall"; "testing"; "time")
func TestConverterKilled(t *testing.T) {
    // The runner started this binary and, just before it, its converter,
    // go tool test2json -t -p this package. go tool builds test2json or
    // finds it in the build cache, then runs it as its child.
    victim := 0
    for try := 0; try < 400 && victim == 0; try++ {
        time.Sleep(50 * time.Millisecond)
        out, err := exec.Command("/bin/ps", "-A", "-o", "pid=,ppid=,args=").Output()
        if err != nil { t.Fatal(err) }
        parent, converters := map[int]int{}, []int{}
        for _, l := range strings.Split(string(out), "\n") {
            f := strings.Fields(l)
            if len(f) < 3 { continue }
            pid, _ := strconv.Atoi(f[0])
            ppid, _ := strconv.Atoi(f[1])
            parent[pid] = ppid
            if strings.HasSuffix(f[2], "/test2json") && strings.HasSuffix(strings.Join(f[2:], " "), " -p example.com/shards397/heavy") {
                converters = append(converters, pid)
            }
        }
        for _, pid := range converters {
            if parent[parent[pid]] == os.Getppid() { victim = pid }
        }
    }
    if victim == 0 { t.Fatalf("no test2json appeared under go tool under this binary's runner %d", os.Getppid()) }
    `+counted979(events)+`
    if err := syscall.Kill(victim, syscall.SIGKILL); err != nil { t.Fatal(err) }
    for i := 0; i < 1000; i++ { fmt.Println("still writing", i); time.Sleep(5 * time.Millisecond) }
    t.Fatal("the test binary outlived its converter")
}
`)
	f.contract(t, false)
	f.warm(t)
	r := f.run(t, 60*time.Second, 40*time.Second)
	killedElsewhere979(t, r, "TestConverterKilled", 13, "SIGPIPE")
	s397Status(t, r, "heavy", "TestConverterKilled", "test", "killed")
}

// killedElsewhere979 checks that heavy's test name is the run's only kill,
// by the signal given while the kernel's count rose, and that the summary
// begins with it, saying the kernel killed another process.
func killedElsewhere979(t *testing.T, r Result, name string, signal int, signalName string) {
	t.Helper()
	if r.Passed() || len(r.Killed) != 1 {
		t.Fatalf("kills: %+v\n%s", r.Killed, r.Output)
	}
	k := r.Killed[0]
	if k.Phase != "test" || k.Package != "example.com/shards397/heavy" || k.Name != name || k.Shard < 1 || k.Shard > SandboxShards ||
		k.Signal != signal || k.SignalName != signalName || k.MemoryLimit != "4 GiB" || !k.OutOfMemory {
		t.Fatalf("the kill: %+v\n%s", k, r.Output)
	}
	want := fmt.Sprintf("The test binary running example.com/shards397/heavy/%s in shard %d was killed by signal %d (%s), which the runner didn't send, "+
		"while the kernel killed another of the sandbox's processes at the container's 4 GiB memory limit.", name, k.Shard, signal, signalName)
	if got := k.String(); got != want {
		t.Errorf("the kill was said as\n %q\nwant %q", got, want)
	}
	if summary := r.Summary(); !strings.HasPrefix(summary, want+"\n") || strings.Contains(summary, "the kernel killed it") {
		t.Errorf("the summary doesn't begin with the kill, or says the kernel killed it:\n%s", summary)
	}
}
