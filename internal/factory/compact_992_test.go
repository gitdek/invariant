package factory

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/statechart"
	"github.com/gitdek/invariant/internal/tlc"
	"github.com/gitdek/invariant/internal/toolchain"
	"github.com/gitdek/invariant/internal/verify"
)

// #975's amendment passed its checks and published nothing: its compact
// comment wrote each of its 38 known-bug paths whole, and even without them
// it didn't fit. These tests hold what #992 changed. A compact comment gives
// each known-bug path one row, and its link says each one is complete in the
// saved record. An amendment that still doesn't fit leaves its TLA+ to that
// record only as far as it must, first the old TLA+ of what it removes and
// then the rest, and says which. One that doesn't fit even then is refused
// with its limit, its size and its largest parts.

// shape992 is the size of a buffer model the fixtures below draft.
type shape992 struct {
	// kept invariants change. Each depends on a helper, which an amendment
	// changes for an even one and removes for an odd one, as #975 removed
	// definitions its changed invariants depended on. Retired invariants are
	// removed, and fresh ones added.
	kept, retired, fresh int
	// lines are more conjuncts in each helper and each retired invariant,
	// and keptLines in each kept invariant an amendment writes, as the TLA+
	// of a large model has.
	lines, keptLines int
	// bugs are the known bugs the baseline has, and freshBugs the ones an
	// amendment adds.
	bugs, freshBugs int
	// says is more words each statement says.
	says string
}

// paths992Draft is a buffer model of shape s: as ratified, or as amended.
func paths992Draft(t *testing.T, s shape992, amended bool) *formalize.Proposal {
	t.Helper()
	p := bufferProposal(t)
	var b strings.Builder
	b.WriteString(strings.TrimSuffix(p.ModuleText, "====\n"))
	add := func(name string, kind string, says, expect string) {
		st := project.Statement{Name: name, Kind: kind, Says: says + s.says, Expect: expect}
		if kind == project.Bug {
			st.CodeBehavior = "hypothetical"
		}
		p.Statements = append(p.Statements, st)
	}
	conjuncts := func(v string, n int) {
		for k := 1; k <= n; k++ {
			fmt.Fprintf(&b, "    /\\ Len(%s) + %d >= %d\n", v, k, k)
		}
	}
	for i := 1; i <= s.kept; i++ {
		name, helper := fmt.Sprintf("Kept%02d", i), fmt.Sprintf("KeptHelper%02d", i)
		switch {
		case !amended:
			fmt.Fprintf(&b, "%s(s) ==\n    /\\ Len(s) <= Cap + %d\n", helper, i)
			conjuncts("s", s.lines)
			fmt.Fprintf(&b, "\n%s == %s(buf)\n\n", name, helper)
		case i%2 == 0:
			fmt.Fprintf(&b, "%s(s) ==\n    /\\ Len(s) <= Cap + %d\n", helper, i+1)
			conjuncts("s", s.lines)
			fmt.Fprintf(&b, "\n%s ==\n    /\\ %s(buf)\n", name, helper)
			conjuncts("buf", s.keptLines)
			b.WriteString("\n")
		default:
			fmt.Fprintf(&b, "%s ==\n    /\\ Len(buf) <= Cap + %d\n", name, i+1)
			conjuncts("buf", s.keptLines)
			b.WriteString("\n")
		}
		add(name, project.Invariant, fmt.Sprintf("The buffer never holds more than %d past its capacity.", i), "")
	}
	if !amended {
		for i := 1; i <= s.retired; i++ {
			fmt.Fprintf(&b, "Retired%02d ==\n    /\\ Len(buf) <= Cap + %d\n    /\\ \\A i \\in 1..Len(buf) : buf[i] \\in Msgs\n", i, i)
			conjuncts("buf", s.lines)
			b.WriteString("\n")
			add(fmt.Sprintf("Retired%02d", i), project.Invariant, fmt.Sprintf("The retired rule %d keeps the buffer's messages known.", i), "")
		}
	} else {
		for i := 1; i <= s.fresh; i++ {
			fmt.Fprintf(&b, "Fresh%02d == Len(buf) <= Cap + %d\n\n", i, i+50)
			add(fmt.Sprintf("Fresh%02d", i), project.Invariant, fmt.Sprintf("The new rule %d bounds the buffer.", i), "")
		}
	}
	bugs := []string{}
	for i := 1; i < s.bugs; i++ {
		bugs = append(bugs, fmt.Sprintf("Overfill%02d", i))
	}
	if amended {
		for i := 1; i <= s.freshBugs; i++ {
			bugs = append(bugs, fmt.Sprintf("Spill%02d", i))
		}
	}
	for i, name := range bugs {
		fmt.Fprintf(&b, "%s == \\E m \\in Msgs : buf' = Append(buf, m)\n\n", name)
		add(name, project.Bug, fmt.Sprintf("A producer appends to a full buffer, the %d way.", i+1), "WithinCap")
	}
	p.ModuleText = b.String() + "====\n"
	if err := p.Pin(); err != nil {
		t.Fatal(err)
	}
	return p
}

