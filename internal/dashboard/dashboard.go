// Package dashboard serves a live view of Invariant (D-0049): what the
// factory is working on, each project's evidence, the roadmap and the
// decisions. It reads GitHub through gh, CI's receipts, the repository at
// main and TLC's own state graphs, and it changes nothing anywhere.
package dashboard

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gitdek/invariant/internal/factory"
	"github.com/gitdek/invariant/internal/github"
	"github.com/gitdek/invariant/internal/project"
	"github.com/gitdek/invariant/internal/tlc"
	"github.com/gitdek/invariant/internal/verify"
)

// Server keeps the dashboard's data fresh and serves it with the page.
type Server struct {
	// Repos are the repositories the page shows. The first is Invariant's
	// own: the decisions, the roadmap and the commits come from it. The
	// others show their factory work only (D-0054).
	Repos  []*Repo
	Branch string      // the branch the factory merges into
	Runner *tlc.Runner // draws state graphs; nil leaves them out
	Cache  string      // where drawn graphs are kept between runs
	Work   string      // the watchers' work directory, whose logs show a step's checks as they run
	// Works are every watcher's work directory, when there's more than one.
	// The page shows the watcher whose status names the holder of the
	// repository's lease, or, when the lease is unknown or names none of
	// them, the one that's working on something. Empty means Work alone.
	Works []string
	Every time.Duration
	Log   func(format string, args ...any)
	// Access, when set, lets @gitdek post commands from /act, behind
	// Cloudflare Access (D-0065), and each card in the public page's Needs
	// you links to its card there. Post is how a command reaches GitHub; nil
	// posts through gh's login.
	Access *Access
	Post   func(ctx context.Context, repo string, issue int, body string) (url string, err error)
	Open   func(ctx context.Context, repo string, is github.NewIssue) (number int, url string, err error)

	mu            sync.RWMutex
	state         []byte            // the latest snapshot, as every page reads it, gzipped JSON
	stateTag      string            // its entity tag, which a read that already has it names (#854)
	issues        []Issue           // the latest snapshot's issues, which say what each is waiting for
	holders       map[string]string // each repository's lease holder, as last read, whose watcher the page follows
	graphs        map[string][]byte
	readers       map[string]readerPage
	savedLocators map[string]savedLocator
	proposals     proposalCache
	drawing       map[string]bool
	failed        map[string]time.Time // graphs TLC couldn't draw, and when
	pending       chan graphJob
	live          live
	acted         acted     // the snapshot as last read, and the commands posted since, which it's served with
	untaken       []Untaken // what /act offers to hand to the factory, as the latest refresh read it
	// planned is each issue /act planned, by repo#n, and when: a refresh
	// that read GitHub before the post leaves it out for a while (#201).
	planned map[string]time.Time

	planSources map[string][]byte // verified, detached responses by full proposal hash
}

// Repo is one repository the page shows.
type Repo struct {
	Name   string // owner/name
	GitHub github.Client
	Status string // its watcher's status file
	// FactoryLogin is the account its factory posts as, when the caller
	// knows it; otherwise its watchers' status files say (#666).
	FactoryLogin string
	src          sources
}

// Short is the repository's name without its owner.
func (r *Repo) Short() string { return path.Base(r.Name) }

// head is the branch's newest commit: the first commit read, or the
// branch's ref for a repository whose commits aren't read.
func (r *Repo) head() string {
	if len(r.src.commits) > 0 {
		return r.src.commits[0].SHA
	}
	return r.src.head
}

// sources is the last good read of everything the snapshot is built from,
// so one source failing leaves the rest fresh.
type sources struct {
	issues   []github.Issue
	untaken  []github.Issue // open issues a writer opened that the factory hasn't taken (#201)
	comments map[int]cachedComments
	commits  []github.Commit
	runs     []github.Run
	receipts *receiptSet
	projects []projectSource
	files    map[string][]byte // by commit and path; a commit's files never change
	head     string            // the branch's newest commit, for a repository whose commits aren't read
	docsAt   string            // the commit docs were read at
	log      string
	readme   string
	prd      string
	merges   map[int]mergeCheck
	// pulls is each waiting card's pull request as the latest refresh read
	// it (#865). One it couldn't read is absent.
	pulls map[int]PullNow
	// hand is the pull request that carried each closed issue's change that
	// the factory built and a person finished and merged (#948).
	hand    map[int]int
	changed bool // comments or merges read since they were last kept (#674)
	lease   *Lease
	// gates says, for each finished gate run looked at, whether the gate
	// ran in it: gateRan, gateSkipped or gateRefused. A finished run never
	// changes, so each is looked up once.
	gates map[int64]string
	// journal is decisions/journal's files, by name, as they were at
	// journalAt, the commit they were last read at. graph is the last
	// decision graph that built, and rebuild says the files changed since.
	journal   map[string]journalFile
	journalAt string
	rebuild   bool
	// plans are the ratified plans on the branch, .invariant/plans, as
	// plansAt, the commit they were last read at: each one's acceptance
	// tests, by blob (#775).
	plans   map[string]int
	plansAt string
	graph   *DecisionGraph
}

// Whether the gate job ran in a finished run (D-0081, D-0083).
const (
	gateRan     = "ran"
	gateSkipped = "skipped" // only docs changed, so the workflow skipped it
	gateRefused = "refused" // GitHub never gave it a runner
)

type cachedComments struct {
	updated  string
	comments []github.Comment
}

type mergeCheck struct {
	sha   string
	green bool
	base  string // the branch it merged into, once a read of it says (#948)
}

// journalFile is one of decisions/journal's files, and the blob it was read
// from, which changes whenever the file does.
type journalFile struct {
	blob string
	text []byte
}

type receiptSet struct {
	run     github.Run
	retry   bool                                // reload damaged cached evidence even for the same run
	reports map[string]*verify.Report           // by project directory name
	traces  map[string]map[string]tlc.TraceFile // by project directory name, then trace file
	readers map[string]readerArtifacts
}

type projectSource struct {
	dir                  string
	manifest             project.Manifest
	lock                 project.Lock
	key                  string            // identifies the model: its module text, spec and bounds
	files                map[string][]byte // the model's .tla files, for drawing its graph
	module               string
	view                 []byte
	comparison           []byte
	comparisonCompanions map[string][]byte
	lockBytes            []byte
	manifestBytes        []byte
	code                 map[string]string // existing code's paths in the repository (#786)
	reader               *ReaderPresentation
}

type graphJob struct {
	key    string
	source projectSource
	report *verify.Report
	traces map[string]tlc.TraceFile
}

// Snapshot is everything the page draws, as of GeneratedAt.
type Snapshot struct {
	Repo        string         `json:"repo"`
	GeneratedAt time.Time      `json:"generatedAt"`
	Factory     Watcher        `json:"factory"`
	Now         Now            `json:"now"`
	NowBy       map[string]Now `json:"nowBy,omitempty"` // each repository's own headline, for a page that shows one
	Issues      []Issue        `json:"issues"`
	Repos       []RepoState    `json:"repos"`
	Main        *MainState     `json:"main,omitempty"`
	Projects    []Project      `json:"projects"`
	Receipts    *RunRef        `json:"receipts,omitempty"` // the CI run the receipts come from
	Decisions   Decisions      `json:"decisions"`
	Slices      []Slice        `json:"slices"`
	Totals      Totals         `json:"totals"`
	Tiles       []Tile         `json:"tiles"` // the numbers row, from Totals
	Who         Who            `json:"who"`
	Activity    []Event        `json:"activity"`
	Stale       []string       `json:"stale,omitempty"` // sources that couldn't be read this time
}

// RepoState is one repository's line on the page.
type RepoState struct {
	Name     string  `json:"name"`
	Short    string  `json:"short"`
	Primary  bool    `json:"primary"`
	Factory  Watcher `json:"factory"`
	Gate     *RunRef `json:"gate,omitempty"`     // the newest gate run on the branch
	Receipts *RunRef `json:"receipts,omitempty"` // the run its receipts come from
	Projects int     `json:"projects"`
	Lease    *Lease  `json:"lease,omitempty"` // which watcher may act (D-0069)
	Totals   Totals  `json:"totals"`          // the big numbers for this repository alone
	Tiles    []Tile  `json:"tiles"`           // its numbers row, from its own totals
	// Decisions are another repository's own, from its journal, for its view
	// (#773). The primary repository's are the snapshot's.
	Decisions *Decisions `json:"decisions,omitempty"`
	who       Who        // who made its decisions' calls, for its decisions tile
}

// Lease is a repository's lease as its ref says: the one watcher that may
// act, and until when (D-0072).
type Lease struct {
	Holder string    `json:"holder"`
	Until  time.Time `json:"until"`
}

// readLease reads a repository's lease from refs/invariant/lease, or nil
// when it has none.
func readLease(ctx context.Context, r *Repo) (*Lease, error) {
	sha, err := r.GitHub.Ref(ctx, "invariant/lease")
	if err != nil || sha == "" {
		return nil, err
	}
	msg, err := r.GitHub.CommitMessage(ctx, sha)
	if err != nil {
		return nil, err
	}
	var l Lease
	if err := json.Unmarshal([]byte(strings.TrimSpace(msg)), &l); err != nil || l.Holder == "" {
		return nil, fmt.Errorf("the lease at %s can't be read", sha)
	}
	return &l, nil
}

