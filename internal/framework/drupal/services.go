package drupal

import (
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"

	"github.com/Tusk-PHP/lsp/internal/composer"
)

// Drupal's service container is built from core's core.services.yml and the
// <extension>.services.yml beside each extension's .info.yml, in Symfony's
// YAML format. Which modules are enabled is in the database
// (core.extension), which Tusk PHP doesn't read: every extension present is
// read. Since Drupal 11.1 a module's hook classes, in its src/Hook folder,
// are services too, registered by class name and autowired with no YAML.
// An extension's service provider, src/<Name>ServiceProvider.php, and core's
// CoreServiceProvider may change a service's class in code.

// ServiceClass and ServiceMethod are the static call that fetches a service
// from the global container: \Drupal::service('id').
const (
	ServiceClass  = "Drupal"
	ServiceMethod = "service"
)

const (
	servicesSuffix = ".services.yml"
	infoSuffix     = ".info.yml"
	// coreServices is core's own services file, in core/.
	coreServices = "core.services.yml"
	// providerSuffix ends the name of a service provider's file, in an
	// extension's src/ folder; coreProvider is core's, in core/lib.
	providerSuffix = "ServiceProvider.php"
	coreProvider   = "core/lib/Drupal/Core/CoreServiceProvider.php"
)

// Files are the files Drupal's container is built from, each in walk order.
type Files struct {
	// Services are core's core.services.yml and every extension's
	// <name>.services.yml.
	Services []string
	// Hooks are the PHP files of every extension's src/Hook folder.
	Hooks []string
	// Providers are core's and every extension's service provider.
	Providers []string
}

// ServicesWatchGlobs are the file watcher globs for the services files.
func ServicesWatchGlobs() []string {
	return []string{"**/*" + servicesSuffix}
}

// extensionRoots are the folders of a site's web root that hold core and
// extensions. sites/ holds a multisite's own modules and themes.
var extensionRoots = []string{"core", "modules", "profiles", "themes", "sites"}

// skippedDirs are folders no extension that is part of the site is in: test
// modules (which Drupal itself only finds when running tests), dependencies
// and front-end packages, and the files folder sites keep uploads in.
var skippedDirs = []string{"tests", "vendor", "node_modules", "files", ".git"}

// ContainerFiles lists the files Drupal's container is built from in the
// project at root. It reads a site's web root, or a module, theme or profile
// opened on its own with the core its Composer dependencies install. Walk
// order is kept, so the caller applies them in the order Drupal would.
func ContainerFiles(root string) Files {
	// extensions are the extensions found, by folder and name, and
	// extensionDirs their folders.
	extensions, extensionDirs := make(map[string]bool), make(map[string]bool)
	var candidates, hookCandidates, providerCandidates []string
	walkExtensionFiles(root, skippedDirs, func(path string, d fs.DirEntry) {
		switch name := d.Name(); {
		case strings.HasSuffix(name, infoSuffix):
			extensions[filepath.Join(filepath.Dir(path), strings.TrimSuffix(name, infoSuffix))] = true
			extensionDirs[filepath.Dir(path)] = true
		case strings.HasSuffix(name, servicesSuffix):
			candidates = append(candidates, path)
		case strings.HasSuffix(name, ".php") && hookFolder(path) != "":
			hookCandidates = append(hookCandidates, path)
		case strings.HasSuffix(name, providerSuffix):
			providerCandidates = append(providerCandidates, path)
		}
	})
	var files Files
	for _, path := range candidates {
		if filepath.Base(path) == coreServices || extensions[strings.TrimSuffix(path, servicesSuffix)] {
			files.Services = append(files.Services, path)
		}
	}
	for _, path := range hookCandidates {
		if extensionDirs[filepath.Dir(filepath.Dir(hookFolder(path)))] {
			files.Hooks = append(files.Hooks, path)
		}
	}
	for _, path := range providerCandidates {
		if isCoreProvider(path) || isExtensionProvider(path, extensionDirs) {
			files.Providers = append(files.Providers, path)
		}
	}
	return files
}

