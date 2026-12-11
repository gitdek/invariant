package dashboard

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"hash"
	"html/template"
	"io"
	"maps"
	"math"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/gitdek/invariant/internal/github"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/tla"
	"github.com/gitdek/invariant/internal/tlc"
	"github.com/gitdek/invariant/internal/verify"
)

// Change this when what a reader record keeps, or how it's checked, changes:
// a restart refuses a record of another format and waits for GitHub to read
// it again. A change only to how pages are drawn needs no new format. The
// identity includes the outcome, words, SVG, posters and bug panels, so the
// same evidence drawn differently gets another identity, and a restart draws
// its page again under that one while its outcome and words hold (#674). The
// page's own hash versions its URL (#786).
const readerFormat = "1: checked receipt, native SVG, complete report"

type ReaderPresentation struct {
	Status      string `json:"status"`
	Message     string `json:"message"`
	Commit      string `json:"commit"`
	Fingerprint string `json:"fingerprint"`
	Format      string `json:"format"`
	Page        string `json:"page"`
	SVG         string `json:"svg,omitempty"`
}

// The checked outcome and label determine the additive wire flag. Keep the
// presentation's Go shape compatible with existing receipt readers.
func (p ReaderPresentation) emptyDisplay() bool {
	return p.Status == "paths_only" && strings.HasPrefix(p.Message, "nothing to show.")
}

func (p ReaderPresentation) MarshalJSON() ([]byte, error) {
	type presentation ReaderPresentation
	return json.Marshal(struct {
		presentation
		EmptyDisplay bool `json:"empty_display,omitempty"`
	}{presentation(p), p.emptyDisplay()})
}

// PosterLinks draw a checked chart for people to read: an animated poster,
// and the same poster without motion for readers who prefer reduced motion.
// The presentation's SVG stays the complete evidence image.
type PosterLinks struct {
	Animated string `json:"animated"`
	Still    string `json:"still"`
}

type readerArtifacts struct {
	JSON       []byte
	SVG        []byte
	Companions map[string][]byte `json:",omitempty"`
}

func (a readerArtifacts) read(name string) ([]byte, error) {
	b, ok := a.Companions[name]
	if !ok {
		return nil, fmt.Errorf("missing %s", name)
	}
	return b, nil
}

// Keep the inputs, not just a rendered image, for validation after a restart.
// No command, action token or live activity data belongs in this record.
type readerEvidence struct {
	Format, Repo, Dir, Commit string
	Manifest                  project.Manifest
	Lock                      project.Lock
	ManifestBytes, LockBytes  []byte
	Files                     map[string][]byte
	View                      []byte
	ComparisonCompanions      map[string][]byte `json:",omitempty"`
	// Omitted when absent, so evidence without a comparison keeps the
	// identities and immutable URLs it had before comparisons existed.
	Comparison []byte `json:",omitzero"`
	// Code places the existing code a project checks in its repository, as
	// the receipt commit's tree shows it, for the page to link (#786).
	// Omitted when absent, like Comparison.
	Code      map[string]string `json:",omitzero"`
	Report    *verify.Report
	Artifacts readerArtifacts
	Traces    map[string]tlc.TraceFile
	Problem   string
}

// Reader identities and saved inputs retain their original encoding. Report
// JSON for display adds coverage; it must not move an archived evidence URL.
func (e readerEvidence) MarshalJSON() ([]byte, error) {
	var report json.RawMessage
	if e.Report != nil {
		b, err := e.Report.EvidenceJSON()
		if err != nil {
			return nil, err
		}
		report = b
	}
	return json.Marshal(struct {
		Format, Repo, Dir, Commit string
		Manifest                  project.Manifest
		Lock                      project.Lock
		ManifestBytes, LockBytes  []byte
		Files                     map[string][]byte
		View                      []byte
		ComparisonCompanions      map[string][]byte `json:",omitempty"`
		Comparison                []byte            `json:",omitzero"`
		Code                      map[string]string `json:",omitzero"`
		Report                    json.RawMessage
		Artifacts                 readerArtifacts
		Traces                    map[string]tlc.TraceFile
		Problem                   string
	}{e.Format, e.Repo, e.Dir, e.Commit, e.Manifest, e.Lock, e.ManifestBytes, e.LockBytes, e.Files,
		e.View, e.ComparisonCompanions, e.Comparison, e.Code, report, e.Artifacts, e.Traces, e.Problem})
}

type readerPage struct {
	repo                     string
	factory                  string // retained saved evidence requires this configured account
	presentation             ReaderPresentation
	posters                  *PosterLinks
	html, svg, poster, still []byte
	download                 []byte
	// evidence is the SHA-256 of the record a merged project's page was
	// drawn from, which its card keeps as readerEvidence (#674).
	evidence string
}

func readerHash(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }

func readerJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// readerJSONHash is readerHash(readerJSON(v)) without the copy of the
// encoding that json.Marshal returns, which for a draft's evidence holds
// every source again (#979). An Encoder writes what Marshal returns, then a
// newline, which digestWriter leaves out.
func readerJSONHash(v any) string {
	w := &digestWriter{h: sha256.New()}
	if err := json.NewEncoder(w).Encode(v); err != nil || !bytes.Equal(w.last, []byte("\n")) {
		return readerHash(readerJSON(v))
	}
	return fmt.Sprintf("sha256:%x", w.h.Sum(nil))
}

// withRecord calls use with readerJSON(v), the record a cache file holds,
// where the encoder wrote it rather than in a copy, when it writes it at
// once. use mustn't keep the bytes.
func withRecord(v any, use func([]byte) error) error { return withJSON(v, true, use) }

// withJSON is withRecord, escaping HTML in strings only when asked.
func withJSON(v any, escapeHTML bool, use func([]byte) error) error {
	w := &recordWriter{use: use}
	e := json.NewEncoder(w)
	e.SetEscapeHTML(escapeHTML)
	if err := e.Encode(v); err != nil {
		return err
	}
	if !w.used {
		// The encoder wrote it in pieces, so they were kept.
		if !bytes.HasSuffix(w.held, []byte("\n")) {
			return fmt.Errorf("encoding the record ended early")
		}
		return use(w.held[:len(w.held)-1])
	}
	return w.err
}

// recordWriter takes what a json.Encoder writes: the record, then a newline.
// Compact JSON holds no other newline, so a write ending in one ends it.
type recordWriter struct {
	use  func([]byte) error
	held []byte
	used bool
	err  error
}

func (w *recordWriter) Write(p []byte) (int, error) {
	if w.held == nil && !w.used && bytes.HasSuffix(p, []byte("\n")) {
		w.used = true
		w.err = w.use(p[:len(p)-1])
		return len(p), nil
	}
	w.held = append(w.held, p...)
	return len(p), nil
}

