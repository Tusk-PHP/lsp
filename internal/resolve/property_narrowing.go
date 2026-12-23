package resolve

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// A property is narrowed by what narrows a variable (narrowing.go), until
// something may have changed it: an assignment to it, or a call that has its
// object or $this at hand. What was tested before that no longer holds.

// propertyRef names a property as code reads it: $this->name, $var->name,
// self::$name or static::$name.
type propertyRef struct {
	base   string // the variable or class name, as written
	name   string // without a static property's $
	static bool
}

// propertyTest is a place that may say something about a property: a test of
// it, or a call it's passed to or called on, which has to be one that asserts.
type propertyTest struct {
	span   ast.Span
	callee string
}

func (t *syntaxTree) propertyRefOf(e ast.Expr) (propertyRef, bool) {
	switch e := e.(type) {
	case *ast.PropertyFetch:
		object, isVar := e.Object.(*ast.Variable)
		name, named := e.Name.(*ast.IdentifierExpr)
		if isVar && named {
			return propertyRef{base: t.text(object), name: t.text(name)}, true
		}
	case *ast.StaticPropertyFetch:
		class, isName := e.Class.(*ast.ConstFetch)
		name, named := e.Name.(*ast.Variable)
		if isName && named {
			return propertyRef{base: t.text(class), name: strings.TrimPrefix(t.text(name), "$"), static: true}, true
		}
	}
	return propertyRef{}, false
}

// testedProperties are the places in the file that may narrow a property, so
// a read of one nothing tests, as most are, costs one lookup.
func (t *syntaxTree) testedProperties() map[propertyRef][]propertyTest {
	tests := make(map[propertyRef][]propertyTest)
	add := func(at ast.Node, callee string, operands ...ast.Expr) {
		for _, e := range operands {
			if a, ok := e.(*ast.Assign); ok && a.Op == token.Equals {
				e = a.Target
			}
			if ref, ok := t.propertyRefOf(e); ok {
				tests[ref] = append(tests[ref], propertyTest{span: at.Bounds(), callee: callee})
			}
		}
	}
	addCall := func(call ast.Node, callee ast.Expr, args *ast.ArgList) {
		for _, a := range args.Args {
			add(call, t.text(callee), a.Value)
		}
	}
	ast.Walk(t.root, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.InstanceOf:
			add(n, "", n.Operand)
		case *ast.Binary:
			if isIdentity(n.Op) || isLogical(n.Op) {
				add(n, "", n.Left, n.Right)
			}
		case *ast.Unary:
			if n.Op == token.Bang {
				add(n, "", n.Operand)
			}
		case *ast.If:
			add(n, "", n.Cond)
		case *ast.ElseIf:
			add(n, "", n.Cond)
		case *ast.While:
			add(n, "", n.Cond)
		case *ast.Ternary:
			add(n, "", n.Cond)
		case *ast.Case:
			add(n, "", n.Cond)
		case *ast.MatchArm:
			add(n, "", n.Conds...)
		case *ast.Isset:
			add(n, "", n.Vars...)
		case *ast.Empty:
			add(n, "", n.Operand)
		case *ast.Call:
			if name, ok := n.Callee.(*ast.ConstFetch); ok {
				addCall(n, name, n.Args)
			}
		case *ast.MethodCall:
			add(n, t.text(n.Name), n.Object)
			addCall(n, n.Name, n.Args)
		case *ast.StaticCall:
			addCall(n, n.Name, n.Args)
		}
		return true
	})
	return tests
}

// narrowProperty applies to typ what the code before a read of a property
// says about it. Any other expression keeps its type.
func (r *Resolver) narrowProperty(t *syntaxTree, e ast.Expr, typ ResolvedType, ctx ExprContext) ResolvedType {
	ref, ok := t.propertyRefOf(e)
	if !ok || ctx.File == nil || r.Index == nil {
		return typ
	}
	off := e.Bounds().Start
	n := narrowing{r: r, t: t, prop: ref, file: ctx.File, lines: ctx.Lines, off: off}
	tests := t.propertyTests()[ref]
	if !slices.ContainsFunc(tests, func(p propertyTest) bool { return p.span.Start < off && n.mayTest(p) }) {
		return typ
	}
	path := t.path(off)
	if i := slices.Index(path, ast.Node(e)); i > 0 {
		if a, ok := path[i-1].(*ast.Assign); ok && ast.Node(a.Target) == e {
			return typ // what may be assigned is what's declared
		}
	}
	inner := innerPath(path)
	n.after = inner[0].Bounds().Start
	// Tests are in the order of the file. What comes before the first can't end it.
	first := slices.IndexFunc(tests, func(p propertyTest) bool { return p.span.End > n.after && n.mayTest(p) })
	if first < 0 || tests[first].span.Start >= off {
		return typ
	}
	exit, entered := r.enterResolution("narrowing")
	if !entered {
		return typ
	}
	defer exit()
	if !ref.static && ref.base != "$this" {
		line, col := t.lines.Position(off)
		given, ok := r.lastWrite(ref.base, ctx.Lines, t, textpos.Position{Line: line, Character: col}, path, off)
		if !ok {
			return typ
		}
		n.after = max(n.after, given)
	}
	n.after = max(n.after, n.lastChange(inner, tests[first].span.Start))
	return n.apply(typ, path)
}

