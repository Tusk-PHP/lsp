package shopware

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

const (
	dal                   = `Shopware\Core\Framework\DataAbstractionLayer\`
	fieldBaseClass        = dal + `Field\Field`
	associationFieldClass = dal + `Field\AssociationField`
	referenceVersionField = dal + `Field\ReferenceVersionField`
	runtimeFlagClass      = dal + `Field\Flag\Runtime`
	attributeNamespace    = dal + `Attribute\`
	entityExtensionClass  = dal + `EntityExtension`
	bulkExtensionClass    = dal + `BulkEntityExtension`
	translationClass      = dal + `EntityTranslationDefinition`
)

var extensionClasses = []string{entityExtensionClass, bulkExtensionClass}

// fieldAttributes are the attributes that make a property of an entity class
// a field (AttributeEntityCompiler::FIELD_ATTRIBUTES), by folded short name;
// true for the ones that reference another entity as their first argument.
var fieldAttributes = map[string]bool{
	"onetomany": true, "manytomany": true, "manytoone": true, "onetoone": true,
	"translations": false, "autoincrement": false, "serialized": false, "foreignkey": false, "version": false,
	"password": false, "field": false, "state": false, "referenceversion": false, "listfield": false, "customfields": false,
}

func isFieldAttribute(fqn string) bool {
	name, ok := strings.CutPrefix(token.FoldName(fqn), token.FoldName(attributeNamespace))
	if !ok {
		return false
	}
	_, ok = fieldAttributes[name]
	return ok
}

// fieldClass is how the constructor of a field class is told what the
// property is called and, for an association, what it references.
type fieldClass struct {
	association bool
	name        fieldArg
	target      fieldArg
}

// fieldArg is a value a field's constructor takes, as the parameter at
// index, or gives itself, as fixed. index is -1 when no parameter gives it.
type fieldArg struct {
	param string
	index int
	fixed string
}

// The parameters of the DAL's own field classes.
const propertyNameParam = "propertyName"

var referenceParams = []string{"toManyDefinitionClass", "referenceClass"}

// fieldClassOf reads the field class fqn, nil when it isn't one. The DAL's
// field classes, and any that extend them, name the property with a
// $propertyName parameter; one without it (CreatedAtField, a plugin's own)
// passes the name on to its parent's constructor.
func (r *reader) fieldClassOf(fqn string) *fieldClass {
	key := token.FoldName(fqn)
	if c, ok := r.fields[key]; ok {
		return c
	}
	r.fields[key] = nil // a cycle in broken code ends here
	if !r.index.IsSubtypeOf(fqn, fieldBaseClass) {
		return nil
	}
	c := &fieldClass{association: r.index.IsSubtypeOf(fqn, associationFieldClass), name: fieldArg{index: -1}, target: fieldArg{index: -1}}
	for _, ctor := range r.index.ClassMembersNamed(fqn, "__construct") {
		c.name = parameter(ctor, propertyNameParam)
		for _, param := range referenceParams {
			if c.target.index < 0 {
				c.target = parameter(ctor, param)
			}
		}
		if c.name.index < 0 {
			r.throughParent(ctor, c)
		}
		break
	}
	r.fields[key] = c
	return c
}

// parameter is ctor's parameter by that name, with its default value.
func parameter(ctor *symbols.Symbol, name string) fieldArg {
	for i, p := range ctor.Params {
		if strings.TrimPrefix(p.Name, "$") == name {
			fixed, _ := parser.StringLiteral(p.DefaultValue)
			return fieldArg{param: name, index: i, fixed: fixed}
		}
	}
	return fieldArg{index: -1}
}

// throughParent fills in what ctor passes to its parent's constructor.
func (r *reader) throughParent(ctor *symbols.Symbol, c *fieldClass) {
	class := r.index.Lookup(ctor.ParentFQN)
	if class == nil || class.Extends() == "" {
		return
	}
	parent := r.fieldClassOf(class.Extends())
	p := r.parse(class.URI, r.index.GetFileSource(class.URI))
	if parent == nil || p == nil {
		return
	}
	decl := p.classDecl(class.FQN)
	if decl == nil {
		return
	}
	fn := p.method(decl, "__construct")
	if fn == nil {
		return
	}
	call := p.parentCall(fn.Body, "__construct")
	if call == nil || call.Args == nil {
		return
	}
	passed := func(to fieldArg, reference bool) fieldArg {
		if to.index < 0 {
			return to
		}
		arg := argument(p, call.Args, to.param, to.index)
		if v, ok := arg.(*ast.Variable); ok {
			return parameter(ctor, strings.TrimPrefix(p.text(v), "$"))
		}
		if arg == nil {
			return fieldArg{index: -1, fixed: to.fixed}
		}
		return fieldArg{index: -1, fixed: r.value(p, arg, class.FQN, reference)}
	}
	c.name = passed(parent.name, false)
	if c.target.index < 0 {
		c.target = passed(parent.target, true)
	}
}

// parentCall is the first call to parent::method() in n, or nil.
func (p *parsedFile) parentCall(n ast.Node, method string) *ast.StaticCall {
	var found *ast.StaticCall
	ast.Walk(n, func(n ast.Node) bool {
		if call, ok := n.(*ast.StaticCall); ok && found == nil && token.EqualFold(p.text(call.Class), "parent") && token.EqualFold(p.text(call.Name), method) {
			found = call
		}
		return found == nil
	})
	return found
}

// definitionFields reads the fields the definition class sym declares.
func (r *reader) definitionFields(p *parsedFile, decl *ast.ClassDecl, sym *symbols.Symbol) classFields {
	out := classFields{fqn: sym.FQN, uri: sym.URI, parent: sym.Extends()}
	for i, name := range fieldMethods {
		fn := p.method(decl, name)
		if fn == nil {
			continue
		}
		out.methods[i] = methodFields{
			declared:    true,
			callsParent: p.parentCall(fn.Body, name) != nil,
			fields:      r.fieldsIn(p, fn.Body, sym),
		}
	}
	base := &out.methods[baseFields]
	base.fields = append(base.fields, r.translatedEntityFields(p, decl, sym)...)
	return out
}

// translatedEntityFields are the base fields of a translation definition
// that EntityTranslationDefinition names after the entity it translates:
// productId and product for product_translation.
func (r *reader) translatedEntityFields(p *parsedFile, decl *ast.ClassDecl, sym *symbols.Symbol) []Field {
	class, at := r.returnedAt(p, decl, sym.FQN, "getParentDefinitionClass", true)
	if class == "" || !r.index.IsSubtypeOf(sym.FQN, translationClass) {
		return nil
	}
	entity := r.definitionOf(class, 0).name
	if entity == "" {
		return nil
	}
	name, where := camelCase(entity), p.rangeOf(at)
	return []Field{
		{Name: name + "Id", Type: "FkField", URI: sym.URI, Range: where},
		{Name: name, Type: "ManyToOneAssociationField", Association: true, URI: sym.URI, Range: where, target: entity},
	}
}

// fieldsIn reads the fields made anywhere in n, code of the class sym:
// listed in a FieldCollection, added to one, or put in an array first. What
// is made inside a field, such as a JsonField's property mapping, is the
// field's own.
func (r *reader) fieldsIn(p *parsedFile, n ast.Node, sym *symbols.Symbol) []Field {
	var out []Field
	ast.Walk(n, func(n ast.Node) bool {
		e, ok := n.(ast.Expr)
		if !ok {
			return true
		}
		// `(new StringField(…))->addFlags(…)`: the calls on the field are
		// about it.
		var calls []*ast.ArgList
		for {
			call, ok := e.(*ast.MethodCall)
			if !ok {
				break
			}
			calls = append(calls, call.Args)
			e = call.Object
		}
		made, ok := e.(*ast.New)
		if !ok || made.Class == nil {
			return true
		}
		fqn := p.className(made.Class, sym.FQN)
		class := r.fieldClassOf(fqn)
		if class == nil {
			return true
		}
		if f, ok := r.field(p, made, class, fqn, sym); ok {
			f.Runtime = p.makesRuntimeFlag(calls)
			out = append(out, f)
		}
		return false
	})
	return out
}

func (r *reader) field(p *parsedFile, made *ast.New, class *fieldClass, fqn string, sym *symbols.Symbol) (Field, bool) {
	f := Field{Type: ast.LastSegment(fqn), Association: class.association, URI: sym.URI, Range: p.rangeOf(made)}
	if token.EqualFold(fqn, referenceVersionField) {
		f.Name = r.referenceVersionName(p, made, sym)
		return f, f.Name != ""
	}
	var arg ast.Expr
	if f.Name, arg = r.passedOr(p, made, class.name, sym); arg != nil {
		f.Range = p.rangeOf(arg)
	}
	if class.association {
		f.target = r.reference(p, made, class.target, sym)
	}
	return f, f.Name != ""
}

// passedOr is the string made's constructor is passed for a, with the
// argument, or the one its class gives. It is "" for one that can't be read.
func (r *reader) passedOr(p *parsedFile, made *ast.New, a fieldArg, sym *symbols.Symbol) (string, ast.Expr) {
	if a.index >= 0 && made.Args != nil {
		if arg := argument(p, made.Args, a.param, a.index); arg != nil {
			return r.value(p, arg, sym.FQN, false), arg
		}
	}
	return a.fixed, nil
}

// reference is the definition class or entity name an association is given.
func (r *reader) reference(p *parsedFile, made *ast.New, a fieldArg, sym *symbols.Symbol) string {
	if a.index < 0 || made.Args == nil {
		return trimLeadingSlash(a.fixed)
	}
	arg := argument(p, made.Args, a.param, a.index)
	if arg == nil {
		return ""
	}
	return r.value(p, arg, sym.FQN, true)
}

// referenceVersionName is the name ReferenceVersionField makes from the
// definition or entity name it is given, or from its storage name:
// productVersionId for product.
func (r *reader) referenceVersionName(p *parsedFile, made *ast.New, sym *symbols.Symbol) string {
	storage, arg := r.passedOr(p, made, fieldArg{param: "storageName", index: 1}, sym)
	if storage == "" {
		if arg != nil {
			return ""
		}
		entity := r.reference(p, made, fieldArg{param: "definition", index: 0}, sym)
		if def := r.definitionOf(entity, 0); def.name != "" {
			entity = def.name
		}
		if entity == "" || strings.Contains(entity, `\`) {
			return ""
		}
		storage = entity + "_version_id"
	}
	return camelCase(storage)
}

// camelCase is the property name Shopware makes from a storage name.
func camelCase(storage string) string {
	parts := strings.Split(storage, "_")
	for i := range parts {
		if i > 0 && parts[i] != "" {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, "")
}

// makesRuntimeFlag reports whether one of the calls is passed `new Runtime()`.
func (p *parsedFile) makesRuntimeFlag(calls []*ast.ArgList) bool {
	for _, args := range calls {
		if args == nil {
			continue
		}
		for _, arg := range args.Args {
			if made, ok := arg.Value.(*ast.New); ok && made.Class != nil && token.EqualFold(p.className(made.Class, ""), runtimeFlagClass) {
				return true
			}
		}
	}
	return false
}

// attributeFields reads the properties of the class or trait fqn that have a
// field attribute.
func (r *reader) attributeFields(p *parsedFile, members []ast.Member, uri, fqn string) classFields {
	out := classFields{fqn: fqn, uri: uri}
	if sym := r.index.Lookup(fqn); sym != nil {
		out.parent = sym.Extends()
		out.traits = r.index.TraitsOf(fqn)
	}
	for _, m := range members {
		prop, ok := m.(*ast.Property)
		if !ok {
			continue
		}
		attr, name := p.fieldAttribute(prop)
		if attr == nil {
			continue
		}
		f := Field{Type: name, URI: uri, Association: fieldAttributes[token.FoldName(name)]}
		if f.Association && attr.Args != nil {
			if arg := argument(p, attr.Args, "entity", 0); arg != nil {
				f.target = r.value(p, arg, fqn, true)
			}
		}
		for _, item := range prop.Items {
			f.Name, f.Range = strings.TrimPrefix(p.text(item.Var), "$"), p.rangeOf(item.Var)
			out.properties = append(out.properties, f)
		}
	}
	return out
}

// fieldAttribute is the attribute that makes prop a field, with its short
// name, or nil.
func (p *parsedFile) fieldAttribute(prop *ast.Property) (*ast.Attribute, string) {
	for _, group := range prop.Attrs {
		for _, attr := range group.Attrs {
			if attr.Name == nil {
				continue
			}
			if fqn := p.resolve(attr.Name); isFieldAttribute(fqn) {
				return attr, ast.LastSegment(fqn)
			}
		}
	}
	return nil, ""
}

// inTests reports whether the class fqn belongs to a test suite.
// shopware/core ships its own, whose extensions would add test fields to
// product, while no application registers them.
func inTests(fqn string) bool {
	name := token.FoldName(fqn)
	return strings.Contains(name, `\test\`) || strings.Contains(name, `\tests\`)
}

// extensionsOf reads the fields the entity extension sym adds: to the entity
// getEntityName() or, before Shopware 6.7, getDefinitionClass() returns, in
// extendFields(); or to each entity a bulk extension's collect() yields
// fields for.
func (r *reader) extensionsOf(p *parsedFile, decl *ast.ClassDecl, sym *symbols.Symbol) []extension {
	if fn := p.method(decl, "collect"); fn != nil && r.index.IsSubtypeOf(sym.FQN, bulkExtensionClass) {
		var out []extension
		ast.Walk(fn.Body, func(n ast.Node) bool {
			yield, ok := n.(*ast.Yield)
			if !ok || yield.Key == nil || yield.Value == nil {
				return true
			}
			if entity := r.value(p, yield.Key, sym.FQN, false); entity != "" {
				out = append(out, extension{entity: entity, uri: sym.URI, fields: r.fieldsIn(p, yield.Value, sym)})
			}
			return false
		})
		return out
	}
	fn := p.method(decl, "extendFields")
	if fn == nil {
		return nil
	}
	entity := r.returned(p, decl, sym.FQN, "getEntityName", false)
	if entity == "" {
		entity = r.definitionOf(r.returned(p, decl, sym.FQN, "getDefinitionClass", true), 0).name
	}
	if entity == "" {
		return nil
	}
	return []extension{{entity: entity, uri: sym.URI, fields: r.fieldsIn(p, fn.Body, sym)}}
}

func (p *parsedFile) rangeOf(n ast.Node) textpos.Range {
	span := n.Bounds()
	startLine, startCol := p.lines.Position(span.Start)
	endLine, endCol := p.lines.Position(span.End)
	return textpos.Range{
		Start: textpos.Position{Line: startLine, Character: startCol},
		End:   textpos.Position{Line: endLine, Character: endCol},
	}
}
