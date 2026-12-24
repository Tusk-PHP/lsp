package analyzer

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/scope"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/lexer"
	"github.com/Tusk-PHP/parser/token"
)

func (a *Analyzer) GetDocumentHighlights(uri, source string, pos protocol.Position) []protocol.DocumentHighlight {
	return a.DocumentHighlights(uri, source, pos, nil)
}

// DocumentHighlights is GetDocumentHighlights with a reader of open
// documents: a member of the class a view declares is highlighted in the
// class and in the markup, whichever the request was made on.
func (a *Analyzer) DocumentHighlights(uri, source string, pos protocol.Position, readDocument func(string) string) []protocol.DocumentHighlight {
	r := a.engine.ResolverFor(uri, source)
	doc := sourcectx.IndexedDocument(a.index, uri, source)
	ctx := doc.NameAt(pos)
	if ctx == nil || ctx.SymbolText == "" {
		return nil
	}
	if a.mayBeLocalVariable(ctx) {
		if highlights := highlightVariableOccurrences(source, pos, ctx.SymbolText); highlights != nil {
			return highlights
		}
	}
	target := a.resolveSymbolAt(r, ctx, source)
	if target == nil {
		return nil
	}
	if a.livewireViews.IsMember(target) && a.templateRequest(uri, source, readDocument).uri == "" {
		text := source
		if indexing.IsBlade(uri) {
			text = a.textOf(uri, readDocument) // source is only its class
		}
		return a.memberHighlights(r, target, uri, text, pos)
	}
	ref := a.referenceTargetOf(target)
	decls := ref.declarationsIn(uri)
	var ranges []protocol.Range
	if a.declaresClass(uri) {
		req := a.templateRequest(uri, source, readDocument)
		ranges = a.occurrencesInClassView(r, ref, req, uri, a.textOf(uri, readDocument))
		decls = nil
		for _, loc := range req.inSource(locationsIn(uri, ref.declarationsIn(uri))) {
			decls = append(decls, loc.Range)
		}
	} else {
		for _, named := range a.namedTargets(ref) {
			ranges = append(ranges, a.occurrencesInDocument(r, named, doc, source)...)
		}
	}
	highlights := make([]protocol.DocumentHighlight, 0, len(ranges))
	for _, rng := range ranges {
		highlights = append(highlights, protocol.DocumentHighlight{Range: rng, Kind: highlightKind(rng, decls, pos)})
	}
	return highlights
}

func (a *Analyzer) mayBeLocalVariable(ctx *sourcectx.NameContext) bool {
	return ctx.SymbolKind == sourcectx.ContextSymbolVariable && ctx.SymbolText != "$this" && ctx.AccessKind != sourcectx.AccessStatic &&
		a.index.MemberDeclaredAt(ctx.URI, ctx.Position, ctx.SymbolText) == nil
}

// mayName reports whether tokens[i] is spelled like target and written where
// a name of target's kind can be: not a named argument's label, and after
// `function` or `->` only for the kinds those declare or access.
func mayName(src string, tokens []lexer.Token, i int, target *symbols.Symbol) bool {
	if tokens[i].Kind == token.Variable || tokens[i].Kind == token.ConstantString {
		return spelledLike(src, tokens[i], target)
	}
	return isName(tokens, i) && spelledLike(src, tokens[i], target) && !namedArgumentLabel(tokens, i) && syntaxAllows(tokens, i, target.Kind)
}

// isName reports whether tokens[i] is a name (see lexer.IsName) of a
// symbol. The name a namespace declaration declares names none.
func isName(tokens []lexer.Token, i int) bool {
	prev := token.Invalid
	if p := prevCode(tokens, i); p >= 0 {
		prev = tokens[p].Kind
	}
	if prev == token.Namespace {
		return false
	}
	return lexer.IsName(tokens[i].Kind, prev) || declaredKeyword(tokens, i)
}

// declaredKeyword reports whether the keyword tokens[i] is the name a
// declaration gives that lexer.IsName doesn't see as one: a constant's
// before `=` (`const NEW = 1`, `const A = 1, NEW = 2`), a function's that
// returns by reference (`function &new()`), an enum case's (`case Public;`)
// and a trait method's alias (`as protected new;`).
func declaredKeyword(tokens []lexer.Token, i int) bool {
	if !tokens[i].Kind.IsSemiReserved() {
		return false
	}
	next := nextCode(tokens, i)
	if next >= 0 && tokens[next].Kind == token.Equals {
		return true
	}
	prev := prevCode(tokens, i)
	if prev < 0 {
		return false
	}
	endsStatement := next >= 0 && tokens[next].Kind == token.Semicolon
	switch kind := tokens[prev].Kind; {
	case lexer.IsAmpersand(kind):
		before := prevCode(tokens, prev)
		return before >= 0 && declaresFunction(tokens[before].Kind)
	case kind == token.Case, kind == token.As:
		return endsStatement
	case kind == token.Public, kind == token.Protected, kind == token.Private:
		before := prevCode(tokens, prev)
		return endsStatement && before >= 0 && tokens[before].Kind == token.As
	}
	return false
}

