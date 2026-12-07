package dashboard

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// slot958Card is a live card as the page reads it.
type slot958Card struct {
	Repo  string     `json:"repo"`
	Issue int        `json:"issue"`
	Title string     `json:"title"`
	Since *time.Time `json:"since"`
	Turn  *time.Time `json:"turn"`
	Waits *time.Time `json:"waits"`
	Last  *time.Time `json:"last"`
	Run   string     `json:"run"`
	Slot  *struct {
		Since  time.Time `json:"since"`
		HeldBy []Holder  `json:"heldBy"`
	} `json:"slot"`
}

// slot958Snapshot is the header and the watcher, as the page reads them.
type slot958Snapshot struct {
	Now struct {
		Headline  string `json:"headline"`
		Running   int    `json:"running"`
		Waiting   int    `json:"waiting"`
		SlotWaits int    `json:"slotWaits"`
	} `json:"now"`
	Repos []struct {
		Factory struct {
			Waiting   []int `json:"waiting"`
			SlotWaits []int `json:"slotWaits"`
		} `json:"factory"`
	} `json:"repos"`
}

// slot958At is when the fixture's first step began, an hour and a half
// before now, so the page's own clock reads its times as recent.
func slot958At() time.Time { return time.Now().UTC().Add(-90 * time.Minute).Truncate(time.Second) }

// slot958Watcher writes a running watcher's status as Invariant's stood on 19
// November 2026 at 14:44Z, and its runs' transcripts: #944's build holds
// Codex's turn, #945's draft has a slot and waits for that turn, and with
// -parallel at 2, #933, #934 and #947 wait for a slot that #944 and #945
// hold. With record false, the watcher is one built before #958, which
// records nothing of those waits.
func slot958Watcher(t *testing.T, work string, at time.Time, pid int, record bool) {
	t.Helper()
	const repo = "gitdek/invariant"
	build := Step{Issue: 944, Doing: "building", Since: at, Agent: "codex", Run: "build-944"}
	draft := Step{Issue: 945, Doing: "formalizing", Since: at.Add(time.Minute), Agent: "codex", Run: "formalize-945"}
	steps := []Step{build, draft}
	for i, n := range []int{933, 934, 947} {
		s := Step{Issue: n, Doing: "formalizing", Since: at.Add(time.Duration(2+i) * time.Minute)}
		if record {
			s.Slot = &SlotWait{Since: s.Since.Add(10 * time.Second), Holders: []int{944, 945}}
		}
		steps = append(steps, s)
	}
	st := Status{PID: pid, Repo: repo, Login: bot948.Login, Started: at, Heartbeat: at, Every: 30, Limit: 9000}
	st.Update(steps, at)
	if err := WriteStatus(StatusPath(work, repo), st); err != nil {
		t.Fatal(err)
	}
	write := func(s Step, text string) {
		t.Helper()
		path := filepath.Join(stepDir(work, repo, s), "transcript.jsonl")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	stamp := func(d time.Duration) string { return at.Add(d).Format(time.RFC3339Nano) }
	write(build, `{"timestamp":"`+stamp(10*time.Second)+`","type":"invariant.workspace","cwd":"/nowhere"}`+"\n"+
		`{"timestamp":"`+stamp(11*time.Second)+`","type":"turn.started"}`+"\n")
	write(draft, "")
}

func slot958Server(work string) *Server {
	return &Server{Work: work, Works: []string{work}, Branch: "main", Repos: []*Repo{{Name: "gitdek/invariant", FactoryLogin: bot948.Login}}}
}

// slot958Read is the snapshot's header and watcher, and the live cards by
// issue, with the raw JSON of both.
func slot958Read(t *testing.T, s *Server, now time.Time) (slot958Snapshot, []slot958Card, string, string) {
	t.Helper()
	snap, err := json.Marshal(s.assemble(now))
	if err != nil {
		t.Fatal(err)
	}
	var n slot958Snapshot
	if err := json.Unmarshal(snap, &n); err != nil {
		t.Fatal(err)
	}
	live, err := s.LiveJSON(now)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Steps []slot958Card `json:"steps"`
	}
	if err := json.Unmarshal(live, &body); err != nil {
		t.Fatal(err)
	}
	return n, body.Steps, string(snap), string(live)
}

func slot958Issues(cards []slot958Card) []int {
	var out []int
	for _, c := range cards {
		out = append(out, c.Issue)
	}
	return out
}

