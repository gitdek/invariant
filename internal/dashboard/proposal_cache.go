package dashboard

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Proposal and option evidence share storage, not validation. The complete
// detached record keys work within this process; the rendered page still owns
// the published identity. mu orders builds, saves and snapshot retirement.
// Publication takes acted.mu, then this mutex, then Server.mu. HTTP readers
// only take Server.mu and keep immutable page bytes after releasing it.
type proposalCache struct {
	mu                                             sync.Mutex
	entries                                        map[string]*proposalEntry
	drafts                                         map[string]*savedDraftEntry
	resolved                                       map[string]savedDraftResolution
	retryDrafts                                    map[string]savedDraftEvidence
	comparisonBuilds, previewBuilds, writeAttempts uint64
}

type proposalEntry struct {
	directory  string
	storageKey string // retained sources can outlive their generated presentations
	// record is the detached evidence the cache file holds. Only writing that
	// file reads it, so it is let go once the file is written, or at once
	// with no cache: kept, it held every source of a saved draft again for
	// the server's life (#979). A failed write keeps it for the retry.
	record []byte
	page   readerPage
	saved  string // successful destination; an empty or failed save stays retryable
}

type proposalKind[T any] struct {
	directory, format, template string
	render                      func(T) readerPage
	withProblem                 func(T, string) T
}

func (s *Server) proposalCacheWork() (uint64, uint64, uint64) {
	s.proposals.mu.Lock()
	defer s.proposals.mu.Unlock()
	return s.proposals.comparisonBuilds, s.proposals.previewBuilds, s.proposals.writeAttempts
}

// inputKey is made from the hash of the exact detached record bytes, so an
// in-memory lookup neither parses nor copies a potentially large record.
func (c proposalKind[T]) inputKey(recordSHA256 string) string {
	return readerHash(readerJSON(struct {
		Kind, Format, Template, RecordSHA256 string
	}{c.directory, c.format, c.template, recordSHA256}))
}

// The caller holds proposals.mu for all builds and entry operations.
func (c proposalKind[T]) build(s *Server, e T) readerPage {
	if c.directory == "comparisons" {
		s.proposals.comparisonBuilds++
	} else {
		s.proposals.previewBuilds++
	}
	return c.render(e)
}

func (s *Server) installProposal(input string, entry *proposalEntry) {
	if s.proposals.entries == nil {
		s.proposals.entries = map[string]*proposalEntry{}
	}
	s.proposals.entries[input] = entry
	key := strings.TrimPrefix(entry.page.presentation.Fingerprint, "sha256:")
	s.mu.Lock()
	if s.readers == nil {
		s.readers = map[string]readerPage{}
	}
	s.readers[key] = entry.page
	s.mu.Unlock()
}

func (s *Server) saveProposal(entry *proposalEntry) error {
	if s.Cache == "" || entry.saved == s.proposalFile(entry) {
		entry.record = nil
		return nil
	}
	if entry.record == nil {
		// Only a written file lets its record go, so this can't happen;
		// writing nothing would replace good evidence with an empty file.
		return fmt.Errorf("keeping %s evidence: its record was let go before it was written", entry.directory)
	}
	return s.writeProposal(entry, entry.record)
}

func (s *Server) proposalFile(entry *proposalEntry) string {
	key := strings.TrimPrefix(entry.page.presentation.Fingerprint, "sha256:")
	if entry.storageKey != "" {
		key = entry.storageKey
	}
	return filepath.Join(s.Cache, entry.directory, key+".json")
}

// writeProposal writes record to entry's cache file. Once it's written,
// entry keeps no record.
func (s *Server) writeProposal(entry *proposalEntry, record []byte) error {
	file := s.proposalFile(entry)
	s.proposals.writeAttempts++
	err := os.MkdirAll(filepath.Dir(file), 0o755)
	if err == nil {
		defer os.Remove(file + ".tmp")
		err = os.WriteFile(file+".tmp", record, 0o600)
	}
	if err == nil {
		err = os.Rename(file+".tmp", file)
	}
	if err != nil {
		s.logf("keeping %s evidence: %v", entry.directory, err)
		return err
	}
	entry.saved, entry.record = file, nil
	return nil
}

