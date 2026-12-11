package gobra

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"go/types"
	"sort"
)

type goToken struct {
	kind       token.Token
	text       string
	start, end int
}

// goTokens retains the literal bytes, including CRs in raw strings, which
// scanner otherwise removes. Positions never follow //line directives.
func goTokens(src []byte) []goToken {
	f := token.NewFileSet().AddFile("", -1, len(src))
	var s scanner.Scanner
	s.Init(f, src, nil, scanner.ScanComments)
	var out []goToken
	for {
		pos, kind, lit := s.Scan()
		if kind == token.EOF {
			return out
		}
		start := f.Offset(pos)
		end := start + len(lit)
		switch {
		case kind == token.SEMICOLON && lit == "\n":
			end = start
		case kind == token.COMMENT:
			if bytes.HasPrefix(src[start:], []byte("//")) {
				end = len(src)
				if n := bytes.IndexByte(src[start:], '\n'); n >= 0 {
					end = start + n
				}
			} else if n := bytes.Index(src[start+2:], []byte("*/")); n >= 0 {
				end = start + 2 + n + 2
			}
		case kind == token.STRING && src[start] == '`':
			if n := bytes.IndexByte(src[start+1:], '`'); n >= 0 {
				end = start + 1 + n + 1
			}
		case lit == "":
			end = start + len(kind.String())
		}
		if end > len(src) {
			end = len(src)
		}
		out = append(out, goToken{kind, string(src[start:end]), start, end})
	}
}

func (t goToken) insertedSemi() bool {
	return t.kind == token.SEMICOLON && t.start == t.end
}

// equivalenceRefusals compares executable tokens, then their statement
// endings. Erasing comments before lexing the rewrite would miss joined
// identifiers and operators, so tokens must first retain their exact origin.
func equivalenceRefusals(name string, src []byte) []string {
	return sourceEquivalence(name, src, packageGhostCalls(map[string][]byte{name: src})[name])
}

func sourceEquivalence(name string, src []byte, calls ghostCalls) []string {
	refuse := func(offset int) []string {
		line := 1 + bytes.Count(src[:offset], []byte("\n"))
		return []string{fmt.Sprintf("%s:%d: refused before Gobra runs: Gobra's rewrite changes executable Go tokens or statement endings", name, line)}
	}
	original := goTokens(src)
	code := make(map[int]goToken)
	annotations := make([]bool, len(src)+1)
	for _, t := range original {
		if t.kind != token.COMMENT {
			if !t.insertedSemi() {
				code[t.start] = t
			}
			continue
		}
		// Only a real Go comment opening an annotation can contribute
		// ghost syntax. A delimiter inside a string or prose cannot.
		for _, opener := range annotationDelimiters[:2] {
			if m := opener.FindIndex(src[t.start:t.end]); m != nil && m[0] == 0 {
				for i := t.start; i < t.end; i++ {
					annotations[i] = true
				}
			}
		}
	}
	offsets := make([]int, len(src)+1)
	for i := range offsets {
		offsets[i] = i
	}
	rewritten, offsets, _ := rewriteSource(src, offsets)
	projected := bytes.Clone(rewritten)
	lists := ghostLists(src, calls)
	variables := newGhostVariables(src)
	var added []goToken
	checkAdded := func(next goToken) bool {
		if len(added) == 0 {
			return true
		}
		if !proofAddition(added, offsets, lists, variables, next) {
			return false
		}
		for _, t := range added {
			for i := t.start; i < t.end; i++ {
				if projected[i] != '\n' && projected[i] != '\r' {
					projected[i] = ' '
				}
			}
		}
		added = nil
		return true
	}
	for _, t := range goTokens(rewritten) {
		if t.kind == token.COMMENT {
			continue
		}
		if t.insertedSemi() {
			if len(added) > 0 {
				added = append(added, t)
			}
			continue
		}
		old, ok := code[offsets[t.start]]
		exact := ok && old.kind == t.kind && old.text == t.text && old.end-old.start == t.end-t.start
		for i := t.start; exact && i < t.end; i++ {
			exact = offsets[i] == old.start+i-t.start
		}
		if exact {
			if !checkAdded(t) {
				return refuse(offsets[added[0].start])
			}
			continue
		}
		for i := t.start; i < t.end; i++ {
			if !annotations[offsets[i]] {
				return refuse(offsets[t.start])
			}
		}
		added = append(added, t)
	}
	if !checkAdded(goToken{kind: token.EOF}) {
		return refuse(offsets[added[0].start])
	}
	want := executableTokens(original)
	got := executableTokens(goTokens(projected))
	for i := 0; i < len(want) || i < len(got); i++ {
		if i == len(want) {
			return refuse(offsets[got[i].start])
		}
		if i == len(got) {
			return refuse(want[i].start)
		}
		a, b := want[i], got[i]
		if a.kind != b.kind || a.text != b.text || !a.insertedSemi() && a.start != offsets[b.start] {
			return refuse(a.start)
		}
	}
	return nil
}

