package checks

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

func (c *compileChecker) classDecl(n *ast.ClassDecl) {
	class := &classContext{
		kind:       kindClass,
		abstract:   hasModifier(n.Modifiers, token.Abstract),
		readonly:   hasModifier(n.Modifiers, token.Readonly),
		parentless: n.Extends == nil,
	}
	c.args(n.Args)
	c.declaredName(n.Name, "class")
	c.inherited("class", n.Extends)
	c.inherited("interface", n.Implements...)
	c.classLike(n, n.Name, class, n.Members)
}

func (c *compileChecker) classLike(n ast.Node, name *ast.Identifier, class *classContext, members []ast.Member) {
	if name != nil {
		class.name = c.text(name)
		if c.namespace != "" {
			class.name = c.namespace + `\` + class.name
		}
	}
	c.redeclaredMembers(class, members)
	outer, outerFn := c.class, c.fn
	c.class, c.fn = class, &functionScope{inClass: true}
	ast.Children(n, c.visitChild)
	c.class, c.fn = outer, outerFn
}

// promoted reports whether a parameter also declares a property, which a
// modifier or a hook list makes it do.
func (c *compileChecker) promoted(p *ast.Param) bool {
	return len(p.Modifiers) > 0 || len(p.Hooks) > 0 || c.emptyHookList(p, p.Hooks, p.Default)
}

func (c *compileChecker) redeclaredMembers(class *classContext, members []ast.Member) {
	methods, properties, constants := map[string]bool{}, map[string]bool{}, map[string]bool{}
	property := func(v *ast.Variable) {
		name := c.text(v)[1:]
		if properties[name] {
			c.report(v, "Cannot redeclare "+class.display()+"::$"+name)
		}
		properties[name] = true
	}
	constant := func(id *ast.Identifier) {
		name := c.text(id)
		if constants[name] {
			c.report(id, "Cannot redefine class constant "+class.display()+"::"+name)
		}
		constants[name] = true
	}
	for _, member := range members {
		switch m := member.(type) {
		case *ast.Method:
			name := c.text(m.Name)
			if key := token.FoldName(name); methods[key] {
				c.report(m.Name, "Cannot redeclare "+class.display()+"::"+name+"()")
			} else {
				methods[key] = true
			}
			for i, p := range m.Params {
				if c.promoted(p) && !slices.ContainsFunc(m.Params[:i], func(q *ast.Param) bool { return c.text(q.Var) == c.text(p.Var) }) {
					property(p.Var)
				}
			}
		case *ast.Property:
			for _, item := range m.Items {
				property(item.Var)
			}
		case *ast.ClassConst:
			for _, item := range m.Items {
				constant(item.Name)
			}
		case *ast.EnumCase:
			constant(m.Name)
		}
	}
}

func hasModifier(mods []*ast.Modifier, kind token.Kind) bool {
	return slices.ContainsFunc(mods, func(m *ast.Modifier) bool { return m.Kind == kind })
}

var magicMethodRoles = map[string]string{
	"__construct": "Constructor",
	"__destruct":  "Destructor",
	"__clone":     "Clone method",
}

func (c *compileChecker) method(n *ast.Method) {
	c.params(n.Params)
	c.methodDecl(n)
	c.signatureTypes(n.Params, n.ReturnType, inClassScope)
	c.promotedProperties(n)
	c.inFunction(n, &functionScope{inClass: true, returnType: n.ReturnType, byRef: n.ByRef})
}

func (c *compileChecker) methodDisplay(n *ast.Method) string {
	return c.class.display() + "::" + c.text(n.Name) + "()"
}

func (c *compileChecker) methodDecl(n *ast.Method) {
	abstract := hasModifier(n.Modifiers, token.Abstract)
	interfaceMethod := c.class.kind == kindInterface
	switch {
	case c.class.kind == kindEnum && abstract:
		c.report(n.Name, "Enum method "+c.methodDisplay(n)+" must not be abstract")
	case c.class.anonymous() && abstract:
		c.report(n.Name, "Anonymous class method "+c.text(n.Name)+"() must not be abstract")
	case interfaceMethod:
		if n.Body != nil {
			c.report(n.Name, "Interface function "+c.methodDisplay(n)+" cannot contain body")
		}
		c.interfaceModifiers(n)
	case abstract && hasModifier(n.Modifiers, token.Private) && (c.class.kind == kindClass || !c.since(token.PHP80)):
		c.report(n.Name, "Abstract function "+c.methodDisplay(n)+" cannot be declared private")
	case abstract && n.Body != nil && (c.class.abstract || c.class.kind == kindTrait):
		c.report(n.Name, "Abstract function "+c.methodDisplay(n)+" cannot contain body")
	case !abstract && n.Body == nil:
		c.report(n.Name, "Non-abstract method "+c.methodDisplay(n)+" must contain body")
	}
	if !strings.HasPrefix(c.text(n.Name), "__") {
		return
	}
	lower := token.FoldName(c.text(n.Name))
	c.magicSignature(n, lower)
	role, magic := magicMethodRoles[lower]
	static, typed := hasModifier(n.Modifiers, token.Static), n.ReturnType != nil && (lower != "__clone" || !c.since(token.PHP80))
	if !magic || !static && !typed || interfaceMethod && !c.since(token.PHP80) {
		return
	}
	subject := "Method " + c.methodDisplay(n)
	if !c.since(token.PHP80) {
		subject = role + " " + c.methodDisplay(n)
	}
	if static {
		c.report(n.Name, subject+" cannot be static")
	}
	if typed {
		c.report(n.ReturnType, subject+" cannot declare a return type")
	}
}

func (c *compileChecker) interfaceModifiers(n *ast.Method) {
	nonPublic := hasModifier(n.Modifiers, token.Private) || hasModifier(n.Modifiers, token.Protected)
	final, abstract := hasModifier(n.Modifiers, token.Final), hasModifier(n.Modifiers, token.Abstract)
	switch {
	case !c.since(token.PHP81):
		if nonPublic || final || abstract {
			c.report(n.Name, "Access type for interface method "+c.methodDisplay(n)+" must be omitted")
		}
	case nonPublic:
		c.report(n.Name, "Access type for interface method "+c.methodDisplay(n)+" must be public")
	case final:
		c.report(n.Name, "Interface method "+c.methodDisplay(n)+" must not be final")
	case abstract:
		c.report(n.Name, "Interface method "+c.methodDisplay(n)+" must not be abstract")
	}
}

func (c *compileChecker) property(n *ast.Property) {
	if c.class.kind == kindEnum {
		if c.since(token.PHP82) {
			c.report(n, "Enum "+c.class.name+" cannot include properties")
		} else {
			c.report(n, "Enums may not include properties")
		}
		return
	}
	c.relativeTypes(n.Type, inClassScope)
	for _, item := range n.Items {
		c.constant(item.Default, inMember)
	}
	first := n.Items[0]
	hooked := len(n.Hooks) > 0 || c.emptyHookList(n, n.Hooks, first.Default)
	if message := c.propertyModifiers(n.Modifiers, first.Var, hooked); message != "" {
		c.report(first.Var, message)
		return
	}
	if c.propertyDecl(n.Modifiers, n.Type, first.Var, hooked) {
		return
	}
	if c.readonly(n.Modifiers) && !c.since(token.PHP86) {
		for _, item := range n.Items {
			if item.Default != nil {
				c.report(item.Var, "Readonly property "+c.propertyDisplay(item.Var)+" cannot have default value")
			}
		}
	}
	switch {
	case !hooked:
	case len(n.Hooks) > 0 && hasModifier(n.Modifiers, token.Static):
		c.report(first.Var, "Cannot declare hooks for static property")
	default:
		c.hooks(n.Hooks, hookedProperty{
			v:        first.Var,
			typ:      n.Type,
			abstract: c.class.kind == kindInterface || hasModifier(n.Modifiers, token.Abstract),
			private:  hasModifier(n.Modifiers, token.Private),
		})
	}
}

// propertyModifiers returns PHP's message for a property that can't be there
// or be abstract or final. The parser reports abstract and final itself on
// PHP 8.3, where they are syntax errors.
func (c *compileChecker) propertyModifiers(mods []*ast.Modifier, v *ast.Variable, hooked bool) string {
	abstract, final, private := hasModifier(mods, token.Abstract), hasModifier(mods, token.Final), hasModifier(mods, token.Private)
	inInterface := c.class.kind == kindInterface
	if !c.since(token.PHP84) {
		switch {
		case inInterface && c.since(token.PHP81):
			return "Interfaces may not include properties"
		case inInterface:
			return "Interfaces may not include member variables"
		case abstract:
			return "Properties cannot be declared abstract"
		case final && c.since(token.PHP81):
			return "Cannot declare property " + c.propertyDisplay(v) + " final, the final modifier is allowed only for methods, classes, and class constants"
		case final:
			return "Cannot declare property " + c.propertyDisplay(v) + " final, the final modifier is allowed only for methods and classes"
		}
		return ""
	}
	switch {
	case inInterface && (private || hasModifier(mods, token.Protected)):
		return "Property in interface cannot be protected or private"
	case inInterface && final:
		return "Property in interface cannot be final"
	case inInterface && abstract:
		return "Property in interface cannot be explicitly abstract. All interface members are implicitly abstract"
	case inInterface && !hooked:
		return "Interfaces may only include hooked properties"
	case abstract && !hooked:
		return "Only hooked properties may be declared abstract"
	case final && private:
		return "Property cannot be both final and private"
	}
	return ""
}

func (c *compileChecker) classConst(n *ast.ClassConst) {
	c.relativeTypes(n.Type, inClassScope)
	for _, item := range n.Items {
		c.constant(item.Value, inMember)
		c.classConstName(item.Name)
	}
	name := func() string { return c.class.display() + "::" + c.text(n.Items[0].Name) }
	final := hasModifier(n.Modifiers, token.Final)
	typ := c.notForMembers(n.Type)
	switch {
	case c.class.kind == kindTrait && !c.since(token.PHP82):
		c.report(n.Items[0].Name, "Traits cannot have constants")
	case final && !c.since(token.PHP81):
		c.report(n.Items[0].Name, "Cannot use 'final' as constant modifier")
	case final && hasModifier(n.Modifiers, token.Private):
		c.report(n.Items[0].Name, "Private constant "+name()+" cannot be final as it is not visible to other classes")
	case typ != "":
		c.report(n.Type, "Class constant "+name()+" cannot have type "+typ)
	case c.class.kind == kindInterface && (hasModifier(n.Modifiers, token.Private) || hasModifier(n.Modifiers, token.Protected)):
		c.report(n.Items[0].Name, "Access type for interface constant "+name()+" must be public")
	}
}

func (c *compileChecker) enumDecl(n *ast.EnumDecl) {
	c.declaredName(n.Name, "enum")
	c.inherited("interface", n.Implements...)
	if t := n.BackingType; t != nil && !c.isNamed(t, "int") && !c.isNamed(t, "string") {
		c.report(t, "Enum backing type must be int or string, "+strings.TrimPrefix(c.text(t), `\`)+" given")
	}
	c.classLike(n, n.Name, &classContext{kind: kindEnum, backed: n.BackingType != nil, parentless: true}, n.Members)
}

const promotedOutsideConstructor = "Cannot declare promoted property outside a constructor"

// promotedOutside reports the first promoted parameter of a function that
// isn't a constructor, as PHP does.
func (c *compileChecker) promotedOutside(params []*ast.Param) {
	for _, p := range params {
		if c.promoted(p) {
			c.report(p, promotedOutsideConstructor)
			return
		}
	}
}

// promotedProperties checks the properties a method's parameters declare.
func (c *compileChecker) promotedProperties(n *ast.Method) {
	if !token.EqualFold(c.text(n.Name), "__construct") {
		c.promotedOutside(n.Params)
		return
	}
	abstract := c.class.kind == kindInterface || hasModifier(n.Modifiers, token.Abstract)
	for _, p := range n.Params {
		switch {
		case !c.promoted(p):
		case abstract:
			c.report(p, "Cannot declare promoted property in an abstract constructor")
			return
		case p.Variadic:
			c.report(p, "Cannot declare variadic promoted property")
		default:
			c.promotedProperty(p)
		}
	}
}

func (c *compileChecker) promotedProperty(p *ast.Param) {
	hooked := len(p.Hooks) > 0 || c.emptyHookList(p, p.Hooks, p.Default)
	if c.valueless(p.Type) != "" || c.propertyDecl(p.Modifiers, p.Type, p.Var, hooked) || !hooked {
		return
	}
	c.hooks(p.Hooks, hookedProperty{v: p.Var, typ: p.Type, private: hasModifier(p.Modifiers, token.Private)})
}

func (c *compileChecker) enumCase(n *ast.EnumCase) {
	if c.class.kind != kindEnum {
		if c.since(token.PHP81) {
			c.report(n, "Case can only be used in enums")
		}
		return
	}
	c.classConstName(n.Name)
	if at, message := c.constantError(n.Value, inMember); message != "" && (c.class.backed || !c.since(token.PHP82)) {
		if !c.since(token.PHP82) {
			message = "Enum case value must be compile-time evaluatable"
		}
		c.report(at, message)
		return
	}
	display := c.text(n.Name) + " of "
	pure := "Case " + display + "non-backed enum " + c.class.name + " must not have a value"
	switch {
	case c.class.backed && n.Value == nil:
		c.report(n.Name, "Case "+display+"backed enum "+c.class.name+" must have a value")
	case c.class.backed || n.Value == nil:
	case c.since(token.PHP82):
		c.report(n.Name, pure)
	default:
		lit, ok := n.Value.(*ast.Literal)
		switch {
		case !ok:
		case lit.Kind == token.IntegerLiteral:
			c.report(n.Name, pure+`, try adding ": int" to the enum declaration`)
		case lit.Kind == token.ConstantString:
			c.report(n.Name, pure+`, try adding ": string" to the enum declaration`)
		default:
			c.report(n.Name, pure)
		}
	}
}
