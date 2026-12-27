package symbols

import "testing"

func TestIndexStoresTypeAliasesAndImports(t *testing.T) {
	idx := NewIndex()
	idx.IndexFile("file:///aliases.php", `<?php
namespace App;

class User {}

/**
 * @phpstan-type Payload array{id: int, user: User}
 */
class Source {}

/**
 * @phpstan-import-type Payload from Source as ImportedPayload
 */
class Consumer {}
`)

	source := idx.Lookup("App\\Source")
	if source == nil {
		t.Fatal("expected App\\Source symbol")
	}
	payload, ok := source.TypeAliases()["Payload"]
	if !ok {
		t.Fatal("expected Payload alias on App\\Source")
	}
	if payload.Type.Text() != "array{id: int, user: App\\User}" {
		t.Fatalf("unexpected payload alias type %q", payload.Type.Text())
	}

	consumer := idx.Lookup("App\\Consumer")
	if consumer == nil {
		t.Fatal("expected App\\Consumer symbol")
	}
	imported, ok := consumer.TypeAliases()["ImportedPayload"]
	if !ok {
		t.Fatal("expected ImportedPayload alias on App\\Consumer")
	}
	if imported.Import == nil {
		t.Fatal("expected ImportedPayload to be stored as an import")
	}
	if imported.Import.FromFQN != "App\\Source" {
		t.Fatalf("unexpected import source %q", imported.Import.FromFQN)
	}
	if imported.Import.ImportedAs != "Payload" {
		t.Fatalf("unexpected imported alias name %q", imported.Import.ImportedAs)
	}
}

// An alias keeps the class's templates and hyphenated keywords as written:
// only class names are qualified.
func TestTypeAliasKeepsTemplatesAndKeywords(t *testing.T) {
	idx := NewIndex()
	idx.IndexFile("file:///result.php", `<?php
namespace App;

/**
 * @template TCollection of Collection
 * @phpstan-type TItem template-type<TCollection, Collection, 'TItem'>
 * @phpstan-type Names non-empty-list<class-string<Collection>>
 */
class Result {}
`)
	aliases := idx.Lookup(`App\Result`).TypeAliases()
	if got := aliases["TItem"].Type.Text(); got != `template-type<TCollection, App\Collection, 'TItem'>` {
		t.Errorf("TItem = %q", got)
	}
	if got := aliases["Names"].Type.Text(); got != `non-empty-list<class-string<App\Collection>>` {
		t.Errorf("Names = %q", got)
	}
}

// PHPStan and Psalm take an alias with or without a `=` before its type.
func TestTypeAliasWithAnEqualsSign(t *testing.T) {
	idx := NewIndex()
	idx.IndexFile("file:///aliases.php", `<?php
namespace App;
class User {}
class Bot {}
/**
 * @phpstan-type Plain User|Bot
 * @phpstan-type Spaced = User|Bot
 * @phpstan-type Glued= User
 * @psalm-type Tight=User|Bot
 * @phpstan-type Shape = array{a: User, 'b=c': int}
 * @phpstan-type Nothing =
 */
class Source {}
`)
	aliases := idx.Lookup(`App\Source`).TypeAliases()
	for name, want := range map[string]string{
		"Plain": `App\User|App\Bot`, "Spaced": `App\User|App\Bot`, "Glued": `App\User`, "Tight": `App\User|App\Bot`,
		"Shape": `array{a: App\User, b=c: int}`,
	} {
		if got := aliases[name].Type.Text(); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
	if got, ok := aliases["Nothing"]; ok {
		t.Errorf("an alias of nothing is kept: %+v", got)
	}
}

// An alias may name another alias of its class, which isn't a class of its
// namespace; a class import wins over neither.
func TestTypeAliasNamesOtherAliases(t *testing.T) {
	idx := NewIndex()
	idx.IndexFile("file:///a.php", `<?php
namespace App;

use Lib\Box;

/**
 * @template T
 * @phpstan-type Pair array{first: Item, Item?: Imported, rest: list<Pair>}
 * @phpstan-type Item Box|Local|T
 * @phpstan-type Pick ($kind is 'Item' ? Item : Box::FIRST)
 * @phpstan-type Range int<0, max>
 * @phpstan-import-type Imported from Source
 */
class Holder {}
`)
	aliases := idx.Lookup(`App\Holder`).TypeAliases()
	for name, want := range map[string]string{
		"Pair":  `array{first: Item, Item?: Imported, rest: list<Pair>}`,
		"Item":  `Lib\Box|App\Local|T`,
		"Pick":  `($kind is 'Item' ? Item : Lib\Box::FIRST)`,
		"Range": `int<0, max>`,
	} {
		if got := aliases[name].Type.Expr().CompactString(); got != want {
			t.Errorf("%s is %s, want %s", name, got, want)
		}
	}
}

func TestSupertypeArgumentsAreSharedTypes(t *testing.T) {
	idx := NewIndex()
	idx.IndexFile("file:///a.php", "<?php\nnamespace App;\nuse Lib\\{Base, Box};\n/** @extends Base<int, Box|null> */\nclass Shelf extends Base {}\n")
	got := idx.Lookup(`App\Shelf`).Supertypes()
	if len(got) != 1 || got[0].FQN != `Lib\Base` || len(got[0].Args) != 2 || got[0].Args[0].Text() != "int" || got[0].Args[1].Text() != `Lib\Box|null` {
		t.Errorf("supertypes are %+v", got)
	}
}