// Watcher is the factory's watcher, as its status file tells it. Issue,
// Doing and Since are its longest-running step that's doing something.
type Watcher struct {
	Running   bool       `json:"running"`
	Started   *time.Time `json:"started,omitempty"`
	Heartbeat *time.Time `json:"heartbeat,omitempty"`
	Issue     int        `json:"issue,omitempty"`
	Doing     string     `json:"doing,omitempty"`
	Since     *time.Time `json:"since,omitempty"`
	// Steps are every step it's running that's doing something,
	// longest-running first (D-0113).
	Steps []Step `json:"steps,omitempty"`
	// Waiting are the issues of those steps whose Codex run waits for its
	// turn, which another run holds (#948): they aren't running yet.
	Waiting []int `json:"waiting,omitempty"`
	// SlotWaits are the issues of those steps that wait for one of the
	// watcher's agent slots, which other steps hold, as the watcher records
	// it (#958): they have no run yet. A watcher built before #958 records
	// none.
	SlotWaits []int `json:"slotWaits,omitempty"`
	// Runs are the checks the current step has run so far: TLC checks of a
	// draft while formalizing, or gate runs while building. Keep an empty
	// value explicit so successive snapshots clear the previous run's checks.
	Runs     []RunMark `json:"runs"`
	RunsKind string    `json:"runsKind,omitempty"` // check, gate or test
}

// doing is every step the watcher is running that's doing something. A
// watcher that lists none counts as the one its issue, doing and since name.
func (w Watcher) doing() []Step {
	if !w.Running {
		return nil
	}
	if len(w.Steps) > 0 || w.Issue == 0 || w.Doing == "" {
		return w.Steps
	}
	step := Step{Issue: w.Issue, Doing: w.Doing}
	if w.Since != nil {
		step.Since = *w.Since
	}
	return []Step{step}
}

// RunMark is one check the factory ran during its current step.
type RunMark struct {
	Run    int      `json:"run"`
	Passed bool     `json:"passed"`
	Failed []string `json:"failed"` // explicit empty values clear previous snapshot entries
	At     string   `json:"at"`
}

// Now is the one line at the top of the page: what the factory is doing,
// or waiting for. With several steps doing something, it names each one,
// and the rest is about the longest-running.
type Now struct {
	Headline  string     `json:"headline"`
	Detail    string     `json:"detail,omitempty"`
	Issue     int        `json:"issue,omitempty"`
	Repo      string     `json:"repo,omitempty"`
	Stage     string     `json:"stage"`               // idle, or the issue's stage
	WaitingOn string     `json:"waitingOn,omitempty"` // factory, people or ci
	Since     *time.Time `json:"since,omitempty"`
	Running   int        `json:"running,omitempty"`   // the steps doing something, which the headline names
	Waiting   int        `json:"waiting,omitempty"`   // the steps whose Codex run waits for its turn (#948)
	SlotWaits int        `json:"slotWaits,omitempty"` // the steps that wait for an agent slot, as their watcher records it (#958)
}

type MainState struct {
	SHA   string    `json:"sha"`
	Title string    `json:"title"`
	By    string    `json:"by"`
	At    time.Time `json:"at"`
	Gate  *RunRef   `json:"gate,omitempty"`
}

type RunRef struct {
	ID         int64     `json:"id"`
	SHA        string    `json:"sha"`
	Title      string    `json:"title,omitempty"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion,omitempty"`
	Started    time.Time `json:"started"`
	Updated    time.Time `json:"updated"`
	// NotStarted is a failed run GitHub never started, so the gate didn't
	// run at all.
	NotStarted bool `json:"notStarted,omitempty"`
	// Skipped is a run that changed only docs, so the gate had nothing to
	// check and didn't run.
	Skipped bool `json:"skipped,omitempty"`
}

// Project is one project's evidence, from CI's receipt for it.
type Project struct {
	Repo           string              `json:"repo"`
	Dir            string              `json:"dir"`
	Name           string              `json:"name"`
	Language       string              `json:"language"`
	Assurance      string              `json:"assurance"` // proved, tested in every state, tested (possibly sampled), or unchecked; empty for model-only
	Coverage       []verify.Coverage   `json:"coverage"`
	Passed         bool                `json:"passed"`
	ReceiptMissing bool                `json:"receiptMissing,omitempty"` // no verification results are available
	States         int64               `json:"states"`
	Depth          int                 `json:"depth"`
	Visited        int64               `json:"visited,omitempty"` // states the code reached, for conformance and agreement
	Statements     []Statement         `json:"statements"`
	Witnesses      []Witness           `json:"witnesses"`
	Bugs           []Bug               `json:"bugs"`
	Verifier       string              `json:"verifier,omitempty"`
	Verified       int                 `json:"verified,omitempty"`
	Unverified     []string            `json:"unverified,omitempty"`
	Bounds         map[string]string   `json:"bounds"`
	Ratified       *Provenance         `json:"ratified,omitempty"`
	Decision       string              `json:"decision,omitempty"`
	Fingerprint    string              `json:"fingerprint"`
	Model          string              `json:"model"`           // shared by projects that check the same model
	Graph          bool                `json:"graph,omitempty"` // its state graph is ready
	Factory        bool                `json:"factory"`         // built by the factory from an issue
	Reader         *ReaderPresentation `json:"reader,omitempty"`
	Poster         *PosterLinks        `json:"poster,omitempty"`
	// ReaderEvidence is the SHA-256 of the evidence record its reader page
	// was drawn from. A restart that draws the page differently draws it
	// again only from that record (#674).
	ReaderEvidence string `json:"readerEvidence,omitempty"`
}

type Statement struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Says string `json:"says"`
}

type Witness struct {
	Name    string `json:"name"`
	Says    string `json:"says"`
	Reached bool   `json:"reached"`
	Steps   int    `json:"steps,omitempty"`
}

type Bug struct {
	Name               string                                      `json:"name"`
	Label              string                                      `json:"label"`
	Says               string                                      `json:"says"`
	Violated           string                                      `json:"violated,omitempty"`
	Steps              int                                         `json:"steps,omitempty"`
	Caught             bool                                        `json:"caught"`
	CodeBehavior       string                                      `json:"code_behavior,omitempty"`
	ReplayStatus       verify.BugReplayStatus                      `json:"replay_status"`
	ReplayMessage      string                                      `json:"replay_message,omitempty"`
	ApplicationReplays []verify.PythonApplicationBugReplayEvidence `json:"application_replays,omitempty"`
}

type Provenance struct {
	By       string `json:"by"`
	At       string `json:"at"`
	Issue    int    `json:"issue"`
	Previous string `json:"previous,omitempty"` // what it amended: "#3", or a decision
}

type Decisions struct {
	Total  int            `json:"total"`
	Status map[string]int `json:"status"`
	Who    map[string]int `json:"who"`
	Latest []Decision     `json:"latest"`
	Graph  *DecisionGraph `json:"graph,omitempty"` // the journal's, once it's been read
}

// Totals are the big numbers. Projects that check the same model count
// its states, statements and bugs once.
type Totals struct {
	Projects      int   `json:"projects"`
	Models        int   `json:"models"`
	States        int64 `json:"states"`
	Statements    int   `json:"statements"`
	Bugs          int   `json:"bugs"`
	BugsCaught    int   `json:"bugsCaught"`
	Witnesses     int   `json:"witnesses"`
	Proved        int   `json:"proved"`           // functions Gobra or Nagini verified
	Merged        int   `json:"merged"`           // pull requests that merged the factory's issues: its own, and those a person finished
	ByHand        int   `json:"byHand,omitempty"` // of them, those a person finished and merged (#948)
	MergesChecked int   `json:"mergesChecked"`
	BadMerges     int   `json:"badMerges"` // merged without CI's gate passing on the merged head
	// BadMergeRefs names those pull requests as the page writes a
	// reference: #690, or ask3d#12 from another repository.
	BadMergeRefs []string `json:"badMergeRefs,omitempty"`
	LocksChecked int      `json:"locksChecked"`
	BadLocks     int      `json:"badLocks"` // a lock that isn't the proposal its ratification names
	Decisions    int      `json:"decisions"`
	Tested       int      `json:"tested"` // changes merged under a ratified plan (#775)
	Tests        int      `json:"tests"`  // the acceptance tests those plans pinned
}

// Who is who builds what (D-0048): people decide, Invariant proves, and
// coding agents build the machinery.
type Who struct {
	Ratified      int `json:"ratified"`      // decisions @gitdek ratified
	Answered      int `json:"answered"`      // forks people decided on issues
	Ratifications int `json:"ratifications"` // statements ratified on issues
	Merged        int `json:"merged"`        // pull requests the factory merged
	BotCommits    int `json:"botCommits"`    // commits on the branch by the factory's bot
	Built         int `json:"built"`         // statements in projects the factory built
	Logged        int `json:"logged"`        // decisions agents made while building: the decided ones
	Slices        int `json:"slices"`        // slices done
	Commits       int `json:"commits"`       // commits on the branch by people's sessions
	Itself        int `json:"itself"`        // Invariant's own parts it proves, the projects under factory/
}

// Start reads everything once, then keeps it fresh until ctx ends.
func (s *Server) Start(ctx context.Context) {
	s.prepare()
	go s.drawGraphs(ctx)
	go func() {
		for {
			start := time.Now()
			if err := s.refresh(ctx); err != nil {
				s.logf("refresh: %v", err)
			}
			s.logf("refreshed in %s", time.Since(start).Round(time.Millisecond))
			select {
			case <-ctx.Done():
				return
			case <-time.After(s.Every):
			}
		}
	}()
}

// prepare makes the server's caches, filled with what the last run kept,
// and serves the last run's snapshot until the first refresh.
func (s *Server) prepare() {
	s.graphs, s.drawing, s.failed = map[string][]byte{}, map[string]bool{}, map[string]time.Time{}
	for _, r := range s.Repos {
		r.src.comments, r.src.files, r.src.merges = map[int]cachedComments{}, map[string][]byte{}, map[int]mergeCheck{}
		r.src.gates, r.src.journal = map[int64]string{}, map[string]journalFile{}
	}
	s.pending = make(chan graphJob, 64)
	s.loadSources()
	s.loadPlanSources()
	s.loadSavedDrafts()
	s.loadSnapshot()
}

