package symbols

import (
	"path/filepath"
	"testing"
)

func TestVendorDirContains(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "my app")
	for _, tt := range []struct {
		name, dir, path string
		want            bool
	}{
		{"a package's file", filepath.Join(root, "my packages"), filepath.Join(root, "my packages/acme/Lib.php"), true},
		{"a project file", filepath.Join(root, "my packages"), filepath.Join(root, "src/Own.php"), false},
		{"a folder whose name starts the same", filepath.Join(root, "my packages"), filepath.Join(root, "my packages-own/Lib.php"), false},
		{"packages next to the project", filepath.Join(base, "packages"), filepath.Join(base, "packages/acme/Lib.php"), true},
		{"a project file, packages next to it", filepath.Join(base, "packages"), filepath.Join(root, "src/Own.php"), false},
		{"packages in the root", root, filepath.Join(root, "src/Own.php"), false},
		{"packages above the root", base, filepath.Join(base, "acme/Lib.php"), true},
		{"a project file, packages above the root", base, filepath.Join(root, "src/Own.php"), false},
		{"packages at the file system's root", string(filepath.Separator), filepath.Join(base, "acme/Lib.php"), true},
		{"a project file, packages at the file system's root", string(filepath.Separator), filepath.Join(root, "src/Own.php"), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			vendor := NewVendorDir(root, tt.dir)
			if got := vendor.Contains(tt.path); got != tt.want {
				t.Errorf("Contains(%s) = %v, want %v", tt.path, got, tt.want)
			}
			idx := NewIndex()
			uri := PathToURI(tt.path)
			if idx.InVendorDir(uri) {
				t.Error("no file is a package's before the folder is set")
			}
			idx.SetVendorDir(vendor)
			if got := idx.InVendorDir(uri); got != tt.want {
				t.Errorf("InVendorDir(%s) = %v, want %v", uri, got, tt.want)
			}
		})
	}
}
