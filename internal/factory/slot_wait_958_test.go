package factory

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/gitdek/invariant/internal/github"
)

// slot958Hub reads each issue as open until the test closes it. Waiting for
// an agent slot reads nothing else.
type slot958Hub struct {
	GitHub
	mu     sync.Mutex
	closed map[int]bool
}

func (h *slot958Hub) Issue(_ context.Context, n int) (github.Issue, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	state := "open"
	if h.closed[n] {
		state = "closed"
	}
	return github.Issue{Number: n, State: state}, nil
}

func (h *slot958Hub) shut(n int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed[n] = true
}

// slot958Heard is every list of steps Activity heard, as the watcher writes
// each to its status file. It checks, as it hears them, that no step both
// names its run and waits for a slot, and that no step waiting for a slot is
// named among the holders, since the factory changes both under one lock.
type slot958Heard struct {
	t     *testing.T
	mu    sync.Mutex
	lists [][]Step
}

func (h *slot958Heard) hear(steps []Step) {
	h.mu.Lock()
	defer h.mu.Unlock()
	waiting := map[int]bool{}
	for _, s := range steps {
		if s.Slot != nil {
			waiting[s.Issue] = true
		}
	}
	for _, s := range steps {
		if s.Slot == nil {
			continue
		}
		if s.Run != "" {
			h.t.Errorf("#%d names its run %s and waits for a slot", s.Issue, s.Run)
		}
		for _, n := range s.Slot.Holders {
			if waiting[n] {
				h.t.Errorf("#%d waits for a slot that #%d holds, while #%d waits too: %+v", s.Issue, n, n, steps)
			}
		}
	}
	h.lists = append(h.lists, steps)
}

func (h *slot958Heard) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.lists)
}

// last is the step on issue n as Activity last heard it.
func (h *slot958Heard) last(n int) (Step, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.lists) == 0 {
		return Step{}, false
	}
	return slot958Find(h.lists[len(h.lists)-1], n)
}

func slot958Find(steps []Step, n int) (Step, bool) {
	for _, s := range steps {
		if s.Issue == n {
			return s, true
		}
	}
	return Step{}, false
}

// slot958Step is the step on issue n as the factory lists it now.
func slot958Step(f *Factory, n int) Step {
	s, _ := slot958Find(f.Steps(), n)
	return s
}

type slot958Taken struct {
	release func()
	err     error
}

// slot958Wait has the step on issue n ask for an agent slot, as its draft
// or build does, and says how that ended.
func slot958Wait(ctx context.Context, f *Factory, n int) <-chan slot958Taken {
	done := make(chan slot958Taken, 1)
	go func() {
		release, err := f.agentSlot(ctx, n)
		done <- slot958Taken{release, err}
	}()
	return done
}

func slot958Ended(t *testing.T, what string, done <-chan slot958Taken) slot958Taken {
	t.Helper()
	select {
	case taken := <-done:
		return taken
	case <-time.After(slots455Deadline):
		t.Fatalf("%s didn't end", what)
		return slot958Taken{}
	}
}

func slot958Waits(t *testing.T, f *Factory, n int, since time.Time, holders ...int) {
	t.Helper()
	slots455Soon(t, "the record of the wait", func() bool { return slot958Step(f, n).Slot != nil })
	s := slot958Step(f, n)
	if !s.Slot.Since.Equal(since) || !slices.Equal(s.Slot.Holders, holders) || s.Run != "" {
		t.Errorf("#%d's wait is recorded as %+v, with run %q; want since %s, held by %v, with no run", n, *s.Slot, s.Run, since, holders)
	}
}

