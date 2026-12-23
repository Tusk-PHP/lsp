package checks

import (
	"slices"
	"strconv"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/scope"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

type CompileErrorRule struct {
	Shared *Shared
	View   bool
}

func (r *CompileErrorRule) Codes() []rule.Code { return []rule.Code{rule.CompileError} }

func (r *CompileErrorRule) Check(file *parser.FileNode, source string, _ *symbols.Index) []Finding {
	if file == nil {
		return nil
	}
	syntax := r.Shared.tree(source, file.Grammar)
	if len(syntax.tree.Errors) > 0 {
		return nil
	}
	c := &compileChecker{syntax: syntax, version: syntax.tree.Version, view: r.View}
	c.visitChild = c.visit
	c.file(syntax.tree)
	return c.findings
}

type compileChecker struct {
	syntax     *fileSyntax
	version    token.Version
	view       bool
	namespace  string
	leading    []*ast.Declare
	class      *classContext
	fn         *functionScope
	visitChild func(ast.Node)
	findings   []Finding
}

type classKind uint8

const (
	kindClass classKind = iota
	kindInterface
	kindTrait
	kindEnum
)

type classContext struct {
	name     string
	kind     classKind
	abstract bool
	backed   bool
	readonly bool
	// parentless is set when parent can't mean anything: a trait's parent is
	// that of the class using it.
	parentless bool
}

// display is the class's name in messages.
func (c *classContext) display() string {
	if c.name == "" {
		return "class@anonymous"
	}
	return c.name
}

func (c *classContext) anonymous() bool {
	return c.name == ""
}

type functionScope struct {
	inClass    bool
	returnType ast.Type
	loops      int64
	generator  bool
	byRef      bool
	returns    []*ast.Return
	labels     map[string]*ast.Label
	gotos      []*ast.Goto
	statics    map[string]bool
	closure    *ast.Closure
}

func (c *compileChecker) report(n ast.Node, message string) {
	c.findings = append(c.findings, c.syntax.at(n, Finding{Severity: rule.SeverityError, Code: rule.CompileError, Message: message}))
}

func (c *compileChecker) text(n ast.Node) string {
	return c.syntax.text(n)
}

func (c *compileChecker) since(v token.Version) bool {
	return c.version >= v
}

func (c *compileChecker) file(tree *ast.File) {
	c.leading = leadingDeclares(tree.Stmts, c.since(token.PHP85))
	c.fn = &functionScope{}
	for _, stmt := range tree.Stmts {
		if ns, ok := stmt.(*ast.Namespace); ok && !ns.Braced {
			c.namespace = c.namespaceName(ns)
			continue
		}
		c.visit(stmt)
	}
	c.namespaces(tree.Stmts)
	c.closeFunction(tree, c.fn)
}

func leadingDeclares(stmts []ast.Stmt, nopAllowed bool) []*ast.Declare {
	var leading []*ast.Declare
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case *ast.Declare:
			leading = append(leading, s)
		case *ast.Nop:
			if !nopAllowed {
				return leading
			}
		default:
			return leading
		}
	}
	return leading
}

func (c *compileChecker) namespaceName(ns *ast.Namespace) string {
	if ns.Name == nil {
		return ""
	}
	return c.text(ns.Name)
}