// readerTextHash is readerHash([]byte(s)) without copying s.
func readerTextHash(s string) string {
	h := sha256.New()
	buf := make([]byte, min(len(s), 64<<10))
	for len(s) > 0 {
		n := copy(buf, s)
		h.Write(buf[:n])
		s = s[n:]
	}
	return fmt.Sprintf("sha256:%x", h.Sum(nil))
}

// digestWriter hashes all it's written but the last byte, which it holds.
type digestWriter struct {
	h    hash.Hash
	last []byte
}

func (w *digestWriter) Write(p []byte) (int, error) {
	if len(p) > 0 {
		w.h.Write(w.last)
		w.h.Write(p[:len(p)-1])
		w.last = append(w.last[:0], p[len(p)-1])
	}
	return len(p), nil
}

func decodeReaderJSON(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(v); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return fmt.Errorf("extra JSON data")
	}
	return nil
}

// sameReaderJSON reports whether a and b have the same JSON. Equal SHA-256
// digests stand for equal bytes, as the cache's keys do: neither encoding is
// copied out, and a saved draft's holds every source several times (#979).
func sameReaderJSON(a, b any) bool { return readerJSONHash(a) == readerJSONHash(b) }

// readerChartMessage is a drawable final model's own sentence.
const readerChartMessage = "Checked bounded model; the full report is included in the image. This adds no proof claim."

func (e readerEvidence) checked() (status, message, svg string) {
	return e.check(nil)
}

