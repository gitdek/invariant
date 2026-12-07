package factory

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// gitCounts892 puts a git first on PATH that notes each lookup of a saved
// draft's run on the origin, a git ls-remote naming a draft- step's ref,
// and each read of a saved record's result.json. It returns what counts
// them since it was last asked. The lookups of an issue's refused effects
// and holds are made apart from its saved drafts, as they always were, so
// they aren't counted, as #892 didn't count them.
func gitCounts892(t *testing.T) func() (lookups, reads int) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'" }
	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "git.log")
	script := "#!/bin/sh\ncase \" $* \" in\n" +
		"*\" ls-remote \"*refs/invariant/runs/*/draft-*) printf 'lookup\\n' >> " + quote(log) + " ;;\n" +
		"*\" show \"*\":result.json \"*) printf 'read\\n' >> " + quote(log) + " ;;\n" +
		"esac\nexec " + quote(real) + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() (lookups, reads int) {
		b, err := os.ReadFile(log)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if err := os.Remove(log); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		for _, line := range strings.Fields(string(b)) {
			switch line {
			case "lookup":
				lookups++
			case "read":
				reads++
			}
		}
		return lookups, reads
	}
}

// checks892 is how many saved records the factory has checked whole.
func checks892(f *Factory) int {
	f.checked.mu.Lock()
	defer f.checked.mu.Unlock()
	return f.checked.checks
}

// Three posts that name saved drafts cost one lookup a poll while nothing
// changes (#892). Before, each poll looked up each post's run, read its
// record and checked the record whole: three lookups, three reads and
// three checks. Each post's record is still read each time, as #790's
// plan has every reader do, but a record is checked once while its run's
// ref finds the same commit and its digest is the same. With the checks
// remembered, a record that's gone still stops the issue at the next poll.
func TestSavedDraft892OneLookupAPoll(t *testing.T) {
	result := saved790Result(t, false)
	payload := reader603JSON(t, result)
	for _, c := range []struct {
		name    string
		records int // the saved records the three posts name between them
	}{
		{"three records", 3},
		// As the posts that carry a proposal forward name its record.
		{"one record in three posts", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			saved790Open(t, r)
			var refs []saved790Reference
			for i := range c.records {
				step := "draft-issue"
				if i > 0 {
					step = fmt.Sprintf("draft-%d", i)
				}
				// Whitespace after the result makes each record's bytes, and
				// so its commit, its own.
				b := append(bytes.Clone(payload), bytes.Repeat([]byte("\n"), i)...)
				refs = append(refs, saved790SaveBytes(t, r, 790, step, b, result.Proposal.Hash))
			}
			for i := range 3 {
				saved790Post(t, r, refs[i%len(refs)], result.Proposal)
			}
			saved790Fresh(t, r)
			count := gitCounts892(t)
			for poll := 1; poll <= 3; poll++ {
				before := checks892(r.f)
				r.poll()
				lookups, reads := count()
				checked, want := checks892(r.f)-before, 0
				if poll == 1 {
					want = c.records
				}
				if lookups != 1 || reads != 3 || checked != want {
					t.Fatalf("poll %d made %d lookups, %d reads and %d checks; want 1, 3 and %d", poll, lookups, reads, checked, want)
				}
			}
			if len(r.gh.posts(790)) != 3 || len(r.form.requests) != 0 || len(r.build.built) != 0 {
				t.Fatal("polls of an issue waiting on a person posted, drafted or built")
			}

			// What a read returns doesn't depend on what was checked before,
			// and one reader's change to it never reaches the next reader.
			cold := &Factory{Repository: r.f.Repository, Self: r.f.Self, GitHub: r.gh, Repo: r.f.Repo, Log: t.Logf,
				writers: map[string]bool{}, asked: map[string]bool{}}
			want, err := cold.read(t.Context(), *r.gh.issues[790])
			if err != nil || checks892(cold) != c.records || len(want.Posts) != 3 {
				t.Fatalf("a watcher with nothing checked read %d posts and checked %d records: %v", len(want.Posts), checks892(cold), err)
			}
			got, err := r.f.read(t.Context(), *r.gh.issues[790])
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Posts, want.Posts) {
				t.Fatal("a record checked before read differently from one checked as it was read")
			}
			for _, p := range got.Posts {
				if !bytes.Equal(reader603JSON(t, p.Marker.Proposal), reader603JSON(t, result.Proposal)) {
					t.Fatal("a record checked before changed the proposal read")
				}
			}
			got.Posts[0].Marker.Proposal.Name = "a reader's change"
			got.Posts[0].Marker.Proposal.Includes["Helper603.tla"] = "a reader's change"
			again, err := r.f.read(t.Context(), *r.gh.issues[790])
			if err != nil || len(again.Posts) != 3 {
				t.Fatalf("read again: %v", err)
			}
			for _, p := range again.Posts {
				if !bytes.Equal(reader603JSON(t, p.Marker.Proposal), reader603JSON(t, result.Proposal)) {
					t.Fatal("one reader's change reached the next")
				}
			}

			// A record that's gone stops the issue at the next poll, though
			// its checks passed and its commit is still in the clone.
			gone := refs[len(refs)-1]
			git(t, r.origin, "update-ref", "-d", runRef(790, gone.Step))
			count()
			before := len(r.gh.comments[790])
			err = r.f.Poll(t.Context())
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), "reference") {
				t.Fatalf("a gone record didn't stop its issue: %v", err)
			}
			if lookups, _ := count(); lookups != 1 {
				t.Fatalf("the poll that found a record gone made %d lookups", lookups)
			}
			if len(r.gh.comments[790]) != before || len(r.form.requests) != 0 || len(r.build.built) != 0 {
				t.Fatal("a gone record let its issue post, draft or build")
			}
			if _, err := r.f.read(t.Context(), *r.gh.issues[790]); err == nil {
				t.Fatal("a gone record was read")
			}
			// Restored, it reads again without being checked again.
			git(t, r.origin, "update-ref", runRef(790, gone.Step), gone.Commit)
			count()
			checked := checks892(r.f)
			r.poll()
			if lookups, reads := count(); lookups != 1 || reads != 3 || checks892(r.f) != checked {
				t.Fatalf("the restored record's poll made %d lookups, %d reads and %d checks", lookups, reads, checks892(r.f)-checked)
			}
		})
	}
}

