package resolve

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// An alias stands for a whole type, wherever it is written. Names that aren't
// one stay as written: they are resolved where the type is used.
func TestTypeAliasIsExpandedAsAType(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///a.php", `<?php
namespace App;
class Box {}
class Bag {}
interface Marked {}
/** @phpstan-type Shared Box */
class Source {}
/**
 * @phpstan-type Item Box|Bag
 * @phpstan-type Maybe ?Box
 * @phpstan-type Pair array{Item: int, other: Bag}
 * @phpstan-import-type Shared from Source
 * @phpstan-import-type Missing from Source
 */
class Holder {
    /** @return Item[] */
    function listed() {}
    /** @return ?Item */
    function nullable() {}
    /** @return Maybe */
    function maybe() {}
    /** @return Maybe|Bag */
    function either() {}
    /** @return Pair */
    function pair() {}
    /** @return array<string, Shared> */
    function shared() {}
    /** @return Missing */
    function missing() {}
    /** @return \Item */
    function globalName() {}
    /** @return 'Item' */
    function literal() {}
    /** @return Shared&Marked */
    function both() {}
}
`)
	r := NewResolver(idx)
	for method, want := range map[string]string{
		"listed":     `array<int, App\Box|App\Bag>`,
		"nullable":   `App\Box|App\Bag|null`,
		"maybe":      `?App\Box`,
		"either":     `App\Box|Bag|null`,
		"pair":       `array{Item: int, other: App\Bag}`,
		"shared":     `array<string, App\Box>`,
		"missing":    `Missing`,
		"globalName": `Item`,
		"literal":    `'Item'`,
		"both":       `App\Box&Marked`,
	} {
		if got := r.declaredType(idx.Lookup(`App\Holder::` + method)).FullString(); got != want {
			t.Errorf("%s() gives %s, want %s", method, got, want)
		}
	}
}

// Aliases that each use the one before twice would double at every step.
func TestExpandingAliasesOfAliasesIsBounded(t *testing.T) {
	var tags strings.Builder
	for i := range 40 {
		fmt.Fprintf(&tags, " * @phpstan-type A%d array{l: A%d, r: A%d}\n", i+1, i, i)
	}
	idx := symbols.NewIndex()
	idx.IndexFile("file:///a.php", "<?php\n/**\n * @phpstan-type A0 int\n"+tags.String()+" */\nclass Holder {\n    /** @return A40 */\n    function deep() {}\n    /** @return A3 */\n    function some() {}\n}\n")
	r := NewResolver(idx)
	start := time.Now()
	if got := r.declaredType(idx.Lookup("Holder::deep")).FullString(); !strings.HasPrefix(got, "array{l: array{") || len(got) > 1<<20 {
		t.Errorf("expands to %d bytes", len(got))
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
	if got := r.declaredType(idx.Lookup("Holder::some")).FullString(); strings.Contains(got, "A") {
		t.Errorf("an ordinary alias isn't expanded in full: %s", got)
	}
}
