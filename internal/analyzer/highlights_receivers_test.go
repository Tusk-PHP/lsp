package analyzer

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// highlightReceivers has members named alike on several classes, reached
// through $this, parameters, locals, static calls, closures, arrow
// functions, nested functions and strings, so each occurrence's receiver must
// be typed on its own.
const highlightReceivers = `<?php
namespace App;

class Box {
    public string $label = '';
    public static function make(): static { return new static(); }
    public function open(): self { return $this; }
    public function relabel(): void {
        $this->label = $this->open()->label;
        $copy = static::make();
        $copy->open()->open();
        $fn = function (Crate $crate) {
            return $crate->open() . $this->open()->label;
        };
        $arrow = fn (Box $b) => $b->open() . "{$b->label} $this->label";
        $nested = function () {
            $inner = fn (Crate $c) => $c->label . $c->open()->label;
            return $inner(new Crate());
        };
    }
}

class Crate {
    public string $label = '';
    public static function make(): self { return new self(); }
    public function open(): Box { return Box::make(); }
}

function ship(Box $box, Crate $crate, $unknown): void {
    $box->open();
    $crate->open()->open();
    Crate::make()->open()->label;
    Box::make()->label;
    $unknown->open();
    if ($unknown instanceof Crate) {
        $unknown->open();
    }
    $box = Crate::make();
    $box->open();
    $call = [$crate, 'open'];
    echo <<<EOT
    {$crate->label} $box->label
    EOT;
}
`

// TestHighlightsOfEveryMemberOccurrence pins the highlights from every
// occurrence of open, label and make in highlightReceivers. Run with
// TUSK_PRINT_HIGHLIGHTS=1 to print them.
func TestHighlightsOfEveryMemberOccurrence(t *testing.T) {
	const uri = "file:///receivers.php"
	a, _ := setupRenameAnalyzer(map[string]string{uri: highlightReceivers})
	var got strings.Builder
	for _, name := range []string{"open", "label", "make"} {
		for nth, offset := 0, strings.Index(highlightReceivers, name); offset >= 0; nth++ {
			pos := protocol.Position{Line: strings.Count(highlightReceivers[:offset], "\n"), Character: offset - strings.LastIndex(highlightReceivers[:offset], "\n") - 1}
			fmt.Fprintf(&got, "%s#%d %d:%d ->", name, nth, pos.Line, pos.Character)
			for _, h := range a.GetDocumentHighlights(uri, highlightReceivers, pos) {
				fmt.Fprintf(&got, " %d:%d-%d/%d", h.Range.Start.Line, h.Range.Start.Character, h.Range.End.Character, h.Kind)
			}
			got.WriteString("\n")
			next := strings.Index(highlightReceivers[offset+1:], name)
			if next < 0 {
				break
			}
			offset += next + 1
		}
	}
	if os.Getenv("TUSK_PRINT_HIGHLIGHTS") != "" {
		fmt.Print(got.String())
	}
	if got.String() != wantReceiverHighlights {
		t.Errorf("highlights changed:\n got:\n%s\nwant:\n%s", got.String(), wantReceiverHighlights)
	}
}

