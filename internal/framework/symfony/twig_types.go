package symfony

import (
	"strings"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// TwigVar is a variable a template can read. Its type is the union of what
// each place passes, and empty when none of them is known.
type TwigVar struct {
	Name string
	Type resolve.ResolvedType
	// Sites are where it gets its value: the array key that names it in the
	// PHP that renders the template, its entry in twig.globals, or the `for`
	// or `set` that declares it in the template.
	Sites []TwigSite
}

// TwigSite is a place in a file.
type TwigSite struct {
	URI   string
	Range textpos.Range
}

// TwigTypes types the variables Twig templates get (see TwigData) from the
// expressions passed, where they're written, and answers what is under the
// cursor in a template. What a template gets is worked out the first time
// it's asked for and kept until the index or the renders change.
type TwigTypes struct {
	Data      *TwigData
	Templates *Templates
	Index     *symbols.Index
	// ServiceClass gives the class of a service by its id, for the services
	// twig.globals names; "" when it isn't known.
	ServiceClass func(id string) string

	mu    sync.Mutex
	cache map[string]twigTypesEntry
}

type twigTypesEntry struct {
	indexGen, dataGen uint64
	vars              []TwigVar
}

// maxTwigTypes bounds the cache; it is emptied when full.
const maxTwigTypes = 512

// passed returns the variables the places that render the template at uri
// pass it. The result is shared and read-only.
func (t *TwigTypes) passed(r *resolve.Resolver, uri string) []TwigVar {
	names := t.Templates.NamesOf(uri)
	if len(names) == 0 {
		return nil
	}
	key := strings.Join(names, "\x00")
	indexGen, dataGen := t.Index.Generation(), t.Data.Generation()
	t.mu.Lock()
	e, ok := t.cache[key]
	t.mu.Unlock()
	if ok && e.indexGen == indexGen && e.dataGen == dataGen {
		return e.vars
	}
	cuts := r.Cuts()
	vars := t.typeRenders(r, t.Data.rendersOf(names))
	if r.Cuts() == cuts {
		t.mu.Lock()
		if t.cache == nil || len(t.cache) >= maxTwigTypes {
			t.cache = map[string]twigTypesEntry{}
		}
		t.cache[key] = twigTypesEntry{indexGen: indexGen, dataGen: dataGen, vars: vars}
		t.mu.Unlock()
	}
	return vars
}

func (t *TwigTypes) typeRenders(r *resolve.Resolver, renders []twigRender) []TwigVar {
	c := &twigVarCollector{at: map[string]int{}}
	var d *twigDataReader
	for _, render := range renders {
		if d == nil || d.uri != render.uri {
			source := t.source(render.uri)
			if source == "" {
				continue
			}
			d = &twigDataReader{
				r: r, uri: render.uri, collect: c,
				file:  parser.ParseFileIn(source, t.Index.GrammarOf(render.uri)),
				lines: ast.NewLines(source),
			}
		}
		back := r.InFile(d.uri, d.file.Source)
		if t.isRender(d, render) {
			d.formViews = render.attribute != "" || d.receiverIs(render, abstractControllerFQN)
			d.reads = 0
			for _, span := range render.data {
				if e := ast.ExprSpanning(d.file.Tree, span); e != nil {
					d.read(e)
				}
			}
		}
		back()
	}
	return c.typed()
}

// isRender reports whether what looks like a render is one: what the call
// is on has the method, or the attribute is Symfony's.
func (t *TwigTypes) isRender(d *twigDataReader, render twigRender) bool {
	if render.attribute != "" {
		return token.EqualFold(strings.TrimPrefix(d.r.ResolveClassName(render.attribute, d.file), `\`), templateAttribute)
	}
	for _, class := range d.receiverClasses(render) {
		if hasTemplateMethod(t.Index, class, render.method) {
			return true
		}
	}
	return false
}

func (t *TwigTypes) source(uri string) string {
	if source := t.Index.GetFileSource(uri); source != "" {
		return source
	}
	source, err := symbols.ReadURIText(uri)
	if err != nil {
		return ""
	}
	return source
}

// twigVarCollector merges the places a variable is passed, and their types.
type twigVarCollector struct {
	vars  []TwigVar
	types [][]resolve.ResolvedType
	at    map[string]int
}

func (c *twigVarCollector) add(name string, typ resolve.ResolvedType, site TwigSite) {
	i, ok := c.at[name]
	if !ok {
		i = len(c.vars)
		c.at[name] = i
		c.vars, c.types = append(c.vars, TwigVar{Name: name}), append(c.types, nil)
	}
	c.vars[i].Sites = append(c.vars[i].Sites, site)
	c.types[i] = append(c.types[i], typ)
}

func (c *twigVarCollector) typed() []TwigVar {
	for i := range c.vars {
		c.vars[i].Type = resolve.MakeUnion(c.types[i], false)
	}
	return c.vars
}

// twigDataReader reads the variables passed in one file.
type twigDataReader struct {
	r       *resolve.Resolver
	uri     string
	file    *parser.FileNode
	lines   ast.Lines
	collect *twigVarCollector
	// formViews is set where Symfony passes a form's view in place of the
	// form: a controller's own methods and #[Template].
	formViews bool
	// reads counts the expressions read for the render.
	reads int
}

func (d *twigDataReader) receiverClasses(render twigRender) []string {
	var classes []string
	for _, span := range render.receivers {
		if e := ast.ExprSpanning(d.file.Tree, span); e != nil {
			classes = append(classes, d.r.NodeType(d.file, e).ClassNames()...)
		}
	}
	return classes
}

func (d *twigDataReader) receiverIs(render twigRender, class string) bool {
	for _, c := range d.receiverClasses(render) {
		if c == class || d.r.Index.IsSubtypeOf(c, class) {
			return true
		}
	}
	return false
}

// maxTwigDataReads bounds the expressions read for one render, through
// variables, spreads and merges: data merged with itself again and again
// would double them each time.
const maxTwigDataReads = 100

// read adds the variables an expression passed as a template's data holds:
// the items of an array literal or compact(), those of a variable assigned
// one and the items set on it since, both sides of `+`, what
// array_merge() joins, and the fields of anything typed as an array shape.
// Anything else passes nothing that can be told.
func (d *twigDataReader) read(e ast.Expr) {
	if d.reads++; d.reads > maxTwigDataReads {
		return
	}
	switch e := e.(type) {
	case *ast.Array:
		for _, item := range e.Items {
			switch {
			case item == nil || item.Value == nil:
			case item.Unpack:
				d.read(item.Value)
			case item.Key != nil:
				if key, ok := ast.StringValue(item.Key, d.file.Source); ok {
					d.add(key, d.typeOf(item.Value), item.Key.Bounds())
				}
			}
		}
		return
	case *ast.Binary:
		if e.Op == token.Plus {
			d.read(e.Left)
			d.read(e.Right)
			return
		}
	case *ast.Call:
		switch name := token.FoldName(ast.FunctionName(d.file.Source, e)); name {
		case "compact":
			d.compact(e.Args)
			return
		case "array_merge", "array_replace":
			for _, arg := range e.Args.Args {
				if arg.Value != nil {
					d.read(arg.Value)
				}
			}
			return
		}
	case *ast.Variable:
		if d.variable(e) {
			return
		}
	}
	for _, field := range d.r.NodeType(d.file, e).Fields {
		d.add(field.Key, field.Type, e.Bounds())
	}
}

// variable reads the array a variable was assigned, and the items set on
// it from there to the read: `$data['key'] = …`.
func (d *twigDataReader) variable(v *ast.Variable) bool {
	assigned, ok := d.r.AssignedValue(d.file, v)
	if !ok {
		return false
	}
	d.read(assigned)
	name := v.Text(d.file.Source)
	ast.Walk(d.file.Tree, func(n ast.Node) bool {
		span := n.Bounds()
		if span.End <= assigned.Bounds().End || span.Start >= v.Start {
			return false
		}
		a, ok := n.(*ast.Assign)
		if !ok {
			return true
		}
		if dim, ok := a.Target.(*ast.ArrayDimFetch); ok && dim.Dim != nil && a.Op == token.Equals && dim.Array.Bounds().Text(d.file.Source) == name {
			if key, ok := ast.StringValue(dim.Dim, d.file.Source); ok {
				d.add(key, d.typeOf(a.Value), dim.Dim.Bounds())
			}
		}
		return true
	})
	return true
}

func (d *twigDataReader) compact(args *ast.ArgList) {
	for _, arg := range args.Args {
		name, ok := ast.StringValue(arg.Value, d.file.Source)
		if !ok {
			continue
		}
		line, col := d.lines.Position(arg.Value.Bounds().Start)
		typ := d.r.ResolveVariableTypeTyped("$"+name, d.r.Lines(d.file.Source), textpos.Position{Line: line, Character: col}, d.file)
		d.add(name, d.asPassed(typ), arg.Value.Bounds())
	}
}

func (d *twigDataReader) add(name string, typ resolve.ResolvedType, span ast.Span) {
	if !isTwigVarName(name) {
		return
	}
	// A quoted key's name, without its quotes.
	if text := span.Text(d.file.Source); len(text) == len(name)+2 && text[1:len(text)-1] == name {
		span.Start++
		span.End--
	}
	d.collect.add(name, typ, TwigSite{URI: d.uri, Range: rangeOf(d.lines, int(span.Start), int(span.End))})
}

func (d *twigDataReader) typeOf(e ast.Expr) resolve.ResolvedType {
	return d.asPassed(d.r.NodeType(d.file, e))
}

// asPassed is the type a template gets a value with: a form given to a
// controller's render() reaches it as its view.
func (d *twigDataReader) asPassed(typ resolve.ResolvedType) resolve.ResolvedType {
	typ = knownType(typ.Generalized())
	if !d.formViews {
		return typ
	}
	parts := typ.Parts()
	views := make([]resolve.ResolvedType, len(parts))
	for i, part := range parts {
		if part.FQN == formFQN || d.r.Index.IsSubtypeOf(part.FQN, formFQN) {
			part = resolve.ResolvedType{FQN: formViewFQN}
		}
		views[i] = part
	}
	return resolve.MakeUnion(views, typ.Nullable)
}

const formViewFQN = `Symfony\Component\Form\FormView`

// knownType is typ, or an empty type for one that says nothing.
func knownType(typ resolve.ResolvedType) resolve.ResolvedType {
	if typ.FQN == "mixed" {
		return resolve.ResolvedType{}
	}
	return typ
}

// rangeOf is the range from start to end, offsets in the text of lines.
func rangeOf(lines ast.Lines, start, end int) textpos.Range {
	var rng textpos.Range
	rng.Start.Line, rng.Start.Character = lines.Position(uint32(start))
	rng.End.Line, rng.End.Character = lines.Position(uint32(end))
	return rng
}
