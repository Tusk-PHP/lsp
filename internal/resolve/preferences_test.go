package resolve

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A member an interface doesn't declare is looked up on the classes the
// Preferences hook gives for it, in order; a class's own members aren't.
func TestPreferencesAnswerInterfaceMembers(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///a.php", `<?php
namespace App;
interface RequestInterface { public function getParam($k); }
class Plain implements RequestInterface { public function getParam($k) {} }
class Http implements RequestInterface { public function getParam($k) {} public function isAjax() {} }
class Base {}
class Child extends Base { public function only() {} }
`)
	e := NewEngine(idx)
	r := e.Resolver()
	if m := r.FindAccessedMember(`App\RequestInterface`, "isAjax", CallAccess); m != nil {
		t.Fatalf("isAjax() found without a hook: %v", m.FQN)
	}

	asked := 0
	e.Preferences = func(fqn string) []string {
		asked++
		switch fqn {
		case `App\RequestInterface`:
			return []string{`App\Plain`, `App\Http`}
		case `App\Base`:
			return []string{`App\Child`}
		}
		return nil
	}
	r = e.Resolver()
	if m := r.FindAccessedMember(`App\RequestInterface`, "isAjax", CallAccess); m == nil || m.FQN != `App\Http::isAjax` {
		t.Errorf("isAjax() = %v, want Http's", m)
	}
	if m := r.FindAccessedMember(`App\RequestInterface`, "getParam", CallAccess); m == nil || m.FQN != `App\RequestInterface::getParam` {
		t.Errorf("getParam() = %v, want the interface's own", m)
	}
	if m := r.FindAccessedMember(`App\RequestInterface`, "missing", CallAccess); m != nil {
		t.Errorf("missing() = %v on no preferred class", m.FQN)
	}
	if m := r.FindAccessedMember(`App\Base`, "only", CallAccess); m != nil {
		t.Errorf("a class took a member from its preference: %v", m.FQN)
	}
	if m := r.FindAccessedMember(`App\Unknown`, "x", CallAccess); m != nil {
		t.Errorf("an unknown class answered: %v", m.FQN)
	}
	if asked != 2 {
		t.Errorf("the hook was asked %d times, want only for the interface's two misses", asked)
	}
}
