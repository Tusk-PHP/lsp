package symfony

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
)

func latest(string) phpparser.GrammarRange { return phpparser.GrammarRange{} }

func writeBundles(t *testing.T, content string) string {
	t.Helper()
	root := t.TempDir()
	if content != "" {
		if err := os.MkdirAll(filepath.Join(root, "config"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "config", "bundles.php"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestBundles(t *testing.T) {
	root := writeBundles(t, `<?php
// comment
return [
    Symfony\Bundle\FrameworkBundle\FrameworkBundle::class => ['all' => true],
    \Symfony\Bundle\DebugBundle\DebugBundle::class => ['dev' => true, 'test' => TRUE],
    'Acme\StringBundle' => ['all' => true, 'prod' => false],
    Acme\Off\OffBundle::class => ['all' => false],
    Acme\Never\NeverBundle::class => ['dev' => false],
    static::class => ['all' => true],
    Acme\Bad::other => ['all' => true],
    Acme\NotAList::class => true,
    ['all' => true],
    42 => ['all' => true],
    Acme\Odd\OddBundle::class => [true, 'dev' => true, $env => true],
];
`)
	want := []Bundle{
		{Class: `Symfony\Bundle\FrameworkBundle\FrameworkBundle`, All: true},
		{Class: `Symfony\Bundle\DebugBundle\DebugBundle`, In: []string{"dev", "test"}},
		{Class: `Acme\StringBundle`, All: true, NotIn: []string{"prod"}},
		{Class: `Acme\Odd\OddBundle`, In: []string{"dev"}},
	}
	if got := Bundles(root, latest); !reflect.DeepEqual(got, want) {
		t.Errorf("Bundles =\n%+v\nwant\n%+v", got, want)
	}
	for name, content := range map[string]string{
		"no file":      "",
		"not an array": "<?php\nreturn $bundles;\n",
		"no return":    "<?php\n$x = [];\n",
	} {
		if got := Bundles(writeBundles(t, content), latest); got != nil {
			t.Errorf("%s: Bundles = %+v", name, got)
		}
	}
}

func TestBundleConfigDirs(t *testing.T) {
	for file, want := range map[string][]string{
		"/v/acme/mail/AcmeMailBundle.php":   {"/v/acme/mail/Resources/config"},
		"/v/acme/debug/src/DebugBundle.php": {"/v/acme/debug/src/Resources/config", "/v/acme/debug/config"},
	} {
		got := BundleConfigDirs(filepath.FromSlash(file))
		for i := range want {
			want[i] = filepath.FromSlash(want[i])
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("BundleConfigDirs(%s) = %v, want %v", file, got, want)
		}
	}
}
