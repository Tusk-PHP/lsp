package container

import (
	"slices"
	"strings"
	"testing"

	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func describeHandlers(handlers []frameworksymfony.ConfiguredHandler) []string {
	var out []string
	for _, h := range handlers {
		if h.Unknown {
			out = append(out, "unknown")
			continue
		}
		out = append(out, h.Class+"|"+h.Method+"|"+h.Handles)
	}
	slices.Sort(out)
	return out
}

func TestMessageHandlerTagsFromConfig(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, ".env", "APP_ENV=dev\n")
	writeProjectFile(t, root, "config/services.yaml", `services:
    App\Handler\YamlHandler:
        tags: [messenger.message_handler]
    app.inline:
        class: App\Handler\InlineHandler
        tags:
            - { name: messenger.message_handler, handles: App\Message\Ping, method: onPing }
    app.other:
        class: App\Handler\Other
        tags: [kernel.event_listener]
`)
	writeProjectFile(t, root, "config/services.php", `<?php
use App\Handler\BaseHandler;
use App\Message\Pong;
return static function ($container): void {
    $services = $container->services();
    $services->set('app.base', BaseHandler::class)->abstract();
    $services->set('app.child')->parent('app.base')->args([1])
        ->tag('messenger.message_handler', ['bus' => 'command.bus', 'handles' => Pong::class]);
    $services->set(\App\Handler\PhpHandler::class)->tag('messenger.message_handler');
    $services->set('app.messenger.message_handler', \App\Handler\IdHandler::class)->args([])->tag('messenger.message_handler');
};
`)
	ca := NewContainerAnalyzer(symbols.NewIndex(), root, "symfony")
	if ca.Analyzed() {
		t.Error("analyzed before Analyze")
	}
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	if !ca.Analyzed() {
		t.Error("not analyzed after Analyze")
	}
	tags, cfg := ca.MessageHandlerTags()
	want := []string{
		`App\Handler\BaseHandler||App\Message\Pong`,
		`App\Handler\IdHandler||`,
		`App\Handler\InlineHandler|onPing|App\Message\Ping`,
		`App\Handler\PhpHandler||`,
		`App\Handler\YamlHandler||`,
	}
	if got := describeHandlers(tags); !slices.Equal(got, want) {
		t.Errorf("tags:\n got %q\nwant %q", got, want)
	}
	if tags[0].URI == "" {
		t.Error("a tag has no location")
	}
	if cfg.AllowNoHandlers || cfg.RoutesAll || len(cfg.Routed) != 0 {
		t.Errorf("no Messenger config, got %+v", cfg)
	}

	packages := writeProjectFile(t, root, "config/packages/messenger.yaml", `framework:
    messenger:
        buses:
            event.bus:
                default_middleware: allow_no_handlers
        routing:
            'App\Message\Async': async
`)
	if err := ca.Update(packages); err != nil {
		t.Fatal(err)
	}
	_, cfg = ca.MessageHandlerTags()
	if !cfg.AllowNoHandlers || !cfg.MayRoute(`App\Message\Async`) || cfg.MayRoute(`App\Message\Ping`) {
		t.Errorf("config/packages/messenger.yaml: got %+v", cfg)
	}
}

func TestMessageHandlerTagsItCantRead(t *testing.T) {
	for name, file := range map[string]string{
		"instanceof yaml": `services:
    _instanceof:
        App\Handler\HandlerInterface:
            tags: [messenger.message_handler]
`,
		"multi-line yaml tag": `services:
    App\Handler\Multi:
        tags:
            - name: messenger.message_handler
              handles: App\Message\Ping
`,
		"prototype yaml": `services:
    App\Handler\:
        resource: '../src/Handler/'
        tags: [messenger.message_handler]
`,
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeProjectFile(t, root, "config/services.yaml", file)
			ca := NewContainerAnalyzer(symbols.NewIndex(), root, "symfony")
			ca.Analyze()
			tags, _ := ca.MessageHandlerTags()
			if got := describeHandlers(tags); !slices.Contains(got, "unknown") {
				t.Errorf("got %q, want an unknown handler", got)
			}
		})
	}
	root := t.TempDir()
	writeProjectFile(t, root, "config/services.php", `<?php
return static function ($container): void {
    $container->services()->instanceof(\App\HandlerInterface::class)->tag('messenger.message_handler');
};
`)
	writeProjectFile(t, root, "src/Kernel.php", `<?php
namespace App;
class Kernel {
    protected function build($container): void {
        $container->registerForAutoconfiguration(Handles::class)->addTag('messenger.message_handler');
    }
}
`)
	ca := NewContainerAnalyzer(symbols.NewIndex(), root, "symfony")
	ca.Analyze()
	tags, _ := ca.MessageHandlerTags()
	if got := describeHandlers(tags); len(got) != 2 || strings.Join(got, ",") != "unknown,unknown" {
		t.Errorf("instanceof() and a tag added in code: got %q", got)
	}
}