func executableTokens(ts []goToken) []goToken {
	var out []goToken
	for _, t := range ts {
		if t.kind != token.COMMENT {
			out = append(out, t)
		}
	}
	return out
}

type ghostList struct {
	start, end    int
	fields        bool
	before, after bool
	comma, index  int
	count, used   int
}

type ghostSignature struct {
	real  int
	ghost []int
}

type ghostMember struct {
	params, results ghostSignature
}

type ghostCalls map[int]ghostMember

// Added arguments must occupy declared ghost slots, including across files.
// Merely accepting a comma would admit extra executable variadic arguments.
func packageGhostCalls(sources map[string][]byte) map[string]ghostCalls {
	fset := token.NewFileSet()
	var names []string
	for name := range sources {
		names = append(names, name)
	}
	sort.Strings(names)
	var files []*ast.File
	members := make(map[token.Pos]ghostMember)
	for _, name := range names {
		src := sources[name]
		f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		files = append(files, f)
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			members[fn.Name.Pos()] = ghostMember{ghostFields(src, fset, fn.Type.Params), ghostFields(src, fset, fn.Type.Results)}
		}
	}
	// Resolve the actual declaration, not just its spelling: a local
	// function value or a field can shadow a function or method's name.
	// Errors belong to the build/prover; unresolved calls admit no ghosts.
	info := &types.Info{Uses: make(map[*ast.Ident]types.Object), Selections: make(map[*ast.SelectorExpr]*types.Selection)}
	conf := types.Config{Error: func(error) {}}
	_, _ = conf.Check("core", fset, files, info)
	out := make(map[string]ghostCalls)
	for _, f := range files {
		name := fset.PositionFor(f.Pos(), false).Filename
		calls := make(ghostCalls)
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || call.Ellipsis.IsValid() {
				return true
			}
			var obj types.Object
			methodExpression := false
			switch fun := ast.Unparen(call.Fun).(type) {
			case *ast.Ident:
				obj = info.Uses[fun]
			case *ast.SelectorExpr:
				obj = info.Uses[fun.Sel]
				if selection := info.Selections[fun]; selection != nil {
					methodExpression = selection.Kind() == types.MethodExpr
				}
			}
			if fn, ok := obj.(*types.Func); ok {
				member := members[fn.Pos()]
				if methodExpression && member.params.ghost != nil {
					member.params.real++
					member.params.ghost = append([]int{0}, member.params.ghost...)
				}
				if member.params.real == len(call.Args) {
					calls[fset.PositionFor(call.Lparen, false).Offset] = member
				}
			}
			return true
		})
		out[name] = calls
	}
	return out
}

