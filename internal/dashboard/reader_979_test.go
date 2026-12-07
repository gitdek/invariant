package dashboard

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/formalize"
)

// values979 cover what the encoder writes differently: markup, separators
// and text that isn't UTF-8, empty and missing containers, numbers, raw JSON
// with its own spacing, and a field that's left out when empty.
func values979() map[string]any {
	type inner struct {
		Kept    string `json:"kept"`
		Omitted string `json:"omitted,omitempty"`
	}
	return map[string]any{
		"markup and text": map[string]any{
			"html": "<script>window.x=1</script> & λ", "separators": "a b c", "invalid": "\xff\xfe", "quote": `"\` + "\n\t",
			"empty": []any{}, "object": map[string]any{}, "nil slice": []string(nil), "nil map": map[string]int(nil),
		},
		"numbers": []any{json.Number("1.50"), 1e21, 0.000001, -0.0, math.MaxInt64, uint64(math.MaxUint64), 3.0},
		"raw":     map[string]json.RawMessage{"r": json.RawMessage(`{"a" : [1, 2 ,{}] , "b":"A<", "c" : [ ] }`)},
		"nested":  [][]map[string][]int{{}, {{}}, {{"k": {}}}, {{"k": {1, 2}}}},
		"struct":  []inner{{Kept: "k"}, {Kept: "", Omitted: "o"}},
		"scalars": []any{nil, true, "", "x"},
	}
}

// readerRecordByIndent is how a record was laid out before #979.
func readerRecordByIndent(v any) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	_ = e.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}

func TestReaderRecordMatchesIndent979(t *testing.T) {
	values := values979()
	values["all"] = values979()
	for name, v := range values {
		if got, want := readerRecord(v), readerRecordByIndent(v); got != want {
			t.Fatalf("%s: record differs from json.Indent's layout:\n got %q\nwant %q", name, got, want)
		}
	}
	if got := readerRecord(map[string]any{"f": func() {}}); got != "" {
		t.Fatalf("a record that can't be encoded was laid out: %q", got)
	}

	// The record of a real comparison proposal, with its sources.
	tc, _ := reader603Tools(t)
	ws := t.TempDir()
	reader603Workspace(t, ws)
	reader603Write(t, filepath.Join(ws, "Helper603.tla"), strings.Replace(reader603Include, "====", "\\* <&> \"quoted\" λ\n====", 1))
	base, _, err := formalize.Check(t.Context(), ws, tc)
	if err != nil {
		t.Fatal(err)
	}
	authority := (formalize.Request{Previous: base}).CheckContext()
	reader603Write(t, filepath.Join(ws, "view.json"), strings.ReplaceAll(reader603View, "Working", "Revised"))
	p, _, err := formalize.CheckWithContext(t.Context(), ws, tc, authority)
	if err != nil {
		t.Fatal(err)
	}
	if p.Reader == nil || p.Reader.Comparison == nil {
		t.Fatal("the fixture drew no comparison")
	}
	if got, want := readerRecord(p), readerRecordByIndent(p); got != want {
		t.Fatal("a comparison proposal's record differs from json.Indent's layout")
	}
	if got, want := proposalDetails(comparisonEvidence{Proposal: p}).Record, readerRecordByIndent(p); got != want {
		t.Fatal("a comparison page's record differs from json.Indent's layout")
	}
}

func TestReaderJSONWithoutCopies979(t *testing.T) {
	values := values979()
	values["unencodable"] = map[string]any{"f": func() {}}
	values["NaN"] = math.NaN()
	for name, v := range values {
		if got, want := readerJSONHash(v), readerHash(readerJSON(v)); got != want {
			t.Fatalf("%s: readerJSONHash = %s, want %s", name, got, want)
		}
		if !sameReaderJSON(v, v) {
			t.Fatalf("%s: a value's JSON differs from itself", name)
		}
		want, err := json.Marshal(v)
		var got []byte
		werr := withRecord(v, func(b []byte) error { got = bytes.Clone(b); return nil })
		if (err == nil) != (werr == nil) || !bytes.Equal(got, want) {
			t.Fatalf("%s: withRecord gave %q, %v; json.Marshal %q, %v", name, got, werr, want, err)
		}
		var plain strings.Builder
		e := json.NewEncoder(&plain)
		e.SetEscapeHTML(false)
		err = e.Encode(v)
		got = nil
		werr = withJSON(v, false, func(b []byte) error { got = bytes.Clone(b); return nil })
		if (err == nil) != (werr == nil) || string(got) != strings.TrimSuffix(plain.String(), "\n") {
			t.Fatalf("%s: withJSON without escaping gave %q, %v; the encoder %q, %v", name, got, werr, plain.String(), err)
		}
	}
	if sameReaderJSON(map[string]string{"a": "<"}, map[string]string{"a": ">"}) || !sameReaderJSON(map[string]string{"a": "\xff"}, map[string]string{"a": "\xfe"}) {
		t.Fatal("sameReaderJSON doesn't compare JSON")
	}
	// use's error is withRecord's.
	if err := withRecord("x", func([]byte) error { return fmt.Errorf("refused") }); err == nil || err.Error() != "refused" {
		t.Fatalf("withRecord lost use's error: %v", err)
	}

	// A record written in pieces is gathered before use sees it.
	var seen []byte
	w := &recordWriter{use: func(b []byte) error { seen = bytes.Clone(b); return nil }}
	for _, piece := range []string{`{"a":`, `"b"}`, "\n"} {
		w.Write([]byte(piece))
	}
	if w.used || string(w.held) != "{\"a\":\"b\"}\n" || seen != nil {
		t.Fatalf("pieces were used before the record was whole: %q, %q", w.held, seen)
	}

	for _, n := range []int{0, 1, 64<<10 - 1, 64 << 10, 64<<10 + 1, 200 << 10} {
		s := strings.Repeat("ab", n/2+1)[:n]
		if readerTextHash(s) != readerHash([]byte(s)) {
			t.Fatalf("readerTextHash of %d bytes differs", n)
		}
		d := &digestWriter{h: sha256.New()}
		for rest := s; rest != ""; {
			k := min(len(rest), 1+len(rest)/3)
			d.Write([]byte(rest[:k]))
			rest = rest[k:]
		}
		if n > 0 && (fmt.Sprintf("sha256:%x", d.h.Sum(nil)) != readerHash([]byte(s[:n-1])) || string(d.last) != s[n-1:]) {
			t.Fatalf("digestWriter of %d bytes in pieces didn't hold back the last byte", n)
		}
	}
}

func TestGunzipSizesFromTrailer979(t *testing.T) {
	zip := func(parts ...[]byte) []byte {
		var out bytes.Buffer
		for _, p := range parts {
			w := gzip.NewWriter(&out)
			w.Write(p)
			w.Close()
		}
		return out.Bytes()
	}
	body := bytes.Repeat([]byte("state "), 1<<20)
	for name, tc := range map[string]struct {
		gz   []byte
		want []byte
	}{
		"empty":       {zip(nil), nil},
		"small":       {zip([]byte("{}")), []byte("{}")},
		"large":       {zip(body), body},
		"two members": {zip([]byte("first "), body), append([]byte("first "), body...)},
	} {
		got, err := gunzip(tc.gz)
		if err != nil || !bytes.Equal(got, tc.want) {
			t.Fatalf("%s: gunzip gave %d bytes, %v; want %d", name, len(got), err, len(tc.want))
		}
	}
	// A trailer that claims more than DEFLATE could give, or less than
	// there is, is only a wrong hint.
	for _, size := range []uint32{math.MaxUint32, 3} {
		gz := zip(body)
		binary.LittleEndian.PutUint32(gz[len(gz)-4:], size)
		got, err := gunzip(gz)
		if err == nil || !bytes.Equal(got, body) {
			t.Fatalf("trailer of %d: gunzip gave %d bytes, %v; want all %d and the size error", size, len(got), err, len(body))
		}
	}
	// The body is read into one buffer of its size, not one that doubled past it.
	if got, err := gunzip(zip(body)); err != nil || cap(got) > len(body)+64<<10 {
		t.Fatalf("gunzip read %d bytes into a buffer of %d: %v", len(got), cap(got), err)
	}
	if _, err := gunzip(zip(body)[:100]); err == nil {
		t.Fatal("a cut-off body was unzipped")
	}
}

// A damaged trailer on a gzip large enough that DEFLATE's bound lets a 4 GiB
// claim through reserves no more than gunzipHint, and the checksum still
// fails (#993's review).
func TestGunzipBelievesATrailerOnlyUpToItsHint979(t *testing.T) {
	random := make([]byte, 4300<<10)
	if _, err := rand.Read(random); err != nil {
		t.Fatal(err)
	}
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	if _, err := w.Write(random); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	damaged := gz.Bytes()
	if 1032*int64(len(damaged)) < math.MaxUint32 {
		t.Fatalf("a gzip of %d bytes doesn't let a 4 GiB claim past DEFLATE's bound", len(damaged))
	}
	binary.LittleEndian.PutUint32(damaged[len(damaged)-4:], math.MaxUint32)
	got, err := gunzip(damaged)
	if !errors.Is(err, gzip.ErrChecksum) || !bytes.Equal(got, random) {
		t.Fatalf("gunzip gave %d bytes and %v; want all %d and the checksum error", len(got), err, len(random))
	}
	if cap(got) > gunzipHint+1<<20 {
		t.Fatalf("a trailer that claims 4 GiB reserved %d MiB, past the %d MiB hint", cap(got)>>20, gunzipHint>>20)
	}
}

type guard979 struct{ Text string }

func TestKeptRecordIsWrittenOnceAndRetried979(t *testing.T) {
	var logged []string
	page := func(fingerprint string) readerPage {
		return readerPage{presentation: ReaderPresentation{Status: "chart", Fingerprint: "sha256:" + fingerprint, Format: "test-979"}}
	}
	kind := proposalKind[*guard979]{directory: "comparisons", format: "test-979", template: "t",
		render:      func(*guard979) readerPage { return page(strings.Repeat("a", 64)) },
		withProblem: func(e *guard979, _ string) *guard979 { return e }}
	cache := filepath.Join(t.TempDir(), "cache")
	if err := os.WriteFile(cache, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Server{Cache: cache, Log: func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) }}
	e := &guard979{Text: "evidence"}
	if kind.keep(s, e) == nil {
		t.Fatal("a failed write lost the page")
	}
	_, _, writes := s.proposalCacheWork()
	entry := s.proposals.entries[kind.inputKey(readerJSONHash(e))]
	if writes != 1 || entry == nil || entry.saved != "" || !bytes.Equal(entry.record, readerJSON(e)) || len(logged) != 1 {
		t.Fatalf("a failed write didn't keep the record for its retry: %d writes, %+v, %q", writes, entry, logged)
	}
	if err := os.Remove(cache); err != nil {
		t.Fatal(err)
	}
	if kind.keep(s, e) == nil {
		t.Fatal("the retry lost the page")
	}
	_, _, writes = s.proposalCacheWork()
	file := filepath.Join(cache, "comparisons", strings.Repeat("a", 64)+".json")
	saved, err := os.ReadFile(file)
	if writes != 2 || entry.saved != file || entry.record != nil || err != nil || !bytes.Equal(saved, readerJSON(e)) {
		t.Fatalf("the retry didn't write the record and let it go: %d writes, %+v, %v", writes, entry, err)
	}
	if kind.keep(s, e); func() uint64 { _, _, w := s.proposalCacheWork(); return w }() != 2 {
		t.Fatal("a written record was written again")
	}

	// Evidence that changes while its page is built isn't kept.
	s = &Server{Cache: filepath.Join(t.TempDir(), "cache"), Log: s.Log}
	e = &guard979{Text: "before"}
	kind.render = func(*guard979) readerPage { e.Text = "after"; return page(strings.Repeat("b", 64)) }
	if kind.keep(s, e) != nil || len(s.proposals.entries) != 0 || !strings.Contains(logged[len(logged)-1], "its evidence changed while its page was built") {
		t.Fatalf("changed evidence was kept: %+v, %q", s.proposals.entries, logged)
	}
	if _, err := os.Stat(filepath.Join(s.Cache, "comparisons")); !os.IsNotExist(err) {
		t.Fatal("changed evidence was written")
	}

	// With no cache nothing is written, and no record is kept.
	s = &Server{}
	kind.render = func(*guard979) readerPage { return page(strings.Repeat("c", 64)) }
	if kind.keep(s, e) == nil {
		t.Fatal("no page without a cache")
	}
	for _, entry := range s.proposals.entries {
		if entry.record != nil || entry.saved != "" {
			t.Fatalf("an entry without a cache kept its record: %+v", entry)
		}
	}
	if _, _, writes := s.proposalCacheWork(); writes != 0 {
		t.Fatal("a write was attempted without a cache")
	}
}
