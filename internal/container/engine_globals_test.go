package container

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// An engine for a WordPress project types WordPress's globals; one for
// another framework, or with no container, doesn't.
func TestNewEngineSetsGlobalTypeForWordPress(t *testing.T) {
	idx := symbols.NewIndex()
	wp := NewEngine(idx, NewContainerAnalyzer(idx, t.TempDir(), "wordpress"))
	if wp.GlobalType == nil || wp.GlobalType("$wpdb") != `\wpdb` {
		t.Error("a WordPress engine doesn't type $wpdb")
	}
	if NewEngine(idx, NewContainerAnalyzer(idx, t.TempDir(), "laravel")).GlobalType != nil {
		t.Error("a Laravel engine types WordPress globals")
	}
	if NewEngine(idx, nil).GlobalType != nil {
		t.Error("an engine with no container types WordPress globals")
	}
}

// The template hook a WordPress workspace sets reaches the engines made
// after it, and only WordPress's.
func TestNewEngineSetsTemplateVarForWordPress(t *testing.T) {
	idx := symbols.NewIndex()
	hook := func(*resolve.Resolver, string, string) resolve.ResolvedType {
		return resolve.ResolvedType{FQN: "Order"}
	}
	wp := NewContainerAnalyzer(idx, t.TempDir(), "wordpress")
	if NewEngine(idx, wp).TemplateVar != nil {
		t.Error("an engine has a template hook before one is set")
	}
	wp.SetTemplateVar(hook)
	if e := NewEngine(idx, wp); e.TemplateVar == nil || e.TemplateVar(nil, "", "").FQN != "Order" {
		t.Error("a WordPress engine doesn't get the template hook")
	}
	laravel := NewContainerAnalyzer(idx, t.TempDir(), "laravel")
	laravel.SetTemplateVar(hook)
	if NewEngine(idx, laravel).TemplateVar != nil {
		t.Error("a Laravel engine gets the template hook")
	}
	(*ContainerAnalyzer)(nil).SetTemplateVar(hook)
}

// The hook types a WordPress workspace sets reach the engines made after
// them, and only WordPress's.
func TestNewEngineSetsHookTypesForWordPress(t *testing.T) {
	idx := symbols.NewIndex()
	for framework, want := range map[string]bool{"wordpress": true, "symfony": false} {
		ca := NewContainerAnalyzer(idx, t.TempDir(), framework)
		if e := NewEngine(idx, ca); e.CallbackParam != nil || e.ClosureParam != nil {
			t.Errorf("%s: an engine types hooks before they're set", framework)
		}
		ca.SetHookTypes(&wordpress.HookTypes{Hooks: wordpress.NewHooks(), Index: idx})
		if e := NewEngine(idx, ca); (e.CallbackParam != nil) != want || (e.ClosureParam != nil) != want {
			t.Errorf("%s: an engine types hooks: %v, want %v", framework, e.CallbackParam != nil, want)
		}
	}
}
