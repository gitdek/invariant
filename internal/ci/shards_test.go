package ci

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// sharded are the packages whose tests run in invariant/verify-tests'
// shards instead of invariant/verify's unit-test step (#345, #570).
var sharded = []string{"/internal/plumbing$", "/internal/verify$"}

func workflow(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "gate.yml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The unit-test step leaves out exactly the packages the shards run, so no
// test runs twice and none is left out.
func TestUnitStepLeavesOutTheShardedPackages(t *testing.T) {
	line := regexp.MustCompile(`(?m)^\s*go test -timeout 20m \$\(go list \./\.\.\. \| grep -v (.*)\)\s*$`).FindStringSubmatch(workflow(t))
	if line == nil {
		t.Fatal("gate.yml has no unit-test step listing every package but the sharded ones")
	}
	var left []string
	for _, m := range regexp.MustCompile(`-e '([^']+)'`).FindAllStringSubmatch(line[1], -1) {
		left = append(left, m[1])
	}
	slices.Sort(left)
	if !slices.Equal(left, sharded) {
		t.Errorf("the unit-test step leaves out %q, want %q", left, sharded)
	}
}

// invariant/verify-tests runs both packages, in four shards.
func TestVerifyTestsShardBothPackagesInFour(t *testing.T) {
	w := workflow(t)
	start := strings.Index(w, "\n  verify-tests:\n")
	if start < 0 {
		t.Fatal("gate.yml has no verify-tests job")
	}
	job := w[start+1:]
	// The job ends where the next job's key starts, two spaces in.
	if end := regexp.MustCompile(`(?m)^  [A-Za-z0-9_-]+:\s*$`).FindAllStringIndex(job, 2); len(end) == 2 {
		job = job[:end[1][0]]
	}
	if !strings.Contains(job, "shard: ['1/4', '2/4', '3/4', '4/4']") {
		t.Error("invariant/verify-tests doesn't run in four shards")
	}
	if !strings.Contains(job, `.github/shard-tests.sh "${{ matrix.shard }}" -timeout 20m -- ./internal/verify/ ./internal/plumbing/`) {
		t.Error("invariant/verify-tests doesn't shard internal/verify's and internal/plumbing's tests together")
	}
}

// The four shards together run every top-level test of every package they're
// given exactly once.
func TestFourShardsRunEveryTestOnce(t *testing.T) {
	for _, tool := range []string{"bash", "go", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("the shard script needs %s: %v", tool, err)
		}
	}
	script, err := filepath.Abs(filepath.Join("..", "..", ".github", "shard-tests.sh"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.invalid/shards\n\ngo 1.21\n")
	var want []string
	for _, pkg := range []string{"one", "two"} {
		var src strings.Builder
		src.WriteString("package " + pkg + "\n\nimport \"testing\"\n")
		for _, name := range []string{"Alpha", "Bravo", "Charlie", "Delta", "Echo", "Foxtrot", "Golf"} {
			test := "Test" + strings.ToUpper(pkg[:1]) + pkg[1:] + name
			src.WriteString("\nfunc " + test + "(t *testing.T) { t.Log(\"ran " + pkg + " " + test + "\") }\n")
			want = append(want, pkg+" "+test)
		}
		write(pkg+"/"+pkg+"_test.go", src.String())
	}
	var ran []string
	for _, k := range []string{"1/4", "2/4", "3/4", "4/4"} {
		cmd := exec.Command("bash", script, k, "-v", "--", "./one/", "./two/")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOFLAGS=-count=1", "GOWORK=off")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("shard %s: %v\n%s", k, err, out)
		}
		for _, m := range regexp.MustCompile(`ran (one|two) (Test\w+)`).FindAllStringSubmatch(string(out), -1) {
			ran = append(ran, m[1]+" "+m[2])
		}
	}
	slices.Sort(ran)
	slices.Sort(want)
	if !slices.Equal(ran, want) {
		t.Errorf("the four shards ran %q, want each of %q once", ran, want)
	}
}

// A stand-in for go test. Each package is a directory of $FAKE_GO's, whose
// file "tests" lists its top-level tests, a line each, "tagged" the ones a
// build tag adds, and "events", if there is one, the JSON that go test -json
// prints when it runs. Without one, each test it runs prints "ran PACKAGE
// TEST". A file "fails" makes its run, though not its list, exit 1, as go
// test does when a test fails. It notes each call.
const fakeGo = `#!/usr/bin/env bash
set -eu
printf '%s\n' "$*" >> "$FAKE_GO/calls"
[ "$1" = test ] || exit 2
shift
list="" run=".*" tags=""
while [ $# -gt 1 ]; do
  case $1 in
    -list) list=$2; shift 2 ;;
    -run) run=$2; shift 2 ;;
    -tags) tags=$2; shift 2 ;;
    *) shift ;;
  esac
done
pkg=${1#./}
pkg=${pkg%/}
names() {
  cat "$FAKE_GO/$pkg/tests"
  if [ -n "$tags" ] && [ -f "$FAKE_GO/$pkg/tagged" ]; then cat "$FAKE_GO/$pkg/tagged"; fi
}
if [ -n "$list" ]; then
  names | { grep -E -- "$list" || true; }
  printf 'ok  \t%s\t0.01s\n' "$pkg"
  exit 0
fi
if [ -f "$FAKE_GO/$pkg/events" ]; then
  cat "$FAKE_GO/$pkg/events"
else
  names | { grep -E -- "$run" || true; } | while read -r test; do
    printf '{"Time":"2026-12-07T00:00:00Z","Action":"run","Test":"%s"}\n' "$test"
    printf '{"Time":"2026-12-07T00:00:00Z","Action":"output","Test":"%s","Output":"ran %s %s\\n"}\n' "$test" "$pkg" "$test"
    printf '{"Time":"2026-12-07T00:00:01Z","Action":"pass","Test":"%s","Elapsed":1}\n' "$test"
  done
fi
[ ! -f "$FAKE_GO/$pkg/fails" ] || exit 1
`

// shardRig runs a copy of the shard script, with a cost table of its own
// beside it, over the stand-in's packages, as the workflow job job.
type shardRig struct {
	t      *testing.T
	script string
	fake   string
	job    string
}

func newShardRig(t *testing.T, packages map[string][]string) *shardRig {
	t.Helper()
	for _, tool := range []string{"bash", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("the shard script needs %s: %v", tool, err)
		}
	}
	src, err := os.ReadFile(filepath.Join("..", "..", ".github", "shard-tests.sh"))
	if err != nil {
		t.Fatal(err)
	}
	r := &shardRig{t: t, script: filepath.Join(t.TempDir(), ".github", "shard-tests.sh"), fake: t.TempDir(), job: "integration"}
	r.write(r.script, string(src))
	r.write(filepath.Join(r.fake, "go"), fakeGo)
	for pkg, tests := range packages {
		r.write(filepath.Join(r.fake, pkg, "tests"), strings.Join(tests, "\n")+"\n")
	}
	return r
}

