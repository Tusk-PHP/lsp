package hover

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestHoverShowsABuiltinMembersFlagsForTheProjectsVersion(t *testing.T) {
	source := "<?php\nfunction f(\\DOMElement $e, \\mysqli $db) {\n    $e->nodeType;\n    $db->ping();\n    \\PDO::MYSQL_ATTR_SSL_CA;\n}\n"
	for _, c := range []struct{ version, member, near, want, not string }{
		{"8.5", "nodeType", "$e->nodeType", "public int $nodeType", "(set)"},
		{"8.6", "nodeType", "$e->nodeType", "public private(set) int $nodeType", "readonly"},
		{"8.3", "ping", "$db->ping", "public function ping()", "Deprecated"},
		{"8.4", "ping", "$db->ping", "#[\\Deprecated(since: '8.4', message: 'because the reconnect feature", "(set)"},
		{"8.4", "MYSQL_ATTR_SSL_CA", "PDO::MYSQL_ATTR_SSL_CA", "MYSQL_ATTR_SSL_CA", "Deprecated"},
		{"8.5", "MYSQL_ATTR_SSL_CA", "PDO::MYSQL_ATTR_SSL_CA", `message: 'use Pdo\Mysql::ATTR_SSL_CA instead'`, "(set)"},
	} {
		idx := symbols.NewIndex()
		idx.RegisterBuiltinsForProfile(symbols.BuiltinProfile{PHPVersion: c.version})
		h := NewProvider(idx, nil, "").GetHover("file:///app/f.php", source, charPosOf(t, source, c.member, c.near))
		if h == nil {
			t.Errorf("no hover on %s on PHP %s", c.member, c.version)
			continue
		}
		if got := h.Contents.Value; !strings.Contains(got, c.want) || strings.Contains(got, c.not) {
			t.Errorf("%s on PHP %s should show %q and not %q:\n%s", c.member, c.version, c.want, c.not, got)
		}
	}
}