// wantReceiverHighlights is what main answered before #503.
const wantReceiverHighlights = `open#0 6:20 -> 6:20-24/3 8:30-34/2 10:15-19/2 10:23-27/2 12:43-47/2 14:36-40/2 29:10-14/2 30:20-24/2
open#1 8:30 -> 6:20-24/3 8:30-34/1 10:15-19/2 10:23-27/2 12:43-47/2 14:36-40/2 29:10-14/2 30:20-24/2
open#2 10:15 -> 6:20-24/3 8:30-34/2 10:15-19/1 10:23-27/2 12:43-47/2 14:36-40/2 29:10-14/2 30:20-24/2
open#3 10:23 -> 6:20-24/3 8:30-34/2 10:15-19/2 10:23-27/1 12:43-47/2 14:36-40/2 29:10-14/2 30:20-24/2
open#4 12:27 -> 12:27-31/1 16:54-58/2 25:20-24/3 30:12-16/2 31:19-23/2 35:18-22/2 38:10-14/2 39:22-26/2
open#5 12:43 -> 6:20-24/3 8:30-34/2 10:15-19/2 10:23-27/2 12:43-47/1 14:36-40/2 29:10-14/2 30:20-24/2
open#6 14:36 -> 6:20-24/3 8:30-34/2 10:15-19/2 10:23-27/2 12:43-47/2 14:36-40/1 29:10-14/2 30:20-24/2
open#7 16:54 -> 12:27-31/2 16:54-58/1 25:20-24/3 30:12-16/2 31:19-23/2 35:18-22/2 38:10-14/2 39:22-26/2
open#8 25:20 -> 12:27-31/2 16:54-58/2 25:20-24/3 30:12-16/2 31:19-23/2 35:18-22/2 38:10-14/2 39:22-26/2
open#9 29:10 -> 6:20-24/3 8:30-34/2 10:15-19/2 10:23-27/2 12:43-47/2 14:36-40/2 29:10-14/1 30:20-24/2
open#10 30:12 -> 12:27-31/2 16:54-58/2 25:20-24/3 30:12-16/1 31:19-23/2 35:18-22/2 38:10-14/2 39:22-26/2
open#11 30:20 -> 6:20-24/3 8:30-34/2 10:15-19/2 10:23-27/2 12:43-47/2 14:36-40/2 29:10-14/2 30:20-24/1
open#12 31:19 -> 12:27-31/2 16:54-58/2 25:20-24/3 30:12-16/2 31:19-23/1 35:18-22/2 38:10-14/2 39:22-26/2
open#13 33:14 ->
open#14 35:18 -> 12:27-31/2 16:54-58/2 25:20-24/3 30:12-16/2 31:19-23/2 35:18-22/1 38:10-14/2 39:22-26/2
open#15 38:10 -> 12:27-31/2 16:54-58/2 25:20-24/3 30:12-16/2 31:19-23/2 35:18-22/2 38:10-14/1 39:22-26/2
open#16 39:22 -> 12:27-31/2 16:54-58/2 25:20-24/3 30:12-16/2 31:19-23/2 35:18-22/2 38:10-14/2 39:22-26/1
label#0 4:19 -> 4:18-24/3 8:15-20/2 8:38-43/2 12:51-56/2 14:51-56/2 14:65-70/2 16:62-67/2 31:27-32/2 32:17-22/2
label#1 7:22 -> 7:20-27/3
label#2 8:15 -> 4:18-24/3 8:15-20/1 8:38-43/2 12:51-56/2 14:51-56/2 14:65-70/2 16:62-67/2 31:27-32/2 32:17-22/2
label#3 8:38 -> 4:18-24/3 8:15-20/2 8:38-43/1 12:51-56/2 14:51-56/2 14:65-70/2 16:62-67/2 31:27-32/2 32:17-22/2
label#4 12:51 -> 4:18-24/3 8:15-20/2 8:38-43/2 12:51-56/1 14:51-56/2 14:65-70/2 16:62-67/2 31:27-32/2 32:17-22/2
label#5 14:51 -> 4:18-24/3 8:15-20/2 8:38-43/2 12:51-56/2 14:51-56/1 14:65-70/2 16:62-67/2 31:27-32/2 32:17-22/2
label#6 14:65 -> 4:18-24/3 8:15-20/2 8:38-43/2 12:51-56/2 14:51-56/2 14:65-70/1 16:62-67/2 31:27-32/2 32:17-22/2
label#7 16:42 -> 16:42-47/1 23:18-24/3 41:13-18/2 41:26-31/2
label#8 16:62 -> 4:18-24/3 8:15-20/2 8:38-43/2 12:51-56/2 14:51-56/2 14:65-70/2 16:62-67/1 31:27-32/2 32:17-22/2
label#9 23:19 -> 16:42-47/2 23:18-24/3 41:13-18/2 41:26-31/2
label#10 31:27 -> 4:18-24/3 8:15-20/2 8:38-43/2 12:51-56/2 14:51-56/2 14:65-70/2 16:62-67/2 31:27-32/1 32:17-22/2
label#11 32:17 -> 4:18-24/3 8:15-20/2 8:38-43/2 12:51-56/2 14:51-56/2 14:65-70/2 16:62-67/2 31:27-32/2 32:17-22/1
label#12 41:13 -> 16:42-47/2 23:18-24/3 41:13-18/1 41:26-31/2
label#13 41:26 -> 16:42-47/2 23:18-24/3 41:13-18/2 41:26-31/1
make#0 5:27 -> 5:27-31/3 9:24-28/2 25:46-50/2 32:9-13/2
make#1 9:24 -> 5:27-31/3 9:24-28/1 25:46-50/2 32:9-13/2
make#2 24:27 -> 24:27-31/3 31:11-15/2 37:18-22/2
make#3 25:46 -> 5:27-31/3 9:24-28/2 25:46-50/1 32:9-13/2
make#4 31:11 -> 24:27-31/3 31:11-15/1 37:18-22/2
make#5 32:9 -> 5:27-31/3 9:24-28/2 25:46-50/2 32:9-13/1
make#6 37:18 -> 24:27-31/3 31:11-15/2 37:18-22/1
`