func (n narrowing) mayTest(p propertyTest) bool {
	if p.callee == "" || n.narrowsByName(p.callee) {
		return true
	}
	_, ok := typeChecks[token.FoldName(strings.TrimPrefix(p.callee, "\\"))]
	return ok
}

// lastChange is where the property may last have changed between from and the
// read, or the start of a loop around the read that may change it on a turn
// before.
func (n narrowing) lastChange(inner []ast.Node, from uint32) uint32 {
	c := changes{n: n}
	caught := false // in a catch or finally: what threw got here
	for i, node := range inner[:len(inner)-1] {
		next := inner[i+1]
		if isLoop(node) {
			turn := changes{n: n}
			turn.scan(node, changeFlow{jumps: true, caught: caught})
			if turn.found {
				c.found, c.last = true, max(c.last, node.Bounds().Start)
			}
		}
		if try, ok := node.(*ast.Try); ok && ast.Node(try.Body) != next {
			caught = true
		}
		ast.Children(node, func(child ast.Node) {
			if span := child.Bounds(); child == next || span.Start >= n.off || span.End <= from {
				return
			}
			for _, reached := range reachedBefore(node, child, next) {
				c.scan(reached, changeFlow{caught: caught})
			}
		})
	}
	return c.last
}

// reachedBefore is what runs of child, a node before next in the same parent,
// on the way to next: of another branch, only its condition.
func reachedBefore(parent, child, next ast.Node) []ast.Node {
	switch parent := parent.(type) {
	case *ast.If:
		if child == ast.Node(parent.Then) {
			return nil
		}
		if branch, ok := child.(*ast.ElseIf); ok {
			return []ast.Node{branch.Cond}
		}
	case *ast.Ternary:
		if parent.Then != nil && child == ast.Node(parent.Then) {
			return nil
		}
	case *ast.Match:
		if arm, ok := child.(*ast.MatchArm); ok {
			conds := make([]ast.Node, len(arm.Conds))
			for i, cond := range arm.Conds {
				conds[i] = cond
			}
			return conds
		}
	}
	return []ast.Node{child}
}

func isLoop(n ast.Node) bool {
	switch n.(type) {
	case *ast.While, *ast.DoWhile, *ast.For, *ast.Foreach:
		return true
	}
	return false
}

// changes finds the last node that may change a property.
type changes struct {
	n     narrowing
	found bool
	last  uint32
}

// changeFlow says which ways of leaving a block still get to the read: a
// break or continue of a loop or switch before it, and a throw that is caught.
type changeFlow struct{ jumps, caught bool }

func (c *changes) scan(node ast.Node, flow changeFlow) {
	switch node := node.(type) {
	case *ast.FunctionDecl, *ast.ClassDecl, *ast.InterfaceDecl, *ast.TraitDecl, *ast.EnumDecl:
		return // another $this
	case *ast.If:
		c.scanBranches(node, flow, node.Then, node.Else)
		return
	case *ast.ElseIf:
		c.scanBranches(node, flow, node.Body)
		return
	case *ast.Case:
		if k := len(node.Stmts); k > 0 && alwaysLeaves(node.Stmts[k-1]) && flow.leaves(node) {
			if node.Cond != nil {
				c.scan(node.Cond, flow)
			}
			return
		}
	case *ast.Switch:
		flow.jumps = true
	case *ast.Try:
		flow.caught = true
	default:
		flow.jumps = flow.jumps || isLoop(node)
	}
	if c.n.mayChange(node) {
		c.found, c.last = true, max(c.last, node.Bounds().Start)
	}
	ast.Children(node, func(child ast.Node) { c.scan(child, flow) })
}

func (c *changes) scanBranches(node ast.Node, flow changeFlow, bodies ...ast.Stmt) {
	ast.Children(node, func(child ast.Node) {
		if body, ok := child.(ast.Stmt); ok && slices.Contains(bodies, body) && alwaysLeaves(body) && flow.leaves(body) {
			return
		}
		c.scan(child, flow)
	})
}

// leaves reports whether nothing in a body that always leaves gets to the read.
func (f changeFlow) leaves(body ast.Node) bool {
	if f.caught {
		return false
	}
	jumps := false
	if f.jumps {
		ast.Walk(body, func(n ast.Node) bool {
			switch n.(type) {
			case *ast.Break, *ast.Continue:
				jumps = true
			}
			return !jumps
		})
	}
	return !jumps
}