func (c *compileChecker) visit(n ast.Node) {
	switch n := n.(type) {
	case *ast.Namespace:
		outer := c.namespace
		c.namespace = c.namespaceName(n)
		ast.Children(n, c.visitChild)
		c.namespace = outer
		return
	case *ast.ClassDecl:
		c.classDecl(n)
		return
	case *ast.InterfaceDecl:
		c.declaredName(n.Name, "interface")
		c.inherited("interface", n.Extends...)
		c.classLike(n, n.Name, &classContext{kind: kindInterface, parentless: true}, n.Members)
		return
	case *ast.TraitDecl:
		c.declaredName(n.Name, "trait")
		c.classLike(n, n.Name, &classContext{kind: kindTrait}, n.Members)
		return
	case *ast.EnumDecl:
		c.enumDecl(n)
		return
	case *ast.FunctionDecl:
		c.params(n.Params)
		c.promotedOutside(n.Params)
		c.signatureTypes(n.Params, n.ReturnType, noClassScope)
		c.inFunction(n, &functionScope{returnType: n.ReturnType, byRef: n.ByRef})
		return
	case *ast.Closure:
		c.params(n.Params)
		c.promotedOutside(n.Params)
		c.closureUses(n)
		c.inFunction(n, &functionScope{inClass: c.fn.inClass, returnType: n.ReturnType, byRef: n.ByRef, closure: n})
		return
	case *ast.ArrowFunction:
		c.params(n.Params)
		c.promotedOutside(n.Params)
		if n.ByRef {
			c.returnedReference(n.Body)
		}
		c.inFunction(n, &functionScope{inClass: c.fn.inClass, returnType: n.ReturnType})
		return
	case *ast.Method:
		c.method(n)
		return
	case *ast.PropertyHook:
		if body, ok := n.Body.(ast.Expr); ok && n.ByRef {
			c.returnedReference(body)
		}
		c.inFunction(n, &functionScope{inClass: true, byRef: n.ByRef})
		return
	case *ast.Property:
		c.property(n)
	case *ast.ClassConst:
		c.classConst(n)
	case *ast.NullableType:
		c.typeAnywhere(n)
	case *ast.UnionType:
		c.typeAnywhere(n)
	case *ast.EnumCase:
		c.enumCase(n)
	case *ast.While, *ast.DoWhile, *ast.For:
		c.inLoop(n)
		return
	case *ast.Switch:
		c.switchDefaults(n)
		c.inLoop(n)
		return
	case *ast.Match:
		c.matchDefaults(n)
	case *ast.Try:
		c.try(n)
	case *ast.Foreach:
		c.reassigned(n.Key)
		c.reassigned(n.Value)
		c.foreachTargets(n)
		c.inLoop(n)
		return
	case *ast.Break:
		c.jump(n, n.Levels, "break")
	case *ast.Continue:
		c.jump(n, n.Levels, "continue")
	case *ast.Label:
		c.label(n)
	case *ast.Goto:
		c.fn.gotos = append(c.fn.gotos, n)
	case *ast.Return:
		c.fn.returns = append(c.fn.returns, n)
	case *ast.Yield:
		c.yielded(n.Value)
	case *ast.YieldFrom:
		c.fn.generator = true
	case *ast.Declare:
		c.declare(n)
	case *ast.Assign:
		if n.Op == token.Equals || n.Op == token.CoalesceEqual {
			c.reassigned(n.Target)
		}
		c.written(n.Target)
		if n.ByRef && nullsafeChain(n.Value) {
			c.report(n.Value, "Cannot take reference of a nullsafe chain")
		}
	case *ast.Unary:
		if n.Op == token.Increment || n.Op == token.Decrement {
			c.written(n.Operand)
		}
	case *ast.Postfix:
		c.written(n.Operand)
	case *ast.Binary:
		if n.Op == token.Pipe {
			c.pipe(n)
		}
	case *ast.Array:
		c.array(n)
	case *ast.Isset:
		c.isset(n)
	case *ast.Catch:
		c.catchTypes(n)
		if n.Var != nil {
			c.reassigned(n.Var)
		}
	case *ast.Unset:
		c.thisIn(n.Vars, "Cannot unset $this")
		for _, v := range n.Vars {
			c.written(v)
		}
	case *ast.Global:
		c.thisIn(n.Vars, "Cannot use $this as global variable")
	case *ast.Static:
		c.statics(n)
	case *ast.Ternary:
		if c.ternary(n) {
			ast.Children(n.Cond, c.visitChild)
			c.visitAll(n.Then, n.Else)
			return
		}
	case *ast.ArrayDimFetch:
		if n.Braced && c.since(token.PHP80) {
			c.report(n, "Array and string offset access syntax with curly braces is no longer supported")
		}
	case *ast.Cast:
		if n.Kind == token.UnsetCast && c.since(token.PHP80) {
			c.report(n, "The (unset) cast is no longer supported")
		}
	case *ast.Call:
		c.args(n.Args)
		c.partialCall(n, n.Args)
	case *ast.MethodCall:
		c.args(n.Args)
		c.partialCall(n, n.Args)
	case *ast.StaticCall:
		c.args(n.Args)
		c.partialCall(n, n.Args)
		c.classReference(n.Class)
	case *ast.New:
		c.args(n.Args)
		c.partialCall(n, n.Args)
		c.classReference(n.Class)
	case *ast.Attribute:
		c.args(n.Args)
		c.attributeArgs(n)
	case *ast.Const:
		c.constants(n)
	case *ast.Use:
		c.imports(n)
	case *ast.TraitUse:
		c.inherited("trait", n.Traits...)
	case *ast.TraitAdaptation:
		c.traitAdaptation(n)
	case *ast.StaticPropertyFetch:
		c.classReference(n.Class)
	case *ast.ClassConstFetch:
		c.classConstReference(n)
	case *ast.InstanceOf:
		c.classReference(n.Class)
	case *ast.NamedType:
		if message := c.namedTypeError(n); message != "" {
			c.report(n, message)
		}
	case *ast.IntersectionType:
		if message := c.intersectionError(n); message != "" {
			c.report(n, message)
		}
	}
	ast.Children(n, c.visitChild)
}