// paths992Checked gives p a reader chart computed with a known-bug path for
// each of its bugs, as the gate checks them, and returns them as its receipt
// holds them. Each path puts two messages in the buffer, then one past its
// capacity.
func paths992Checked(t *testing.T, p *formalize.Proposal, scope ...statechart.Preview) []verify.Bug {
	t.Helper()
	target := p.Target
	p.Target = nil
	defer func() { p.Target = target }()
	p.View = `{"version":1,"state":[{"id":"all","when":true,"label":"Buffer"}],"step":[{"id":"all","when":true,"label":"Update buffer"}]}`
	var invariants []string
	for _, s := range p.Statements {
		if s.Kind == project.Invariant {
			invariants = append(invariants, s.Name)
		}
	}
	g := tlc.GraphResult{Module: p.Module, Config: tlc.Config{Specification: "Spec", Constants: p.Bounds, Invariants: invariants},
		Tool: tlc.GraphTool{Image: toolchain.JavaImage, JarSHA256: toolchain.TLCJarSHA256},
		Run:  tlc.Result{Outcome: tlc.Passed, Version: "TLC fixture", DistinctStates: 7, StatesGenerated: 13, Depth: 3}, StateCount: 7, StepCount: 12}
	g.Graph.Initial = []string{"0"}
	all := func(name string, holds bool) map[string]bool {
		row := map[string]bool{}
		for _, n := range invariants {
			row[n] = true
		}
		if name != "" {
			row[name] = holds
		}
		return row
	}
	matrix := map[string]map[string]bool{}
	for i, value := range []string{"<<>>", "<<m1>>", "<<m2>>", "<<m1, m1>>", "<<m1, m2>>", "<<m2, m1>>", "<<m2, m2>>"} {
		id := fmt.Sprint(i)
		g.Graph.States = append(g.Graph.States, tlc.GraphState{ID: id, Label: "buf = " + value, Values: map[string]string{"buf": value}})
		matrix[id] = all("", true)
	}
	for _, edge := range [][2]int{{0, 1}, {0, 2}, {1, 3}, {1, 4}, {2, 5}, {2, 6}} {
		g.Graph.Steps = append(g.Graph.Steps, tlc.GraphStep{From: fmt.Sprint(edge[0]), To: fmt.Sprint(edge[1]), Action: "Put"})
	}
	for _, edge := range [][2]int{{1, 0}, {2, 0}, {3, 1}, {4, 2}, {5, 1}, {6, 2}} {
		g.Graph.Steps = append(g.Graph.Steps, tlc.GraphStep{From: fmt.Sprint(edge[0]), To: fmt.Sprint(edge[1]), Action: "Take"})
	}
	source := statechart.Source{Module: p.Module, Config: tlc.Config{Specification: "Invariant_BuggySpec", Constants: p.Bounds, Invariants: invariants}, Tool: g.Tool, TLC: g.Run.Version}
	var checks []statechart.BugCheck
	var bugs []verify.Bug
	for _, s := range p.Statements {
		if s.Kind != project.Bug {
			continue
		}
		label := kebab992(s.Name)
		trace := &tlc.TraceFile{Module: p.Module, Check: "known bug " + label, TLC: g.Run.Version, Violated: s.Expect, States: []tlc.TraceState{
			{Index: 1, Action: "Initial predicate", TLA: map[string]string{"buf": "<<>>"}},
			{Index: 2, Action: "Put", TLA: map[string]string{"buf": "<<m1>>"}},
			{Index: 3, Action: "Put", TLA: map[string]string{"buf": "<<m1, m1>>"}},
			{Index: 4, Action: s.Name, TLA: map[string]string{"buf": "<<m1, m1, m1>>"}},
		}}
		checks = append(checks, statechart.BugCheck{Name: s.Name, Label: label, Caught: true, Outcome: string(tlc.Violated), Violated: s.Expect, Trace: trace,
			Source: source, Snapshot: statechart.BugSourceSnapshot(p.ModuleText, p.View, p.Includes),
			Invariants: []map[string]bool{all("", true), all("", true), all("", true), all(s.Expect, false)}, Planted: []int{4}})
		bugs = append(bugs, verify.Bug{Name: s.Name, Label: label, Says: s.Says, Expect: s.Expect, Caught: true, Outcome: string(tlc.Violated),
			Violated: s.Expect, Steps: 4, Counterexample: trace, CodeBehavior: s.CodeBehavior})
	}
	chart, err := statechart.Compute(t.Context(), statechart.Input{Graph: g, Lock: project.Lock{Bounds: p.Bounds, Statements: p.Statements}, Invariants: matrix, Bugs: checks}, []byte(p.View))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range chart.Report.BugPaths {
		if path.Status != "path" {
			t.Fatalf("fixture drew no path for %s: %s: %s", path.Name, path.Code, path.Message)
		}
	}
	if len(scope) > 0 {
		chart.Preview = scope[0]
	}
	p.Reader = &formalize.Reader{Version: 1, Chart: chart}
	sealComparisonReader(t, p)
	return bugs
}

