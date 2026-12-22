package models

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

func TestConfigDefinitionFindsTheKeyInItsFile(t *testing.T) {
	root := t.TempDir()
	for name, content := range map[string]string{
		"config/services.php": `<?php

declare(strict_types=1);

// 'facebook' => a comment isn't a key
return [
    'mailgun' => ['channel' => 'mail'],
    'facebook' => [
        'channel' => env('FACEBOOK_CHANNEL', 'facebook'),
        "nested" => array('deep' => [1, 2]),
        ...$more,
        PHP_OS => 'computed',
    ],
    'twice' => 1,
    'twice' => 2,
];
`,
		"config/computed.php":                       "<?php\n$config = ['a' => 1];\nreturn $config;\n",
		"config/typing.php":                         "<?php\nreturn ['a' => 1, , 'b' => 2, ];\n",
		"config/empty.php":                          "",
		"config/sanctum.php":                        "<?php\nreturn ['guard' => ['web']];\n",
		"vendor/acme/a/config/shop.php":             "<?php\nreturn ['currency' => 'EUR'];\n",
		"vendor/laravel/sanctum/config/sanctum.php": "<?php\nreturn [\n    'guard' => [],\n    'expiration' => null,\n];\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := NewFrameworkArrayResolver(symbols.NewIndex(), root, "laravel")
	for _, c := range []struct {
		key, file        string
		line, start, end int
	}{
		{"services", "config/services.php", 0, 0, 0},
		{"services.facebook", "config/services.php", 7, 5, 13},
		{"services.facebook.channel", "config/services.php", 8, 9, 16},
		{"services.mailgun.channel", "config/services.php", 6, 19, 26},
		{"services.facebook.nested.deep", "config/services.php", 9, 27, 31},
		{"services.twice", "config/services.php", 14, 5, 10},
		{"services.facebook.missing", "", 0, 0, 0},
		{"services.missing.channel", "", 0, 0, 0},
		// Below a value the file computes, the key that holds it is the closest.
		{"services.facebook.channel.id", "config/services.php", 8, 9, 16},
		{"computed.a", "config/computed.php", 0, 0, 0},
		{"typing.a", "config/typing.php", 1, 9, 10},
		{"empty.a", "config/empty.php", 0, 0, 0},
		// mergeConfigFrom() adds the package's keys the app's copy leaves out.
		{"sanctum.guard", "config/sanctum.php", 1, 9, 14},
		{"sanctum.expiration", "vendor/laravel/sanctum/config/sanctum.php", 3, 5, 15},
		{"shop.currency", "vendor/acme/a/config/shop.php", 1, 9, 17},
		{"nofile.key", "", 0, 0, 0},
		{"", "", 0, 0, 0},
		{".key", "", 0, 0, 0},
	} {
		def, ok := r.ConfigDefinition(c.key)
		if c.file == "" {
			if ok {
				t.Errorf("%q has no definition, got %+v", c.key, def)
			}
			continue
		}
		want := ConfigDefinition{
			URI:   symbols.PathToURI(filepath.Join(root, filepath.FromSlash(c.file))),
			Range: textpos.Range{Start: textpos.Position{Line: c.line, Character: c.start}, End: textpos.Position{Line: c.line, Character: c.end}},
		}
		if !ok || def != want {
			t.Errorf("%q is defined at %+v (%v), want %+v", c.key, def, ok, want)
		}
	}
}