func (e readerEvidence) check(comparison *readerComparisonPresentation) (status, message, svg string) {
	bad := func(code, why string) (string, string, string) { return code, why, "" }
	if e.Problem == "missing_archive" {
		return bad("missing_artifacts", "The gate's receipt archive is missing or expired, or holds no receipt.json. Verify again to publish the complete evidence.")
	}
	if e.Problem != "" {
		return bad(e.Problem, "Reader evidence is unavailable: the saved artifacts cannot identify this project's receipt. Verify again to replace them.")
	}
	r := e.Report
	if r == nil {
		return bad("missing_artifacts", "The receipt archive has no report for this modeled project.")
	}
	if r.Reader == nil {
		return bad("legacy_receipt", "This legacy receipt has no checked reader artifacts. Save .invariant/view.json and verify again.")
	}
	rr := r.Reader
	// Recompute even when the receipt omits the comparison or its diagnostic.
	// The original reader remains intact for every fingerprint and final check.
	display := *rr
	var comparisonErr error
	if e.Comparison == nil {
		comparisonErr = os.ErrNotExist
	}
	captured, diagnostic := verify.CapturedComparison(e.Comparison, comparisonErr, e.Lock, func(name string) ([]byte, error) {
		b, ok := e.ComparisonCompanions[name]
		if !ok {
			return nil, fmt.Errorf("missing %s", name)
		}
		return b, nil
	})
	if !sameReaderJSON(captured, rr.Comparison) || !sameReaderJSON(diagnostic, rr.ComparisonDiagnostic) {
		message := "The receipt's proposal comparison or diagnostic differs from the captured comparison at this receipt commit. Verify again using the original project evidence."
		if diagnostic != nil {
			message = diagnostic.Message + " " + message
		}
		diagnostic = &verify.ReaderDiagnostic{Code: "comparison_evidence", Message: message}
	}
	if diagnostic != nil {
		display.Comparison, display.ComparisonDiagnostic = nil, diagnostic
	}
	comparisonMessage := comparisonUnavailable(display.Comparison)
	if diagnostic != nil {
		comparisonMessage = "Comparison unavailable: retained evidence could not be validated."
	}
	if comparison != nil {
		comparison.Message = comparisonMessage
		comparison.Details = readerDetails{Notes: display.ComparisonNotes()}
		if display.Comparison != nil {
			comparison.Details.Notes = append(comparison.Details.Notes, comparisonSources(display.Comparison)...)
		}
	}
	if len(e.Artifacts.JSON) == 0 || ((rr.Chart != nil || rr.Display.Drawable() || rr.Comparison != nil || len(rr.BugPaths()) > 0) && len(e.Artifacts.SVG) == 0) {
		return bad("missing_artifacts", "The receipt archive is missing reader.json or reader.svg. Verify again to publish the complete evidence.")
	}
	var companion verify.Reader
	if decodeReaderJSON(e.Artifacts.JSON, &companion) != nil {
		return bad("artifact_mismatch", "The archived reader record is invalid.")
	}
	wire := companion
	if companion.ResolveComparison(e.Artifacts.read) != nil || !sameReaderJSON(&companion, rr) {
		return bad("artifact_mismatch", "The archived reader.json differs from the receipt's checked reader record.")
	}
	if wire.ComparisonRef != nil {
		resolved := display.Comparison
		display = wire
		if diagnostic != nil {
			display.ComparisonDiagnostic = diagnostic
		} else {
			// The receipt keeps its comparison by reference because the whole
			// receipt overflowed. The comparison's own limited sides or
			// overflow, when it has any, are why it isn't drawn.
			comparisonMessage = comparisonUnavailable(resolved)
			if comparisonMessage == "" {
				comparisonMessage = "Comparison unavailable: combined " + readerLimitCause(wire.ComparisonRef.Limitation) + "."
			}
			if comparison != nil {
				comparison.Message = comparisonMessage
				comparison.Details.Notes = append(comparison.Details.Notes, wire.ComparisonNotes()...)
			}
		}
	}
	if rr.Version != 1 {
		return bad("unsupported_reader", "This receipt uses an unsupported reader format. Verify again with the current reader.")
	}
	module := strings.TrimSuffix(path.Base(e.Manifest.Module), ".tla")
	model, exists := e.Files[module+".tla"]
	inputs := verify.ReaderInputs{Module: module, Model: readerHash(model), Includes: map[string]string{}}
	if e.View != nil {
		inputs.View = readerHash(e.View)
	}
	for name, data := range e.Files {
		if name != module+".tla" {
			inputs.Includes[name] = readerHash(data)
		}
	}
	if !exists || !sameReaderJSON(inputs, rr.Inputs) || !maps.Equal(r.Bounds, e.Lock.Bounds) ||
		r.Proposal != project.ProposalHash(e.Lock.Bounds, e.Lock.Statements) || r.Project != e.Manifest.Name {
		return bad("snapshot_mismatch", "The receipt's model, sibling includes, saved view, lock or bounds differ from this receipt commit.")
	}
	if r.Fingerprint != verify.Fingerprint(*r) {
		return bad("snapshot_mismatch", "The verification report does not match its recorded fingerprint.")
	}
	if len(r.Pins) != len(e.Lock.Statements) {
		return bad("snapshot_mismatch", "The receipt's statements differ from the lock at this commit.")
	}
	includes := map[string]string{}
	for name, data := range e.Files {
		if name != module+".tla" {
			includes[name] = string(data)
		}
	}
	checked, readErr := tla.Read(string(model), includes)
	for i, st := range e.Lock.Statements {
		pin := r.Pins[i]
		if pin.Name != st.Name || pin.Kind != st.Kind || pin.Says != st.Says || pin.Want != st.SHA256 {
			return bad("snapshot_mismatch", "The receipt's pinned rules differ from the lock at this commit.")
		}
		if rr.Chart != nil || rr.Limitation != nil {
			if readErr != nil {
				return bad("snapshot_mismatch", "The checked reader's rule pins do not match the model at this commit.")
			}
			got, err := checked.PinHash(st.Name, project.Model)
			if err != nil || got != st.SHA256 || !pin.Match || pin.Got != st.SHA256 {
				return bad("snapshot_mismatch", "The checked reader's rule pins do not match the model at this commit.")
			}
		}
	}
	count := 0
	if rr.Chart != nil {
		count++
	}
	if rr.Limitation != nil {
		count++
	}
	if rr.Unavailable != nil {
		count++
	}
	if count != 1 {
		return bad("invalid_reader", "The receipt must contain exactly one reader outcome.")
	}
	copyReader := *rr
	copyReader.Fingerprint = ""
	want := readerHash(readerJSON(struct {
		Reader verify.Reader `json:"reader"`
		Lock   project.Lock  `json:"lock"`
	}{copyReader, e.Lock}))
	// A render failure replaces its chart after fingerprinting. It cannot
	// supply a chart, but its original failure explanation remains useful.
	if rr.Fingerprint != want && (rr.Unavailable == nil || rr.Unavailable.Code != "reader_render") && (rr.ComparisonRef == nil || rr.FinalSHA256 != rr.FinalDigest()) {
		return bad("snapshot_mismatch", "The checked reader fingerprint does not match its inputs, lock and complete contents.")
	}
	limitedComparison := func(code, message string) (string, string, string) {
		if display.Comparison == nil {
			// A damaged comparison's diagnostic stays visible beside the
			// final model's own outcome.
			if len(e.Artifacts.SVG) != 0 && !readerCompanionMatches(&wire, e.Artifacts.SVG, diagnostic != nil) {
				return bad("artifact_mismatch", "The archived SVG differs from the native renderer's final outcome.")
			}
			return bad(code, message)
		}
		svg, err := display.SVG()
		if err != nil {
			return bad("reader_render", err.Error())
		}
		if !bytes.Equal(e.Artifacts.SVG, []byte(svg)) && !readerCompanionMatches(&wire, e.Artifacts.SVG, diagnostic != nil) {
			return bad("artifact_mismatch", "The archived comparison SVG differs from the native renderer.")
		}
		if comparisonMessage != "" {
			return bad(code, message)
		}
		// The final outcome stays unavailable even when the independently
		// retained proposal comparison can be drawn.
		svg, err = display.Comparison.SVG()
		if err != nil {
			return bad("reader_render", err.Error())
		}
		return code, message, svg
	}
	if d := rr.Unavailable; d != nil && rr.Display == nil {
		if len(e.Artifacts.SVG) != 0 && rr.Comparison == nil && diagnostic == nil {
			return bad("artifact_mismatch", "The archive has an SVG beside an unavailable reader outcome.")
		}
		if d.Code == "" || d.Message == "" {
			return bad("invalid_reader", "The reader diagnostic is incomplete.")
		}
		if d.Code == "chart" {
			return bad("invalid_reader", "An unavailable reader cannot claim to be a chart.")
		}
		if d.Code == "missing_view" {
			if e.View != nil {
				return bad("snapshot_mismatch", "The receipt reports a missing view, but this commit has a saved view.")
			}
			return limitedComparison("missing_view", "No saved reader view exists at this receipt commit. Supply .invariant/view.json and verify again.")
		}
		return limitedComparison(d.Code, d.Message)
	}
	if e.View == nil {
		return bad("snapshot_mismatch", "The chart's saved reader view is absent from the receipt commit.")
	}
	if err := r.ValidateReaderBugs(e.Lock, e.View); err != nil {
		return bad("snapshot_mismatch", err.Error())
	}
	cfg := tlc.Config{Constants: e.Lock.Bounds}
	for _, st := range e.Lock.Statements {
		if st.Kind == project.Spec {
			cfg.Specification = st.Name
		}
		if st.Kind == project.Invariant {
			cfg.Invariants = append(cfg.Invariants, st.Name)
		}
	}
	source := statechart.Source{Module: module, Config: cfg,
		Tool: tlc.GraphTool{Image: r.Toolchain.JavaImage, JarSHA256: r.Toolchain.TLCJarSHA256}, TLC: r.Toolchain.TLC}
	if d := rr.Display; d != nil {
		if err := r.ValidateDisplay(e.Lock, e.View); err != nil {
			return bad("snapshot_mismatch", err.Error())
		}
		if !sameReaderJSON(d.Source, source) || d.Chart != nil && (d.Chart.Report.Source.Tool != source.Tool || d.Chart.Report.Source.TLC != source.TLC) {
			return bad("snapshot_mismatch", "Display tool provenance disagrees with the receipt.")
		}
		svg, err := display.SVG()
		if err != nil {
			return bad("reader_render", err.Error())
		}
		if !bytes.Equal(e.Artifacts.SVG, []byte(svg)) && !readerCompanionMatches(&wire, e.Artifacts.SVG, diagnostic != nil) {
			return bad("artifact_mismatch", "Archived display differs from the checked reader.")
		}
		return d.Mode, readerDisplayMessage(d, rr.Limitation), svg
	}
	if !r.Design.Passed || r.Design.Outcome != string(tlc.Passed) || r.Design.Spec != cfg.Specification || !slices.Equal(r.Design.Invariants, cfg.Invariants) {
		return bad("snapshot_mismatch", "The reader has no matching completed model check in the receipt.")
	}
	if l := rr.Limitation; l != nil {
		if (len(e.Artifacts.SVG) != 0 && rr.Comparison == nil && diagnostic == nil && len(l.BugPaths) == 0) || l.Validate() != nil ||
			int64(l.ConcreteCount()) != r.Design.DistinctStates || !sameReaderJSON(l.Source, source) {
			return bad("snapshot_mismatch", "The reader limitation disagrees with the receipt's completed exploration or provenance.")
		}
		if len(l.BugPaths) > 0 {
			svg, err := display.SVG()
			if err != nil {
				return bad("reader_render", err.Error())
			}
			if !bytes.Equal(e.Artifacts.SVG, []byte(svg)) && !readerCompanionMatches(&wire, e.Artifacts.SVG, diagnostic != nil) {
				return bad("artifact_mismatch", "Archived independent paths differ from the checked reader.")
			}
			if comparisonMessage != "" {
				svg, err = l.SVG()
				if err != nil {
					return bad("reader_render", err.Error())
				}
			}
			return "too_large", readerLimitMessage(l), svg
		}
		return limitedComparison("too_large", readerLimitMessage(l))
	}
	c := rr.Chart
	if !sameReaderJSON(c.Report.Rules, e.Lock.Statements) || !sameReaderJSON(c.Report.Source, source) ||
		c.Report.Counts["tlc_states"] != r.Design.DistinctStates || c.Report.Counts["tlc_generated_states"] != r.Design.StatesGenerated {
		return bad("snapshot_mismatch", "The chart's rules, counts or tool provenance disagree with the receipt and lock.")
	}
	svg, err := display.SVG()
	if err != nil {
		return bad("reader_render", "Reader generation failed: "+err.Error())
	}
	if !bytes.Equal(e.Artifacts.SVG, []byte(svg)) && !readerCompanionMatches(&wire, e.Artifacts.SVG, diagnostic != nil) {
		return bad("artifact_mismatch", "The archived SVG does not match the shared native renderer's complete checked result. Verify again with the current renderer.")
	}
	message = readerChartMessage
	if comparisonMessage != "" {
		// Validate the original complete archive above, then draw only the
		// independent final chart. Diagnostic panels are folded page text.
		svg, err = c.SVG()
		if err != nil {
			return bad("reader_render", "Reader generation failed: "+err.Error())
		}
		message = comparisonMessage
	}
	return "chart", message, svg
}