func ghostFields(src []byte, fset *token.FileSet, fields *ast.FieldList) ghostSignature {
	sig := ghostSignature{}
	if fields == nil {
		return sig
	}
	for _, field := range fields.List {
		sig.real += max(1, len(field.Names))
		if _, ok := field.Type.(*ast.Ellipsis); ok {
			return ghostSignature{}
		}
	}
	sig.ghost = make([]int, sig.real+1)
	for _, gap := range fieldGaps(fset, fields) {
		ts := executableTokens(goTokens(Rewrite(src[gap.start:gap.end])))
		for len(ts) > 0 && (ts[len(ts)-1].insertedSemi() || ts[len(ts)-1].kind == token.COMMA) {
			ts = ts[:len(ts)-1]
		}
		if len(ts) > 0 && ts[0].kind == token.COMMA {
			ts = ts[1:]
		}
		sig.ghost[gap.index] = ghostFieldCount(ts)
	}
	return sig
}

// Parse the field grouping with ghost modifiers removed, then require every
// field to have its own modifier. This also handles ghost q, r perm without
// admitting an ordinary parameter after a ghost one.
func ghostFieldCount(ts []goToken) int {
	var src bytes.Buffer
	src.WriteString("package p\nfunc f(")
	ghost := make(map[int]bool)
	next := false
	for _, t := range ts {
		if t.text == "ghost" {
			next = true
			continue
		}
		if next {
			ghost[src.Len()] = true
			next = false
		}
		src.WriteString(t.text)
		src.WriteByte(' ')
	}
	src.WriteString(") {}")
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src.Bytes(), parser.SkipObjectResolution)
	if err != nil || next {
		return 0
	}
	count := 0
	for _, field := range f.Decls[0].(*ast.FuncDecl).Type.Params.List {
		if !ghost[fset.PositionFor(field.Pos(), false).Offset] {
			return 0
		}
		count += max(1, len(field.Names))
	}
	return count
}

// Ghost additions occupy gaps between complete parameters, results or
// arguments. Their commas must leave the original list elements intact.
func ghostLists(src []byte, calls ghostCalls) []ghostList {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	var out []ghostList
	original := goTokens(src)
	fields := func(list *ast.FieldList) {
		out = append(out, fieldGaps(fset, list)...)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncType:
			fields(n.Params)
			fields(n.Results)
		case *ast.CallExpr:
			slots := calls[fset.PositionFor(n.Lparen, false).Offset].params.ghost
			out = append(out, expressionGaps(fset, n.Args, n.Lparen+1, n.Rparen, slots)...)
		case *ast.AssignStmt:
			if len(n.Rhs) == 1 {
				if call, ok := n.Rhs[0].(*ast.CallExpr); ok {
					results := calls[fset.PositionFor(call.Lparen, false).Offset].results
					if results.real == len(n.Lhs) {
						out = append(out, expressionGaps(fset, n.Lhs, n.Pos(), n.TokPos, results.ghost)...)
					}
				}
			}
		}
		return true
	})
	// A return's additional values must occupy the enclosing function's
	// ghost results. Nested function literals have their own signatures.
	var returns func(ast.Node, ghostSignature)
	returns = func(node ast.Node, results ghostSignature) {
		ast.Inspect(node, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				if n.Body != nil {
					returns(n.Body, ghostFields(src, fset, n.Type.Results))
				}
				return false
			case *ast.FuncLit:
				returns(n.Body, ghostFields(src, fset, n.Type.Results))
				return false
			case *ast.ReturnStmt:
				if len(n.Results) == results.real {
					end := len(src)
					for _, t := range original {
						if t.kind != token.COMMENT && t.start >= fset.PositionFor(n.End(), false).Offset {
							end = t.start
							break
						}
					}
					out = append(out, expressionGaps(fset, n.Results, n.Return+token.Pos(len("return")), fset.File(n.Pos()).Pos(end), results.ghost)...)
				}
			}
			return true
		})
	}
	returns(f, ghostSignature{})
	for i := range out {
		gap := &out[i]
		gap.comma = -1
		for _, t := range goTokens(src[gap.start:gap.end]) {
			if t.kind == token.COMMA {
				gap.comma = gap.start + t.start
			}
		}
	}
	return out
}

