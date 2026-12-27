package symbols

import (
	"slices"
	"testing"
)

// `resource` is a PHPDoc type, but PHP doesn't reserve the name: a class
// imported as Resource, like Filament's, is that class.
func TestImportedResourceClassIsAClass(t *testing.T) {
	idx := NewIndex()
	idx.IndexFile("file:///vendor/Resource.php", "<?php\nnamespace Filament\\Resources;\nabstract class Resource {}\n")
	idx.IndexFile("file:///app/CustomerResource.php", `<?php
namespace App;
use Filament\Resources\Resource;
class CustomerResource extends Resource {
    public function f(Resource $r): Resource {}
}
`)
	if chain := idx.GetInheritanceChain(`App\CustomerResource`); !slices.Equal(chain, []string{`Filament\Resources\Resource`}) {
		t.Errorf("inheritance chain = %v", chain)
	}
	f := idx.Lookup(`App\CustomerResource::f`)
	if f == nil || f.ReturnType.Text() != `Filament\Resources\Resource` || f.Params[0].Type.Text() != `Filament\Resources\Resource` {
		t.Errorf("f = %+v", f)
	}
}
