package container

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// Sylius' ResourceBundle registers sylius.repository.<name>,
// sylius.factory.<name>, sylius.manager.<name> and
// sylius.controller.<name> for every resource a bundle configures, at
// compile time. They are bound from where the resources are configured:
// the defaults a bundle's DependencyInjection/Configuration.php declares
// (phaseResourceDefaults, first), the YAML of the app's bundles (their
// Resources/config, which holds Sylius' own app configuration) and the
// app's config/packages (phaseSymfonyPackages, last), each overriding the
// classes the ones before configured. The ids are bound once every
// source has been applied, and never over a service a file defines.

// Classes ResourceBundle uses when a resource doesn't configure one.
const (
	resourceDefaultRepository = `Sylius\Bundle\ResourceBundle\Doctrine\ORM\EntityRepository`
	resourceDefaultFactory    = `Sylius\Resource\Factory\Factory`
	resourceDefaultController = `Sylius\Bundle\ResourceBundle\Controller\ResourceController`
	resourceORMManager        = `Doctrine\ORM\EntityManagerInterface`
)

// resourceDIDirs lists the DependencyInjection folders of the bundles the
// app enables, beside the bundle class: their Configuration.php may declare
// Sylius resources, and their extension sets parameters (parameters.go).
func resourceDIDirs(bundleClassFiles []string) []string {
	var dirs []string
	for _, file := range bundleClassFiles {
		dir := filepath.Join(filepath.Dir(file), "DependencyInjection")
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// resourceConfigurationOf is the Configuration.php next to an enabled
// bundle's *Extension.php, whose application name its resources take, or
// path itself.
func (ca *ContainerAnalyzer) resourceConfigurationOf(path string) string {
	if !strings.HasSuffix(path, "Extension.php") {
		return path
	}
	configuration := filepath.Join(filepath.Dir(path), "Configuration.php")
	if !ca.isResourceConfiguration(configuration) {
		return path
	}
	return configuration
}

// isResourceConfiguration reports whether path is the Configuration.php of
// an enabled bundle's DependencyInjection folder.
// isExtensionFile reports whether path is PHP code in an enabled bundle's
// DependencyInjection folder other than its Configuration.php: its extension.
func (ca *ContainerAnalyzer) isExtensionFile(path string) bool {
	dirs := ca.resourceDirs.Load()
	if dirs == nil || filepath.Ext(path) != ".php" || filepath.Base(path) == "Configuration.php" {
		return false
	}
	for _, dir := range *dirs {
		if within(dir, path) {
			return true
		}
	}
	return false
}

func (ca *ContainerAnalyzer) isResourceConfiguration(path string) bool {
	dirs := ca.resourceDirs.Load()
	if dirs == nil || filepath.Base(path) != "Configuration.php" {
		return false
	}
	for _, dir := range *dirs {
		if filepath.Dir(path) == dir {
			return true
		}
	}
	return false
}

// isPackageConfigYAML reports whether path is a YAML file of the app's
// config/packages, or of one environment's folder in it.
func (ca *ContainerAnalyzer) isPackageConfigYAML(path string) bool {
	switch filepath.Ext(path) {
	case ".yaml", ".yml":
	default:
		return false
	}
	packages := filepath.Join(ca.symfonyConfigDir(), "packages")
	dir := filepath.Dir(path)
	return dir == packages || filepath.Dir(dir) == packages
}

// parseResourceDefaults reads a bundle's Configuration.php with its
// extension, the *Extension.php beside it that registers the resources.
func (ca *ContainerAnalyzer) parseResourceDefaults(path, content string) []part {
	extensions, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "*Extension.php"))
	for _, ext := range extensions {
		src, err := textpos.ReadText(ext)
		if err != nil {
			continue
		}
		b, ok := frameworksymfony.ParseResourceBundle(content, src, ca.index.GrammarOf(symbols.PathToURI(path)))
		if ok {
			bundle, _ := ca.bundleOfDI(path)
			return []part{{phase: phaseResourceDefaults, when: bundle, contribution: resourceDefaults{bundle: b, source: path}}}
		}
	}
	return nil
}

