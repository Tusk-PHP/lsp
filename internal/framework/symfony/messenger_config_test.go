package symfony

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestReadMessengerConfig(t *testing.T) {
	cfg, ok := ReadMessengerConfig(`<?php
use App\Message\Async;
return static function (FrameworkConfig $framework): void {
    $framework->messenger()->routing(Async::class)->senders(['async']);
    $framework->messenger()->routing('App\\Message\\Other')->senders(['async']);
};
`)
	if !ok || cfg.AllowNoHandlers || cfg.RoutesAll || !cfg.MayRoute(`App\Message\Async`) || !cfg.MayRoute(`App\Message\Other`) || cfg.MayRoute(`App\Message\Sync`) {
		t.Errorf("PHP routing: got %+v, %v", cfg, ok)
	}
	if cfg, _ := ReadMessengerConfig("framework:\n    messenger:\n        routing:\n            '*': async\n"); !cfg.RoutesAll {
		t.Errorf("'*' routing: got %+v", cfg)
	}
	if _, ok := ReadMessengerConfig("framework:\n    messenger:\n        transports:\n            sync: 'sync://'\n"); ok {
		t.Error("no routing and no allow_no_handlers read as Messenger config")
	}
}

func TestMessengerConfigMerge(t *testing.T) {
	var cfg MessengerConfig
	a, _ := ReadMessengerConfig("routing:\n    'App\\Message\\A': async\n")
	b, _ := ReadMessengerConfig("default_middleware: allow_no_handlers\n")
	cfg.Merge(a)
	cfg.Merge(b)
	if !cfg.AllowNoHandlers || !cfg.MayRoute(`App\Message\A`) || !cfg.MayRoute(`Other\A`) || cfg.MayRoute(`App\Message\B`) {
		t.Errorf("merged: %+v", cfg)
	}
}

func TestUnhandled(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///src/Message.php", `<?php
namespace App\Message;
interface Event {}
final class Handled {}
final class Unhandled {}
final class Configured {}
final class ByParameter {}
final class Child implements Event {}
#[\Symfony\Component\Messenger\Attribute\AsMessage('async')]
final class Routed {}
`)
	idx.IndexFile("file:///src/Handler.php", `<?php
namespace App\Handler;
use App\Message\{Handled, Event, ByParameter};
use Symfony\Component\Messenger\Attribute\AsMessageHandler;
#[AsMessageHandler(handles: '\App\Message\Handled')]
final class HandledHandler { public function __invoke($m): void {} }
#[AsMessageHandler]
final class EventHandler { public function __invoke(Event $e): void {} }
final class Tagged { public function onIt(ByParameter $m): void {} }
`)
	h := DiscoverMessageHandlers(idx)
	configured := []ConfiguredHandler{
		{Class: `App\Handler\Elsewhere`, Handles: `\App\Message\Configured`},
		{Class: `App\Handler\Tagged`, Method: "onIt"},
	}
	for message, want := range map[string]bool{
		`App\Message\Unhandled`:   true,
		`App\Message\Handled`:     false,
		`App\Message\Child`:       false,
		`App\Message\Configured`:  false,
		`App\Message\ByParameter`: false,
		`App\Message\Routed`:      false,
		`App\Message\Missing`:     false,
	} {
		if got := h.Unhandled(idx, message, configured, MessengerConfig{}); got != want {
			t.Errorf("%s: Unhandled = %v, want %v", message, got, want)
		}
	}
	quiet := map[string]struct {
		configured []ConfiguredHandler
		cfg        MessengerConfig
	}{
		"allow_no_handlers":      {nil, MessengerConfig{AllowNoHandlers: true}},
		"routes all":             {nil, MessengerConfig{RoutesAll: true}},
		"routed by short name":   {nil, MessengerConfig{Routed: map[string]bool{"unhandled": true}}},
		"unknown configured":     {[]ConfiguredHandler{{Unknown: true}}, MessengerConfig{}},
		"configured not indexed": {[]ConfiguredHandler{{Class: `Vendor\Missing`}}, MessengerConfig{}},
		"configured no method":   {[]ConfiguredHandler{{Class: `App\Handler\Tagged`, Method: "absent"}}, MessengerConfig{}},
	}
	for name, tc := range quiet {
		if h.Unhandled(idx, `App\Message\Unhandled`, tc.configured, tc.cfg) {
			t.Errorf("%s: reported", name)
		}
	}
	fresh := NewMessageHandlers()
	if fresh.Unhandled(idx, `App\Message\Unhandled`, nil, MessengerConfig{}) {
		t.Error("reported before the handlers were scanned")
	}
	if fresh.ReplaceWith(h); !fresh.Unhandled(idx, `App\Message\Unhandled`, nil, MessengerConfig{}) {
		t.Error("not reported once the scanned handlers replaced the empty ones")
	}

	idx.IndexFile("file:///src/Subscriber.php", `<?php
namespace App\Handler;
final class Subscriber implements \Symfony\Component\Messenger\Handler\MessageSubscriberInterface {}
`)
	h.UpdateFile(idx, "file:///src/Subscriber.php")
	if h.Unhandled(idx, `App\Message\Unhandled`, nil, MessengerConfig{}) {
		t.Error("reported with a message subscriber, whose messages can't be read")
	}
	idx.RemoveFile("file:///src/Subscriber.php")
	h.UpdateFile(idx, "file:///src/Subscriber.php")
	if !h.Unhandled(idx, `App\Message\Unhandled`, nil, MessengerConfig{}) {
		t.Error("not reported once the message subscriber was removed")
	}
}

func TestUnhandledSeesInheritedAndRepeatedHandlers(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///src/Message.php", `<?php
namespace App\Message;
final class Inherited {}
final class First {}
final class Second {}
final class Unhandled {}
final class FromVendorParent extends \Vendor\Bundle\Message {}
`)
	idx.IndexFile("file:///src/Handler.php", `<?php
namespace App\Handler;
use Symfony\Component\Messenger\Attribute\AsMessageHandler;
abstract class Base implements \Symfony\Component\Messenger\Handler\MessageHandlerInterface {}
final class InheritedHandler extends Base { public function __invoke(\App\Message\Inherited $m): void {} }
#[AsMessageHandler(handles: \App\Message\First::class, method: 'a')]
#[AsMessageHandler(handles: \App\Message\Second::class, method: 'b')]
final class Both { public function a($m): void {} public function b($m): void {} }
`)
	idx.IndexFileWithSource("file:///vendor/bundle/Message.php", "<?php\nnamespace Vendor\\Bundle;\nclass Message {}\nfinal class Update {}\n", symbols.SourceVendor)
	h := DiscoverMessageHandlers(idx)
	for message, want := range map[string]bool{
		`App\Message\Inherited`:        false,
		`App\Message\First`:            false,
		`App\Message\Second`:           false,
		`App\Message\Unhandled`:        true,
		`Vendor\Bundle\Update`:         false,
		`App\Message\FromVendorParent`: false,
	} {
		if got := h.Unhandled(idx, message, nil, MessengerConfig{}); got != want {
			t.Errorf("%s: Unhandled = %v, want %v", message, got, want)
		}
	}
}
