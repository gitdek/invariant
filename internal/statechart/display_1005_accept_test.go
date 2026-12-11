package statechart_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/tlc"
	"github.com/gitdek/invariant/internal/verify"
)

type failure1005Dumper struct {
	err    error
	calls  int
	config tlc.Config
}

func (d *failure1005Dumper) DumpGraph(_ context.Context, _, _ string, cfg tlc.Config) (*tlc.GraphResult, error) {
	d.calls++
	d.config = cfg
	return nil, d.err
}

func TestDisplayFailure1005HasStableEvidence(t *testing.T) {
	lock := project.Lock{Bounds: map[string]string{"Limit": "501"}, Statements: []project.Statement{{Name: "Spec", Kind: project.Spec}, {Name: "Safe", Kind: project.Invariant}}}
	view := []byte(`{"version":1,"display_bounds":{"Limit":"2"},"state":[{"id":"state","when":true,"label":"State"}],"step":[{"id":"step","when":true,"label":"Step"}]}`)
	newDisplay := func() *statechart.Display {
		source := statechart.Source{Module: "Failure1005", Config: tlc.Config{Constants: map[string]string{"Limit": "501"}}}
		return &statechart.Display{Reason: "The original chart is too large.", Source: source,
			Original: statechart.DisplayScope{Bounds: map[string]string{"Limit": "501"}, Counts: map[string]int64{"tlc_states": 502}, Coverage: "complete"},
			Paths: []statechart.ReachabilityPath{{Name: "Reached", Says: "Reach the target.", Source: source,
				Trace:  &tlc.TraceFile{Module: "Failure1005", States: []tlc.TraceState{{Index: 1, Action: "Initial predicate", TLA: map[string]string{"n": "0"}}}},
				States: []statechart.BugState{{Index: 1, Label: "Target", Action: "Initial predicate"}}}}}
	}
	for _, failure := range []string{"process", "missing output"} {
		var firstJSON []byte
		var firstMD, firstSVG, firstDigest string
		for run := range 2 {
			path := fmt.Sprintf("/tmp/display-run-%d/.invariant-graph-%d/states.dot", run, run+1005)
			var problem error = fmt.Errorf("TLC couldn't dump the state graph: exit status 1\nRAW-TLC-OUTPUT run %d at %s", run, path)
			if failure == "missing output" {
				problem = &os.PathError{Op: "lstat", Path: path, Err: os.ErrNotExist}
			}
			dumper := &failure1005Dumper{err: problem}
			seed := newDisplay()
			beforePaths, _ := json.Marshal(seed.Paths)
			d, err := statechart.ReadDisplay(t.Context(), dumper, t.TempDir(), "Failure1005", lock, view, seed, true)
			if err != nil || d == nil {
				t.Fatal("optional exploration should retain original-bound paths", err)
			}
			if dumper.calls != 1 || dumper.config.Constants["Limit"] != "2" || dumper.config.Specification != "Spec" || !reflect.DeepEqual(dumper.config.Invariants, []string{"Safe"}) {
				t.Fatalf("changed display exploration configuration: %+v", dumper)
			}
			if d.Mode != "paths_only" || d.Chart != nil || d.Original.Bounds["Limit"] != "501" || d.Shown.Bounds["Limit"] != "501" || d.Shown.Coverage != "selected_paths" || len(d.Shown.Counts) != 0 || d.Original.Counts["tlc_states"] != 502 {
				t.Fatalf("fallback changed original evidence or claimed complete display coverage: %+v", d)
			}
			afterPaths, _ := json.Marshal(d.Paths)
			if !bytes.Equal(beforePaths, afterPaths) {
				t.Fatal("failed exploration changed the original witness")
			}
			data, err := json.Marshal(d)
			if err != nil {
				t.Fatal(err)
			}
			md := d.Markdown()
			svg, err := d.SVG()
			if err != nil || !strings.Contains(svg, `data-witness-path="Reached"`) {
				t.Fatal("fallback lost its path image", err)
			}
			digest := (&verify.Reader{Version: 1, Display: d}).FinalDigest()
			if d.Reason != "The original chart is too large. Display exploration unavailable." {
				t.Errorf("failure reason is not the stable display diagnostic: %q", d.Reason)
			}
			for _, output := range []string{string(data), md, svg} {
				for _, unstable := range []string{"/tmp/", ".invariant-graph-", "RAW-TLC-OUTPUT", "exit status", "lstat"} {
					if strings.Contains(output, unstable) {
						t.Errorf("display evidence retained %q", unstable)
					}
				}
			}
			if run == 0 {
				firstJSON, firstMD, firstSVG, firstDigest = data, md, svg, digest
			} else if !bytes.Equal(firstJSON, data) || firstMD != md || firstSVG != svg || firstDigest != digest {
				t.Errorf("%s: repeated failed exploration changed display bytes or reader identity", failure)
			}
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	d, err := statechart.ReadDisplay(ctx, &failure1005Dumper{err: context.Canceled}, t.TempDir(), "Failure1005", lock, view, newDisplay(), true)
	if d != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation became fallback success", err)
	}
	d, err = statechart.ReadDisplay(t.Context(), &failure1005Dumper{err: errors.New("must not explore")}, t.TempDir(), "Failure1005", lock, []byte(`{"version":999}`), newDisplay(), true)
	if d != nil || !statechart.ViewRefusal(err) {
		t.Fatal("invalid view became fallback success", err)
	}
}
