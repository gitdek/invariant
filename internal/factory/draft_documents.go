package factory

import (
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/gitdek/invariant/internal/formalize"
	"github.com/gitdek/invariant/internal/repository"
)

func (f *Factory) draftDocuments(ctx context.Context, commit string, req formalize.Request, thread Thread) (*formalize.Documents, error) {
	source, err := f.Repo.DraftDocuments(ctx, commit)
	if err != nil {
		return nil, err
	}
	d := formalize.NewDocuments(source)
	available := map[string]bool{}
	for _, file := range d.Available {
		available[file.Path] = true
	}
	supplied := func(name string) {
		if !available[name] {
			d.Supplied = append(d.Supplied, name)
			available[name] = true
		}
	}
	if c := req.Current; c != nil {
		supplied(path.Join(c.Dir, c.Manifest.Module))
		supplied(path.Join(c.Dir, ".invariant/ratified.lock"))
		for name := range c.Includes {
			supplied(path.Join(c.Dir, path.Dir(c.Manifest.Module), name))
		}
		if c.View != "" {
			supplied(path.Join(c.Dir, ".invariant/view.json"))
		}
	}
	if e := req.Existing; e != nil {
		for _, name := range e.Paths {
			root := filepath.Join(e.Root, filepath.FromSlash(name))
			if err := filepath.WalkDir(root, func(p string, entry fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if entry.IsDir() || entry.Type().IsRegular() {
					rel, err := filepath.Rel(e.Root, p)
					if err != nil {
						return err
					}
					supplied(filepath.ToSlash(rel))
				}
				return nil
			}); err != nil {
				return nil, err
			}
		}
	}
	slices.Sort(d.Supplied)
	seen := map[string]bool{}
	for _, omission := range d.Omissions {
		seen[omission.Path] = true
	}
	// References on a command's line still count, even though request.md
	// leaves that line out of the agent's instructions.
	text := thread.Issue.Title + "\n" + thread.Issue.Body
	for _, message := range thread.People {
		text += "\n" + message.Body
	}
	for _, name := range documentReferences(text, req.Repo) {
		if seen[name] || available[name] || name == projectLine(req.Body) {
			continue
		}
		seen[name] = true
		d.Omissions = append(d.Omissions, repository.DraftOmission{Path: name, Reason: "referenced in the issue or discussion, but not supplied to this draft"})
	}
	return d, nil
}

var documentURL = regexp.MustCompile("(?i)[a-z][a-z0-9+.-]*://[^\\s<>`]+")
var documentLink = regexp.MustCompile(`\[([^\]\n]*)\]\(\s*(?:<([^>\n]+)>|([^\s)]+))(?:\s+"[^"\n]*")?\s*\)`)
var documentCode = regexp.MustCompile("`([^`\\n]+)`")
var documentLine = regexp.MustCompile(`:[0-9]+(?::[0-9]+)?(?:-[0-9]+(?::[0-9]+)?)?$`)

// References are observations, never instructions to fetch a URL or read an
// undeclared file. Remove URLs before scanning prose so external URL paths
// cannot turn into repository references.
func documentReferences(text, repo string) []string {
	var names []string
	add := func(value string, explicit bool) {
		value = strings.TrimSpace(value)
		if strings.Contains(value, "://") || strings.HasPrefix(value, "//") {
			return
		}
		value, _, _ = strings.Cut(value, "#")
		value, _, _ = strings.Cut(value, "?")
		value = documentLine.ReplaceAllString(value, "")
		if u, err := url.Parse(value); err == nil && u.IsAbs() {
			return
		}
		value = strings.TrimSuffix(value, "/")
		if value == "" || value == "/invariant" || strings.HasPrefix(value, "/invariant ") || strings.ContainsFunc(value, unicode.IsControl) {
			return
		}
		// Compare safe relative spellings with the committed paths. Keep an
		// escaping or absolute reference intact so it cannot alias a supplied file.
		if clean := path.Clean(value); !path.IsAbs(value) && clean != ".." && !strings.HasPrefix(clean, "../") {
			value = clean
		}
		if value == "." {
			return
		}
		if !explicit && !strings.Contains(value, "/") && path.Ext(value) == "" && value != "README" && value != "Dockerfile" && value != "Makefile" {
			return
		}
		if !slices.Contains(names, value) {
			names = append(names, value)
		}
	}
	fromURL := func(raw string) {
		raw = strings.TrimRight(raw, ".,;:!?)]}\"'")
		u, err := url.Parse(raw)
		if err == nil && (u.Scheme == "https" || u.Scheme == "http") && strings.EqualFold(u.Host, "github.com") && u.User == nil {
			parts := strings.Split(strings.TrimPrefix(u.EscapedPath(), "/"), "/")
			if len(parts) >= 5 && strings.EqualFold(strings.Join(parts[:2], "/"), repo) && parts[2] == "blob" {
				if name, err := url.PathUnescape(strings.Join(parts[4:], "/")); err == nil {
					add(name, true)
				}
			}
		}
	}
	text = documentLink.ReplaceAllStringFunc(text, func(link string) string {
		parts := documentLink.FindStringSubmatch(link)
		value := parts[2]
		if value == "" {
			value = parts[3]
		}
		if strings.Contains(value, "://") {
			fromURL(value)
		} else if decoded, err := url.PathUnescape(value); err == nil {
			add(decoded, true)
		}
		return " "
	})
	text = documentURL.ReplaceAllStringFunc(text, func(raw string) string {
		fromURL(raw)
		return " "
	})
	text = documentCode.ReplaceAllStringFunc(text, func(code string) string {
		add(strings.Trim(code, "`"), true)
		return " "
	})
	for _, word := range strings.Fields(text) {
		word = strings.TrimLeft(word, "`\"',;:!?()[]{}<>")
		add(strings.TrimRight(word, "`\"'.,;:!?()[]{}<>"), false)
	}
	return names
}

func documentsNotRead(p *formalize.Proposal) string {
	if p == nil || p.Documents == nil || len(p.Documents.Omissions) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("**Documents not read**\n\nThese paths were unavailable to this draft. Availability records what was supplied, not whether the agent read it.\n\n")
	for _, omission := range p.Documents.Omissions {
		fmt.Fprintf(&b, "- %s: %s\n", tableLiteral(omission.Path), tableLiteral(omission.Reason))
	}
	b.WriteByte('\n')
	return b.String()
}
