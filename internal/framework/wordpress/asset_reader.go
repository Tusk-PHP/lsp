package wordpress

import (
	"slices"
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// assetReader reads the assets a file registers. A handle is often not a
// string in the call: WordPress and plugins loop over a list of them, or have
// a method that registers what it's given. The reader follows a handle through
// the variables, loops, parameters and lists of the file, and gives up on one
// that comes from anywhere else.
type assetReader struct {
	uri, source string
	tree        *ast.File
	lines       ast.Lines
	assets      []Asset

	functions []assetScope              // in the order they start, so an inner one is after the one around it
	assigned  map[string][]*ast.Assign  // `$name` → what is assigned to it
	looped    map[string][]*ast.Foreach // `$name` → the loops it's the key or value of
	calls     map[string][][]*ast.Arg   // folded name → the calls to a function, or a method of the class, of that name
	returned  []*ast.Return
	// steps bounds the work a file can take, whatever it holds.
	steps int
}

const maxAssetSteps = 20000

// maxHandleLength is the longest handle that is read, in bytes.
const maxHandleLength = 200

// maxAssetDepth is how many variables, loops, parameters and lists a handle is
// followed through.
const maxAssetDepth = 10

// assetScope is a function, a method or a closure. name is empty for a closure.
type assetScope struct {
	span   ast.Span
	name   string
	params []*ast.Param
	// outer is the index of the function around it, or -1.
	outer int
}

// handle is a string the file may give an asset as its handle, and where it is
// written. here is set when that is in the expression read, not somewhere the
// expression takes it from.
type handle struct {
	text string
	span ast.Span
	here bool
}

func newAssetReader(uri, source string, tree *ast.File) *assetReader {
	return &assetReader{
		uri: uri, source: source, tree: tree, lines: ast.NewLines(source), steps: maxAssetSteps,
		assigned: map[string][]*ast.Assign{}, looped: map[string][]*ast.Foreach{}, calls: map[string][][]*ast.Arg{},
	}
}

// isPackagesFile reports whether uri is the file WordPress's build writes with
// the scripts of its packages, such as wp-blocks, which it registers from it.
func isPackagesFile(uri string) bool {
	return strings.HasSuffix(uri, "/wp-includes/assets/script-loader-packages.php")
}

// readPackages reads the packages file: a list by file name, `a11y.js`, whose
// handles are `wp-` and the name.
func (r *assetReader) readPackages() {
	ast.Walk(r.tree, func(n ast.Node) bool {
		list, ok := n.(*ast.Return)
		if !ok {
			return true
		}
		for _, h := range r.each(r.elements(list.Value, true, maxAssetDepth), maxAssetDepth) {
			name, _, _ := strings.Cut(h.text, ".")
			h.span.End = h.span.Start + uint32(len(name))
			h.text = "wp-" + name
			r.add(Script, h, false)
		}
		return false
	})
}

// readCalls reads the calls that register an asset.
func (r *assetReader) readCalls() {
	type registration struct {
		assetFunction
		handle ast.Expr
	}
	var found []registration
	register := func(fn assetFunction, args []*ast.Arg) {
		value := argument(r.source, args, handlePosition, handleParam)
		if value != nil && (fn.registers || fn.enqueues && r.givesSource(args)) {
			found = append(found, registration{fn, value})
		}
	}
	ast.Walk(r.tree, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FunctionDecl:
			r.enter(assetScope{span: n.Span, name: foldedName(r.source, n.Name), params: n.Params})
		case *ast.Method:
			r.enter(assetScope{span: n.Span, name: foldedName(r.source, n.Name), params: n.Params})
		case *ast.Closure:
			r.enter(assetScope{span: n.Span, params: n.Params})
		case *ast.Assign:
			if v, ok := n.Target.(*ast.Variable); ok && n.Op == token.Equals {
				r.assigned[v.Text(r.source)] = append(r.assigned[v.Text(r.source)], n)
			}
		case *ast.Foreach:
			for _, e := range []ast.Expr{n.Key, n.Value} {
				if v, ok := e.(*ast.Variable); ok {
					r.looped[v.Text(r.source)] = append(r.looped[v.Text(r.source)], n)
				}
			}
		case *ast.Return:
			r.returned = append(r.returned, n)
		case *ast.Call:
			name := token.FoldName(ast.FunctionName(r.source, n))
			if fn, ok := assetFunctions[name]; ok {
				register(fn, n.Args.Args)
			}
			r.calls[name] = append(r.calls[name], n.Args.Args)
		case *ast.MethodCall:
			name := token.FoldName(ast.MethodName(r.source, n))
			if kind, ok := assetRegistry(r.source, n.Object); ok && name == "add" {
				register(assetFunction{kind: kind, registers: true}, n.Args.Args)
			}
			if r.isOwn(n.Object) {
				r.calls[name] = append(r.calls[name], n.Args.Args)
			}
		case *ast.StaticCall:
			if r.isOwn(n.Class) {
				name := token.FoldName(ast.MethodName(r.source, n))
				r.calls[name] = append(r.calls[name], n.Args.Args)
			}
		}
		return true
	})
	for _, reg := range found {
		for _, h := range r.handles(reg.handle, maxAssetDepth) {
			r.add(reg.kind, h, !reg.registers)
		}
	}
}

