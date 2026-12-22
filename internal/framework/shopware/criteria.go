package shopware

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

const criteriaClass = dal + `Search\Criteria`

// criteriaMethod is a Criteria method whose first argument names a path, or
// a list of them.
type criteriaMethod struct {
	param        string
	list         bool
	associations bool // it names associations only
}

var criteriaMethods = map[string]criteriaMethod{
	"addassociation":    {param: "path", associations: true},
	"getassociation":    {param: "path", associations: true},
	"hasassociation":    {param: "field", associations: true},
	"removeassociation": {param: "association", associations: true},
	"addassociations":   {param: "paths", list: true, associations: true},
	"addfields":         {param: "fields", list: true},
	"excludefields":     {param: "fields", list: true},
	"hasequalsfilter":   {param: "field"},
}

// criteriaParts are the classes of what a Criteria is given that name a
// field in their constructor's $field parameter: filters, sortings,
// aggregations and groupings, a plugin's own included.
var criteriaParts = []string{
	dal + `Search\Filter\Filter`,
	dal + `Search\Sorting\FieldSorting`,
	dal + `Search\Aggregation\Aggregation`,
	dal + `Search\Grouping\FieldGrouping`,
}

// maxPathSegments bounds the associations a path is followed through.
const maxPathSegments = 32

// FieldPath is a string argument that names a field of an entity, through
// its associations: `manufacturer.media`. The path is read from the entity
// the Criteria searches when that's known, or else from the entity its
// first segment names, as in `product.active`.
type FieldPath struct {
	entities *Entities
	// text is the whole string and partial the part before the cursor.
	text, partial string
	associations  bool
	entity        Entity
	known         bool
}

// FieldPathArg recognizes the argument of a Criteria method or of a filter,
// sorting, aggregation or grouping that names a field, and finds the entity
// it belongs to.
func FieldPathArg(r *resolve.Resolver, entities *Entities, file *parser.FileNode, arg ast.CallArg) (FieldPath, bool) {
	if entities == nil || arg.Value != ast.ArgString || arg.Attribute || arg.Static || arg.Call == nil {
		return FieldPath{}, false
	}
	out := FieldPath{entities: entities, text: arg.Text, partial: arg.Partial}
	flow := &criteriaFlow{r: r, file: file, entities: entities}
	var criteria ast.Expr
	if arg.New {
		if arg.InArray || !namesField(r, file, arg) {
			return FieldPath{}, false
		}
		criteria = flow.criteriaGiven(arg.Call)
	} else {
		method, ok := criteriaMethods[strings.ToLower(arg.Method)]
		if !ok || method.list != arg.InArray || arg.Name != method.param && (arg.Name != "" || arg.Index != 0) || !flow.isCriteria(arg.Receiver) {
			return FieldPath{}, false
		}
		out.associations = method.associations
		criteria = arg.Receiver
	}
	if criteria != nil {
		out.entity, out.known = flow.entityOf(criteria)
	}
	return out, true
}

// namesField reports whether arg is the $field of a part of a Criteria.
func namesField(r *resolve.Resolver, file *parser.FileNode, arg ast.CallArg) bool {
	fqn := r.NodeType(file, arg.Call).FQN
	if fqn == "" || !isAny(r.Index, fqn, criteriaParts) {
		return false
	}
	name := arg.Name
	if name == "" {
		for _, ctor := range r.Index.ClassMembersNamed(fqn, "__construct") {
			if arg.Index < len(ctor.Params) {
				name = strings.TrimPrefix(ctor.Params[arg.Index].Name, "$")
			}
			break
		}
	}
	return name == "field"
}

func isAny(index *symbols.Index, fqn string, classes []string) bool {
	for _, class := range classes {
		if token.EqualFold(fqn, class) || index.IsSubtypeOf(fqn, class) {
			return true
		}
	}
	return false
}

// Typed is the segment of the path being typed, up to the cursor.
func (p FieldPath) Typed() string {
	return p.partial[strings.LastIndexByte(p.partial, '.')+1:]
}

// Candidates returns what can complete the segment at the cursor: the
// fields of the entity the segments before it lead to, or, for a path whose
// entity isn't known yet, the entities whose name can start it. Fields a
// query can't use are left out.
func (p FieldPath) Candidates() ([]Field, []Entity) {
	typed := p.Typed()
	entity, ok := p.entity, p.known
	if before := p.partial[:len(p.partial)-len(typed)]; before != "" {
		entity, ok = p.walk(strings.TrimSuffix(before, "."))
	} else if !ok && !p.associations {
		var entities []Entity
		for _, e := range p.entities.All() {
			if hasPrefixFold(e.Name, typed) {
				entities = append(entities, e)
			}
		}
		return nil, entities
	}
	if !ok {
		return nil, nil
	}
	var fields []Field
	for _, f := range p.entities.Fields(entity) {
		if hasPrefixFold(f.Name, typed) && !f.Runtime && (f.Association || !p.associations) {
			fields = append(fields, f)
		}
	}
	return fields, nil
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) // not a PHP name
}

// Declaration returns where what the segment at the cursor names is
// declared: a field in its entity's definition, or the entity a path starts
// with.
func (p FieldPath) Declaration() (uri string, at textpos.Range, ok bool) {
	start := len(p.partial) - len(p.Typed())
	segment, rest, more := strings.Cut(p.text[start:], ".")
	if start == 0 && more && rest != "" {
		if entity, named := p.leading(segment); named {
			return entity.URI, entity.Range, true
		}
	}
	entity, ok := p.entity, p.known
	if start > 0 {
		entity, ok = p.walk(p.text[:start-1])
	}
	if !ok {
		return "", textpos.Range{}, false
	}
	f, ok := p.entities.Field(entity, segment)
	return f.URI, f.Range, ok
}

// leading is the entity the path's first segment names: the searched one by
// its own name, or any when the searched one isn't known.
func (p FieldPath) leading(segment string) (Entity, bool) {
	if !p.known {
		return p.entities.Lookup(segment)
	}
	return p.entity, !p.associations && segment == p.entity.Name
}

// walk follows path, the segments before the one at the cursor, to the
// entity it leads to.
func (p FieldPath) walk(path string) (Entity, bool) {
	first, rest, more := strings.Cut(path, ".")
	entity, ok := p.leading(first)
	switch {
	case ok && !more:
		return entity, true
	case ok:
		path = rest
	case !p.known:
		return Entity{}, false
	default:
		entity = p.entity
	}
	return p.entities.follow(entity, path)
}

// follow is the entity the associations of path lead to from entity.
// `extensions` stands for no association of its own: Shopware skips it.
func (e *Entities) follow(entity Entity, path string) (Entity, bool) {
	for range maxPathSegments {
		segment, rest, more := strings.Cut(path, ".")
		if segment != "extensions" {
			f, ok := e.Field(entity, segment)
			if !ok {
				return Entity{}, false
			}
			if entity, ok = e.Target(f); !ok {
				return Entity{}, false
			}
		}
		if !more {
			return entity, true
		}
		path = rest
	}
	return Entity{}, false
}
