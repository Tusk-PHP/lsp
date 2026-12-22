package livewire

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// Volt writes a component in its view. With its class API the view declares
// `new class extends Component`, as one of Livewire 4's does (see
// ClassSource). With its functional API it calls functions: `state()`
// declares properties, and each closure held in a variable is a method. Volt
// makes a class out of those, and so does FunctionalClass.

const voltNamespace = `Livewire\Volt`

// FunctionalClass returns the class a view written with Volt's functional API
// stands for, and the PHP block that says so. It is nil for any other view,
// and for a page that has its components in `@volt`.
func FunctionalClass(uri, view string) (class *parser.ClassNode, block string) {
	if !strings.Contains(view, voltNamespace) || strings.Contains(view, "@volt") {
		return nil, ""
	}
	block, ok := phpBlock(view)
	if !ok || declaresClass(block) || !strings.Contains(block, voltNamespace) {
		return nil, ""
	}
	r := voltReader{phpSource: parsePHP(block), seen: map[string]bool{}}
	for _, stmt := range r.tree.Stmts {
		if s, ok := stmt.(*ast.ExprStmt); ok {
			r.statement(s.Expr)
		}
	}
	if !r.isVolt {
		return nil, ""
	}
	return r.class(uri), block
}

// voltReader writes a component's functions as the members of a class.
type voltReader struct {
	*phpSource
	isVolt bool // it calls one of Volt's functions
	first  uint32

	traits              []string
	properties, methods strings.Builder
	// propertyAt and methodAt are where each is in the view.
	propertyAt, methodAt []uint32
	seen                 map[string]bool
}

// chained is a call after another: the `->locked()` of `state('id')->locked()`.
type chained struct {
	method string
	args   *ast.ArgList
}

// voltCall splits an expression into the function of Volt's it calls first
// and the methods called on what that returns.
func (r *voltReader) voltCall(e ast.Expr) (name string, call *ast.Call, then []chained) {
	for {
		switch n := e.(type) {
		case *ast.MethodCall:
			then = append(then, chained{ast.MethodName(r.src, n), n.Args})
			e = n.Object
			continue
		case *ast.Call:
			if name, ok := r.voltFunction(n); ok && n.Args != nil {
				if !r.isVolt {
					r.isVolt, r.first = true, n.Start
				}
				return name, n, then
			}
		}
		return "", nil, nil
	}
}

func (r *voltReader) statement(e ast.Expr) {
	if assign, ok := e.(*ast.Assign); ok {
		r.variable(assign)
		return
	}
	name, call, then := r.voltCall(e)
	switch name {
	case "state":
		r.state(call.Args, then)
	case "form":
		if class := argument(r.src, call.Args, 0, "class"); class != nil {
			property, ok := ast.StringValue(argument(r.src, call.Args, 1, "propertyName"), r.src)
			if !ok {
				property = "form"
			}
			r.property(property, class.Bounds().Start, r.className(class), "", "")
		}
	case "mount":
		if len(call.Args.Args) > 0 {
			r.method("mount", call.Start, call.Args.Args[0].Value, "public ")
		}
	case "uses", "usesPagination", "usesFileUploads":
		r.use(chained{name, call.Args})
		for _, c := range then {
			r.use(c)
		}
	}
}

func (r *voltReader) use(c chained) {
	switch c.method {
	case "usesPagination":
		r.traits = append(r.traits, `\`+paginationTrait)
	case "usesFileUploads":
		r.traits = append(r.traits, `\`+uploadsTrait)
	case "uses":
		arg := argument(r.src, c.args, 0, "name")
		if array, ok := arg.(*ast.Array); ok {
			for _, it := range array.Items {
				if it != nil {
					r.trait(it.Value)
				}
			}
			return
		}
		r.trait(arg)
	}
}

func (r *voltReader) trait(e ast.Expr) {
	if name := r.className(e); name != "" {
		r.traits = append(r.traits, name)
	}
}

// className returns the class `Name::class` names, as a class body names it.
func (r *voltReader) className(e ast.Expr) string {
	if class := r.classConst(e); class != "" {
		return `\` + class
	}
	return ""
}

// state reads the properties `state()` declares: `state('a', 1)`,
// `state(['a' => 1, 'b'])` or `state(a: 1)`.
func (r *voltReader) state(args *ast.ArgList, then []chained) {
	var attributes strings.Builder
	typ := ""
	given := map[string]bool{}
	for _, c := range then {
		switch c.method {
		case "locked", "modelable", "reactive", "session", "url":
			if given[c.method] {
				continue // Volt keeps one of each
			}
			given[c.method] = true
			attributes.WriteString(`#[\Livewire\Attributes\` + strings.ToUpper(c.method[:1]) + c.method[1:] + "] ")
		case "type":
			class := argument(r.src, c.args, 0, "type")
			if typ = r.className(class); typ == "" {
				typ, _ = ast.StringValue(class, r.src)
			}
		}
	}
	add := func(key, value ast.Expr) {
		if name, ok := ast.StringValue(key, r.src); ok {
			r.property(name, key.Bounds().Start, typ, r.value(value), attributes.String())
		}
	}
	for i, a := range args.Args {
		array, isArray := a.Value.(*ast.Array)
		switch {
		case a.Name != nil:
			r.property(r.text(a.Name), a.Name.Start, typ, r.value(a.Value), attributes.String())
		case i > 0:
		case isArray:
			for _, it := range array.Items {
				switch {
				case it == nil:
				case it.Key == nil:
					add(it.Value, nil)
				default:
					add(it.Key, it.Value)
				}
			}
		default:
			add(a.Value, argument(r.src, args, 1, ""))
		}
	}
}