func (s *Server) refresh(ctx context.Context) error {
	var stale []string
	for i, r := range s.Repos {
		fail := func(what string, err error) {
			s.logf("%s: %s: %v", r.Name, what, err)
			stale = append(stale, r.Short()+" "+what)
		}
		s.readIssues(ctx, r, fail)
		s.readSavedDrafts(ctx, r)
		// Only Invariant's own commits are shown. Another repository's
		// commits are its own business.
		if i == 0 {
			if commits, err := r.GitHub.Commits(ctx, s.Branch, 100); err != nil {
				fail("commits", err)
			} else {
				r.src.commits = commits
			}
		} else if sha, err := r.GitHub.Ref(ctx, "heads/"+s.Branch); err != nil {
			fail("branch", err)
		} else {
			// Its decision journal is read at its branch's head, so its
			// view shows its own decisions (#773).
			r.src.head = sha
		}
		if runs, err := r.GitHub.Runs(ctx, s.Branch, 30); err != nil {
			fail("CI runs", err)
		} else {
			r.src.runs = runs
			if err := r.readGates(ctx); err != nil {
				fail("CI jobs", err)
			}
		}
		if err := s.readReceipts(ctx, r); err != nil {
			fail("receipts", err)
		}
		if set := r.src.receipts; set != nil {
			for _, p := range r.src.projects {
				name := path.Base(p.dir)
				s.queueGraph(graphJob{key: p.key, source: p, report: set.reports[name], traces: set.traces[name]})
			}
		}
		if i == 0 {
			if err := s.readDocs(ctx, r); err != nil {
				fail("docs", err)
			}
		}
		if err := s.readJournal(ctx, r); err != nil {
			fail("decision journal", err)
		}
		if err := s.readPlans(ctx, r); err != nil {
			fail("plans", err)
		}
		s.checkMerges(ctx, r)
		s.readPulls(ctx, r)
		if lease, err := readLease(ctx, r); err != nil {
			fail("lease", err)
		} else {
			r.src.lease = lease
			s.holding(r.Name, lease)
		}
	}

	var untaken []Untaken
	for _, r := range s.Repos {
		for _, is := range r.src.untaken {
			untaken = append(untaken, untakenOf(r.Name, is))
		}
	}
	s.mu.Lock()
	for k, at := range s.planned {
		if time.Since(at) > 2*time.Minute {
			delete(s.planned, k)
		}
	}
	s.untaken = slices.DeleteFunc(untaken, func(u Untaken) bool {
		_, ok := s.planned[fmt.Sprintf("%s#%d", u.Repo, u.Number)]
		return ok
	})
	s.mu.Unlock()
	snap := s.assemble(time.Now().UTC())
	snap.Stale = stale
	_, err := s.publish(snap)
	if err != nil {
		return err
	}
	s.saveSources()
	return nil
}

// snapshotFile is where the last snapshot is kept between runs, so a
// dashboard that restarts serves it at once, while it reads GitHub again.
// The page says how old it is.
func (s *Server) snapshotFile() string { return filepath.Join(s.Cache, "state.json.gz") }

func (s *Server) saveSnapshot(gz []byte) {
	if err := s.writeSnapshot(gz); err != nil {
		s.logf("keeping the snapshot: %v", err)
	}
}

func (s *Server) writeSnapshot(gz []byte) error {
	if s.Cache == "" {
		return nil
	}
	tmp := s.snapshotFile() + ".tmp"
	if err := os.MkdirAll(s.Cache, 0o755); err != nil {
		return err
	}
	defer os.Remove(tmp)
	if err := os.WriteFile(tmp, gz, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.snapshotFile())
}

// loadSnapshot serves the last run's snapshot until the first read of
// GitHub replaces it, if it's for the same repository.
func (s *Server) loadSnapshot() {
	if s.Cache == "" || len(s.Repos) == 0 {
		return
	}
	gz, err := os.ReadFile(s.snapshotFile())
	if err != nil {
		return
	}
	js, err := gunzip(gz)
	if err != nil {
		return
	}
	if inlinePlanSources(js) {
		s.logf("not serving the last snapshot: it contains inline acceptance sources")
		return
	}
	var snap Snapshot
	if json.Unmarshal(js, &snap) != nil || snap.Repo != s.Repos[0].Name {
		return
	}
	// The snapshot's totals and tiles still count evidence a restart rejects,
	// and can't be recomputed without the receipts, so serve nothing from it
	// then: the first read of GitHub publishes the whole page afresh. A page
	// whose evidence is intact, and only drawn differently now, is drawn
	// again and served at once (#674).
	if s.restoreReaders(&snap) {
		s.logf("not serving the last snapshot: its cached reader evidence is damaged or obsolete")
		return
	}
	s.restorePreviews(&snap)
	s.restoreComparisons(&snap)
	s.restoreSavedDrafts(&snap)
	js, err = json.Marshal(snap)
	if err != nil {
		return
	}
	gz, err = gzipped(js)
	if err != nil {
		return
	}
	s.resume(snap, gz)
}

// readReceipts takes the receipts from the newest gate run on the branch
// that passed, and the projects as they were at that commit.
func (s *Server) readReceipts(ctx context.Context, r *Repo) error {
	// The newest gate that passed, and ran: a run that changed only docs
	// skips the gate, and has no receipts (D-0083).
	var run *github.Run
	for i, run2 := range r.src.runs {
		if run2.Name != "gate" || run2.Status != "completed" || run2.Conclusion != "success" {
			continue
		}
		state, err := r.gateIn(ctx, run2)
		if err != nil {
			return err
		}
		if state == gateSkipped {
			continue
		}
		run = &r.src.runs[i]
		break
	}
	if run == nil {
		return nil // no gate run on the branch has passed yet, so there are no receipts
	}
	if r.src.receipts != nil && r.src.receipts.run.ID == run.ID && !r.src.receipts.retry {
		return nil
	}
	arts, err := r.GitHub.Artifacts(ctx, run.ID)
	if err != nil {
		return err
	}
	var id int64
	for _, a := range arts {
		if a.Name == "receipts" && !a.Expired {
			id = a.ID
		}
	}
	var set *receiptSet
	var missing error
	if id != 0 {
		raw, err := r.GitHub.Download(ctx, id)
		if err != nil {
			return err
		}
		set, err = readReceiptZip(raw)
		if errors.Is(err, errNoReceiptJSON) {
			set, missing = nil, err
		} else if err != nil {
			return err
		}
	}
	projects, err := s.readProjects(ctx, r, run.HeadSHA)
	if err != nil {
		return err
	}
	if set == nil {
		if len(projects) == 0 {
			missing = nil
		} else {
			if missing == nil {
				missing = errors.New("the gate's receipt archive is missing or expired")
			}
			if r.src.receipts != nil && len(r.src.projects) != 0 {
				return missing // retain the last receipt evidence
			}
		}
		// A fresh start still shows the discovered projects and their missing
		// evidence. A gate with no projects has nothing to receipt or retry.
		set = &receiptSet{retry: missing != nil, reports: map[string]*verify.Report{}, traces: map[string]map[string]tlc.TraceFile{}}
	}
	set.run = *run
	names := map[string]int{}
	for _, p := range projects {
		names[path.Base(p.dir)]++
	}
	for i := range projects {
		p := &projects[i]
		name := path.Base(p.dir)
		e := readerEvidence{Format: readerFormat, Repo: r.Name, Dir: p.dir, Commit: run.HeadSHA,
			Manifest: p.manifest, Lock: p.lock, ManifestBytes: p.manifestBytes, LockBytes: p.lockBytes,
			Files: p.files, View: p.view, Comparison: p.comparison, ComparisonCompanions: p.comparisonCompanions, Report: set.reports[name], Artifacts: set.readers[name], Traces: set.traces[name],
			Code: p.code}
		if missing != nil {
			e.Problem = "missing_archive"
		} else if names[name] > 1 {
			e.Problem = "ambiguous_artifacts"
		}
		p.reader = s.keepReader(e)
	}
	r.src.receipts, r.src.projects = set, projects
	return missing
}

// errNoReceiptJSON is a receipt archive that holds no receipt.json. Like an
// absent archive, it's missing evidence: the projects still show, and say so.
var errNoReceiptJSON = errors.New("the receipts hold no receipt.json")

