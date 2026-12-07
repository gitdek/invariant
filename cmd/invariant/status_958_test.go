package main

import (
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/gitdek/invariant/internal/dashboard"
	"github.com/gitdek/invariant/internal/factory"
)

// The watcher's status file records a step's wait for one of its agent
// slots as the factory has it, since when and which issues' steps hold the
// slots, in UTC as the rest of the status, and records no wait for a step
// that has none (#958). The dashboard reads it back as written.
func TestTheStatusRecordsASlotWait958(t *testing.T) {
	at := time.Date(2026, 11, 19, 23, 44, 0, 0, time.FixedZone("watcher", 9*60*60))
	wait := &factory.SlotWait{Since: at.Add(time.Minute), Holders: []int{944, 945}}
	steps := statusSteps([]factory.Step{
		{Issue: 944, Doing: "building", Since: at, Agent: "codex", Run: "build-944"},
		{Issue: 933, Doing: "formalizing", Since: at.Add(30 * time.Second), Slot: wait},
	})
	wait.Holders[0] = 1 // the factory replaces its records, but the status keeps its own copy
	path := dashboard.StatusPath(t.TempDir(), "gitdek/invariant")
	st := dashboard.Status{PID: os.Getpid(), Repo: "gitdek/invariant", Started: at.UTC()}
	st.Update(steps, at.UTC())
	if err := dashboard.WriteStatus(path, st); err != nil {
		t.Fatal(err)
	}
	read, err := dashboard.ReadStatus(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(read.Steps) != 2 {
		t.Fatalf("the status reads back %+v; want #944's build and #933's draft", read.Steps)
	}
	if s := read.Steps[0]; s.Issue != 944 || s.Run != "build-944" || s.Slot != nil {
		t.Errorf("#944's build reads back %+v; want its run, waiting for no slot", s)
	}
	s := read.Steps[1]
	if s.Issue != 933 || s.Run != "" || s.Slot == nil || !s.Slot.Since.Equal(at.Add(time.Minute)) || s.Slot.Since.Location() != time.UTC || !reflect.DeepEqual(s.Slot.Holders, []int{944, 945}) {
		t.Errorf("#933's draft reads back %+v, waiting %+v; want no run, waiting since %s for the slots #944 and #945 hold", s, s.Slot, at.Add(time.Minute).UTC())
	}
}
