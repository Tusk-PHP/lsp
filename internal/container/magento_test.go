package container

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A Magento project's container reads di.xml when analyzed and again when
// one changes, watches them, and gives the engine its preferences.
func TestMagentoDI(t *testing.T) {
	root := t.TempDir()
	di := filepath.Join(root, "app", "etc", "di.xml")
	write := func(content string) {
		if err := os.MkdirAll(filepath.Dir(di), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(di, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`<config><preference for="App\RequestInterface" type="App\Http"/></config>`)

	ca := NewContainerAnalyzer(symbols.NewIndex(), root, "magento")
	if ca.MagentoDI() != nil {
		t.Error("di.xml read before the analysis")
	}
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	e := NewEngine(symbols.NewIndex(), ca)
	if e.Preferences == nil {
		t.Fatal("no preferences hook in a Magento project")
	}
	if got := e.Preferences(`App\RequestInterface`); !reflect.DeepEqual(got, []string{`App\Http`}) {
		t.Errorf("preferences = %v", got)
	}

	write(`<config><preference for="App\RequestInterface" type="App\Https"/></config>`)
	if err := ca.Update(filepath.Join(root, "app", "etc", "config.php")); err != nil {
		t.Fatal(err)
	}
	if got := e.Preferences(`App\RequestInterface`); !reflect.DeepEqual(got, []string{`App\Http`}) {
		t.Errorf("another file's change re-read di.xml: %v", got)
	}
	if err := ca.Update(di); err != nil {
		t.Fatal(err)
	}
	if got := e.Preferences(`App\RequestInterface`); !reflect.DeepEqual(got, []string{`App\Https`}) {
		t.Errorf("preferences after di.xml changed = %v", got)
	}
	if got := ca.WatchGlobs(); !reflect.DeepEqual(got, []string{"**/etc/di.xml", "**/etc/*/di.xml", "**/layout/*.xml", "**/etc/module.xml"}) {
		t.Errorf("watch globs = %v", got)
	}

	other := NewContainerAnalyzer(symbols.NewIndex(), root, "laravel")
	other.Update(di)
	if NewEngine(symbols.NewIndex(), other).Preferences != nil || other.MagentoDI() != nil {
		t.Error("a Laravel project read di.xml")
	}
	var none *ContainerAnalyzer
	if none.MagentoDI() != nil {
		t.Error("a nil container has a di.xml")
	}
}