func expressionGaps(fset *token.FileSet, values []ast.Expr, start, stop token.Pos, slots []int) []ghostList {
	var out []ghostList
	for i := 0; i <= len(values); i++ {
		end := stop
		if i < len(values) {
			end = values[i].Pos()
		}
		gap := ghostList{start: fset.PositionFor(start, false).Offset, end: fset.PositionFor(end, false).Offset, before: i > 0, after: i < len(values)}
		if i < len(slots) {
			gap.count = slots[i]
		}
		out = append(out, gap)
		if i < len(values) {
			start = values[i].End()
		}
	}
	return out
}

func fieldGaps(fset *token.FileSet, list *ast.FieldList) []ghostList {
	if list == nil || !list.Opening.IsValid() {
		return nil
	}
	var out []ghostList
	start, index := list.Opening+1, 0
	for i := 0; i <= len(list.List); i++ {
		end := list.Closing
		if i < len(list.List) {
			end = list.List[i].Pos()
		}
		out = append(out, ghostList{start: fset.PositionFor(start, false).Offset, end: fset.PositionFor(end, false).Offset, fields: true, before: i > 0, after: i < len(list.List), index: index})
		if i < len(list.List) {
			start = list.List[i].End()
			index += max(1, len(list.List[i].Names))
		}
	}
	return out
}

func proofAddition(ts []goToken, offsets []int, lists []ghostList, variables *ghostVariables, next goToken) bool {
	listTokens := ts
	for len(listTokens) > 0 && listTokens[len(listTokens)-1].insertedSemi() {
		listTokens = listTokens[:len(listTokens)-1]
	}
	if len(listTokens) == 0 {
		return true
	}
	for i := range lists {
		list := &lists[i]
		if offsets[listTokens[0].start] >= list.start && offsets[listTokens[len(listTokens)-1].end-1] < list.end {
			if !ghostListAddition(listTokens, list, offsets[listTokens[0].start], offsets[listTokens[len(listTokens)-1].end-1]) {
				return false
			}
			if list.fields {
				for j, t := range listTokens {
					if t.text == "ghost" {
						names, _ := variableNames(listTokens[j+1:])
						variables.declare(names, offsets)
					}
				}
			}
			return true
		}
	}
	ghost := false
	for i := 0; i < len(ts); {
		if ts[i].kind == token.SEMICOLON {
			if !ts[i].insertedSemi() {
				return false
			}
			i++
			continue
		}
		switch ts[i].text {
		case "pure":
			i++
		case "requires", "ensures", "preserves", "invariant", "decreases", "assert", "refute", "fold", "unfold":
			empty := ts[i].text == "decreases"
			i++
			// Gobra keywords aren't identifiers. Go's inserted semicolon
			// after one cannot keep a clause from consuming original Go.
			for i < len(ts) && ts[i].insertedSemi() {
				i++
			}
			if empty && i == len(ts) {
				// A func token is a boundary only at a declaration. A
				// function literal can instead be called as a measure.
				declaration := next.kind == token.FUNC && variables.functions[offsets[next.start]]
				if !declaration && next.kind != token.FOR && next.kind != token.RBRACE && next.kind != token.SEMICOLON && next.kind != token.EOF {
					return false
				}
				continue
			}
			if empty && i < len(ts) {
				if ts[i].kind == token.SEMICOLON {
					i++
					continue
				}
				switch ts[i].text {
				case "requires", "ensures", "preserves", "invariant", "decreases", "pure", "ghost", "func", "pred":
					continue
				}
			}
			end, ok := proofStatementEnd(ts, i, next.kind)
			if !ok {
				return false
			}
			i = end
		case "ghost":
			ghost = true
			i++
			// A modifier may precede a complete ghost declaration and
			// its specifications, but may not turn original Go ghost.
			for i < len(ts) && ts[i].kind == token.SEMICOLON {
				i++
			}
			if i == len(ts) {
				return false
			}
			if ts[i].text == "requires" || ts[i].text == "ensures" || ts[i].text == "decreases" || ts[i].text == "pure" {
				continue
			}
			end, ok := proofStatementEnd(ts, i, next.kind)
			if !ok {
				return false
			}
			variables.declaration(ts[i:end], offsets)
			i = end
			ghost = false
		case "pred", "func":
			// Predicates and ghost functions can span annotation lines.
			// Pure alone does not make an added function ghost: it could
			// replace an unmarked executable implementation in the build.
			if ts[i].text == "func" && !ghost {
				return false
			}
			end, ok := proofStatementEnd(ts, i, next.kind)
			if !ok {
				return false
			}
			i = end
			ghost = false
		default:
			end, ok := proofStatementEnd(ts, i, next.kind)
			if !ok || !variables.assignment(ts[i:end], offsets) {
				return false
			}
			i = end
		}
	}
	return !ghost
}