func (c proposalKind[T]) keepLocked(s *Server, e T) (*proposalEntry, error) {
	// A record can hold every source of a draft several times over, so it's
	// hashed and, for a page not yet built, decoded where the encoder wrote
	// it, and isn't held while the page is built (#979).
	var sum string
	var detached *T
	err := withRecord(e, func(record []byte) error {
		sum = readerHash(record)
		if s.proposals.entries[c.inputKey(sum)] != nil {
			return nil
		}
		detached = new(T)
		return decodeReaderJSON(record, detached)
	})
	if err != nil {
		return nil, err
	}
	input := c.inputKey(sum)
	if entry := s.proposals.entries[input]; entry != nil {
		s.saveProposal(entry)
		return entry, nil
	}
	shareSources(detached)
	entry := &proposalEntry{directory: c.directory, page: c.build(s, *detached)}
	if s.Cache != "" {
		// The cache file holds the same record, encoded again, as its hash
		// checks. It's written from where the encoder wrote it, and copied
		// only to retry a write that failed.
		err := withRecord(e, func(record []byte) error {
			if readerHash(record) != sum {
				return fmt.Errorf("its evidence changed while its page was built")
			}
			if s.writeProposal(entry, record) != nil {
				entry.record = bytes.Clone(record)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	s.installProposal(input, entry)
	return entry, nil
}

// shareSources points a decoded record's equal source texts at one string:
// its proposal holds each text up to four times.
func shareSources(e any) {
	switch e := e.(type) {
	case *comparisonEvidence:
		e.Proposal.ShareSources()
	case *previewEvidence:
		if e.Option.Preview != nil {
			e.Option.Preview.Model.ShareSources()
		}
	}
}

func (c proposalKind[T]) keep(s *Server, e T) *ReaderPresentation {
	s.proposals.mu.Lock()
	defer s.proposals.mu.Unlock()
	entry, err := c.keepLocked(s, e)
	if err != nil {
		// Non-JSON caller input cannot be a reusable or durable record.
		s.logf("keeping %s evidence: %v", c.directory, err)
		return nil
	}
	p := entry.page.presentation
	return &p
}

func (c proposalKind[T]) restore(s *Server, expected T, old *ReaderPresentation, problem string) *ReaderPresentation {
	s.proposals.mu.Lock()
	defer s.proposals.mu.Unlock()
	// Always read and validate the saved record and card, even when an equal
	// input was already checked in memory. That lookup grants no disk trust.
	if old != nil && old.Format == c.format {
		parts := readerPath.FindStringSubmatch(old.Page)
		if len(parts) == 3 && parts[2] == "html" {
			file := filepath.Join(s.Cache, c.directory, parts[1]+".json")
			record, err := os.ReadFile(file)
			var saved T
			if err == nil && decodeReaderJSON(record, &saved) == nil && sameReaderJSON(c.withProblem(saved, ""), expected) {
				page := c.build(s, saved)
				if page.presentation == *old {
					// The file already holds this evidence, so the entry
					// keeps no record of it (#979).
					s.installProposal(c.inputKey(readerJSONHash(saved)), &proposalEntry{directory: c.directory, page: page, saved: file})
					p := page.presentation
					return &p
				}
				if redrawn(page.presentation, *old, parts[1]) {
					// Only how the page is drawn changed (#674): the record is
					// the one its card shows, so the page serves at once as
					// it's drawn now, under its own identity. Its record is
					// written under that identity for the next restart, and
					// kept only to retry a write that failed; the old file
					// goes once the restored snapshot is saved.
					entry := &proposalEntry{directory: c.directory, page: page}
					if s.writeProposal(entry, record) != nil {
						entry.record = record
					}
					s.installProposal(c.inputKey(readerJSONHash(saved)), entry)
					p := page.presentation
					return &p
				}
			}
		}
	}
	entry, err := c.keepLocked(s, c.withProblem(expected, problem))
	if err != nil {
		s.logf("restoring %s evidence: %v", c.directory, err)
		return nil
	}
	p := entry.page.presentation
	return &p
}

// An overlapping publication may have retired a candidate between assembly
// and publication. Reinstall it from the candidate's complete snapshot before
// exposing any links, requiring the same immutable presentation.
func (c proposalKind[T]) ensure(s *Server, e T, p *ReaderPresentation) error {
	if p == nil {
		return nil
	}
	if p.Format != c.format {
		return fmt.Errorf("obsolete %s presentation format", c.directory)
	}
	if p.Status == "cached_evidence" {
		e = c.withProblem(e, p.Message)
	}
	entry, err := c.keepLocked(s, e)
	if err != nil {
		return err
	}
	if entry.page.presentation != *p {
		return fmt.Errorf("%s presentation differs from its snapshot evidence", c.directory)
	}
	return nil
}

func (s *Server) ensureProposals(snap Snapshot) error {
	for _, is := range snap.Issues {
		if is.Repo == "" {
			is.Repo = snap.Repo
		}
		w := is.Waiting
		if w == nil || !s.readerRepo(is.Repo) {
			continue
		}
		if w.SavedDraft != nil && w.SavedDraft.Problem == "" {
			entry := s.proposals.drafts[w.SavedDraft.Locator]
			if entry == nil || !sameReaderJSON(entry.presentation, w.SavedDraft) {
				return fmt.Errorf("saved draft differs from its authenticated record")
			}
			if err := s.saveProposal(entry.storage); err != nil {
				return err
			}
		}
		if err := comparisonCache.ensure(s, comparisonEvidence{Format: comparisonFormat, Repo: is.Repo, Issue: is.Number, Proposal: w.Proposal}, w.Reader); err != nil {
			return err
		}
		for _, q := range w.Forks {
			for _, o := range q.Options {
				if err := previewCache.ensure(s, optionEvidence(&is, q, o), o.Reader); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func proposalReferences(snap Snapshot) map[string]bool {
	live := map[string]bool{}
	add := func(p *ReaderPresentation) {
		if p != nil {
			live[strings.TrimPrefix(p.Fingerprint, "sha256:")] = true
		}
	}
	for _, is := range snap.Issues {
		if w := is.Waiting; w != nil {
			add(w.Reader)
			for _, q := range w.Forks {
				for _, o := range q.Options {
					add(o.Reader)
				}
			}
		}
	}
	for _, p := range snap.Projects {
		add(p.Reader)
	}
	return live
}

// Retire only after replacement, under proposals.mu. Receipt entries and
// sources have their own recovery policy and are never removed here.
func (s *Server) pruneProposals(snap Snapshot) {
	live := proposalReferences(snap)
	// Saved records retain every original alternative, even after its card
	// has been answered or replaced. Inline evidence keeps its old lifetime.
	for _, entry := range s.proposals.drafts {
		for _, p := range entry.pages {
			live[strings.TrimPrefix(p.Fingerprint, "sha256:")] = true
		}
	}
	s.mu.Lock()
	for input, entry := range s.proposals.entries {
		if !live[strings.TrimPrefix(entry.page.presentation.Fingerprint, "sha256:")] {
			delete(s.proposals.entries, input)
		}
	}
	for key, page := range s.readers {
		if (page.presentation.Format == comparisonFormat || page.presentation.Format == previewFormat) && !live[key] {
			delete(s.readers, key)
		}
	}
	s.mu.Unlock()
	if s.Cache == "" {
		return
	}
	for _, directory := range []string{"comparisons", "previews"} {
		dir := filepath.Join(s.Cache, directory)
		entries, err := os.ReadDir(dir)
		if err != nil {
			if !os.IsNotExist(err) {
				s.logf("reading %s cache: %v", directory, err)
			}
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			partial := strings.HasSuffix(name, ".json.tmp")
			key := strings.TrimSuffix(strings.TrimSuffix(name, ".tmp"), ".json")
			if entry.IsDir() || (!strings.HasSuffix(name, ".json") && !partial) || !readerPath.MatchString("/reader/"+key+".html") || (live[key] && !partial) {
				continue
			}
			if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
				s.logf("retiring %s evidence: %v", directory, err)
			}
		}
	}
}
