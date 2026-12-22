package shopware

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

// Shopware's Data Abstraction Layer registers a repository service for
// every entity, <entity>.repository, from the entity's definition: a class
// extending EntityDefinition, or since 6.6.3 an entity class with
// #[Entity('name')]. The definition is read from its class, which every 6.x
// version has, never from the service configuration.

const (
	EntityDefinitionClass = `Shopware\Core\Framework\DataAbstractionLayer\EntityDefinition`
	EntityAttributeClass  = `Shopware\Core\Framework\DataAbstractionLayer\Attribute\Entity`
	EntityRepositoryClass = `Shopware\Core\Framework\DataAbstractionLayer\EntityRepository`
	EntityCollectionClass = `Shopware\Core\Framework\DataAbstractionLayer\EntityCollection`
	// ArrayEntityClass is the entity class of a definition that doesn't name one.
	ArrayEntityClass = `Shopware\Core\Framework\DataAbstractionLayer\ArrayEntity`
	// RepositorySuffix ends the id of an entity's repository service.
	RepositorySuffix = ".repository"
)

// Entity is one entity the DAL knows: its name, the class that defines it
// (a definition, or the entity class itself for #[Entity]), its entity and
// collection classes, and where the defining class is.
type Entity struct {
	Name            string
	Definition      string
	EntityClass     string
	CollectionClass string
	URI             string
	Range           textpos.Range
}

// RepositoryID is the id of the entity's repository service.
func (e Entity) RepositoryID() string {
	return e.Name + RepositorySuffix
}

// CollectionType is the PHPDoc type of the collection the entity's
// repository holds: its collection class, or EntityCollection of its entity
// class when the definition keeps the generic EntityCollection.
func (e Entity) CollectionType() string {
	if e.CollectionClass == "" || token.EqualFold(e.CollectionClass, EntityCollectionClass) {
		return EntityCollectionClass + "<" + cmp.Or(e.EntityClass, ArrayEntityClass) + ">"
	}
	return e.CollectionClass
}

// EntityOfRepository is the entity name a repository service id is for.
func EntityOfRepository(id string) (string, bool) {
	name, ok := strings.CutSuffix(id, RepositorySuffix)
	return name, ok && name != ""
}

// Entities knows the entities the indexed code defines, by name and by the
// file that defines them, and what their fields are read from (fields.go).
// Filled by DiscoverEntities once the index is built, then kept current file
// by file with UpdateFile.
type Entities struct {
	mu    sync.RWMutex
	scans symbols.FileScans
	entityData
}

// entityData is what the files define. byName holds the first definition of
// each name; the other maps are keyed by folded names.
type entityData struct {
	byURI  map[string]fileEntities
	byName map[string]Entity
	// byClass finds entities by the classes that stand for them: their
	// definition, collection and entity classes.
	byClass map[string][]Entity
	// classes are the classes fields are declared in, by class name.
	classes map[string]classFields
	// extensions are the fields extensions add, by entity name.
	extensions map[string][]extension
}

// fileEntities is what one file defines.
type fileEntities struct {
	entities   []Entity
	classes    []classFields
	extensions []extension
}

func (f fileEntities) empty() bool {
	return len(f.entities) == 0 && len(f.classes) == 0 && len(f.extensions) == 0
}

func NewEntities() *Entities {
	return &Entities{entityData: entityData{
		byURI: make(map[string]fileEntities), byName: make(map[string]Entity), byClass: make(map[string][]Entity),
		classes: make(map[string]classFields), extensions: make(map[string][]extension),
	}}
}

// add takes in what uri defines. A name or class another file defines
// already is left to it.
func (d *entityData) add(uri string, file fileEntities) {
	d.byURI[uri] = file
	for _, e := range file.entities {
		if _, taken := d.byName[e.Name]; !taken {
			d.byName[e.Name] = e
		}
		for _, class := range e.classKeys() {
			d.byClass[class] = append(d.byClass[class], e)
		}
	}
	for _, c := range file.classes {
		if _, taken := d.classes[token.FoldName(c.fqn)]; !taken {
			d.classes[token.FoldName(c.fqn)] = c
		}
	}
	for _, x := range file.extensions {
		d.extensions[x.entity] = append(d.extensions[x.entity], x)
	}
}

// remove forgets what uri defines.
func (d *entityData) remove(uri string) {
	file := d.byURI[uri]
	delete(d.byURI, uri)
	for _, e := range file.entities {
		if d.byName[e.Name].URI == uri {
			delete(d.byName, e.Name)
		}
		for _, class := range e.classKeys() {
			dropFrom(d.byClass, class, func(e Entity) bool { return e.URI == uri })
		}
	}
	for _, c := range file.classes {
		if d.classes[token.FoldName(c.fqn)].uri == uri {
			delete(d.classes, token.FoldName(c.fqn))
		}
	}
	for _, x := range file.extensions {
		dropFrom(d.extensions, x.entity, func(x extension) bool { return x.uri == uri })
	}
}

func dropFrom[T any](m map[string][]T, key string, drop func(T) bool) {
	if kept := slices.DeleteFunc(m[key], drop); len(kept) > 0 {
		m[key] = kept
	} else {
		delete(m, key)
	}
}