func (r *shardRig) write(path, body string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		r.t.Fatal(err)
	}
}

// table writes the cost table beside the script, or takes it away.
func (r *shardRig) table(text string) {
	r.t.Helper()
	path := filepath.Join(filepath.Dir(r.script), "test-costs.txt")
	if text == "" {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			r.t.Fatal(err)
		}
		return
	}
	r.write(path, text)
}

// shard runs shard k, such as "1/2", with args, and returns its output and
// its exit status.
func (r *shardRig) shard(k string, args ...string) (string, int) {
	r.t.Helper()
	cmd := exec.Command("bash", append([]string{r.script, k}, args...)...)
	cmd.Env = append(os.Environ(), "PATH="+r.fake+string(os.PathListSeparator)+os.Getenv("PATH"), "FAKE_GO="+r.fake, "GITHUB_JOB="+r.job)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		r.t.Fatalf("shard %s: %v\n%s", k, err, out)
	}
	return string(out), cmd.ProcessState.ExitCode()
}

// run runs shard k, which must pass, and returns its output.
func (r *shardRig) run(k string, args ...string) string {
	r.t.Helper()
	out, status := r.shard(k, args...)
	if status != 0 {
		r.t.Fatalf("shard %s exited %d:\n%s", k, status, out)
	}
	return out
}

