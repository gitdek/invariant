package gobra

import (
	"bytes"
	"fmt"
	"go/scanner"
	"go/token"
	"regexp"
	"sort"
)

// The pinned Gobra rewrites Go source before lexing it, even inside comments
// and strings, so the reader repeats what it does (its Gobrafier). Its goified
// rewrites come first, and most of them move text into code, from comments and
// strings too, so the reader refuses their annotations instead of following
// them. Its pure rewrite stays in place, so the reader repeats it. Then Gobra
// removes annotation delimiters, which can join tokens or expose a comment.
// Each surviving byte keeps its physical line; neither removed newlines nor
// Go's //line directives may move a diagnostic.
//
// The reader then lexes with Go's scanner, which splits text as Gobra's lexer
// does except in two ways, so it refuses both rather than follow Gobra: a
// carriage return without a newline ends a line for Gobra but not for Go, and
// a comment or literal Go leaves unterminated can hide code Gobra reads.
const space = `[ \t\n\x0b\f\r]` // Java's \s

var (
	// Each goified rewrite that moves text needs one of these. Any amount of
	// whitespace before the @ covers what the pure rewrite removes.
	goifiedAnnotation = regexp.MustCompile(`(?://|/\*)` + space + `*@` + space + `*(ghost-parameters|ghost-results|addressable|with|unfolding):`)
	pureAnnotation    = regexp.MustCompile(`//` + space + `?@` + space + `*pure`)
	// Gobra removes these in this order, each from the previous result.
	annotationDelimiters = []*regexp.Regexp{
		regexp.MustCompile(`//` + space + `?@` + space + `*`),
		regexp.MustCompile(`/\*` + space + `?@[\t\r\f]*`),
		regexp.MustCompile(`[\t\r\f]*@` + space + `?\*/`),
	}
)

type sourceRefusal struct {
	line int
	what string
}

func annotationSource(src []byte) ([]byte, []int, []sourceRefusal) {
	lines := make([]int, len(src)+1)
	line := 1
	for i, b := range src {
		lines[i] = line
		if b == '\n' {
			line++
		}
	}
	lines[len(src)] = line
	return rewriteSource(src, lines)
}

// rewriteSource carries a location for every byte, plus EOF, through the
// pinned rewrites. Assumptions use physical lines; equivalence uses offsets.
func rewriteSource(src []byte, lines []int) ([]byte, []int, []sourceRefusal) {
	var refused []sourceRefusal
	for i, b := range src {
		if b == '\r' && (i+1 == len(src) || src[i+1] != '\n') {
			refused = append(refused, sourceRefusal{lines[i], "carriage return without a newline"})
		}
	}
	for _, m := range goifiedAnnotation.FindAllSubmatchIndex(src, -1) {
		refused = append(refused, sourceRefusal{lines[m[0]], "goified " + string(src[m[2]:m[3]]) + " annotation"})
	}
	var escaped []int
	src, lines, escaped = pureRewrite(src, lines)
	for _, line := range escaped {
		refused = append(refused, sourceRefusal{line, `pure annotation holding \ or $`})
	}
	for _, delimiter := range annotationDelimiters {
		src, lines = remove(src, lines, delimiter.FindAllIndex(src, -1))
	}
	return src, lines, refused
}

// Rewrite is the source the reader lexes: what the pinned Gobra's rewrites
// make of src when the reader refuses none of them. A test compares it with
// the text Gobra itself writes beside its input under --unparse.
func Rewrite(src []byte) []byte {
	out, _, _ := annotationSource(src)
	return out
}

// pureRewrite repeats Gobra's (?m)//\s?@\s*pure(.*?)\s*$, replaced with pure
// and the group: it removes the annotation's opening and the whitespace
// after the group up to the last line terminator Java's $ can stop before.
// A group holding \ or $ is a Java replacement escape, so its line is
// returned for refusal rather than followed.
func pureRewrite(src []byte, lines []int) ([]byte, []int, []int) {
	var spans [][]int
	var escaped []int
	for from := 0; ; {
		m := pureAnnotation.FindIndex(src[from:])
		if m == nil {
			break
		}
		start, group := from+m[0], from+m[1]
		end := group // Java's . stops at its line terminators
		for end < len(src) && !javaLineTerminator(src, end) {
			end++
		}
		for end > group && isJavaSpace(src[end-1]) {
			end--
		}
		stop := end // the longest \s* run, then back to where $ matches
		for stop < len(src) && isJavaSpace(src[stop]) {
			stop++
		}
		for !javaDollar(src, stop) {
			stop--
		}
		if bytes.ContainsAny(src[group:end], `\$`) {
			escaped = append(escaped, lines[start])
		}
		spans = append(spans, []int{start, group - len("pure")}, []int{end, stop})
		from = stop
	}
	src, lines = remove(src, lines, spans)
	return src, lines, escaped
}

func isJavaSpace(b byte) bool {
	return bytes.IndexByte([]byte(" \t\n\x0b\f\r"), b) >= 0
}

// javaLineTerminator says whether a Java line terminator starts at i:
// \n, \r, U+0085, U+2028 or U+2029.
func javaLineTerminator(src []byte, i int) bool {
	rest := src[i:]
	return rest[0] == '\n' || rest[0] == '\r' || bytes.HasPrefix(rest, []byte("\u0085")) || bytes.HasPrefix(rest, []byte("\u2028")) || bytes.HasPrefix(rest, []byte("\u2029"))
}

// javaDollar says whether Java's multiline $ matches at i: at the end, or
// before a line terminator, but never between \r and \n.
func javaDollar(src []byte, i int) bool {
	if i == len(src) {
		return true
	}
	if src[i] == '\n' && i > 0 && src[i-1] == '\r' {
		return false
	}
	return javaLineTerminator(src, i)
}

