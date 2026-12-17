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
		if got := handlerNames(h.For(idx, message)); got != want {
			t.Errorf("%s:\n got %s\nwant %s", message, got, want)
		}
	}
	if got := h.For(idx, `App\Message\Ping`); len(got) == 0 || got[0].URI != "file:///src/Handler.php" || got[0].Range.Start.Line == 0 {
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
	if got := handlerNames(h.For(idx, `App\Message\Unhandled`)); got != `App\Handler\UnhandledHandler::__invoke` {
		t.Errorf("after the file changed: %s", got)
	}
	if got := h.For(idx, `App\Message\Ping`); len(got) != 0 {
		t.Errorf("the file's old handlers are still known: %s", handlerNames(got))
	}
	idx.RemoveFile("file:///src/Handler.php")
	h.UpdateFile(idx, "file:///src/Handler.php")
	if got := h.For(idx, `App\Message\Unhandled`); len(got) != 0 {
		t.Errorf("a removed file's handlers are still known: %s", handlerNames(got))
	}
}