func (c *compileChecker) visitAll(nodes ...ast.Expr) {
	for _, n := range nodes {
		if n != nil {
			c.visit(n)
		}
	}
}

func (c *compileChecker) inLoop(n ast.Node) {
	c.fn.loops++
	ast.Children(n, c.visitChild)
	c.fn.loops--
}

func (c *compileChecker) inFunction(n ast.Node, fn *functionScope) {
	outer := c.fn
	c.fn = fn
	ast.Children(n, c.visitChild)
	c.closeFunction(n, fn)
	c.fn = outer
}

func (c *compileChecker) closeFunction(n ast.Node, fn *functionScope) {
	for _, g := range fn.gotos {
		if name := c.text(g.Label); fn.labels[name] == nil {
			c.report(g, "'goto' to undefined label '"+name+"'")
		}
	}
	c.jumps(n, fn)
	if fn.byRef && !fn.generator {
		for _, r := range fn.returns {
			c.returnedReference(r.Value)
		}
	}
	c.returnsOf(fn)
}

func (c *compileChecker) label(n *ast.Label) {
	name := c.text(n.Name)
	if c.fn.labels[name] != nil {
		c.report(n, "Label '"+name+"' already defined")
		return
	}
	if c.fn.labels == nil {
		c.fn.labels = map[string]*ast.Label{}
	}
	c.fn.labels[name] = n
}

func (c *compileChecker) jump(n ast.Stmt, levels ast.Expr, keyword string) {
	depth := int64(1)
	switch {
	case levels == nil:
	case c.literal(levels):
		v, ok := c.integer(levels)
		if !ok || v < 1 {
			c.report(n, "'"+keyword+"' operator accepts only positive integers")
			return
		}
		depth = v
	default:
		c.report(n, "'"+keyword+"' operator with non-integer operand is no longer supported")
		return
	}
	switch {
	case c.fn.loops == 0:
		c.report(n, "'"+keyword+"' not in the 'loop' or 'switch' context")
	case depth > c.fn.loops:
		c.report(n, "Cannot '"+keyword+"' "+strconv.FormatInt(depth, 10)+" levels")
	}
}

func (c *compileChecker) literal(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Literal:
		return true
	case *ast.InterpolatedString:
		if e.Kind != token.StartHeredoc {
			return false
		}
		for _, part := range e.Parts {
			if _, ok := part.(*ast.StringPart); !ok {
				return false
			}
		}
		return true
	}
	return false
}