// bundleOfDI is when the bundle whose DependencyInjection folder holds
// path is enabled.
func (ca *ContainerAnalyzer) bundleOfDI(path string) (when, bool) {
	dirs := ca.bundleDirs.Load()
	if dirs == nil {
		return when{}, false
	}
	bundleRoot := filepath.Dir(filepath.Dir(path))
	for _, b := range *dirs {
		if within(bundleRoot, b.dir) {
			return b.when, true
		}
	}
	return when{}, false
}

// parseResourceYAML reads the resources a YAML configuration file
// configures, one part per `when@<env>` block, in the given phase.
func parseResourceYAML(path, content string, phase sourcePhase, w when) []part {
	if !strings.Contains(content, "resources") && !strings.Contains(content, "driver") {
		return nil
	}
	var parts []part
	for _, c := range frameworksymfony.ParseResourceYAML(content) {
		pw := w
		if c.Env != "" {
			pw = pw.and(onlyIn(c.Env))
		}
		parts = append(parts, part{phase: phase, when: pw, contribution: resourceConfig{config: c, source: path}})
	}
	return parts
}

// resourceSet is what the configuration says about resources so far.
type resourceSet struct {
	// applications maps a bundle's configuration key to the application
	// name its resources are registered under; drivers to its driver.
	applications map[string]string
	drivers      map[string]string
	entries      map[string]*resourceEntry
	order        []string
}

// resourceEntry is a resource's classes and where it's configured last.
type resourceEntry struct {
	alias, name string
	path        []string
	key         string
	classes     map[string]string
	source      string
	at          textpos.Position
}

func (set *bindingSet) resourceSet() *resourceSet {
	if set.resources == nil {
		set.resources = &resourceSet{applications: map[string]string{}, drivers: map[string]string{}, entries: map[string]*resourceEntry{}}
	}
	return set.resources
}

