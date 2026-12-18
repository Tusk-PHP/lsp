package completion

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// itemsAtMarker completes at the | in src, which is removed first.
func itemsAtMarker(p *Provider, uri, src string) []protocol.CompletionItem {
	before, after, _ := strings.Cut(src, "|")
	line := strings.Count(before, "\n")
	col := len(before) - strings.LastIndexByte(before, '\n') - 1
	return p.GetCompletions(uri, before+after, protocol.Position{Line: line, Character: col})
}

func itemsByLabel(items []protocol.CompletionItem) map[string]protocol.CompletionItem {
	out := make(map[string]protocol.CompletionItem, len(items))
	for _, it := range items {
		out[it.Label] = it
	}
	return out
}

func TestSymfonyRouteNameCompletion(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///project/src/Controller/BlogController.php", `<?php
namespace App\Controller;

use Symfony\Component\Routing\Attribute\Route;

class BlogController
{
    #[Route('/blog', name: 'blog_index')]
    public function index() {}

    #[Route('/blog/{slug}', name: 'blog_show')]
    public function show(string $slug) {}

    #[Route('/admin', name: 'admin_dashboard')]
    public function admin() {}
}
`)
	p := NewProvider(idx, container.NewContainerAnalyzer(idx, "/project", "symfony"), "symfony")
	const uri = "file:///project/src/Controller/Other.php"

	t.Run("single quotes filter by prefix, case-insensitively", func(t *testing.T) {
		items := itemsByLabel(itemsAtMarker(p, uri, "<?php\nfunction f($c) {\n    $c->generateUrl('BLOG_|\n}\n"))
		if len(items) != 2 {
			t.Fatalf("generateUrl('BLOG_ offered %v", items)
		}
		show, ok := items["blog_show"]
		if !ok {
			t.Fatalf("missing blog_show in %v", items)
		}
		if show.Detail != "/blog/{slug}" || show.InsertText != "blog_show" || show.Kind != protocol.CompletionItemKindValue || show.SortText != "0blog_show" {
			t.Errorf("blog_show item = %+v", show)
		}
		if _, ok := items["admin_dashboard"]; ok {
			t.Error("admin_dashboard does not start with blog_")
		}
	})

	t.Run("no quote yet inserts the quoted name", func(t *testing.T) {
		items := itemsByLabel(itemsAtMarker(p, uri, "<?php\nfunction f($c) {\n    $c->redirectToRoute(|\n}\n"))
		if len(items) != 3 {
			t.Fatalf("redirectToRoute( offered %v", items)
		}
		if got := items["admin_dashboard"].InsertText; got != "'admin_dashboard'" {
			t.Errorf("InsertText = %q, want 'admin_dashboard'", got)
		}
	})

	t.Run("double quotes", func(t *testing.T) {
		items := itemsByLabel(itemsAtMarker(p, uri, "<?php\nfunction f($router) {\n    $router->generate(\"adm|\n}\n"))
		if len(items) != 1 || items["admin_dashboard"].InsertText != "admin_dashboard" {
			t.Errorf("generate(\"adm offered %v", items)
		}
	})

	t.Run("not in another framework", func(t *testing.T) {
		plain := NewProvider(idx, nil, "")
		for _, it := range itemsAtMarker(plain, uri, "<?php\nfunction f($c) {\n    $c->generateUrl('blog_|\n}\n") {
			if strings.HasPrefix(it.Label, "blog_") {
				t.Errorf("route %s offered outside Symfony", it.Label)
			}
		}
	})
}

func TestSymfonyRouteNameDetailFallsBackToTheFile(t *testing.T) {
	idx := symbols.NewIndex()
	const controller = "file:///project/src/Controller/HookController.php"
	idx.IndexFile(controller, `<?php
namespace App\Controller;

use Symfony\Component\Routing\Attribute\Route;

class HookController
{
    #[Route(name: 'hook_receive')]
    public function receive() {}
}
`)
	routes := frameworksymfony.DiscoverRoutes(idx, nil)
	if len(routes) != 1 || routes[0].Path != "" {
		t.Fatalf("expected one route without a path from the fixture, got %+v", routes)
	}
	p := NewProvider(idx, nil, "symfony")
	items := itemsByLabel(itemsAtMarker(p, "file:///project/src/x.php", "<?php\n$c->generateUrl('hook|');\n"))
	if got := items["hook_receive"].Detail; got != routes[0].URI || got == "" {
		t.Errorf("detail of a route with no path = %q, want its file %q", got, routes[0].URI)
	}
}

func TestSymfonyCommandNameCompletionInDoubleQuotes(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/Application.php", `<?php
namespace Symfony\Component\Console;
class Application { public function find(string $name) {} }
`)
	p := NewProvider(idx, container.NewContainerAnalyzer(idx, "/project", "symfony"), "symfony")
	commands := frameworksymfony.NewCommandIndex(func(string) phpparser.GrammarRange { return phpparser.OnlyGrammar(token.Latest) })
	commands.UpdateFile("file:///project/src/Command/SyncCommand.php", "<?php\nuse Symfony\\Component\\Console\\Attribute\\AsCommand;\n#[AsCommand(name: 'app:sync', description: 'Sync things')]\nclass SyncCommand {}\n")
	commands.UpdateFile("file:///project/src/Command/OtherCommand.php", "<?php\nnamespace App\\Command;\nuse Symfony\\Component\\Console\\Attribute\\AsCommand;\n#[AsCommand(name: 'other:thing')]\nclass OtherCommand {}\n")
	p.SetSymfonyCommands(commands)

	src := "<?php\nuse Symfony\\Component\\Console\\Application;\nfunction run(Application $application) {\n    $application->find(\"OTH|\n}\n"
	items := itemsAtMarker(p, "file:///project/src/run.php", src)
	if len(items) != 1 {
		t.Fatalf("find(\"OTH offered %+v", items)
	}
	if it := items[0]; it.Label != "other:thing" || it.InsertText != "other:thing" || it.Detail != `App\Command\OtherCommand` {
		t.Errorf("item = %+v, want other:thing detailed by its class", it)
	}
}