var wordStart992 = regexp.MustCompile(`([a-z0-9])([A-Z])`)

// kebab992 is a bug's name as the gate labels its check.
func kebab992(name string) string {
	return strings.ToLower(wordStart992.ReplaceAllString(name, "$1-$2"))
}

// paths992Receipt is the model-only receipt the gate gives a checked draft.
func paths992Receipt(t *testing.T, p *formalize.Proposal, bugs []verify.Bug, scope statechart.Preview) *verify.Report {
	t.Helper()
	rr := &verify.Reader{Version: 1, Preview: scope, Chart: p.Reader.Chart, Inputs: verify.ReaderInputs{Module: p.Module, Model: draftDigest([]byte(p.ModuleText)), View: draftDigest([]byte(p.View)), Includes: map[string]string{}}}
	for name, source := range p.Includes {
		rr.Inputs.Includes[name] = draftDigest([]byte(source))
	}
	rr.Fingerprint = draftDigest(reader603JSON(t, struct {
		Reader verify.Reader `json:"reader"`
		Lock   project.Lock  `json:"lock"`
	}{*rr, project.Lock{Bounds: p.Bounds, Statements: p.Statements}}))
	r := &verify.Report{Project: p.Name, ModelOnly: true, Passed: true, Proposal: p.Hash, Bounds: p.Bounds, Reader: rr, Bugs: bugs,
		Toolchain: verify.Toolchain{TLC: "TLC fixture", JavaImage: toolchain.JavaImage, TLCJarSHA256: toolchain.TLCJarSHA256},
		Design:    verify.Design{Spec: "Spec", Passed: true, Outcome: "passed", DistinctStates: 7, StatesGenerated: 13, Invariants: p.Reader.Chart.Report.Source.Config.Invariants}}
	for _, s := range p.Statements {
		r.Pins = append(r.Pins, verify.Pin{Name: s.Name, Kind: s.Kind, Says: s.Says, Want: s.SHA256, Got: s.SHA256, Match: true})
		if s.Kind == project.Witness {
			r.Witnesses = append(r.Witnesses, verify.Witness{Name: s.Name, Says: s.Says, Reached: true})
		}
	}
	r.Fingerprint = verify.Fingerprint(*r)
	return r
}

// paths992Result is a checked draft of shape s for the request: a new
// project's, or, when the request names one, an amendment of it, compared
// with the ratified model, whose known-bug paths are checked too.
func paths992Result(t *testing.T, q formalize.Request, s shape992) *formalize.Result {
	t.Helper()
	p := paths992Draft(t, s, q.Current != nil)
	bugs := paths992Checked(t, p)
	if base := q.CheckContext().Baseline; base != nil {
		old := &formalize.Proposal{Draft: p.Draft, ModuleText: base.Model, Includes: base.Includes}
		old.Module, old.Bounds, old.Statements = base.Module, base.Lock.Bounds, base.Lock.Statements
		paths992Checked(t, old)
		if base.View == "" {
			base.View = old.View
		}
		base.Chart, base.Limitation = old.Reader.Chart, old.Reader.Limitation
		view := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(p.View)))
		c, err := statechart.Compare(*base, statechart.ComparisonSnapshot{Kind: "proposal", Name: "Proposal " + p.Hash + " with view " + view[:19], Module: p.Module,
			Model: p.ModuleText, Includes: p.Includes, View: p.View, Lock: project.Lock{Bounds: p.Bounds, Statements: p.Statements}, Chart: p.Reader.Chart})
		if err != nil {
			t.Fatal(err)
		}
		p.Reader.Comparison = c
		sealComparisonReader(t, p)
	}
	if q.Current != nil {
		if err := p.Amend(q.Current); err != nil {
			t.Fatal(err)
		}
	}
	authority := q.CheckContext()
	res := &formalize.Result{Proposal: p, Report: paths992Receipt(t, p, bugs, statechart.Preview{}), CheckContext: &authority}
	if q.Current != nil {
		res.Changes = formalize.Diff(q.Current, p)
	}
	if err := validateDraftResult(res); err != nil {
		t.Fatalf("fixture is not a complete checked result: %v", err)
	}
	return res
}

