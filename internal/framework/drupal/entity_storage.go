package drupal

import (
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// EntityTypeManagerService is the service that gives entity types' storages
// and other handlers, and EntityTypeManagerInterface what it, or a service
// that decorates it, implements.
const (
	EntityTypeManagerService   = "entity_type.manager"
	EntityTypeManagerInterface = `Drupal\Core\Entity\EntityTypeManagerInterface`
)

const (
	entityStorageFQN  = `Drupal\Core\Entity\EntityStorageInterface`
	contentEntityType = "ContentEntityType"
	configEntityType  = "ConfigEntityType"
	entityAttributes  = `Drupal\Core\Entity\Attribute\`
)

// EntityStorage returns the storage class of the entity type id, and the
// class of the entities it holds. The storage is the one the entity type's
// handlers declare, or the default Drupal gives a content or a config entity
// type; when that can't be told, or its class isn't known, it is the
// interface every storage implements.
//
// A module can change either class while the site runs
// (hook_entity_type_alter()), and a bundle can have a class of its own. These
// normally extend the class they replace, so what is returned here still holds.
func (p *Plugins) EntityStorage(index *symbols.Index, id string) (storage, entity string, ok bool) {
	plugin, ok := p.Find(index, EntityTypes, id)
	if !ok {
		return "", "", false
	}
	handlers := p.handlersOf(index, plugin)
	storage, declared := handlers.byKeys["storage"]
	if !declared && !handlers.unreadable {
		storage = defaultStorage(index, plugin)
	}
	if index.Lookup(storage) == nil {
		storage = entityStorageFQN
	}
	return storage, plugin.Class, true
}

// defaultStorage is the storage Drupal gives an entity type that declares
// none, "" for one that is neither a content nor a config entity type.
func defaultStorage(index *symbols.Index, plugin Plugin) string {
	is := func(kind string) bool {
		if plugin.attribute == "" {
			return plugin.annotation == kind
		}
		return index.IsSubtypeOf(plugin.attribute, entityAttributes+kind)
	}
	switch {
	case is(contentEntityType):
		return `Drupal\Core\Entity\Sql\SqlContentEntityStorage`
	case is(configEntityType):
		return `Drupal\Core\Config\Entity\ConfigEntityStorage`
	}
	return ""
}

// StorageType types getStorage('<id>') called on an entity type manager: the
// entity type's storage, with the entity's class as its type argument, which
// StorageMappings reads. It reports false for any other call, and for an id
// that isn't a literal or names no known entity type.
func (p *Plugins) StorageType(r *resolve.Resolver, index *symbols.Index, src string, file *parser.FileNode, call ast.Expr) (resolve.ResolvedType, bool) {
	method, ok := call.(*ast.MethodCall)
	if p == nil || !ok || method.Args == nil || len(method.Args.Args) == 0 || !token.EqualFold(ast.MethodName(src, method), "getStorage") {
		return resolve.ResolvedType{}, false
	}
	arg := method.Args.Args[0]
	if arg.Name != nil && arg.Name.Bounds().Text(src) != "entity_type_id" {
		return resolve.ResolvedType{}, false
	}
	id, ok := ast.StringValue(arg.Value, src)
	if !ok {
		return resolve.ResolvedType{}, false
	}
	storage, entity, ok := p.EntityStorage(index, id)
	if !ok || !isEntityTypeManager(index, r.ReceiverNodeType(file, method.Object)) {
		return resolve.ResolvedType{}, false
	}
	return resolve.ResolvedType{FQN: storage, Params: []resolve.ResolvedType{{FQN: entity}}}, true
}

// isEntityTypeManager reports whether every class rt may be is an entity
// type manager.
func isEntityTypeManager(index *symbols.Index, rt resolve.ResolvedType) bool {
	parts := rt.Parts()
	for _, part := range parts {
		if !index.IsSubtypeOf(part.BaseFQN(), EntityTypeManagerInterface) {
			return false
		}
	}
	return len(parts) > 0
}

// StorageMappings are what the methods of a storage give for the entity
// class it is typed with (see StorageType). They are set on the interfaces
// core documents the methods on: a storage class that documents another type
// keeps its own.
func StorageMappings() map[string]symbols.TemplateMapping {
	const one, maybe, many = "TEntity", "?TEntity", "array<array-key, TEntity>"
	mapping := func(methods map[string]string) symbols.TemplateMapping {
		return symbols.TemplateMapping{Params: []string{"TEntity"}, Methods: methods}
	}
	return map[string]symbols.TemplateMapping{
		entityStorageFQN: mapping(map[string]string{
			"load": maybe, "loadUnchanged": maybe, "loadMultiple": many, "loadByProperties": many, "create": one,
		}),
		`Drupal\Core\Entity\RevisionableStorageInterface`: mapping(map[string]string{
			"loadRevision": maybe, "loadRevisionUnchanged": maybe, "loadMultipleRevisions": many, "createRevision": one,
		}),
		`Drupal\Core\Entity\TranslatableRevisionableStorageInterface`: mapping(map[string]string{"createRevision": one}),
		`Drupal\Core\Entity\TranslatableStorageInterface`:             mapping(map[string]string{"createTranslation": one}),
		`Drupal\Core\Entity\ContentEntityStorageInterface`:            mapping(map[string]string{"createWithSampleValues": one}),
		`Drupal\Core\Config\Entity\ConfigEntityStorageInterface`: mapping(map[string]string{
			"loadOverrideFree": maybe, "loadMultipleOverrideFree": many, "createFromStorageRecord": one, "updateFromStorageRecord": one,
		}),
	}
}
