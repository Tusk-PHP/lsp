package symbols

import (
	"strings"
	"testing"
)

const forwardingFile = `<?php
namespace App;
use Illuminate\Container\Container as Box;
use function Support\app as make;
use Support\Helpers;

class Services {
    public function plain($id) { return $this->app->make($id); }
    public function instance($id = Mailer::class) { return Box::getInstance()->make($id); }
    public function own($id) { return self::plain($id); }
    public function imported($id) { return make($id); }
    public function qualified($id) { return Helpers\app($id); }
    public function absolute($id) { return \app($id); }
    public function fallback($id) { return app($id); }
    public function none($id) { return 1; }
}
function service($id) { return app($id); }
`

// The index keeps what a function hands its parameter to with the names its
// file gives them, whether or not it keeps the file's source.
func TestIndexKeepsForwards(t *testing.T) {
	idx := NewIndex()
	idx.IndexFile("file:///Services.php", forwardingFile)
	idx.IndexFileWithSource("file:///vendor/Services.php", strings.Replace(forwardingFile, "namespace App;", "namespace Lib;", 1), SourceVendor)
	for _, ns := range []string{"App", "Lib"} {
		for name, want := range map[string]struct{ class, first, def string }{
			`Services::plain`:     {"$this", "app", ""},
			`Services::instance`:  {`Illuminate\Container\Container`, "getInstance", ns + `\Mailer`},
			`Services::own`:       {"self", "plain", ""},
			`Services::imported`:  {"", `\Support\app`, ""},
			`Services::qualified`: {"", `\Support\Helpers\app`, ""},
			`Services::absolute`:  {"", `\app`, ""},
			`Services::fallback`:  {"", "app", ""},
			`service`:             {"", "app", ""},
		} {
			sym := idx.Lookup(ns + `\` + name)
			if sym == nil || sym.Forward() == nil {
				t.Errorf("%s\\%s: no forward", ns, name)
				continue
			}
			if f := sym.Forward(); f.Class != want.class || f.Steps[0].Name != want.first || f.Default != want.def {
				t.Errorf("%s\\%s = %+v, want %+v", ns, name, *f, want)
			}
		}
		if f := idx.Lookup(ns + `\Services::none`).Forward(); f != nil {
			t.Errorf("none = %+v", *f)
		}
	}
}

// What a method hands its parameter to is part of what other files read from
// it, so a change to it checks them again.
func TestFileSurfaceFollowsForwards(t *testing.T) {
	const uri = "file:///A.php"
	surface := func(body string) uint64 {
		idx := NewIndex()
		idx.IndexFile(uri, "<?php\nclass A { public function f($a, $id = 'x') { "+body+" } }\n")
		return idx.FileSurface(uri)
	}
	base := surface("return $this->app->make($id);")
	if surface("$this->log(); return $this->app->make($id);") != base {
		t.Error("an edit that hands the parameter to the same call changes the surface")
	}
	for _, body := range []string{"return 1;", "return $this->app()->make($id);", "return $this->app->get($id);", "return $this->app->make($a);", "return $this->app?->make($id);"} {
		if surface(body) == base {
			t.Errorf("%s: same surface", body)
		}
	}
}