// One lookup reads every record it's asked about, each as Run reads it: a
// finished run, one still recorded and one with none, from a clone that
// has yet to fetch their commits. A ref on the origin whose name only ends
// as a run's does isn't that run's.
func TestRuns892ReadsRecordsWithOneLookup(t *testing.T) {
	origin, clone := gitRepos(t)
	ctx := t.Context()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "result.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := clone.Save(ctx, dir, "a draft's result", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{"draft-1", "draft-2"} {
		if err := clone.Record(ctx, 892, step, "a draft"); err != nil {
			t.Fatal(err)
		}
	}
	if err := clone.Finish(ctx, 892, "draft-1", result); err != nil {
		t.Fatal(err)
	}
	recorded := git(t, origin, "rev-parse", runRef(892, "draft-2"))
	git(t, origin, "update-ref", "refs/elsewhere/"+runRef(892, "draft-3"), result)
	fresh := Clone{Dir: filepath.Join(t.TempDir(), "clone"), Remote: origin, Name: clone.Name, Email: clone.Email}
	if err := fresh.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	count := gitCounts892(t)
	steps := []string{"draft-1", "draft-2", "draft-3"}
	got, err := fresh.Runs(ctx, 892, steps)
	if err != nil {
		t.Fatal(err)
	}
	if lookups, _ := count(); lookups != 1 {
		t.Fatalf("three records took %d lookups", lookups)
	}
	want := map[string]RunRecord{"draft-1": {RunDone, result}, "draft-2": {RunRecorded, recorded}, "draft-3": {RunNone, ""}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("records = %+v; want %+v", got, want)
	}
	for _, step := range steps {
		state, commit, err := fresh.Run(ctx, 892, step)
		if err != nil || (RunRecord{state, commit}) != want[step] {
			t.Fatalf("Run read %s as %v at %q, where Runs read %+v: %v", step, state, commit, want[step], err)
		}
	}
}

// Steps that run at once share what's been checked. Each reads every
// record itself, and once a record is checked no step checks it again.
func TestSavedDraft892StepsShareChecks(t *testing.T) {
	result := saved790Result(t, false)
	r := newRig(t)
	saved790Open(t, r)
	first := saved790Save(t, r, result, "draft-issue")
	second := saved790SaveBytes(t, r, 790, "draft-1", append(reader603JSON(t, result), '\n'), result.Proposal.Hash)
	saved790Post(t, r, first, result.Proposal)
	saved790Post(t, r, second, result.Proposal)
	saved790Fresh(t, r)
	issue := *r.gh.issues[790]
	var wg sync.WaitGroup
	errs := make([]error, 6)
	for i := range errs {
		wg.Go(func() {
			thread, err := r.f.read(context.Background(), issue)
			if err == nil && (len(thread.Posts) != 2 || thread.Posts[1].Marker.Proposal == nil) {
				err = fmt.Errorf("read %d posts", len(thread.Posts))
			}
			errs[i] = err
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	checked := checks892(r.f)
	if checked < 2 || checked > 2*len(errs) {
		t.Fatalf("%d reads at once checked %d records", len(errs), checked)
	}
	if _, err := r.f.read(t.Context(), issue); err != nil || checks892(r.f) != checked {
		t.Fatalf("a record checked by one step was checked again: %v", err)
	}
}
