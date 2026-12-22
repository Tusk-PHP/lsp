package lsp

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/document"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/lexer"
	"github.com/Tusk-PHP/parser/token"
)

// Semantic token type indices (must match the advertised legend order)
const (
	semTokNamespace     = 0
	semTokClass         = 1
	semTokEnum          = 2
	semTokInterface     = 3
	semTokTypeParameter = 4
	semTokParameter     = 5
	semTokVariable      = 6
	semTokProperty      = 7
	semTokEnumMember    = 8
	semTokFunction      = 9
	semTokMethod        = 10
	semTokKeyword       = 11
	semTokString        = 12
	semTokNumber        = 13
	semTokComment       = 14
	semTokOperator      = 15
	semTokDecorator     = 16
)

// Semantic token modifier bit flags
const (
	semModDeclaration = 1 << 0
	semModStatic      = 1 << 1
	semModReadonly    = 1 << 2
	semModDeprecated  = 1 << 3
)

// SemanticTokensLegend is the legend advertised in ServerCapabilities.
var SemanticTokensLegend = protocol.SemanticTokensLegend{
	TokenTypes: []string{
		"namespace", "class", "enum", "interface", "typeParameter",
		"parameter", "variable", "property", "enumMember", "function",
		"method", "keyword", "string", "number", "comment", "operator", "decorator",
	},
	TokenModifiers: []string{"declaration", "static", "readonly", "deprecated"},
}

func lexedSemanticType(kind token.Kind) (uint32, bool) {
	switch kind {
	case token.ConstantString, token.DoubleQuote, token.StartHeredoc, token.Backtick:
		return semTokString, true
	case token.IntegerLiteral, token.FloatLiteral:
		return semTokNumber, true
	case token.Comment, token.DocComment:
		return semTokComment, true
	case token.Variable:
		return semTokVariable, true
	case token.Public, token.Protected, token.Private, token.PublicSet, token.ProtectedSet, token.PrivateSet,
		token.Static, token.Abstract, token.Final, token.Readonly, token.Return, token.New,
		token.Class, token.Interface, token.Trait, token.Enum, token.Function, token.Fn, token.Namespace,
		token.Use, token.Extends, token.Implements, token.Const, token.Var:
		return semTokKeyword, true
	}
	return 0, false
}

type semToken struct {
	line      int
	startChar int
	length    int
	tokenType uint32
	modifiers uint32
}

var declaredSemanticTypes = [...]uint32{
	declaredClass:     semTokClass,
	declaredInterface: semTokInterface,
	declaredTrait:     semTokClass,
	declaredEnum:      semTokEnum,
	declaredEnumCase:  semTokEnumMember,
	declaredMethod:    semTokMethod,
	declaredFunction:  semTokFunction,
	declaredProperty:  semTokProperty,
	declaredParameter: semTokParameter,
}

func (s *Server) handleSemanticTokensFull(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.SemanticTokensParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	data := s.semanticTokensOf(uri, nil)
	s.sendResponse(msg.ID, protocol.SemanticTokens{ResultID: s.semanticResults.keep(uri, data, s.isOpen), Data: data})
}

// handleSemanticTokensRange answers textDocument/semanticTokens/range with
// the tokens that overlap the range, building only those.
func (s *Server) handleSemanticTokensRange(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.SemanticTokensRangeParams](msg)
	if !ok {
		return
	}
	s.sendResponse(msg.ID, protocol.SemanticTokens{Data: s.semanticTokensOf(params.TextDocument.URI, &params.Range)})
}

// handleSemanticTokensDelta answers textDocument/semanticTokens/full/delta
// with the edits from the previous result to the current one, or with the
// whole result when the previous one is not the last result kept for the
// document.
func (s *Server) handleSemanticTokensDelta(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.SemanticTokensDeltaParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	data := s.semanticTokensOf(uri, nil)
	previous, known := s.semanticResults.previous(uri, params.PreviousResultID)
	id := s.semanticResults.keep(uri, data, s.isOpen)
	if !known {
		s.sendResponse(msg.ID, protocol.SemanticTokens{ResultID: id, Data: data})
		return
	}
	s.sendResponse(msg.ID, protocol.SemanticTokensDelta{ResultID: id, Edits: semanticTokensEdits(previous, data)})
}