// walkExtensionFiles calls visit for each file of core and the extensions of
// the project at root: a site's web root, or a module, theme or profile
// opened on its own, with the core its Composer dependencies install. Folders
// named in skipped aren't entered.
func walkExtensionFiles(root string, skipped []string, visit func(path string, d fs.DirEntry)) {
	var bases []string
	vendorDir := composer.VendorDir(root)
	if docRoot, ok := DocRoot(root); ok {
		for _, dir := range extensionRoots {
			bases = append(bases, filepath.Join(docRoot, dir))
		}
	} else {
		// An extension, or a folder of them, opened on its own: the core it
		// requires is among its Composer packages.
		bases = append(bases, filepath.Join(vendorDir, "drupal", "core"), root)
	}
	for _, base := range bases {
		filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if !d.IsDir() {
				visit(path, d)
				return nil
			}
			// The packages are skipped below root, never the base itself.
			if path != base && (path == vendorDir || slices.Contains(skipped, d.Name())) {
				return filepath.SkipDir
			}
			return nil
		})
	}
}

// isCoreProvider reports whether path is core's CoreServiceProvider.php.
func isCoreProvider(path string) bool {
	return strings.HasSuffix(filepath.ToSlash(path), "/"+coreProvider) || filepath.ToSlash(path) == coreProvider
}

// isExtensionProvider reports whether path is a service provider in the
// src/ folder of one of extensionDirs.
func isExtensionProvider(path string, extensionDirs map[string]bool) bool {
	src := filepath.Dir(path)
	return filepath.Base(src) == "src" && extensionDirs[filepath.Dir(src)]
}

// IsServiceProviderFile reports whether path is core's or an extension's
// service provider.
func IsServiceProviderFile(path string) bool {
	if !strings.HasSuffix(path, providerSuffix) {
		return false
	}
	if isCoreProvider(path) {
		return true
	}
	src := filepath.Dir(path)
	if filepath.Base(src) != "src" {
		return false
	}
	entries, err := filepath.Glob(filepath.Join(filepath.Dir(src), "*"+infoSuffix))
	return err == nil && len(entries) > 0
}

// hookFolder is the src/Hook folder path is in, or "".
func hookFolder(path string) string {
	sep := string(filepath.Separator)
	marker := sep + "src" + sep + "Hook" + sep
	i := strings.LastIndex(path, marker)
	if i < 0 {
		return ""
	}
	return path[:i+len(marker)-1]
}

// IsServicesFile reports whether path is a services file Drupal's
// container reads: core's core.services.yml, or an extension's
// <name>.services.yml beside its <name>.info.yml.
func IsServicesFile(path string) bool {
	name := filepath.Base(path)
	if !strings.HasSuffix(name, servicesSuffix) {
		return false
	}
	return name == coreServices || isFile(strings.TrimSuffix(path, servicesSuffix)+infoSuffix)
}

// IsServicesYAML reports whether uri, or a path, names a services file by
// its name, as the YAML features check before answering in it.
func IsServicesYAML(uri string) bool {
	return strings.HasSuffix(uri, servicesSuffix)
}

// IsHookFile reports whether path is a PHP file in an extension's src/Hook
// folder, whose classes are services.
func IsHookFile(path string) bool {
	if !strings.HasSuffix(path, ".php") {
		return false
	}
	folder := hookFolder(path)
	if folder == "" {
		return false
	}
	extension := filepath.Dir(filepath.Dir(folder))
	entries, err := filepath.Glob(filepath.Join(extension, "*"+infoSuffix))
	return err == nil && len(entries) > 0
}

// IsServiceCall reports whether call is \Drupal::service(…), which returns
// the service its first argument names.
func IsServiceCall(src string, call *ast.StaticCall) bool {
	name, ok := call.Class.(*ast.ConstFetch)
	if !ok {
		return false
	}
	class := strings.TrimPrefix(name.Bounds().Text(src), `\`)
	return token.EqualFold(class, ServiceClass) && token.EqualFold(ast.MethodName(src, call), ServiceMethod)
}

// IsServiceArg reports whether arg is the service id of \Drupal::service().
func IsServiceArg(arg ast.CallArg) bool {
	return arg.Static && arg.Index == 0 && !arg.InArray && token.EqualFold(arg.Class, ServiceClass) && token.EqualFold(arg.Method, ServiceMethod)
}
