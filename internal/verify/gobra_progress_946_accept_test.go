package verify_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gitdek/invariant/internal/gobra"
	"github.com/gitdek/invariant/internal/receipt"
	"github.com/gitdek/invariant/internal/verify"
)

func gate946Write(t *testing.T, path string, b []byte) {
	t.Helper()
	if e := os.WriteFile(path, b, 0644); e != nil {
		t.Fatal(e)
	}
}
func gate946Quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }

func TestGobra946FinishedGateShowsMeasuredTimes(t *testing.T) {
	dir := t.TempDir()
	gate946Write(t, filepath.Join(dir, "tiny.go"), []byte(gate946FinishedSource))
	output := []byte(gate946FinishedOutput)
	stats := []byte(gate946FinishedStats)
	expected, e := gobra.ParseRun(dir, string(output), stats, 0)
	if e != nil {
		t.Fatal(e)
	}
	bin := t.TempDir()
	statsPath := filepath.Join(bin, "statistics.json")
	outputPath := filepath.Join(bin, "output.txt")
	gate946Write(t, statsPath, stats)
	gate946Write(t, outputPath, output)
	// Docker's only substituted behavior is producing Gobra's captured bytes.
	script := `#!/bin/sh
[ "$1" = run ] || exit 0
report=''; host=''
args="$*"
while [ "$#" -gt 0 ]; do
 case "$1" in
 -v|--volume) shift; mount="$1"; guest="${mount#*:}"; guest="${guest%%:*}"; case "$guest" in /work) ;; *) host="${mount%%:*}"; output_guest="$guest";; esac ;;
 -g) shift; report="$1" ;;
 esac
 shift
done
if [ -n "$report" ] && [ "$report" = "$output_guest" ]; then
 cp ` + gate946Quote(statsPath) + ` "$host/stats.json" || exit 91
fi
cat ` + gate946Quote(outputPath) + `
exit 0
`
	docker := filepath.Join(bin, "docker")
	gate946Write(t, docker, []byte(script))
	if e := os.Chmod(docker, 0755); e != nil {
		t.Fatal(e)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	language := verify.Go{GobraImage: "gobra946"}
	got, err := language.Verify(t.Context(), dir)
	if err != nil || got == nil {
		t.Fatalf("Verify: %+v %v", got, err)
	}
	if !reflect.DeepEqual(got.Members, expected.Members) {
		t.Fatalf("Go.Verify discarded diagnostics: %+v", got)
	}
	r := verify.Report{Project: "measured", Code: got, Build: verify.Build{Passed: true}}
	members := append([]gobra.Member(nil), expected.Members...)
	sort.SliceStable(members, func(i, j int) bool { return members[i].Duration > members[j].Duration })
	complete := 0
	for label, text := range map[string]string{"agent feedback": verify.Feedback(&r), "CI receipt": receipt.Markdown(&r)} {
		last := -1
		for _, member := range members {
			if !member.Verified {
				continue
			}
			complete++
			pos := -1
			offset := 0
			for _, line := range strings.Split(text, "\n") {
				if strings.Contains(line, member.Symbol) && strings.Contains(line, member.File) && strings.Contains(line, member.Duration.String()) {
					pos = offset
					break
				}
				offset += len(line) + 1
			}
			if pos < 0 {
				t.Fatalf("%s lost measured member %+v:\n%s", label, member, text)
			}
			if pos < last {
				t.Fatalf("%s is not ordered slowest first:\n%s", label, text)
			}
			last = pos
		}
	}
	if complete != 8 {
		t.Fatal("need all three Go members and package initialization in both outputs")
	}
	before, _ := json.Marshal(r)
	fingerprint := verify.Fingerprint(r)
	after, _ := json.Marshal(r)
	if string(before) != string(after) {
		t.Fatal("fingerprinting mutated diagnostics")
	}
	// Timings are observable through the verifier, but are not proof evidence.
	var data any
	if err := json.Unmarshal(stats, &data); err != nil {
		t.Fatal(err)
	}
	var change func(any)
	change = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				change(e)
			}
		case map[string]any:
			if x["verified"] == true {
				if n, ok := x["time"].(float64); ok {
					x["time"] = n + 1234
				}
			}
			for _, e := range x {
				change(e)
			}
		}
	}
	change(data)
	updated, _ := json.Marshal(data)
	gate946Write(t, statsPath, updated)
	again, err := language.Verify(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(again.Members, got.Members) {
		t.Fatal("changed raw millisecond values did not reach diagnostics")
	}
	r2 := r
	r2.Code = again
	if verify.Fingerprint(r2) != fingerprint {
		t.Fatal("timings changed the portable proof fingerprint")
	}
	// No synthetic zero timing may replace a missing or malformed report, and
	// diagnostics cannot turn an otherwise completed verifier run into an error.
	for _, bad := range []string{"", "{truncated"} {
		gate946Write(t, statsPath, []byte(bad))
		c, err := language.Verify(t.Context(), dir)
		if err != nil || c.Passed != got.Passed {
			t.Fatalf("missing statistics changed proof outcome: %+v %v", c, err)
		}
		for _, m := range c.Members {
			if m.Reported || m.Verified || m.Duration != 0*time.Second {
				t.Fatalf("invented completion without a report: %+v", m)
			}
		}
		text := verify.Feedback(&verify.Report{Code: c})
		if !strings.Contains(strings.ToLower(text), "not reported") {
			t.Fatalf("missing-report limitation is hidden: %s", text)
		}
	}
}

// Unedited captures supplied in issue #946, from Gobra image
// ghcr.io/viperproject/gobra@sha256:775879e8483561186291653d4c8a818c222eafd38f4b50a42d4b8873eebc9481.
// docker run --rm --cpus 2 --network none --platform linux/amd64
//   -v SRC:/work:ro -v REPORT:/report IMAGE --overflow
//   --packageTimeout T -g /report -i /work/tiny.go
// Finished: T=1170s, exit 0, 12 seconds wall time.
// Timeout: T=40s, exit 1, 45 seconds wall time.

const gate946FinishedSource = `// +gobra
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
`

const gate946FinishedOutput = `Gobra 0.1.0-SNAPSHOT (<revision>@<branch>)
(c) Copyright ETH Zurich 2012 - 2026
18:25:05.773 [main] INFO viper.gobra.Gobra - Verifying package .. - tiny [18:25:05]
18:25:15.502 [thread-1] INFO viper.gobra.Gobra - Gobra found 0 errors.
18:25:15.504 [main] INFO viper.gobra.Gobra - Writing report to /report/stats.json
18:25:15.594 [Thread-0] INFO viper.gobra.Gobra - Writing report to /report/stats.json
`

const gate946FinishedStats = `[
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
        "time": 228,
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
        "time": 223,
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
        "time": 265,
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
        "time": 2,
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
