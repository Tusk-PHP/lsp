package models

import (
	"slices"
	"strings"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// DoctrineRepositories knows which entities name which class as their
// repositoryClass, so that a repository's finders, which are made from its
// entity, can be added again when only the repository's file was re-indexed.
// It holds one entry per entity with a repository class. An entity file's
// entries are replaced each time the file is analysed. The zero value is
// ready to use.
type DoctrineRepositories struct {
	mu           sync.Mutex
	byFile       map[string][]string // the repository classes an entity file names
	byRepository map[string][]repositoryEntity
}

type repositoryEntity struct {
	uri, fqn string
}

// Forget drops what the removed file uri declared.
func (r *DoctrineRepositories) Forget(uri string) {
	r.set(uri, nil)
}

func (r *DoctrineRepositories) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byFile, r.byRepository = nil, nil
}

// set replaces what is known of uri with entities, those it declares now.
func (r *DoctrineRepositories) set(uri string, entities []doctrineEntity) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, repository := range r.byFile[uri] {
		others := slices.DeleteFunc(r.byRepository[repository], func(e repositoryEntity) bool { return e.uri == uri })
		if len(others) == 0 {
			delete(r.byRepository, repository)
		} else {
			r.byRepository[repository] = others
		}
	}
	delete(r.byFile, uri)
	for _, entity := range entities {
		if entity.repository == "" {
			continue
		}
		if r.byFile == nil {
			r.byFile, r.byRepository = map[string][]string{}, map[string][]repositoryEntity{}
		}
		r.byFile[uri] = append(r.byFile[uri], entity.repository)
		r.byRepository[entity.repository] = append(r.byRepository[entity.repository], repositoryEntity{uri: uri, fqn: entity.fqn})
	}
}

// entitiesOf returns the entities that name the class repository, in the
// order AnalyzeDoctrineEntities reads them.
func (r *DoctrineRepositories) entitiesOf(repository string) []string {
	r.mu.Lock()
	entities := slices.Clone(r.byRepository[repository])
	r.mu.Unlock()
	slices.SortStableFunc(entities, func(a, b repositoryEntity) int { return strings.Compare(a.uri, b.uri) })
	fqns := make([]string, len(entities))
	for i, entity := range entities {
		fqns[i] = entity.fqn
	}
	return fqns
}

// injectFinders adds the finders of the repository classes declared in uri,
// from what the index has of their entities.
func (r *DoctrineRepositories) injectFinders(index *symbols.Index, uri string) {
	for _, sym := range index.GetFileSymbols(uri) {
		if sym.Kind != symbols.KindClass {
			continue
		}
		for _, entity := range r.entitiesOf(sym.FQN) {
			if index.Lookup(entity) != nil {
				injectRepositoryMagicMethods(index, sym.FQN, entity)
			}
		}
	}
}