func readReceiptZip(raw []byte) (*receiptSet, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, err
	}
	set := &receiptSet{reports: map[string]*verify.Report{}, traces: map[string]map[string]tlc.TraceFile{}, readers: map[string]readerArtifacts{}}
	seen := map[string]bool{}
	for _, f := range zr.File {
		parts := strings.Split(strings.Trim(f.Name, "/"), "/")
		if len(parts) < 2 {
			continue
		}
		if seen[f.Name] {
			return nil, fmt.Errorf("duplicate receipt archive entry %s", f.Name)
		}
		seen[f.Name] = true
		if f.UncompressedSize64 > 64<<20 {
			return nil, fmt.Errorf("receipt archive entry too large: %s", f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		var b bytes.Buffer
		_, err = b.ReadFrom(io.LimitReader(rc, (64<<20)+1))
		rc.Close()
		if err != nil {
			return nil, err
		}
		if b.Len() > 64<<20 {
			return nil, fmt.Errorf("receipt archive entry too large: %s", f.Name)
		}
		name := parts[0]
		switch {
		case len(parts) == 2 && parts[1] == "receipt.json":
			var r verify.Report
			if err := decodeReaderJSON(b.Bytes(), &r); err != nil {
				return nil, fmt.Errorf("%s: %w", f.Name, err)
			}
			set.reports[name] = &r
		case len(parts) == 2 && (parts[1] == "reader.json" || parts[1] == "reader.svg"):
			a := set.readers[name]
			if parts[1] == "reader.json" {
				a.JSON = b.Bytes()
			} else {
				a.SVG = b.Bytes()
			}
			set.readers[name] = a
		case len(parts) == 2 && (parts[1] == "reader-comparison.json" || parts[1] == "reader-baseline.json" || parts[1] == "reader-candidate.json"):
			if !f.Mode().IsRegular() || f.Name != name+"/"+parts[1] {
				continue
			}
			a := set.readers[name]
			if a.Companions == nil {
				a.Companions = map[string][]byte{}
			}
			a.Companions[parts[1]] = b.Bytes()
			set.readers[name] = a
		case len(parts) == 3 && parts[1] == "traces" && strings.HasSuffix(parts[2], ".json"):
			var t tlc.TraceFile
			if err := json.Unmarshal(b.Bytes(), &t); err != nil {
				return nil, fmt.Errorf("%s: %w", f.Name, err)
			}
			if set.traces[name] == nil {
				set.traces[name] = map[string]tlc.TraceFile{}
			}
			set.traces[name][parts[2]] = t
		}
	}
	if len(set.reports) == 0 {
		return nil, errNoReceiptJSON
	}
	for name, r := range set.reports {
		if r.Reader != nil {
			if err := r.Reader.ResolveComparison(set.readers[name].read); err != nil {
				return nil, err
			}
		}
	}
	return set, nil
}

// readProjects finds every project at a commit, the way CI does, and reads
// what's needed to draw its model.
func (s *Server) readProjects(ctx context.Context, r *Repo, sha string) ([]projectSource, error) {
	tree, err := r.GitHub.Tree(ctx, sha)
	if err != nil {
		return nil, err
	}
	var out []projectSource
	for _, e := range tree {
		if e.Type != "blob" || (e.Path != ".invariant/invariant.json" && !strings.HasSuffix(e.Path, "/.invariant/invariant.json")) {
			continue
		}
		dir := strings.TrimSuffix(e.Path, "/.invariant/invariant.json")
		if e.Path == ".invariant/invariant.json" {
			dir = "."
		}
		p := projectSource{dir: dir, files: map[string][]byte{}}
		raw, err := s.file(ctx, r, sha, e.Path)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &p.manifest); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Path, err)
		}
		p.manifestBytes = raw
		if raw, err = s.file(ctx, r, sha, path.Join(dir, ".invariant/ratified.lock")); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &p.lock); err != nil {
			return nil, fmt.Errorf("%s's lock: %w", dir, err)
		}
		p.lockBytes = raw
		p.code = existingCode(tree, dir, p.manifest)
		for _, f := range tree {
			if f.Type == "blob" && (f.Path == path.Join(dir, ".invariant/reader-baseline.json") || f.Path == path.Join(dir, ".invariant/reader-candidate.json")) {
				data, err := s.file(ctx, r, sha, f.Path)
				if err != nil {
					return nil, err
				}
				if p.comparisonCompanions == nil {
					p.comparisonCompanions = map[string][]byte{}
				}
				p.comparisonCompanions[path.Base(f.Path)] = data
			}
			if f.Type == "blob" && f.Path == path.Join(dir, ".invariant/comparison.json") {
				p.comparison, err = s.file(ctx, r, sha, f.Path)
				if err != nil {
					return nil, err
				}
				if p.comparison == nil {
					p.comparison = []byte{}
				}
			}
			if f.Type == "blob" && f.Path == path.Join(dir, ".invariant/view.json") {
				p.view, err = s.file(ctx, r, sha, f.Path)
				if err != nil {
					return nil, err
				}
			}
		}
		modulePath := path.Join(dir, p.manifest.Module)
		p.module = strings.TrimSuffix(path.Base(modulePath), ".tla")
		specs := path.Dir(modulePath) + "/"
		h := sha256.New()
		for _, f := range tree {
			if f.Type == "blob" && strings.HasPrefix(f.Path, specs) && !strings.Contains(strings.TrimPrefix(f.Path, specs), "/") && strings.HasSuffix(f.Path, ".tla") {
				text, err := s.file(ctx, r, sha, f.Path)
				if err != nil {
					return nil, err
				}
				p.files[path.Base(f.Path)] = text
				fmt.Fprintf(h, "%s\n%s\n", path.Base(f.Path), text)
			}
		}
		spec := ""
		for _, st := range p.lock.Statements {
			if st.Kind == project.Spec {
				spec = st.Name
			}
		}
		bounds, _ := json.Marshal(p.lock.Bounds)
		fmt.Fprintf(h, "%s\n%s\n%s\n", p.module, spec, bounds)
		p.key = hex.EncodeToString(h.Sum(nil))[:16]
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].dir < out[j].dir })
	return out, nil
}

// readDocs reads the decision log, the README and the PRD at the branch's
// newest commit.
func (s *Server) readDocs(ctx context.Context, r *Repo) error {
	if len(r.src.commits) == 0 {
		return errors.New("no commits read")
	}
	sha := r.src.commits[0].SHA
	if sha == r.src.docsAt {
		return nil
	}
	var err error
	var log, readme, prd []byte
	if log, err = s.file(ctx, r, sha, "decisions/log.md"); err != nil {
		return err
	}
	if readme, err = s.file(ctx, r, sha, "README.md"); err != nil {
		return err
	}
	if prd, err = s.file(ctx, r, sha, "docs/PRD.md"); err != nil && !errors.Is(err, github.ErrNotFound) {
		return err
	}
	r.src.log, r.src.readme, r.src.prd, r.src.docsAt = string(log), string(readme), string(prd), sha
	return nil
}

// readJournal reads decisions/journal at the branch's newest commit, once
// for each commit, in one query that gives every file's blob and text. It
// takes only the files whose blob it doesn't have yet, and forgets removed
// ones. When any changed, it builds the decision graph again, and until a
// build succeeds the page keeps the last good one.
func (s *Server) readJournal(ctx context.Context, r *Repo) error {
	sha := r.head()
	if sha == "" {
		return errors.New("no commits read")
	}
	if sha != r.src.journalAt {
		// A commit without the directory has no journal files.
		entries, err := r.GitHub.Files(ctx, "decisions/journal", sha)
		if err != nil && !errors.Is(err, github.ErrNotFound) {
			return err
		}
		at := map[string]bool{}
		for _, e := range entries {
			if !strings.HasSuffix(e.Name, ".jsonl") {
				continue
			}
			at[e.Name] = true
			if f, ok := r.src.journal[e.Name]; ok && f.blob == e.OID {
				continue
			}
			r.src.journal[e.Name], r.src.rebuild = journalFile{blob: e.OID, text: []byte(e.Text)}, true
		}
		for name := range r.src.journal {
			if !at[name] {
				delete(r.src.journal, name)
				r.src.rebuild = true
			}
		}
		r.src.journalAt = sha
	}
	if !r.src.rebuild {
		return nil
	}
	files := map[string][]byte{}
	for name, f := range r.src.journal {
		files[name] = f.text
	}
	g, err := BuildDecisionGraph(r.Short(), files)
	if err != nil {
		return err
	}
	r.src.graph, r.src.rebuild = g, false
	return nil
}

// readPlans reads .invariant/plans at the branch's newest commit, once for
// each commit, in one query, and keeps each ratified plan's count of
// acceptance tests, so a repository's view can say what's tested (#775). A
// plan on the branch was merged with the change it planned. A blob already
// read isn't parsed again.
func (s *Server) readPlans(ctx context.Context, r *Repo) error {
	sha := r.head()
	if sha == "" {
		return errors.New("no commits read")
	}
	if sha == r.src.plansAt {
		return nil
	}
	entries, err := r.GitHub.Files(ctx, ".invariant/plans", sha)
	if err != nil && !errors.Is(err, github.ErrNotFound) {
		return err
	}
	plans := map[string]int{}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name, "issue-") || !strings.HasSuffix(e.Name, ".json") {
			continue
		}
		if n, ok := r.src.plans[e.OID]; ok {
			plans[e.OID] = n
			continue
		}
		n, ratified, ok := planTests([]byte(e.Text))
		if !ok {
			// The query's text of a blob isn't always its bytes: GitHub returns
			// issue-227.json, a 358 KB plan, with escapes missing and not
			// truncated. The contents API gives the file itself.
			b, err := s.file(ctx, r, sha, ".invariant/plans/"+e.Name)
			if err != nil {
				return err
			}
			n, ratified, _ = planTests(b)
		}
		if ratified {
			plans[e.OID] = n
		}
	}
	r.src.plans, r.src.plansAt = plans, sha
	return nil
}

// planTests is how many acceptance tests a plan pinned, and whether a person
// ratified it. It's not ok for text that isn't a plan.
func planTests(b []byte) (tests int, ratified, ok bool) {
	var p struct {
		Ratified *struct{} `json:"ratified"`
		Plan     struct {
			Tests []json.RawMessage `json:"tests"`
		} `json:"plan"`
	}
	if json.Unmarshal(b, &p) != nil {
		return 0, false, false
	}
	return len(p.Plan.Tests), p.Ratified != nil, true
}

func (s *Server) file(ctx context.Context, r *Repo, sha, p string) ([]byte, error) {
	key := r.Name + "@" + sha + ":" + p
	if b, ok := r.src.files[key]; ok {
		return b, nil
	}
	b, err := r.GitHub.File(ctx, p, sha)
	if err != nil {
		return nil, fmt.Errorf("%s at %s: %w", p, sha[:7], err)
	}
	if r.src.files == nil {
		r.src.files = map[string][]byte{}
	}
	r.src.files[key] = b
	return b, nil
}