// nameStart is where the last segment of the name tok starts: a qualified
// name names its symbol with its last segment.
func nameStart(src string, tok lexer.Token) uint32 {
	return tok.End - uint32(len(lexer.LastSegment(tok.Text(src))))
}

func spelledLike(src string, tok lexer.Token, target *symbols.Symbol) bool {
	name := strings.TrimPrefix(target.Name, "$")
	switch {
	case tok.Kind == token.Variable:
		return target.Kind == symbols.KindProperty && src[tok.Start+1:tok.End] == name
	case tok.Kind.IsSemiReserved(), lexer.IsQualifiedName(tok.Kind):
		return writtenAs(src[nameStart(src, tok):tok.End], target.Kind, name)
	case tok.Kind == token.ConstantString:
		value, ok := lexer.Unquote(tok.Text(src))
		return ok && target.Kind == symbols.KindMethod && writtenAs(value, target.Kind, name)
	}
	return false
}

func writtenAs(written string, kind symbols.SymbolKind, name string) bool {
	if foldsCase(kind) {
		return token.EqualFold(written, name)
	}
	return written == name
}

func syntaxAllows(tokens []lexer.Token, i int, kind symbols.SymbolKind) bool {
	if lexer.IsQualifiedName(tokens[i].Kind) {
		// A qualified name's last segment follows a backslash, whatever
		// comes before the name (`use function App\area;`).
		return true
	}
	prev := prevCode(tokens, i)
	if prev >= 0 && lexer.IsAmpersand(tokens[prev].Kind) {
		if before := prevCode(tokens, prev); before >= 0 && declaresFunction(tokens[before].Kind) {
			prev = before
		}
	}
	if prev < 0 {
		return true
	}
	switch before := tokens[prev].Kind; {
	case declaresFunction(before):
		return kind == symbols.KindFunction || kind == symbols.KindMethod
	case before == token.ObjectOperator || before == token.NullsafeObjectOperator:
		return kind == symbols.KindMethod || kind == symbols.KindProperty
	}
	return true
}

func declaresFunction(kind token.Kind) bool {
	return kind == token.Function || kind == token.Fn
}

func namedArgumentLabel(tokens []lexer.Token, i int) bool {
	next := nextCode(tokens, i)
	if next < 0 || tokens[next].Kind != token.Colon {
		return false
	}
	prev := prevCode(tokens, i)
	return prev >= 0 && (tokens[prev].Kind == token.LeftParen || tokens[prev].Kind == token.Comma)
}

func follows(tokens []lexer.Token, i int, kind token.Kind) bool {
	prev := prevCode(tokens, i)
	return prev >= 0 && tokens[prev].Kind == kind
}

// prevCode is the index of the last token before tokens[i] that isn't
// whitespace or a comment, or -1.
func prevCode(tokens []lexer.Token, i int) int {
	for i--; i >= 0; i-- {
		if !tokens[i].Kind.IsTrivia() {
			return i
		}
	}
	return -1
}

// nextCode is the index of the first token after tokens[i] that isn't
// whitespace or a comment, or -1.
func nextCode(tokens []lexer.Token, i int) int {
	for i++; i < len(tokens); i++ {
		if !tokens[i].Kind.IsTrivia() {
			return i
		}
	}
	return -1
}

func highlightKind(rng protocol.Range, decls []protocol.Range, cursor protocol.Position) protocol.DocumentHighlightKind {
	switch {
	case slices.Contains(decls, rng):
		return protocol.DocumentHighlightKindWrite
	case rng.Start.Line == cursor.Line && rng.Start.Character <= cursor.Character && cursor.Character <= rng.End.Character:
		return protocol.DocumentHighlightKindText
	default:
		return protocol.DocumentHighlightKindRead
	}
}

func deduplicateHighlights(highlights []protocol.DocumentHighlight) []protocol.DocumentHighlight {
	type key struct {
		sLine int
		sChar int
		eLine int
		eChar int
	}
	seen := make(map[key]bool, len(highlights))
	var result []protocol.DocumentHighlight
	for _, highlight := range highlights {
		k := key{
			sLine: highlight.Range.Start.Line,
			sChar: highlight.Range.Start.Character,
			eLine: highlight.Range.End.Line,
			eChar: highlight.Range.End.Character,
		}
		if seen[k] {
			continue
		}
		seen[k] = true
		result = append(result, highlight)
	}
	return result
}

func highlightVariableOccurrences(source string, pos protocol.Position, varName string) []protocol.DocumentHighlight {
	doc := scope.Collect(source)
	binding := doc.BindingAt(pos)
	if binding == nil || binding.Name != varName {
		return nil
	}
	occurrences := doc.Occurrences(binding)
	highlights := make([]protocol.DocumentHighlight, 0, len(occurrences))
	for _, occurrence := range occurrences {
		kind := protocol.DocumentHighlightKindRead
		if sameRange(occurrence.Range, binding.Decl) {
			kind = protocol.DocumentHighlightKindWrite
		}
		highlights = append(highlights, protocol.DocumentHighlight{Range: occurrence.Range, Kind: kind})
	}
	return deduplicateHighlights(highlights)
}

func sameRange(a, b protocol.Range) bool {
	return a.Start == b.Start && a.End == b.End
}
