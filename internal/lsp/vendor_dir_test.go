package lsp

import "testing"

func TestNewFilesInAConfiguredVendorDirGetNoSkeleton(t *testing.T) {
	t.Parallel()
	h, root, _ := fileOpsProject(t, map[string]string{
		"composer.json":          `{"config":{"vendor-dir":"app/packages"},"autoload":{"psr-4":{"App\\":"app/"}}}`,
		"app/packages/Fresh.php": "",
		"app/Fresh.php":          "",
	})
	got := appliedEdits(t, h, root, "app/packages/Fresh.php", "app/Fresh.php")
	if len(got) != 1 || got["app/Fresh.php"] == "" {
		t.Errorf("skeletons = %v, want one for app/Fresh.php only", got)
	}
}