// mayChange reports whether a node may give the property another value.
func (n narrowing) mayChange(node ast.Node) bool {
	switch node := node.(type) {
	case *ast.Assign:
		return n.writes(node.Target) || node.ByRef && n.writes(node.Value)
	case *ast.Unary:
		return (node.Op == token.Increment || node.Op == token.Decrement) && n.writes(node.Operand)
	case *ast.Postfix:
		return n.writes(node.Operand)
	case *ast.Unset:
		return slices.ContainsFunc(node.Vars, n.writes)
	case *ast.Foreach:
		return node.Key != nil && n.writes(node.Key) || n.writes(node.Value) || node.ByRef && n.writes(node.Subject)
	case *ast.ArrayItem:
		return node.ByRef && n.writes(node.Value)
	case *ast.New:
		return node.Args != nil && n.handsOver(node.Args)
	case *ast.Call:
		return n.handsOver(node.Args) || n.passedByReference(node)
	case *ast.MethodCall:
		return !isFirstClassCallable(node.Args) && n.isObject(node.Object) || n.handsOver(node.Args)
	case *ast.StaticCall:
		return !isFirstClassCallable(node.Args) && n.isOwnClass(node.Class) || n.handsOver(node.Args)
	}
	return false
}

// writes reports whether an assignment to target gives the property, or part
// of it, a value.
func (n narrowing) writes(target ast.Expr) bool {
	switch target := target.(type) {
	case *ast.ArrayDimFetch:
		return n.writes(target.Array)
	case *ast.List:
		return slices.ContainsFunc(target.Items, func(item *ast.ArrayItem) bool {
			return item != nil && item.Value != nil && n.writes(item.Value)
		})
	case *ast.PropertyFetch:
		if _, named := target.Name.(*ast.IdentifierExpr); !named && !n.prop.static {
			return n.isObject(target.Object) // $this->$name = …
		}
	}
	ref, ok := n.t.propertyRefOf(target)
	if n.prop.static {
		// self::, static:: and the class's name may all be the same property.
		return ok && ref.static && ref.name == n.prop.name
	}
	return ok && ref == n.prop
}

// isObject reports whether e is the object that has the property, or $this,
// whose methods may reach it.
func (n narrowing) isObject(e ast.Expr) bool {
	v, ok := e.(*ast.Variable)
	if !ok {
		return false
	}
	name := n.t.text(v)
	return name == "$this" || !n.prop.static && name == n.prop.base
}

func (n narrowing) isOwnClass(class ast.Expr) bool {
	name, ok := class.(*ast.ConstFetch)
	if !ok {
		return false
	}
	return forwardsCallingClass(n.t, class) || n.prop.static && token.EqualFold(n.t.text(name), n.prop.base)
}

func (n narrowing) handsOver(args *ast.ArgList) bool {
	return slices.ContainsFunc(args.Args, func(a *ast.Arg) bool { return n.isObject(a.Value) })
}

// passedByReference reports whether a function takes the property by reference.
func (n narrowing) passedByReference(call *ast.Call) bool {
	name, ok := call.Callee.(*ast.ConstFetch)
	if !ok || !slices.ContainsFunc(call.Args.Args, func(a *ast.Arg) bool { return n.writes(a.Value) }) {
		return false
	}
	fn := n.r.CalledFunction(n.t.text(name), n.t.namespaceAt(n.file, name))
	if fn == nil {
		return false
	}
	for i, a := range call.Args.Args {
		if !n.writes(a.Value) {
			continue
		}
		for j, p := range fn.Params {
			at := j == i || p.IsVariadic && j < i
			if a.Name != nil {
				at = strings.TrimPrefix(p.Name, "$") == n.t.text(a.Name)
			}
			if at && p.IsReference {
				return true
			}
		}
	}
	return false
}

// PropertyTypeAt is the type of the property read at pos, `->name`,
// `?->name` or `::$name`, as the chain types it: with the type arguments its
// PHPDoc or the container (InjectedProperty) gives it. narrowed says whether
// a test before the read left another type than the declared one.
func (r *Resolver) PropertyTypeAt(source string, pos textpos.Position, file *parser.FileNode) (rt ResolvedType, narrowed bool) {
	if file == nil {
		return ResolvedType{}, false
	}
	lines := r.Lines(source)
	t := r.syntaxTree(lines, file)
	access := ast.MemberAccessAt(t.root, t.offset(pos))
	switch access.(type) {
	case *ast.PropertyFetch, *ast.StaticPropertyFetch:
	default:
		return ResolvedType{}, false
	}
	ctx := ExprContext{Lines: lines, Pos: pos, File: file}
	link, _ := memberLinkOf(t, access)
	declared := r.linkType(t, link, r.receiverType(t, link.receiver, ctx), ctx)
	rt = r.narrowProperty(t, access, declared, ctx)
	return rt, rt.FullString() != declared.FullString()
}
