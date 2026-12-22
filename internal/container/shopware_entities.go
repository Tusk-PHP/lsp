package container

import (
	"github.com/Tusk-PHP/lsp/internal/framework/shopware"
	"github.com/Tusk-PHP/parser/token"
)

// Shopware's DAL registers <entity>.repository for every entity at compile
// time, as an EntityRepository of the entity's collection. These bindings
// come from the entity definitions the index holds (framework/shopware), not
// from service configuration, so they're looked up beside the configured
// bindings rather than built into them: the definitions change with the
// index, the configuration with its files.

// ScanShopwareEntities reads the entity definitions in everything indexed.
// It reads the index only, so it runs once indexing is done.
func (ca *ContainerAnalyzer) ScanShopwareEntities() {
	if ca == nil || ca.entities == nil {
		return
	}
	ca.entities.ReplaceWith(shopware.DiscoverEntities(ca.index))
}

// UpdateShopwareEntities reads the entities uri defines again after it was
// re-indexed or removed.
func (ca *ContainerAnalyzer) UpdateShopwareEntities(uri string) {
	if ca == nil || ca.entities == nil {
		return
	}
	ca.entities.UpdateFile(ca.index, uri)
}

// ShopwareEntities are the DAL entities of a Shopware project, with their
// fields; nil in any other.
func (ca *ContainerAnalyzer) ShopwareEntities() *shopware.Entities {
	if ca == nil {
		return nil
	}
	return ca.entities
}

// entityBinding is the binding of the repository service id when it is an
// entity's: EntityRepository of the entity's collection, defined where the
// entity is. The caller checks the project is a Shopware one.
func (ca *ContainerAnalyzer) entityBinding(id string) *ServiceBinding {
	name, ok := shopware.EntityOfRepository(id)
	if !ok {
		return nil
	}
	e, ok := ca.entities.Lookup(name)
	if !ok {
		return nil
	}
	return repositoryBinding(e)
}

func repositoryBinding(e shopware.Entity) *ServiceBinding {
	return &ServiceBinding{
		Abstract:      e.RepositoryID(),
		Concrete:      shopware.EntityRepositoryClass,
		Singleton:     true,
		DefinitionURI: e.URI,
		Definition:    e.Range,
		TypeArgs:      []string{e.CollectionType()},
	}
}

// withEntity gives binding, found for name, the entity's repository type
// when it is an entity's repository that configuration defines without
// saying more than the DAL does (a plain EntityRepository, or only the id),
// or that nothing configures. An alias of such a repository is the
// repository too.
func (ca *ContainerAnalyzer) withEntity(name string, binding *ServiceBinding) *ServiceBinding {
	if ca.entities == nil {
		return binding
	}
	id := name
	if binding != nil {
		switch {
		case binding.Alias != "" && ca.view.Load().bindings[binding.Alias] == nil:
			id = binding.Alias // the alias of a service only the DAL registers
		case !plainRepository(binding):
			return binding
		default:
			id = binding.Abstract // where name's aliases lead
		}
	}
	if b := ca.entityBinding(id); b != nil {
		return b
	}
	return binding
}

func plainRepository(b *ServiceBinding) bool {
	return len(b.TypeArgs) == 0 && (b.Concrete == b.Abstract || token.EqualFold(b.Concrete, shopware.EntityRepositoryClass))
}

// addEntityBindings adds the entities' repositories to bindings, a copy the
// caller owns.
func (ca *ContainerAnalyzer) addEntityBindings(bindings map[string]*ServiceBinding) {
	if ca.entities == nil {
		return
	}
	for _, e := range ca.entities.All() {
		id := e.RepositoryID()
		if b, ok := bindings[id]; ok && !plainRepository(b) {
			continue
		}
		bindings[id] = repositoryBinding(e)
	}
}
