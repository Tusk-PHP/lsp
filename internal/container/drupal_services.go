package container

import (
	"github.com/Tusk-PHP/lsp/internal/config"
	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A Drupal site's container is read from core's and every extension's
// *.services.yml with the Symfony YAML reader, and from the hook classes
// Drupal 11.1 registers on its own (framework/drupal lists the files).

func (ca *ContainerAnalyzer) isDrupal() bool {
	return ca.framework == "drupal"
}

// drupalFiles lists the files a Drupal site's container is read from, with
// the phase each is read at.
func (ca *ContainerAnalyzer) drupalFiles() []sourceFile {
	services, hooks := frameworkdrupal.ContainerFiles(ca.rootPath)
	files := make([]sourceFile, 0, len(services)+len(hooks))
	for _, path := range services {
		files = append(files, sourceFile{path, phaseDrupalServices})
	}
	for _, path := range hooks {
		files = append(files, sourceFile{path, phaseDrupalHook})
	}
	return files
}

// drupalPhaseOf is the phase a changed file of a Drupal site is read at.
func drupalPhaseOf(path string) (sourcePhase, bool) {
	switch {
	case frameworkdrupal.IsServicesFile(path):
		return phaseDrupalServices, true
	case frameworkdrupal.IsHookFile(path):
		return phaseDrupalHook, true
	}
	return 0, false
}

// parseDrupalServices reads a services file as Symfony's YAML reader does.
func parseDrupalServices(path, content string) []part {
	parts := parseSymfonyServicesYAML(path, content)
	for i := range parts {
		parts[i].phase = phaseDrupalServices
	}
	return parts
}

// parseDrupalHooks registers the classes of a hook file as services named
// by their class, as Drupal's autowiring of src/Hook does. A service the
// YAML defines under the same name keeps its definition.
func (ca *ContainerAnalyzer) parseDrupalHooks(path, content string) []part {
	uri := symbols.PathToURI(path)
	calls := newConfigCalls(content, ca.index.GrammarOf(uri))
	bindings := make(classBindings, 0, len(calls.file.Classes))
	for _, cls := range calls.file.Classes {
		if cls.FullName == "" {
			continue
		}
		bindings = append(bindings, ServiceBinding{Abstract: cls.FullName, Concrete: cls.FullName, Singleton: true, Source: path, DefinitionURI: uri})
	}
	if len(bindings) == 0 {
		return nil
	}
	return []part{{phase: phaseDrupalHook, contribution: bindings}}
}

// IsConfigYAML reports whether uri is a YAML file the container of a
// project of framework is configured in, where service references and
// parameters complete and navigate: a Symfony config file, or a Drupal
// services file.
func IsConfigYAML(framework, uri string) bool {
	switch config.FeatureFramework(framework) {
	case "symfony":
		return frameworksymfony.IsConfigYAML(uri)
	case "drupal":
		return frameworkdrupal.IsServicesYAML(uri)
	}
	return false
}