// A step that finds every agent slot held records that it waits, from when
// it began to and whose operations hold the slots, in the steps the watcher
// writes to its status (#958). The record goes in the same change of the
// steps that gives the step its slot, before its run starts, and as soon as
// a wait ends without one: by cancellation, by its issue closing, or by
// draining. A step that finds a slot free records nothing, and Activity
// hears nothing more of it.
func TestAStepWaitingForAnAgentSlotIsRecorded958(t *testing.T) {
	at := time.Date(2026, 11, 19, 14, 44, 0, 0, time.UTC)
	var clock sync.Mutex
	now := at
	tick := func() time.Time {
		clock.Lock()
		defer clock.Unlock()
		now = now.Add(time.Minute)
		return now
	}
	hub := &slot958Hub{closed: map[int]bool{}}
	f := &Factory{Parallel: 1, GitHub: hub, recheck: 5 * time.Millisecond, Now: func() time.Time {
		clock.Lock()
		defer clock.Unlock()
		return now
	}}
	heard := &slot958Heard{t: t}
	f.Activity = heard.hear
	ctx := context.Background()
	for _, n := range []int{944, 933, 934, 935, 947} {
		if started, err := f.start(ctx, n, 0); err != nil || !started {
			t.Fatalf("#%d's step didn't start: %v", n, err)
		}
		doing := "formalizing"
		if n == 944 {
			doing = "building"
		}
		f.doing(n, doing)
	}

	// #944's build finds the slot free, and records nothing of it.
	before := heard.count()
	release944, err := f.agentSlot(ctx, 944)
	if err != nil {
		t.Fatal(err)
	}
	if s := slot958Step(f, 944); s.Slot != nil || heard.count() != before {
		t.Errorf("a step that found its slot free records %+v, and Activity heard %d more lists; want nothing", s.Slot, heard.count()-before)
	}

	// #933's, #934's and #947's drafts find it held, and each records when it
	// began to wait and that #944 holds it. Activity hears each record.
	waits933 := tick()
	done933 := slot958Wait(ctx, f, 933)
	slot958Waits(t, f, 933, waits933, 944)
	if s, ok := heard.last(933); !ok || s.Slot == nil || !s.Slot.Since.Equal(waits933) || !slices.Equal(s.Slot.Holders, []int{944}) {
		t.Errorf("Activity last heard #933 as %+v; want it waiting since %s for #944's slot", s, waits933)
	}
	waits934 := tick()
	done934 := slot958Wait(ctx, f, 934)
	slot958Waits(t, f, 934, waits934, 944)
	waits947 := tick()
	ctx947, cancel947 := context.WithCancel(ctx)
	defer cancel947()
	done947 := slot958Wait(ctx947, f, 947)
	slot958Waits(t, f, 947, waits947, 944)

	// #947's wait is called off: its record goes before its step learns so,
	// and the step, which hasn't ended, says nothing of a slot.
	cancel947()
	if taken := slot958Ended(t, "#947's wait", done947); taken.err != context.Canceled {
		t.Fatalf("#947's wait ended with %v; want it called off", taken.err)
	}
	if s := slot958Step(f, 947); s.Issue != 947 || s.Slot != nil {
		t.Errorf("#947's step reads %+v once its wait was called off; want it there, waiting for no slot", s)
	}
	if s, ok := heard.last(947); !ok || s.Slot != nil {
		t.Errorf("Activity last heard #947 as %+v; want it waiting for no slot", s)
	}

	// #934's issue closes while it waits: it stops waiting, and its record
	// goes.
	hub.shut(934)
	if taken := slot958Ended(t, "#934's wait", done934); taken.err != errIssueClosed {
		t.Fatalf("#934's wait ended with %v; want its issue closed", taken.err)
	}
	if s := slot958Step(f, 934); s.Slot != nil {
		t.Errorf("#934's step reads %+v once its issue closed; want it waiting for no slot", s)
	}

	// #935's draft waits beside #933's. #944's build gives its slot back, and
	// one of them takes it: its record goes in the change that names it
	// among the holders the other waits on, and the other's start stays.
	waits935 := tick()
	done935 := slot958Wait(ctx, f, 935)
	slot958Waits(t, f, 935, waits935, 944)
	release944()
	var taker, other int
	var release func()
	select {
	case taken := <-done933:
		taker, other, release, err = 933, 935, taken.release, taken.err
		done933 = nil
	case taken := <-done935:
		taker, other, release, err = 935, 933, taken.release, taken.err
		done935 = nil
	case <-time.After(slots455Deadline):
		t.Fatal("neither waiting draft took the slot #944's build gave back")
	}
	if err != nil {
		t.Fatalf("#%d took the slot with %v", taker, err)
	}
	since := map[int]time.Time{933: waits933, 935: waits935}
	slot958Waits(t, f, other, since[other], taker)
	if s := slot958Step(f, taker); s.Slot != nil || s.Run != "" {
		t.Errorf("#%d holds the slot and reads %+v; want it waiting for none, with no run yet", taker, s)
	}
	heard.mu.Lock()
	cleared := -1
	for i, steps := range heard.lists {
		s, _ := slot958Find(steps, taker)
		if s.Slot == nil && i > 0 {
			if was, _ := slot958Find(heard.lists[i-1], taker); was.Slot != nil {
				cleared = i
			}
		}
	}
	if cleared < 0 {
		t.Errorf("Activity never heard #%d stop waiting", taker)
	} else if o, _ := slot958Find(heard.lists[cleared], other); o.Slot == nil || !slices.Contains(o.Slot.Holders, taker) {
		t.Errorf("when #%d stopped waiting, #%d's record was %+v; want it to name #%d among the holders in that same change", taker, other, o.Slot, taker)
	}
	heard.mu.Unlock()

	// Its run starts, and the step names its run, waiting for nothing.
	f.runsAgent(taker, "codex", "/work/issue-958/formalize-1")
	if s := slot958Step(f, taker); s.Run != "formalize-1" || s.Slot != nil {
		t.Errorf("#%d's run started and its step reads %+v; want its run, and no wait", taker, s)
	}

	// Draining ends the other's wait, and its record with it.
	f.Drain()
	waited := done933
	if waited == nil {
		waited = done935
	}
	if taken := slot958Ended(t, "the other draft's wait", waited); taken.err != errDraining {
		t.Fatalf("#%d's wait ended with %v; want the watcher draining", other, taken.err)
	}
	if s := slot958Step(f, other); s.Slot != nil {
		t.Errorf("#%d's step reads %+v once draining ended its wait; want it waiting for no slot", other, s)
	}
	release()
	for _, n := range []int{944, 933, 934, 935, 947} {
		f.end(n, f.now())
	}
	if steps := f.Steps(); len(steps) != 0 {
		t.Errorf("steps %+v remain once every step ended", steps)
	}
}

