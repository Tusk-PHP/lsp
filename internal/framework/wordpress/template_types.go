package wordpress

import (
	"sort"
	"strings"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// TemplateTypes types the variables templates get (see TemplateData) from
// the expressions passed, where they're written: a variable passed in
// several places has the union of their types. A template's types are worked
// out the first time one is asked for and kept until the index or the
// template data change.
type TemplateTypes struct {
	Data  *TemplateData
	Index *symbols.Index

	mu    sync.Mutex
	cache map[string]templateTypesEntry
}

type templateTypesEntry struct {
	indexGen, dataGen uint64
	vars              map[string]resolve.ResolvedType // by name, with `$`
}

// maxTemplateTypes bounds the cache; it is emptied when full.
const maxTemplateTypes = 512

// VarType returns the type of the variable name (with its `$`) the template
// at uri gets, or an empty type. It is the resolver's TemplateVar hook.
func (t *TemplateTypes) VarType(r *resolve.Resolver, uri, name string) resolve.ResolvedType {
	if t == nil || t.Data == nil {
		return resolve.ResolvedType{}
	}
	var indexGen uint64
	if t.Index != nil {
		indexGen = t.Index.Generation()
	}
	dataGen := t.Data.Generation()
	t.mu.Lock()
	e, ok := t.cache[uri]
	t.mu.Unlock()
	if ok && e.indexGen == indexGen && e.dataGen == dataGen {
		return e.vars[name]
	}

	renders := t.Data.rendersOf(uri)
	if len(renders) == 0 {
		return resolve.ResolvedType{}
	}
	cuts := r.Cuts()
	vars := t.typeRenders(r, renders)
	if r.Cuts() == cuts {
		t.mu.Lock()
		if t.cache == nil || len(t.cache) >= maxTemplateTypes {
			t.cache = map[string]templateTypesEntry{}
		}
		t.cache[uri] = templateTypesEntry{indexGen: indexGen, dataGen: dataGen, vars: vars}
		t.mu.Unlock()
	}
	return vars[name]
}

// siteFile is a file that renders templates, parsed once while typing.
type siteFile struct {
	source string
	file   *parser.FileNode
}

// typeRenders types what the renders pass: each extracted key as its own
// variable, and `$args` as the shape of the whole array.
func (t *TemplateTypes) typeRenders(r *resolve.Resolver, renders []templateRender) map[string]resolve.ResolvedType {
	files := map[string]siteFile{}
	parts := map[string][]resolve.ResolvedType{}
	shapes := make([]map[string]resolve.ResolvedType, 0, len(renders))
	unreadable := false
	for _, render := range renders {
		f, ok := files[render.uri]
		if !ok {
			f.source = t.source(render.uri)
			if f.source != "" {
				f.file = parser.ParseFileIn(f.source, t.Index.GrammarOf(render.uri))
			}
			files[render.uri] = f
		}
		if f.file == nil {
			unreadable = true
			continue
		}
		shape := make(map[string]resolve.ResolvedType, len(render.vars))
		for _, v := range render.vars {
			typ := t.exprType(r, render.uri, f, v)
			shape[v.key] = typ
			if render.extract && isVarName(v.key) {
				parts["$"+v.key] = append(parts["$"+v.key], typ)
			}
		}
		unreadable = unreadable || render.opaque
		shapes = append(shapes, shape)
	}
	vars := make(map[string]resolve.ResolvedType, len(parts)+1)
	for name, types := range parts {
		if u := resolve.MakeUnion(types, false); !u.IsEmpty() {
			vars[name] = u
		}
	}
	if unreadable {
		shapes = nil
	}
	if args := argsShape(shapes); !args.IsEmpty() {
		vars["$args"] = args
	}
	return vars
}

// exprType types the expression passed for v, in the file it's written in.
func (t *TemplateTypes) exprType(r *resolve.Resolver, uri string, f siteFile, v templateVar) resolve.ResolvedType {
	e := ast.ExprSpanning(f.file.Tree, ast.Span{Start: v.start, End: v.end})
	if e == nil {
		return resolve.ResolvedType{}
	}
	back := r.InFile(uri, f.source)
	defer back()
	typ := r.NodeType(f.file, e).Generalized()
	if len(typ.ClassNames()) == 0 {
		if assigned := assignedPropertyType(r, f, e); !assigned.IsEmpty() {
			typ = assigned
		}
	}
	if typ.FQN == "mixed" {
		return resolve.ResolvedType{}
	}
	return typ
}

// assignedPropertyType types `$this->prop` from the values its class
// assigns to it, when it's declared with no class, as WooCommerce's emails
// declare their `$object` `object|bool` and pass it to their templates once
// they've set it to the order. It is empty for any other expression, or a
// property the class doesn't assign an object to.
func assignedPropertyType(r *resolve.Resolver, f siteFile, e ast.Expr) resolve.ResolvedType {
	name, ok := thisProperty(e, f.source)
	if !ok {
		return resolve.ResolvedType{}
	}
	class := enclosingClass(f.file.Tree, e.Bounds().Start)
	if class == nil {
		return resolve.ResolvedType{}
	}
	var parts []resolve.ResolvedType
	ast.Walk(class, func(n ast.Node) bool {
		a, ok := n.(*ast.Assign)
		if !ok || a.Op != token.Equals {
			return true
		}
		if prop, ok := thisProperty(a.Target, f.source); ok && prop == name {
			parts = append(parts, r.NodeType(f.file, a.Value).Generalized())
		}
		return true
	})
	typ := resolve.MakeUnion(parts, false)
	if len(typ.ClassNames()) == 0 {
		return resolve.ResolvedType{}
	}
	return typ
}

// enclosingClass returns the class declaration around offset.
func enclosingClass(tree *ast.File, offset uint32) *ast.ClassDecl {
	var found *ast.ClassDecl
	ast.Walk(tree, func(n ast.Node) bool {
		span := n.Bounds()
		if offset < span.Start || offset > span.End {
			return false
		}
		if c, ok := n.(*ast.ClassDecl); ok {
			found = c
		}
		return true
	})
	return found
}

// argsShape is the array shape `$args` has: the keys every render passes,
// typed as the union of what they pass, and the keys only some pass, as
// optional. It is empty when a render's data can't be read.
func argsShape(shapes []map[string]resolve.ResolvedType) resolve.ResolvedType {
	if len(shapes) == 0 {
		return resolve.ResolvedType{}
	}
	count := map[string]int{}
	types := map[string][]resolve.ResolvedType{}
	for _, shape := range shapes {
		for key, typ := range shape {
			count[key]++
			types[key] = append(types[key], typ)
		}
	}
	keys := make([]string, 0, len(count))
	for key := range count {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	fields := make([]resolve.ShapeEntry, 0, len(keys))
	for _, key := range keys {
		typ := resolve.MakeUnion(types[key], false)
		if typ.IsEmpty() {
			typ = resolve.ResolvedType{FQN: "mixed"}
		}
		fields = append(fields, resolve.ShapeEntry{Key: key, Type: typ, Optional: count[key] < len(shapes)})
	}
	return resolve.ArrayShape(fields)
}

func (t *TemplateTypes) source(uri string) string {
	if t.Index != nil {
		if src := t.Index.GetFileSource(uri); src != "" {
			return src
		}
	}
	src, err := symbols.ReadURIText(uri)
	if err != nil {
		return ""
	}
	return src
}

// isVarName reports whether extract() makes a variable of key.
func isVarName(key string) bool {
	if key == "" || key == "this" || strings.HasPrefix(key, "GLOBALS") {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if c == '_' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c >= 0x80 || i > 0 && '0' <= c && c <= '9' {
			continue
		}
		return false
	}
	return true
}