func foldedName(source string, name *ast.Identifier) string {
	if name == nil {
		return ""
	}
	return token.FoldName(name.Text(source))
}

// givesSource reports whether a call that enqueues an asset says what file it
// is, so that it registers it.
func (r *assetReader) givesSource(args []*ast.Arg) bool {
	src := argument(r.source, args, sourcePosition, sourceParam)
	if src == nil {
		return false
	}
	text := src.Bounds().Text(r.source)
	return text != "''" && text != `""` && !token.EqualFold(text, "false") && !token.EqualFold(text, "null")
}

// isOwn reports whether an expression a method is called on is the class the
// call is in.
func (r *assetReader) isOwn(e ast.Expr) bool {
	switch token.FoldName(e.Bounds().Text(r.source)) {
	case "$this", "self", "static":
		return true
	}
	return false
}

func (r *assetReader) add(kind AssetKind, h handle, enqueues bool) {
	if h.text == "" {
		return
	}
	position := func(offset uint32) textpos.Position {
		line, col := r.lines.Position(offset)
		return textpos.Position{Line: line, Character: col}
	}
	asset := Asset{
		Handle:   strings.Clone(h.text), // not to keep the whole source
		Kind:     kind,
		URI:      r.uri,
		Range:    textpos.Range{Start: position(h.span.Start), End: position(h.span.End)},
		enqueues: enqueues,
	}
	if !slices.Contains(r.assets, asset) {
		r.assets = append(r.assets, asset)
	}
}

// enter adds a function that starts after those already read.
func (r *assetReader) enter(fn assetScope) {
	fn.outer = r.scope(fn.span.Start)
	r.functions = append(r.functions, fn)
}

// scope returns the index in functions of the innermost one around offset, or
// -1 for the file's own code.
func (r *assetReader) scope(offset uint32) int {
	i := sort.Search(len(r.functions), func(i int) bool { return r.functions[i].span.Start > offset }) - 1
	for i >= 0 && r.functions[i].span.End <= offset {
		i = r.functions[i].outer
	}
	return i
}

// step reports whether there is any work left to do at depth.
func (r *assetReader) step(depth int) bool {
	return depth > 0 && r.spend(1)
}

// spend takes n steps, one for each value looked at or made, and reports
// whether there were that many left.
func (r *assetReader) spend(n int) bool {
	r.steps -= n
	return r.steps > 0
}

// handles returns the strings an expression may be, or none when it can't be
// told.
func (r *assetReader) handles(e ast.Expr, depth int) []handle {
	if !r.step(depth) {
		return nil
	}
	switch e := e.(type) {
	case *ast.Literal:
		if e.End-e.Start > 2*maxHandleLength {
			return nil
		}
		text, ok := ast.StringValue(e, r.source)
		if !ok {
			return nil
		}
		span := e.Span
		if inner := (ast.Span{Start: span.Start + 1, End: span.End - 1}); inner.Text(r.source) == text {
			span = inner
		}
		return []handle{{text, span, true}}
	case *ast.StringPart:
		return []handle{{e.Text(r.source), e.Span, true}}
	case *ast.Binary:
		if e.Op != token.Dot {
			return nil
		}
		return r.joined(e.Span, []ast.Expr{e.Left, e.Right}, depth)
	case *ast.InterpolatedString:
		return r.joined(e.Span, e.Parts, depth)
	case *ast.Variable:
		return r.variable(e, depth)
	case *ast.ArrayDimFetch:
		return r.column(e, depth)
	}
	return nil
}

// each returns the strings any of values may be, which are written elsewhere
// than the expression being read.
func (r *assetReader) each(values []ast.Expr, depth int) []handle {
	var out []handle
	for _, value := range values {
		out = append(out, r.handles(value, depth-1)...)
	}
	for i := range out {
		out[i].here = false
	}
	return out
}

// column returns what `$row['handle']` may be in a loop over a list of rows.
func (r *assetReader) column(e *ast.ArrayDimFetch, depth int) []handle {
	row, ok := e.Array.(*ast.Variable)
	if !ok || e.Dim == nil {
		return nil
	}
	column := strings.Trim(e.Dim.Bounds().Text(r.source), `'"`)
	var values []ast.Expr
	for _, loop := range r.loops(row, false) {
		for _, element := range r.elements(loop.Subject, false, depth-1) {
			fields, ok := element.(*ast.Array)
			if !ok || !r.spend(len(fields.Items)) {
				continue
			}
			for _, field := range fields.Items {
				if field == nil {
					continue
				}
				if key, ok := ast.StringValue(field.Key, r.source); ok && key == column {
					values = append(values, field.Value)
				}
			}
		}
	}
	return r.each(values, depth)
}

