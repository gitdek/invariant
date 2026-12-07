package gobra

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A report is container output: links may not reach host files, and a pipe
// may not hold up a completed, timed-out or cancelled run's return and cleanup.
func TestGobraReportFilesAreConfined(t *testing.T) {
	for _, kind := range []string{"regular", "inside link", "absolute link", "relative link", "pipe", "directory"} {
		for _, outcome := range []string{"success", "failure", "package timeout", "backstop", "cancellation"} {
			t.Run(kind+"/"+outcome, func(t *testing.T) {
				dir, log, host := reportDocker(t, kind, outcome)
				if outcome == "backstop" {
					was := Timeout
					Timeout = time.Second
					t.Cleanup(func() { Timeout = was })
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				type result struct {
					r   Result
					err error
				}
				done := make(chan result, 1)
				go func() {
					r, err := Run(ctx, "gobra", dir, false)
					done <- result{r, err}
				}()
				if outcome == "cancellation" {
					// The stand-in publishes this path only after creating stats.json.
					tick := time.NewTicker(10 * time.Millisecond)
					defer tick.Stop()
					deadline := time.NewTimer(10 * time.Second)
					defer deadline.Stop()
					for {
						if _, err := os.Stat(log); err == nil {
							break
						}
						select {
						case <-tick.C:
						case <-deadline.C:
							t.Fatal("Gobra stand-in did not create its report")
						}
					}
					cancel()
				}
				var got result
				select {
				case got = <-done:
				case <-time.After(10 * time.Second):
					t.Fatal("reading Gobra's report blocked return and cleanup")
				}
				if got.r.Passed != (outcome == "success") {
					t.Errorf("report changed the verification outcome: %+v, %v", got.r, got.err)
				}
				switch outcome {
				case "success", "failure":
					if got.err != nil {
						t.Errorf("diagnostics became a gate error: %v", got.err)
					}
				case "package timeout":
					if got.err == nil || !strings.Contains(got.err.Error(), "The verification of package .. - a timed out after 1 seconds.") {
						t.Errorf("lost Gobra's timeout: %v", got.err)
					}
				case "backstop":
					if !errors.Is(got.err, context.DeadlineExceeded) {
						t.Errorf("lost backstop: %v", got.err)
					}
				case "cancellation":
					if !errors.Is(got.err, context.Canceled) {
						t.Errorf("lost cancellation: %v", got.err)
					}
				}
				if len(got.r.Members) != 1 || got.r.Members[0].File != "a.go" || got.r.Members[0].Symbol != "Proof" {
					t.Fatalf("lost selected source member: %+v", got.r.Members)
				}
				m := got.r.Members[0]
				if kind == "regular" || kind == "inside link" {
					if !m.Reported || !m.Verified || m.Duration != 12*time.Millisecond {
						t.Errorf("lost local statistics: %+v", m)
					}
				} else {
					if m.Reported || m.Verified || m.Duration != 0 || !strings.Contains(Progress(got.r.Members), "a.go: Proof: not reported") {
						t.Errorf("rejected report supplied progress: %+v", m)
					}
					if got.err != nil && !strings.Contains(got.err.Error(), "a.go: Proof: not reported") {
						t.Errorf("error lost unavailable statistics: %v", got.err)
					}
				}
				path, err := os.ReadFile(log)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(string(path)); !os.IsNotExist(err) {
					t.Errorf("report directory remains: %v", err)
				}
				if b, err := os.ReadFile(host); err != nil || string(b) != reportStats {
					t.Errorf("host file changed: %q, %v", b, err)
				}
			})
		}
	}
}

// Synthetic statistics let the test detect a host file being read as progress.
const reportStats = `[{"id":".. - a.Proof()","viperMembers":[{"hasBody":true,"verified":true,"success":true,"time":12}]}]`

func reportDocker(t *testing.T, kind, outcome string) (dir, log, host string) {
	t.Helper()
	bin := t.TempDir()
	dir = t.TempDir()
	log = filepath.Join(t.TempDir(), "report")
	host = filepath.Join(t.TempDir(), "host.json")
	rel, err := filepath.Rel(os.TempDir(), host)
	if err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string]string{
		host:                       reportStats,
		filepath.Join(dir, "a.go"): Header + "\npackage a\nfunc Proof() {}\n",
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	stand := `#!/bin/sh
set -e
[ "$1" = run ] || exit 0
while [ "$#" -gt 0 ]; do
 if [ "$1" = -v ]; then
  shift
  case "$1" in *:/report) report="${1%:/report}" ;; esac
 fi
 shift
done
case "$GOBRA_REPORT_KIND" in
 regular) cp "$GOBRA_REPORT_HOST" "$report/stats.json" ;;
 'inside link') cp "$GOBRA_REPORT_HOST" "$report/local.json"; ln -s local.json "$report/stats.json" ;;
 'absolute link') ln -s "$GOBRA_REPORT_HOST" "$report/stats.json" ;;
 'relative link') ln -s "../$GOBRA_REPORT_RELATIVE" "$report/stats.json" ;;
 pipe) mkfifo "$report/stats.json" ;;
 directory) mkdir "$report/stats.json" ;;
esac
printf '%s' "$report" > "$GOBRA_REPORT_LOG"
case "$GOBRA_REPORT_OUTCOME" in
 success) printf 'Gobra found 0 errors.\n' ;;
 failure) printf 'Error at: </work/a.go:2:1> Postcondition might not hold.\nGobra found 1 errors.\n'; exit 1 ;;
 'package timeout') printf 'The verification of package .. - a timed out after 1 seconds.\n' ;;
 backstop|cancellation) exec sleep 60 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(stand), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GOBRA_REPORT_KIND", kind)
	t.Setenv("GOBRA_REPORT_OUTCOME", outcome)
	t.Setenv("GOBRA_REPORT_HOST", host)
	t.Setenv("GOBRA_REPORT_RELATIVE", rel)
	t.Setenv("GOBRA_REPORT_LOG", log)
	return dir, log, host
}
