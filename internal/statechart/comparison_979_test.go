package statechart

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/tlc"
)

// decodeSnapshotWhole is how a snapshot was decoded before #979: the whole
// of it through the decoder that keeps numbers as written.
func decodeSnapshotWhole(data []byte) (ComparisonSnapshot, error) {
	type snapshot ComparisonSnapshot
	var out snapshot
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	err := d.Decode(&out)
	return ComparisonSnapshot(out), err
}

func TestComparisonSnapshotDecodesAsWhole979(t *testing.T) {
	full := `{"kind":"model","name":"Lifecycle","module":"Lifecycle","model":"---- MODULE Lifecycle ----\n====",
		"includes":{"Helper.tla":"---- MODULE Helper ----\n====","Other.tla":"x"},"view":"{\"states\":[]}",
		"lock":{"bounds":{"N":"3"},"statements":[{"id":"S1","text":"safe"}]},
		"chart":{"version":1,"states":[{"id":"a","label":"A"}],"initial":["a"],"arrows":[],
			"report":{"temporal":[{"module":"Lifecycle","check":"Live","tlc":"2.19","states":[
				{"index":1,"action":"Init","changed":[],"vars":{"n":9007199254740993,"xs":[1.50,{"deep":12345678901234567890}],"s":"q"},"tla":{"n":"9007199254740993"}}]}],
			"counts":{"tlc_states":2},"arrow_target":40,"over_arrow_target":false,"source":{"module":"Lifecycle"}}},
		"limitation":{"code":"volume","actual":7,"limit":5,"source":{"module":"Lifecycle"},
			"bug_paths":[{"label":"bad","checks":[{"vars":{"k":18446744073709551615}}]}]}}`
	for _, tc := range []struct{ name, json string }{
		{"complete", full},
		{"no chart, limitation or lock", `{"kind":"model","model":"M","includes":{"A.tla":"a"},"view":"v"}`},
		{"null parts", `{"model":"M","includes":null,"lock":null,"chart":null,"limitation":null}`},
		{"empty includes", `{"model":"M","includes":{}}`},
		{"keys in another case", `{"Model":"M","INCLUDES":{"A.tla":"a"},"Chart":{"version":2},"LOCK":{"bounds":{"N":"1"}}}`},
		{"unknown keys", `{"model":"M","extra":{"n":1},"chart":{"version":3,"extra":[1]}}`},
		{"invalid UTF-8 in a source", "{\"model\":\"\xff\xfe\",\"includes\":{\"\xffA\":\"\xc3\"}}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want, wantErr := decodeSnapshotWhole([]byte(tc.json))
			var got ComparisonSnapshot
			err := json.Unmarshal([]byte(tc.json), &got)
			if err != nil || wantErr != nil {
				t.Fatalf("decoding: %v, whole: %v", err, wantErr)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("decoded snapshot differs from the whole decode:\n got %#v\nwant %#v", got, want)
			}
		})
	}
	var got ComparisonSnapshot
	if err := json.Unmarshal([]byte(full), &got); err != nil {
		t.Fatal(err)
	}
	vars := got.Chart.Report.Temporal[0].States[0].Vars
	if n, ok := vars["n"].(json.Number); !ok || n != "9007199254740993" {
		t.Fatalf("trace number was not kept as written: %#v", vars["n"])
	}
	if deep := vars["xs"].([]any)[1].(map[string]any)["deep"]; deep != json.Number("12345678901234567890") {
		t.Fatalf("nested trace number was not kept as written: %#v", deep)
	}
	if got.Limitation == nil || len(got.Limitation.BugPaths) != 1 || got.Lock.Bounds["N"] != "3" || len(got.Lock.Statements) != 1 {
		t.Fatalf("parts that can hold numbers were lost: %+v", got)
	}
	// Ill-typed values anywhere are refused, as they were.
	for _, bad := range []string{
		`{"model":7}`,
		`{"includes":{"A.tla":1}}`,
		`{"lock":{"bounds":[1]}}`,
		`{"chart":{"states":"none"}}`,
		`{"limitation":{"limit":"five"}}`,
		`{"model":"M"`,
	} {
		_, wantErr := decodeSnapshotWhole([]byte(bad))
		var got ComparisonSnapshot
		if err := json.Unmarshal([]byte(bad), &got); err == nil || wantErr == nil {
			t.Fatalf("%s: decoding gave %v, the whole decode %v", bad, err, wantErr)
		}
	}
}