type ghostVariables struct {
	file         *token.File
	scope        *types.Scope
	declarations map[*types.Scope]map[string]token.Pos
	functions    map[int]bool
}

// Original Go scopes prevent a ghost name from leaking into another function
// or block, or authorizing an assignment to an executable shadowing variable.
func newGhostVariables(src []byte) *ghostVariables {
	v := &ghostVariables{declarations: make(map[*types.Scope]map[string]token.Pos), functions: make(map[int]bool)}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src, parser.SkipObjectResolution)
	if err != nil {
		return v
	}
	for _, decl := range f.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok {
			v.functions[fset.PositionFor(fn.Pos(), false).Offset] = true
		}
	}
	info := &types.Info{Scopes: make(map[ast.Node]*types.Scope)}
	conf := types.Config{Error: func(error) {}}
	_, _ = conf.Check("core", fset, []*ast.File{f}, info)
	v.file, v.scope = fset.File(f.Pos()), info.Scopes[f]
	return v
}

func (v *ghostVariables) scopeAt(offset int) (*types.Scope, token.Pos) {
	if v.scope == nil {
		return nil, token.NoPos
	}
	pos := v.file.Pos(offset)
	return v.scope.Innermost(pos), pos
}

func variableNames(ts []goToken) ([]goToken, int) {
	var names []goToken
	for i := 0; i < len(ts) && ts[i].kind == token.IDENT; {
		names = append(names, ts[i])
		i++
		if i == len(ts) || ts[i].kind != token.COMMA {
			return names, i
		}
		i++
	}
	return nil, 0
}

func (v *ghostVariables) declare(names []goToken, offsets []int) {
	for _, name := range names {
		scope, pos := v.scopeAt(offsets[name.start])
		if scope == nil || name.text == "_" {
			continue
		}
		if v.declarations[scope] == nil {
			v.declarations[scope] = make(map[string]token.Pos)
		}
		v.declarations[scope][name.text] = pos
	}
}

func (v *ghostVariables) declaration(ts []goToken, offsets []int) {
	if len(ts) == 0 {
		return
	}
	if ts[0].kind == token.VAR {
		ts = ts[1:]
		if len(ts) > 0 && ts[0].kind == token.LPAREN {
			for i := 1; i < len(ts) && ts[i].kind != token.RPAREN; {
				names, _ := variableNames(ts[i:])
				v.declare(names, offsets)
				end, ok := proofStatementEnd(ts, i, token.EOF)
				if !ok {
					break
				}
				i = end
			}
			return
		}
		names, _ := variableNames(ts)
		v.declare(names, offsets)
		return
	}
	names, end := variableNames(ts)
	if end < len(ts) && ts[end].kind == token.DEFINE {
		v.declare(names, offsets)
	}
}

