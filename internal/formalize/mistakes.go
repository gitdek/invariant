package formalize

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// IssueText is captured by the caller before drafting. A nil source keeps
// standalone callers' shape-only checks; an empty body is still a source.
type IssueText struct {
	Body   string    `json:"body"`
	Thread []Message `json:"thread,omitempty"`
}

func mistakeWords(s string) string { return strings.Join(strings.Fields(s), " ") }

func (s *IssueText) validateMistakes(record []Mistake) error {
	if s == nil {
		return nil
	}
	sources := []string{mistakeWords(s.Body)}
	for _, m := range s.Thread {
		sources = append(sources, mistakeWords(m.Body))
	}
	seen := map[string]bool{}
	var failures []error
	for i, m := range record {
		words := mistakeWords(m.Says)
		seen[words] = true
		found := false
		for _, source := range sources {
			found = found || strings.Contains(source, words)
		}
		if !found {
			failures = append(failures, fmt.Errorf("mistake %d: %s: absent from the issue text and every person's comment", i+1, words))
		}
	}
	for _, words := range listedMistakes(s.Body) {
		if !seen[words] {
			failures = append(failures, fmt.Errorf("missing listed mistake: %s", words))
		}
	}
	return errors.Join(failures...)
}

var (
	mistakeLabel   = regexp.MustCompile(`(?i)\bmistakes?\b`)
	mistakeHeading = regexp.MustCompile(`^ {0,3}#{1,6}[ \t]+(.*)$`)
	mistakeSetext  = regexp.MustCompile(`^ {0,3}(?:=+|-+)[ \t]*$`)
	mistakeItem    = regexp.MustCompile(`^([ \t]*)(?:[-+*]|[0-9]{1,9}[.)])[ \t]+(.*)$`)
	mistakeFence   = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(.*)$")
	mistakeRule    = regexp.MustCompile(`^ {0,3}(?:\*(?:[ \t]*\*){2,}|-(?:[ \t]*-){2,}|_(?:[ \t]*_){2,})[ \t]*$`)
)

// Only the list immediately after a mistakes heading or standalone label
// requires entries. Blank lines may separate items; a paragraph before the
// list, a new block or a fenced example cannot extend that authority.
func listedMistakes(body string) []string {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	var result []string
	fence := ""
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if f := mistakeFence.FindStringSubmatch(line); f != nil {
			if fence == "" {
				if f[1][0] != '`' || !strings.Contains(f[2], "`") {
					fence = f[1]
				}
			} else if f[1][0] == fence[0] && len(f[1]) >= len(fence) && strings.TrimSpace(f[2]) == "" {
				fence = ""
			}
			continue
		}
		if fence != "" {
			continue
		}
		label := strings.TrimSpace(line)
		marked := false
		if h := mistakeHeading.FindStringSubmatch(line); h != nil {
			label, marked = h[1], true
		} else if len(line)-len(strings.TrimLeft(line, " ")) <= 3 && !strings.HasPrefix(line, "\t") &&
			(i == 0 || strings.TrimSpace(lines[i-1]) == "") && !strings.HasPrefix(label, ">") && mistakeItem.FindStringSubmatch(line) == nil {
			if i+1 < len(lines) && mistakeSetext.MatchString(lines[i+1]) {
				marked = true
				i++
			} else {
				marked = strings.HasSuffix(label, ":")
			}
		}
		if !marked || !mistakeLabel.MatchString(label) {
			continue
		}
		start := i + 1
		for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
			start++
		}
		if start == len(lines) {
			continue
		}
		first := mistakeItem.FindStringSubmatch(lines[start])
		if first == nil || len(first[1]) > 3 || strings.Contains(first[1], "\t") || mistakeRule.MatchString(lines[start]) {
			continue
		}
		indent, item, blank := len(first[1]), "", false
		end := start
		for ; end < len(lines); end++ {
			line = lines[end]
			if strings.TrimSpace(line) == "" {
				blank = true
				continue
			}
			if mistakeHeading.MatchString(line) || mistakeFence.MatchString(line) || mistakeRule.MatchString(line) || strings.HasPrefix(strings.TrimSpace(line), ">") {
				break
			}
			if m := mistakeItem.FindStringSubmatch(line); m != nil && len(m[1]) <= indent {
				if len(m[1]) != indent {
					break
				}
				if item != "" {
					result = append(result, mistakeWords(item))
				}
				item, blank = m[2], false
				continue
			}
			if blank && len(line)-len(strings.TrimLeft(line, " \t")) <= indent {
				break
			}
			item += "\n" + line
			blank = false
		}
		if item != "" {
			result = append(result, mistakeWords(item))
		}
		i = end - 1
	}
	return result
}
