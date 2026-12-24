package completion

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestDeprecatedMembersAreMarkedInCompletion(t *testing.T) {
	idx := symbols.NewIndex()
	idx.RegisterBuiltinsForProfile(symbols.BuiltinProfile{PHPVersion: "8.5"})
	idx.IndexFile("file:///app/Box.php", `<?php
namespace App;
class Box {
    #[\Deprecated('use put()')] public function set(): void {}
    /** @deprecated use put() */
    public function add(): void {}
    /** Replaces the deprecated add(). */
    public function put(): void {}
    /** @deprecated */
    public int $size;
    #[\Deprecated] const OLD = 1;
    const NEW = 2;
}
`)
	for _, lazy := range []bool{false, true} {
		p := NewProvider(idx, nil, "8.5")
		p.SetLazyResolve(lazy, lazy)
		for _, c := range []struct {
			receiver string
			want     map[string]bool
		}{
			{`function f(\App\Box $b) { $b->|; }`, map[string]bool{"set": true, "add": true, "put": false, "size": true}},
			{`\App\Box::|;`, map[string]bool{"OLD": true, "NEW": false}},
			{`function f(\mysqli $db) { $db->|; }`, map[string]bool{"ping": true, "query": false, "stmt_init": false}},
			{`\PDO::|;`, map[string]bool{"MYSQL_ATTR_SSL_CA": true, "ATTR_ERRMODE": false}},
		} {
			items := itemsByLabel(itemsAtMarker(p, "file:///t.php", "<?php\n"+c.receiver+"\n"))
			for label, want := range c.want {
				if item, ok := items[label]; !ok || item.Deprecated != want {
					t.Errorf("%s: %s (listed: %t) marked deprecated = %t, want %t", c.receiver, label, ok, item.Deprecated, want)
				}
			}
		}
	}
}