// remove drops spans, which are sorted and disjoint, keeping each surviving
// byte's physical line.
func remove(src []byte, lines []int, spans [][]int) ([]byte, []int) {
	var out []byte
	var original []int
	start := 0
	for _, span := range spans {
		out = append(out, src[start:span[0]]...)
		original = append(original, lines[start:span[0]]...)
		start = span[1]
	}
	out = append(out, src[start:]...)
	original = append(original, lines[start:]...)
	return out, original
}

type sourceToken struct {
	kind token.Token
	text string
	line int
}

// unterminated names the scanner errors after which Go's tokens may hide
// code Gobra reads: its lexer leaves an unclosed /* as operators, and its
// strings may span lines.
var unterminated = map[string]string{
	"comment not terminated":            "unterminated comment",
	"string literal not terminated":     "unterminated string",
	"raw string literal not terminated": "unterminated raw string",
	"rune literal not terminated":       "unterminated rune",
}

func assumptionTokens(src []byte, lines []int) ([]sourceToken, []sourceRefusal) {
	fset := token.NewFileSet()
	f := fset.AddFile("", -1, len(src))
	var s scanner.Scanner
	var refused []sourceRefusal
	// Gobra has tokens Go doesn't, such as @ and #. Its parser still checks
	// the syntax; this reader only recognizes the constructs that must never
	// reach it, and the errors that would hide them.
	s.Init(f, src, func(pos token.Position, msg string) {
		if what, ok := unterminated[msg]; ok {
			refused = append(refused, sourceRefusal{lines[pos.Offset], what})
		}
	}, 0)
	var out []sourceToken
	for {
		pos, kind, text := s.Scan()
		if kind == token.EOF {
			break
		}
		if text == "" {
			text = kind.String()
		}
		out = append(out, sourceToken{kind, text, lines[f.Offset(pos)]})
	}
	return out, refused
}

func assumptionRefusals(name string, src []byte) []string {
	src, lines, sites := annotationSource(src)
	tokens, hidden := assumptionTokens(src, lines)
	sites = append(sites, hidden...)
	interfaces := interfaceMembers(tokens)
	for i, t := range tokens {
		what := ""
		switch t.text {
		case "trusted", "assume", "inhale", "exhale", "axiom", "import":
			what = t.text
		case "decreases":
			if i+1 < len(tokens) && tokens[i+1].text == "_" {
				what = "decreases _"
			}
		case "func", "pred":
			if bodylessMember(tokens, i) {
				what = "bodyless " + t.text + " member"
			}
		}
		if interfaces[i] {
			what = "bodyless interface member"
		}
		if what != "" {
			sites = append(sites, sourceRefusal{t.line, what})
		}
	}
	// The source's own refusals come first on their line, then the tokens'.
	sort.SliceStable(sites, func(i, j int) bool { return sites[i].line < sites[j].line })
	var refused []string
	for _, site := range sites {
		refused = append(refused, fmt.Sprintf("%s:%d: refused before Gobra runs: %s can supply an assumption, so it cannot support a proved claim", name, site.line, site.what))
	}
	return refused
}

// afterGroup skips a signature's balanced delimiters, including braces in
// structural result types. It leaves the index just after the closing token.
func afterGroup(ts []sourceToken, i int) int {
	close := map[string]string{"(": ")", "[": "]", "{": "}"}[ts[i].text]
	i++
	for i < len(ts) {
		switch ts[i].text {
		case close:
			return i + 1
		case "(", "[", "{":
			i = afterGroup(ts, i)
		default:
			i++
		}
	}
	return i
}

func bodylessMember(ts []sourceToken, start int) bool {
	i := start + 1
	if i < len(ts) && ts[i].text == "(" {
		i = afterGroup(ts, i) // a method's receiver, or a function type
	}
	if i >= len(ts) || ts[i].kind != token.IDENT {
		return false
	}
	return bodylessSignature(ts, i)
}

func bodylessSignature(ts []sourceToken, i int) bool {
	i++ // the member's name
	if i < len(ts) && ts[i].text == "[" {
		i = afterGroup(ts, i)
	}
	if i >= len(ts) || ts[i].text != "(" {
		return false // a function type or literal, not a declaration
	}
	i = afterGroup(ts, i)
	for i < len(ts) {
		switch ts[i].text {
		case "{":
			return false
		case "(", "[":
			i = afterGroup(ts, i)
		case "struct", "interface":
			i++
			if i < len(ts) && ts[i].text == "{" {
				i = afterGroup(ts, i)
			}
		case ";", "\n", "}":
			return true
		default:
			i++
		}
	}
	return true
}

// Interface methods omit func. Read only member starts, not calls in the
// specification that precedes a member, nor names in its parameter types.
func interfaceMembers(ts []sourceToken) map[int]bool {
	out := map[int]bool{}
	for i, t := range ts {
		if t.text != "interface" || i+1 >= len(ts) || ts[i+1].text != "{" {
			continue
		}
		start := true
		for j := i + 2; j < len(ts) && ts[j].text != "}"; {
			switch ts[j].text {
			case "pure", "trusted", "ghost":
				// These modifiers have no expression or terminating
				// semicolon. The member's signature can follow inline.
				j++
				continue
			case "requires", "ensures", "preserves", "decreases":
				// A clause's calls aren't members. Its semicolon (which
				// may be inserted at a newline) ends the expression.
				start = false
			}
			if start && ts[j].kind == token.IDENT && j+1 < len(ts) && ts[j+1].text == "(" && bodylessSignature(ts, j) {
				out[j] = true
			}
			start = ts[j].kind == token.SEMICOLON
			switch ts[j].text {
			case "(", "[", "{":
				j = afterGroup(ts, j)
			default:
				j++
			}
		}
	}
	return out
}
