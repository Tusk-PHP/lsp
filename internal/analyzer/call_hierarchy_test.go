package analyzer

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

func TestCallHierarchy(t *testing.T) {
	service := `<?php
namespace App;
interface Notifier { public function send(string $to): void; }
class Mailer implements Notifier {
    public function __construct(private Logger $log) {}
    public function send(string $to): void { $this->log->info($to); helper(); strlen($to); }
}
class Logger { public function info(string $m): void {} }
function helper(): void {}
/** @deprecated */
function old(): void { helper(); }
`
	use := `<?php
namespace App;
class Signup {
    public function handle(Notifier $n): void {
        $n->send('a');
        $mailer = new Mailer(new Logger());
        $mailer->send('b');
        $f = function () use ($mailer) { $mailer->send('c'); };
        array_map([$this, 'fmt'], []);
    }
    public function fmt(): void {}
}
helper();
$action = [Mailer::class, 'send'];
`
	a, _ := setupRenameAnalyzer(map[string]string{"file:///service.php": service, "file:///use.php": use})
	at := func(src, needle string) protocol.Position {
		i := strings.Index(src, needle)
		return protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
	}
	prepare := func(src, uri, needle string) protocol.CallHierarchyItem {
		t.Helper()
		items := a.PrepareCallHierarchy(uri, src, at(src, needle))
		if len(items) != 1 {
			t.Fatalf("prepare on %q: got %+v", needle, items)
		}
		return items[0]
	}
	incoming := func(item protocol.CallHierarchyItem) []string {
		calls, _ := a.IncomingCalls(context.Background(), item, nil)
		var out []string
		for _, call := range calls {
			out = append(out, call.From.Name+"×"+strings.Repeat("|", len(call.FromRanges)))
		}
		slices.Sort(out)
		return out
	}
	outgoing := func(item protocol.CallHierarchyItem) []string {
		var out []string
		for _, call := range a.OutgoingCalls(item, nil) {
			out = append(out, call.To.Detail+"::"+call.To.Name)
		}
		return out
	}

	send := prepare(use, "file:///use.php", "send('b')")
	if send.Name != "send" || send.Detail != `App\Mailer` || send.Kind != protocol.SymbolKindMethod || send.URI != "file:///service.php" {
		t.Errorf("prepare on a call: %+v", send)
	}
	// The interface's call reaches the implementation, as find references does;
	// the closure's call belongs to the method around it; a callable array
	// in top-level code (a route action, say) calls it from the file.
	if got := incoming(send); !slices.Equal(got, []string{"handle×|||", "use.php×|"}) {
		t.Errorf("incoming calls of send: %v", got)
	}
	if got := outgoing(send); !slices.Equal(got, []string{`App\Logger::info`, `App::helper`}) {
		t.Errorf("outgoing calls of send: %v (strlen is a builtin, with nowhere to open)", got)
	}

	helper := prepare(service, "file:///service.php", "helper(): void")
	if got := incoming(helper); !slices.Equal(got, []string{"old×|", "send×|", "use.php×|"}) {
		t.Errorf("incoming calls of helper: %v (top-level code is the file)", got)
	}

	ctor := prepare(use, "file:///use.php", "Mailer(new")
	if ctor.Name != "__construct" || ctor.Kind != protocol.SymbolKindConstructor {
		t.Errorf("prepare on new: %+v", ctor)
	}
	if got := incoming(ctor); !slices.Equal(got, []string{"handle×|"}) {
		t.Errorf("incoming calls of the constructor: %v (only `new`, not the type hint)", got)
	}
	handle := prepare(use, "file:///use.php", "handle(")
	if got := outgoing(handle); !slices.Equal(got, []string{`App\Notifier::send`, `App\Mailer::__construct`, `App\Mailer::send`, `App\Signup::fmt`}) {
		t.Errorf("outgoing calls of handle: %v", got)
	}

	fmt := prepare(use, "file:///use.php", "fmt'")
	if got := incoming(fmt); !slices.Equal(got, []string{"handle×|"}) {
		t.Errorf("incoming calls through a callable array: %v", got)
	}

	if got := a.PrepareCallHierarchy("file:///use.php", use, at(use, "Notifier $n")); got != nil {
		t.Errorf("a type hint is not a call: %+v", got)
	}
	if old := prepare(service, "file:///service.php", "old()"); !slices.Equal(old.Tags, []protocol.SymbolTag{protocol.SymbolTagDeprecated}) {
		t.Errorf("a deprecated function is tagged: %+v", old)
	}
	// An open document's text wins over the indexed one.
	edited := strings.Replace(service, "helper(); strlen", "strlen", 1)
	reader := func(uri string) string {
		if uri == "file:///service.php" {
			return edited
		}
		return ""
	}
	var to []string
	for _, call := range a.OutgoingCalls(send, reader) {
		to = append(to, call.To.Name)
	}
	if !slices.Equal(to, []string{"info"}) {
		t.Errorf("outgoing calls read from the open document: %v", to)
	}
	if got := a.PrepareCallHierarchy("file:///use.php", use, at(use, "$mailer = new")); got != nil {
		t.Errorf("a variable is not callable: %+v", got)
	}
	if got := a.OutgoingCalls(protocol.CallHierarchyItem{Data: protocol.TypeHierarchyData{FQN: `App\Mailer`}}, nil); got != nil {
		t.Errorf("a class has no outgoing calls: %+v", got)
	}
	if got, _ := a.IncomingCalls(context.Background(), protocol.CallHierarchyItem{}, nil); got != nil {
		t.Errorf("an item without data has no calls: %+v", got)
	}
}
