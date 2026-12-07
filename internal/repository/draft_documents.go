package repository

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const DraftDocumentLimit = 256 << 10
const DraftDocumentsLimit = 1 << 20

// DraftDocuments is source material for a modeled draft, not repository-check
// authority. Its omissions include an unreadable manifest even when no issue
// mentioned it. Document bytes are never part of publication metadata.
type DraftDocuments struct {
	Commit    string          `json:"commit"`
	Documents []DraftDocument `json:"documents,omitempty"`
	Omissions []DraftOmission `json:"omissions,omitempty"`
	// tree is every path the commit holds, so a reference that only looks
	// like a path can be told from a committed file or directory.
	tree map[string]treeEntry
}

// Committed reports whether the source commit has an entry at name, and
// whether that entry is a directory. It reads nothing: references are
// compared with the tree, never fetched.
func (d *DraftDocuments) Committed(name string) (found, directory bool) {
	if d == nil {
		return false, false
	}
	e, ok := d.tree[name]
	return ok, ok && e.directory()
}

type DraftDocument struct {
	Path string `json:"path"`
	Text []byte `json:"-"`
}

type DraftOmission struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// ReadDraftDocuments reads one already resolved commit. An absent manifest
// adds no context; invalid content is an omission. Object-store, process and
// cancellation failures stop the caller instead of masquerading as absence.
func ReadDraftDocuments(ctx context.Context, checkout, commit string) (*DraftDocuments, error) {
	if !objectID(commit) {
		return nil, fmt.Errorf("draft documents need a resolved commit: %q", commit)
	}
	listing, err := readGit(ctx, checkout, "ls-tree", "-r", "-t", "-z", "--full-tree", commit)
	if err != nil {
		return nil, err
	}
	entries, err := parseTree(listing)
	if err != nil {
		return nil, err
	}
	s := &Snapshot{commit: commit, checkout: checkout, entries: entries}
	d := &DraftDocuments{Commit: commit, tree: entries}
	data, reason, err := s.draftText(ctx, Path)
	if err != nil {
		return nil, err
	}
	if reason != "" {
		if reason != "missing from the source commit" {
			d.Omissions = append(d.Omissions, DraftOmission{Path, reason})
		}
		return d, nil
	}
	names, err := draftDeclarations(data)
	if err != nil {
		d.Omissions = append(d.Omissions, DraftOmission{Path, "malformed manifest: " + err.Error()})
		return d, nil
	}
	seen, total := map[string]bool{}, 0
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		data, reason, err := s.draftText(ctx, name)
		if err != nil {
			return nil, err
		}
		if reason == "" && len(data) > DraftDocumentsLimit-total {
			reason = "exceeds the 1 MiB total document limit"
		}
		if reason != "" {
			d.Omissions = append(d.Omissions, DraftOmission{name, reason})
			continue
		}
		total += len(data)
		d.Documents = append(d.Documents, DraftDocument{Path: name, Text: data})
	}
	return d, ctx.Err()
}

func (s *Snapshot) draftText(ctx context.Context, name string) ([]byte, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if err := validatePath(name, false, false); err != nil {
		return nil, "unsafe path: must stay inside the repository with a clean relative name", nil
	}
	components := strings.Split(name, "/")
	for i := range components {
		e, exists := s.entries[strings.Join(components[:i+1], "/")]
		if !exists {
			return nil, "missing from the source commit", nil
		}
		if e.mode == "120000" || e.mode == "160000" || e.kind == "commit" {
			return nil, "a link or linked ancestor is not a regular document", nil
		}
		if i < len(components)-1 && !e.directory() {
			return nil, "an ancestor is not a directory", nil
		}
	}
	e := s.entries[name]
	if !e.regular() {
		return nil, "a directory or other non-regular entry is not a document", nil
	}
	size, err := readGit(ctx, s.checkout, "cat-file", "-s", e.oid)
	if err != nil {
		return nil, "", err
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(size)), 10, 64)
	if err != nil || n < 0 {
		return nil, "", fmt.Errorf("invalid Git blob size for %q", name)
	}
	if n > DraftDocumentLimit {
		return nil, "exceeds the 256 KiB file size limit", nil
	}
	data, err := readGit(ctx, s.checkout, "cat-file", "blob", e.oid)
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) != n {
		return nil, "", fmt.Errorf("Git blob size changed for %q", name)
	}
	if !utf8.Valid(data) {
		return nil, "not valid UTF-8 text", nil
	}
	for _, r := range string(data) {
		if unicode.IsControl(r) && r != '\t' && r != '\n' && r != '\r' {
			return nil, "non-text content: NUL or a control character", nil
		}
	}
	return data, "", ctx.Err()
}

// Only current_state is interpreted. Drafting does not validate commands,
// images, parts or ownership, and never activates repository checks.
func draftDeclarations(data []byte) ([]string, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	first, err := d.Token()
	if err != nil || first != json.Delim('{') {
		return nil, fmt.Errorf("expected a JSON object")
	}
	seen := map[string]bool{}
	var names []string
	for d.More() {
		token, err := d.Token()
		if err != nil {
			return nil, fmt.Errorf("invalid JSON object")
		}
		key, ok := token.(string)
		if !ok || seen[key] {
			return nil, fmt.Errorf("duplicate or invalid field")
		}
		seen[key] = true
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return nil, fmt.Errorf("invalid JSON value")
		}
		if key == "current_state" {
			var entries []json.RawMessage
			if len(value) == 0 || value[0] != '[' || json.Unmarshal(value, &entries) != nil {
				return nil, fmt.Errorf("current_state must be an array of paths")
			}
			for _, entry := range entries {
				var name string
				if len(entry) == 0 || entry[0] != '"' || json.Unmarshal(entry, &name) != nil {
					return nil, fmt.Errorf("current_state entries must be strings")
				}
				names = append(names, name)
			}
		}
	}
	if _, err := d.Token(); err != nil {
		return nil, fmt.Errorf("incomplete JSON object")
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, fmt.Errorf("unexpected data after JSON object")
	}
	return names, nil
}
