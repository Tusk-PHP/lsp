package wordpress

import (
	"path"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Tusk-PHP/lsp/internal/php/ast"
	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A template rendered by WordPress or WooCommerce gets its variables from
// the call that renders it: wc_get_template() and wc_get_template_html()
// extract() their argument array, so each key is a variable, and
// load_template() and get_template_part() hand it over as `$args`
// (wc_get_template() does too). TemplateData indexes those calls by the
// template they name, per file as files are indexed, so a request looks a
// template up and never scans.

// templateCall is how a function that renders a template takes its
// arguments.
type templateCall struct {
	name    int  // the argument naming the template
	part    int  // get_template_part()'s $name, or -1
	args    int  // the argument array
	extract bool // its keys become variables, as well as $args
	path    bool // name is a file path, not a template's name
}

var templateCalls = map[string]templateCall{
	"wc_get_template":      {name: 0, part: -1, args: 1, extract: true},
	"wc_get_template_html": {name: 0, part: -1, args: 1, extract: true},
	"load_template":        {name: 0, part: -1, args: 2, path: true},
	"get_template_part":    {name: 0, part: 1, args: 2},
}

// templateRender is one call rendering a template with data.
type templateRender struct {
	uri string
	// names are what the template may be called: a path relative to the
	// template folders, such as `emails/customer-completed-order.php`, or
	// for load_template() the file's own path.
	names   []string
	extract bool
	vars    []templateVar
	// opaque is set when the data can't be read in full, as for an array
	// built elsewhere.
	opaque bool
}

// templateVar is one key passed to a template, and where the expression
// passed for it is in the file of the call.
type templateVar struct {
	key        string
	start, end uint32
}

// TemplateData indexes the calls that render templates and the data they
// pass.
type TemplateData struct {
	mu     sync.RWMutex
	files  map[string][]templateRender // file → the renders in it
	byName map[string][]templateRender // template name → its renders

	generation atomic.Uint64
}

// NewTemplateData returns an empty index.
func NewTemplateData() *TemplateData {
	return &TemplateData{files: map[string][]templateRender{}, byName: map[string][]templateRender{}}
}

// Generation counts the changes to the index.
func (d *TemplateData) Generation() uint64 {
	if d == nil {
		return 0
	}
	return d.generation.Load()
}

// IndexFile reads the templates a file renders, replacing what was read from
// it before; an empty source removes it.
func (d *TemplateData) IndexFile(uri, source string) {
	if d == nil {
		return
	}
	var renders []templateRender
	if mayRenderTemplates(source) {
		renders = parseTemplateRenders(uri, source)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	old, had := d.files[uri]
	if !had && len(renders) == 0 || had && reflect.DeepEqual(old, renders) {
		return
	}
	d.generation.Add(1)
	for _, r := range old {
		for _, name := range r.names {
			kept := d.byName[name][:0]
			for _, o := range d.byName[name] {
				if o.uri != uri {
					kept = append(kept, o)
				}
			}
			if len(kept) == 0 {
				delete(d.byName, name)
			} else {
				d.byName[name] = kept
			}
		}
	}
	if len(renders) == 0 {
		delete(d.files, uri)
		return
	}
	d.files[uri] = renders
	for _, r := range renders {
		for _, name := range r.names {
			d.byName[name] = append(d.byName[name], r)
		}
	}
}

// mayRenderTemplates is a cheap test of whether a file can render a
// template, so most files are never parsed.
func mayRenderTemplates(source string) bool {
	return strings.Contains(source, "_template") // wc_get_template, load_template, get_template_part
}

// rendersOf returns the renders of the template file at uri: those naming
// any tail of its path. The result is shared and read-only.
func (d *TemplateData) rendersOf(uri string) []templateRender {
	p, err := symbols.URIToPath(uri)
	if err != nil {
		return nil
	}
	p = strings.ReplaceAll(p, `\`, "/")
	d.mu.RLock()
	defer d.mu.RUnlock()
	if len(d.byName) == 0 {
		return nil
	}
	var out []templateRender
	for i := 0; i < len(p); i++ {
		if i > 0 && p[i-1] != '/' {
			continue
		}
		out = append(out, d.byName[p[i:]]...)
	}
	return out
}

// parseTemplateRenders reads the template renders in a file.
func parseTemplateRenders(uri, source string) []templateRender {
	tree := phpparser.Parse(source, token.Latest)
	var renders []templateRender
	var props map[string][]string
	dir := ""
	if p, err := symbols.URIToPath(uri); err == nil {
		dir = path.Dir(strings.ReplaceAll(p, `\`, "/"))
	}
	ast.Walk(tree, func(n ast.Node) bool {
		call, ok := n.(*ast.Call)
		if !ok || call.Args == nil {
			return true
		}
		spec, ok := templateCalls[strings.ToLower(ast.FunctionName(source, call))]
		if !ok || len(call.Args.Args) <= spec.name {
			return true
		}
		arg := func(i int) ast.Expr {
			if i < 0 || i >= len(call.Args.Args) || call.Args.Args[i].Name != nil || call.Args.Args[i].Unpack {
				return nil
			}
			return call.Args.Args[i].Value
		}
		var names []string
		switch {
		case spec.path:
			if p, ok := filePath(arg(spec.name), source, dir); ok {
				names = []string{p}
			}
		default:
			if props == nil {
				props = propertyStrings(tree, source)
			}
			names = templateNames(arg(spec.name), source, props)
			if spec.part >= 0 {
				names = partNames(names, arg(spec.part), source)
			}
		}
		if len(names) == 0 {
			return true
		}
		r := templateRender{uri: uri, names: names, extract: spec.extract}
		r.vars, r.opaque = argumentArray(arg(spec.args), source)
		if len(r.vars) > 0 || r.opaque {
			renders = append(renders, r)
		}
		return true
	})
	return renders
}

// templateNames returns the template names an expression gives: a string,
// or `$this->prop` for a property the file assigns strings to, such as a
// WooCommerce email's `$this->template_html = 'emails/…php'`.
func templateNames(e ast.Expr, source string, props map[string][]string) []string {
	if s, ok := ast.StringValue(e, source); ok && s != "" {
		return []string{strings.TrimPrefix(s, "/")}
	}
	if name, ok := thisProperty(e, source); ok {
		return props[name]
	}
	return nil
}

// partNames returns the files get_template_part() looks for: `{slug}-{name}.php`
// when the name is a string, then `{slug}.php`.
func partNames(slugs []string, name ast.Expr, source string) []string {
	var out []string
	for _, slug := range slugs {
		if n, ok := ast.StringValue(name, source); ok && n != "" {
			out = append(out, slug+"-"+n+".php")
		}
		out = append(out, slug+".php")
	}
	return out
}

// filePath reads load_template()'s file: a string, or `__DIR__ . '/x.php'`.
func filePath(e ast.Expr, source, dir string) (string, bool) {
	if s, ok := ast.StringValue(e, source); ok && strings.HasPrefix(s, "/") {
		return path.Clean(s), true
	}
	b, ok := e.(*ast.Binary)
	if !ok || b.Op != token.Dot || dir == "" {
		return "", false
	}
	m, ok := b.Left.(*ast.MagicConst)
	if !ok || m.Kind != token.DirConst {
		return "", false
	}
	rest, ok := ast.StringValue(b.Right, source)
	if !ok || !strings.HasPrefix(rest, "/") {
		return "", false
	}
	return path.Clean(dir + rest), true
}

// thisProperty returns the name of the property `$this->name` reads.
func thisProperty(e ast.Expr, source string) (string, bool) {
	f, ok := e.(*ast.PropertyFetch)
	if !ok || f.Nullsafe {
		return "", false
	}
	v, ok := f.Object.(*ast.Variable)
	if !ok || v.Text(source) != "$this" {
		return "", false
	}
	id, ok := f.Name.(*ast.IdentifierExpr)
	if !ok {
		return "", false
	}
	return id.Text(source), true
}

// propertyStrings returns the strings the file assigns to each property of
// `$this`.
func propertyStrings(tree *ast.File, source string) map[string][]string {
	props := map[string][]string{}
	ast.Walk(tree, func(n ast.Node) bool {
		a, ok := n.(*ast.Assign)
		if !ok || a.Op != token.Equals {
			return true
		}
		name, ok := thisProperty(a.Target, source)
		if !ok {
			return true
		}
		if s, ok := ast.StringValue(a.Value, source); ok && s != "" {
			props[name] = append(props[name], strings.TrimPrefix(s, "/"))
		}
		return true
	})
	return props
}

// argumentArray reads the keys of an argument array literal and where the
// value of each is. Anything else, or an item whose key isn't a string,
// makes the data opaque.
func argumentArray(e ast.Expr, source string) ([]templateVar, bool) {
	if e == nil {
		return nil, false
	}
	arr, ok := e.(*ast.Array)
	if !ok {
		return nil, true
	}
	vars := make([]templateVar, 0, len(arr.Items))
	opaque := false
	for _, item := range arr.Items {
		if item == nil {
			continue
		}
		key, ok := ast.StringValue(item.Key, source)
		if !ok || item.Value == nil || item.Unpack {
			opaque = true
			continue
		}
		span := item.Value.Bounds()
		vars = append(vars, templateVar{key: key, start: span.Start, end: span.End})
	}
	return vars, opaque
}
