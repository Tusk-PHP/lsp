package completion

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func (p *Provider) completeMemberAccess(r *resolve.Resolver, source string, pos protocol.Position, file *parser.FileNode, parenAfterCursor bool) []protocol.CompletionItem {
	resolved := r.ReceiverTypeAt(source, pos, file)
	if resolved.FQN == "object" && len(resolved.Fields) > 0 {
		return objectShapeCompletions(resolved)
	}
	typeName := resolved.MemberOwner()
	if typeName == "" {
		return nil
	}
	if p.container != nil {
		if binding := p.container.ResolveDependency(typeName); binding != nil {
			typeName = binding.Concrete
		}
	}
	var items []protocol.CompletionItem
	enclosing := resolve.FindEnclosingClass(file, pos)
	members := p.index.GetClassMembers(typeName)
	// What @mixin tags bring in, after the class's own members.
	for _, mixin := range r.MixinTypes(resolved) {
		members = append(members, p.index.GetClassMembers(mixin.MemberOwner())...)
	}
	distance := memberDistances(members)
	seen := make(map[string]bool, len(members))
	// Local scopes of the model a query builder is for: $query->active().
	for _, sc := range r.Scopes(resolved) {
		seen[sc.Name] = true
		items = append(items, p.scopeItem(sc, parenAfterCursor))
	}
	for _, m := range members {
		// A class can reach its own private members, on any instance of itself.
		if m.IsStatic || (m.Visibility == "private" && (enclosing == "" || m.ParentFQN != enclosing)) {
			continue
		}
		// Members come closest first, so an override hides what it overrides.
		if seen[m.Name] {
			continue
		}
		seen[m.Name] = true
		item := protocol.CompletionItem{Label: m.Name, SortText: rankKey(rankMember, distance[m.ParentFQN], strings.TrimPrefix(m.Name, "$"))}
		p.describeMember(&item, m)
		switch m.Kind {
		case symbols.KindMethod:
			item.Kind = protocol.CompletionItemKindMethod
			if parenAfterCursor {
				item.InsertText = m.Name
			} else {
				item.InsertText = m.Name + "($0)"
				item.InsertTextFormat = 2
			}
		case symbols.KindProperty:
			item.Label = strings.TrimPrefix(m.Name, "$")
			item.Kind = protocol.CompletionItemKindProperty
		}
		items = append(items, item)
	}
	return items
}

// objectShapeCompletions offers the properties of an object shape such as
// object{name: string, age?: int}.
func objectShapeCompletions(rt resolve.ResolvedType) []protocol.CompletionItem {
	items := make([]protocol.CompletionItem, 0, len(rt.Fields))
	for _, f := range rt.Fields {
		if f.Key == "" {
			continue
		}
		items = append(items, protocol.CompletionItem{
			Label:    f.Key,
			Kind:     protocol.CompletionItemKindProperty,
			Detail:   f.Type.FullString(),
			SortText: rankKey(rankMember, 0, f.Key),
		})
	}
	return items
}

