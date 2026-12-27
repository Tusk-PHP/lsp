package completion

import (
	"fmt"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/types"
)

// describeMember fills in a member item's detail and documentation, or marks
// it to be filled in by completionItem/resolve, and says whether the member is
// deprecated, which editors show before resolving. Over a class with hundreds of
// members, formatting them all is most of a completion request's time.
func (p *Provider) describeMember(item *protocol.CompletionItem, m *symbols.Symbol) {
	item.Deprecated = m.IsDeprecated()
	if !p.lazyDetail {
		item.Detail = formatDetail(m)
	}
	if !p.lazyDocumentation {
		item.Documentation = formatDocumentation(m)
	}
	if p.lazyDetail || p.lazyDocumentation {
		item.Data = &protocol.CompletionItemData{Symbol: m.FQN}
	}
}

// ResolveCompletionItem fills in what describeMember left for later.
func (p *Provider) ResolveCompletionItem(item protocol.CompletionItem) protocol.CompletionItem {
	if item.Data == nil || item.Data.Symbol == "" {
		return item
	}
	sym := p.index.Lookup(item.Data.Symbol)
	if sym == nil {
		return item
	}
	if item.Detail == "" {
		item.Detail = formatDetail(sym)
	}
	if item.Documentation == "" {
		item.Documentation = formatDocumentation(sym)
	}
	return item
}

func symKind(kind symbols.SymbolKind) protocol.CompletionItemKind {
	switch kind {
	case symbols.KindClass:
		return protocol.CompletionItemKindClass
	case symbols.KindInterface:
		return protocol.CompletionItemKindInterface
	case symbols.KindEnum:
		return protocol.CompletionItemKindEnum
	case symbols.KindFunction:
		return protocol.CompletionItemKindFunction
	case symbols.KindMethod:
		return protocol.CompletionItemKindMethod
	case symbols.KindProperty:
		return protocol.CompletionItemKindProperty
	case symbols.KindConstant:
		return protocol.CompletionItemKindConstant
	case symbols.KindEnumCase:
		return protocol.CompletionItemKindEnumMember
	default:
		return protocol.CompletionItemKindText
	}
}

// formatDetail builds the detail string shown next to the completion label.
// Format: ParentFQN::name(params): returnType
// e.g.  Illuminate\Database\Eloquent\Collection::all($columns): array<TKey, TValue>
func formatDetail(sym *symbols.Symbol) string {
	owner := sym.ParentFQN
	switch sym.Kind {
	case symbols.KindMethod:
		params := fmtParams(sym)
		ret := resolveReturnType(sym)
		if owner != "" {
			return fmt.Sprintf("%s::%s(%s): %s", owner, sym.Name, params, ret)
		}
		return fmt.Sprintf("%s(%s): %s", sym.Name, params, ret)
	case symbols.KindProperty:
		typ := sym.Type.Text()
		if typ == "" {
			typ = docblockVarType(sym)
		}
		if typ == "" {
			typ = "mixed"
		}
		if owner != "" {
			return fmt.Sprintf("%s::$%s: %s", owner, strings.TrimPrefix(sym.Name, "$"), typ)
		}
		return typ
	case symbols.KindConstant, symbols.KindEnumCase:
		if owner != "" {
			return owner + "::" + sym.Name
		}
		return sym.FQN
	default:
		return sym.FQN
	}
}

func fmtParams(sym *symbols.Symbol) string {
	var params []string
	for _, p := range sym.Params {
		s := ""
		if p.Type != nil {
			s += types.RenderTypeExpr(p.Type.Text()) + " "
		}
		if p.IsVariadic {
			s += "..."
		}
		s += p.Name
		params = append(params, s)
	}
	return strings.Join(params, ", ")
}

// resolveReturnType gets the return type from the type hint or @return docblock.
// Keeps generic type parameters (e.g. array<TKey, TValue>) intact.
func resolveReturnType(sym *symbols.Symbol) string {
	if sym.ReturnType != nil {
		return types.RenderTypeExpr(sym.ReturnType.Text())
	}
	if sym.DocComment != "" {
		if doc := parser.ParseDocBlock(sym.DocComment); doc.Return.Type != "" {
			return types.RenderTypeExpr(doc.Return.Type)
		}
	}
	return "mixed"
}

// docblockVarType extracts the type from a @var docblock annotation.
func docblockVarType(sym *symbols.Symbol) string {
	if sym.DocComment == "" {
		return ""
	}
	doc := parser.ParseDocBlock(sym.DocComment)
	if len(doc.Vars) == 0 {
		return ""
	}
	return types.RenderTypeExpr(doc.Vars[0].Type)
}

func formatDocumentation(sym *symbols.Symbol) string {
	if sym.DocComment == "" {
		return ""
	}
	return parser.ParseDocBlock(sym.DocComment).Summary
}
