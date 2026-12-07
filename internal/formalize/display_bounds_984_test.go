package formalize_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestDisplay984InjectedBoundsKeepCheckedPathsOnly(t *testing.T) {
	tc, log := reader603Tools(t)
	fullView := proposal944View(502)
	base, baseline := display984Checked(t, display984Workspace(t, 501, fullView), tc)
	for _, value := range []string{"2\nCHECK_DEADLOCK FALSE", "2 CHECK_DEADLOCK FALSE", "2\nCONSTRAINT Calm", "2 CONSTRAINT Calm"} {
		t.Run(value, func(t *testing.T) {
			bounds := map[string]string{"Limit": value}
			p, r := display984Checked(t, display984Workspace(t, 501, display984View(t, fullView, bounds)), tc)
			d := display984Assert(t, p, r, "paths_only", 502, 0)
			if !strings.Contains(d.Reason, "Invalid display bounds:") || !strings.Contains(d.Reason, "Limit") {
				t.Fatalf("injected directive was not rejected before exploration: %s", d.Reason)
			}
			if p.Hash != base.Hash || r.Fingerprint != baseline.Fingerprint || !reflect.DeepEqual(r.Design, baseline.Design) {
				t.Fatal("invalid display bounds changed verification identity or the design check")
			}
			var requested map[string]string
			if err := json.Unmarshal(p.Reader.Display.Requested, &requested); err != nil || !reflect.DeepEqual(requested, bounds) {
				t.Fatal("paths-only evidence lost the invalid requested bounds", err)
			}
		})
	}
	for _, call := range reader603Calls(t, log) {
		if !strings.Contains(call["config"], "CONSTANT Limit = 501\n") || strings.Contains(call["config"], "CHECK_DEADLOCK") || strings.Contains(call["config"], "CONSTRAINT") {
			t.Fatalf("display directive reached a TLC check: %s", call["config"])
		}
	}
}