// checkMerges confirms, for each pull request the factory merged, that
// CI's gate passed on the head it merged. A merged pull request never
// changes, so each is checked once.
func (s *Server) checkMerges(ctx context.Context, r *Repo) {
	login := s.factoryOf(r)
	for _, is := range r.src.issues {
		l := factoryLane(is, r.src.comments[is.Number].comments, login, time.Now())
		s.handOver(r, &l)
		if l.Stage != StageMerged || l.PR == 0 {
			continue
		}
		if _, ok := r.src.merges[l.PR]; ok {
			continue
		}
		pr, err := r.GitHub.PullRequest(ctx, l.PR)
		if err != nil || !pr.Merged {
			continue
		}
		runs, err := r.GitHub.CheckRuns(ctx, pr.Head.SHA, "invariant/gate")
		if err != nil {
			continue
		}
		green := false
		for _, r := range runs {
			if r.Status == "completed" && r.Conclusion == "success" {
				green = true
			}
		}
		r.src.merges[l.PR] = mergeCheck{sha: pr.Head.SHA, green: green, base: pr.Base.Ref}
		r.src.changed = true
	}
}

// readPulls reads the pull request of each open issue's card that names
// one, as GitHub has it now, and CI's gate on its head: two requests a
// card, which GitHub answers from the copy the client holds while nothing
// has changed. A card whose reads fail says nothing of now (#865).
func (s *Server) readPulls(ctx context.Context, r *Repo) {
	login := s.factoryOf(r)
	read := map[int]PullNow{}
	for _, is := range r.src.issues {
		if is.State != "open" {
			continue
		}
		l := factoryLane(is, r.src.comments[is.Number].comments, login, time.Now())
		if l.Waiting == nil || l.Waiting.PR == 0 {
			continue
		}
		pr, err := r.GitHub.PullRequest(ctx, l.Waiting.PR)
		if err != nil {
			continue
		}
		p := PullNow{State: pr.State, Draft: pr.Draft}
		changed := pr.UpdatedAt
		switch {
		case pr.Merged:
			p = PullNow{State: "merged"}
		case pr.State != "open":
			p = PullNow{State: "closed"}
		default:
			if pr.Mergeable == nil {
				p.Unsettled = true
			} else {
				p.Conflicts = !*pr.Mergeable
			}
			runs, err := r.GitHub.CheckRuns(ctx, pr.Head.SHA, "invariant/gate")
			if err != nil {
				continue
			}
			p.Gate = gateNow(runs)
			for _, run := range runs {
				changed = later(changed, later(run.StartedAt, run.CompletedAt))
			}
		}
		if at, err := time.Parse(time.RFC3339, changed); err == nil {
			p.Changed = &at
		}
		read[l.Waiting.PR] = p
	}
	r.src.pulls = read
}

// later is the later of two times as GitHub writes them. One that's empty
// or isn't a time is never the later.
func later(a, b string) string {
	at, errA := time.Parse(time.RFC3339, a)
	bt, errB := time.Parse(time.RFC3339, b)
	switch {
	case errA != nil:
		if errB != nil {
			return ""
		}
		return b
	case errB != nil || !bt.After(at):
		return a
	}
	return b
}

// gateNow says how CI's gate stands on a head from its check runs there: a
// run that hasn't finished is running, whatever an earlier one concluded,
// one that passed is passed, and otherwise a finished run failed.
func gateNow(runs []github.CheckRun) string {
	state := ""
	for _, run := range runs {
		switch {
		case run.Status != "completed":
			return "running"
		case run.Conclusion == "success":
			state = "passed"
		case state == "":
			state = "failed"
		}
	}
	return state
}

func (s *Server) assemble(now time.Time) Snapshot {
	primary := s.Repos[0]
	snap := Snapshot{Repo: primary.Name, GeneratedAt: now, Issues: []Issue{}, Repos: []RepoState{}, Projects: []Project{}, Activity: []Event{}}
	s.mu.RLock()
	ready := map[string]bool{}
	for k := range s.graphs {
		ready[k] = true
	}
	s.mu.RUnlock()
	models := map[string]bool{}
	pins, built := map[string]bool{}, map[string]bool{}
	var watchers []namedWatcher
	for i, r := range s.Repos {
		rs := RepoState{Name: r.Name, Short: r.Short(), Primary: i == 0, Lease: r.src.lease}
		repoPins, repoModels := map[string]bool{}, map[string]bool{}
		waits := map[int]time.Time{}
		if st, work := s.watcherOf(r); st.PID != 0 {
			w := Watcher{Running: st.Running(), Issue: st.Issue, Doing: st.Doing, Since: st.Since}
			started, beat := st.Started, st.Heartbeat
			w.Started, w.Heartbeat = &started, &beat
			if !w.Running {
				w.Issue, w.Doing, w.Since = 0, "", nil
			}
			for _, step := range st.steps() {
				if w.Running && step.Issue != 0 && step.Doing != "" {
					w.Steps = append(w.Steps, step)
				}
			}
			sort.SliceStable(w.Steps, func(i, j int) bool { return w.Steps[i].Since.Before(w.Steps[j].Since) })
			for _, step := range w.Steps {
				if since, ok := waitsForTurn(work, r.Name, step); ok {
					w.Waiting, waits[step.Issue] = append(w.Waiting, step.Issue), since
				}
				if waitsForSlot(step) {
					w.SlotWaits = append(w.SlotWaits, step.Issue)
				}
			}
			w.Runs, w.RunsKind = runsOf(work, r.Name, w)
			rs.Factory = w
		}
		watchers = append(watchers, namedWatcher{repo: r.Name, w: rs.Factory})

		login := s.factoryOf(r)
		first := len(snap.Issues)
		for _, is := range r.src.issues {
			l := s.savedLane(is, r, login, now)
			s.handOver(r, &l)
			l.Repo = r.Name
			// What the factory is doing with it, while a step runs on it,
			// before it has posted anything to say so (#948). A step whose
			// agent hasn't started isn't doing it yet.
			for _, step := range rs.Factory.Steps {
				if l.Open && step.Issue == l.Number && !queued(step) {
					l.Doing = step.Doing
					if since, ok := waits[l.Number]; ok {
						l.Waits = &since
					}
				}
			}
			s.presentPlanSources(&l, r.src.comments[is.Number].comments, login)
			s.presentPreviews(&l)
			s.presentComparison(&l)
			for k := range l.Events {
				l.Events[k].Repo = r.Name
			}
			// Each card in Needs you links to the same card on /act, when the
			// dashboard serves it.
			if l.Waiting != nil && s.Access != nil {
				l.Waiting.ActURL = actURL(r.Name, l.Number)
			}
			if l.Waiting != nil && l.Waiting.PR != 0 {
				if p, ok := r.src.pulls[l.Waiting.PR]; ok {
					l.Waiting.Now = &p
				}
			}
			if l.Stage == StageMerged && l.PR != 0 {
				m, checked := r.src.merges[l.PR]
				for i, t := range []*Totals{&snap.Totals, &rs.Totals} {
					t.Merged++
					if l.ByHand {
						t.ByHand++
					}
					if checked {
						t.MergesChecked++
						if !m.green {
							t.BadMerges++
							// The page's own totals name another repository's
							// pull request with its repository.
							ref := issueRef(r.Name, r.Name, l.PR)
							if i == 0 {
								ref = issueRef(r.Name, primary.Name, l.PR)
							}
							t.BadMergeRefs = append(t.BadMergeRefs, ref)
						}
					}
				}
			}
			snap.Issues = append(snap.Issues, l)
		}
		planSteps(snap.Issues[first:])
		for _, run := range r.src.runs {
			if run.Name == "gate" {
				rs.Gate = r.runRef(run)
				break
			}
		}
		if set := r.src.receipts; set != nil {
			run := set.run
			// A set restored from a snapshot saved without its run's times
			// takes them from the runs read since, when its run is among them.
			if run.UpdatedAt == "" {
				for _, known := range r.src.runs {
					if known.ID == run.ID {
						run = known
						break
					}
				}
			}
			rs.Receipts = r.runRef(run)
			if i == 0 {
				snap.Receipts = rs.Receipts
			}
			for _, ps := range r.src.projects {
				rep := set.reports[path.Base(ps.dir)]
				p := projectOf(ps, rep)
				p.Repo = r.Name
				p.Reader = ps.reader
				p.Poster = s.postersFor(ps.reader)
				p.ReaderEvidence = s.readerEvidenceFor(ps.reader)
				p.Graph = rep != nil && (ready[ps.key] || s.cached(ps.key))
				snap.Projects = append(snap.Projects, p)
				rs.Projects++
				snap.Totals.Projects++
				rs.Totals.Projects++
				if rep == nil {
					continue
				}
				for _, pin := range rep.Pins {
					pins[pin.Want] = true
					repoPins[pin.Want] = true
					if p.Factory {
						built[pin.Want] = true
					}
				}
				// The fleet counts a model its repositories share once, and
				// each repository counts it once too.
				for _, c := range []struct {
					t    *Totals
					seen map[string]bool
				}{{&snap.Totals, models}, {&rs.Totals, repoModels}} {
					t := c.t
					t.Proved += p.Verified
					countLock(t, rep)
					if c.seen[ps.key] {
						continue
					}
					c.seen[ps.key] = true
					t.Models++
					t.States += p.States
					t.Witnesses += len(p.Witnesses)
					for _, b := range p.Bugs {
						t.Bugs++
						if b.Caught {
							t.BugsCaught++
						}
					}
				}
			}
		}
		rs.Totals.Statements = len(repoPins)
		for k, run := range r.src.runs {
			if k >= 12 || run.Name != "gate" {
				continue
			}
			state := r.src.gates[run.ID]
			e := Event{At: parseTime(run.UpdatedAt), Repo: r.Name, Who: WhoCI, Kind: run.Status, Text: "gate " + runWords(run, state) + " on " + run.HeadSHA[:7]}
			if run.Conclusion != "" {
				e.Kind = run.Conclusion
			}
			switch state {
			case gateRefused:
				e.Kind = "unstarted"
			case gateSkipped:
				e.Kind, e.Text = "skipped", e.Text+", which changed only docs"
			}
			snap.Activity = append(snap.Activity, e)
		}
		if i > 0 {
			rs.Decisions, rs.who = journalDecisions(r.src.graph)
			rs.Totals.Decisions = rs.Decisions.Total
		}
		for _, n := range r.src.plans {
			for _, t := range []*Totals{&snap.Totals, &rs.Totals} {
				t.Tested++
				t.Tests += n
			}
		}
		snap.Repos = append(snap.Repos, rs)
	}
	snap.Totals.Statements, snap.Who.Built = len(pins), len(built)
	for _, p := range snap.Projects {
		if (p.Repo == "" || p.Repo == primary.Name) && strings.HasPrefix(p.Dir, "factory/") {
			snap.Who.Itself++
		}
	}
	sort.SliceStable(snap.Issues, func(i, j int) bool { return snap.Issues[i].Opened.After(snap.Issues[j].Opened) })
	snap.Factory = combined(snap.Repos)
	snap.Now = nowLine(watchers, snap.Issues, primary.Name)
	if len(snap.Repos) > 1 {
		snap.NowBy = nowBy(watchers, snap.Issues, snap.Repos, primary.Name)
	}

	// An issue without a language label was written in the project's
	// language: the repository's default when it was made.
	langs := map[string]string{}
	for _, p := range snap.Projects {
		langs[p.Repo+"/"+p.Dir] = p.Language
	}
	for i := range snap.Issues {
		if l := &snap.Issues[i]; l.Language == "" {
			l.Language = langs[l.Repo+"/"+l.Project]
		}
	}

	if len(primary.src.commits) > 0 {
		c := primary.src.commits[0]
		m := &MainState{SHA: c.SHA, Title: firstLine(c.Commit.Message), By: author(c), At: parseTime(c.Commit.Committer.Date)}
		for _, run := range primary.src.runs {
			if run.Name == "gate" && run.HeadSHA == c.SHA {
				m.Gate = primary.runRef(run)
				break
			}
		}
		snap.Main = m
	}

	decisions := ParseLog(primary.src.log)
	snap.Decisions = Decisions{Total: len(decisions), Status: map[string]int{}, Who: map[string]int{}, Latest: []Decision{}, Graph: primary.src.graph}
	for i := len(decisions) - 1; i >= 0; i-- {
		d := decisions[i]
		snap.Decisions.Status[d.Status]++
		snap.Decisions.Who[d.Who]++
		if len(snap.Decisions.Latest) < 12 {
			snap.Decisions.Latest = append(snap.Decisions.Latest, d)
		}
		if d.Who == "@gitdek" && d.Status == "ratified" {
			snap.Who.Ratified++
		}
		if d.Status == "decided" {
			snap.Who.Logged++
		}
	}
	snap.Totals.Decisions = len(decisions)
	if len(snap.Repos) > 0 {
		snap.Repos[0].Totals.Decisions = len(decisions) // the log is the primary repository's
	}
	snap.Slices = ParseSlices(primary.src.readme, primary.src.prd)
	for _, sl := range snap.Slices {
		if sl.Status == "done" {
			snap.Who.Slices++
		}
	}

	for _, l := range snap.Issues {
		for _, e := range l.Events {
			if e.Who == WhoPerson && e.Kind == factory.Ratify {
				snap.Who.Ratifications++
			}
			snap.Activity = append(snap.Activity, e)
		}
		snap.Who.Answered += l.Answers
		// A merged pull request, as the totals count one (#861).
		if l.Stage == StageMerged && l.PR != 0 {
			snap.Who.Merged++
		}
	}
	for i, c := range primary.src.commits {
		by := author(c)
		if strings.HasSuffix(by, "[bot]") {
			snap.Who.BotCommits++
		} else {
			snap.Who.Commits++
		}
		if i < 12 {
			snap.Activity = append(snap.Activity, Event{At: parseTime(c.Commit.Committer.Date), Repo: primary.Name, Who: "commit", By: by, Kind: c.SHA[:7], Text: firstLine(c.Commit.Message)})
		}
	}
	sort.SliceStable(snap.Activity, func(i, j int) bool { return snap.Activity[i].At.After(snap.Activity[j].At) })
	if len(snap.Activity) > 40 {
		snap.Activity = snap.Activity[:40]
	}

	// The numbers row, for everything and for each repository from its own
	// totals, which the page shows when that repository is chosen (#152).
	snap.Tiles = Tiles(snap.Totals, snap.Who)
	for i := range snap.Repos {
		who := snap.Who
		if snap.Repos[i].Decisions != nil {
			who = snap.Repos[i].who
		}
		snap.Repos[i].Tiles = Tiles(snap.Repos[i].Totals, who)
	}
	return snap
}