// deal runs each of n shards with args, and returns the shard each test ran
// in, by "PACKAGE TEST". A test that runs twice fails the test, and so do
// shards whose counts of the tests they run don't add up to the list's.
func (r *shardRig) deal(n int, args ...string) map[string]int {
	r.t.Helper()
	ran, count, listed := map[string]int{}, 0, -1
	for k := 1; k <= n; k++ {
		out := r.run(fmt.Sprintf("%d/%d", k, n), args...)
		for _, m := range regexp.MustCompile(`(?m)^ran (\S+ \S+)$`).FindAllStringSubmatch(out, -1) {
			if s, twice := ran[m[1]]; twice {
				r.t.Errorf("%s ran in shard %d and in shard %d", m[1], s, k)
			}
			ran[m[1]] = k
		}
		m := regexp.MustCompile(`(?m)^Shard \d+/\d+ runs (\d+) of (\d+) tests\.$`).FindStringSubmatch(out)
		if m == nil {
			r.t.Fatalf("shard %d/%d doesn't say how many tests it runs:\n%s", k, n, out)
		}
		mine, all := 0, 0
		fmt.Sscan(m[1], &mine)
		fmt.Sscan(m[2], &all)
		if listed >= 0 && all != listed {
			r.t.Errorf("shard %d/%d lists %d tests, and another listed %d", k, n, all, listed)
		}
		count, listed = count+mine, all
	}
	if count != listed {
		r.t.Errorf("the shards run %d tests between them, of %d listed", count, listed)
	}
	return ran
}

func names(dealt map[string]int) []string {
	var all []string
	for test := range dealt {
		all = append(all, test)
	}
	slices.Sort(all)
	return all
}

var phonetic = []string{"Alpha", "Bravo", "Charlie", "Delta", "Echo", "Foxtrot", "Golf"}

func twoPackages() (map[string][]string, []string) {
	packages, all := map[string][]string{}, []string(nil)
	for _, pkg := range []string{"one", "two"} {
		for _, name := range phonetic {
			test := "Test" + strings.ToUpper(pkg[:1]) + pkg[1:] + name
			packages[pkg] = append(packages[pkg], test)
			all = append(all, pkg+" "+test)
		}
	}
	slices.Sort(all)
	return packages, all
}

// The shards deal tests by what .github/test-costs.txt says they cost, and
// still run every test exactly once, whatever the table says: present,
// absent, wrong about every test, or naming tests and packages that are
// gone (#990). A stale table only costs balance.
func TestEveryTestRunsInOneShardWhateverTheCostTable(t *testing.T) {
	packages, all := twoPackages()
	for _, c := range []struct{ name, table string }{
		{"no table", ""},
		{"a table", "# A comment, and a blank line.\n\nintegration one TestOneBravo 300\nintegration one TestOneDelta 200\nintegration two TestTwoGolf 120 # the slowest of two\nreal-python one TestOneAlpha 900\n"},
		{"a table wrong about every test", "integration one TestOneAlpha 1\nintegration one TestOneBravo 2\nintegration one TestOneCharlie 3\nintegration one TestOneDelta 1000\nintegration one TestOneEcho 999\nintegration one TestOneFoxtrot 0\nintegration one TestOneGolf 7\nintegration two TestTwoAlpha 70\nintegration two TestTwoBravo 70\nintegration two TestTwoCharlie 70\nintegration two TestTwoDelta 70\nintegration two TestTwoEcho 70\nintegration two TestTwoFoxtrot 70\nintegration two TestTwoGolf 70\n"},
		{"a table of tests that are gone", "integration one TestOneHotel 500\nintegration three TestThreeAlpha 400\nintegration two TestTwoGolf\nintegration two TestTwoEcho slow\nintegration one TestOneAlpha 12 34\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newShardRig(t, packages)
			r.table(c.table)
			for _, n := range []int{1, 2, 3, 4, 5} {
				if got := names(r.deal(n, "-count=1", "--", "./one/", "./two/")); !slices.Equal(got, all) {
					t.Errorf("%d shards ran %q, want each of %q once", n, got, all)
				}
			}
		})
	}
}

