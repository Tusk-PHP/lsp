package shopware

import (
	"cmp"
	"slices"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// What a definition class says about its entity, read from the return
// statements of getEntityName(), getEntityClass() and getCollectionClass():
// a string, a class constant (self::ENTITY_NAME) or X::class. What a class
// doesn't override comes from its parent definition, up to EntityDefinition.

const maxDefinitionDepth = 8

// definition is what one definition class's own methods, or its parents',
// return; "" for what none of them says.
type definition struct {
	name, entityClass, collectionClass string
}

// parsedFile is one file's syntax tree and declarations.
type parsedFile struct {
	src   string
	tree  *ast.File
	file  *parser.FileNode
	lines ast.Lines
}

// reader reads definitions, parsing each file once and remembering the
// definitions of the parents it reads.
type reader struct {
	index *symbols.Index
	files map[string]*parsedFile
	defs  map[string]definition
	// fields are the field classes read so far, nil for a class that is none.
	fields map[string]*fieldClass
	// consts are the string constants put together from others read so far.
	consts map[*symbols.Symbol]string
}

func newReader(index *symbols.Index) *reader {
	return &reader{index: index, files: make(map[string]*parsedFile), defs: make(map[string]definition), fields: make(map[string]*fieldClass), consts: make(map[*symbols.Symbol]string)}
}

func (r *reader) parse(uri, src string) *parsedFile {
	if p, ok := r.files[uri]; ok {
		return p
	}
	var p *parsedFile
	if src != "" {
		tree, file, ok := r.index.IndexedParse(uri, src)
		if !ok {
			tree = parser.ParseTreeIn(src, r.index.GrammarOf(uri))
			file = parser.FileNodeOf(src, tree)
		}
		p = &parsedFile{src: src, tree: tree, file: file, lines: ast.NewLines(src)}
	}
	r.files[uri] = p
	return p
}

// read reads what the classes of uri say about entities.
func (r *reader) read(uri string, classes entityClasses) fileEntities {
	p := r.parse(uri, r.index.GetFileSource(uri))
	if p == nil {
		return fileEntities{}
	}
	var out fileEntities
	for _, sym := range classes.definitions {
		decl := p.classDecl(sym.FQN)
		if decl == nil {
			continue
		}
		out.classes = append(out.classes, r.definitionFields(p, decl, sym))
		if sym.IsAbstract() {
			continue
		}
		def := r.definitionOf(sym.FQN, 0)
		out.addEntity(sym, def.name, def.entityClass, def.collectionClass)
	}
	for _, sym := range classes.attributeEntities {
		if decl := p.classDecl(sym.FQN); decl != nil {
			if attr := p.entityAttribute(decl); attr != nil {
				name, entityClass, collectionClass := p.attributeEntity(attr, sym.FQN)
				out.addEntity(sym, name, entityClass, collectionClass)
				if !slices.Contains(classes.fieldHolders, sym.FQN) {
					// Its fields are its parents' and traits'.
					classes.fieldHolders = append(classes.fieldHolders, sym.FQN)
				}
			}
		}
	}
	for _, fqn := range classes.fieldHolders {
		if members := p.classMembers(fqn); members != nil {
			out.classes = append(out.classes, r.attributeFields(p, members, uri, fqn))
		}
	}
	for _, sym := range classes.extensions {
		if inTests(sym.FQN) {
			continue
		}
		if decl := p.classDecl(sym.FQN); decl != nil {
			out.extensions = append(out.extensions, r.extensionsOf(p, decl, sym)...)
		}
	}
	return out
}

// addEntity adds the entity sym defines; a definition that names no entity
// defines none.
func (f *fileEntities) addEntity(sym *symbols.Symbol, name, entityClass, collectionClass string) {
	if name == "" {
		return
	}
	f.entities = append(f.entities, Entity{
		Name: name, Definition: sym.FQN, URI: sym.URI, Range: sym.Range,
		EntityClass:     cmp.Or(entityClass, ArrayEntityClass),
		CollectionClass: cmp.Or(collectionClass, EntityCollectionClass),
	})
}

// definitionOf reads the definition class fqn, and its parents for what it
// doesn't override.
func (r *reader) definitionOf(fqn string, depth int) definition {
	key := token.FoldName(fqn)
	if def, ok := r.defs[key]; ok {
		return def
	}
	r.defs[key] = definition{} // a cycle in broken code ends here
	if depth > maxDefinitionDepth || key == token.FoldName(EntityDefinitionClass) {
		return definition{}
	}
	sym := r.index.Lookup(fqn)
	if sym == nil || sym.Kind != symbols.KindClass {
		return definition{}
	}
	var def definition
	if p := r.parse(sym.URI, r.index.GetFileSource(sym.URI)); p != nil {
		if decl := p.classDecl(sym.FQN); decl != nil {
			def.name = r.returned(p, decl, sym.FQN, "getEntityName", false)
			def.entityClass = r.returned(p, decl, sym.FQN, "getEntityClass", true)
			def.collectionClass = r.returned(p, decl, sym.FQN, "getCollectionClass", true)
		}
	}
	if (def.name == "" || def.entityClass == "" || def.collectionClass == "") && sym.Extends() != "" {
		parent := r.definitionOf(sym.Extends(), depth+1)
		def.name = cmp.Or(def.name, parent.name)
		def.entityClass = cmp.Or(def.entityClass, parent.entityClass)
		def.collectionClass = cmp.Or(def.collectionClass, parent.collectionClass)
	}
	r.defs[key] = def
	return def
}

// returned is the value method of class decl returns, when it is one this
// reads; a class name when class is set.
func (r *reader) returned(p *parsedFile, decl *ast.ClassDecl, self, method string, class bool) string {
	value, _ := r.returnedAt(p, decl, self, method, class)
	return value
}

// returnedAt is returned with the expression that gives the value, nil when
// the method returns nothing.
func (r *reader) returnedAt(p *parsedFile, decl *ast.ClassDecl, self, method string, class bool) (string, ast.Expr) {
	fn := p.method(decl, method)
	if fn == nil {
		return "", nil
	}
	for _, stmt := range fn.Body.Stmts {
		if ret, ok := stmt.(*ast.Return); ok && ret.Value != nil {
			return r.value(p, ret.Value, self, class), ret.Value
		}
	}
	return "", nil
}

// method is decl's method by that name, when it has a body.
func (p *parsedFile) method(decl *ast.ClassDecl, name string) *ast.Method {
	for _, m := range decl.Members {
		if fn, ok := m.(*ast.Method); ok && fn.Name != nil && fn.Body != nil && token.EqualFold(p.text(fn.Name), name) {
			return fn
		}
	}
	return nil
}

// maxStringLength bounds a string put together from constants, which could
// double in length with each one.
const maxStringLength = 256

// value is the string or class name e gives: a string literal, X::class, a
// class constant holding a string, or several joined with a dot.
func (r *reader) value(p *parsedFile, e ast.Expr, self string, class bool) string {
	if s, ok := ast.StringValue(e, p.src); ok {
		if class {
			return trimLeadingSlash(s)
		}
		return s
	}
	if join, ok := e.(*ast.Binary); ok && join.Op == token.Dot {
		left, right := r.value(p, join.Left, self, false), r.value(p, join.Right, self, false)
		if left == "" || right == "" || len(left)+len(right) > maxStringLength {
			return ""
		}
		return left + right
	}
	fetch, ok := e.(*ast.ClassConstFetch)
	if !ok {
		return ""
	}
	owner := p.className(fetch.Class, self)
	name := p.text(fetch.Name)
	if owner == "" || name == "" {
		return ""
	}
	if token.EqualFold(name, "class") {
		if class {
			return owner
		}
		return ""
	}
	// A constant's name has no $, so it names no property; a method by the
	// same name has no value.
	for _, member := range r.index.ClassMembersNamed(owner, name) {
		s, ok := parser.StringLiteral(member.Value())
		if !ok {
			s = r.constant(member)
		}
		if class {
			return trimLeadingSlash(s)
		}
		return s
	}
	return ""
}

// constant is the string the class constant sym is put together from, such
// as ProductDefinition::ENTITY_NAME . '_translation'.
func (r *reader) constant(sym *symbols.Symbol) string {
	if s, ok := r.consts[sym]; ok {
		return s
	}
	r.consts[sym] = "" // a cycle in broken code ends here
	p := r.parse(sym.URI, r.index.GetFileSource(sym.URI))
	if p == nil {
		return ""
	}
	for _, m := range p.classMembers(sym.ParentFQN) {
		list, ok := m.(*ast.ClassConst)
		if !ok {
			continue
		}
		for _, item := range list.Items {
			if join, ok := item.Value.(*ast.Binary); ok && p.text(item.Name) == sym.Name {
				r.consts[sym] = r.value(p, join, sym.ParentFQN, false)
			}
		}
	}
	return r.consts[sym]
}

// attributeEntity reads #[Entity('name', collectionClass: X::class)] on the
// entity class fqn.
func (p *parsedFile) attributeEntity(attr *ast.Attribute, fqn string) (name, entityClass, collectionClass string) {
	if attr.Args == nil {
		return "", "", ""
	}
	if arg := argument(p, attr.Args, "name", 0); arg != nil {
		name, _ = ast.StringValue(arg, p.src)
	}
	if arg := argument(p, attr.Args, "collectionClass", 3); arg != nil {
		if s, ok := ast.StringValue(arg, p.src); ok {
			collectionClass = trimLeadingSlash(s)
		} else if fetch, ok := arg.(*ast.ClassConstFetch); ok && token.EqualFold(p.text(fetch.Name), "class") {
			collectionClass = p.className(fetch.Class, fqn)
		}
	}
	return name, fqn, collectionClass
}

func argument(p *parsedFile, list *ast.ArgList, name string, position int) ast.Expr {
	for _, arg := range list.Args {
		if arg.Name != nil && p.text(arg.Name) == name {
			return arg.Value
		}
	}
	if position < len(list.Args) && list.Args[position].Name == nil && !list.Args[position].Unpack {
		return list.Args[position].Value
	}
	return nil
}

// entityAttribute is the #[Entity] attribute on decl, or nil.
func (p *parsedFile) entityAttribute(decl *ast.ClassDecl) *ast.Attribute {
	for _, group := range decl.Attrs {
		for _, attr := range group.Attrs {
			if attr.Name != nil && token.EqualFold(p.resolve(attr.Name), EntityAttributeClass) {
				return attr
			}
		}
	}
	return nil
}

// classDecl is the declaration of the class fqn in the file.
func (p *parsedFile) classDecl(fqn string) *ast.ClassDecl {
	decl, _ := p.declaration(fqn).(*ast.ClassDecl)
	return decl
}

// classMembers are the members of the class or trait fqn in the file.
func (p *parsedFile) classMembers(fqn string) []ast.Member {
	switch decl := p.declaration(fqn).(type) {
	case *ast.ClassDecl:
		return decl.Members
	case *ast.TraitDecl:
		return decl.Members
	}
	return nil
}

// declaration is the class or trait fqn's declaration in the file, or nil.
func (p *parsedFile) declaration(fqn string) ast.Node {
	var found ast.Node
	ast.Walk(p.tree, func(n ast.Node) bool {
		var name *ast.Identifier
		switch decl := n.(type) {
		case *ast.ClassDecl:
			name = decl.Name
		case *ast.TraitDecl:
			name = decl.Name
		default:
			return found == nil
		}
		if found == nil && name != nil {
			line, col := p.lines.Position(name.Start)
			declared := p.text(name)
			if ns := p.file.NamespaceAt(line, col); ns != nil && ns.Name != "" {
				declared = ns.Name + `\` + declared
			}
			if token.EqualFold(declared, fqn) {
				found = n
			}
		}
		return false
	})
	return found
}

// className is the class a name before :: stands for: self and static are
// self.
func (p *parsedFile) className(e ast.Expr, self string) string {
	fetch, ok := e.(*ast.ConstFetch)
	if !ok || fetch.Name == nil {
		return ""
	}
	switch token.FoldName(p.text(fetch.Name)) {
	case "self", "static":
		return self
	case "parent":
		return ""
	}
	return p.resolve(fetch.Name)
}

func (p *parsedFile) resolve(name *ast.Name) string {
	line, col := p.lines.Position(name.Start)
	return p.file.NamespaceAt(line, col).ResolveClassName(p.text(name))
}

func (p *parsedFile) text(n ast.Node) string {
	return n.Bounds().Text(p.src)
}

func trimLeadingSlash(s string) string {
	if len(s) > 0 && s[0] == '\\' {
		return s[1:]
	}
	return s
}
