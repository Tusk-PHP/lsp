package analyzer

import (
	"context"
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/token"
)

// namedTargets is target, and for a class one more for each alias
// class_alias() gives it, which finds the uses written with that alias.
func (a *Analyzer) namedTargets(target referenceTarget) []referenceTarget {
	targets := []referenceTarget{target}
	if target.written == "" {
		return targets
	}
	for _, alias := range a.index.ClassAliases(target.sym.FQN) {
		if slices.ContainsFunc(targets, func(t referenceTarget) bool { return token.EqualFold(t.written, alias.Name) }) {
			continue
		}
		named := *target.sym
		named.Name = shortName(alias.Name)
		targets = append(targets, referenceTarget{sym: &named, family: target.family, written: alias.Name})
	}
	return targets
}

// joinAliased adds the uses of the class target written with its aliases to
// refs, and the strings that name the class in the class_alias() calls.
func (a *Analyzer) joinAliased(ctx context.Context, r *resolve.Resolver, target referenceTarget, refs *References, readDocument func(string) string, uri, source string) {
	for _, alias := range a.index.ClassAliases(target.sym.FQN) {
		if alias.Range == (protocol.Range{}) {
			continue
		}
		loc := protocol.Location{URI: alias.URI, Range: alias.Range}
		refs.Locations = append(refs.Locations, loc)
		if !token.EqualFold(alias.Target, target.sym.FQN) || a.index.IsVendorFile(alias.URI) {
			refs.aliased = append(refs.aliased, loc)
		}
	}
	for _, named := range a.namedTargets(target)[1:] {
		found := a.targetOccurrences(ctx, r, named, readDocument, uri, source)
		for _, loc := range found.Locations {
			if !slices.Contains(refs.Locations, loc) {
				refs.aliased = append(refs.aliased, loc)
			}
		}
		refs.join(found)
	}
}

// writtenAt reports whether name, a name of target's class written at offset
// of doc, is the one of the class's names target looks for.
func (t referenceTarget) writtenAt(doc *sourcectx.Document, offset uint32, name string) bool {
	return t.written == "" || token.EqualFold(writtenClass(doc.File(), doc.Position(offset), name), t.written)
}

// isClass reports whether name, written in the doc comment at offset of doc,
// names target's class as target looks for it.
func (t referenceTarget) isClass(doc *sourcectx.Document, offset uint32, name string) bool {
	class := t.written
	if class == "" {
		class = t.sym.FQN
	}
	return token.EqualFold(writtenClass(doc.File(), doc.Position(offset), name), class)
}

// writtenClass is the fully qualified name that name, which starts at pos of
// file, is written for: an alias stays the alias.
func writtenClass(file *parser.FileNode, pos protocol.Position, name string) string {
	for _, use := range file.Uses {
		if use.StartLine == pos.Line && use.StartCol == pos.Character {
			return use.FullName
		}
	}
	return file.NamespaceAt(pos.Line, pos.Character).ResolveClassName(name)
}

// namesAlias reports whether the name at the cursor, which gives the class
// sym, is an alias of it. An alias is a string in a class_alias() call, which
// a rename of the class leaves alone, so it can't be renamed from there.
func (a *Analyzer) namesAlias(ctx *sourcectx.NameContext, sym *symbols.Symbol) bool {
	if !sym.IsClassLike() || len(a.index.ClassAliases(sym.FQN)) == 0 {
		return false
	}
	for _, name := range []string{writtenClass(ctx.File, ctx.WordRange.Start, ctx.SymbolText), strings.TrimPrefix(ctx.SymbolText, `\`)} {
		if token.EqualFold(name, sym.FQN) {
			return false
		}
		if a.index.IsClassAlias(name) {
			return true
		}
	}
	return false
}

// aliasedNames gives the strings that name a moved class in the file's
// class_alias() calls the class's new name.
func (f *movedNames) aliasedNames() {
	for _, alias := range f.file.ClassAliases {
		target, moved := f.moves.target(alias.Target)
		if !moved || !alias.Literal {
			continue
		}
		end := f.lines[alias.StartLine] + uint32(alias.StartCol+len(shortName(alias.Target)))
		start := uint32(strings.LastIndexAny(f.source[:end], `'"`) + 1)
		separator := `\`
		if strings.Contains(f.source[start:end], `\\`) {
			separator = `\\`
		}
		if f.source[start] == '\\' {
			target = `\` + target
		}
		f.edits = append(f.edits, protocol.TextEdit{
			Range:   protocol.Range{Start: f.position(start), End: f.position(end)},
			NewText: strings.ReplaceAll(target, `\`, separator),
		})
	}
}
