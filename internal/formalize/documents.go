package formalize

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/gitdek/invariant/internal/repository"
)

const documentIndex = "context/index.json"

// Documents records availability to a draft, never whether the agent read a
// file. The caller retains this record independently of the staged index.
type Documents struct {
	Commit    string                     `json:"commit"`
	Available []Document                 `json:"available,omitempty"`
	Supplied  []string                   `json:"supplied,omitempty"`
	Omissions []repository.DraftOmission `json:"omissions,omitempty"`
}

type Document struct {
	Path string `json:"path"`
	File string `json:"file"`
	Text []byte `json:"-"`
}

func NewDocuments(source *repository.DraftDocuments) *Documents {
	d := &Documents{Commit: source.Commit, Omissions: slices.Clone(source.Omissions)}
	for i, file := range source.Documents {
		d.Available = append(d.Available, Document{Path: file.Path,
			File: fmt.Sprintf("context/document-%04d.txt", i+1), Text: slices.Clone(file.Text)})
	}
	return d
}

// Record detaches the metadata and drops source bytes, which belong only in
// the workspace's neutral files, not in prompts or proposal markers.
func (d *Documents) Record() *Documents {
	if d == nil {
		return nil
	}
	r := *d
	r.Available = slices.Clone(d.Available)
	for i := range r.Available {
		r.Available[i].Text = nil
	}
	r.Supplied, r.Omissions = slices.Clone(d.Supplied), slices.Clone(d.Omissions)
	return &r
}

// ProposalRecord is the record a proposal carries. A capture with nothing
// available, supplied or omitted adds nothing to the proposal, so such a draft
// is published exactly as it was before #927; its run result keeps the
// commit. Legacy proposals without a capture retain nil metadata too.
func (d *Documents) ProposalRecord() *Documents {
	if d == nil || len(d.Available)+len(d.Supplied)+len(d.Omissions) == 0 {
		return nil
	}
	return d.Record()
}

func stageDocuments(ws string, d *Documents) (func(), error) {
	cleanup := func() {}
	if d == nil {
		return cleanup, nil
	}
	dir := filepath.Join(ws, "context")
	if err := os.Mkdir(dir, 0755); err != nil {
		return cleanup, err
	}
	for _, file := range d.Available {
		if err := os.WriteFile(filepath.Join(ws, file.File), file.Text, 0444); err != nil {
			return cleanup, err
		}
	}
	data, err := json.MarshalIndent(d.Record(), "", "  ")
	if err != nil {
		return cleanup, err
	}
	if err := os.WriteFile(filepath.Join(ws, documentIndex), append(data, '\n'), 0444); err != nil {
		return cleanup, err
	}
	if err := os.Chmod(dir, 0555); err != nil {
		return cleanup, err
	}
	return func() { _ = os.Chmod(dir, 0755) }, nil
}