// A draft the watcher dispatches while every agent slot is held records its
// wait, held by the draft that holds the slot, and once that draft gives the
// slot back, it takes it and starts its run, waiting no more (#958).
func TestADraftQueuedForAnAgentSlotIsRecordedUntilItStarts958(t *testing.T) {
	p, _ := slots455Rig(t, 1)
	heard := &slot958Heard{t: t}
	p.f.Activity = heard.hear
	slots455Fill(t, p, 1)
	const queued = 10
	p.held.holdOpen(queued)
	before := time.Now()
	slots455Open(p, queued, slots455Model)
	slots455Returned(t, p.pollAsync())
	slots455Soon(t, "#10 to record that it waits for a slot", func() bool { return slot958Step(p.f, queued).Slot != nil })
	s := slot958Step(p.f, queued)
	if s.Doing != "formalizing" || s.Run != "" || s.Slot.Since.Before(before) || s.Slot.Since.After(time.Now()) || !slices.Equal(s.Slot.Holders, []int{1}) {
		t.Errorf("#10 reads %+v, waiting %+v; want it drafting, with no run, waiting since it was dispatched for #1's slot", s, *s.Slot)
	}
	slots455NoRun(t, p, queued, "draft-issue")
	p.held.let(1)
	slots455Soon(t, "#10's draft to start", func() bool { return p.held.started("draft", queued) == 1 })
	if s := slot958Step(p.f, queued); s.Run == "" || s.Slot != nil {
		t.Errorf("#10's draft started and its step reads %+v; want its run, and no wait", s)
	}
	p.held.letAll()
	slots455Wait(t, p.f)
	if got := p.last(queued).Marker.Kind; got != KindProposal {
		t.Fatalf("#10's draft ended as %q; want a proposal", got)
	}
}

// With two agent slots, a step that waits names both holders, by issue,
// whichever took its slot first. A holder that gives its slot back is named
// no more as soon as it has, before any step takes that slot: here it goes
// back to a channel of its own, so no step can, as for the moment before
// the next step waiting takes it (#958).
func TestAHolderThatGivesItsSlotBackIsNamedNoMore958(t *testing.T) {
	at := time.Date(2026, 11, 19, 14, 44, 0, 0, time.UTC)
	f := &Factory{Parallel: 2, GitHub: &slot958Hub{closed: map[int]bool{}}, recheck: time.Hour, Now: func() time.Time { return at }}
	heard := &slot958Heard{t: t}
	f.Activity = heard.hear
	ctx := context.Background()
	for _, n := range []int{950, 940, 930} {
		if started, err := f.start(ctx, n, 0); err != nil || !started {
			t.Fatalf("#%d's step didn't start: %v", n, err)
		}
		f.doing(n, "formalizing")
	}
	release950, err := f.agentSlot(ctx, 950)
	if err != nil {
		t.Fatal(err)
	}
	release940, err := f.agentSlot(ctx, 940)
	if err != nil {
		t.Fatal(err)
	}
	done := slot958Wait(ctx, f, 930)
	slot958Waits(t, f, 930, at, 940, 950)

	spare := make(chan struct{}, 1)
	spare <- struct{}{}
	f.giveSlot(950, spare)
	slot958Waits(t, f, 930, at, 940)
	if s, ok := heard.last(930); !ok || s.Slot == nil || !slices.Equal(s.Slot.Holders, []int{940}) {
		t.Errorf("Activity last heard #930 as %+v; want it waiting for the slot #940 holds alone", s)
	}

	// #950's slot really goes back, and #930 takes it.
	release950()
	taken := slot958Ended(t, "#930's wait", done)
	if taken.err != nil {
		t.Fatalf("#930's wait ended with %v; want it to take the slot", taken.err)
	}
	if s := slot958Step(f, 930); s.Slot != nil {
		t.Errorf("#930 holds a slot and reads %+v; want it waiting for none", s)
	}
	taken.release()
	release940()
	for _, n := range []int{950, 940, 930} {
		f.end(n, f.now())
	}
}
