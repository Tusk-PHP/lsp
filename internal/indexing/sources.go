package indexing

import (
	"path/filepath"
	"strings"
)

// SourceExtensions are the extensions of the PHP sources the server reads:
// `.php` files and `.phtml` templates (Magento, Zend Framework and others keep
// their views in .phtml).
var SourceExtensions = []string{".php", ".phtml"}

// IsPHPSource reports whether a path or URI is PHP source the server reads,
// by its extension (one of SourceExtensions). Matching ignores case.
func IsPHPSource(path string) bool {
	lower := strings.ToLower(path)
	for _, ext := range SourceExtensions {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

// IsTemplate reports whether a path or URI is a template: a .phtml file or a
// Blade view. A template is always rendered by other code, which provides the
// variables it reads.
func IsTemplate(path string) bool {
	lower := strings.ToLower(path)
	return strings.HasSuffix(lower, ".phtml") || IsBlade(lower)
}

// IsBlade reports whether a path or URI is a Blade template (.blade.php). Its
// PHP is read through a virtual document, and it declares no symbols.
func IsBlade(path string) bool {
	return strings.HasSuffix(strings.ToLower(path), ".blade.php")
}

// IsIDEHelperFile reports whether path is a file Laravel IDE Helper
// generates. Its declarations only add to the real classes, so it is indexed
// after every other project file.
func IsIDEHelperFile(path string) bool {
	base := filepath.Base(path)
	return base == "_ide_helper_models.php" || base == "_ide_helper.php"
}