// paths992Amend ratifies the baseline of shape s in a rig's origin, then
// has the rig draft an amendment of it on the issue.
func paths992Amend(t *testing.T, s shape992, issue int) *rig {
	t.Helper()
	old := paths992Draft(t, s, false)
	paths992Checked(t, old)
	r := compact911Rig(t)
	dir, work := "examples/buffer", t.TempDir()
	git(t, work, "clone", "--quiet", r.origin, ".")
	if err := old.Write(filepath.Join(work, dir), "original", &project.Ratification{Issue: 571, By: "gitdek", Proposal: old.Hash}); err != nil {
		t.Fatal(err)
	}
	git(t, work, "add", "-A")
	git(t, work, "-c", "user.name=Seed", "-c", "user.email=seed@example.com", "commit", "--quiet", "-m", "seed a large model with known bugs")
	git(t, work, "push", "--quiet", "origin", "HEAD:main")
	r.f.Formalizer = reader603Formalizer{run: func(_ context.Context, q formalize.Request, _ string) (*formalize.Result, error) {
		return paths992Result(t, q, s), nil
	}}
	r.gh.open(issue, "gitdek", "Amend a large model", "Project: "+dir+"\n/invariant solve")
	r.poll()
	return r
}

// like975 is an amendment the size of #975's: dozens of statements added,
// changed and removed, the helpers removed with them, and known bugs on both
// sides of its comparison.
var like975 = shape992{kept: 12, retired: 30, fresh: 27, lines: 40, keptLines: 10, bugs: 10, freshBugs: 8}

