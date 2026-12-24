package composer

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVendorDirIsTheOneComposerJSONConfigures(t *testing.T) {
	elsewhere := t.TempDir()
	for _, tt := range []struct {
		name, manifest, want string
	}{
		{"none configured", `{"name": "app/app"}`, "vendor"},
		{"a folder of the project", `{"config": {"vendor-dir": "lib/vendor"}}`, "lib/vendor"},
		{"a trailing slash", `{"config": {"vendor-dir": "lib/vendor/"}}`, "lib/vendor"},
		{"a folder outside the project", `{"config": {"vendor-dir": "../vendor"}}`, "../vendor"},
		{"an absolute path", `{"config": {"vendor-dir": "` + filepath.ToSlash(elsewhere) + `"}}`, elsewhere},
		{"an empty one", `{"config": {"vendor-dir": ""}}`, "vendor"},
		{"not a string", `{"config": {"vendor-dir": 3}}`, "vendor"},
		{"malformed", `{"config": {`, "vendor"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "composer.json"), []byte(tt.manifest), 0o644); err != nil {
				t.Fatal(err)
			}
			want := tt.want
			if !filepath.IsAbs(want) {
				want = filepath.Join(root, want)
			}
			if got := VendorDir(root); got != want {
				t.Errorf("VendorDir = %q, want %q", got, want)
			}
		})
	}
}

func TestVendorDirWithoutAManifest(t *testing.T) {
	root := t.TempDir()
	if got, want := VendorDir(root), filepath.Join(root, "vendor"); got != want {
		t.Errorf("VendorDir = %q, want %q", got, want)
	}
}