// componentAssurance is what a project's explicit components earned for its
// code: proved, with how many components a proof qualifies; tested in every
// state, when every passing conformance check reached every state its model
// has; tested otherwise, with the most states one reached; or unchecked, when
// no component earned any of those.
func componentAssurance(r *verify.Report) (assurance string, proved int, visited int64) {
	c := r.Components
	if c == nil {
		return "unchecked", 0, 0
	}
	for _, p := range c.Proofs {
		if p.Status == "proved" {
			proved++
		}
	}
	if proved > 0 {
		return "proved", proved, 0
	}
	assurance = "unchecked"
	for _, e := range c.Conformance {
		coverage := r.ComponentCoverage(e)
		if !coverage.Checked {
			continue
		}
		visited = max(visited, e.Result.States)
		switch {
		case assurance == "unchecked" && coverage.Qualification() == "tested in every state":
			assurance = "tested in every state"
		case coverage.Qualification() != "tested in every state":
			assurance = "tested"
		}
	}
	if assurance == "tested" && r.Sampled() {
		assurance = "tested (sampled)"
	}
	return assurance, 0, visited
}

// journalDecisions are a repository's decisions as its journal's graph
// holds them, for a repository whose log isn't read: the newest twelve, the
// counts by status and by who, and who made the calls, for its decisions
// tile. A repository without a journal has none.
func journalDecisions(g *DecisionGraph) (*Decisions, Who) {
	d := &Decisions{Status: map[string]int{}, Who: map[string]int{}, Latest: []Decision{}, Graph: g}
	var who Who
	if g == nil {
		return d, who
	}
	d.Total = len(g.Nodes)
	for i := len(g.Nodes) - 1; i >= 0; i-- {
		n := g.Nodes[i]
		d.Status[n.Status]++
		d.Who[n.Who]++
		if len(d.Latest) < 12 {
			d.Latest = append(d.Latest, Decision{ID: n.ID, Date: n.Date, Door: n.Door, Status: n.Status, Text: n.Text, Who: n.Who})
		}
		if n.Who == "@gitdek" && n.Status == "ratified" {
			who.Ratified++
		}
		if n.Status == "decided" {
			who.Logged++
		}
	}
	return d, who
}

// runsOf reads checks only from the run named by the headline issue's step
// in the selected watcher's status. An unpublished or unavailable run has
// no checks; another step or an earlier directory cannot supply them.
func runsOf(work, repo string, w Watcher) ([]RunMark, string) {
	prefix, _ := stepFiles(w.Doing)
	if work == "" || !w.Running || w.Issue == 0 || prefix == "" {
		return nil, ""
	}
	for _, step := range w.Steps {
		if step.Issue != w.Issue || step.Doing != w.Doing {
			continue
		}
		if dir := stepDir(work, repo, step); dir != "" {
			return readRuns(dir, step.Doing)
		}
		break
	}
	return nil, runsKindOf(w.Doing)
}

// namedWatcher is a repository's watcher.
type namedWatcher struct {
	repo string
	w    Watcher
}

// namedStep is a step a repository's watcher is running.
type namedStep struct {
	repo string
	Step
}

// stepWords say what a step is doing, in a headline that names several.
var stepWords = map[string]string{"building": "building", "waiting for checks": "waiting for checks on", "formalizing": "drafting", "answering": "answering", "ratifying": "committing the ratification on"}

// stepsLine names every step, grouped by what each is doing, as "Building
// #148 and #150 · drafting #152". The steps come longest-running first, so
// the groups come in the order of their longest-running step, and each
// group's issues longest-running first.
func stepsLine(steps []namedStep, primary string) string {
	var words []string
	refs := map[string][]string{}
	for _, st := range steps {
		word := stepWords[st.Doing]
		if word == "" {
			word = st.Doing
		}
		if refs[word] == nil {
			words = append(words, word)
		}
		refs[word] = append(refs[word], issueRef(st.repo, primary, st.Issue))
	}
	parts := make([]string, len(words))
	for i, word := range words {
		parts[i] = word + " " + andList(refs[word])
	}
	line := strings.Join(parts, " · ")
	return strings.ToUpper(line[:1]) + line[1:]
}

// queued says a step's agent hasn't started: the watcher names a step's run
// only once its agent's directory exists, just before the agent starts, so
// an agent's step with no run waits for one of the factory's agent slots, or
// for a moment before or after one. An issue's lane says so by its stage,
// not by what the step will do (#948). The headline still counts such a
// step as running, as #158's plan has it, unless its watcher records that
// it waits for a slot (#958).
func queued(step Step) bool {
	prefix, _ := stepFiles(step.Doing)
	return prefix != "" && step.Run == "" && step.Ended == nil
}

