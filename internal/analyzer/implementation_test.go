package analyzer

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// implLines runs go to implementation on the first whole-word needle on line
// and returns "uri:line" for each result, sorted.
func implLines(t *testing.T, a *Analyzer, idx *symbols.Index, uri string, line int, needle string) []string {
	t.Helper()
	src := idx.GetFileSource(uri)
	if src == "" {
		src = testSources[uri]
	}
	text := strings.Split(src, "\n")[line]
	col := strings.Index(text, needle)
	if col < 0 {
		t.Fatalf("%q not on line %d: %q", needle, line, text)
	}
	var out []string
	for _, l := range a.FindImplementation(uri, src, protocol.Position{Line: line, Character: col}) {
		out = append(out, strings.TrimPrefix(l.URI, "file:///")+":"+strconv.Itoa(l.Range.Start.Line))
	}
	slices.Sort(out)
	return out
}

// testSources holds the text of vendor files, whose source the index doesn't keep.
var testSources = map[string]string{}

func indexVendor(idx *symbols.Index, uri, src string) {
	testSources[uri] = src
	idx.IndexFileWithSource(uri, src, symbols.SourceVendor)
}

func TestImplementationThroughSubInterfaceAcrossVendorAndProject(t *testing.T) {
	idx := symbols.NewIndex()
	indexVendor(idx, "file:///vendor/Action.php", `<?php
namespace Lib;
interface Action {
    public function execute();
}
interface GetAction extends Action {}
`)
	idx.IndexFile("file:///app/Show.php", `<?php
namespace App;
class Show implements \Lib\GetAction {
    public function execute() {}
}
class ShowJson extends Show {
    public function execute() {}
}
`)
	a := NewAnalyzer(idx, container.NewContainerAnalyzer(idx, "/tmp", "none"))
	if got, want := implLines(t, a, idx, "file:///vendor/Action.php", 2, "Action"), []string{"app/Show.php:2", "app/Show.php:5"}; !slices.Equal(got, want) {
		t.Errorf("interface implementations = %v, want %v", got, want)
	}
	if got, want := implLines(t, a, idx, "file:///vendor/Action.php", 3, "execute"), []string{"app/Show.php:3", "app/Show.php:6"}; !slices.Equal(got, want) {
		t.Errorf("method implementations = %v, want %v", got, want)
	}
}

func TestImplementationOfTraitAndTraitMethod(t *testing.T) {
	idx := symbols.NewIndex()
	indexVendor(idx, "file:///vendor/Greets.php", `<?php
namespace Lib;
trait Greets {
    public function hi() {}
    abstract public function name();
}
`)
	idx.IndexFile("file:///app/Greeters.php", `<?php
namespace App;
trait Polite { use \Lib\Greets; }
class Greeter {
    use Polite;
    public function name() {}
}
class Loud {
    use \Lib\Greets;
    public function hi() {}
    public function name() {}
}
class Louder extends Loud {
    public function name() {}
}
`)
	a := NewAnalyzer(idx, container.NewContainerAnalyzer(idx, "/tmp", "none"))

	if got, want := implLines(t, a, idx, "file:///vendor/Greets.php", 2, "Greets"), []string{"app/Greeters.php:3", "app/Greeters.php:7"}; !slices.Equal(got, want) {
		t.Errorf("trait users = %v, want %v", got, want)
	}
	// hi(): Greeter takes the trait's body (reported at the class), Loud
	// overrides it.
	if got, want := implLines(t, a, idx, "file:///vendor/Greets.php", 3, "hi"), []string{"app/Greeters.php:3", "app/Greeters.php:9"}; !slices.Equal(got, want) {
		t.Errorf("trait method hi = %v, want %v", got, want)
	}
	// name() is abstract in the trait: every class declaring it implements it.
	if got, want := implLines(t, a, idx, "file:///vendor/Greets.php", 4, "name"), []string{"app/Greeters.php:10", "app/Greeters.php:13", "app/Greeters.php:5"}; !slices.Equal(got, want) {
		t.Errorf("trait method name = %v, want %v", got, want)
	}

	// After an edit Loud no longer uses the trait; after removal nobody does.
	idx.IndexFile("file:///app/Greeters.php", `<?php
namespace App;
trait Polite { use \Lib\Greets; }
class Greeter {
    use Polite;
    public function name() {}
}
class Loud {}
`)
	if got, want := implLines(t, a, idx, "file:///vendor/Greets.php", 2, "Greets"), []string{"app/Greeters.php:3"}; !slices.Equal(got, want) {
		t.Errorf("trait users after edit = %v, want %v", got, want)
	}
	idx.RemoveFile("file:///app/Greeters.php")
	if got := implLines(t, a, idx, "file:///vendor/Greets.php", 2, "Greets"); len(got) != 0 {
		t.Errorf("trait users after removal = %v", got)
	}
}