func (v *ghostVariables) assignment(ts []goToken, offsets []int) bool {
	names, end := variableNames(ts)
	if len(names) == 0 || end == len(ts) {
		return false
	}
	op := ts[end].kind
	if op != token.ASSIGN && op != token.INC && op != token.DEC && !(token.ADD_ASSIGN <= op && op <= token.AND_NOT_ASSIGN) {
		return false
	}
	for _, name := range names {
		scope, pos := v.scopeAt(offsets[name.start])
		if scope == nil {
			return false
		}
		if _, obj := scope.LookupParent(name.text, pos); obj != nil {
			return false
		}
		found := false
		for ; scope != nil; scope = scope.Parent() {
			if declared := v.declarations[scope][name.text]; declared.IsValid() && declared < pos {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// A proof clause or ghost declaration ends at its top-level semicolon.
// Without one, only a closing brace, explicit semicolon or EOF can follow.
// Balanced groups alone aren't enough: an unfinished expression can consume
// an original call, even short-circuiting it out of the program under proof.
func proofStatementEnd(ts []goToken, i int, next token.Token) (int, bool) {
	start := i
	complete := func(end int) bool {
		if end == start {
			return false
		}
		last := ts[end-1]
		// These Gobra operators and expression prefixes are identifiers
		// to Go's scanner, including its semicolon insertion rule.
		switch last.text {
		case "in", "let", "forall", "exists", "unfolding", "union", "intersection", "setminus", "subset", "elem", "acc", "old", "before":
			return false
		}
		return last.kind.IsLiteral() || last.kind == token.RPAREN || last.kind == token.RBRACK || last.kind == token.RBRACE || last.kind == token.INC || last.kind == token.DEC
	}
	var stack []token.Token
	for ; i < len(ts); i++ {
		t := ts[i]
		switch t.kind {
		case token.LPAREN, token.LBRACK, token.LBRACE:
			stack = append(stack, t.kind)
		case token.RPAREN, token.RBRACK, token.RBRACE:
			opening := map[token.Token]token.Token{token.RPAREN: token.LPAREN, token.RBRACK: token.LBRACK, token.RBRACE: token.LBRACE}[t.kind]
			if len(stack) == 0 || opening != stack[len(stack)-1] {
				return i, false
			}
			stack = stack[:len(stack)-1]
		case token.SEMICOLON:
			if len(stack) == 0 {
				return i + 1, complete(i)
			}
		}
	}
	return i, len(stack) == 0 && complete(i) && (next == token.RBRACE || next == token.SEMICOLON || next == token.EOF)
}

func ghostListAddition(ts []goToken, list *ghostList, first, lastOffset int) bool {
	if list.before && (list.comma < 0 || list.comma > lastOffset) {
		if ts[0].kind != token.COMMA {
			return false
		}
		ts = ts[1:]
	}
	if list.after && (list.comma < 0 || list.comma < first) {
		if len(ts) == 0 || ts[len(ts)-1].kind != token.COMMA {
			return false
		}
		ts = ts[:len(ts)-1]
	}
	if len(ts) == 0 {
		return false
	}
	values := ts
	if values[len(values)-1].kind == token.COMMA {
		values = values[:len(values)-1]
	}
	if _, ok := proofStatementEnd(values, 0, token.EOF); !ok {
		return false
	}
	// No statement, assignment, or unfinished expression can extend a
	// list. Gobra checks the ghost types and the expression's own syntax.
	for _, t := range ts {
		if t.kind == token.SEMICOLON || t.kind == token.ASSIGN || t.kind == token.DEFINE {
			return false
		}
	}
	if list.fields {
		return ghostFieldCount(ts) > 0
	}
	count, depth := 0, 0
	var last token.Token
	endsExpression := func() bool {
		return last.IsLiteral() || last == token.RPAREN || last == token.RBRACK || last == token.RBRACE
	}
	for _, t := range ts {
		if t.kind == token.COMMA && depth == 0 {
			if !endsExpression() {
				return false
			}
			count++
		}
		switch t.kind {
		case token.LPAREN, token.LBRACK, token.LBRACE:
			depth++
		case token.RPAREN, token.RBRACK, token.RBRACE:
			depth--
		}
		last = t.kind
	}
	if endsExpression() {
		count++
	} else if last != token.COMMA {
		return false
	}
	list.used += count
	return count > 0 && list.used <= list.count
}