// semanticTokensOf builds the document's tokens, only those overlapping
// within (in client columns) when it is not nil.
func (s *Server) semanticTokensOf(uri string, within *protocol.Range) []uint32 {
	source := s.getDocument(uri)
	tree, _ := sourcectx.IndexedTree(s.folderFor(uri).index(), uri, source)
	lines := ast.NewLines(source)
	cols := document.NewColumns(source, s.encoding)
	span := wholeFile
	if within != nil {
		span = ast.Span{Start: clientOffset(source, lines, cols, within.Start), End: clientOffset(source, lines, cols, within.End)}
	}
	return buildSemanticTokensIn(source, lines, tree, cols, span)
}

func (s *Server) isOpen(uri string) bool {
	_, open := s.docs.Get(uri)
	return open
}

// clientOffset is the byte offset of a position in the client's columns.
func clientOffset(source string, lines ast.Lines, cols *document.Columns, pos protocol.Position) uint32 {
	off, _ := lines.Offset(pos.Line, cols.FromClient(pos.Line, pos.Character), len(source))
	return off
}

// wholeFile is the span that asks for every token of a file.
var wholeFile = ast.Span{End: math.MaxUint32}

func buildSemanticTokens(source string, file *ast.File, cols *document.Columns) []uint32 {
	return buildSemanticTokensIn(source, ast.NewLines(source), file, cols, wholeFile)
}

// buildSemanticTokensIn builds the tokens that overlap within, a byte span.
// Lexing reads from the start of the file, as a token's kind depends on what
// precedes it, but stops a line after within when it can; the syntax tree is
// walked only where it overlaps within.
func buildSemanticTokensIn(source string, lines ast.Lines, file *ast.File, cols *document.Columns, within ast.Span) []uint32 {
	b := semTokenBuilder{lines: lines, within: within}
	prefix := lexedPrefix(source, lines, within)
	if !b.lexed(lexer.Lex(prefix, token.Latest), len(prefix) < len(source)) {
		b.out = b.out[:0]
		b.lexed(lexer.Lex(source, token.Latest), false)
	}
	b.namespaceDeclarations(source, file)
	for _, d := range declarationsOf(source, file, within) {
		mods := uint32(semModDeclaration)
		if d.static {
			mods |= semModStatic
		}
		b.add(d.name, declaredSemanticTypes[d.kind], mods)
	}
	tokens := b.out

	slices.SortFunc(tokens, func(a, b semToken) int {
		return cmp.Or(cmp.Compare(a.line, b.line), cmp.Compare(a.startChar, b.startChar))
	})

	deduped := tokens[:0]
	prevLine, prevEnd := -1, -1
	for _, tok := range tokens {
		if tok.length <= 0 {
			continue
		}
		if tok.line == prevLine && tok.startChar < prevEnd {
			last := &deduped[len(deduped)-1]
			if last.startChar == tok.startChar && tok.modifiers&semModDeclaration != 0 && last.modifiers&semModDeclaration == 0 {
				*last = tok
			}
			continue
		}
		deduped = append(deduped, tok)
		prevLine, prevEnd = tok.line, tok.startChar+tok.length
	}

	result := make([]uint32, 0, len(deduped)*5)
	prevEncLine := 0
	prevEncStart := 0
	for _, tok := range deduped {
		start := cols.ToClient(tok.line, tok.startChar)
		length := cols.ToClient(tok.line, tok.startChar+tok.length) - start
		deltaLine := tok.line - prevEncLine
		deltaStart := start
		if deltaLine == 0 {
			deltaStart = start - prevEncStart
		}
		result = append(result,
			uint32(deltaLine),
			uint32(deltaStart),
			uint32(length),
			tok.tokenType,
			tok.modifiers,
		)
		prevEncLine = tok.line
		prevEncStart = start
	}

	return result
}

// lexedPrefix is the part of source to lex for the tokens in within: up to
// a line end some way past within, room enough for the complete token that
// lexed asks for after it (a doc comment often comes first).
func lexedPrefix(source string, lines ast.Lines, within ast.Span) string {
	const lookahead = 4096
	if within.End >= uint32(len(source))-min(uint32(len(source)), lookahead) {
		return source
	}
	line, _ := lines.Position(within.End + lookahead)
	if line+1 >= len(lines) {
		return source
	}
	return source[:lines[line+1]]
}

