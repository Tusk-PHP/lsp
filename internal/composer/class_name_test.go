package composer

import (
	"path/filepath"
	"testing"
)

func TestClassNameIsWhatPSR4ExpectsInTheFile(t *testing.T) {
	src := AutoloadEntry{Namespace: `Lib\Core`, Path: filepath.FromSlash("/app/vendor/lib/src")}
	root := AutoloadEntry{Namespace: "", Path: filepath.FromSlash("/app/vendor/lib/src")}
	for _, c := range []struct {
		entry AutoloadEntry
		path  string
		want  string
	}{
		{src, "/app/vendor/lib/src/Cart.php", `Lib\Core\Cart`},
		{src, "/app/vendor/lib/src/Admin/Cart_Grid2.php", `Lib\Core\Admin\Cart_Grid2`},
		{src, "/app/vendor/lib/src/Größe.php", `Lib\Core\Größe`},
		{src, "/app/vendor/lib/src/view/form.tpl.php", ""},
		{src, "/app/vendor/lib/src/my-views/Form.php", ""},
		{src, "/app/vendor/lib/src/2fa/Code.php", ""},
		{src, "/app/vendor/lib/src/.php", ""},
		{src, "/app/vendor/lib/src/Cart.inc", ""},
		{src, "/app/vendor/lib/srcs/Cart.php", ""},
		{root, "/app/vendor/lib/src/Cart.php", ""},
		{AutoloadEntry{Namespace: "Lib", Path: "/app/Cart.php", IsFile: true}, "/app/Cart.php", ""},
	} {
		if got := c.entry.ClassName(filepath.FromSlash(c.path)); got != c.want {
			t.Errorf("%s under %q: %q, want %q", c.path, c.entry.Namespace, got, c.want)
		}
	}
}
