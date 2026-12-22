package container

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// ServiceArgument is the literal a services file builds a service with
// first, which says which plugins a views or migrate manager finds.
func TestServiceArgument(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "web/core/lib/Drupal.php", "<?php\nclass Drupal {}\n")
	writeProjectFile(t, root, "web/core/core.services.yml", `services:
  manager.inline:
    class: Manager
    arguments: [join, '@container.namespaces']
  manager.quoted:
    class: Manager
    arguments: [ 'filter' ] # the type
  manager.block:
    class: Manager
    arguments:
      # the type
      - process
      - '@container.namespaces'
  manager.late:
    class: Manager
    arguments:
      - '@container.namespaces'
      - late
  manager.alias: '@manager.inline'
  manager.service:
    class: Manager
    arguments: ['@container.namespaces', join]
  manager.parameter:
    class: Manager
    arguments: ['%type%']
  manager.empty:
    class: Manager
    arguments: []
  manager.named:
    class: Manager
    arguments:
      $type: named
    tags:
      - tagged
  manager.none:
    class: Manager
`)
	ca := NewContainerAnalyzer(symbols.NewIndex(), root, "drupal")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	for code, want := range map[string]string{
		`\Drupal::service('manager.inline')`:    "join",
		`\Drupal::service('manager.quoted')`:    "filter",
		`$container->get('manager.block')`:      "process",
		`\Drupal::service('manager.alias')`:     "join",
		`\Drupal::service('manager.late')`:      "",
		`\Drupal::service('manager.service')`:   "",
		`\Drupal::service('manager.parameter')`: "",
		`\Drupal::service('manager.empty')`:     "",
		`\Drupal::service('manager.named')`:     "",
		`\Drupal::service('manager.none')`:      "",
		`\Drupal::service('manager.missing')`:   "",
		`\Drupal::service($id)`:                 "",
		`\Drupal::service()`:                    "",
		`$this->manager`:                        "",
	} {
		src := "<?php\n" + code + ";\n"
		tree := parser.ParseTree(src, token.Latest)
		expr := tree.Stmts[len(tree.Stmts)-1].(*ast.ExprStmt).Expr
		if got := ca.ServiceArgument(src, expr); got != want {
			t.Errorf("%s = %q, want %q", code, got, want)
		}
		if got := (*ContainerAnalyzer)(nil).ServiceArgument(src, expr); got != "" {
			t.Errorf("without a container, %s = %q", code, got)
		}
	}
}
