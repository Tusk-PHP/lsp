package livewire

import (
	"slices"

	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

// maxPath bounds how many names of a property path are followed.
const maxPath = 16

// walker follows a property path, `form.tags.main`, from a component. It
// reads each file at most once.
type walker struct {
	views *Views
	files map[string]*phpFile
}

type phpFile struct {
	uri, src string
	tree     *ast.File
}

// value is what a path leads to: a property, or an item of the array it
// holds.
type value struct {
	symbol *symbols.Symbol
	typ    resolve.ResolvedType
	// array is the array as the property's default writes it, or nil.
	array    *ast.Array
	file     *phpFile
	declared *Location
	// item is set for an item of the property's value.
	item bool
}

func (w *walker) walk(class string, segs []segment) (value, bool) {
	if len(segs) == 0 || len(segs) > maxPath {
		return value{}, false
	}
	val, ok := w.property(class, segs[0])
	for _, s := range segs[1:] {
		if !ok {
			break
		}
		val, ok = w.item(val, s)
	}
	return val, ok
}

func (w *walker) property(class string, s segment) (value, bool) {
	if !s.identifier() {
		return value{}, false
	}
	sym := property(w.views.Index, class, s.name)
	if sym == nil {
		return value{}, false
	}
	return value{symbol: sym, typ: w.views.Resolver().MemberTypeForCall(sym, nil, class, nil, nil)}, true
}

// item is what a name leads to from a value: a property of an object, or
// an item of an array.
func (w *walker) item(from value, s segment) (value, bool) {
	for _, class := range from.typ.ClassNames() {
		if val, ok := w.property(class, s); ok {
			return val, true
		}
	}
	to := value{symbol: from.symbol, item: true}
	if s.unknown {
		// Whichever item it is, they are of one type.
		s.name = ""
	}
	r := w.views.Resolver()
	for _, part := range from.typ.Parts() {
		if to.typ = r.OffsetType(part, s.name); !to.typ.IsEmpty() {
			break
		}
	}
	if arr := w.defaultOf(&from); arr != nil {
		for _, it := range arr.Items {
			if key, ok := itemKey(it, from.file.src); ok && key == s.name {
				to.array, _ = it.Value.(*ast.Array)
				to.file = from.file
				to.declared = from.file.location(it.Key)
			}
		}
	}
	return to, !to.typ.IsEmpty() || to.declared != nil
}

// children offers the names that can follow a value in a path.
func (w *walker) children(val value) []Item {
	var items []Item
	add := func(name, detail string) {
		if name != "" && !slices.ContainsFunc(items, func(i Item) bool { return i.Label == name }) {
			items = append(items, Item{Label: name, Insert: name, Detail: detail})
		}
	}
	for _, class := range val.typ.ClassNames() {
		items = append(items, propertyItems(w.views.Index, class)...)
	}
	for _, part := range val.typ.Parts() {
		for _, f := range part.Fields {
			add(f.Key, f.Type.FullString())
		}
	}
	if arr := w.defaultOf(&val); arr != nil {
		for _, it := range arr.Items {
			if key, ok := itemKey(it, val.file.src); ok {
				add(key, "")
			}
		}
	}
	return items
}

// itemKey returns the string key of an array's item.
func itemKey(it *ast.ArrayItem, src string) (string, bool) {
	if it == nil || it.Key == nil {
		return "", false
	}
	return ast.StringValue(it.Key, src)
}

// defaultOf returns the array a value has as the code writes it: the
// property's default, read from its file when first asked for.
func (w *walker) defaultOf(val *value) *ast.Array {
	if val.array != nil || val.declared != nil || len(val.typ.ClassNames()) > 0 {
		return val.array
	}
	f := w.file(val.symbol.URI)
	if f == nil {
		return nil
	}
	lines := ast.NewLines(f.src)
	ast.Walk(f.tree, func(n ast.Node) bool {
		item, ok := n.(*ast.PropertyItem)
		if !ok || item.Var == nil {
			return val.array == nil
		}
		line, _ := lines.Position(item.Var.Start)
		if item.Var.Text(f.src) == val.symbol.Name && val.symbol.Range.Start.Line <= line && line <= val.symbol.Range.End.Line {
			val.array, _ = item.Default.(*ast.Array)
			val.file = f
		}
		return false
	})
	return val.array
}

func (w *walker) file(uri string) *phpFile {
	if f, ok := w.files[uri]; ok {
		return f
	}
	var f *phpFile
	if src := w.views.Read(uri); src != "" {
		f = &phpFile{uri: uri, src: src, tree: phpparser.Parse(src, token.Latest)}
	}
	if w.files == nil {
		w.files = map[string]*phpFile{}
	}
	w.files[uri] = f
	return f
}

func (f *phpFile) location(e ast.Expr) *Location {
	lines, span := ast.NewLines(f.src), e.Bounds()
	loc := &Location{URI: f.uri}
	loc.Range.Start.Line, loc.Range.Start.Character = lines.Position(span.Start)
	loc.Range.End.Line, loc.Range.End.Character = lines.Position(span.End)
	return loc
}
