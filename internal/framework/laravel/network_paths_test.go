package laravel

import (
	"testing"

	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

func TestARouteFileCantIncludeOneOfAnotherMachine(t *testing.T) {
	for path, want := range map[string]int{"/srv/app/routes/a.php": 1, "//host/share/a.php": 0, "/??/UNC/host/share/a.php": 0} {
		f := parseRouteFile("file:///srv/app/routes/web.php", "<?php\nrequire '"+path+"';\nRoute::prefix('x')->group('"+path+"');\n", "/srv/app", phpparser.OnlyGrammar(token.Latest))
		if len(f.includes) != want {
			t.Errorf("%s: includes %v", path, f.includes)
		}
	}
}
