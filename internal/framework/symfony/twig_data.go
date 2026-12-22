package symfony

import (
	"cmp"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Tusk-PHP/parser/ast"
	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

// A Twig template gets its variables from the PHP that renders it: the array
// a controller's render() or Twig's Environment::render() is passed, the one
// a TemplatedEmail's context() is, or the one a #[Template] action returns.
// TwigData indexes those places by the template they name, per file as files
// are indexed, so a request looks a template up and never scans. What the
// arrays hold is read when a template's variables are first asked for (see
// TwigTypes).

// twigRender is one place that renders a template with data.
type twigRender struct {
	uri string
	// names are the templates it can render, as written.
	names []string
	// method is the method called, and receivers where the expressions it's
	// called on are: one has to be of a type that has the method for this to
	// be a render at all.
	method    string
	receivers []ast.Span
	// attribute is the #[Template] attribute's class as written, for an
	// action whose returned arrays are the data; "" for a call.
	attribute string
	// data are where the arrays passed are.
	data []ast.Span
}

// twigDataArgs is which argument of a method that renders a template holds
// its variables. The template's name is the first (see templateNameMethods).
var twigDataArgs = map[string]int{
	"render": 1, "renderView": 1, "stream": 1, "display": 1,
	"renderBlock": 2, "renderBlockView": 2,
}

// TwigData indexes the places that render Twig templates with data.
type TwigData struct {
	mu     sync.RWMutex
	files  map[string][]twigRender // file → the renders in it
	byName map[string][]twigRender // template name → its renders

	generation atomic.Uint64
}

// NewTwigData returns an empty index.
func NewTwigData() *TwigData {
	return &TwigData{files: map[string][]twigRender{}, byName: map[string][]twigRender{}}
}

// Generation counts the changes to the index.
func (d *TwigData) Generation() uint64 {
	if d == nil {
		return 0
	}
	return d.generation.Load()
}

// IndexFile reads the templates a PHP file renders, replacing what was read
// from it before; an empty source removes it.
func (d *TwigData) IndexFile(uri, source string) {
	if d == nil {
		return
	}
	var renders []twigRender
	// Most files name no template, and are never parsed for one.
	if strings.Contains(source, twigExtension) {
		renders = parseTwigRenders(uri, source)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	old := d.files[uri]
	if len(old) == 0 && len(renders) == 0 || reflect.DeepEqual(old, renders) {
		return
	}
	d.generation.Add(1)
	for _, r := range old {
		for _, name := range r.names {
			kept := slices.DeleteFunc(d.byName[name], func(o twigRender) bool { return o.uri == uri })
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

// rendersOf returns the renders of the template with these names, in the
// order of their files and places.
func (d *TwigData) rendersOf(names []string) []twigRender {
	if d == nil {
		return nil
	}
	var out []twigRender
	d.mu.RLock()
	for _, name := range names {
		out = append(out, d.byName[name]...)
	}
	d.mu.RUnlock()
	slices.SortStableFunc(out, func(a, b twigRender) int {
		return cmp.Or(cmp.Compare(a.uri, b.uri), cmp.Compare(a.data[0].Start, b.data[0].Start))
	})
	return out
}

// twigEmail is a TemplatedEmail being built: its templates and its context
// are set by separate calls.
type twigEmail struct {
	names     []string
	receivers []ast.Span
	data      []ast.Span
}

type twigRenderReader struct {
	uri, source string
	renders     []twigRender
	emails      []*twigEmail
	// emailVars are the emails held in variables of the function being
	// read; emailRoots those of a chain, by where its first expression is.
	emailVars  map[string]*twigEmail
	emailRoots map[uint32]*twigEmail
}

// parseTwigRenders reads the places a file renders templates with data.
func parseTwigRenders(uri, source string) []twigRender {
	p := &twigRenderReader{uri: uri, source: source, emailVars: map[string]*twigEmail{}, emailRoots: map[uint32]*twigEmail{}}
	ast.Walk(phpparser.Parse(source, token.Latest), func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ClassDecl:
			p.classAction(n)
		case *ast.Method:
			clear(p.emailVars)
			p.action(n.Attrs, n)
		case *ast.FunctionDecl:
			clear(p.emailVars)
		case *ast.Assign:
			p.assigned(n)
		case *ast.MethodCall:
			p.call(n)
		}
		return true
	})
	for _, e := range p.emails {
		if len(e.names) > 0 && len(e.data) > 0 {
			slices.Sort(e.names)
			p.renders = append(p.renders, twigRender{uri: uri, names: slices.Compact(e.names), method: "htmlTemplate", receivers: e.receivers, data: e.data})
		}
	}
	return p.renders
}

func (p *twigRenderReader) call(call *ast.MethodCall) {
	method := ast.MethodName(p.source, call)
	switch method {
	case "htmlTemplate", "textTemplate":
		if names := p.templateNames(p.argument(call.Args, 0)); len(names) > 0 {
			root := chainRoot(call)
			e := p.email(root)
			e.names = append(e.names, names...)
			e.receivers = append(e.receivers, call.Object.Bounds(), root.Bounds())
		}
		return
	case "context":
		if data := p.argument(call.Args, 0); data != nil {
			e := p.email(chainRoot(call))
			e.data = append(e.data, data.Bounds())
		}
		return
	}
	at, ok := twigDataArgs[method]
	if !ok {
		return
	}
	names := p.templateNames(p.argument(call.Args, 0, "view", "name"))
	data := p.argument(call.Args, at, "parameters", "context")
	if len(names) == 0 || data == nil {
		return
	}
	p.renders = append(p.renders, twigRender{
		uri: p.uri, names: names, method: method,
		receivers: []ast.Span{call.Object.Bounds()}, data: []ast.Span{data.Bounds()},
	})
}

// argument returns the argument at a position, or the one passed by one of
// names, or nil.
func (p *twigRenderReader) argument(args *ast.ArgList, at int, names ...string) ast.Expr {
	if args == nil {
		return nil
	}
	for i, arg := range args.Args {
		switch {
		case arg.Unpack:
			return nil // what follows could be any argument
		case arg.Name != nil:
			if slices.Contains(names, arg.Name.Text(p.source)) {
				return arg.Value
			}
		case i == at:
			return arg.Value
		}
	}
	return nil
}

// templateNames are the templates an expression names: a string, or either
// side of a ternary.
func (p *twigRenderReader) templateNames(e ast.Expr) []string {
	if t, ok := e.(*ast.Ternary); ok {
		return append(p.templateNames(t.Then), p.templateNames(t.Else)...)
	}
	if name, ok := ast.StringValue(e, p.source); ok && name != "" {
		return []string{name}
	}
	return nil
}

// chainRoot is the first expression of a chain of method calls: `$email` in
// `$email->to(…)->context(…)`.
func chainRoot(e ast.Expr) ast.Expr {
	for {
		call, ok := e.(*ast.MethodCall)
		if !ok {
			return e
		}
		e = call.Object
	}
}

// email is the email a chain starting with root builds.
func (p *twigRenderReader) email(root ast.Expr) *twigEmail {
	if v, ok := root.(*ast.Variable); ok {
		name := v.Text(p.source)
		if p.emailVars[name] == nil {
			p.emailVars[name] = p.newEmail()
		}
		return p.emailVars[name]
	}
	at := root.Bounds().Start
	if p.emailRoots[at] == nil {
		p.emailRoots[at] = p.newEmail()
	}
	return p.emailRoots[at]
}

func (p *twigRenderReader) newEmail() *twigEmail {
	e := &twigEmail{}
	p.emails = append(p.emails, e)
	return e
}

// assigned follows an email into the variable it's assigned to, which held
// another one before.
func (p *twigRenderReader) assigned(a *ast.Assign) {
	if v, ok := a.Target.(*ast.Variable); ok {
		p.emailVars[v.Text(p.source)] = p.email(chainRoot(a.Value))
	}
}

// classAction reads a #[Template] on a class, which is its __invoke()'s.
func (p *twigRenderReader) classAction(class *ast.ClassDecl) {
	for _, member := range class.Members {
		if m, ok := member.(*ast.Method); ok && m.Name != nil && token.EqualFold(m.Name.Text(p.source), "__invoke") {
			p.action(class.Attrs, m)
		}
	}
}

// action adds the arrays an action returns as the data of the template its
// #[Template] attribute, in attrs, names.
func (p *twigRenderReader) action(attrs []*ast.AttributeGroup, m *ast.Method) {
	for _, group := range attrs {
		for _, attr := range group.Attrs {
			if attr.Name == nil {
				continue
			}
			class := attr.Name.Text(p.source)
			if ast.LastSegment(class) != ast.LastSegment(templateAttribute) {
				continue
			}
			names := p.templateNames(p.argument(attr.Args, 0, "template"))
			if data := returnedValues(m.Body); len(names) > 0 && len(data) > 0 {
				p.renders = append(p.renders, twigRender{uri: p.uri, names: names, attribute: class, data: data})
			}
		}
	}
}

// returnedValues are the expressions a method returns itself, not the
// functions and classes written in it.
func returnedValues(body *ast.Block) []ast.Span {
	if body == nil {
		return nil
	}
	var out []ast.Span
	ast.Walk(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Closure, *ast.ClassDecl, *ast.FunctionDecl:
			return false
		case *ast.Return:
			if n.Value != nil {
				out = append(out, n.Value.Bounds())
			}
		}
		return true
	})
	return out
}