func (c *compileChecker) integer(e ast.Expr) (int64, bool) {
	lit, ok := e.(*ast.Literal)
	if !ok || lit.Kind != token.IntegerLiteral {
		return 0, false
	}
	v, err := strconv.ParseInt(strings.ReplaceAll(c.text(lit), "_", ""), 0, 64)
	return v, err == nil
}

func (c *compileChecker) declare(d *ast.Declare) {
	for _, dir := range d.Directives {
		name := c.text(dir.Name)
		if !c.literal(dir.Value) {
			c.report(dir.Value, "declare("+name+") value must be a literal")
			continue
		}
		if !token.EqualFold(name, "strict_types") {
			continue
		}
		switch {
		case c.view:
		case !slices.Contains(c.leading, d):
			c.report(dir, "strict_types declaration must be the very first statement in the script")
		case d.Body != nil:
			c.report(dir, "strict_types declaration must not use block mode")
		default:
			if v, ok := c.integer(dir.Value); !ok || v != 0 && v != 1 {
				c.report(dir.Value, "strict_types declaration must have 0 or 1 as its value")
			}
		}
	}
}

func (c *compileChecker) ternary(t *ast.Ternary) bool {
	inner, ok := t.Cond.(*ast.Ternary)
	if !ok || !c.since(token.PHP80) || inner.Parenthesized() {
		return false
	}
	switch {
	case inner.Then != nil && t.Then != nil:
		c.report(t, "Unparenthesized `a ? b : c ? d : e` is not supported. Use either `(a ? b : c) ? d : e` or `a ? b : (c ? d : e)`")
	case inner.Then != nil:
		c.report(t, "Unparenthesized `a ? b : c ?: d` is not supported. Use either `(a ? b : c) ?: d` or `a ? b : (c ?: d)`")
	case t.Then != nil:
		c.report(t, "Unparenthesized `a ?: b ? c : d` is not supported. Use either `(a ?: b) ? c : d` or `a ?: (b ? c : d)`")
	default:
		return false
	}
	return true
}

func (c *compileChecker) args(list *ast.ArgList) {
	if list == nil {
		return
	}
	named, unpacked := false, false
	for _, a := range list.Args {
		switch {
		case a.Name != nil:
			if unpacked && c.version == token.PHP80 {
				c.report(a, "Cannot combine named arguments and argument unpacking")
				return
			}
			named = true
		case a.Unpack:
			switch {
			case named && c.version == token.PHP80:
				c.report(a, "Cannot combine named arguments and argument unpacking")
				return
			case named:
				c.report(a, "Cannot use argument unpacking after named arguments")
				return
			}
			unpacked = true
		case named:
			c.report(a, "Cannot use positional argument after named argument")
			return
		case unpacked && !a.Placeholder:
			c.report(a, "Cannot use positional argument after argument unpacking")
			return
		}
	}
}

func (c *compileChecker) isThis(e ast.Expr) bool {
	v, ok := e.(*ast.Variable)
	return ok && v != nil && c.text(v) == "$this"
}

func (c *compileChecker) thisIn(vars []ast.Expr, message string) {
	for _, v := range vars {
		if c.isThis(v) {
			c.report(v, message)
		}
	}
}

func (c *compileChecker) reassigned(target ast.Expr) {
	switch t := target.(type) {
	case *ast.Variable:
		if c.isThis(t) {
			c.report(t, "Cannot re-assign $this")
		}
	case *ast.List:
		for _, item := range t.Items {
			if item != nil && !item.ByRef {
				c.reassigned(item.Value)
			}
		}
	}
}

