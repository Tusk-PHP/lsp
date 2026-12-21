package drupal

import (
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// Drupal's service container is built from core's core.services.yml and the
// <extension>.services.yml beside each extension's .info.yml, in Symfony's
// YAML format. Which modules are enabled is in the database
// (core.extension), which Tusk PHP doesn't read: every extension present is
// read. Since Drupal 11.1 a module's hook classes, in its src/Hook folder,
// are services too, registered by class name and autowired with no YAML.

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
)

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
// project at root: core's core.services.yml and every extension's
// <name>.services.yml, then the PHP files of every extension's src/Hook
// folder. It reads a site's web root, or a module, theme or profile opened on
// its own with the core its Composer dependencies install. Walk order is
// kept, so the caller applies them in the order Drupal would.
func ContainerFiles(root string) (services, hooks []string) {
	var bases []string
	if docRoot, ok := DocRoot(root); ok {
		for _, dir := range extensionRoots {
			bases = append(bases, filepath.Join(docRoot, dir))
		}
	} else {
		// An extension, or a folder of them, opened on its own: the core it
		// requires is in vendor/drupal/core.
		bases = append(bases, filepath.Join(root, "vendor", "drupal", "core"), root)
	}
	// extensions are the extensions found, by folder and name, and
	// extensionDirs their folders.
	extensions, extensionDirs := make(map[string]bool), make(map[string]bool)
	var candidates, hookCandidates []string
	for _, base := range bases {
		filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				// vendor/ is skipped below root, never the base itself.
				if path != base && slices.Contains(skippedDirs, name) {
					return filepath.SkipDir
				}
				return nil
			}
			switch {
			case strings.HasSuffix(name, infoSuffix):
				extensions[filepath.Join(filepath.Dir(path), strings.TrimSuffix(name, infoSuffix))] = true
				extensionDirs[filepath.Dir(path)] = true
			case strings.HasSuffix(name, servicesSuffix):
				candidates = append(candidates, path)
			case strings.HasSuffix(name, ".php") && hookFolder(path) != "":
				hookCandidates = append(hookCandidates, path)
			}
			return nil
		})
	}
	for _, path := range candidates {
		if filepath.Base(path) == coreServices || extensions[strings.TrimSuffix(path, servicesSuffix)] {
			services = append(services, path)
		}
	}
	for _, path := range hookCandidates {
		if extensionDirs[filepath.Dir(filepath.Dir(hookFolder(path)))] {
			hooks = append(hooks, path)
		}
	}
	return services, hooks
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