// A deal depends on the tests listed and the table alone, so two deals of
// them are the same, whichever order the packages are named in.
func TestTwoDealsOfTheSameTestsAndTableAreTheSame(t *testing.T) {
	packages, _ := twoPackages()
	for _, c := range []struct {
		name     string
		packages map[string][]string
		table    string
		n        int
	}{
		{"a table", packages, "integration one TestOneBravo 300\nintegration one TestOneDelta 200\nintegration two TestTwoGolf 120\nintegration two TestTwoAlpha 120\n", 3},
		// Every test costs the same, so only their packages and names
		// order them. Taken in the order the packages are named, ./two/'s
		// tests would be dealt first, and the shards would swap tests.
		{"no table", map[string][]string{"one": {"TestOneAlpha", "TestOneBravo", "TestOneCharlie"}, "two": {"TestTwoDelta", "TestTwoEcho", "TestTwoFoxtrot"}}, "", 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newShardRig(t, c.packages)
			r.table(c.table)
			first := r.deal(c.n, "--", "./one/", "./two/")
			if again := r.deal(c.n, "--", "./one/", "./two/"); !maps.Equal(again, first) {
				t.Errorf("the same tests and table were dealt %v, then %v", first, again)
			}
			if reversed := r.deal(c.n, "--", "./two/", "./one/"); !maps.Equal(reversed, first) {
				t.Errorf("the same tests and table were dealt %v, then with the packages named the other way round %v", first, reversed)
			}
		})
	}
}

// The heaviest tests go first, each to the shard where its package's share
// costs least so far, since each package's share runs as its own go test
// with its own timeout. Dealt every other test by name, TestOneBravo and
// TestOneDelta would share a shard.
func TestHeavyTestsAreSpreadOverTheShards(t *testing.T) {
	packages, _ := twoPackages()
	for _, c := range []struct{ name, table string }{
		{"two heavy tests", "integration one TestOneBravo 1000\nintegration one TestOneDelta 900\n"},
		{"two heavy tests named as the workflow names their package", "integration ./one/ TestOneBravo 1000\nintegration ./one/ TestOneDelta 900\n"},
		{"two heavy tests beside a heavier one of another package's", "integration one TestOneBravo 1000\nintegration one TestOneDelta 900\nintegration two TestTwoAlpha 3000\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newShardRig(t, packages)
			r.table(c.table)
			dealt := r.deal(2, "--", "./one/", "./two/")
			if dealt["one TestOneBravo"] == dealt["one TestOneDelta"] {
				t.Errorf("TestOneBravo and TestOneDelta both ran in shard %d: %v", dealt["one TestOneBravo"], dealt)
			}
			// Where its package's shares cost the same, a test goes to the
			// shard that costs least in all.
			if strings.Contains(c.table, "TestTwoAlpha") && dealt["two TestTwoAlpha"] == dealt["one TestOneBravo"] {
				t.Errorf("TestOneBravo ran beside TestTwoAlpha, in shard %d, rather than in the shard that cost nothing yet: %v", dealt["one TestOneBravo"], dealt)
			}
			// Bravo goes first, to the lowest shard its package's share and
			// the shards as a whole leave free, and Delta to the other one.
			// The light tests then fill in behind Delta, the lighter.
			for _, name := range phonetic {
				test := "one TestOne" + name
				want := dealt["one TestOneDelta"]
				if name == "Bravo" {
					want = 3 - want
				}
				if dealt[test] != want {
					t.Errorf("%s ran in shard %d, want %d: %v", test, dealt[test], want, dealt)
				}
			}
		})
	}
	t.Run("the heaviest first", func(t *testing.T) {
		// Dealt in the order of their names, TestThreeDelta would join
		// TestThreeBravo, and that shard would cost 15 seconds, not 14.
		r := newShardRig(t, map[string][]string{"three": {"TestThreeAlpha", "TestThreeBravo", "TestThreeCharlie", "TestThreeDelta"}})
		r.table("integration three TestThreeAlpha 4\nintegration three TestThreeCharlie 6\nintegration three TestThreeDelta 10\n")
		dealt := r.deal(2, "--", "./three/")
		if want := map[string]int{"three TestThreeDelta": 1, "three TestThreeCharlie": 2, "three TestThreeBravo": 2, "three TestThreeAlpha": 1}; !maps.Equal(dealt, want) {
			t.Errorf("the tests were dealt %v, want %v", dealt, want)
		}
	})
	t.Run("another job's table", func(t *testing.T) {
		r := newShardRig(t, packages)
		untabled := r.deal(2, "--", "./one/", "./two/")
		r.table("real-python one TestOneBravo 1000\nreal-python one TestOneDelta 900\n")
		if dealt := r.deal(2, "--", "./one/", "./two/"); !maps.Equal(dealt, untabled) {
			t.Errorf("another job's costs changed the deal from %v to %v", untabled, dealt)
		}
		if untabled["one TestOneBravo"] != untabled["one TestOneDelta"] {
			t.Errorf("without costs, tests aren't dealt every other one, by name: %v", untabled)
		}
	})
}