// A comparison-only discrepancy may change the leading native panels. Check
// the final drawing and report independently, never just their embedded JSON.
// Archived bytes are only evidence to compare; all displayed SVG is regenerated.
func readerCompanionMatches(r *verify.Reader, archived []byte, fallback bool) bool {
	if svg, err := r.SVG(); err == nil && bytes.Equal(archived, []byte(svg)) {
		return true
	}
	if svg, err := r.PreviousDisplaySVG(); err == nil && bytes.Equal(archived, []byte(svg)) {
		return true
	}
	if !fallback {
		return false
	}
	final := *r
	final.Comparison, final.ComparisonDiagnostic, final.ComparisonRef = nil, nil, nil
	if svg, err := final.SVG(); err == nil && svg != "" && bytes.Equal(archived, []byte(svg)) {
		return true
	}
	got, ok := readerStack(archived)
	if !ok {
		return false
	}
	if final.Display != nil && readerArchivedDisplayMatches(&final, got) {
		return true
	}
	// Use the shared renderer to obtain the title and complete final panel,
	// including specific unavailable and too_large outcomes. The first panel
	// is a placeholder, ignored along with the archived comparison panels.
	final.ComparisonDiagnostic = &verify.ReaderDiagnostic{Code: "comparison_evidence", Message: "Unavailable"}
	svg, err := final.SVG()
	if err != nil {
		return false
	}
	want, ok := readerStack([]byte(svg))
	if !ok {
		return false
	}
	if !sameReaderJSON(got.root, want.root) || got.width < want.width ||
		(len(got.panels) != len(want.panels) && len(got.panels) != len(want.panels)+1) {
		return false
	}
	for i := 1; i < len(want.panels); i++ {
		j := len(got.panels) - len(want.panels) + i
		if !sameReaderJSON(got.panels[j], want.panels[i]) || got.height-got.y[j] != want.height-want.y[i] {
			return false
		}
	}
	return true
}

// Before #1005 the final display was a separate, untitled last panel. A
// shared display instead occupies the candidate slot of the comparison's
// nested stack. Check the entire drawing there against independent final
// evidence, including geometry, labels and reports, even if neither optional
// comparison record can be used. No archived panel is served directly.
func readerArchivedDisplayMatches(final *verify.Reader, got readerSVGStack) bool {
	if !final.Display.Drawable() {
		if len(got.panels) != 2 {
			return false
		}
		comparison, ok := readerNestedStack(got, 1)
		return ok && readerEmptyCandidateMatches(final, comparison)
	}
	note, err := statechart.TextSVG([]string{"Unavailable"})
	if err != nil {
		return false
	}
	for _, shared := range []bool{false, true} {
		svg, err := final.SVG()
		if shared {
			svg, err = final.Display.SVG()
		}
		if err != nil {
			continue
		}
		svg, err = statechart.StackSVG(note, svg)
		if err != nil {
			continue
		}
		want, ok := readerStack([]byte(svg))
		if !ok {
			continue
		}
		panels := got
		if shared {
			if len(got.panels) != 2 {
				continue
			}
			panels, ok = readerNestedStack(got, 1)
			if !ok {
				continue
			}
		} else if len(got.panels) == 3 {
			// The old third panel followed a nested comparison. A current
			// diagnostic's final title is not an optional comparison panel.
			if _, ok := readerNestedStack(got, 1); !ok {
				// A comparison over its combined budget drew only its report.
				if _, ok := readerComparisonReport(got, 1); !ok {
					continue
				}
			}
		}
		if len(panels.panels) < 2 || len(panels.panels) > 3 ||
			!sameReaderJSON(panels.root, want.root) || panels.width < want.width {
			continue
		}
		at := len(panels.panels) - 1
		if shared {
			at = 1
		}
		if sameReaderJSON(panels.panels[at], want.panels[1]) && panels.panelHeight(at) == want.panelHeight(1) {
			return true
		}
	}
	return false
}

// An empty shared display lives in the comparison's report rather than a
// drawing panel. Recover its literal text blocks, then verify the whole native
// layout before matching the candidate's identities and complete display note.
func readerEmptyCandidateMatches(final *verify.Reader, comparison readerSVGStack) bool {
	if len(comparison.panels) > 2 {
		return false
	}
	lines, ok := readerComparisonReport(comparison, 0)
	if !ok {
		return false
	}
	note := final.Display.Lines()
	previous := append([]string{"Display mode: paths only", final.Display.Reason}, note[3:]...)
	for i, line := range lines {
		if !strings.HasPrefix(line, "Candidate: ") || i+5 > len(lines) ||
			lines[i+1] != "Model: "+final.Inputs.Model || lines[i+2] != "View: "+final.Inputs.View {
			continue
		}
		for _, expected := range [][]string{note, previous} {
			if i+5+len(expected) <= len(lines) && slices.Equal(lines[i+5:i+5+len(expected)], expected) {
				return true
			}
		}
	}
	return false
}

