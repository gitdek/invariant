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

// A Gobra run that doesn't finish within Timeout fails, saying so, instead
// of holding up the gate for good.
func TestAGobraRunThatDoesntFinishFails(t *testing.T) {
	dir, log := stalledDocker(t)
	was := Timeout
	Timeout = time.Second
	t.Cleanup(func() { Timeout = was })
	start := time.Now()
	r, err := Run(context.Background(), "gobra", dir, false)
	if err == nil || !strings.Contains(err.Error(), "didn't finish within 1s") {
		t.Fatalf("got %v; want the run stopped at its limit", err)
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("the run took %s after its limit", d)
	}
	checkStoppedReport(t, log, r, err)
}

func TestGobraCancellationCollectsAndCleansReport(t *testing.T) {
	dir, log := stalledDocker(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	type outcome struct {
		result Result
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		r, err := Run(ctx, "gobra", dir, false)
		done <- outcome{r, err}
	}()
	// Cancel only after the stand-in has written its partial statistics.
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
			t.Fatal("Gobra stand-in did not start")
		}
	}
	cancel()
	select {
	case got := <-done:
		if !errors.Is(got.err, context.Canceled) {
			t.Fatalf("cancellation lost: %v", got.err)
		}
		checkStoppedReport(t, log, got.result, got.err)
	case <-time.After(20 * time.Second):
		t.Fatal("Gobra did not stop on cancellation")
	}
}

func stalledDocker(t *testing.T) (string, string) {
	t.Helper()
	bin, dir := t.TempDir(), t.TempDir()
	log := filepath.Join(t.TempDir(), "report")
	t.Setenv("GOBRA_REPORT_LOG", log)
	// Synthetic partial report, followed by a run that never finishes.
	stand := `#!/bin/sh
[ "$1" = rm ] && exit 0
while [ "$#" -gt 0 ]; do
 if [ "$1" = -v ]; then
  shift
  case "$1" in *:/report) report="${1%:/report}" ;; esac
 fi
 shift
done
printf '%s' '[{"id":".. - a.Finished()","viperMembers":[{"hasBody":true,"verified":true,"success":false,"time":12}]},{"id":".. - a.Pending()","viperMembers":[{"hasBody":true,"verified":false,"time":6}]}]' > "$report/stats.json"
printf '%s' "$report" > "$GOBRA_REPORT_LOG"
exec sleep 60
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(stand), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte(Header+"\npackage a\nfunc Finished() {}\nfunc Pending() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, log
}

func checkStoppedReport(t *testing.T, log string, r Result, err error) {
	t.Helper()
	if r.Passed || len(r.Members) != 2 || err == nil {
		t.Fatalf("lost partial report: %+v, %v", r, err)
	}
	for _, want := range []string{"a.go: Finished: completed (failed), 12ms", "a.go: Pending: unfinished"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("lost %q: %v", want, err)
		}
	}
	path, readErr := os.ReadFile(log)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if _, err := os.Stat(string(path)); !os.IsNotExist(err) {
		t.Fatalf("report directory remains: %v", err)
	}
}
