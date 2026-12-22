package symfony

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func handlerNames(handlers []MessageHandler) string {
	var out []string
	for _, h := range handlers {
		out = append(out, h.Class+"::"+h.Method)
	}
	return strings.Join(out, " ")
}

func TestMessageHandlers(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/messenger.php", `<?php
namespace Symfony\Component\Messenger\Handler;
interface MessageHandlerInterface {}
`)
	idx.IndexFile("file:///src/Message.php", `<?php
namespace App\Message;
interface AsyncMessage {}
abstract class BaseMessage implements AsyncMessage {}
final class SendEmail extends BaseMessage {}
final class Ping {}
final class Pong {}
final class Unhandled {}
`)
	idx.IndexFile("file:///src/Handler.php", `<?php
namespace App\Handler;
use App\Message\{AsyncMessage, Ping, Pong, SendEmail};
use Symfony\Component\Messenger\Attribute\AsMessageHandler;
use Symfony\Component\Messenger\Handler\MessageHandlerInterface;

#[AsMessageHandler]
final class SendEmailHandler {
    public function __invoke(SendEmail $message): void {}
}

#[AsMessageHandler(method: 'handle')]
final class AsyncHandler {
    public function __invoke(Ping $ignored): void {}
    public function handle(AsyncMessage $message): void {}
}

final class PingPongHandler {
    #[AsMessageHandler]
    public function onPing(Ping $ping): void {}
    #[AsMessageHandler(handles: \App\Message\Pong::class)]
    public function onPong($pong): void {}
    #[AsMessageHandler(handles: Unhandled::class)]
    public function unresolved($x): void {}
    public function notAHandler(Unhandled $u): void {}
}

final class LegacyHandler implements MessageHandlerInterface {
    public function __invoke(Ping|Pong $message): void {}
}

#[AsMessageHandler]
abstract class AbstractHandler {
    public function __invoke(Unhandled $message): void {}
}
`)
	h := DiscoverMessageHandlers(idx)
	for message, want := range map[string]string{
		`App\Message\SendEmail`: `App\Handler\SendEmailHandler::__invoke App\Handler\AsyncHandler::handle`,
		`App\Message\Ping`:      `App\Handler\LegacyHandler::__invoke App\Handler\PingPongHandler::onPing`,
		`\App\Message\Pong`:     `App\Handler\LegacyHandler::__invoke App\Handler\PingPongHandler::onPong`,
		`App\Message\Unhandled`: ``,
	} {
		if got := handlerNames(h.For(idx, message, nil)); got != want {
			t.Errorf("%s:\n got %s\nwant %s", message, got, want)
		}
	}
	if got := h.For(idx, `App\Message\Ping`, nil); len(got) == 0 || got[0].URI != "file:///src/Handler.php" || got[0].Range.Start.Line == 0 {
		t.Errorf("a handler's location: %+v", got)
	}

	idx.IndexFile("file:///src/Handler.php", `<?php
namespace App\Handler;
use Symfony\Component\Messenger\Attribute\AsMessageHandler;
#[AsMessageHandler]
final class UnhandledHandler {
    public function __invoke(\App\Message\Unhandled $message): void {}
}
`)
	h.UpdateFile(idx, "file:///src/Handler.php")
	if got := handlerNames(h.For(idx, `App\Message\Unhandled`, nil)); got != `App\Handler\UnhandledHandler::__invoke` {
		t.Errorf("after the file changed: %s", got)
	}
	if got := h.For(idx, `App\Message\Ping`, nil); len(got) != 0 {
		t.Errorf("the file's old handlers are still known: %s", handlerNames(got))
	}
	idx.RemoveFile("file:///src/Handler.php")
	h.UpdateFile(idx, "file:///src/Handler.php")
	if got := h.For(idx, `App\Message\Unhandled`, nil); len(got) != 0 {
		t.Errorf("a removed file's handlers are still known: %s", handlerNames(got))
	}
}

func TestMessageHandlersInheritedAndRepeated(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///src/Base.php", `<?php
namespace App\Handler;
abstract class Base implements \Symfony\Component\Messenger\Handler\MessageHandlerInterface {}
`)
	idx.IndexFile("file:///src/Child.php", `<?php
namespace App\Handler;
final class Child extends Base {
    public function __invoke(\App\Message\Foo $message): void {}
}
`)
	idx.IndexFile("file:///src/Both.php", `<?php
namespace App\Handler;
use Symfony\Component\Messenger\Attribute\AsMessageHandler;
#[AsMessageHandler(handles: \App\Message\Foo::class, method: 'a')]
#[AsMessageHandler(handles: \App\Message\Bar::class, method: 'b')]
final class Both {
    public function a($m): void {}
    public function b($m): void {}
}
`)
	h := DiscoverMessageHandlers(idx)
	if got := handlerNames(h.For(idx, `App\Message\Foo`, nil)); got != `App\Handler\Both::a App\Handler\Child::__invoke` {
		t.Errorf("Foo: %s", got)
	}
	if got := handlerNames(h.For(idx, `App\Message\Bar`, nil)); got != `App\Handler\Both::b` {
		t.Errorf("Bar: %s", got)
	}

	// Editing one file keeps the other files' handlers of the same message.
	idx.IndexFile("file:///src/Both.php", "<?php\nnamespace App\\Handler;\nfinal class Both {}\n")
	h.UpdateFile(idx, "file:///src/Both.php")
	if got := handlerNames(h.For(idx, `App\Message\Foo`, nil)); got != `App\Handler\Child::__invoke` {
		t.Errorf("Foo after the edit: %s", got)
	}
	if got := h.For(idx, `App\Message\Bar`, nil); len(got) != 0 {
		t.Errorf("Bar after the edit: %s", handlerNames(got))
	}
}

func TestMessageHandlersScanKeepsFilesUpdatedMeanwhile(t *testing.T) {
	handler := func(message string) string {
		return "<?php\nnamespace App\\Handler;\nuse Symfony\\Component\\Messenger\\Attribute\\AsMessageHandler;\n#[AsMessageHandler]\nclass Handler {\n    public function __invoke(\\App\\Message\\" + message + " $m): void {}\n}\n"
	}
	idx := symbols.NewIndex()
	idx.IndexFile("file:///src/Message.php", "<?php\nnamespace App\\Message;\nclass Old {}\nclass Renamed {}\nclass Gone {}\n")
	const edited, removed = "file:///src/Edited.php", "file:///src/Removed.php"
	idx.IndexFile(edited, handler("Old"))
	idx.IndexFile(removed, handler("Gone"))
	h := NewMessageHandlers()
	scan := h.scans.Begin(&h.mu)
	found := DiscoverMessageHandlers(idx)
	idx.IndexFile(edited, handler("Renamed"))
	h.UpdateFile(idx, edited)
	idx.RemoveFile(removed)
	h.UpdateFile(idx, removed)
	h.finishScan(scan, found, idx)
	for message, want := range map[string]bool{"Old": true, "Renamed": false, "Gone": true} {
		if got := h.Unhandled(idx, `App\Message\`+message, nil, MessengerConfig{}); got != want {
			t.Errorf("%s unhandled = %v, want %v", message, got, want)
		}
	}
}