// A step the watcher records as waiting for one of its agent slots isn't
// running (#958). The header counts it apart from the steps running and
// those waiting for Codex's turn, and names it. Its card says it waits for
// a slot and which steps hold the slots, with no clock: no turn, no
// activity, and its step's start kept as the live JSON's since. The cards
// come running first, then the runs waiting for Codex's turn, then the
// steps waiting for a slot, longest-waiting first.
func TestAStepWaitingForASlotIsCountedApart958(t *testing.T) {
	work, at := t.TempDir(), slot958At()
	slot958Watcher(t, work, at, os.Getpid(), true)
	n, cards, _, _ := slot958Read(t, slot958Server(work), at.Add(90*time.Minute))

	want := "Building #944 · waiting for Codex's turn on #945 · waiting for a slot on #933, #934 and #947"
	if n.Now.Headline != want || n.Now.Running != 1 || n.Now.Waiting != 1 || n.Now.SlotWaits != 3 {
		t.Errorf("the header says %q, with %d running, %d waiting their turn and %d waiting for a slot; want %q, with 1, 1 and 3",
			n.Now.Headline, n.Now.Running, n.Now.Waiting, n.Now.SlotWaits, want)
	}
	if f := n.Repos[0].Factory; !reflect.DeepEqual(f.SlotWaits, []int{933, 934, 947}) || !reflect.DeepEqual(f.Waiting, []int{945}) {
		t.Errorf("the watcher's steps that wait are %v for their turn and %v for a slot; want [945] and [933 934 947]", f.Waiting, f.SlotWaits)
	}

	if got := slot958Issues(cards); !reflect.DeepEqual(got, []int{944, 945, 933, 934, 947}) {
		t.Fatalf("the cards are %v; want #944's build, #945's draft waiting its turn, then the three waiting for a slot", got)
	}
	holders := []Holder{{Repo: "gitdek/invariant", Issue: 944, Doing: "building"}, {Repo: "gitdek/invariant", Issue: 945, Doing: "formalizing"}}
	for i, c := range cards[2:] {
		since := at.Add(time.Duration(2+i) * time.Minute)
		if c.Slot == nil || !c.Slot.Since.Equal(since.Add(10*time.Second)) || !reflect.DeepEqual(c.Slot.HeldBy, holders) {
			t.Errorf("#%d's card waits %+v; want for a slot since %s, held by #944's build and #945's draft", c.Issue, c.Slot, since.Add(10*time.Second))
		}
		if c.Title != "Waiting to draft" || c.Turn != nil || c.Waits != nil || c.Last != nil || c.Run != "" || c.Since == nil || !c.Since.Equal(since) {
			t.Errorf("#%d's card reads %+v; want it headed as waiting to draft, with no turn, activity or run, and its step's start", c.Issue, c)
		}
	}
	if c := cards[1]; c.Waits == nil || c.Slot != nil {
		t.Errorf("#945's card reads %+v; want it waiting for Codex's turn, holding its slot", c)
	}
	if c := cards[0]; c.Waits != nil || c.Slot != nil || c.Turn == nil {
		t.Errorf("#944's card reads %+v; want it running, timed from its turn", c)
	}
}

// A dashboard reading a watcher built before #958, which records nothing of
// a step's wait for a slot, shows what it showed before: such a step is
// counted among the steps running, as #158's plan has it, and has no card,
// and neither JSON says anything of slots.
func TestAWatcherThatRecordsNoSlotWaitsReadsAsBefore958(t *testing.T) {
	work, at := t.TempDir(), slot958At()
	slot958Watcher(t, work, at, os.Getpid(), false)
	n, cards, snap, live := slot958Read(t, slot958Server(work), at.Add(90*time.Minute))

	want := "Building #944 · drafting #933, #934 and #947 · waiting for Codex's turn on #945"
	if n.Now.Headline != want || n.Now.Running != 4 || n.Now.Waiting != 1 || n.Now.SlotWaits != 0 {
		t.Errorf("the header says %q, with %d running, %d waiting their turn and %d waiting for a slot; want %q, with 4, 1 and none",
			n.Now.Headline, n.Now.Running, n.Now.Waiting, n.Now.SlotWaits, want)
	}
	if got := slot958Issues(cards); !reflect.DeepEqual(got, []int{944, 945}) {
		t.Errorf("the cards are %v; want only #944's and #945's, whose runs are named", got)
	}
	for what, body := range map[string]string{"snapshot": snap, "live JSON": live} {
		if strings.Contains(body, `"slotWaits"`) || strings.Contains(body, `"slot"`) {
			t.Errorf("the %s speaks of slots for a watcher that records none", what)
		}
	}
}

