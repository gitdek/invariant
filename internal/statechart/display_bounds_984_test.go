package statechart_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/tlc"
)

type display984ConfigRecorder struct {
	configs []tlc.Config
}

func (r *display984ConfigRecorder) DumpGraph(_ context.Context, _, _ string, cfg tlc.Config) (*tlc.GraphResult, error) {
	r.configs = append(r.configs, cfg)
	return nil, fmt.Errorf("display test stopped before exploration")
}

func TestDisplay984BoundsCannotAddConfigDirectives(t *testing.T) {
	for _, tc := range []struct {
		value string
		valid bool
	}{
		{"2\nCHECK_DEADLOCK FALSE", false},
		{"2 CHECK_DEADLOCK FALSE", false},
		{"2\nCONSTRAINT Calm", false},
		{"2 CONSTRAINT Calm", false},
		{"2\rCHECK_DEADLOCK FALSE", false},
		{"2\tACTION_CONSTRAINT Calm", false},
		{"{a, b}\nINVARIANT Safe", false},
		{"{INVARIANT}", false},
		{"CONSTRAINT", false},
		{"2 \\* comment", false},
		{"2", true},
		{"-1", true},
		{"NoOne", true},
		{`"CHECK_DEADLOCK FALSE"`, true},
		{`"a \"quoted\" value"`, true},
		{" { a , b } ", true},
		{`<<1, {"CONSTRAINT", b}>>`, true},
	} {
		t.Run(tc.value, func(t *testing.T) {
			lock := project.Lock{Bounds: map[string]string{"Limit": "501"}, Statements: []project.Statement{
				{Name: "Spec", Kind: project.Spec}, {Name: "Safe", Kind: project.Invariant},
			}}
			requested, err := json.Marshal(map[string]string{"Limit": tc.value})
			if err != nil {
				t.Fatal(err)
			}
			view := []byte(`{"version":1,"state":[{"id":"state","when":true,"label":"State"}],"step":[{"id":"step","when":true,"label":"Step"}],"display_bounds":` + string(requested) + `}`)
			runner := &display984ConfigRecorder{}
			d, err := statechart.ReadDisplay(t.Context(), runner, t.TempDir(), "Display984", lock, view, &statechart.Display{
				Original: statechart.DisplayScope{Bounds: maps.Clone(lock.Bounds), Counts: map[string]int64{"tlc_states": 502}, Coverage: "complete"},
				Reason:   "The full chart is too large.",
			}, true)
			if err != nil {
				t.Fatal(err)
			}
			if d == nil || d.Mode != "paths_only" || d.Chart != nil || d.Shown.Coverage != "none" || len(d.Shown.Counts) != 0 {
				t.Fatalf("unavailable display claimed a chart or coverage: %+v", d)
			}
			if string(d.Requested) != string(requested) || !maps.Equal(d.Original.Bounds, lock.Bounds) || !maps.Equal(d.Shown.Bounds, lock.Bounds) ||
				d.Original.Counts["tlc_states"] != 502 || d.Original.Coverage != "complete" || lock.Bounds["Limit"] != "501" {
				t.Fatalf("fallback changed requested bounds or original evidence: %+v", d)
			}
			if tc.valid {
				if len(runner.configs) != 1 || runner.configs[0].Constants["Limit"] != tc.value {
					t.Fatalf("valid constant did not reach the independent exploration unchanged: %+v", runner.configs)
				}
			} else {
				if len(runner.configs) != 0 {
					t.Fatalf("invalid display bound reached TLC: %+v", runner.configs)
				}
				if !strings.Contains(d.Reason, "Invalid display bounds:") || !strings.Contains(d.Reason, "Limit") {
					t.Fatalf("fallback did not explain invalid display bounds: %s", d.Reason)
				}
			}
		})
	}
}
