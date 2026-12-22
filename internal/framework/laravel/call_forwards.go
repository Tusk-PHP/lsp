package laravel

import "github.com/Tusk-PHP/lsp/internal/symbols"

// CallForwards are the classes Laravel hands unknown calls on to another
// type, for symbols.Index.SetCallForwards. An Eloquent model forwards
// static and instance calls it doesn't define to a new query builder for
// itself (Model::__callStatic and __call), so Category::where() is
// Builder<Category>::where(), and the builder's own @mixin brings in the
// base query builder's methods.
func CallForwards() map[string][]string {
	return map[string][]string{
		EloquentModel: {`\` + EloquentBuilder + "<static>"},
	}
}

// ScopeConventions are how Eloquent's query builder finds its model's local
// scopes, for symbols.Index.SetScopeConventions: scopeActive($query) or a
// method with Laravel 12's #[Scope] is called as ->active() on a
// Builder<Model>, and as Model::active() through the call forward above.
// SoftDeletes registers withTrashed() and its siblings as macros of the
// builder. A relation hands both on to its query and gives itself back.
func ScopeConventions() map[string]symbols.ScopeConvention {
	conv := symbols.ScopeConvention{
		Prefix:      "scope",
		Attribute:   `Illuminate\Database\Eloquent\Attributes\Scope`,
		MacroTraits: []string{`Illuminate\Database\Eloquent\SoftDeletes`},
	}
	return map[string]symbols.ScopeConvention{EloquentBuilder: conv, EloquentRelation: conv}
}

// CollectionFactories is how Eloquent builds a model's collections, for
// symbols.Index.SetCollectionFactories: Model::newCollection() makes every
// Collection of that model, so a model that overrides it, or names its
// class with #[CollectedBy], gets its own collection class.
func CollectionFactories() map[string]string {
	return map[string]string{EloquentCollection: "newCollection"}
}