// A record of a wait for a slot that no longer says what's so is never
// shown (#958). A step that names its run has started, whatever else it
// says, and reads as running, from its run. A holder the watcher's steps
// don't list is left out. And a watcher that stopped or crashed, whose PID
// no longer runs, has no steps on the page at all, whatever its status
// still records.
func TestAStaleSlotRecordIsNotShown958(t *testing.T) {
	work, at := t.TempDir(), slot958At()
	const repo = "gitdek/invariant"
	started := Step{Issue: 950, Doing: "building", Since: at, Agent: "codex", Run: "build-950",
		Slot: &SlotWait{Since: at, Holders: []int{944}}}
	waits := Step{Issue: 951, Doing: "formalizing", Since: at.Add(time.Minute),
		Slot: &SlotWait{Since: at.Add(time.Minute), Holders: []int{950, 999}}}
	st := Status{PID: os.Getpid(), Repo: repo, Login: bot948.Login, Started: at, Heartbeat: at, Every: 30, Limit: 9000}
	st.Update([]Step{started, waits}, at)
	if err := WriteStatus(StatusPath(work, repo), st); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(stepDir(work, repo, started), "transcript.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"timestamp":"`+at.Add(time.Second).Format(time.RFC3339Nano)+`","type":"invariant.workspace","cwd":"/nowhere"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	n, cards, _, _ := slot958Read(t, slot958Server(work), at.Add(90*time.Minute))
	if n.Now.Running != 1 || n.Now.SlotWaits != 1 || !reflect.DeepEqual(n.Repos[0].Factory.SlotWaits, []int{951}) {
		t.Errorf("the header counts %d running and %d waiting for a slot, %v; want #950, whose run is named, running, and #951 waiting",
			n.Now.Running, n.Now.SlotWaits, n.Repos[0].Factory.SlotWaits)
	}
	if got := slot958Issues(cards); !reflect.DeepEqual(got, []int{950, 951}) {
		t.Fatalf("the cards are %v; want #950's and #951's", got)
	}
	if c := cards[0]; c.Slot != nil || c.Run != "build-950" || c.Title != "Building" {
		t.Errorf("#950's card reads %+v; want it building, from its run, waiting for no slot", c)
	}
	if c := cards[1]; c.Slot == nil || !reflect.DeepEqual(c.Slot.HeldBy, []Holder{{Repo: repo, Issue: 950, Doing: "building"}}) {
		t.Errorf("#951's card waits %+v; want it held by #950's build alone, leaving out #999, which the watcher doesn't list", c.Slot)
	}

	// The watcher is gone, and its status stays as it last wrote it.
	gone := t.TempDir()
	slot958Watcher(t, gone, at, 0, true)
	n, cards, _, live := slot958Read(t, slot958Server(gone), at.Add(90*time.Minute))
	if n.Now.Running != 0 || n.Now.SlotWaits != 0 || len(cards) != 0 || strings.Contains(live, `"slot"`) {
		t.Errorf("a watcher that's gone shows %d running, %d waiting for a slot and cards %v; want none of its steps", n.Now.Running, n.Now.SlotWaits, slot958Issues(cards))
	}
}

// The watcher's status file keeps a step's wait for a slot as the watcher
// wrote it, through each later write of its steps, until a write leaves it
// out (#958).
func TestTheStatusKeepsASlotWait958(t *testing.T) {
	at := time.Date(2026, 11, 19, 14, 44, 0, 0, time.UTC)
	path := StatusPath(t.TempDir(), "gitdek/invariant")
	wait := &SlotWait{Since: at.Add(time.Minute), Holders: []int{944, 945}}
	st := Status{PID: os.Getpid(), Repo: "gitdek/invariant", Started: at}
	st.Update([]Step{{Issue: 944, Doing: "building", Since: at, Agent: "codex", Run: "build-944"}, {Issue: 933, Doing: "formalizing", Since: at, Slot: wait}}, at)
	if err := WriteStatus(path, st); err != nil {
		t.Fatal(err)
	}
	read, err := ReadStatus(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := read.Steps[1].Slot; got == nil || !got.Since.Equal(wait.Since) || !reflect.DeepEqual(got.Holders, wait.Holders) || read.Steps[0].Slot != nil {
		t.Errorf("the status reads back %+v; want #933 waiting since %s for #944's and #945's slots, and #944 waiting for none", read.Steps, wait.Since)
	}
	read.Update([]Step{{Issue: 944, Doing: "building", Since: at, Agent: "codex", Run: "build-944"}, {Issue: 933, Doing: "formalizing", Since: at}}, at.Add(time.Minute))
	if err := WriteStatus(path, read); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"slot"`) {
		t.Errorf("the status still records a wait after a write that left it out: %s", b)
	}
}