// -tag lists only the tests the tag adds, -run narrows the list, and every
// other flag reaches go test as it was given.
func TestShardFlagsReachGoTest(t *testing.T) {
	r := newShardRig(t, map[string][]string{"one": {"TestOneAlpha", "TestOnePython"}})
	r.write(filepath.Join(r.fake, "one", "tagged"), "TestOneTagged\nTestOneTaggedPython\n")
	r.table("integration one TestOneTaggedPython 50\n")
	out := r.run("1/1", "-tag", "integration", "-run", "Python", "-count=1", "-timeout", "20m", "--", "./one/")
	if !strings.Contains(out, "Shard 1/1 runs 1 of 1 tests.\n") || !strings.Contains(out, "ran one TestOneTaggedPython\n") {
		t.Errorf("the shard didn't run the one tagged Python test alone:\n%s", out)
	}
	calls, err := os.ReadFile(filepath.Join(r.fake, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	want := "test -list Python ./one/\ntest -tags integration -list Python ./one/\ntest -json -tags integration -count=1 -timeout 20m -run ^(TestOneTaggedPython)$ ./one/\n"
	if string(calls) != want {
		t.Errorf("go test was called\n%s\nwant\n%s", calls, want)
	}
}

// Each shard's log ends with its slowest tests in the seconds the table
// counts: from each test's start to the line that gives its result, its
// parallel subtests in and any wait to run beside others out, and tests
// that run in parallel split the time they took together. That's the 20
// slowest, any other of 10 seconds or more, and any that hadn't finished
// when its package stopped, counted to the package's last event.
func TestTheSlowestTestsAreCountedAsTheTableCountsThem(t *testing.T) {
	// Times are written as go test writes them on a laptop in New York in
	// December, to the microsecond.
	stamp := func(at float64) string {
		whole := int(at)
		return fmt.Sprintf("2026-12-07T09:%02d:%02d.%06d-05:00", whole/60, whole%60, int((at-float64(whole))*1e6+0.5))
	}
	event := func(at float64, action, test string) string {
		return fmt.Sprintf(`{"Time":%q,"Action":%q,"Package":"example.invalid/x","Test":%q}`+"\n", stamp(at), action, test)
	}
	// output is a line test prints, or the package when test is "".
	output := func(at float64, test, line string) string {
		if test == "" {
			return fmt.Sprintf(`{"Time":%q,"Action":"output","Package":"example.invalid/x","Output":%q}`+"\n", stamp(at), line+"\n")
		}
		return fmt.Sprintf(`{"Time":%q,"Action":"output","Package":"example.invalid/x","Test":%q,"Output":%q}`+"\n", stamp(at), test, line+"\n")
	}
	one := event(0, "run", "TestSerial") + output(10.25, "TestSerial", "--- PASS: TestSerial (10.25s)") + event(10.25, "pass", "TestSerial") +
		event(10.25, "run", "TestParallelLong") + event(10.25, "pause", "TestParallelLong") +
		event(10.25, "run", "TestParent") + event(10.25, "run", "TestParent/a") + event(10.25, "pause", "TestParent/a") +
		event(10.5, "cont", "TestParent/a") + output(40.25, "TestParent/a", "    --- PASS: TestParent/a (29.75s)") + event(40.25, "pass", "TestParent/a") +
		output(40.25, "TestParent", "--- PASS: TestParent (0.00s)") + event(40.25, "pass", "TestParent") +
		event(40.25, "run", "TestParallelShort") + event(40.25, "pause", "TestParallelShort") +
		// TestWaiting never got its turn to run beside the others, so it
		// held nothing.
		event(40.25, "run", "TestWaiting") + event(40.25, "pause", "TestWaiting") +
		event(40.25, "cont", "TestParallelLong") + event(40.25, "cont", "TestParallelShort") +
		// The JSON gives a test's result only when the line after its
		// result's line comes, as go test writes it, so TestParallelShort,
		// which ended at 70.25, passes at 100.25, with TestParallelLong's
		// line.
		output(70.25, "TestParallelShort", "--- PASS: TestParallelShort (30.00s)") +
		output(100.25, "TestParallelLong", "--- FAIL: TestParallelLong (60.00s)") + event(100.25, "pass", "TestParallelShort") +
		event(100.25, "fail", "TestParallelLong") +
		// TestUnfinished was still running when its package timed out.
		event(100.25, "run", "TestUnfinished") + output(101, "TestUnfinished", "panic: test timed out after 1m41s") +
		output(101.25, "", "FAIL\texample.invalid/x\t101.250s") + fmt.Sprintf(`{"Time":%q,"Action":"fail","Package":"example.invalid/x","Elapsed":101.25}`+"\n", stamp(101.25))
	var two strings.Builder
	var twoTests []string
	for i := range 25 {
		test := fmt.Sprintf("TestTwo%02d", i)
		seconds := 12.0
		if i >= 22 {
			seconds = 1
		}
		two.WriteString(event(float64(i*20), "run", test) + event(float64(i*20)+seconds, "pass", test))
		twoTests = append(twoTests, test)
	}
	r := newShardRig(t, map[string][]string{
		"one": {"TestParallelLong", "TestParallelShort", "TestParent", "TestSerial", "TestUnfinished", "TestWaiting"},
		"two": twoTests,
	})
	r.write(filepath.Join(r.fake, "one", "events"), one)
	r.write(filepath.Join(r.fake, "two", "events"), two.String())
	out := r.run("1/1", "--", "./one/", "./two/")
	_, report, found := strings.Cut(out, "The shard's slowest tests, in seconds:\n")
	if !found {
		t.Fatalf("the shard's log doesn't end with its slowest tests:\n%s", out)
	}
	want := "40\tfail\tone\tTestParallelLong\n30\tpass\tone\tTestParent\n20\tpass\tone\tTestParallelShort\n"
	for i := range 22 {
		want += fmt.Sprintf("12\tpass\ttwo\tTestTwo%02d\n", i)
	}
	want += "10.25\tpass\tone\tTestSerial\n1\tunfinished\tone\tTestUnfinished\n"
	if report != want {
		t.Errorf("the slowest tests are\n%s\nwant\n%s", report, want)
	}

	// Of 22 tests of 10 seconds or more, all 22, and of quick tests, the 20
	// slowest.
	slowest := func(pkg string) string {
		t.Helper()
		_, report, _ := strings.Cut(r.run("1/1", "--", "./"+pkg+"/"), "The shard's slowest tests, in seconds:\n")
		return report
	}
	if report := slowest("two"); strings.Count(report, "\n") != 22 || regexp.MustCompile("(?m)^1\t").MatchString(report) {
		t.Errorf("the slowest tests are\n%s\nwant the 22 of 10 seconds or more", report)
	}
	var quick strings.Builder
	for i := range 25 {
		quick.WriteString(event(float64(i), "run", twoTests[i]) + event(float64(i)+0.5, "pass", twoTests[i]))
	}
	r.write(filepath.Join(r.fake, "two", "events"), quick.String())
	if report := slowest("two"); strings.Count(report, "\n") != 20 || !strings.HasPrefix(report, "0.5\tpass\ttwo\tTestTwo00\n") {
		t.Errorf("the slowest tests are\n%s\nwant the 20 slowest", report)
	}
}

// The report is only read, so one that can't be made, for any of the
// shard's packages, says so and doesn't fail a shard whose tests passed.
// Here TestBad's events were written without their times.
func TestAReportThatCantBeMadeDoesntFailTheShard(t *testing.T) {
	r := newShardRig(t, map[string][]string{"good": {"TestGood"}, "bad": {"TestBad"}})
	r.write(filepath.Join(r.fake, "bad", "events"), `{"Time":"2026-12-07T00:00:00Z","Action":"run","Test":"TestBad"}`+"\n"+
		`{"Action":"output","Test":"TestBad","Output":"ran bad TestBad\n"}`+"\n"+
		`{"Action":"pass","Test":"TestBad","Elapsed":3}`+"\n")
	for _, order := range [][]string{{"./good/", "./bad/"}, {"./bad/", "./good/"}} {
		out, status := r.shard("1/1", append([]string{"--"}, order...)...)
		if status != 0 {
			t.Errorf("with the packages named %q, the shard exited %d, though its tests passed:\n%s", order, status, out)
		}
		for _, want := range []string{"ran good TestGood\n", "ran bad TestBad\n", "1\tpass\tgood\tTestGood\n", "The shard's slowest tests couldn't all be read.\n"} {
			if !strings.Contains(out, want) {
				t.Errorf("with the packages named %q, the shard's log doesn't say %q:\n%s", order, want, out)
			}
		}
	}
}

// A shard fails when any of its packages' tests fail, and its log still
// ends with its slowest tests.
func TestAShardFailsWhenItsTestsFail(t *testing.T) {
	r := newShardRig(t, map[string][]string{"good": {"TestGood"}, "red": {"TestRed"}})
	r.write(filepath.Join(r.fake, "red", "events"), `{"Time":"2026-12-07T00:00:00Z","Action":"run","Test":"TestRed"}`+"\n"+
		`{"Time":"2026-12-07T00:00:00Z","Action":"output","Test":"TestRed","Output":"ran red TestRed\n"}`+"\n"+
		`{"Time":"2026-12-07T00:00:02Z","Action":"output","Test":"TestRed","Output":"--- FAIL: TestRed (2.00s)\n"}`+"\n"+
		`{"Time":"2026-12-07T00:00:02Z","Action":"fail","Test":"TestRed","Elapsed":2}`+"\n")
	r.write(filepath.Join(r.fake, "red", "fails"), "")
	for _, order := range [][]string{{"./red/", "./good/"}, {"./good/", "./red/"}} {
		out, status := r.shard("1/1", append([]string{"--"}, order...)...)
		if status == 0 {
			t.Errorf("with the packages named %q, the shard passed, though TestRed failed:\n%s", order, out)
		}
		for _, want := range []string{"ran good TestGood\n", "ran red TestRed\n", "The shard's slowest tests, in seconds:\n2\tfail\tred\tTestRed\n1\tpass\tgood\tTestGood\n"} {
			if !strings.Contains(out, want) {
				t.Errorf("with the packages named %q, the shard's log doesn't say %q:\n%s", order, want, out)
			}
		}
	}
}

// .github/test-costs.txt names only jobs that deal their tests with the
// shard script, and packages they pass it, with a test's seconds once.
func TestTheCostTableNamesTheShardedJobsTests(t *testing.T) {
	text, err := os.ReadFile(filepath.Join("..", "..", ".github", "test-costs.txt"))
	if err != nil {
		t.Fatal(err)
	}
	_, body, found := strings.Cut(workflow(t), "\njobs:\n")
	if !found {
		t.Fatal("gate.yml has no jobs")
	}
	sharded := map[string][]string{}
	starts := regexp.MustCompile(`(?m)^  ([a-z-]+):\n`).FindAllStringSubmatchIndex(body, -1)
	for i, m := range starts {
		end := len(body)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		if call := regexp.MustCompile(`\.github/shard-tests\.sh .* -- (.*)`).FindStringSubmatch(body[m[0]:end]); call != nil {
			for _, pkg := range strings.Fields(call[1]) {
				sharded[body[m[2]:m[3]]] = append(sharded[body[m[2]:m[3]]], strings.TrimSuffix(strings.TrimPrefix(pkg, "./"), "/"))
			}
		}
	}
	if len(sharded) < 5 {
		t.Fatalf("gate.yml's jobs that deal their tests with the shard script are %v", sharded)
	}
	seen, lines := map[string]bool{}, 0
	for i, line := range strings.Split(string(text), "\n") {
		line, _, _ = strings.Cut(line, "#")
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		lines++
		seconds, err := strconv.ParseFloat(f[len(f)-1], 64)
		switch {
		case len(f) != 4:
			t.Errorf("line %d, %q, isn't JOB PACKAGE TEST SECONDS", i+1, line)
		case sharded[f[0]] == nil:
			t.Errorf("line %d names %s, which isn't a job of gate.yml that deals its tests with the shard script", i+1, f[0])
		case !slices.Contains(sharded[f[0]], f[1]):
			t.Errorf("line %d names %s, which %s doesn't pass the shard script, as one of %q", i+1, f[1], f[0], sharded[f[0]])
		case !regexp.MustCompile(`^(Test|Fuzz|Example)\w*$`).MatchString(f[2]):
			t.Errorf("line %d names %q, which isn't a top-level test", i+1, f[2])
		// awk would read nan and inf as numbers, so seconds are written
		// as plain decimals.
		case !regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`).MatchString(f[3]) || err != nil || seconds <= 0:
			t.Errorf("line %d gives %q seconds", i+1, f[3])
		case seen[f[0]+" "+f[1]+" "+f[2]]:
			t.Errorf("line %d gives %s %s %s's seconds again", i+1, f[0], f[1], f[2])
		}
		seen[f[0]+" "+f[1]+" "+f[2]] = true
	}
	if lines == 0 {
		t.Error("the cost table is empty")
	}
}
