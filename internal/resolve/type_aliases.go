package resolve

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// expandTypeAliases replaces the names of owner's type aliases in rt, declared
// or imported with @phpstan-type and @phpstan-import-type, with the types they
// stand for.
func (r *Resolver) expandTypeAliases(rt ResolvedType, owner string) ResolvedType {
	return r.expandAliasesSeen(rt, owner, nil)
}

// aliasKey is an alias being expanded: one that names itself stays a name.
type aliasKey struct{ owner, name string }

func (r *Resolver) expandAliasesSeen(rt ResolvedType, owner string, seen []aliasKey) ResolvedType {
	if owner == "" || r.Index == nil {
		return rt
	}
	if sym := r.Index.Lookup(owner); sym == nil || len(sym.TypeAliases()) == 0 {
		return rt
	}
	return rt.transform(func(t ResolvedType) ResolvedType {
		if !t.isPlainName() || t.Qualified || strings.Contains(t.FQN, "\\") || symbols.IsPHPBuiltinType(t.FQN) {
			return t
		}
		out, ok := r.aliasedType(aliasKey{owner, t.FQN}, seen)
		if !ok {
			return t
		}
		if t.Nullable {
			return MakeUnion([]ResolvedType{out}, true)
		}
		return out
	})
}

// isPlainName reports whether rt is a name and nothing else: no arguments,
// signature, fields or literal value.
func (rt ResolvedType) isPlainName() bool {
	return rt.FQN != "" && rt.Literal == "" && len(rt.Params) == 0 && rt.Callable == nil && rt.Shape == ""
}

// aliasedType is the type an alias stands for, with the aliases in it
// expanded too.
func (r *Resolver) aliasedType(key aliasKey, seen []aliasKey) (ResolvedType, bool) {
	if slices.Contains(seen, key) {
		return ResolvedType{}, false
	}
	alias, ok := r.Index.LookupTypeAlias(key.owner, key.name)
	if !ok {
		return ResolvedType{}, false
	}
	seen = append(seen[:len(seen):len(seen)], key)
	if alias.Import != nil {
		return r.aliasedType(aliasKey{alias.Import.FromFQN, alias.Import.ImportedAs}, seen)
	}
	return r.expandAliasesSeen(r.parseType(alias.Type), key.owner, seen), true
}

func ownerScopeFQN(member *symbols.Symbol, pos textpos.Position, file *parser.FileNode) string {
	if member != nil {
		if member.ParentFQN != "" {
			return member.ParentFQN
		}
		switch member.Kind {
		case symbols.KindClass, symbols.KindInterface, symbols.KindTrait, symbols.KindEnum:
			return member.FQN
		}
	}
	return FindEnclosingClass(file, pos)
}