func readerComparisonReport(stack readerSVGStack, at int) ([]string, bool) {
	var lines []string
	var line strings.Builder
	inText := false
	for _, token := range stack.panels[at] {
		switch el := token.(type) {
		case xml.StartElement:
			if el.Name.Local == "text" {
				inText = true
				line.Reset()
			}
		case xml.EndElement:
			if el.Name.Local == "text" {
				lines = append(lines, line.String())
				inText = false
			}
		case xml.CharData:
			if inText {
				line.Write(el)
			}
		}
	}
	if len(lines) < 2 || lines[0] != "Proposal comparison" {
		return nil, false
	}
	svg, err := statechart.TextSVG(lines)
	if err != nil {
		return nil, false
	}
	svg, err = statechart.StackSVG(svg)
	if err != nil {
		return nil, false
	}
	want, ok := readerStack([]byte(svg))
	if !ok || !sameReaderJSON(stack.root, want.root) || stack.width < want.width ||
		!sameReaderJSON(stack.panels[at], want.panels[0]) || stack.panelHeight(at) != want.height {
		return nil, false
	}
	return lines, true
}

type readerSVGStack struct {
	root          xml.StartElement
	width, height float64
	y             []float64
	panels        [][]xml.Token
}

func (s readerSVGStack) panelHeight(i int) float64 {
	if i+1 < len(s.y) {
		return s.y[i+1] - s.y[i]
	}
	return s.height - s.y[i]
}

// StackSVG removes nested roots. Reintroduce the native envelope with the
// parent's dimensions so the same strict parser can check a nested stack.
func readerNestedStack(s readerSVGStack, i int) (readerSVGStack, bool) {
	root := s.root.Copy()
	root.Name.Space = ""
	for j, a := range root.Attr {
		switch a.Name.Local {
		case "width":
			root.Attr[j].Value = fmt.Sprint(s.width)
		case "height":
			root.Attr[j].Value = fmt.Sprint(s.panelHeight(i))
		case "viewBox":
			root.Attr[j].Value = fmt.Sprintf("0 0 %g %g", s.width, s.panelHeight(i))
		}
	}
	var b bytes.Buffer
	e := xml.NewEncoder(&b)
	if e.EncodeToken(root) != nil {
		return readerSVGStack{}, false
	}
	for _, token := range s.panels[i] {
		switch el := token.(type) {
		case xml.StartElement:
			el = el.Copy()
			el.Name.Space = ""
			token = el
		case xml.EndElement:
			el.Name.Space = ""
			token = el
		}
		if e.EncodeToken(token) != nil {
			return readerSVGStack{}, false
		}
	}
	if e.EncodeToken(root.End()) != nil || e.Flush() != nil {
		return readerSVGStack{}, false
	}
	return readerStack(b.Bytes())
}

// Accept only the native stack envelope. Normalize its generated panel IDs,
// but preserve every drawing attribute, text node and report in each panel.
func readerStack(data []byte) (readerSVGStack, bool) {
	var s readerSVGStack
	d := xml.NewDecoder(bytes.NewReader(data))
	t, err := d.Token()
	root, ok := t.(xml.StartElement)
	if err != nil || !ok || root.Name != (xml.Name{Space: "http://www.w3.org/2000/svg", Local: "svg"}) {
		return s, false
	}
	s.root = root.Copy()
	for _, a := range root.Attr {
		if a.Name.Local == "viewBox" {
			if _, err := fmt.Sscanf(a.Value, "0 0 %f %f", &s.width, &s.height); err != nil || s.width <= 0 || s.height <= 0 ||
				a.Value != fmt.Sprintf("0 0 %g %g", s.width, s.height) {
				return s, false
			}
		}
	}
	if s.width <= 0 || s.height <= 0 || math.IsNaN(s.width) || math.IsNaN(s.height) || math.IsInf(s.width, 0) || math.IsInf(s.height, 0) {
		return s, false
	}
	for i, a := range s.root.Attr {
		switch a.Name.Local {
		case "width", "height":
			v := s.width
			if a.Name.Local == "height" {
				v = s.height
			}
			if a.Value != fmt.Sprint(v) {
				return s, false
			}
			s.root.Attr[i].Value = "dimension"
		case "viewBox":
			s.root.Attr[i].Value = "dimensions"
		}
	}
	depth := 0
	closed := false
	for {
		t, err := d.Token()
		if err == io.EOF {
			return s, closed && len(s.panels) >= 1
		}
		if err != nil || closed {
			return s, false
		}
		switch el := t.(type) {
		case xml.StartElement:
			if el.Name.Space != root.Name.Space {
				return s, false
			}
			if depth == 0 {
				var y float64
				if el.Name.Local != "g" || len(el.Attr) != 1 || el.Attr[0].Name != (xml.Name{Local: "transform"}) {
					return s, false
				}
				v := el.Attr[0].Value
				if _, err := fmt.Sscanf(v, "translate(0 %f)", &y); err != nil || v != fmt.Sprintf("translate(0 %g)", y) ||
					y < 0 || y >= s.height || (len(s.y) == 0 && y != 0) || (len(s.y) > 0 && y <= s.y[len(s.y)-1]) {
					return s, false
				}
				s.y = append(s.y, y)
				s.panels = append(s.panels, nil)
				depth++
				continue
			}
			switch el.Name.Local {
			case "g", "title", "desc", "metadata", "defs", "marker", "path", "rect", "text", "tspan", "circle":
			default:
				return s, false
			}
			el = el.Copy()
			prefix := fmt.Sprintf("panel%d-", len(s.panels)-1)
			for i, a := range el.Attr {
				if strings.HasPrefix(strings.ToLower(a.Name.Local), "on") || a.Name.Local == "href" || a.Name.Local == "style" {
					return s, false
				}
				switch a.Name.Local {
				case "id", "aria-labelledby", "aria-describedby":
					if !strings.HasPrefix(a.Value, prefix) {
						return s, false
					}
					el.Attr[i].Value = strings.TrimPrefix(a.Value, prefix)
				case "marker-end":
					if !strings.HasPrefix(a.Value, "url(#"+prefix) {
						return s, false
					}
					el.Attr[i].Value = strings.ReplaceAll(a.Value, "url(#"+prefix, "url(#")
				}
			}
			t = el
			depth++
		case xml.EndElement:
			if depth == 0 {
				closed = true
				continue
			}
			depth--
			if depth == 0 {
				continue
			}
		case xml.CharData:
			if depth == 0 {
				return s, false
			}
		default:
			return s, false
		}
		i := len(s.panels) - 1
		s.panels[i] = append(s.panels[i], xml.CopyToken(t))
	}
}

