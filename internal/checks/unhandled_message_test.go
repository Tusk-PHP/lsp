package checks

import (
	"strings"
	"testing"

	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

type fakeMessengerConfig struct {
	tags     []frameworksymfony.ConfiguredHandler
	cfg      frameworksymfony.MessengerConfig
	analyzed bool
}

func (f fakeMessengerConfig) MessageHandlerTags() ([]frameworksymfony.ConfiguredHandler, frameworksymfony.MessengerConfig) {
	return f.tags, f.cfg
}

func (f fakeMessengerConfig) Analyzed() bool { return f.analyzed }

const messengerFixture = `<?php
namespace Symfony\Component\Messenger {
    interface MessageBusInterface { public function dispatch(object $message, array $stamps = []); }
    final class Envelope {}
}
namespace Symfony\Component\Messenger\Attribute {
    final class AsMessageHandler {}
    final class AsMessage {}
}
namespace App\Message {
    interface Notification {}
    final class Handled {}
    final class Unhandled {}
    final class Notified implements Notification {}
    final class Configured {}
    #[\Symfony\Component\Messenger\Attribute\AsMessage('async')]
    final class Routed {}
}
namespace App\Handler {
    use App\Message\{Handled, Notification};
    use Symfony\Component\Messenger\Attribute\AsMessageHandler;
    #[AsMessageHandler]
    final class HandledHandler { public function __invoke(Handled $m): void {} }
    #[AsMessageHandler]
    final class NotificationHandler { public function __invoke(Notification $m): void {} }
    EXTRA
}
`

func unhandledFindings(t *testing.T, extra string, config fakeMessengerConfig, body string) string {
	t.Helper()
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/fixture.php", strings.Replace(messengerFixture, "EXTRA", extra, 1))
	src := "<?php\nnamespace App\\Controller;\n\nuse App\\Message\\{Handled, Unhandled, Notified, Configured, Routed};\nuse Symfony\\Component\\Messenger\\MessageBusInterface;\n\nfunction send(MessageBusInterface $bus, $other)\n{\n    " + body + "\n}\n"
	r := &UnhandledMessageRule{
		Handlers: frameworksymfony.DiscoverMessageHandlers(idx),
		Config:   config,
		TypeResolver: func(file *parser.FileNode, e ast.Expr) string {
			if e != nil && e.Bounds().Text(src) == "$bus" {
				return `\Symfony\Component\Messenger\MessageBusInterface`
			}
			return ""
		},
	}
	lines := strings.Split(src, "\n")
	var out []string
	for _, f := range r.Check(parser.ParseFile(src, token.Latest), src, idx) {
		if f.Code != rule.UnhandledMessage || f.Severity != rule.SeverityWarning {
			t.Errorf("finding %+v", f)
		}
		out = append(out, lines[f.StartLine][f.StartCol:f.EndCol]+": "+f.Message)
	}
	return strings.Join(out, "; ")
}

func TestUnhandledMessage(t *testing.T) {
	ready := fakeMessengerConfig{analyzed: true}
	const unhandled = "Unhandled: No Messenger handler takes `App\\Message\\Unhandled`"
	for name, tc := range map[string]struct {
		extra  string
		config fakeMessengerConfig
		body   string
		want   string
	}{
		"no handler":            {"", ready, `$bus->dispatch(new Unhandled());`, unhandled},
		"stamps":                {"", ready, `$bus->dispatch(new Unhandled(), []);`, unhandled},
		"handled":               {"", ready, `$bus->dispatch(new Handled());`, ""},
		"interface handler":     {"", ready, `$bus->dispatch(new Notified());`, ""},
		"not a bus":             {"", ready, `$other->dispatch(new Unhandled());`, ""},
		"envelope":              {"", ready, `$bus->dispatch(new \Symfony\Component\Messenger\Envelope());`, ""},
		"variable message":      {"", ready, `$m = new Unhandled(); $bus->dispatch($m);`, ""},
		"unknown class":         {"", ready, `$bus->dispatch(new Missing());`, ""},
		"AsMessage routing":     {"", ready, `$bus->dispatch(new Routed());`, ""},
		"before config is read": {"", fakeMessengerConfig{}, `$bus->dispatch(new Unhandled());`, ""},
		"configured handler": {"", fakeMessengerConfig{analyzed: true, tags: []frameworksymfony.ConfiguredHandler{
			{Class: `App\Handler\Elsewhere`, Handles: `App\Message\Unhandled`},
		}}, `$bus->dispatch(new Unhandled());`, ""},
		"configured handler by parameter": {
			"final class ConfiguredHandler { public function __invoke(\\App\\Message\\Configured $m): void {} }",
			fakeMessengerConfig{analyzed: true, tags: []frameworksymfony.ConfiguredHandler{{Class: `App\Handler\ConfiguredHandler`}}},
			`$bus->dispatch(new Configured()); $bus->dispatch(new Unhandled());`, unhandled},
		"unknown configured handler": {"", fakeMessengerConfig{analyzed: true, tags: []frameworksymfony.ConfiguredHandler{{Unknown: true}}},
			`$bus->dispatch(new Unhandled());`, ""},
		"configured class not indexed": {"", fakeMessengerConfig{analyzed: true, tags: []frameworksymfony.ConfiguredHandler{{Class: `Vendor\Missing`}}},
			`$bus->dispatch(new Unhandled());`, ""},
		"untyped handler":   {"#[AsMessageHandler] final class Any { public function __invoke($m): void {} }", ready, `$bus->dispatch(new Unhandled());`, ""},
		"object handler":    {"#[AsMessageHandler] final class Any { public function __invoke(object $m): void {} }", ready, `$bus->dispatch(new Unhandled());`, ""},
		"short handles":     {"#[AsMessageHandler(handles: Unhandled::class)] final class Any { public function __invoke($m): void {} }", ready, `$bus->dispatch(new Unhandled());`, ""},
		"inherited handler": {"abstract class Base { #[AsMessageHandler] public function on(\\App\\Message\\Handled $m): void {} }", ready, `$bus->dispatch(new Unhandled());`, ""},
		"allow_no_handlers": {"", fakeMessengerConfig{analyzed: true, cfg: frameworksymfony.MessengerConfig{AllowNoHandlers: true}}, `$bus->dispatch(new Unhandled());`, ""},
		"routed":            {"", fakeMessengerConfig{analyzed: true, cfg: frameworksymfony.MessengerConfig{Routed: map[string]bool{symbols.FoldName(`App\Message\Unhandled`): true}}}, `$bus->dispatch(new Unhandled());`, ""},
		"routes all":        {"", fakeMessengerConfig{analyzed: true, cfg: frameworksymfony.MessengerConfig{RoutesAll: true}}, `$bus->dispatch(new Unhandled());`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := unhandledFindings(t, tc.extra, tc.config, tc.body); got != tc.want {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestReadMessengerConfig(t *testing.T) {
	cfg, ok := frameworksymfony.ReadMessengerConfig(`<?php
use App\Message\Async;
return static function (FrameworkConfig $framework): void {
    $framework->messenger()->routing(Async::class)->senders(['async']);
    $framework->messenger()->routing('App\\Message\\Other')->senders(['async']);
};
`)
	if !ok || cfg.AllowNoHandlers || cfg.RoutesAll || !cfg.MayRoute(`App\Message\Async`) || !cfg.MayRoute(`App\Message\Other`) || cfg.MayRoute(`App\Message\Sync`) {
		t.Errorf("PHP routing: got %+v, %v", cfg, ok)
	}
	if cfg, _ := frameworksymfony.ReadMessengerConfig("framework:\n    messenger:\n        routing:\n            '*': async\n"); !cfg.RoutesAll {
		t.Errorf("'*' routing: got %+v", cfg)
	}
	if _, ok := frameworksymfony.ReadMessengerConfig("framework:\n    messenger:\n        transports:\n            sync: 'sync://'\n"); ok {
		t.Error("no routing and no allow_no_handlers read as Messenger config")
	}
}
