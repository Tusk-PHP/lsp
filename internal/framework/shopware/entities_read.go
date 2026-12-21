package shopware

import (
	"cmp"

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
}

func newReader(index *symbols.Index) *reader {
	return &reader{index: index, files: make(map[string]*parsedFile), defs: make(map[string]definition)}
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

// entitiesIn reads the entities the classes of uri, whose text is src,
// define: definitions and #[Entity] classes. A definition that names no
// entity defines none.
func (r *reader) entitiesIn(uri, src string, classes []*symbols.Symbol) []Entity {
	p := r.parse(uri, src)
	if p == nil {
		return nil
	}
	var out []Entity
	for _, sym := range classes {
		decl := p.classDecl(sym.FQN)
		if decl == nil {
			continue
		}
		e := Entity{Definition: sym.FQN, URI: sym.URI, Range: sym.Range}
		if attr := p.entityAttribute(decl); attr != nil {
			e.Name, e.EntityClass, e.CollectionClass = p.attributeEntity(attr, sym.FQN)
		} else {
			def := r.definitionOf(sym.FQN, 0)
			e.Name, e.EntityClass, e.CollectionClass = def.name, def.entityClass, def.collectionClass
		}
		if e.Name == "" {
			continue
		}
		e.EntityClass = cmp.Or(e.EntityClass, ArrayEntityClass)
		e.CollectionClass = cmp.Or(e.CollectionClass, EntityCollectionClass)
		out = append(out, e)
	}
	return out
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
	for _, m := range decl.Members {
		fn, ok := m.(*ast.Method)
		if !ok || fn.Name == nil || fn.Body == nil || !token.EqualFold(p.text(fn.Name), method) {
			continue
		}
		for _, stmt := range fn.Body.Stmts {
			if ret, ok := stmt.(*ast.Return); ok && ret.Value != nil {
				return r.value(p, ret.Value, self, class)
			}
		}
		return ""
	}
	return ""
}

// value is the string or class name e gives: a string literal, X::class, or
// a class constant holding a string.
func (r *reader) value(p *parsedFile, e ast.Expr, self string, class bool) string {
	if s, ok := ast.StringValue(e, p.src); ok {
		if class {
			return trimLeadingSlash(s)
		}
		return s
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
		if s, ok := parser.StringLiteral(member.Value()); ok {
			if class {
				return trimLeadingSlash(s)
			}
			return s
		}
		return ""
	}
	return ""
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
	var found *ast.ClassDecl
	ast.Walk(p.tree, func(n ast.Node) bool {
		if found != nil {
			return false
		}
		decl, ok := n.(*ast.ClassDecl)
		if !ok {
			return true
		}
		if decl.Name != nil {
			line, col := p.lines.Position(decl.Name.Start)
			for i := range p.file.Classes {
				if cls := &p.file.Classes[i]; cls.StartLine == line && cls.StartCol == col && token.EqualFold(cls.FullName, fqn) {
					found = decl
				}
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
