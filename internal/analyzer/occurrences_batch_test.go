package analyzer

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/scope"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func occurrencesOneByOne(a *Analyzer, r *resolve.Resolver, target referenceTarget, doc *sourcectx.Document, source string) []protocol.Range {
	decls := target.declarationsIn(doc.URI())
	tokens := doc.Tokens()
	var ranges []protocol.Range
	var bindings *scope.Document
	for i, tok := range tokens {
		if tok.Kind == parser.TokenDocComment && target.sym.Kind.IsClassLike() {
			docNamesSpelledLike(tok, target.sym.Name, func(written string, last protocol.Range) {
				if strings.EqualFold(r.ResolveClassName(written, doc.File()), target.sym.FQN) {
					ranges = append(ranges, last)
				}
			})
			continue
		}
		if !mayName(tokens, i, target.sym) {
			continue
		}
		rng := tokenRange(tok)
		if tok.Kind == parser.TokenStringLiteral {
			rng = protocol.Range{Start: protocol.Position{Line: tok.Line, Character: tok.Column + 1}, End: protocol.Position{Line: tok.Line, Character: rng.End.Character - 1}}
			if ctx := doc.NameAt(rng.Start); ctx.Callback == nil || !target.is(a.resolveSymbolAt(r, ctx, source)) {
				continue
			}
		} else if tok.Kind == parser.TokenVariable && !follows(tokens, i, parser.TokenDoubleColon) {
			if !slices.Contains(decls, rng) {
				continue
			}
			if bindings == nil {
				bindings = scope.Collect(source)
			}
			if param := bindings.BindingAt(rng.Start); param != nil && param.Kind == scope.BindingParameter {
				ranges = append(ranges, bindings.Occurrences(param)...)
				continue
			}
		} else if !target.is(a.resolveSymbolAt(r, doc.NameAt(rng.Start), source)) {
			continue
		}
		ranges = append(ranges, rng)
	}
	return ranges
}

const batchHighlightRooms = `<?php
namespace App;

use App\Models\User;

class User2 { public string $name = ''; public static int $count = 0; public function rename(string $to): static { return $this; } }

class Room {
    private User2 $owner;
    public function __construct(User2 $owner) { $this->owner = $owner; }
    public function area(User2 $user): int {
        $user->rename('a')->rename('b');
        $other = $user;
        $other = new User2();
        $fn = fn (User2 $u) => $u->rename($user->name);
        User2::$count++;
        return $this->owner->rename("x {$user->name}")->name === '' ? 1 : strlen($other->name);
    }
    public function size(): int { return $this->area($this->owner) + User2::$count; }
}

/** @param User2 $user the one to rename */
function helper(Room $room, User2 $user): int {
    $closure = function () use ($user) { return $user->rename('c'); };
    $sizes = array_map([$room, 'size'], [1]);
    usort($sizes, [Room::class, 'area']);
    return $room->area($user) + $room->size();
}
`

func TestOccurrencesMatchResolvingEachOccurrenceAlone(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/rooms.php", batchHighlightRooms)
	a := NewAnalyzer(idx, container.NewContainerAnalyzer(idx, "/tmp", "none"))
	r := a.engine.Resolver()
	doc := sourcectx.IndexedDocument(idx, "file:///app/rooms.php", batchHighlightRooms)
	answered := 0
	for line, text := range strings.Split(batchHighlightRooms, "\n") {
		for col := 0; col <= len(text); col++ {
			pos := protocol.Position{Line: line, Character: col}
			sym := a.resolveSymbolAt(r, doc.NameAt(pos), batchHighlightRooms)
			if sym == nil {
				continue
			}
			target := a.referenceTargetOf(sym)
			got, want := a.occurrencesInDocument(r, target, doc, batchHighlightRooms), occurrencesOneByOne(a, r, target, doc, batchHighlightRooms)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("at %v: %+v, one by one %+v", pos, got, want)
			}
			if len(got) > 1 {
				answered++
			}
		}
	}
	if answered < 100 {
		t.Errorf("only %d positions find more than one occurrence", answered)
	}
}
