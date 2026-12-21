package container

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A YAML service with a parent and no class of its own takes the class of
// its nearest ancestor that has one; its own class wins, and a parent cycle
// or a parent without a class gives none.
func TestSymfonyYAMLParentClass(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "config/services.yaml", `services:
    app.base_mailer:
        abstract: true
        class: App\Mail\Mailer
    app.mailer:
        parent: app.base_mailer
    app.grandchild:
        parent: app.mailer
    app.own_class:
        parent: app.base_mailer
        class: App\Mail\BulkMailer
    app.loop_a:
        parent: app.loop_b
    app.loop_b:
        parent: app.loop_a
    app.no_class:
        abstract: true
    app.orphan:
        parent: app.no_class
`)
	ca := NewContainerAnalyzer(symbols.NewIndex(), root, "symfony")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		"app.mailer":     `App\Mail\Mailer`,
		"app.grandchild": `App\Mail\Mailer`,
		"app.own_class":  `App\Mail\BulkMailer`,
		"app.loop_a":     "app.loop_a",
		"app.orphan":     "app.orphan",
	} {
		if got := concreteOf(ca, id); got != want {
			t.Errorf("%s = %q, want %q", id, got, want)
		}
	}
}
