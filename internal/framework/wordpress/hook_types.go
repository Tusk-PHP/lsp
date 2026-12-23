package wordpress

import (
	"strings"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// HookTypes types the parameters of the callbacks added to WordPress's hooks
// from what the calls that fire the hook pass: the @param at the same place
// in the docblock above the call, or else the argument's own type. A hook's
// types are worked out the first time one is asked for and kept until the
// index changes.
type HookTypes struct {
	Hooks *Hooks
	Index *symbols.Index

	mu         sync.Mutex
	generation uint64
	cache      map[string][]resolve.ResolvedType // by hook, its arguments' types
}

// maxHookTypes bounds the cache; it is emptied when full.
const maxHookTypes = 512

// ClosureParam types a parameter of a closure given to add_action() or
// add_filter(). It is the resolver's ClosureParam hook.
func (t *HookTypes) ClosureParam(r *resolve.Resolver, site resolve.ClosureParamSite) resolve.ResolvedType {
	if !hookFunctions[token.FoldName(strings.TrimPrefix(site.Function, `\`))].adds {
		return resolve.ResolvedType{}
	}
	if argument(site.Source, site.Args, 1, hookCallbackParam) != site.Closure.Value {
		return resolve.ResolvedType{}
	}
	name, ok := ast.StringValue(argument(site.Source, site.Args, 0, hookNameParam), site.Source)
	if !ok {
		return resolve.ResolvedType{}
	}
	return t.argumentType(r, name, site.Index)
}

// CallbackParam types a parameter of a function or method added to hooks by
// its name: the union of what each of them passes. It is the resolver's
// CallbackParam hook.
func (t *HookTypes) CallbackParam(r *resolve.Resolver, site resolve.CallbackParamSite) resolve.ResolvedType {
	hooks := t.Hooks.addedTo(callback{class: site.Class, name: site.Function}, func(adds, class string) bool {
		return token.EqualFold(adds, class) || t.Index.IsSubtypeOf(adds, class) || t.Index.IsSubtypeOf(class, adds)
	})
	var parts []resolve.ResolvedType
	for _, hook := range hooks {
		typ := t.argumentType(r, hook, site.Index)
		if typ.IsEmpty() {
			return resolve.ResolvedType{} // it may be given anything
		}
		parts = append(parts, typ)
	}
	return resolve.MakeUnion(parts, false)
}

// argumentType is the type of the argument at index a hook gives its
// callbacks, or the empty type when it can't be told.
func (t *HookTypes) argumentType(r *resolve.Resolver, hook string, index int) resolve.ResolvedType {
	generation := t.Index.Generation()
	t.mu.Lock()
	if t.generation != generation || len(t.cache) >= maxHookTypes {
		t.generation, t.cache = generation, map[string][]resolve.ResolvedType{}
	}
	types, ok := t.cache[hook]
	t.mu.Unlock()
	if !ok {
		cuts := r.Cuts()
		types = t.typeHook(r, hook)
		if r.Cuts() == cuts {
			t.mu.Lock()
			if t.generation == generation {
				t.cache[hook] = types
			}
			t.mu.Unlock()
		}
	}
	if index < 0 || index >= len(types) {
		return resolve.ResolvedType{}
	}
	return types[index]
}

// firedArgument collects what the calls that fire a hook say about one of its
// arguments.
type firedArgument struct {
	parts      []resolve.ResolvedType
	documented bool // a docblock gives its type
	unknown    bool // a call passes something whose type can't be told
	anything   bool // a docblock says it's mixed
}

func (t *HookTypes) typeHook(r *resolve.Resolver, hook string) []resolve.ResolvedType {
	files := map[string]siteFile{}
	var args []firedArgument
	for _, c := range t.Hooks.Calls(hook) {
		if !c.function.fires {
			continue
		}
		f, ok := files[c.URI]
		if !ok {
			f.source = t.Index.GetFileSource(c.URI)
			f.file = parser.ParseFileIn(f.source, t.Index.GrammarOf(c.URI))
			files[c.URI] = f
		}
		if f.file == nil || !c.in(f.source) {
			continue // changed on disk: it will be read again
		}
		doc := parser.ParseDocBlock(c.Doc(f.source))
		for len(args) < max(len(c.args), len(doc.Params)) {
			args = append(args, firedArgument{})
		}
		back := r.InFile(c.URI, f.source)
		for i := range args {
			arg := &args[i]
			if i < len(doc.Params) && doc.Params[i].Type != "" {
				typ := r.DocType(doc.Params[i].Type, f.file)
				arg.documented = true
				arg.anything = arg.anything || typ.IsEmpty() || typ.FQN == "mixed"
				arg.parts = append(arg.parts, typ)
				continue
			}
			typ := resolve.ResolvedType{}
			if i < len(c.args) {
				if e := ast.ExprSpanning(f.file.Tree, c.args[i]); e != nil {
					typ = r.NodeType(f.file, e).Generalized()
				}
			} else if !c.unread {
				continue // not passed here
			}
			if typ.IsEmpty() || typ.FQN == "mixed" {
				arg.unknown = true
				continue
			}
			arg.parts = append(arg.parts, typ)
		}
		back()
	}
	types := make([]resolve.ResolvedType, len(args))
	for i, arg := range args {
		// An argument whose type a call doesn't tell is what the hook's
		// documentation says, when it has any.
		if arg.anything || arg.unknown && !arg.documented {
			continue
		}
		types[i] = resolve.MakeUnion(arg.parts, false)
	}
	return types
}
