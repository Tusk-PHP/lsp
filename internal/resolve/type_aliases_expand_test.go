package resolve

import (
	"testing"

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