func TestSameComparisonJSONAgreesWithJSON979(t *testing.T) {
	big := strings.Repeat("x", 1<<20)
	base := func() *Comparison {
		return &Comparison{
			Version: 1, Fingerprint: "sha256:f",
			Baseline:  ComparisonSnapshot{Kind: "model", Model: "M1 <&>", View: "v1", Includes: map[string]string{"A.tla": big, "B.tla": "b"}, Lock: project.Lock{Bounds: map[string]string{"N": "1"}}},
			Candidate: ComparisonSnapshot{Kind: "model", Model: "M2", View: "v2", Includes: map[string]string{"A.tla": big}},
			Visible:   Delta{AddedStates: []State{{ID: "a"}}},
		}
	}
	for _, tc := range []struct {
		name   string
		change func(*Comparison)
	}{
		{"same", func(*Comparison) {}},
		{"model text", func(c *Comparison) { c.Baseline.Model += " " }},
		{"view text", func(c *Comparison) { c.Candidate.View = "v3" }},
		{"include text", func(c *Comparison) { c.Baseline.Includes["A.tla"] = big + "y" }},
		{"include name", func(c *Comparison) { c.Baseline.Includes = map[string]string{"C.tla": big, "B.tla": "b"} }},
		{"an include more", func(c *Comparison) { c.Candidate.Includes["Z.tla"] = "" }},
		{"no includes against none", func(c *Comparison) { c.Candidate.Includes = map[string]string{} }},
		{"nil includes against an empty set", func(c *Comparison) { c.Candidate.Includes = nil }},
		{"module", func(c *Comparison) { c.Candidate.Module = "Other" }},
		{"lock", func(c *Comparison) { c.Baseline.Lock.Bounds["N"] = "2" }},
		{"chart", func(c *Comparison) {
			c.Candidate.Chart = &Result{Version: 1, Report: Report{Temporal: []tlc.TraceFile{{Module: "M"}}}}
		}},
		{"delta", func(c *Comparison) { c.Visible.AddedStates[0].ID = "b" }},
		{"model and view swapped", func(c *Comparison) { c.Baseline.Model, c.Baseline.View = c.Baseline.View, c.Baseline.Model }},
		// Text that isn't UTF-8 is compared as its JSON, which replaces it.
		{"different text that isn't UTF-8", func(c *Comparison) { c.Baseline.Model = "\xfe" }},
		{"replacement character against text that isn't UTF-8", func(c *Comparison) { c.Baseline.Model = "�" }},
		{"include name that isn't UTF-8", func(c *Comparison) { c.Baseline.Includes["\xfeB.tla"] = "b" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, invalid := range []bool{false, true} {
				a, b := base(), base()
				if invalid {
					a.Baseline.Model, b.Baseline.Model = "\xff", "\xff"
				}
				tc.change(b)
				x, _ := json.Marshal(a)
				y, _ := json.Marshal(b)
				same, err := SameComparisonJSON(a, b)
				if err != nil || same != bytes.Equal(x, y) {
					t.Fatalf("invalid=%v: SameComparisonJSON = %v, %v; JSON equal = %v", invalid, same, err, bytes.Equal(x, y))
				}
				if again, _ := SameComparisonJSON(b, a); again != same {
					t.Fatalf("invalid=%v: SameComparisonJSON isn't symmetric", invalid)
				}
				if c, _ := json.Marshal(a); !bytes.Equal(c, x) {
					t.Fatalf("invalid=%v: SameComparisonJSON changed its argument", invalid)
				}
			}
		})
	}
	if same, err := SameComparisonJSON(nil, nil); err != nil || !same {
		t.Fatalf("two missing comparisons: %v, %v", same, err)
	}
	if same, err := SameComparisonJSON(base(), nil); err != nil || same {
		t.Fatalf("a comparison against none: %v, %v", same, err)
	}
	if got := base().Baseline.WithoutSources(); got.Model != "" || got.View != "" || len(got.Includes) != 2 || got.Includes["A.tla"] != "" {
		t.Fatalf("WithoutSources: %+v", got)
	}
}
