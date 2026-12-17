package analyzer

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestImplementationSymfonyMessageHandlers(t *testing.T) {
	idx := symbols.NewIndex()
	const handlerURI = "file:///project/src/Handler/SendEmailHandler.php"
	idx.IndexFile(handlerURI, `<?php
namespace App\Handler;
use App\Message\SendEmail;
use Symfony\Component\Messenger\Attribute\AsMessageHandler;
#[AsMessageHandler]
final class SendEmailHandler {
    public function __invoke(SendEmail $message): void {}
}
`)
	const messageURI = "file:///project/src/Message/SendEmail.php"
	message := `<?php
namespace App\Message;
final class SendEmail {}
final class NoHandler {}
`
	idx.IndexFile(messageURI, message)
	a := NewAnalyzer(idx, container.NewContainerAnalyzer(idx, "/project", "symfony"))
	a.SetSymfonyMessageHandlers(frameworksymfony.DiscoverMessageHandlers(idx))

	const dispatchURI = "file:///project/src/Controller.php"
	dispatch := `<?php
namespace App;
use App\Message\SendEmail;
function send($bus) { $bus->dispatch(new SendEmail()); }
`
	idx.IndexFile(dispatchURI, dispatch)
	at := func(src, anchor string) protocol.Position {
		i := strings.Index(src, anchor) + 2
		return protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
	}
	for _, c := range []struct{ uri, src, anchor string }{
		{messageURI, message, "SendEmail {}"},
		{dispatchURI, dispatch, "SendEmail()"},
	} {
		locs := a.FindImplementation(c.uri, c.src, at(c.src, c.anchor))
		if len(locs) != 1 || locs[0].URI != handlerURI || locs[0].Range.Start.Line != 6 {
			t.Errorf("%s: got %+v", c.anchor, locs)
		}
	}
	if locs := a.FindImplementation(messageURI, message, at(message, "NoHandler")); len(locs) != 0 {
		t.Errorf("a class no handler takes: got %+v", locs)
	}
}
