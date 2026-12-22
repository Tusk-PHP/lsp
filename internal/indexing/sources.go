package indexing

import (
	"path/filepath"
	"slices"
	"strings"
)

// SourceExtensions are the extensions of the PHP sources the server reads:
// `.php` files and `.phtml` templates (Magento, Zend Framework and others keep
// their views in .phtml).
var SourceExtensions = []string{".php", ".phtml"}

// DrupalSourceExtensions are the other extensions Drupal keeps PHP in:
// procedural hooks in <module>.module and <theme>.theme, install and update
// hooks in .install, helpers in .inc, install profiles in .profile and theme
// engines in .engine. Elsewhere .inc and .install mean other things, so only
// a Drupal project reads them.
var DrupalSourceExtensions = []string{".module", ".install", ".theme", ".inc", ".profile", ".engine"}

// Sources are the extensions a project's PHP sources have: SourceExtensions,
// and in a Drupal project DrupalSourceExtensions too.
type Sources struct {
	drupal bool
}

// SourcesFor is the sources of a project of framework (the detected or
// configured one).
func SourcesFor(framework string) Sources {
	return Sources{drupal: framework == "drupal"}
}

// Extensions lists the extensions, each with its dot.
func (s Sources) Extensions() []string {
	if s.drupal {
		return append(slices.Clone(SourceExtensions), DrupalSourceExtensions...)
	}
	return SourceExtensions
}

// Has reports whether a path or URI is one of the sources, by its extension.
// Matching ignores case.
func (s Sources) Has(path string) bool {
	if IsPHPSource(path) {
		return true
	}
	if !s.drupal {
		return false
	}
	return hasExtension(path, DrupalSourceExtensions)
}

// IsPHPSource reports whether a path or URI is PHP source in any project,
// by its extension (one of SourceExtensions). Matching ignores case.
func IsPHPSource(path string) bool {
	return hasExtension(path, SourceExtensions)
}

func hasExtension(path string, exts []string) bool {
	for _, ext := range exts {
		if len(path) >= len(ext) && strings.EqualFold(path[len(path)-len(ext):], ext) {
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

// IsYAML reports whether a path or URI is a YAML file (.yaml or .yml). It is
// never indexed or checked as PHP; frameworks answer some requests on it.
func IsYAML(path string) bool {
	return hasExtension(path, yamlExtensions)
}

// IsTwig reports whether a path or URI is a Twig template (.twig). It is
// never indexed or checked as PHP; Symfony's providers answer some requests
// on it.
func IsTwig(path string) bool {
	return hasExtension(path, twigExtensions)
}

var twigExtensions = []string{".twig"}

var yamlExtensions = []string{".yaml", ".yml"}