// classKeys are the folded names of the classes that stand for the entity
// alone, not the DAL's generic ones.
func (e Entity) classKeys() []string {
	keys := make([]string, 0, 3)
	for _, class := range []string{e.Definition, e.CollectionClass, e.EntityClass} {
		key := token.FoldName(class)
		if key != "" && !slices.Contains(keys, key) && !token.EqualFold(class, EntityCollectionClass) && !token.EqualFold(class, ArrayEntityClass) {
			keys = append(keys, key)
		}
	}
	return keys
}

// DiscoverEntities reads every entity definition the index holds, the
// classes below EntityDefinition and the classes with #[Entity], and the
// entity extensions.
func DiscoverEntities(index *symbols.Index) *Entities {
	byURI := make(map[string]*entityClasses)
	of := func(uri string) *entityClasses {
		if byURI[uri] == nil {
			byURI[uri] = &entityClasses{}
		}
		return byURI[uri]
	}
	if base := index.Lookup(EntityDefinitionClass); base != nil {
		of(base.URI).definitions = append(of(base.URI).definitions, base)
	}
	for _, sym := range index.GetDescendants(EntityDefinitionClass) {
		if sym.Kind == symbols.KindClass {
			of(sym.URI).definitions = append(of(sym.URI).definitions, sym)
		}
	}
	for _, base := range extensionClasses {
		for _, sym := range index.GetDescendants(base) {
			if sym.Kind == symbols.KindClass && !sym.IsAbstract() {
				of(sym.URI).extensions = append(of(sym.URI).extensions, sym)
			}
		}
	}
	if index.HasAttributedSymbols() {
		for _, uri := range index.GetAllFileURIs() {
			if entities, holders := attributeClasses(index.GetFileSymbols(uri)); len(entities)+len(holders) > 0 {
				of(uri).attributeEntities, of(uri).fieldHolders = entities, holders
			}
		}
	}
	uris := make([]string, 0, len(byURI))
	for uri := range byURI {
		uris = append(uris, uri)
	}
	slices.Sort(uris)
	out := NewEntities()
	r := newReader(index)
	for _, uri := range uris {
		if found := r.read(uri, *byURI[uri]); !found.empty() {
			out.add(uri, found)
		}
	}
	return out
}

// entityClasses are the classes of one file that say something about
// entities.
type entityClasses struct {
	definitions, attributeEntities, extensions []*symbols.Symbol
	// fieldHolders names the classes and traits whose properties have a DAL
	// field attribute.
	fieldHolders []string
}

// attributeClasses finds the classes with #[Entity] among a file's symbols,
// and the classes and traits with properties that are fields.
func attributeClasses(file []*symbols.Symbol) (entities []*symbols.Symbol, holders []string) {
	for _, sym := range file {
		switch sym.Kind {
		case symbols.KindClass:
			if sym.Attribute(EntityAttributeClass) != nil {
				entities = append(entities, sym)
			}
		case symbols.KindProperty:
			if slices.ContainsFunc(sym.Attributes(), func(a symbols.Attribute) bool { return isFieldAttribute(a.FQN) }) && !slices.Contains(holders, sym.ParentFQN) {
				holders = append(holders, sym.ParentFQN)
			}
		}
	}
	return entities, holders
}

// Scan reads the entities the index holds again. A file UpdateFile was
// called for meanwhile stays current.
func (e *Entities) Scan(index *symbols.Index) {
	scan := e.scans.Begin(&e.mu)
	defer e.scans.End(&e.mu, scan)
	e.finishScan(scan, DiscoverEntities(index), index)
}

func (e *Entities) finishScan(scan *symbols.FileScan, found *Entities, index *symbols.Index) {
	e.scans.Finish(&e.mu, scan, func(uri, _ string) { found.UpdateFile(index, uri) }, func() { e.entityData = found.entityData })
}

// UpdateFile reads the entities uri defines again after it was re-indexed,
// or forgets them when it was removed. Its work grows with the file only.
func (e *Entities) UpdateFile(index *symbols.Index, uri string) {
	file := index.GetFileSymbols(uri)
	var classes entityClasses
	for _, sym := range file {
		if sym.Kind != symbols.KindClass {
			continue
		}
		switch {
		case index.IsSubtypeOf(sym.FQN, EntityDefinitionClass):
			classes.definitions = append(classes.definitions, sym)
		case !sym.IsAbstract() && slices.ContainsFunc(extensionClasses, func(base string) bool { return index.IsSubtypeOf(sym.FQN, base) }):
			classes.extensions = append(classes.extensions, sym)
		}
	}
	classes.attributeEntities, classes.fieldHolders = attributeClasses(file)
	var found fileEntities
	if len(classes.definitions)+len(classes.extensions)+len(classes.attributeEntities)+len(classes.fieldHolders) > 0 {
		found = newReader(index).read(uri, classes)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.scans.Updated(uri, "")
	e.remove(uri)
	if !found.empty() {
		e.add(uri, found)
	}
}

// Lookup returns the entity named name.
func (e *Entities) Lookup(name string) (Entity, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	entity, ok := e.byName[name]
	return entity, ok
}

// All returns every entity, sorted by name.
func (e *Entities) All() []Entity {
	e.mu.RLock()
	out := make([]Entity, 0, len(e.byName))
	for _, entity := range e.byName {
		out = append(out, entity)
	}
	e.mu.RUnlock()
	slices.SortFunc(out, func(a, b Entity) int { return strings.Compare(a.Name, b.Name) })
	return out
}
