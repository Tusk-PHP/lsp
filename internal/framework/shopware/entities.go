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
// file that defines them. Filled by DiscoverEntities once the index is
// built, then kept current file by file with UpdateFile.
type Entities struct {
	mu     sync.RWMutex
	byURI  map[string][]Entity
	byName map[string]Entity
}

func NewEntities() *Entities {
	return &Entities{byURI: make(map[string][]Entity), byName: make(map[string]Entity)}
}

// DiscoverEntities reads every entity definition the index holds: the
// classes below EntityDefinition and the classes with #[Entity].
func DiscoverEntities(index *symbols.Index) *Entities {
	out := NewEntities()
	if index == nil {
		return out
	}
	byURI := make(map[string][]*symbols.Symbol)
	for _, sym := range index.GetDescendants(EntityDefinitionClass) {
		if sym.Kind == symbols.KindClass && !sym.IsAbstract() {
			byURI[sym.URI] = append(byURI[sym.URI], sym)
		}
	}
	if index.HasAttributedSymbols() {
		for _, uri := range index.GetAllFileURIs() {
			for _, sym := range index.GetFileSymbols(uri) {
				if sym.Kind == symbols.KindClass && sym.Attribute(EntityAttributeClass) != nil {
					byURI[uri] = append(byURI[uri], sym)
				}
			}
		}
	}
	r := newReader(index)
	for uri, classes := range byURI {
		if found := r.entitiesIn(uri, index.GetFileSource(uri), classes); len(found) > 0 {
			out.byURI[uri] = found
		}
	}
	uris := make([]string, 0, len(out.byURI))
	for uri := range out.byURI {
		uris = append(uris, uri)
	}
	slices.Sort(uris)
	for _, uri := range uris {
		for _, e := range out.byURI[uri] {
			if _, taken := out.byName[e.Name]; !taken {
				out.byName[e.Name] = e
			}
		}
	}
	return out
}

// ReplaceWith makes e hold the entities other holds.
func (e *Entities) ReplaceWith(other *Entities) {
	if e == nil || other == nil {
		return
	}
	other.mu.RLock()
	byURI, byName := other.byURI, other.byName
	other.mu.RUnlock()
	e.mu.Lock()
	e.byURI, e.byName = byURI, byName
	e.mu.Unlock()
}

// UpdateFile reads the entities uri defines again after it was re-indexed,
// or forgets them when it was removed. Its work grows with the file only.
func (e *Entities) UpdateFile(index *symbols.Index, uri string) {
	if e == nil || index == nil {
		return
	}
	var classes []*symbols.Symbol
	for _, sym := range index.GetFileSymbols(uri) {
		if sym.Kind != symbols.KindClass {
			continue
		}
		if sym.Attribute(EntityAttributeClass) != nil || !sym.IsAbstract() && index.IsSubtypeOf(sym.FQN, EntityDefinitionClass) {
			classes = append(classes, sym)
		}
	}
	var found []Entity
	if len(classes) > 0 {
		found = newReader(index).entitiesIn(uri, index.GetFileSource(uri), classes)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(found) == 0 && len(e.byURI[uri]) == 0 {
		return
	}
	for _, old := range e.byURI[uri] {
		if e.byName[old.Name].URI == uri {
			delete(e.byName, old.Name)
		}
	}
	if len(found) == 0 {
		delete(e.byURI, uri)
		return
	}
	e.byURI[uri] = found
	for _, entity := range found {
		if _, taken := e.byName[entity.Name]; !taken {
			e.byName[entity.Name] = entity
		}
	}
}

// Lookup returns the entity named name.
func (e *Entities) Lookup(name string) (Entity, bool) {
	if e == nil {
		return Entity{}, false
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	entity, ok := e.byName[name]
	return entity, ok
}

// All returns every entity, sorted by name.
func (e *Entities) All() []Entity {
	if e == nil {
		return nil
	}
	e.mu.RLock()
	out := make([]Entity, 0, len(e.byName))
	for _, entity := range e.byName {
		out = append(out, entity)
	}
	e.mu.RUnlock()
	slices.SortFunc(out, func(a, b Entity) int { return strings.Compare(a.Name, b.Name) })
	return out
}