// readerIdentityTemplate is the page template #631 and #665 drew. A merged
// project's evidence keeps naming it in its identity, so a page redesign
// never moves unchanged evidence or its images (#723). The page itself is
// versioned by its own hash in its URL's query instead (#786).
const readerIdentityTemplate = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Evidence.Manifest.Name}} — reader evidence</title>
<style>body{font:16px system-ui,sans-serif;margin:2rem;line-height:1.5;color:#17202a;background:#fff}main{max-width:100rem;margin:auto}pre{white-space:pre-wrap;overflow-wrap:anywhere}img{display:block;width:100%;height:auto}img.poster{width:auto;max-width:100%;margin:1rem auto;border-radius:28px;box-shadow:0 24px 60px rgba(9,13,28,.35)}code{overflow-wrap:anywhere}dt{font-weight:bold}dd{margin-bottom:1rem}</style></head>
<body><main><h1>{{.Evidence.Manifest.Name}}</h1><p>{{.Evidence.Repo}} · {{.Evidence.Dir}}</p>
<p>Receipt commit: <code>{{.Presentation.Commit}}</code></p>
<p>{{.Presentation.Message}}</p>
{{if .Posters}}<picture><source media="(prefers-reduced-motion: reduce)" srcset="{{.Posters.Still}}"><img class="poster" src="{{.Posters.Animated}}" alt="Checked reader chart for {{.Evidence.Manifest.Name}}"></picture>
<p><a href="{{.Presentation.SVG}}">Open the complete evidence image, with the full report</a></p>{{else if .Presentation.SVG}}<p><a href="{{.Presentation.SVG}}">Open standalone SVG at full size</a></p><img src="{{.Presentation.SVG}}" alt="Checked reader chart and complete report for {{.Evidence.Manifest.Name}}">{{end}}
<h2>Checked bounds</h2><dl>{{range $name, $value := .Evidence.Lock.Bounds}}<dt>{{$name}}</dt><dd><pre>{{$value}}</pre></dd>{{end}}</dl>
<h2>Locked rules</h2>{{range .Evidence.Lock.Statements}}<h3>{{.Name}} ({{.Kind}})</h3><pre>{{.Says}}</pre><p>Pin: <code>{{.SHA256}}</code></p>{{end}}
{{if .Record}}<details><summary>Complete receipt reader record</summary><pre>{{.Record}}</pre></details>{{end}}
<p>Presentation: <code>{{.Presentation.Fingerprint}}</code><br>Format: {{.Presentation.Format}}</p>
<p>This explanation describes the model at the receipt's bounds. It does not change the receipt's verification verdict or code assurance.</p>
</main></body></html>`

const readerHTML = `<!doctype html>
<html lang="en"><head>` + evidenceHead + `<title>{{.Evidence.Manifest.Name}} — reader evidence</title></head>
<body><main>{{template "top" .View}}
<div class="hero">{{template "hero" .View}}<p class="lede" data-reader-reason>{{.Lede}}</p>{{if or .Details.Notes .Details.Record}}{{template "reader-details" .Details}}{{end}}{{template "links" .View}}</div>
{{if and .Comparison.Message (ne .Comparison.Message .Lede)}}<section><h2>Retained proposal comparison</h2><p data-reader-reason>{{.Comparison.Message}}</p>{{template "reader-details" .Comparison.Details}}</section>{{else if .Evidence.Report}}{{with .Evidence.Report.Reader}}{{if .Comparison}}<section><h2>Retained proposal comparison</h2><p class="note">Proposal sources and independently checked final sources are identified in the folded evidence.</p></section>{{end}}{{end}}{{end}}
<div class="chart">{{if .Posters}}<picture><source media="(prefers-reduced-motion: reduce)" srcset="{{.Posters.Still}}"><img class="poster" src="{{.Posters.Animated}}" alt="Checked reader chart for {{.Evidence.Manifest.Name}}"></picture>
<p><a href="{{.Presentation.SVG}}">Open the complete evidence image, with the full report</a></p>{{else if .Presentation.SVG}}<p><a href="{{.Presentation.SVG}}">Open the retained proposal comparison at full size</a></p><img src="{{.Presentation.SVG}}" alt="Retained proposal comparison for {{.Evidence.Manifest.Name}}">{{end}}</div>
{{.BugPanels}}<section><h2>Locked rules</h2><p class="note">Ratified, then pinned by hash: the code is checked against these, and nothing can change them without a new ratification.</p>{{template "rules" .View}}</section>
<section><h2>Checked bounds</h2><p class="note">TLC explored every state the model reaches within these.</p>{{template "bounds" .View}}</section>
{{if .View.Coverage}}<section><h2>Conformance coverage</h2><p class="note">Each check's distinct visited states at its ratified bounds. A full state sample alone establishes no exhaustive exploration, transition or attempt coverage, or proof.</p><ul>{{range .View.Coverage}}<li><code>{{.Source}}{{if .Target}} · {{.Target}}{{end}}{{if .Check}} · {{.Check}}{{end}}{{if .Invocation}} · {{.Invocation}}{{end}}</code>: <strong>{{.Qualification}}</strong> · {{.Detail}}</li>{{end}}</ul></section>{{end}}
<p class="meta">Receipt commit: <code>{{.Presentation.Commit}}</code><br>Presentation: <code>{{.Presentation.Fingerprint}}</code><br>Format: {{.Presentation.Format}}</p>
<p class="foot">This explanation describes the model at the receipt's bounds. It does not change the receipt's verification verdict or code assurance.</p>
</main></body></html>` + evidenceParts

var readerTemplate = template.Must(template.New("reader").Funcs(evidenceFuncs).Parse(readerHTML))

// readerPolicy keeps every evidence response script-free and sandboxed. A
// page may also use the dashboard's fonts, from Google Fonts (#786).
func readerPolicy(contentType string) string {
	fonts := ""
	if strings.HasPrefix(contentType, "text/html") {
		fonts = " https://fonts.googleapis.com; font-src https://fonts.gstatic.com"
	}
	return "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'" + fonts + "; frame-ancestors 'none'; base-uri 'none'; form-action 'none'; sandbox"
}

// readerPath reads a reader URL's key and kind. A page's link may carry its
// own hash as a query, which only versions it for caches (#786).
var readerPath = regexp.MustCompile(`^/reader/([0-9a-f]{64})\.(html|json|svg|poster\.svg|still\.svg)(?:\?h=[0-9a-f]{16})?$`)

// posters draws a checked chart's animated and still posters, or neither.
func (e readerEvidence) posters(status string) (string, string) {
	if status != "chart" || e.Report == nil || e.Report.Reader == nil || e.Report.Reader.Chart == nil {
		return "", ""
	}
	c := e.Report.Reader.Chart
	poster, err := c.Poster(statechart.PosterOptions{Title: e.Manifest.Name, Animated: true})
	if err != nil {
		return "", ""
	}
	still, err := c.Poster(statechart.PosterOptions{Title: e.Manifest.Name})
	if err != nil {
		return "", ""
	}
	return poster, still
}

// readerPosterNote is a drawable chart's message once its poster is drawn:
// the poster replays a behavior, and the page holds the full report.
func readerPosterNote(s string) string {
	return strings.Replace(s, "the full report is included in the image", "the poster's light replays one real behavior from TLC's graph, and the evidence page holds the full report", 1)
}

func makeReader(e readerEvidence) readerPage {
	var comparison readerComparisonPresentation
	status, message, svg := e.check(&comparison)
	poster, still := e.posters(status)
	// The page leads with the final model's own outcome. A retained comparison
	// that can't be drawn beside a drawable final chart is the card's message,
	// and on the page it has its own section.
	lede := message
	if status == "chart" && comparison.Message != "" && comparison.Message == message {
		lede = readerChartMessage
	}
	if poster != "" {
		message, lede = readerPosterNote(message), readerPosterNote(lede)
	}
	p := ReaderPresentation{Status: status, Message: message, Commit: e.Commit, Format: readerFormat}
	var bugPanels template.HTML
	if svg != "" && e.Report != nil && e.Report.Reader.Display == nil {
		bugPanels = readerBugPanels(e.Report.Reader.BugPaths())
	}
	key := readerHash(readerJSON(struct {
		Evidence                       readerEvidence
		Status, Message, SVG, Template string
		Poster, Still                  string `json:",omitempty"`
		BugPanels                      string `json:",omitempty"`
	}{e, status, message, svg, readerIdentityTemplate, poster, still, string(bugPanels)}))
	p.Fingerprint = key
	base := "/reader/" + strings.TrimPrefix(key, "sha256:")
	p.Page = base + ".html"
	if svg != "" {
		p.SVG = base + ".svg"
	}
	var posters *PosterLinks
	if poster != "" {
		posters = &PosterLinks{Animated: base + ".poster.svg", Still: base + ".still.svg"}
	}
	details := comparison.Details
	if e.Report != nil && e.Report.Reader != nil {
		details.Record = readerRecord(e.Report.Reader)
		label := "Retained final model identity: "
		if status == "chart" {
			label = "Independently checked final model: "
		}
		details.Notes = append(details.Notes, label+e.Report.Reader.Inputs.Model,
			"Final view: "+e.Report.Reader.Inputs.View, "Receipt bounds: "+readerRecord(e.Lock.Bounds),
			"Retained verification tools: "+readerRecord(e.Report.Toolchain), "Verification fingerprint: "+e.Report.Fingerprint)
	}
	details.Notes = append(details.Notes, "Receipt commit: "+e.Commit)
	if comparison.Message != "" && comparison.Message != lede {
		// The comparison's own section folds the complete evidence too, so
		// its proposal sources stay beside the independently checked final ones.
		comparison.Details = details
		if status == "chart" {
			// Its reason sits right below the final chart's sentence, so the
			// page folds that one complete record once, not twice.
			details = readerDetails{}
		}
	}
	var b bytes.Buffer
	_ = readerTemplate.Execute(&b, struct {
		Evidence     readerEvidence
		Presentation ReaderPresentation
		Lede         string
		Posters      *PosterLinks
		Details      readerDetails
		Comparison   readerComparisonPresentation
		View         evidenceView
		BugPanels    template.HTML
	}{e, p, lede, posters, details, comparison, projectView(e), bugPanels})
	// The page's own hash versions its URL, so a redesign reaches readers at
	// once while the evidence keeps its identity (#786).
	p.Page = base + ".html?h=" + strings.TrimPrefix(readerHash(b.Bytes()), "sha256:")[:16]
	bounded := e.Report != nil && e.Report.Reader != nil && (len(e.Report.Reader.BugPaths()) > 0 || e.Report.Reader.Display != nil)
	return boundedBugPage(readerPage{repo: e.Repo, presentation: p, posters: posters, html: b.Bytes(), svg: []byte(svg), poster: []byte(poster), still: []byte(still),
		evidence: readerJSONHash(e)}, bounded)
}

func (s *Server) keepReader(e readerEvidence) *ReaderPresentation {
	page := makeReader(e)
	s.keepReaderPage(e, page)
	return &page.presentation
}

// keepReaderPage serves page, drawn from e, under its identity, and keeps e
// under that identity for a restart.
func (s *Server) keepReaderPage(e readerEvidence, page readerPage) {
	key := strings.TrimPrefix(page.presentation.Fingerprint, "sha256:")
	s.mu.Lock()
	if s.readers == nil {
		s.readers = map[string]readerPage{}
	}
	s.readers[key] = page
	s.mu.Unlock()
	if s.Cache != "" {
		name := s.readerFile(key)
		err := os.MkdirAll(filepath.Dir(name), 0o755)
		if err == nil {
			err = os.WriteFile(name+".tmp", readerJSON(e), 0o600)
		}
		if err == nil {
			err = os.Rename(name+".tmp", name)
		}
		if err != nil {
			s.logf("keeping reader evidence: %v", err)
		}
	}
}

// postersFor returns the poster links of a kept reader page, if it has any.
func (s *Server) postersFor(r *ReaderPresentation) *PosterLinks {
	if r == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.readers[strings.TrimPrefix(r.Fingerprint, "sha256:")].posters
}

// readerEvidenceFor returns the digest of the evidence a kept reader page
// was drawn from, for its card to keep (#674).
func (s *Server) readerEvidenceFor(r *ReaderPresentation) string {
	if r == nil {
		return ""
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.readers[strings.TrimPrefix(r.Fingerprint, "sha256:")].evidence
}

func (s *Server) readerFile(key string) string { return filepath.Join(s.Cache, "readers", key+".json") }

func (s *Server) readerRepo(name string) bool {
	for _, r := range s.Repos {
		if r.Name == name {
			return true
		}
	}
	return false
}

func (s *Server) serveReader(w http.ResponseWriter, r *http.Request) {
	parts := readerPath.FindStringSubmatch(r.URL.Path)
	s.mu.RLock()
	p, ok := s.readers[parts[1]]
	s.mu.RUnlock()
	if !ok || !s.readerRepo(p.repo) || p.factory != "" && !s.savedFactory(p.repo, p.factory) {
		savedDraftError(w, r, "Reader evidence is missing or invalid.", http.StatusNotFound)
		return
	}
	body, ct := p.html, "text/html; charset=utf-8"
	switch parts[2] {
	case "json":
		body, ct = p.download, "application/json"
		w.Header().Set("Content-Disposition", `attachment; filename="result.json"`)
	case "svg":
		body, ct = p.svg, "image/svg+xml; charset=utf-8"
	case "poster.svg":
		body, ct = p.poster, "image/svg+xml; charset=utf-8"
	case "still.svg":
		body, ct = p.still, "image/svg+xml; charset=utf-8"
	}
	if len(body) == 0 {
		savedDraftError(w, r, "This evidence has no requested representation.", http.StatusNotFound)
		return
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("Content-Security-Policy", readerPolicy(ct))
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	etag := `"` + readerHash(append([]byte(p.presentation.Fingerprint), body...)) + `"`
	h.Set("ETag", etag)
	for _, tag := range strings.Split(r.Header.Get("If-None-Match"), ",") {
		tag = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(tag), "W/"))
		if tag == etag || tag == "*" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	h.Set("Content-Length", fmt.Sprint(len(body)))
	if r.Method != http.MethodHead {
		w.Write(body)
	}
}

// redrawn says whether current, drawn now from evidence that still matches its
// card, differs from the card's saved presentation old, whose cache file is at
// key, only in how the page is drawn (#674). The outcome, commit, format and
// words are the same, apart from the sentence about a chart's poster, which
// comes and goes with the poster. Only the identity and the links it names
// differ, and old names its own identity, key, as everything it published did.
func redrawn(current, old ReaderPresentation, key string) bool {
	page, _, _ := strings.Cut(old.Page, "?")
	return current.Fingerprint != old.Fingerprint && old.Fingerprint == "sha256:"+key && page == "/reader/"+key+".html" &&
		(old.SVG == "" || old.SVG == "/reader/"+key+".svg") && current.Status == old.Status && current.Commit == old.Commit &&
		current.Format == old.Format && readerPosterNote(current.Message) == readerPosterNote(old.Message)
}

// Validate each persisted entry against both its immutable URL and the snapshot
// card. Restore receipt sources too, so a failed refresh retains that evidence.
// An entry whose identity changed only because its page is drawn differently
// now is drawn again from its evidence when the card names that evidence by its
// digest (#674). restoreReaders reports whether it rejected any cached reader
// evidence.
func (s *Server) restoreReaders(snap *Snapshot) (rejected bool) {
	evidence := map[string][]readerEvidence{}
	runs := map[string]*RunRef{}
	for _, rs := range snap.Repos {
		runs[rs.Name] = rs.Receipts
	}
	if runs[snap.Repo] == nil {
		runs[snap.Repo] = snap.Receipts
	}
	projects := snap.Projects[:0]
	for _, p := range snap.Projects {
		// A cached display cannot supply coverage. Restore it only from the
		// original report after the saved evidence has been validated.
		p.Coverage = []verify.Coverage{}
		if p.Repo == "" {
			p.Repo = snap.Repo
		}
		if !s.readerRepo(p.Repo) {
			continue
		}
		if p.Reader != nil {
			old := p.Reader
			run := runs[p.Repo]
			parts := readerPath.FindStringSubmatch(old.Page)
			var e readerEvidence
			ok := len(parts) == 3 && old.Format == readerFormat
			if ok {
				b, err := os.ReadFile(s.readerFile(parts[1]))
				ok = err == nil && decodeReaderJSON(b, &e) == nil && e.Format == readerFormat &&
					e.Repo == p.Repo && e.Dir == p.Dir && e.Commit == old.Commit && (run == nil || e.Commit == run.SHA)
			}
			if ok {
				page := makeReader(e)
				// The HTML hash may change with the renderer. Compare the
				// immutable evidence path and all other presentation fields.
				saved, current := *old, page.presentation
				saved.Page, _, _ = strings.Cut(saved.Page, "?")
				current.Page, _, _ = strings.Cut(current.Page, "?")
				switch {
				case current == saved:
					s.mu.Lock()
					if s.readers == nil {
						s.readers = map[string]readerPage{}
					}
					s.readers[parts[1]] = page
					s.mu.Unlock()
				case p.ReaderEvidence != "" && p.ReaderEvidence == page.evidence && redrawn(page.presentation, *old, parts[1]):
					// Only how the page is drawn changed (#674): the card names
					// this very evidence, which validates as it did. The page
					// serves at once as it's drawn now, under its new identity
					// and never the old one, and its evidence is kept under the
					// new identity for the next restart.
					s.keepReaderPage(e, page)
				default:
					ok = false
				}
				if ok {
					restored := projectOf(projectSource{dir: e.Dir, manifest: e.Manifest, lock: e.Lock, key: p.Model}, e.Report)
					restored.Repo, restored.Graph = p.Repo, p.Graph
					restored.Reader, restored.Poster, restored.ReaderEvidence = &page.presentation, page.posters, page.evidence
					p = restored
				}
			}
			if !ok {
				rejected = true
				p.Poster = nil
				e = readerEvidence{Format: readerFormat, Repo: p.Repo, Dir: p.Dir, Commit: old.Commit,
					Manifest: project.Manifest{Name: p.Name, Language: p.Language}, Lock: project.Lock{Bounds: p.Bounds}, Problem: "cached_evidence"}
				if run != nil {
					e.Commit = run.SHA
				}
				// The snapshot identifies the project, but cannot replace its
				// damaged receipt or supply verification results on its own.
				p = projectOf(projectSource{dir: e.Dir, manifest: e.Manifest, lock: e.Lock, key: p.Model}, nil)
				p.Repo, p.Reader = e.Repo, s.keepReader(e)
			}
			evidence[p.Repo] = append(evidence[p.Repo], e)
		}
		projects = append(projects, p)
	}
	snap.Projects = projects
	for _, r := range s.Repos {
		if len(evidence[r.Name]) == 0 {
			continue
		}
		run := runs[r.Name]
		if run == nil {
			continue
		}
		// The saved snapshot holds the run with its title and times. A set
		// restored without them said its receipts were from year one.
		set := &receiptSet{run: github.Run{ID: run.ID, HeadSHA: run.SHA, Name: "gate", Status: run.Status, Conclusion: run.Conclusion,
			DisplayTitle: run.Title, StartedAt: stampOf(run.Started), UpdatedAt: stampOf(run.Updated)},
			reports: map[string]*verify.Report{}, readers: map[string]readerArtifacts{}, traces: map[string]map[string]tlc.TraceFile{}}
		var sources []projectSource
		for _, e := range evidence[r.Name] {
			if e.Problem == "cached_evidence" || e.Problem == "missing_archive" {
				set.retry = true
			}
			name := path.Base(e.Dir)
			set.reports[name], set.readers[name] = e.Report, e.Artifacts
			set.traces[name] = e.Traces
			for _, p := range snap.Projects {
				if p.Repo == r.Name && p.Dir == e.Dir {
					sources = append(sources, projectSource{dir: e.Dir, manifest: e.Manifest, lock: e.Lock, key: p.Model,
						files: e.Files, module: strings.TrimSuffix(path.Base(e.Manifest.Module), ".tla"), view: e.View, comparison: e.Comparison, comparisonCompanions: e.ComparisonCompanions,
						manifestBytes: e.ManifestBytes, lockBytes: e.LockBytes, reader: p.Reader})
				}
			}
		}
		r.src.receipts, r.src.projects = set, sources
	}
	return rejected
}
