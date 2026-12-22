package drupal

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

const (
	pluginManagerFQN        = `Drupal\Component\Plugin\PluginManagerInterface`
	defaultPluginManagerFQN = `Drupal\Core\Plugin\DefaultPluginManager`
	// maxManagerParents bounds the walk up a manager's parents, which broken
	// code can make a cycle of.
	maxManagerParents = 16
)

// managerConstructor is what a plugin manager's constructor passes to its
// parent's, which for DefaultPluginManager says where its plugins are and
// what declares them.
type managerConstructor struct {
	// class is the symbol the constructor was read for: once the class is
	// indexed again it is another one, and the constructor is read again.
	class *symbols.Symbol
	// declared says whether the class has a constructor, and callsParent
	// whether that calls its parent's.
	declared    bool
	callsParent bool
	first       managerArgument
	attribute   string
	annotation  string
}

// managerArgument is a string argument: text, followed by the value of a
// variable when variable is set. parameter says the variable is the
// constructor's first parameter. known is false for anything else.
type managerArgument struct {
	text      string
	variable  bool
	parameter bool
	known     bool
}

// ManagedType tells which plugins a manager finds, from its class or
// interface as a resolved type gives it (an interface's is its managers',
// when they agree). argument is the first argument its service is built
// with, or "", which is the type for a manager that serves several, such as
// the views ones. The type is the zero value when it can't be told. It
// reports false for a manager that doesn't look for classes at all, but
// reads YAML files for example.
func (p *Plugins) ManagedType(index *symbols.Index, manager, argument string) (PluginType, bool) {
	findsClasses := true
	for part := range strings.SplitSeq(manager, "|") {
		part = strings.TrimPrefix(part, `\`)
		class := index.Lookup(part)
		if class == nil || !index.IsSubtypeOf(part, pluginManagerFQN) {
			continue
		}
		if token.EqualFold(part, pluginManagerFQN) {
			// Any manager, however few the project has.
			return PluginType{}, true
		}
		typ, ok := p.typeOf(index, class.FQN, 0)
		if typ == (PluginType{}) && (class.Kind == symbols.KindInterface || class.IsAbstract()) {
			typ, ok = p.typeBelow(index, class.FQN)
		}
		if typ.byArgument && argument != "" {
			typ.Dir += argument
			typ.open, typ.byArgument = false, false
		}
		if typ != (PluginType{}) {
			return typ, true
		}
		findsClasses = ok
	}
	return PluginType{}, findsClasses
}

// typeBelow is the type the managers that implement or extend base have in
// common. It stops at the first two that differ.
func (p *Plugins) typeBelow(index *symbols.Index, base string) (PluginType, bool) {
	var common PluginType
	findsClasses, implemented := false, false
	for _, fqn := range index.Implementations(base) {
		class := index.Lookup(fqn)
		if class == nil || class.Kind != symbols.KindClass || class.IsAbstract() {
			continue
		}
		typ, ok := p.typeOf(index, fqn, 0)
		implemented = true
		findsClasses = findsClasses || ok
		switch {
		case typ == (PluginType{}) || typ == common:
		case common == (PluginType{}):
			common = typ
		case common.open && strings.HasPrefix(typ.Dir, common.Dir):
			common = PluginType{Dir: common.Dir, open: true}
		case typ.open && strings.HasPrefix(common.Dir, typ.Dir):
			common = PluginType{Dir: typ.Dir, open: true}
		default:
			return PluginType{}, true
		}
	}
	return common, findsClasses || !implemented
}

// typeOf reads a manager class's type from its constructor, or the one it
// inherits.
func (p *Plugins) typeOf(index *symbols.Index, fqn string, depth int) (PluginType, bool) {
	class := index.Lookup(fqn)
	if class == nil || depth > maxManagerParents || token.EqualFold(class.FQN, defaultPluginManagerFQN) {
		return PluginType{}, true
	}
	constructor := p.constructorOf(index, class)
	if constructor.declared && !constructor.callsParent {
		return PluginType{}, false
	}
	if !constructor.declared || !token.EqualFold(class.Extends(), defaultPluginManagerFQN) {
		typ, ok := p.typeOf(index, class.Extends(), depth+1)
		if constructor.declared && typ.byArgument {
			typ.byArgument = constructor.first.parameter && constructor.first.text == ""
			if constructor.first.known && !constructor.first.variable {
				typ.Dir += constructor.first.text
				typ.open = false
			}
		}
		return typ, ok
	}
	first := constructor.first
	if first.text == "" {
		return PluginType{}, true
	}
	typ := PluginType{Attribute: constructor.attribute, Annotation: constructor.annotation, open: first.variable, byArgument: first.parameter}
	if typ.Attribute != "" && !index.IsSubtypeOf(typ.Attribute, pluginAttributeFQN) {
		// Before Drupal 10.2 the annotation came in the attribute's place.
		typ.Attribute, typ.Annotation = "", typ.Attribute
	}
	typ.Dir = strings.TrimLeft(strings.ReplaceAll(first.text, `\`, "/"), "/")
	if !typ.open {
		typ.Dir = strings.TrimRight(typ.Dir, "/")
	}
	return typ, true
}

// constructorOf returns a manager's constructor, read once until the class
// is indexed again.
func (p *Plugins) constructorOf(index *symbols.Index, class *symbols.Symbol) managerConstructor {
	key := token.FoldName(class.FQN)
	p.mu.RLock()
	constructor, ok := p.constructors[key]
	p.mu.RUnlock()
	if ok && constructor.class == class {
		return constructor
	}
	constructor = readConstructor(index, class)
	p.mu.Lock()
	p.constructors[key] = constructor
	p.mu.Unlock()
	return constructor
}

func readConstructor(index *symbols.Index, class *symbols.Symbol) managerConstructor {
	out := managerConstructor{class: class}
	src := index.GetFileSource(class.URI)
	tree, file, ok := index.IndexedParse(class.URI, src)
	if !ok {
		tree = parser.ParseTreeIn(src, index.GrammarOf(class.URI))
		file = parser.FileNodeOf(src, tree)
	}
	method := constructorIn(tree, src, class.Name)
	if method == nil || method.Body == nil || file == nil {
		return out
	}
	out.declared = true
	r := constructorReader{src: src, file: file, method: method, assigned: make(map[string]ast.Expr)}
	var call *ast.StaticCall
	for _, stmt := range method.Body.Stmts {
		if call = parentConstructorCall(stmt, src); call != nil {
			break
		}
		// An assignment inside an if isn't one: it may not happen.
		if expr, ok := stmt.(*ast.ExprStmt); ok {
			if assign, ok := expr.Expr.(*ast.Assign); ok {
				if v, ok := assign.Target.(*ast.Variable); ok {
					r.assigned[v.Text(src)] = assign.Value
				}
			}
		}
	}
	if call == nil || call.Args == nil {
		return out
	}
	out.callsParent = true
	args := call.Args.Args
	if len(args) > 0 {
		out.first = r.argument(args[0].Value)
	}
	// $subdir, $namespaces, $module_handler, $plugin_interface, then these.
	if len(args) > 4 {
		out.attribute = r.className(args[4].Value)
	}
	if len(args) > 5 {
		out.annotation = r.className(args[5].Value)
	}
	return out
}

// parentConstructorCall finds parent::__construct() in a statement.
func parentConstructorCall(stmt ast.Stmt, src string) *ast.StaticCall {
	var found *ast.StaticCall
	ast.Walk(stmt, func(n ast.Node) bool {
		if call, ok := n.(*ast.StaticCall); ok && found == nil && token.EqualFold(call.Class.Bounds().Text(src), "parent") && token.EqualFold(ast.MethodName(src, call), "__construct") {
			found = call
		}
		return found == nil
	})
	return found
}

// constructorIn finds the constructor of the class called name.
func constructorIn(tree *ast.File, src, name string) *ast.Method {
	var found *ast.Method
	ast.Walk(tree, func(n ast.Node) bool {
		class, ok := n.(*ast.ClassDecl)
		if !ok {
			return found == nil
		}
		if class.Name == nil || class.Name.Text(src) != name {
			return false
		}
		for _, member := range class.Members {
			if m, ok := member.(*ast.Method); ok && m.Name != nil && token.EqualFold(m.Name.Text(src), "__construct") {
				found = m
			}
		}
		return false
	})
	return found
}

type constructorReader struct {
	src    string
	file   *parser.FileNode
	method *ast.Method
	// assigned holds what the variables assigned before the parent's
	// constructor is called hold.
	assigned map[string]ast.Expr
}

// value follows a variable assigned in the constructor to what it was
// given.
func (r constructorReader) value(e ast.Expr) ast.Expr {
	if v, ok := e.(*ast.Variable); ok {
		if value, ok := r.assigned[v.Text(r.src)]; ok {
			return value
		}
	}
	return e
}

// argument reads 'text', "text$variable", 'text' . $variable or $variable.
func (r constructorReader) argument(e ast.Expr) managerArgument {
	e = r.value(e)
	if text, ok := ast.StringValue(e, r.src); ok {
		return managerArgument{text: text, known: true}
	}
	var text string
	switch n := e.(type) {
	case *ast.InterpolatedString:
		if len(n.Parts) != 2 {
			return managerArgument{}
		}
		part, ok := n.Parts[0].(*ast.StringPart)
		if !ok {
			return managerArgument{}
		}
		text, e = part.Text(r.src), n.Parts[1]
	case *ast.Binary:
		left, ok := ast.StringValue(n.Left, r.src)
		if !ok || n.Op != token.Dot {
			return managerArgument{}
		}
		text, e = left, n.Right
	}
	v, ok := e.(*ast.Variable)
	if !ok {
		return managerArgument{}
	}
	params := r.method.Params
	first := len(params) > 0 && params[0].Var != nil && params[0].Var.Text(r.src) == v.Text(r.src)
	return managerArgument{text: text, variable: true, parameter: first, known: true}
}

// className reads a class name given as Name::class or a string, "" for
// anything else.
func (r constructorReader) className(e ast.Expr) string {
	e = r.value(e)
	if name, ok := ast.StringValue(e, r.src); ok {
		return strings.TrimPrefix(name, `\`)
	}
	constant, ok := e.(*ast.ClassConstFetch)
	if !ok || !token.EqualFold(constant.Name.Bounds().Text(r.src), "class") {
		return ""
	}
	return parser.ResolveImportedName(constant.Class.Bounds().Text(r.src), r.file.Namespace, r.file.Uses, "class")
}
