package symbols

import (
	"strings"
	"testing"
)

// assertWrittenAt checks that the symbol's range is where its name is in src.
func assertWrittenAt(t *testing.T, idx *Index, src, fqn, line string) {
	t.Helper()
	sym := idx.Lookup(fqn)
	if sym == nil {
		t.Fatalf("%s isn't indexed", fqn)
	}
	at := strings.Split(src, "\n")[sym.Range.Start.Line]
	if !strings.Contains(at, line) || sym.Range.End.Line != sym.Range.Start.Line ||
		at[sym.Range.Start.Character:sym.Range.End.Character] != sym.Name {
		t.Errorf("%s: range %+v in %q, want its name in %q", fqn, sym.Range, at, line)
	}
}

func TestDocMembersPointToTheirTag(t *testing.T) {
	// The import makes the indexed comment longer than the written one.
	src := `<?php
namespace App;

use Vendor\Package\Size;

/**
 * @property Size $size
 * @method Size getSize(Size $s)
 */
class Image {}

/** @method Size both() */
interface HasSize {}

/** @property Size $own */
trait Sized {}
`
	idx := NewIndex()
	idx.IndexFile("file:///image.php", src)
	assertWrittenAt(t, idx, src, `App\Image::$size`, "@property Size $size")
	assertWrittenAt(t, idx, src, `App\Image::getSize`, "@method Size getSize")
	assertWrittenAt(t, idx, src, `App\HasSize::both`, "@method Size both")
	assertWrittenAt(t, idx, src, `App\Sized::$own`, "@property Size $own")
}

func TestIDEHelperMembersPointToTheirTag(t *testing.T) {
	helper := `<?php
namespace App;

/**
 * @property string $email
 * @method static self active()
 */
class User {}

/** @property int $id */
class Unknown {}
`
	idx := NewIndex()
	idx.IndexFile("file:///User.php", "<?php\nnamespace App;\nclass User {}\n")
	idx.IndexIDEHelperFile("file:///_ide_helper_models.php", helper)
	assertWrittenAt(t, idx, helper, `App\User::$email`, "$email")
	assertWrittenAt(t, idx, helper, `App\User::active`, "active")
	assertWrittenAt(t, idx, helper, `App\Unknown::$id`, "$id")
	if !idx.IsIDEHelper("file:///_ide_helper_models.php") || idx.IsIDEHelper("file:///User.php") || idx.IsIDEHelper("file:///none.php") {
		t.Error("only the helper file is an IDE helper")
	}
}