// value returns the default a property has, unless a closure works it out.
func (r *voltReader) value(e ast.Expr) string {
	switch e.(type) {
	case nil, *ast.Closure, *ast.ArrowFunction:
		return ""
	}
	return r.text(e)
}

func (r *voltReader) property(name string, at uint32, typ, value, attributes string) {
	if !parser.IsIdentifier(name) || r.seen["$"+name] {
		return
	}
	r.seen["$"+name] = true
	r.propertyAt = append(r.propertyAt, at)
	b := &r.properties
	b.WriteString(attributes + "public ")
	if typ != "" {
		b.WriteString(typ + " ")
	}
	b.WriteString("$" + name)
	if value != "" {
		b.WriteString(" = " + value)
	}
	b.WriteString(";\n")
}

// variable reads `$save = function () {…}`: a method, once wrapped in one of
// Volt's functions or as it is.
func (r *voltReader) variable(assign *ast.Assign) {
	target, ok := assign.Target.(*ast.Variable)
	if !ok {
		return
	}
	name := strings.TrimPrefix(r.text(target), "$")
	value, modifiers := assign.Value, "public "
	if fn, call, _ := r.voltCall(value); call != nil {
		value = argument(r.src, call.Args, 0, "closure")
		switch fn {
		case "computed":
			modifiers = `#[\` + computedAttribute + "] public "
		case "protect":
			modifiers = "protected "
		case "action":
		default:
			return // `js()` runs in the browser
		}
	}
	r.method(name, target.Start+1, value, modifiers)
}

// method writes a closure as a method. Its body is left out: only its
// signature is indexed.
func (r *voltReader) method(name string, at uint32, closure ast.Expr, modifiers string) {
	var params []*ast.Param
	var returns ast.Type
	switch fn := closure.(type) {
	case *ast.Closure:
		params, returns = fn.Params, fn.ReturnType
	case *ast.ArrowFunction:
		params, returns = fn.Params, fn.ReturnType
	default:
		return
	}
	if !parser.IsIdentifier(name) || r.seen[name] {
		return
	}
	r.seen[name] = true
	r.methodAt = append(r.methodAt, at)
	b := &r.methods
	b.WriteString(modifiers + "function " + name + "(")
	if n := len(params); n > 0 {
		b.WriteString(r.src[params[0].Bounds().Start:params[n-1].Bounds().End])
	}
	b.WriteString(")")
	if returns != nil {
		b.WriteString(": " + r.text(returns))
	}
	b.WriteString(" {}\n")
}

// class parses the class written, and puts it and its members where the view
// says them.
func (r *voltReader) class(uri string) *parser.ClassNode {
	var b strings.Builder
	// A class with no name is named after its source: the file makes it unique.
	b.WriteString("<?php // " + uri + "\n")
	for _, u := range r.uses {
		if u.Kind != "function" && u.Kind != "const" {
			b.WriteString("use " + u.FullName + " as " + u.Alias + ";\n")
		}
	}
	b.WriteString(`new class extends \` + voltComponent + " {\nuse " + strings.Join(append(r.traits, `\Illuminate\Foundation\Auth\Access\AuthorizesRequests`), ", ") + ";\n")
	b.WriteString(r.properties.String() + r.methods.String() + "};\n")
	classes := parser.ParseFile(b.String(), token.Latest).AnonymousClasses
	if len(classes) != 1 || len(classes[0].Properties) != len(r.propertyAt) || len(classes[0].Methods) != len(r.methodAt) {
		return nil // something in it isn't PHP yet
	}
	class := &classes[0]
	// Volt adds to it what a directory is mounted with, so what it lacks
	// isn't known (see Views.known).
	class.Conditional = true
	class.StartLine, class.StartCol = r.lines.Position(r.first)
	for i := range class.Properties {
		p := &class.Properties[i]
		p.StartLine, p.StartCol = r.lines.Position(r.propertyAt[i])
	}
	for i := range class.Methods {
		m := &class.Methods[i]
		m.StartLine, m.StartCol = r.lines.Position(r.methodAt[i])
	}
	return class
}
