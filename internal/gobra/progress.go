package gobra

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Member describes Gobra's reported work on one source member. Verified means
// every Viper member with a body finished, even if a proof failed. Duration is
// their summed time, meaningful only when Verified. No field names active work.
type Member struct {
	ID       string        `json:"id,omitempty"`
	File     string        `json:"file,omitempty"`
	Symbol   string        `json:"symbol"`
	Reported bool          `json:"reported"`
	HasBody  bool          `json:"has_body"`
	Verified bool          `json:"verified"`
	Success  bool          `json:"success"`
	Duration time.Duration `json:"duration"`
	TimedOut bool          `json:"timed_out,omitempty"` // explicit did-not-terminate message
}

var (
	timeoutLine   = regexp.MustCompile(`The verification of (?:package [^\r\n]+ timed out[^\r\n]*|[0-9]+ members? timed out[^\r\n]*|member [^\r\n]+ did not terminate[^\r\n]*)`)
	timeoutMember = regexp.MustCompile(`The verification of member ([^\r\n]+?) did not terminate`)
)

// ParseRun interprets the same output and optional statistics as Run. Missing
// or unreadable statistics never change an ordinary verification outcome.
func ParseRun(dir, out string, stats []byte, exitCode int) (Result, error) {
	r := Parse(out, exitCode)
	files, skipped, err := sources(dir)
	if err != nil {
		return r, err
	}
	if r.Functions, r.Contracts, err = functions(dir, files); err != nil {
		return r, err
	}
	if r.Unverified, _, err = functions(dir, skipped); err != nil {
		return r, err
	}
	r.Members = members(dir, files, out, stats)
	if timeoutLine.MatchString(out) {
		r.Passed = false
		return r, fmt.Errorf("Gobra timed out%s", timeoutDetails(out, r.Members))
	}
	return r, nil
}

type sourceMember struct {
	key string
	Member
}

func sourceMembers(dir string, files []string) []sourceMember {
	var result []sourceMember
	for _, file := range files {
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, file), nil, 0)
		if err != nil {
			continue
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			name, symbol := fn.Name.Name, fn.Name.Name
			if fn.Recv != nil && len(fn.Recv.List) > 0 {
				recv := receiverName(fn.Recv.List[0].Type)
				name = recv + "." + name
				symbol = "(" + recv + ")." + symbol
			}
			result = append(result, sourceMember{f.Name.Name + "." + name, Member{File: file, Symbol: symbol}})
		}
	}
	return result
}

func receiverName(expr ast.Expr) string {
	switch x := expr.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.StarExpr:
		return "*" + receiverName(x.X)
	case *ast.IndexExpr:
		return receiverName(x.X)
	case *ast.IndexListExpr:
		return receiverName(x.X)
	case *ast.ParenExpr:
		return receiverName(x.X)
	}
	return ""
}

// memberKey strips the package's directory and the argument types from Gobra's
// ID, leaving the package, receiver (if any), and declaration name.
func memberKey(id string) string {
	name, _, _ := strings.Cut(id, "(")
	if at := strings.LastIndex(name, " - "); at >= 0 {
		name = name[at+3:]
	}
	return name
}

func members(dir string, files []string, out string, stats []byte) []Member {
	sources := sourceMembers(dir, files)
	seen := make(map[string]bool)
	locate := func(id string, isPackage bool) Member {
		m := Member{ID: id, Symbol: id}
		if isPackage || strings.HasSuffix(id, "_package_init") {
			m.Symbol = "package initialization"
			return m
		}
		key := memberKey(id)
		for _, source := range sources {
			if source.key == key {
				m.File, m.Symbol = source.File, source.Symbol
				seen[key] = true
				break
			}
		}
		return m
	}
	var rows []struct {
		ID, NodeType string
		ViperMembers []struct {
			HasBody, Verified, Success bool
			Time                       float64
		}
	}
	var result []Member
	if json.Unmarshal(stats, &rows) == nil {
		for _, row := range rows {
			m := locate(row.ID, row.NodeType == "Package")
			m.Reported = true
			verified, success := true, true
			var duration time.Duration
			for _, v := range row.ViperMembers {
				if !v.HasBody {
					continue
				}
				m.HasBody = true
				verified = verified && v.Verified
				success = success && v.Success
				duration += time.Duration(v.Time * float64(time.Millisecond))
			}
			m.Verified = m.HasBody && verified
			if m.Verified {
				m.Success, m.Duration = success, duration
			}
			result = append(result, m)
		}
	}
	for _, match := range timeoutMember.FindAllStringSubmatch(out, -1) {
		id := strings.TrimSpace(match[1])
		found := false
		for i := range result {
			if result[i].ID == id {
				result[i].TimedOut = true
				found = true
			}
		}
		if !found {
			m := locate(id, false)
			m.TimedOut = true
			result = append(result, m)
		}
	}
	for _, source := range sources {
		if !seen[source.key] {
			result = append(result, source.Member)
		}
	}
	return result
}

// Progress lists completed proofs slowest first, followed by unfinished and
// unreported members. Sorting a copy keeps feedback from mutating the report.
func Progress(members []Member) string {
	ordered := append([]Member(nil), members...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Verified != ordered[j].Verified {
			return ordered[i].Verified
		}
		return ordered[i].Duration > ordered[j].Duration
	})
	var b strings.Builder
	for _, m := range ordered {
		var status string
		switch {
		case m.Verified:
			outcome := "passed"
			if !m.Success {
				outcome = "failed"
			}
			status = fmt.Sprintf("completed (%s), %s", outcome, m.Duration)
		case !m.Reported:
			status = "not reported"
		case m.HasBody:
			status = "unfinished"
		case !m.TimedOut:
			continue
		}
		if m.TimedOut {
			if status != "" {
				status += "; "
			}
			status += "did not terminate"
		}
		name := m.Symbol
		if m.File != "" {
			name = m.File + ": " + name
		}
		fmt.Fprintf(&b, "- %s: %s\n", name, status)
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n\nGobra proof progress (diagnostic only; excluded from the evidence fingerprint):\n" + b.String()
}

func timeoutDetails(out string, members []Member) string {
	details := ""
	if messages := timeoutLine.FindAllString(out, -1); len(messages) > 0 {
		details = "\n" + strings.Join(messages, "\n")
	}
	return details + Progress(members)
}