// issueRefs names the steps' issues, as a sentence lists them.
func issueRefs(steps []namedStep, primary string) string {
	refs := make([]string, len(steps))
	for i, st := range steps {
		refs[i] = issueRef(st.repo, primary, st.Issue)
	}
	return andList(refs)
}

// andList joins words as a sentence lists them: "a", "a and b", or "a, b
// and c".
func andList(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// combined is the factory as the page's top bar shows it: on when any
// watcher runs, and working on whatever one of them is working on.
func combined(repos []RepoState) Watcher {
	var on *Watcher
	for i := range repos {
		w := repos[i].Factory
		switch {
		case w.Running && w.Doing != "":
			return w
		case w.Running && on == nil:
			on = &repos[i].Factory
		}
	}
	if on != nil {
		return *on
	}
	if len(repos) > 0 {
		return repos[0].Factory
	}
	return Watcher{}
}

// issueRef names an issue: #5 in Invariant's own repository, and
// copythis-ad#1 in another.
func issueRef(repo, primary string, n int) string {
	if repo == "" || repo == primary {
		return fmt.Sprintf("#%d", n)
	}
	return fmt.Sprintf("%s#%d", path.Base(repo), n)
}

func projectOf(ps projectSource, r *verify.Report) Project {
	p := Project{
		Dir: ps.dir, Name: ps.manifest.Name, Language: ps.manifest.Language, Bounds: ps.lock.Bounds,
		Model: ps.key, Statements: []Statement{}, Witnesses: []Witness{}, Bugs: []Bug{}, Coverage: []verify.Coverage{},
	}
	if p.Language == "" {
		p.Language = "go"
	}
	if r == nil {
		p.ReceiptMissing = true
		return p
	}
	p.Name, p.Passed = r.Project, r.Passed
	p.States, p.Depth, p.Bounds = r.Design.DistinctStates, r.Design.Depth, r.Bounds
	p.Decision, p.Fingerprint = r.Decision, r.Fingerprint
	for _, pin := range r.Pins {
		p.Statements = append(p.Statements, Statement{Name: pin.Name, Kind: pin.Kind, Says: pin.Says})
	}
	for _, w := range r.Witnesses {
		p.Witnesses = append(p.Witnesses, Witness{Name: w.Name, Says: w.Says, Reached: w.Reached, Steps: w.Steps})
	}
	for _, b := range r.Bugs {
		message := ""
		if b.Replay != nil {
			message = b.Replay.Message
		}
		bug := Bug{Name: b.Name, Label: b.Label, Says: b.Says, Violated: b.Violated, Steps: b.Steps, Caught: b.Caught, CodeBehavior: b.CodeBehavior, ReplayStatus: b.ReplayStatus(), ReplayMessage: message}
		if r.Application != nil {
			for _, replay := range r.Application.BugReplays {
				if replay.Bug == b.Name || replay.Evidence.Request != nil && replay.Evidence.Request.Bug.Name == b.Name {
					bug.ApplicationReplays = append(bug.ApplicationReplays, replay)
				}
			}
		}
		p.Bugs = append(p.Bugs, bug)
	}
	p.Assurance = r.CodeAssurance()
	p.Coverage = r.Coverage()
	if p.Assurance == "tested against the model" {
		p.Assurance = "tested"
		if r.Conformance != nil {
			if coverage := r.ConformanceCoverage(); coverage.Checked {
				p.Assurance = coverage.Qualification()
			}
		}
		if r.Sampled() {
			p.Assurance = "tested (sampled)"
		}
	}
	if a := r.Agreement; a != nil {
		p.Visited = a.States
	}
	if c := r.Conformance; c != nil {
		p.Visited = int64(c.States)
	}
	if c := r.Code; c != nil {
		p.Verifier, p.Unverified = c.Verifier, c.Unverified
		if p.Assurance == "proved" {
			p.Verified = len(c.Functions)
		}
	}
	// A receipt with explicit components says what each one earned. The page
	// says what the code earned, in the words it uses for every project, and
	// never "unchecked" for code that ran against the model (#780).
	if p.Assurance == "component evidence" {
		p.Assurance, p.Verified, p.Visited = componentAssurance(r)
	}
	if rt := r.Ratified; rt != nil {
		p.Ratified = &Provenance{By: rt.By, At: rt.At, Issue: rt.Issue, Previous: rt.Previous}
		p.Factory = rt.Issue > 0
	}
	return p
}

// countLock counts a project's lock in t when the gate checked it against
// its ratification: a comment, or, for a lock ratified by hand, a person's
// ratify line in the journal (D-0208). It's a bad lock when it isn't the
// proposal its ratification names.
func countLock(t *Totals, rep *verify.Report) {
	if rep.Ratified == nil && rep.Journal == nil {
		return
	}
	t.LocksChecked++
	if !rep.RatificationMatches() {
		t.BadLocks++
	}
}

// nowLine says what the factory is doing, or what it's waiting for.
// nowBy is each repository's own headline: what its watcher and its issues
// alone would put there. A page that shows one repository shows its line.
func nowBy(ws []namedWatcher, issues []Issue, repos []RepoState, primary string) map[string]Now {
	out := map[string]Now{}
	for _, rs := range repos {
		var its []namedWatcher
		for _, nw := range ws {
			if nw.repo == rs.Name {
				its = append(its, nw)
			}
		}
		var theirs []Issue
		for _, is := range issues {
			if is.Repo == rs.Name {
				theirs = append(theirs, is)
			}
		}
		out[rs.Name] = nowLine(its, theirs, primary)
	}
	return out
}

// betweenSteps is how long an open issue can sit in a stage with no step
// running before the headline stops calling it work in progress.
var betweenSteps = map[string]time.Duration{StageBuilding: 30 * time.Minute, StageGate: 3 * time.Hour, StageQueued: 30 * time.Minute}

func nowLine(ws []namedWatcher, issues []Issue, primary string) Now {
	find := func(repo string, n int) *Issue {
		for i := range issues {
			if issues[i].Number == n && (issues[i].Repo == repo || issues[i].Repo == "") {
				return &issues[i]
			}
		}
		return nil
	}
	running := false
	// Every step that's doing something, in every watcher here,
	// longest-running first (D-0113), and apart from them, the steps whose
	// Codex run waits for its turn (#948), and those that wait for one of
	// their watcher's agent slots (#958), which aren't running yet.
	var steps, waiting, slotted []namedStep
	for _, nw := range ws {
		running = running || nw.w.Running
		for _, step := range nw.w.doing() {
			switch {
			case slices.Contains(nw.w.Waiting, step.Issue):
				waiting = append(waiting, namedStep{repo: nw.repo, Step: step})
			case slices.Contains(nw.w.SlotWaits, step.Issue):
				slotted = append(slotted, namedStep{repo: nw.repo, Step: step})
			default:
				steps = append(steps, namedStep{repo: nw.repo, Step: step})
			}
		}
	}
	for _, list := range [][]namedStep{steps, waiting, slotted} {
		sort.SliceStable(list, func(i, j int) bool { return list[i].Since.Before(list[j].Since) })
	}
	if len(steps) > 0 || len(waiting) > 0 || len(slotted) > 0 {
		// The longest-running step leads, or else the longest-waiting for
		// Codex's turn, or else for a slot.
		lead := steps
		if len(lead) == 0 {
			lead = waiting
		}
		if len(lead) == 0 {
			lead = slotted
		}
		st := lead[0]
		ref := issueRef(st.repo, primary, st.Issue)
		n := Now{Issue: st.Issue, Repo: st.repo, WaitingOn: WhoFactory, Stage: StageBuilding, Running: len(steps), Waiting: len(waiting), SlotWaits: len(slotted)}
		if !st.Since.IsZero() {
			since := st.Since
			n.Since = &since
		}
		switch st.Doing {
		case "formalizing":
			n.Headline, n.Stage = "Drafting what must be true for "+ref, StageQueued
		case "answering":
			n.Headline, n.Stage = "Drafting again with the answers on "+ref, StageAsking
		case "ratifying":
			n.Headline, n.Stage = "Committing the ratification on "+ref, StageRatifying
		case "waiting for checks":
			n.Headline = "Waiting for checks on " + ref
		default:
			n.Headline = "Writing the code for " + ref
		}
		// Several steps share the headline, and no one issue's title is
		// the detail. Those that wait for Codex's turn, or for an agent
		// slot, say so.
		var apart []string
		if len(waiting) > 0 {
			apart = append(apart, "waiting for Codex's turn on "+issueRefs(waiting, primary))
		}
		if len(slotted) > 0 {
			apart = append(apart, "waiting for a slot on "+issueRefs(slotted, primary))
		}
		switch {
		case len(steps) == 0:
			line := strings.Join(apart, " · ")
			n.Headline = strings.ToUpper(line[:1]) + line[1:]
			if len(waiting)+len(slotted) == 1 {
				if is := find(st.repo, st.Issue); is != nil {
					n.Detail = is.Title
				}
			}
		case len(steps) > 1 || len(apart) > 0:
			n.Headline = strings.Join(append([]string{stepsLine(steps, primary)}, apart...), " · ")
		default:
			if is := find(st.repo, st.Issue); is != nil {
				n.Detail = is.Title
			}
		}
		return n
	}
	// Only the factory's own work takes the headline. What waits on a person
	// is in Needs you, which the headline counts, so a held issue doesn't
	// take the page's biggest words (D-0098).
	order := []string{StageBuilding, StageGate, StageQueued}
	for _, stage := range order {
		for _, is := range issues {
			// A plan's issue waits on its step, and one the factory has
			// stopped on waits on a person: neither is between steps.
			if !is.Open || is.Stage != stage || is.Plan != nil || is.Waiting != nil && is.Waiting.Kind == KindStopped {
				continue
			}
			ref := issueRef(is.Repo, primary, is.Number)
			n := Now{Issue: is.Number, Repo: is.Repo, Detail: is.Title, Stage: stage}
			if k := len(is.Spans); k > 0 && is.Spans[k-1].Open {
				// No step is running here, so this issue is between steps.
				// The factory picks one up within a few polls, and CI's gate
				// finishes within the hour. One that has sat far longer isn't
				// being worked on: it waits on something else, such as a
				// step of its plan or a person, and doesn't take the page's
				// biggest words as work in progress.
				if span := is.Spans[k-1]; span.To.Sub(span.From) > betweenSteps[stage] {
					continue
				}
				from := is.Spans[k-1].From
				n.Since, n.WaitingOn = &from, is.Spans[k-1].Who
			}
			switch stage {
			case StageBuilding:
				n.Headline = "Writing the code for " + ref
			case StageGate:
				n.Headline = "Waiting for CI's gate on " + issueRef(is.Repo, primary, is.PR)
			case StageQueued:
				n.Headline = "Picking up " + ref
			}
			return n
		}
	}
	n := Now{Stage: "idle", Headline: "Idle, and watching for issues"}
	if !running {
		n.Headline = "Idle. The factory is switched off"
	}
	var last *Issue
	for i := range issues {
		if is := &issues[i]; is.Stage == StageMerged && is.Closed != nil && (last == nil || is.Closed.After(*last.Closed)) {
			last = is
		}
	}
	if last != nil {
		n.Issue, n.Repo, n.Detail, n.Since = last.Number, last.Repo, last.Title, last.Closed
	}
	return n
}

func (r *Repo) runRef(run github.Run) *RunRef {
	state := r.src.gates[run.ID]
	return &RunRef{ID: run.ID, SHA: run.HeadSHA, Title: run.DisplayTitle, Status: run.Status, Conclusion: run.Conclusion,
		Started: parseTime(run.StartedAt), Updated: parseTime(run.UpdatedAt), NotStarted: state == gateRefused, Skipped: state == gateSkipped}
}

// runWords says how a gate run went, given whether its gate ran.
func runWords(run github.Run, state string) string {
	switch {
	case run.Status != "completed":
		return "running"
	case run.Conclusion == "cancelled":
		return "cancelled"
	case state == gateRefused:
		return "didn't start"
	case state == gateSkipped:
		return "skipped"
	case run.Conclusion == "success":
		return "passed"
	case run.Conclusion == "failure":
		return "failed"
	}
	return strings.ReplaceAll(run.Conclusion, "_", " ")
}

// readGates looks up whether the gate ran in each finished run the page
// shows: the newest dozen, which include main's.
func (r *Repo) readGates(ctx context.Context) error {
	for k, run := range r.src.runs {
		if k >= 12 {
			break
		}
		if run.Name != "gate" || run.Status != "completed" || (run.Conclusion != "success" && run.Conclusion != "failure") {
			continue
		}
		if _, err := r.gateIn(ctx, run); err != nil {
			return err
		}
	}
	return nil
}

// gateIn is whether the gate ran in a finished run, looked up once.
func (r *Repo) gateIn(ctx context.Context, run github.Run) (string, error) {
	if r.src.gates == nil {
		r.src.gates = map[int64]string{}
	}
	if state, ok := r.src.gates[run.ID]; ok {
		return state, nil
	}
	jobs, err := r.GitHub.Jobs(ctx, run.ID)
	if err != nil {
		return "", err
	}
	state := gateState(jobs)
	r.src.gates[run.ID] = state
	return state, nil
}

// gateState says whether the gate ran, from a run's jobs. The gate is the job
// named after its check. Runs from before the gate had a job ahead of it
// have only that one.
func gateState(jobs []github.Job) string {
	for _, j := range jobs {
		if j.Name != "invariant/gate" {
			continue
		}
		switch {
		case j.Conclusion == "skipped":
			return gateSkipped
		case !j.Started():
			return gateRefused
		}
		return gateRan
	}
	if refused(jobs) {
		return gateRefused
	}
	return gateRan
}

// refused says whether GitHub failed a run without starting any of its jobs.
func refused(jobs []github.Job) bool {
	for _, j := range jobs {
		if j.Started() {
			return false
		}
	}
	return len(jobs) > 0
}

func author(c github.Commit) string {
	if c.Author != nil && c.Author.Login != "" {
		return c.Author.Login
	}
	return "someone"
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// queueGraph asks for a model's state graph to be drawn, once.
func (s *Server) queueGraph(j graphJob) {
	if s.Runner == nil || j.report == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.graphs[j.key] != nil || s.drawing[j.key] || time.Since(s.failed[j.key]) < 10*time.Minute {
		return
	}
	if b, err := os.ReadFile(s.graphFile(j.key)); err == nil {
		s.graphs[j.key] = b
		return
	}
	s.drawing[j.key] = true
	select {
	case s.pending <- j:
	default:
		delete(s.drawing, j.key)
	}
}

// drawGraphs has TLC dump each model's state graph, one at a time, and
// finds each known bug's counterexample on it.
func (s *Server) drawGraphs(ctx context.Context) {
	for {
		var j graphJob
		select {
		case <-ctx.Done():
			return
		case j = <-s.pending:
		}
		start := time.Now()
		gz, err := s.draw(ctx, j)
		s.mu.Lock()
		delete(s.drawing, j.key)
		if err == nil {
			s.graphs[j.key] = gz
		} else {
			s.failed[j.key] = time.Now()
		}
		s.mu.Unlock()
		if err != nil {
			s.logf("graph for %s: %v", j.source.dir, err)
			continue
		}
		s.logf("drew %s's state graph in %s", j.source.dir, time.Since(start).Round(time.Millisecond))
	}
}

func (s *Server) draw(ctx context.Context, j graphJob) ([]byte, error) {
	dir, err := os.MkdirTemp("", "invariant-graph-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	for name, text := range j.source.files {
		if err := os.WriteFile(filepath.Join(dir, name), text, 0o644); err != nil {
			return nil, err
		}
	}
	spec := ""
	for _, st := range j.source.lock.Statements {
		if st.Kind == project.Spec {
			spec = st.Name
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	dot, err := s.Runner.Dump(ctx, dir, j.source.module, tlc.Config{Specification: spec, Constants: j.source.lock.Bounds})
	if err != nil {
		return nil, err
	}
	g, err := ParseDot(dot)
	if err != nil {
		return nil, err
	}
	for _, b := range j.report.Bugs {
		t, ok := j.traces[b.Trace]
		if !ok || !b.Caught {
			continue
		}
		p, action, escape := g.Trace(t)
		if len(p) == 0 {
			continue
		}
		g.Bugs = append(g.Bugs, BugPath{Name: b.Name, Label: b.Label, Says: b.Says, Violated: b.Violated, Steps: b.Steps, Path: p, Action: action, Escape: escape})
	}
	g.Compact()
	js, err := json.Marshal(g)
	if err != nil {
		return nil, err
	}
	gz, err := gzipped(js)
	if err != nil {
		return nil, err
	}
	if s.Cache != "" {
		if err := os.MkdirAll(filepath.Dir(s.graphFile(j.key)), 0o755); err == nil {
			_ = os.WriteFile(s.graphFile(j.key), gz, 0o644)
		}
	}
	return gz, nil
}

// graph is a drawn state graph, from memory or else from the cache on
// disk, which a restarted dashboard's kept snapshot can name before the
// dashboard has read it again.
func (s *Server) graph(key string) []byte {
	s.mu.RLock()
	body := s.graphs[key]
	s.mu.RUnlock()
	if body != nil || s.Cache == "" {
		return body
	}
	b, err := os.ReadFile(s.graphFile(key))
	if err != nil {
		return nil
	}
	s.mu.Lock()
	if s.graphs == nil {
		s.graphs = map[string][]byte{}
	}
	s.graphs[key] = b
	s.mu.Unlock()
	return b
}

func (s *Server) graphFile(key string) string {
	return filepath.Join(s.Cache, "graphs", key+".json.gz")
}

func (s *Server) cached(key string) bool {
	if s.Cache == "" {
		return false
	}
	_, err := os.Stat(s.graphFile(key))
	return err == nil
}

func gzipped(b []byte) ([]byte, error) {
	var out bytes.Buffer
	w, _ := gzip.NewWriterLevel(&out, gzip.BestCompression)
	if _, err := w.Write(b); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func (s *Server) logf(format string, args ...any) {
	if s.Log != nil {
		s.Log(format, args...)
	}
}

// gunzipHint is the most of a gzip trailer's size gunzip believes. Nothing
// checks the trailer until the end, and a damaged one on a few MB of gzip can
// claim 4 GiB, which the buffer would reserve and zero before the checksum
// failed. The largest state the tests store is 128 MiB (#993's review).
const gunzipHint = 256 << 20

// gunzip unzips b into a buffer of the size its trailer gives, rather than
// one that doubles past it with a copy at each step: a stored state can hold
// every source of a draft several times (#979). The size is only a hint. It
// is believed only up to what DEFLATE can expand b to and up to gunzipHint,
// and output past it grows the buffer by doubling, as without the hint.
func gunzip(b []byte) ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var out bytes.Buffer
	if n := len(b); n >= 18 {
		if size := int64(binary.LittleEndian.Uint32(b[n-4:])); size <= 1032*int64(n) {
			out.Grow(int(min(size, gunzipHint)) + bytes.MinRead)
		}
	}
	_, err = out.ReadFrom(r)
	return out.Bytes(), err
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
