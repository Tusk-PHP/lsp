package symbols

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/stubs"
)

const builtinRegistryURI = "builtin"

func isBuiltinURI(uri string) bool {
	return uri == builtinRegistryURI || strings.HasPrefix(uri, "builtin://")
}

// isPHPBuiltinURI reports whether uri holds PHP's own builtins: the generated
// registry or an embedded PHP stub. Other built-in files, such as the WP-CLI
// stubs a WordPress workspace adds, aren't PHP's and stay when the PHP
// profile changes.
func isPHPBuiltinURI(uri string) bool {
	return uri == builtinRegistryURI || strings.HasPrefix(uri, "builtin://php/")
}

func (p BuiltinProfile) Equal(other BuiltinProfile) bool {
	a, b := normalizeBuiltinProfile(p), normalizeBuiltinProfile(other)
	return a.PHPVersion == b.PHPVersion && slices.Equal(a.Extensions, b.Extensions) && a.Grammars == b.Grammars
}

func (idx *Index) ReplaceBuiltins(profile BuiltinProfile) {
	profile = normalizeBuiltinProfile(profile)
	entries := stubs.BuiltinPHPForProfile(stubs.Profile{PHPVersion: profile.PHPVersion, Extensions: profile.Extensions})
	uris := make([]string, len(entries))
	decls := make([][]*Symbol, len(entries))
	grammars := make([]token.Version, len(entries))
	for i, entry := range entries {
		uris[i] = "builtin://" + entry.Path
		if file := parser.ParseFileIn(entry.Content, builtinGrammars); file != nil {
			decls[i] = fileDeclarations(uris[i], file)
			grammars[i] = file.Grammar
		}
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if idx.grammars != profile.Grammars {
		idx.grammars = profile.Grammars
		idx.grammarEpoch++
	}
	for uri := range idx.fileSymbols {
		if isPHPBuiltinURI(uri) {
			idx.removeFileSymbols(uri)
		}
	}
	idx.registerBuiltinRegistryLocked(profile)
	for i, entry := range entries {
		if decls[i] == nil {
			continue
		}
		idx.fileSource[uris[i]] = indexedText{text: entry.Content, from: SourceBuiltin, grammar: grammars[i]}
		idx.addDeclarationsLocked(uris[i], decls[i], SourceBuiltin)
	}
}

func (idx *Index) declaredOverBuiltinLocked(sym *Symbol) bool {
	if sym.Source != SourceBuiltin {
		return false
	}
	holder := sym.FQN
	if sym.Kind.IsMember() {
		holder = sym.ParentFQN
	}
	prev := idx.symbols[holder]
	return prev != nil && prev.Source != SourceBuiltin && prev.Source != SourceGenerated
}

func (idx *Index) builtinLocked(fqn string) *Symbol {
	if sym := idx.symbols[fqn]; sym != nil && sym.Source == SourceBuiltin {
		return sym
	}
	if defs := idx.shadowed[fqn]; len(defs) > 0 && defs[0].Source == SourceBuiltin {
		return defs[0]
	}
	return nil
}