func (c *compileChecker) params(params []*ast.Param) {
	for i, p := range params {
		name := c.text(p.Var)
		switch {
		case name == "$this":
			c.report(p.Var, "Cannot use $this as parameter")
		case scope.IsAutoGlobal(name):
			c.report(p.Var, "Cannot re-assign auto-global variable "+name[1:])
		case slices.ContainsFunc(params[:i], func(q *ast.Param) bool { return c.text(q.Var) == name }):
			c.report(p.Var, "Redefinition of parameter "+name)
		}
		if typ := c.valueless(p.Type); typ != "" {
			c.report(p.Type, typ+" cannot be used as a parameter type")
		}
		if message := c.standalone(p.Type); message != "" {
			c.report(p.Type, message)
		}
		if p.Variadic && i != len(params)-1 {
			c.report(p, "Only the last parameter can be variadic")
		}
		c.constant(p.Default, inValue)
		if p.Variadic && p.Default != nil {
			c.report(p, "Variadic parameter cannot have a default value")
		}
	}
}

func (c *compileChecker) closureUses(n *ast.Closure) {
	for i, u := range n.Uses {
		name := c.text(u.Var)
		switch {
		case name == "$this":
			c.report(u.Var, "Cannot use $this as lexical variable")
		case scope.IsAutoGlobal(name):
			c.report(u.Var, "Cannot use auto-global as lexical variable")
		case slices.ContainsFunc(n.Uses[:i], func(v *ast.ClosureUse) bool { return c.text(v.Var) == name }):
			c.report(u.Var, "Cannot use variable "+name+" twice")
		case slices.ContainsFunc(n.Params, func(p *ast.Param) bool { return c.text(p.Var) == name }):
			c.report(u.Var, "Cannot use lexical variable "+name+" as a parameter name")
		}
	}
}

const (
	voidReturnsNull   = ` (did you mean "return;" instead of "return null;"?)`
	typedReturnsEmpty = ` (did you mean "return null;" instead of "return;"?)`
)

func (c *compileChecker) returnsOf(fn *functionScope) {
	if nullable, ok := fn.returnType.(*ast.NullableType); ok && !c.since(token.PHP80) && c.namedType(nullable.Inner) == "void" {
		c.report(fn.returnType, "Void type cannot be nullable")
		return
	}
	if message := c.standalone(fn.returnType); message != "" {
		c.report(fn.returnType, message)
		return
	}
	if fn.returnType == nil || fn.generator || len(fn.returns) == 0 || c.refusedType(fn.returnType) != "" {
		return
	}
	noun := "function"
	if fn.inClass && c.since(token.PHP84) {
		noun = "method"
	}
	switch name := c.namedType(fn.returnType); {
	case name == "void":
		for _, r := range fn.returns {
			switch {
			case r.Value == nil:
			case c.isNull(r.Value):
				c.report(r, "A void "+noun+" must not return a value"+voidReturnsNull)
			default:
				c.report(r, "A void "+noun+" must not return a value")
			}
		}
	case name == "never" && c.since(token.PHP81):
		for _, r := range fn.returns {
			c.report(r, "A never-returning "+noun+" must not return")
		}
	case name == "null", name == "false", name == "true":
	case !fn.inClass && (name == "static" || name == "self" || name == "parent"):
	default:
		suffix := ""
		if c.allowsNull(fn.returnType) {
			suffix = typedReturnsEmpty
		}
		for _, r := range fn.returns {
			if r.Value == nil {
				c.report(r, "A "+noun+" with return type must return a value"+suffix)
			}
		}
	}
}

func (c *compileChecker) namedType(t ast.Type) string {
	named, ok := t.(*ast.NamedType)
	if !ok {
		return ""
	}
	return token.FoldName(c.text(named.Name))
}

func (c *compileChecker) allowsNull(t ast.Type) bool {
	switch t := t.(type) {
	case *ast.NullableType:
		return true
	case *ast.UnionType:
		return slices.ContainsFunc(t.Types, func(m ast.Type) bool { return c.namedType(m) == "null" })
	}
	return c.namedType(t) == "mixed" && c.since(token.PHP80)
}

func (c *compileChecker) isNull(e ast.Expr) bool {
	fetch, ok := e.(*ast.ConstFetch)
	if !ok {
		return false
	}
	name := token.FoldName(c.text(fetch.Name))
	return name == "null" || name == `\null`
}
