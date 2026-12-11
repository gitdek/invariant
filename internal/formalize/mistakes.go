package formalize

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// IssueText is the caller's issue body and people's separate comments, before
// drafting starts. A nil record means no issue text was supplied, not an empty
// issue. Workspace request and context files never supply this authority.
type IssueText struct {
	Body   string    `json:"body"`
	Thread []Message `json:"thread,omitempty"`
}

func mistakeWords(s string) string { return strings.Join(strings.Fields(s), " ") }

func (d Draft) checkMistakes(issue *IssueText) error {
	if issue == nil {
		return nil
	}
	var failures []error
	recorded := map[string]int{}
	for _, m := range d.Mistakes {
		recorded[mistakeWords(m.Says)]++
	}
	for _, words := range listedMistakes(issue.Body) {
		if recorded[words] == 0 {
			failures = append(failures, fmt.Errorf("missing mistake: %s", words))
		} else {
			recorded[words]--
		}
	}
	sources := []string{mistakeWords(issue.Body)}
	for _, comment := range issue.Thread {
		sources = append(sources, mistakeWords(comment.Body))
	}
	for _, m := range d.Mistakes {
		found := false
		for _, source := range sources {
			if strings.Contains(source, mistakeWords(m.Says)) {
				found = true
				break
			}
		}
		if !found {
			failures = append(failures, fmt.Errorf("mistake absent from the issue and each person's comment: %s", m.Says))
		}
	}
	return errors.Join(failures...)
}

var (
	mistakeHeading = regexp.MustCompile(`^ {0,3}#{1,6}[\t ]+(.+)$`)
	mistakeName    = regexp.MustCompile(`(?i)\bmistakes\b`)
	mistakeItem    = regexp.MustCompile(`^( *)(?:[-+*]|[0-9]{1,9}[.)])[\t ]+(.+)$`)
	mistakeRule    = regexp.MustCompile(`^ {0,3}(?:[-*_][\t ]*){3,}$`)
	mistakeSetext  = regexp.MustCompile(`^ {0,3}(?:=+|-+)[\t ]*$`)
)

// listedMistakes reads only a list immediately following a heading or a
// standalone colon label naming mistakes. Blank lines may separate the two;
// intervening prose and fenced or indented examples do not mark a list.
func listedMistakes(body string) []string {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	var result []string
	var fence string
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trim := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trim, fence) && strings.Trim(trim, string(fence[0])) == "" {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t") {
			continue
		}
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			fence = trim[:len(trim)-len(strings.TrimLeft(trim, string(trim[0])))]
			continue
		}
		heading := mistakeHeading.MatchString(line)
		if !heading && i+1 < len(lines) && trim != "" && mistakeSetext.MatchString(lines[i+1]) {
			heading = true
			i++
		}
		label := strings.HasSuffix(trim, ":") && (i == 0 || strings.TrimSpace(lines[i-1]) == "")
		if !mistakeName.MatchString(trim) || !heading && !label {
			continue
		}
		start := i + 1
		for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
			start++
		}
		if start == len(lines) || mistakeRule.MatchString(lines[start]) {
			continue
		}
		first := mistakeItem.FindStringSubmatch(lines[start])
		if first == nil || len(first[1]) > 3 {
			continue
		}
		base := len(first[1])
		item, indent, blank := -1, 0, false
		for i = start; i < len(lines); i++ {
			line = lines[i]
			trim = strings.TrimSpace(line)
			if trim == "" {
				blank = true
				continue
			}
			if mistakeHeading.MatchString(line) || mistakeRule.MatchString(line) || strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
				break
			}
			if m := mistakeItem.FindStringSubmatch(line); m != nil && len(m[1]) >= base {
				result = append(result, mistakeWords(m[2]))
				item, indent, blank = len(result)-1, len(line)-len(m[2]), false
				continue
			}
			// A wrapped item may use Markdown's lazy continuation, but a
			// paragraph after a blank line must be indented into the item.
			spaces := len(line) - len(strings.TrimLeft(line, " "))
			if item < 0 || blank && spaces < indent || strings.HasPrefix(trim, ">") {
				break
			}
			result[item] += " " + mistakeWords(line)
			blank = false
		}
		i-- // The next block may mark another mistakes list.
	}
	return result
}