// A large amendment publishes as one compact comment. Each known bug on
// each side of its comparison is one row, and no path is drawn or carries its
// provenance. Its TLA+ doesn't fit, so the old TLA+ of the statements and
// definitions it removes is left to the saved record, and only that: the
// line beside the link says so, the warning that asks for old and new text
// to be compared points to the record, and everything else stays.
func TestCompact992LargeAmendmentPublishesWithRows(t *testing.T) {
	r := paths992Amend(t, like975, 992)
	post := r.expect(992, KindProposal, LabelProposal)
	m, res, ref, _ := compact911Hydrate(t, r, 992, post.Comment.Body)
	link := compact911Link(t, post.Comment.Body, compact911DashboardURL, ref)
	body := reader603Visible(post.Comment.Body)
	p := res.Proposal
	changes := formalize.Diff(p.Target.Baseline, p)
	if len(post.Comment.Body) > maxComment || completeComment(composeAmendment(p, res.Report, changes, m, "\n\n[Complete saved draft and evidence]("+link+").\n", tlaInComment, nil), m) {
		t.Fatalf("the fixture isn't an amendment that fits only without some of its TLA+: published %d bytes", len(post.Comment.Body))
	}
	if !strings.Contains(body, "[Complete saved draft and evidence]("+link+"). The old TLA+ of the 30 statements and 6 definitions this removes is in that record, not in this comment."+
		" Each known-bug path is a row here, and complete in that record. The exact saved record retains") {
		t.Errorf("the line beside the link doesn't say what's in the record:\n%s", body)
	}
	baseline := strings.Index(body, "\nBaseline known-bug counterexamples:\n")
	if baseline < 0 || strings.Count(body, "| Known bug | Must break | TLC found broken | Caught | Path |") != 2 {
		t.Fatalf("each side's paths aren't a table of rows under its name:\n%s", body)
	}
	for name, sides := range map[string]int{"PutWhenFull": 2, "Overfill01": 2, "Overfill09": 2, "Spill01": 1, "Spill08": 1} {
		row := "\n| " + name + " | WithinCap | WithinCap | yes | 4 states, TLC's shortest safety counterexample |\n"
		if strings.Count(body, row) != sides || sides == 2 && strings.Count(body[baseline:], row) != 1 {
			t.Errorf("%s has no row on each side that has it", name)
		}
	}
	if n := strings.Count(body, "| WithinCap | WithinCap | yes |"); n != 28 {
		t.Errorf("%d rows; want one for each of the candidate's 18 known bugs and the baseline's 10", n)
	}
	for _, whole := range []string{"flowchart TD", "**Known-bug counterexample**", "Check configuration", "Original check", "Java image", "TLC jar SHA-256", "Expected rule"} {
		if strings.Contains(body, whole) {
			t.Errorf("a compact comment still writes a path whole: %q", whole)
		}
	}
	section := review911Changes.FindString(body)
	for _, shown := range []string{"**`Kept01`**, before:\n\n```tla\nKept01 == KeptHelper01(buf)\n```", "**`KeptHelper02`**, which statements above depend on, before:"} {
		if !strings.Contains(section, shown) {
			t.Errorf("what changes, in TLA+, lacks %q", shown)
		}
	}
	for _, left := range []string{"**`Retired01`**, removed:", "**`KeptHelper01`**", "Retired30 =="} {
		if strings.Contains(body, left) {
			t.Errorf("the comment still shows %q, which it says the record holds", left)
		}
	}
	if !strings.Contains(body, "**This changes the invariants `Kept01`") || !strings.Contains(body, "so compare their old and new text in the complete record.") || strings.Contains(body, "below") {
		t.Errorf("the warning doesn't point to the record for text the comment leaves to it:\n%s", body)
	}
	// Every statement's words stay, with the warnings and what TLC checked.
	for _, st := range append(slices.Clone(p.Statements), p.Target.Baseline.Lock.Statements...) {
		if !strings.Contains(body, tableLiteral(st.Says)) {
			t.Errorf("the comment lost what %s says", st.Name)
		}
	}
	for _, kept := range []string{"**This removes `Retired01`", "| `Retired30` | **removed** invariant |", "**Already checked**", "**Complete candidate statements:**", "/invariant ratify " + strings.TrimPrefix(p.Hash, "sha256:")[:hashChars]} {
		if !strings.Contains(body, kept) {
			t.Errorf("the comment lost %q", kept)
		}
	}
	// A complete comment keeps every path whole, on both sides.
	full := amendmentComment(p, res.Report, changes, Marker{Kind: KindProposal, Proposal: p})
	if strings.Count(full, "flowchart TD") != 28 || strings.Contains(full, "| Known bug |") || !strings.Contains(full, "**`Retired01`**, removed:") {
		t.Errorf("a complete amendment lost a complete path, or its TLA+")
	}
}

// One whose TLA+ doesn't fit even without what it removes leaves all of it
// to the record, and says so; nothing in it sends its reader below.
func TestCompact992AmendmentLeavesItsTLAToTheRecordInTurn(t *testing.T) {
	r := paths992Amend(t, shape992{kept: 12, retired: 4, fresh: 5, lines: 2, keptLines: 160, bugs: 4, freshBugs: 2}, 992)
	post := r.expect(992, KindProposal, LabelProposal)
	m, res, ref, _ := compact911Hydrate(t, r, 992, post.Comment.Body)
	link := compact911Link(t, post.Comment.Body, compact911DashboardURL, ref)
	body := reader603Visible(post.Comment.Body)
	p := res.Proposal
	changes := formalize.Diff(p.Target.Baseline, p)
	if completeComment(composeAmendment(p, res.Report, changes, m, "\n\n[Complete saved draft and evidence]("+link+").\n", tlaRemovedOut, nil), m) {
		t.Fatal("the fixture fits without only what it removes")
	}
	if !strings.Contains(body, "[Complete saved draft and evidence]("+link+"). What changes, in TLA+, is in that record, not in this comment."+
		" Each known-bug path is a row here, and complete in that record.") {
		t.Errorf("the line beside the link doesn't say all of the TLA+ is in the record:\n%s", body)
	}
	if strings.Contains(body, "```tla") || strings.Contains(body, "What changes, in TLA+</summary>") || strings.Contains(body, "below") ||
		!strings.Contains(body, "so compare their old and new text in the complete record.") {
		t.Errorf("a comment that leaves its TLA+ to the record shows some, or sends its reader below:\n%s", body)
	}
	if n := strings.Count(body, "| WithinCap | WithinCap | yes |"); n != 10 {
		t.Errorf("%d rows; want the candidate's 6 and the baseline's 4", n)
	}
}

