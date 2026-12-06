package factory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/synth"
	"github.com/gitdek/invariant/internal/verify"
)

func TestGobra946FactoryPostNamesUnfinishedProof(t *testing.T) {
	dir := t.TempDir()
	bin := t.TempDir()
	write := func(path, body string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "tiny.go"), factory946TimeoutSource, 0644)
	write(filepath.Join(dir, "explore.go"), "package tiny\nfunc Successors() {}\n", 0644)
	statsPath, outputPath := filepath.Join(bin, "stats.json"), filepath.Join(bin, "output.txt")
	write(statsPath, factory946TimeoutStats, 0644)
	write(outputPath, factory946TimeoutOutput, 0644)
	t.Setenv("FACTORY946_STATS", statsPath)
	t.Setenv("FACTORY946_OUTPUT", outputPath)
	write(filepath.Join(bin, "docker"), `#!/bin/sh
[ "$1" = run ] || exit 0
report=''; host=''; output_guest=''
while [ "$#" -gt 0 ]; do
 case "$1" in
 -v|--volume) shift; mount="$1"; guest="${mount#*:}"; guest="${guest%%:*}"; case "$guest" in /work) ;; *) host="${mount%%:*}"; output_guest="$guest";; esac ;;
 -g) shift; report="$1" ;;
 esac
 shift
done
if [ -n "$report" ] && [ "$report" = "$output_guest" ]; then
 cp "$FACTORY946_STATS" "$host/stats.json" || exit 91
fi
cat "$FACTORY946_OUTPUT"
exit 1
`, 0755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	// Produce the error through the real language adapter and Gobra parser.
	// The existing synthesis path wraps exactly this public error when its
	// final gate cannot run, and leaves Final nil rather than writing a receipt.
	code, err := (verify.Go{GobraImage: "gobra946"}).Verify(t.Context(), dir)
	if err == nil {
		t.Fatalf("Gobra timeout became a failed Code check: %+v", code)
	}
	runErr := fmt.Errorf("the final gate couldn't run: %w", verify.Public(err))
	text := buildFailedComment(nil, &synth.Result{}, runErr, Marker{Kind: KindFailed})
	for _, want := range []string{"I couldn't build the code", "final gate couldn't run", "tiny.go", "Branches", "(*Alpha).Start", "252ms", "(Beta).Start", "355ms", "Inc", "197ms", "package initialization", "6ms", "A person needs to look at this."} {
		if !strings.Contains(text, want) {
			t.Errorf("factory post lost %q:\n%s", want, text)
		}
	}
	if !strings.Contains(strings.ToLower(text), "unfinished") && !strings.Contains(text, "did not terminate") {
		t.Errorf("post lost unfinished status:\n%s", text)
	}
	for _, bad := range []string{dir, "Successors", "active proof", "in progress", "draft pull request"} {
		if strings.Contains(text, bad) {
			t.Errorf("post invented or exposed %q:\n%s", bad, text)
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

const factory946TimeoutSource = `// +gobra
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

const factory946TimeoutOutput = "Gobra 0.1.0-SNAPSHOT (<revision>@<branch>)\n(c) Copyright ETH Zurich 2012 - 2026\n18:30:03.557 [main] INFO viper.gobra.Gobra - Verifying package .. - tiny [18:30:03]\n18:30:43.812 [main] ERROR viper.gobra.Gobra - The verification of package .. - tiny timed out after 40 seconds.\n18:30:43.837 [main] ERROR viper.gobra.Gobra - The verification of member .. - tiny.Branches(bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool) did not terminate\n18:30:43.839 [main] INFO viper.gobra.Gobra - Writing report to /report/stats.json\n18:30:43.873 [main] INFO viper.gobra.Gobra - The verification of 1 member timed out.\n18:30:45.003 [Thread-0] INFO viper.gobra.Gobra - Writing report to /report/stats.json\n18:30:45.008 [ForkJoinPool-3-worker-2] ERROR viper.silicon.verifier.DefaultMainVerifier-00 - An exception was thrown while verifying method `Branches_6d28568e_F`.\n"

const factory946TimeoutStats = `[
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