func (rs *resourceSet) merge(alias, source string, r frameworksymfony.Resource) {
	key := alias + "|" + r.Name
	e := rs.entries[key]
	if e == nil {
		e = &resourceEntry{alias: alias, name: r.Name, path: r.Path, classes: map[string]string{}}
		rs.entries[key] = e
		rs.order = append(rs.order, key)
	}
	for k, v := range r.Classes {
		e.classes[k] = strings.TrimPrefix(v, `\`)
	}
	e.source, e.at, e.key = source, r.At, r.Key
}

// resourceDefaults is a bundle's Configuration.php.
type resourceDefaults struct {
	bundle frameworksymfony.ResourceBundle
	source string
}

func (d resourceDefaults) apply(set *bindingSet) {
	rs := set.resourceSet()
	rs.applications[d.bundle.Alias] = d.bundle.Application
	if d.bundle.Driver != "" {
		rs.drivers[d.bundle.Alias] = d.bundle.Driver
	}
	for _, r := range d.bundle.Defaults {
		rs.merge(d.bundle.Alias, d.source, r)
	}
}

// resourceConfig is one bundle's resources as a YAML file configures them.
type resourceConfig struct {
	config frameworksymfony.ResourceConfig
	source string
}

func (c resourceConfig) apply(set *bindingSet) {
	rs := set.resourceSet()
	if c.config.Driver != "" {
		rs.drivers[c.config.Alias] = c.config.Driver
	}
	for _, r := range c.config.Resources {
		rs.merge(c.config.Alias, c.source, r)
	}
}

// bindResources binds the services ResourceBundle registers for every
// resource whose application is known: the bundle's extension names it, or
// sylius_resource's own resources name it (app.book). A class that is a
// %parameter% other than a resource's own model parameter, or a default for
// a driver other than Doctrine ORM, binds nothing.
func (set *bindingSet) bindResources() {
	rs := set.resources
	if rs == nil {
		return
	}
	models := make(map[string]*resourceEntry, len(rs.entries))
	type target struct {
		app, name string
		e         *resourceEntry
	}
	targets := make([]target, 0, len(rs.order))
	templates := map[string][]*resourceEntry{}
	for _, key := range rs.order {
		if e := rs.entries[key]; slices.Contains(e.path, "*") {
			templates[e.alias] = append(templates[e.alias], e)
		}
	}
	for _, key := range rs.order {
		e := rs.entries[key]
		if slices.Contains(e.path, "*") {
			continue
		}
		app, name := rs.applications[e.alias], e.name
		if app == "" {
			if e.alias != "sylius_resource" {
				continue
			}
			var ok bool
			if app, name, ok = strings.Cut(name, "."); !ok || app == "" || name == "" {
				continue
			}
		}
		models[app+"."+name] = e
		targets = append(targets, target{app, name, e})
	}
	for _, t := range targets {
		classes := t.e.classes
		for _, tpl := range templates[t.e.alias] {
			if !matchesTemplate(t.e.path, tpl.path) {
				continue
			}
			// The prototype's defaults fill what the configuration leaves
			// out.
			classes = maps.Clone(classes)
			for k, v := range tpl.classes {
				if _, set := classes[k]; !set {
					classes[k] = v
				}
			}
		}
		driver, known := rs.drivers[t.e.alias]
		if !known && t.e.alias == "sylius_resource" {
			driver = frameworksymfony.DriverDoctrineORM
		}
		orm := driver == frameworksymfony.DriverDoctrineORM
		model := resourceClass(classes["model"], models)
		var typeArgs []string
		if model != "" {
			typeArgs = []string{model}
		}
		bind := func(kind, class string, args []string) {
			if class == "" {
				return
			}
			id := t.app + "." + kind + "." + t.name
			if _, defined := set.bindings[id]; defined {
				return
			}
			set.bindings[id] = &ServiceBinding{
				Abstract:      id,
				Concrete:      class,
				Singleton:     true,
				Source:        t.e.source,
				DefinitionURI: symbols.PathToURI(t.e.source),
				Definition:    textpos.Range{Start: t.e.at, End: textpos.Position{Line: t.e.at.Line, Character: t.e.at.Character + len(t.e.key)}},
				TypeArgs:      args,
			}
		}
		if repo, ok := classes["repository"]; ok {
			bind("repository", resourceClass(repo, models), typeArgs)
		} else if orm {
			bind("repository", resourceDefaultRepository, typeArgs)
		}
		if factory, ok := classes["factory"]; ok {
			bind("factory", resourceClass(factory, models), typeArgs)
		} else {
			bind("factory", resourceDefaultFactory, typeArgs)
		}
		if orm {
			bind("manager", resourceORMManager, nil)
		}
		if controller, ok := classes["controller"]; ok {
			bind("controller", resourceClass(controller, models), nil)
		} else {
			bind("controller", resourceDefaultController, nil)
		}
	}
}

// matchesTemplate reports whether a resource's path is one a prototype's
// defaults apply to: as long, with the same key wherever the prototype's
// isn't "*".
func matchesTemplate(path, template []string) bool {
	if len(path) != len(template) {
		return false
	}
	for i, k := range template {
		if k != "*" && k != path[i] {
			return false
		}
	}
	return true
}

// resourceClass is a configured class: a class name, or the model
// parameter ResourceBundle sets for a resource (%sylius.model.order.class%)
// followed to that resource's model; "" for any other parameter.
func resourceClass(value string, models map[string]*resourceEntry) string {
	for range 8 {
		param, ok := strings.CutPrefix(value, "%")
		if !ok {
			return value
		}
		param, ok = strings.CutSuffix(param, "%")
		if !ok {
			return ""
		}
		app, rest, _ := strings.Cut(param, ".model.")
		name, ok := strings.CutSuffix(rest, ".class")
		e := models[app+"."+name]
		if !ok || e == nil {
			return ""
		}
		value = e.classes["model"]
	}
	return ""
}