// One that doesn't fit even with all of its TLA+ in the record is refused,
// and the refusal says what didn't fit: the limit, the comment's size
// against it, and its largest parts.
func TestCompact992RefusalNamesItsLimitSizeAndLargestParts(t *testing.T) {
	says := strings.Repeat(" Every message keeps the order it arrived in.", 16)
	post := paths992Amend(t, shape992{kept: 12, retired: 4, fresh: 30, lines: 2, keptLines: 2, bugs: 4, freshBugs: 2, says: says}, 992).expect(992, KindStuck, LabelHumanReview)
	body := reader603Visible(post.Comment.Body)
	refusal := regexp.MustCompile(`> The indispensable decision text and complete charts still exceed the comment or expanded marker size limit\. ` +
		`The compact comment is ([0-9,]+) bytes, over the comment limit of 60,000 bytes by ([0-9,]+), even with what changes, in TLA\+, left to the saved record\. ` +
		`Its largest parts are ([^.]+)\. Nothing actionable was published; the full saved record is retained\.\n`).FindStringSubmatch(body)
	if refusal == nil {
		t.Fatalf("the refusal doesn't say what didn't fit:\n%s", body)
	}
	number := func(s string) int {
		n, err := strconv.Atoi(strings.ReplaceAll(s, ",", ""))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	size, over := number(refusal[1]), number(refusal[2])
	if size <= maxComment || size-maxComment != over {
		t.Errorf("a refusal of a %d-byte comment says it's over by %d", size, over)
	}
	parts := strings.Split(refusal[3], "; ")
	previous := size
	for i, part := range parts {
		name, bytes, ok := strings.Cut(part, ", ")
		if !ok || !strings.HasSuffix(bytes, " bytes") || number(strings.TrimSuffix(bytes, " bytes")) > previous {
			t.Errorf("part %d isn't a name and a size no larger than the one before it: %q", i, part)
			continue
		}
		previous = number(strings.TrimSuffix(bytes, " bytes"))
		if i == 0 && name != "the statement changes" {
			t.Errorf("the largest part is %q; this comment's is what its statements say, in its table of changes", name)
		}
	}
	if len(parts) != 3 {
		t.Errorf("a refusal names %d parts; want its three largest", len(parts))
	}
}

// A compact proposal, and a compact question whose alternatives were
// checked, give each of their known-bug paths a row too, and their link says
// each one is complete in the saved record.
func TestCompact992ProposalAndQuestionRows(t *testing.T) {
	many := shape992{kept: 12, retired: 30, lines: 40, bugs: 16, freshBugs: 4}
	for _, c := range []struct {
		name, kind, label, says string
		rows                    int
		form                    func() Formalizer
	}{
		{"proposal", KindProposal, LabelProposal, " The statements' TLA+ is in that record, not in this comment.", 16, func() Formalizer {
			return reader603Formalizer{run: func(_ context.Context, q formalize.Request, _ string) (*formalize.Result, error) {
				return paths992Result(t, q, many), nil
			}}
		}},
		{"question", KindForks, LabelAsking, " Each alternative's statements are in that record in TLA+, not in this comment.", 36, func() Formalizer {
			return reader603Formalizer{run: func(_ context.Context, q formalize.Request, _ string) (*formalize.Result, error) {
				return &formalize.Result{Proposal: &formalize.Proposal{Draft: formalize.Draft{Forks: paths992Forks(t, many, q.CheckContext().Choices)}}}, nil
			}}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := compact911Rig(t)
			r.f.Formalizer = c.form()
			r.gh.open(992, "gitdek", "Show known bugs in rows", "/invariant solve")
			r.poll()
			post := r.expect(992, c.kind, c.label)
			_, _, ref, _ := compact911Hydrate(t, r, 992, post.Comment.Body)
			link := compact911Link(t, post.Comment.Body, compact911DashboardURL, ref)
			body := reader603Visible(post.Comment.Body)
			if !strings.Contains(body, "[Complete saved draft and evidence]("+link+")."+c.says+" Each known-bug path is a row here, and complete in that record. The exact saved record retains") {
				t.Errorf("the line beside the link doesn't say each path is complete in the record:\n%s", body)
			}
			if n := strings.Count(body, "| WithinCap | WithinCap | yes | 4 states, TLC's shortest safety counterexample |"); n != c.rows {
				t.Errorf("%d rows; want %d, one for each known bug", n, c.rows)
			}
			for _, whole := range []string{"flowchart TD", "**Known-bug counterexample**", "Check configuration", "Original check", "Java image"} {
				if strings.Contains(body, whole) {
					t.Errorf("a compact %s still writes a path whole: %q", c.name, whole)
				}
			}
		})
	}
}

// paths992Forks asks one question of two checked alternatives of shape s:
// the model as it is, and as amended.
func paths992Forks(t *testing.T, s shape992, choices map[string]string) []formalize.Fork {
	t.Helper()
	forks := []formalize.Fork{{ID: "F1", Question: "How far past its capacity may the buffer go?", Options: []formalize.Option{
		{ID: "a", Says: "As far as each rule says now."}, {ID: "b", Says: "One further for each rule."}}}}
	for i := range forks {
		f := &forks[i]
		for j := range f.Options {
			o := &f.Options[j]
			m := paths992Draft(t, s, j == 1)
			scope := statechart.Preview{Fork: f.ID, Option: o.ID, Choices: choices}
			bugs := paths992Checked(t, m, scope)
			v := &formalize.Preview{Fork: f.ID, Option: o.ID, Choices: choices, Model: m, Receipt: paths992Receipt(t, m, bugs, scope)}
			o.Preview = v
			var err error
			if v.Fingerprint, err = f.PreviewFingerprint(*o); err != nil {
				t.Fatal(err)
			}
			if err := f.ValidatePreview(*o); err != nil {
				t.Fatal(err)
			}
		}
	}
	return forks
}

// A refusal names the limit a comment exceeds. One with no TLA+ left to the
// record says nothing of it, one whose marker can't be read back says how
// far it expands, and either is still errCompactSize.
func TestCompact992RefusalSaysWhichLimit(t *testing.T) {
	err := compactRefusal(strings.Repeat("x", maxComment+1), Marker{Kind: KindProposal, ProposalRef: review911Reference}, "", nil)
	if want := "The indispensable decision text and complete charts still exceed the comment or expanded marker size limit. " +
		"The compact comment is 60,001 bytes, over the comment limit of 60,000 bytes by 1. Nothing actionable was published; the full saved record is retained."; !errors.Is(err, errCompactSize) || err.Error() != want {
		t.Errorf("refusal = %v\nwant %s", err, want)
	}
	marker := Marker{Kind: KindForks, Answers: []formalize.Answer{{Fork: "F1", Says: strings.Repeat("x", maxMarker)}}}
	err = compactRefusal("short", marker, "", nil)
	if !errors.Is(err, errCompactSize) || strings.Contains(err.Error(), "The compact comment is") ||
		!regexp.MustCompile(`limit\. Its marker expands to 4,194,[0-9]{3} bytes, against the expanded marker limit of 4,194,304 bytes, and can't be read back\. Nothing actionable`).MatchString(err.Error()) {
		t.Errorf("a marker refusal doesn't say how far the marker expands: %v", err)
	}
	// What an amendment leaves to the record is counted as it is.
	ch := &formalize.Changes{Statements: []formalize.Change{{Name: "Gone", How: formalize.Removed}}, Definitions: []formalize.Definition{{Name: "Helper", OldText: "Helper == TRUE"}, {Name: "Kept", OldText: "Kept == 1", NewText: "Kept == 2"}}}
	if got := tlaLeft(ch, tlaRemovedOut); got != "the old TLA+ of the 1 statement and 1 definition this removes" {
		t.Errorf("tlaLeft = %q", got)
	}
	ch.Statements = nil
	if got := tlaLeft(ch, tlaRemovedOut); got != "the old TLA+ of the 1 definition this removes" {
		t.Errorf("tlaLeft = %q", got)
	}
	if amendmentTLA(ch, tlaRemovedOut) == amendmentTLA(ch, tlaInComment) || !strings.Contains(amendmentTLA(ch, tlaRemovedOut), "Kept == 2") || amendmentTLA(ch, tlaAllOut) != "" {
		t.Error("each step doesn't leave out what it says")
	}
}

// The line beside the link says each known-bug path is a row, and complete
// in the record, whenever the comment shows a row: for a chart's paths, a
// limitation's, or either side's of a comparison, drawn or limited. #975's
// comparison had both sides limited and drew neither.
func TestCompact992ReaderHasBugPathsOnEverySide(t *testing.T) {
	paths := []statechart.BugPath{{BugCheck: statechart.BugCheck{Name: "Bad"}}}
	drawn := &statechart.Result{}
	drawn.Report.BugPaths = paths
	limited := &statechart.Limitation{BugPaths: paths}
	for name, r := range map[string]*formalize.Reader{
		"chart":             {Chart: drawn},
		"limitation":        {Limitation: limited},
		"baseline drawn":    {Comparison: &statechart.Comparison{Baseline: statechart.ComparisonSnapshot{Chart: drawn}}},
		"baseline limited":  {Comparison: &statechart.Comparison{Baseline: statechart.ComparisonSnapshot{Limitation: limited}}},
		"candidate drawn":   {Comparison: &statechart.Comparison{Candidate: statechart.ComparisonSnapshot{Chart: drawn}}},
		"candidate limited": {Comparison: &statechart.Comparison{Candidate: statechart.ComparisonSnapshot{Limitation: limited}}},
	} {
		if !readerHasBugPaths(r) {
			t.Errorf("%s: a reader whose comment shows a known-bug row says it has none", name)
		}
	}
	for name, r := range map[string]*formalize.Reader{
		"no reader":  nil,
		"no paths":   {Chart: &statechart.Result{}, Limitation: &statechart.Limitation{}},
		"comparison": {Comparison: &statechart.Comparison{Baseline: statechart.ComparisonSnapshot{Chart: &statechart.Result{}}, Candidate: statechart.ComparisonSnapshot{Limitation: &statechart.Limitation{}}}},
	} {
		if readerHasBugPaths(r) {
			t.Errorf("%s: a reader with no known-bug path says it has one", name)
		}
	}
}

// A warning that asks for old and new text to be compared points below only
// to text the comment shows. Once the old TLA+ of what an amendment removes
// is left to the record, an invariant's or a property's own before and after
// are still below, unless it depends on a definition the amendment removes;
// once all of it is, none is.
func TestCompact992WarningsPointBelowOnlyToWhatIsThere(t *testing.T) {
	p, _ := review911Amendment(t, func(*formalize.Proposal) {})
	m := Marker{Kind: KindProposal, Proposal: p, ProposalRef: review911Reference}
	statement := func(name, kind string) *project.Statement {
		return &project.Statement{Name: name, Kind: kind, Says: name + " holds."}
	}
	changed := func(name, kind string, through ...string) formalize.Change {
		return formalize.Change{Name: name, How: formalize.Changed, Old: statement(name, kind), New: statement(name, kind),
			OldText: name + " == x < 1", NewText: name + " == x < 2", Through: through}
	}
	gone := formalize.Change{Name: "Gone", How: formalize.Removed, Old: statement("Gone", project.Invariant), OldText: "Gone == TRUE"}
	helpers := []formalize.Definition{{Name: "Kept", OldText: "Kept == 1", NewText: "Kept == 2"}, {Name: "Dropped", OldText: "Dropped == 1"}}
	for _, c := range []struct {
		name   string
		change formalize.Change
		step   recordTLA
		want   string
	}{
		{"invariant, removed out", changed("Own", project.Invariant), tlaRemovedOut, "**This changes the invariant `Own`.** A changed invariant can promise less than before, so compare its old and new text below."},
		{"invariant through a changed definition, removed out", changed("Own", project.Invariant, "Kept"), tlaRemovedOut, "so compare its old and new text below."},
		{"invariant through a removed definition, removed out", changed("Own", project.Invariant, "Dropped"), tlaRemovedOut, "so compare its old and new text in the complete record."},
		{"invariant, all out", changed("Own", project.Invariant), tlaAllOut, "so compare its old and new text in the complete record."},
		{"property, removed out", changed("Live", project.Property), tlaRemovedOut, "**This changes the property `Live`.** A changed property can promise less than before, so compare its old and new text below."},
		{"property through a removed definition, removed out", changed("Live", project.Property, "Dropped"), tlaRemovedOut, "so compare its old and new text in the complete record."},
		{"property, all out", changed("Live", project.Property), tlaAllOut, "so compare its old and new text in the complete record."},
	} {
		t.Run(c.name, func(t *testing.T) {
			ch := &formalize.Changes{Statements: []formalize.Change{c.change, gone}, Definitions: helpers}
			if body := reader603Visible(composeAmendment(p, nil, ch, m, review911Evidence, c.step, nil)); !strings.Contains(body, c.want) {
				t.Errorf("the warning doesn't say %q:\n%s", c.want, body)
			}
		})
	}
}