// loops returns the loops around the variable, in its function, that give it
// their keys, or their values.
func (r *assetReader) loops(v *ast.Variable, keys bool) []*ast.Foreach {
	name, scope := v.Text(r.source), r.scope(v.Start)
	looped := r.looped[name]
	if !r.spend(len(looped)) {
		return nil
	}
	var out []*ast.Foreach
	for _, loop := range looped {
		key, ok := loop.Key.(*ast.Variable)
		if loop.Start <= v.Start && v.Start < loop.End && r.scope(loop.Start) == scope && keys == (ok && key.Text(r.source) == name) {
			out = append(out, loop)
		}
	}
	return out
}

// assignedTo returns what the variable's function assigns to it before it's
// read, the last one last.
func (r *assetReader) assignedTo(v *ast.Variable) []ast.Expr {
	assigned := r.assigned[v.Text(r.source)]
	if !r.spend(len(assigned)) {
		return nil
	}
	scope := r.scope(v.Start)
	var out []ast.Expr
	for _, a := range assigned {
		if a.End <= v.Start && r.scope(a.Start) == scope {
			out = append(out, a.Value)
		}
	}
	return out
}

// joined returns what parts, which make up the expression at span, may be put
// together.
func (r *assetReader) joined(span ast.Span, parts []ast.Expr, depth int) []handle {
	out := []handle{{"", span, true}}
	for _, part := range parts {
		values := r.handles(part, depth-1)
		if !r.spend(len(out) * len(values)) {
			return nil
		}
		var next []handle
		for _, before := range out {
			for _, value := range values {
				if len(before.text)+len(value.text) > maxHandleLength {
					continue
				}
				joined := handle{before.text + value.text, before.span, before.here}
				if !value.here {
					joined.span, joined.here = value.span, false
				}
				next = append(next, joined)
			}
		}
		out = next
	}
	return out
}

// variable returns the strings a variable may hold: what was last assigned to it
// in its function, what a loop there gives it, or what the function is called
// with.
func (r *assetReader) variable(v *ast.Variable, depth int) []handle {
	values := r.assignedTo(v)
	if len(values) > 1 {
		values = values[len(values)-1:]
	}
	for _, keys := range []bool{true, false} {
		for _, loop := range r.loops(v, keys) {
			values = append(values, r.elements(loop.Subject, keys, depth-1)...)
		}
	}
	if scope := r.scope(v.Start); scope >= 0 && r.functions[scope].name != "" {
		fn, name := r.functions[scope], v.Text(r.source)
		for i, param := range fn.params {
			if param.Var == nil || param.Var.Text(r.source) != name {
				continue
			}
			calls := r.calls[fn.name]
			if !r.spend(len(calls)) {
				return nil
			}
			for _, call := range calls {
				if value := argument(r.source, call, i, strings.TrimPrefix(name, "$")); value != nil {
					values = append(values, value)
				}
			}
		}
	}
	return r.each(values, depth)
}

// elements returns the keys of a list, or its values: of an array, a variable
// that holds one, or a function or method of the file that returns one. A list
// a filter may change is read as it's given to it.
func (r *assetReader) elements(e ast.Expr, keys bool, depth int) []ast.Expr {
	if !r.step(depth) {
		return nil
	}
	var lists []ast.Expr // that this one is
	switch e := e.(type) {
	case *ast.Array:
		if !r.spend(len(e.Items)) {
			return nil
		}
		var out []ast.Expr
		for _, item := range e.Items {
			switch {
			case item == nil || item.Unpack || keys && item.Key == nil:
			case keys:
				out = append(out, item.Key)
			default:
				out = append(out, item.Value)
			}
		}
		return out
	case *ast.Variable:
		lists = r.assignedTo(e)
	case *ast.Call:
		name := token.FoldName(ast.FunctionName(r.source, e))
		if name == "apply_filters" {
			lists = []ast.Expr{argument(r.source, e.Args.Args, 1, "value")}
		} else {
			lists = r.returnedBy(name)
		}
	case *ast.MethodCall:
		if r.isOwn(e.Object) {
			lists = r.returnedBy(token.FoldName(ast.MethodName(r.source, e)))
		}
	case *ast.StaticCall:
		if r.isOwn(e.Class) {
			lists = r.returnedBy(token.FoldName(ast.MethodName(r.source, e)))
		}
	}
	var out []ast.Expr
	for _, list := range lists {
		values := r.elements(list, keys, depth-1)
		if !r.spend(len(values)) {
			return nil
		}
		out = append(out, values...)
	}
	return out
}

// returnedBy returns what the file's function or method of a name returns.
func (r *assetReader) returnedBy(name string) []ast.Expr {
	if !r.spend(len(r.returned)) {
		return nil
	}
	var out []ast.Expr
	for _, ret := range r.returned {
		if scope := r.scope(ret.Start); name != "" && scope >= 0 && r.functions[scope].name == name {
			out = append(out, ret.Value)
		}
	}
	return out
}
