package shopware

import (
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

// An entity's fields come from several classes: its definition's
// defineFields(), what a parent definition adds to it, the timestamps every
// entity gets from EntityDefinition, and the extensions plugins register for
// it; or, for an attribute entity, the properties of the class, its parents
// and its traits. Each class's own part is kept on its own and put together
// when the fields are asked for, so an edit reads one file again.
//
// What a class adds in a way that can't be read (a field made in a helper
// method, a computed name) is missing from the answer, so a field that isn't
// here isn't known not to exist.

// Field is one field or association of an entity, by the property name DAL
// queries use.
type Field struct {
	Name string
	// Type is the short name of the field's class, such as StringField, or of
	// its attribute.
	Type        string
	Association bool
	// Runtime is set for a field Shopware fills in after loading: it has no
	// column, so a query can't filter or sort by it, nor load it as an
	// association.
	Runtime bool
	// URI and Range are where the property name is written, or the field
	// itself when its class gives the name.
	URI   string
	Range textpos.Range
	// target is what an association references: a definition class or an
	// entity name.
	target string
}

// fieldMethods are EntityDefinition's methods that return fields, in the
// order their fields are asked for.
var fieldMethods = [...]string{"defineFields", "defaultFields", "getBaseFields"}

// baseFields is getBaseFields' place in fieldMethods.
const baseFields = 2

// classFields are the fields one class declares itself.
type classFields struct {
	fqn, uri, parent string
	// methods are a definition's fieldMethods.
	methods [len(fieldMethods)]methodFields
	// properties are the fields an attribute entity's class, or a trait,
	// declares with attributes, and traits are the traits it uses.
	properties []Field
	traits     []string
}

// methodFields are the fields one method of a definition returns.
type methodFields struct {
	declared bool
	// callsParent is set when the method starts from its parent's fields.
	callsParent bool
	fields      []Field
}

// extension is the fields an entity extension adds to one entity.
type extension struct {
	entity, uri string
	fields      []Field
}

// maxFieldClasses bounds the classes one entity's fields are read from, so
// broken code whose classes extend each other ends.
const maxFieldClasses = 32

// Fields returns the fields known of e, each name once.
func (e *Entities) Fields(entity Entity) []Field {
	e.mu.RLock()
	defer e.mu.RUnlock()
	var out []Field
	seen := make(map[string]bool)
	e.each(entity, func(f Field) bool {
		if !seen[f.Name] {
			seen[f.Name] = true
			out = append(out, f)
		}
		return true
	})
	return out
}

// Field returns entity's field by that name.
func (e *Entities) Field(entity Entity, name string) (Field, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	var found Field
	e.each(entity, func(f Field) bool {
		if f.Name != name {
			return true
		}
		found = f
		return false
	})
	return found, found.Name != ""
}

// Target returns the entity an association leads to.
func (e *Entities) Target(f Field) (Entity, bool) {
	if !f.Association || f.target == "" {
		return Entity{}, false
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	if entity, ok := e.byName[f.target]; ok {
		return entity, true
	}
	return e.ofClass(f.target)
}

// OfClass returns the entity a class stands for: a definition, a collection
// or an entity class. It reports false when several entities share the class.
func (e *Entities) OfClass(fqn string) (Entity, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.ofClass(fqn)
}

func (d *entityData) ofClass(fqn string) (Entity, bool) {
	entities := d.byClass[token.FoldName(fqn)]
	if len(entities) == 0 {
		return Entity{}, false
	}
	for _, other := range entities[1:] {
		if other.Name != entities[0].Name {
			return Entity{}, false
		}
	}
	return entities[0], true
}

// each visits the fields of entity until visit returns false. A field a
// class declares over its parent's comes first.
func (d *entityData) each(entity Entity, visit func(Field) bool) {
	class := entity.Definition
	if token.EqualFold(class, entity.EntityClass) {
		// An attribute entity, whose class declares the fields itself, gets
		// what every definition has.
		left := maxFieldClasses
		if !d.eachProperty(class, &left, visit) {
			return
		}
		class = EntityDefinitionClass
	}
	for i := range fieldMethods {
		if !d.eachOfMethod(class, i, visit) {
			return
		}
	}
	for _, x := range d.extensions[entity.Name] {
		for _, f := range x.fields {
			if !visit(f) {
				return
			}
		}
	}
}

// eachProperty visits the fields declared as properties of class, its traits
// and its parents.
func (d *entityData) eachProperty(class string, left *int, visit func(Field) bool) bool {
	for class != "" && *left > 0 {
		*left--
		c := d.classes[token.FoldName(class)]
		for _, f := range c.properties {
			if !visit(f) {
				return false
			}
		}
		for _, trait := range c.traits {
			if !d.eachProperty(trait, left, visit) {
				return false
			}
		}
		class = c.parent
	}
	return true
}

// eachOfMethod visits the fields the method returns on class: its own, and
// its parent's where it inherits or calls it.
func (d *entityData) eachOfMethod(class string, method int, visit func(Field) bool) bool {
	for range maxFieldClasses {
		c, ok := d.classes[token.FoldName(class)]
		if !ok {
			return true
		}
		m := c.methods[method]
		for _, f := range m.fields {
			if !visit(f) {
				return false
			}
		}
		if m.declared && !m.callsParent {
			return true
		}
		class = c.parent
	}
	return true
}