// semanticTokensEdits is the one edit that turns previous into current: it
// replaces what lies between their common prefix and common suffix.
func semanticTokensEdits(previous, current []uint32) []protocol.SemanticTokensEdit {
	prefix := 0
	for prefix < len(previous) && prefix < len(current) && previous[prefix] == current[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(previous)-prefix && suffix < len(current)-prefix && previous[len(previous)-1-suffix] == current[len(current)-1-suffix] {
		suffix++
	}
	if prefix == len(previous) && prefix == len(current) {
		return []protocol.SemanticTokensEdit{}
	}
	return []protocol.SemanticTokensEdit{{
		Start:       uint32(prefix),
		DeleteCount: uint32(len(previous) - prefix - suffix),
		Data:        current[prefix : len(current)-suffix],
	}}
}

// semanticResults keeps the last semantic tokens result sent for each open
// document, so a delta request can send only what changed. The server owns
// it: a result is kept only while its document is open and is dropped on
// didClose, so it holds at most one result per open document.
type semanticResults struct {
	mu   sync.Mutex
	next uint64
	last map[string]semanticResult
}

type semanticResult struct {
	id   string
	data []uint32
}

// keep records data as uri's last result and returns its new resultId,
// unique across the session. Nothing is kept for a document that isn't open.
func (r *semanticResults) keep(uri string, data []uint32, open func(string) bool) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.next++
	id := strconv.FormatUint(r.next, 10)
	if !open(uri) {
		delete(r.last, uri)
		return id
	}
	if r.last == nil {
		r.last = make(map[string]semanticResult)
	}
	r.last[uri] = semanticResult{id: id, data: data}
	return id
}

// previous returns uri's last result if its id is id.
func (r *semanticResults) previous(uri, id string) ([]uint32, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	last, ok := r.last[uri]
	if !ok || id == "" || last.id != id {
		return nil, false
	}
	return last.data, true
}

func (r *semanticResults) forget(uri string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.last, uri)
}

// semTokenBuilder collects the tokens that overlap within.
type semTokenBuilder struct {
	lines  ast.Lines
	within ast.Span
	out    []semToken
}

func (b *semTokenBuilder) add(span ast.Span, tokenType, modifiers uint32) {
	if span.End <= b.within.Start || span.Start >= b.within.End {
		return
	}
	line, col := b.lines.Position(span.Start)
	b.out = append(b.out, semToken{line: line, startChar: col, length: int(span.End - span.Start), tokenType: tokenType, modifiers: modifiers})
}

func (b *semTokenBuilder) namespaceDeclarations(source string, file *ast.File) {
	for _, stmt := range file.Stmts {
		ns, ok := stmt.(*ast.Namespace)
		if !ok || ns.Name == nil {
			continue
		}
		last := ast.Span{Start: ns.Name.End - uint32(len(lexer.LastSegment(ns.Name.Text(source)))), End: ns.Name.End}
		b.add(last, semTokNamespace, semModDeclaration)
	}
}

// lexed adds the tokens of all, the lexed source or, when partial, a prefix
// of it. A prefix is lexed as the source is only up to a complete token after
// within: one that a literal or a token's lookahead could not run past. It
// reports false when a partial lexing has no such token, as the tokens in
// within may then be cut short or read differently.
func (b *semTokenBuilder) lexed(all []lexer.Token, partial bool) bool {
	if b.out == nil {
		b.out = make([]semToken, 0, min(len(all)/4, int(b.within.End-b.within.Start)/16+8))
	}
	prev := token.Invalid
	for i := 0; i < len(all); i++ {
		tok := all[i]
		if tok.Start >= b.within.End && !tok.Kind.IsTrivia() && !lexer.OpensLiteral(tok.Kind) {
			return !partial || i+1 < len(all)
		}
		if tok.Kind == token.Whitespace {
			continue
		}
		span := ast.Span{Start: tok.Start, End: tok.End}
		if lexer.OpensLiteral(tok.Kind) {
			i = lexer.LiteralEnd(all, i)
			span.End = all[i].End
		}
		if tokenType, ok := lexedSemanticType(tok.Kind); ok {
			b.add(span, tokenType, 0)
		}
		if prev == token.Attribute && isAttributeName(tok.Kind) {
			b.add(span, semTokDecorator, 0)
		}
		if !tok.Kind.IsTrivia() {
			prev = tok.Kind
		}
	}
	return !partial
}

func isAttributeName(kind token.Kind) bool {
	return kind == token.Identifier || kind == token.NameQualified || kind == token.NameFullyQualified
}
