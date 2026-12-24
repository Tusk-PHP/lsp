package livewire

import "testing"

func TestReadConfigReadsLivewiresFromTheConfiguredVendorDir(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"composer.json": `{"config": {"vendor-dir": "packages"}}`,
		"packages/livewire/livewire/config/livewire.php": "<?php\nreturn ['class_namespace' => 'App\\\\Wire'];\n",
	})
	if c := ReadConfig(root); c.ClassNamespace != `App\Wire` {
		t.Errorf("class namespace = %s, want the installed Livewire's", c.ClassNamespace)
	}
}
