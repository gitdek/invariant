package gobra

import (
	"fmt"
	"go/scanner"
	"go/token"
	"regexp"
)

// Gobra removes annotation delimiters before lexing Go source, even inside
// comments and strings. Do the rewrites first too: removing a delimiter can
// join tokens or expose a comment. Keep each surviving byte's physical line;
// neither removed newlines nor Go's //line directives may move a diagnostic.
var annotationDelimiters = []*regexp.Regexp{
	regexp.MustCompile(`//[ \t\n\x0b\f\r]*@`),
	regexp.MustCompile(`/\*@`),
	regexp.MustCompile(`@\*/`),
}

func annotationSource(src []byte) ([]byte, []int) {
	lines := make([]int, len(src)+1)
	line := 1
	for i, b := range src {
		lines[i] = line
		if b == '\n' {
			line++
		}
	}
	lines[len(src)] = line
	for _, delimiter := range annotationDelimiters {
		var out []byte
		var original []int
		start := 0
		for _, span := range delimiter.FindAllIndex(src, -1) {
			out = append(out, src[start:span[0]]...)
			original = append(original, lines[start:span[0]]...)
			start = span[1]
		}
		out = append(out, src[start:]...)
		original = append(original, lines[start:]...)
		src, lines = out, original
	}
	return src, lines
}

type sourceToken struct {
	kind token.Token
	text string
	line int
}

func assumptionTokens(src []byte) []sourceToken {
	src, lines := annotationSource(src)
	fset := token.NewFileSet()
	f := fset.AddFile("", -1, len(src))
	var s scanner.Scanner
	// Gobra has tokens Go doesn't. Its parser still checks the syntax; this
	// reader only recognizes the constructs that must never reach it.
	s.Init(f, src, func(token.Position, string) {}, 0)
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
	return out
}

func assumptionRefusals(name string, src []byte) []string {
	tokens := assumptionTokens(src)
	interfaces := interfaceMembers(tokens)
	var refused []string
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
			refused = append(refused, fmt.Sprintf("%s:%d: refused before Gobra runs: %s can supply an assumption, so it cannot support a proved claim", name, t.line, what))
		}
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
