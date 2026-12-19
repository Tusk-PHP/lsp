package container

import (
	"os"
	"path/filepath"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/framework/shopware"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A Symfony app's bundles register services in their own configuration:
// FrameworkBundle registers form.factory in Resources/config/form.php.
// Their directories are found from the classes config/bundles.php enables,
// through the index, so vendor/ is never walked. Their registrations rank
// below the app's own configuration, which can override them.

// bundleDir is a bundle's configuration folder and the environments the
// bundle is enabled in.
type bundleDir struct {
	dir  string
	when when
}

// findBundleDirs lists the configuration folders of the bundles the app
// enables, and their DependencyInjection folders that declare their
// configuration (Sylius resources). Bundles whose class isn't indexed are
// skipped.
func (ca *ContainerAnalyzer) findBundleDirs() ([]bundleDir, []string) {
	if config.FeatureFramework(ca.framework) != "symfony" {
		return nil, nil
	}
	var dirs []bundleDir
	var classFiles []string
	bundles := frameworksymfony.Bundles(ca.rootPath, ca.index.GrammarOf)
	if ca.framework == "shopware" {
		// A shop loads its plugins from the database, not bundles.php: each
		// plugin under custom/, or the plugin opened on its own, is a bundle
		// in every environment.
		for _, class := range shopware.PluginClasses(ca.rootPath) {
			bundles = append(bundles, frameworksymfony.Bundle{Class: class, All: true})
		}
	}
	for _, b := range bundles {
		sym := ca.index.Lookup(b.Class)
		if sym == nil || !sym.Kind.IsClassLike() {
			continue
		}
		path, err := symbols.URIToPath(sym.URI)
		if err != nil {
			continue
		}
		classFiles = append(classFiles, path)
		var w when
		if !b.All {
			w = onlyIn(b.In...)
		}
		if len(b.NotIn) > 0 {
			w = w.and(notIn(b.NotIn...))
		}
		for _, dir := range frameworksymfony.BundleConfigDirs(path) {
			if info, err := os.Stat(dir); err == nil && info.IsDir() && filepath.Clean(dir) != filepath.Clean(ca.symfonyConfigDir()) {
				dirs = append(dirs, bundleDir{dir: dir, when: w})
			}
		}
	}
	return dirs, resourceDIDirs(classFiles)
}

// bundleOf is the bundle configuration folder path is in.
func (ca *ContainerAnalyzer) bundleOf(path string) (bundleDir, bool) {
	dirs := ca.bundleDirs.Load()
	if dirs == nil {
		return bundleDir{}, false
	}
	for _, b := range *dirs {
		if within(b.dir, path) {
			return b, true
		}
	}
	return bundleDir{}, false
}

// isBundlesFile reports whether path is config/bundles.php, whose change
// changes which bundles' configuration is read.
func (ca *ContainerAnalyzer) isBundlesFile(path string) bool {
	return config.FeatureFramework(ca.framework) == "symfony" && path == filepath.Join(ca.symfonyConfigDir(), "bundles.php")
}

// parseBundleConfig reads a bundle's PHP, YAML or XML service file, at the bundle
// phase and only in the environments the bundle is enabled in.
func (ca *ContainerAnalyzer) parseBundleConfig(path, content string) []part {
	b, _ := ca.bundleOf(path)
	var parts []part
	switch filepath.Ext(path) {
	case ".php":
		parts = ca.parseSymfonyPHPConfigFile(path, content)
	case ".xml":
		parts = ca.parseSymfonyServicesXML(path, content, phaseSymfonyBundle)
	default:
		parts = parseSymfonyServicesYAML(path, content)
		parts = append(parts, parseResourceYAML(path, content, phaseSymfonyBundle, when{})...)
	}
	for i := range parts {
		parts[i].phase = phaseSymfonyBundle
		parts[i].when = parts[i].when.and(b.when)
		if defs, ok := parts[i].contribution.(serviceDefinitions); ok {
			parts[i].contribution = bundleDefinitions(defs)
		}
	}
	return parts
}

// bundleDefinitions are a bundle's service registrations. The app's own
// definition of the same id later replaces where it's defined, not only its
// class, so go to definition lands on the app's.
type bundleDefinitions serviceDefinitions

func (defs bundleDefinitions) apply(set *bindingSet) {
	serviceDefinitions(defs).apply(set)
	for _, d := range defs {
		set.bundled[d.id] = true
	}
}