func (p *Provider) completeStaticAccess(r *resolve.Resolver, source string, pos protocol.Position, file *parser.FileNode, parenAfterCursor bool) []protocol.CompletionItem {
	recv, _ := r.ReceiverAt(source, pos, file)
	typeName := ""
	// $class:: where $class is a class-string<Foo>.
	if t := resolve.ClassStringTarget(recv.Type); t.FQN != "" && !resolve.IsBuiltinTypeName(t.FQN) {
		typeName = t.FQN
	}
	if typeName == "" {
		return nil
	}
	// Resolve Laravel facades: show the concrete class's instance methods as
	// static completions alongside the facade's own members.
	var facadeConcrete string
	if p.container != nil && p.framework == "laravel" {
		facadeConcrete = p.container.ResolveFacade(typeName)
	}
	// Inside an instance method, self::, static:: and parent:: can also call
	// instance methods (parent::__construct(), parent::setData()), since they
	// keep $this. Private members of another class stay out of reach.
	instanceCalls := false
	enclosing := ""
	if recv.ForwardsCaller {
		enclosing = resolve.FindEnclosingClass(file, pos)
		if m := resolve.FindEnclosingMethod(file, pos); m != nil && !m.IsStatic {
			instanceCalls = true
		}
	}
	var items []protocol.CompletionItem
	seen := map[string]bool{}
	memberSets := []string{typeName}
	forwarded := map[string]bool{}
	if facadeConcrete != "" {
		memberSets = append(memberSets, facadeConcrete)
		forwarded[facadeConcrete] = true
	}
	// What the class forwards static calls to, as an Eloquent model does to
	// its query builder, and that type's @mixin (the base query builder).
	for _, fwd := range r.ForwardTypes(resolve.ResolvedType{FQN: typeName}) {
		for _, t := range append([]resolve.ResolvedType{fwd}, r.MixinTypes(fwd)...) {
			if fqn := t.MemberOwner(); fqn != "" && !forwarded[fqn] {
				memberSets = append(memberSets, fqn)
				forwarded[fqn] = true
			}
		}
	}
	// Local scopes, callable statically through the forward: Category::active().
	for _, fwd := range r.ForwardTypes(resolve.ResolvedType{FQN: typeName}) {
		for _, sc := range r.Scopes(fwd) {
			if seen[sc.Name] {
				continue
			}
			seen[sc.Name] = true
			items = append(items, p.scopeItem(sc, parenAfterCursor))
		}
	}
	for set, fqn := range memberSets {
		members := p.index.GetClassMembers(fqn)
		distance := memberDistances(members)
		for _, m := range members {
			isFacadeForwarded := forwarded[fqn] && m.Kind == symbols.KindMethod && m.Visibility == "public" && !strings.HasPrefix(m.Name, "__")
			isInstanceCall := instanceCalls && m.Kind == symbols.KindMethod
			if !isFacadeForwarded && !isInstanceCall && !m.IsStatic && m.Kind != symbols.KindConstant && m.Kind != symbols.KindEnumCase {
				continue
			}
			if enclosing != "" && m.Visibility == "private" && m.ParentFQN != enclosing {
				continue
			}
			if seen[m.Name] {
				continue
			}
			seen[m.Name] = true
			// A facade's forwarded methods come after the facade's own members.
			item := protocol.CompletionItem{Label: m.Name, SortText: rankKey(rankMember, set*100+distance[m.ParentFQN], strings.TrimPrefix(m.Name, "$"))}
			p.describeMember(&item, m)
			switch m.Kind {
			case symbols.KindMethod:
				item.Kind = protocol.CompletionItemKindMethod
				if parenAfterCursor {
					item.InsertText = m.Name
				} else {
					item.InsertText = m.Name + "($0)"
					item.InsertTextFormat = 2
				}
			case symbols.KindConstant:
				item.Kind = protocol.CompletionItemKindConstant
			case symbols.KindEnumCase:
				item.Kind = protocol.CompletionItemKindEnumMember
			case symbols.KindProperty:
				if m.IsStatic {
					item.Kind = protocol.CompletionItemKindProperty
				} else {
					continue
				}
			}
			items = append(items, item)
		}
	}
	return items
}

func extractClassBefore(prefix, op string) string {
	idx := strings.LastIndex(prefix, op)
	if idx < 0 {
		return ""
	}
	before := strings.TrimSpace(prefix[:idx])
	for i := len(before) - 1; i >= 0; i-- {
		ch := before[i]
		if !(ch >= 'a' && ch <= 'z') && !(ch >= 'A' && ch <= 'Z') && !(ch >= '0' && ch <= '9') && ch != '_' && ch != '\\' {
			return before[i+1:]
		}
	}
	return before
}

// scopeItem is the completion item for a model's local scope, called by its
// scope name (active for scopeActive) on the model or its query builder.
func (p *Provider) scopeItem(sc resolve.Scope, parenAfterCursor bool) protocol.CompletionItem {
	item := protocol.CompletionItem{Label: sc.Name, SortText: rankKey(rankMember, 0, sc.Name)}
	p.describeMember(&item, sc.Method)
	item.Label = sc.Name
	item.Kind = protocol.CompletionItemKindMethod
	if parenAfterCursor {
		item.InsertText = sc.Name
	} else {
		item.InsertText = sc.Name + "($0)"
		item.InsertTextFormat = 2
	}
	return item
}
