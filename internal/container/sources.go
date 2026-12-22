package container

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Tusk-PHP/lsp/internal/config"
	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	frameworkmagento "github.com/Tusk-PHP/lsp/internal/framework/magento"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

type sourcePhase uint8

const (
	phaseLaravelProvider sourcePhase = iota
	// phaseResourceDefaults is the resources a bundle's Configuration.php
	// declares (Sylius' ResourceBundle), which its YAML overrides.
	phaseResourceDefaults
	// phaseSymfonyBundle is the app's bundles' own service configuration,
	// applied first so the app's configuration overrides it.
	phaseSymfonyBundle
	// phaseSymfonyExtension is the parameters a bundle's extension sets in
	// its DependencyInjection code, which the app's configuration overrides.
	phaseSymfonyExtension
	// phaseSymfonyPackageConfig is a YAML file under config/packages, read
	// only for its Messenger configuration.
	phaseSymfonyPackageConfig
	phaseSymfonyServicesYAML
	phaseSymfonyServicesPHP
	// phaseSymfonyPackages is the app's config/packages YAML, read for
	// the resources it configures.
	phaseSymfonyPackages
	phaseSymfonyAttributeAlias
	phaseSymfonyClass
	// phaseDrupalServices is core's and an extension's *.services.yml, and
	// phaseDrupalHook the hook classes Drupal registers without YAML
	// (drupal_services.go).
	phaseDrupalServices
	phaseDrupalHook
	// phaseDrupalProvider is a service provider, read for the services it
	// changes.
	phaseDrupalProvider
)

type contribution interface {
	apply(set *bindingSet)
}

type part struct {
	phase        sourcePhase
	when         when
	contribution contribution
}

type source struct {
	seq   uint64
	parts []part
}

// Analyze reads every file the container bindings come from, and the
// environment they are built in, and replaces what the analyzer knows with
// what it found. An environment that can't be read is reported, and only
// what every environment registers is bound.
func (ca *ContainerAnalyzer) Analyze() error {
	seq := ca.seq.Add(1)
	env, err := ca.readEnvironment()
	bundles, resourceDirs := ca.findBundleDirs()
	ca.bundleDirs.Store(&bundles)
	ca.resourceDirs.Store(&resourceDirs)
	ca.storeAll(seq, env, ca.readAll(seq))
	ca.loadMagentoDI()
	ca.loadMagentoLayouts()
	return err
}

func (ca *ContainerAnalyzer) readEnvironment() (string, error) {
	if config.FeatureFramework(ca.framework) != "symfony" {
		return "", nil
	}
	return frameworksymfony.Environment(ca.rootPath, ca.index.GrammarOf)
}

func (ca *ContainerAnalyzer) isDotenvFile(path string) bool {
	return config.FeatureFramework(ca.framework) == "symfony" && filepath.Dir(path) == filepath.Clean(ca.rootPath) && frameworksymfony.IsDotenvFile(filepath.Base(path))
}

// readAll reads and parses every file the bindings come from. A Symfony
// app's bundles bring hundreds of service files, so they're parsed on one
// worker per CPU.
func (ca *ContainerAnalyzer) readAll(seq uint64) map[string]source {
	var files []sourceFile
	if ca.isDrupal() {
		files = ca.drupalFiles()
	}
	for _, dir := range ca.sourceDirs() {
		filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if phase, ok := ca.phaseOf(path); ok {
				files = append(files, sourceFile{path, phase})
			}
			return nil
		})
	}
	parsed := make([]*source, len(files))
	next := atomic.Int64{}
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(files)) {
		wg.Go(func() {
			for i := int(next.Add(1) - 1); i < len(files); i = int(next.Add(1) - 1) {
				content, err := textpos.ReadText(files[i].path)
				if err != nil {
					continue
				}
				parsed[i] = &source{seq: seq, parts: ca.parse(files[i].phase, files[i].path, content)}
			}
		})
	}
	wg.Wait()
	found := make(map[string]source, len(files))
	for i, src := range parsed {
		if src != nil {
			found[files[i].path] = *src
		}
	}
	return found
}

// sourceFile is a file the bindings are read from, and the phase it's read
// at.
type sourceFile struct {
	path  string
	phase sourcePhase
}

func (ca *ContainerAnalyzer) storeAll(seq uint64, env string, found map[string]source) {
	ca.sourcesMu.Lock()
	defer ca.sourcesMu.Unlock()
	ca.setEnvironment(seq, env)
	for path, src := range ca.sources {
		if _, ok := found[path]; !ok && src.seq < seq {
			delete(ca.sources, path)
		}
	}
	for path, src := range found {
		if current, ok := ca.sources[path]; ok && current.seq > seq {
			continue
		}
		ca.sources[path] = src
	}
	ca.view.Store(ca.rebuild())
	ca.analyzed.Store(true)
}

// Update re-reads the given files after they changed on disk and replaces
// only their contributions to the bindings, rebuilding the merged view once.
// A changed dotenv file reads the environment again. Files the bindings are
// not read from are ignored; a file that no longer exists drops its
// contribution.
func (ca *ContainerAnalyzer) Update(paths ...string) error {
	seq := ca.seq.Add(1)
	changed := make(map[string]source, len(paths))
	var env *string
	var errs []error
	diChanged, layoutsChanged, bundlesChanged := false, false, false
	for _, path := range paths {
		path = filepath.Clean(path)
		bundlesChanged = bundlesChanged || ca.isBundlesFile(path)
		if ca.framework == "magento" && frameworkmagento.IsDIFile(path) {
			diChanged = true
			continue
		}
		if ca.framework == "magento" && frameworkmagento.IsLayoutFile(path) {
			layoutsChanged = true
			continue
		}
		if env == nil && ca.isDotenvFile(path) {
			read, err := ca.readEnvironment()
			if err != nil {
				errs = append(errs, err)
			}
			env = &read
			continue
		}
		path = ca.resourceConfigurationOf(path)
		phase, ok := ca.phaseOf(path)
		if !ok && ca.isDrupal() && ca.isSource(path) {
			// A file read before is gone, or no longer one the bindings
			// come from (its extension's .info.yml went): drop it.
			changed[path] = source{seq: seq}
			continue
		}
		if !ok {
			continue
		}
		src, err := ca.read(seq, path, phase)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		changed[path] = src
	}
	ca.store(seq, env, changed)
	if diChanged {
		ca.loadMagentoDI()
	}
	if layoutsChanged {
		ca.loadMagentoLayouts()
	}
	if bundlesChanged {
		// Other bundles are enabled: read their configuration instead.
		errs = append(errs, ca.Analyze())
	}
	return errors.Join(errs...)
}

// isSource reports whether the bindings are read from path now.
func (ca *ContainerAnalyzer) isSource(path string) bool {
	ca.sourcesMu.Lock()
	defer ca.sourcesMu.Unlock()
	_, ok := ca.sources[path]
	return ok
}

func (ca *ContainerAnalyzer) read(seq uint64, path string, phase sourcePhase) (source, error) {
	src := source{seq: seq}
	content, err := textpos.ReadText(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return source{}, fmt.Errorf("re-read container bindings from %s: %w", path, err)
	default:
		src.parts = ca.parse(phase, path, content)
	}
	return src, nil
}

func (ca *ContainerAnalyzer) store(seq uint64, env *string, changed map[string]source) {
	if len(changed) == 0 && env == nil {
		return
	}
	ca.sourcesMu.Lock()
	defer ca.sourcesMu.Unlock()
	if env != nil {
		ca.setEnvironment(seq, *env)
	}
	for path, src := range changed {
		if current, ok := ca.sources[path]; ok && current.seq > src.seq {
			continue
		}
		ca.sources[path] = src
	}
	ca.view.Store(ca.rebuild())
}

func (ca *ContainerAnalyzer) setEnvironment(seq uint64, env string) {
	if seq < ca.environmentSeq {
		return
	}
	ca.environment, ca.environmentSeq = env, seq
}

// WatchGlobs returns the file watcher globs for sources the editor's PHP
// globs don't cover: a Symfony project's services YAML files and the dotenv
// files its environment is read from, a Magento project's di.xml, layout
// XML and module declarations, and a Drupal site's services files.
func (ca *ContainerAnalyzer) WatchGlobs() []string {
	if ca.isDrupal() {
		return frameworkdrupal.ServicesWatchGlobs()
	}
	if ca.framework == "magento" {
		return append([]string{"**/etc/di.xml", "**/etc/*/di.xml"}, frameworkmagento.LayoutWatchGlobs()...)
	}
	if config.FeatureFramework(ca.framework) != "symfony" {
		return nil
	}
	globs := make([]string, 0, 2*len(symfonyServicesYAMLFiles))
	for _, name := range symfonyServicesYAMLFiles {
		ext := filepath.Ext(name)
		globs = append(globs, "**/config/"+name, "**/config/"+strings.TrimSuffix(name, ext)+"_*"+ext)
	}
	globs = append(globs, "**/config/packages/**/*.yaml", "**/config/packages/**/*.yml")
	globs = append(globs, "**/config/services.xml", "**/config/services_*.xml", "**/config/services/**/*.xml", "**/Resources/config/**/*.xml")
	return append(globs, frameworksymfony.DotenvGlobs()...)
}

func (ca *ContainerAnalyzer) sourceDirs() []string {
	switch config.FeatureFramework(ca.framework) {
	case "laravel":
		return []string{ca.laravelProvidersDir()}
	case "symfony":
		dirs := []string{ca.symfonyConfigDir(), ca.symfonySrcDir()}
		if bundles := ca.bundleDirs.Load(); bundles != nil {
			for _, b := range *bundles {
				// A bundle in src/ is walked with src/.
				if !within(ca.symfonySrcDir(), b.dir) {
					dirs = append(dirs, b.dir)
				}
			}
		}
		if di := ca.resourceDirs.Load(); di != nil {
			for _, dir := range *di {
				if !within(ca.symfonySrcDir(), dir) {
					dirs = append(dirs, dir)
				}
			}
		}
		return dirs
	}
	return nil
}

func (ca *ContainerAnalyzer) laravelProvidersDir() string {
	return filepath.Join(ca.rootPath, "app", "Providers")
}

func (ca *ContainerAnalyzer) symfonyConfigDir() string {
	return filepath.Join(ca.rootPath, "config")
}

func (ca *ContainerAnalyzer) symfonySrcDir() string {
	return filepath.Join(ca.rootPath, "src")
}

var symfonyServicesYAMLFiles = []string{"services.yaml", "services.yml"}

func (ca *ContainerAnalyzer) symfonyConfigFileWhen(path string) when {
	configDir := ca.symfonyConfigDir()
	dir := filepath.Dir(path)
	if filepath.Dir(dir) == filepath.Join(configDir, "packages") {
		return onlyIn(filepath.Base(dir))
	}
	if dir != configDir {
		return when{}
	}
	base := filepath.Base(path)
	if env, ok := strings.CutPrefix(strings.TrimSuffix(base, filepath.Ext(base)), "services_"); ok {
		return onlyIn(env)
	}
	return when{}
}

// isSymfonyServicesYAML reports whether path is config/services.yaml or an
// environment's config/services_<env>.yaml (either with .yml).
func (ca *ContainerAnalyzer) isSymfonyServicesYAML(path string) bool {
	if filepath.Dir(path) != ca.symfonyConfigDir() {
		return false
	}
	base := filepath.Base(path)
	if slices.Contains(symfonyServicesYAMLFiles, base) {
		return true
	}
	ext := filepath.Ext(base)
	env, ok := strings.CutPrefix(strings.TrimSuffix(base, ext), "services_")
	return ok && env != "" && (ext == ".yaml" || ext == ".yml")
}

// isSymfonyServicesXML reports whether path is the app's XML service
// configuration: config/services.xml, an environment's
// config/services_<env>.xml, or a file under config/services/ they import.
func (ca *ContainerAnalyzer) isSymfonyServicesXML(path string) bool {
	if filepath.Ext(path) != ".xml" {
		return false
	}
	configDir := ca.symfonyConfigDir()
	if within(filepath.Join(configDir, "services"), path) {
		return true
	}
	if filepath.Dir(path) != configDir {
		return false
	}
	base := strings.TrimSuffix(filepath.Base(path), ".xml")
	return base == "services" || (strings.HasPrefix(base, "services_") && base != "services_")
}

// parseSymfonyServices reads a services file in YAML or XML.
func (ca *ContainerAnalyzer) parseSymfonyServices(path, content string, phase sourcePhase) []part {
	if filepath.Ext(path) == ".xml" {
		return ca.parseSymfonyServicesXML(path, content, phase)
	}
	return parseSymfonyServicesYAML(path, content)
}

func (ca *ContainerAnalyzer) phaseOf(path string) (sourcePhase, bool) {
	php := filepath.Ext(path) == ".php"
	switch config.FeatureFramework(ca.framework) {
	case "drupal":
		return drupalPhaseOf(path)
	case "laravel":
		if php && within(ca.laravelProvidersDir(), path) {
			return phaseLaravelProvider, true
		}
	case "symfony":
		configDir := ca.symfonyConfigDir()
		if ca.isResourceConfiguration(path) {
			return phaseResourceDefaults, true
		}
		if ca.isExtensionFile(path) {
			return phaseSymfonyExtension, true
		}
		if ca.isPackageConfigYAML(path) {
			return phaseSymfonyPackages, true
		}
		if _, ok := ca.bundleOf(path); ok {
			switch filepath.Ext(path) {
			case ".php", ".yaml", ".yml", ".xml":
				return phaseSymfonyBundle, true
			}
			return 0, false
		}
		switch {
		case ca.isSymfonyServicesYAML(path), ca.isSymfonyServicesXML(path):
			return phaseSymfonyServicesYAML, true
		case php && within(configDir, path):
			return phaseSymfonyServicesPHP, true
		case within(filepath.Join(configDir, "packages"), path) && (filepath.Ext(path) == ".yaml" || filepath.Ext(path) == ".yml"):
			return phaseSymfonyPackageConfig, true
		case php && within(ca.symfonySrcDir(), path):
			return phaseSymfonyClass, true
		}
	}
	return 0, false
}

func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (ca *ContainerAnalyzer) parse(phase sourcePhase, path, content string) []part {
	parts := ca.parseParts(phase, path, content)
	if config.FeatureFramework(ca.framework) == "symfony" {
		parts = withMessenger(path, content, phase, parts)
	}
	return parts
}

func (ca *ContainerAnalyzer) parseParts(phase sourcePhase, path, content string) []part {
	switch phase {
	case phaseSymfonyPackageConfig:
		return nil
	case phaseLaravelProvider:
		return []part{{phase: phase, contribution: ca.parseLaravelProvider(path, content)}}
	case phaseResourceDefaults:
		return ca.parseResourceDefaults(path, content)
	case phaseSymfonyPackages:
		fileWhen := ca.symfonyConfigFileWhen(path)
		return append(parseResourceYAML(path, content, phase, fileWhen), packageParameters(path, content, fileWhen)...)
	case phaseSymfonyExtension:
		parts := ca.parseExtensionParameters(path, content)
		if within(ca.symfonySrcDir(), path) {
			// The app's own classes are services too.
			parts = append(parts, ca.parseSymfonyClasses(path, content)...)
		}
		return parts
	case phaseSymfonyBundle:
		return ca.parseBundleConfig(path, content)
	case phaseSymfonyServicesYAML:
		parts := ca.parseSymfonyServices(path, content, phase)
		if fileWhen := ca.symfonyConfigFileWhen(path); !fileWhen.always() {
			for i := range parts {
				parts[i].when = fileWhen.and(parts[i].when)
			}
		}
		return parts
	case phaseSymfonyServicesPHP:
		return ca.parseSymfonyPHPConfigFile(path, content)
	case phaseDrupalServices:
		return parseDrupalServices(path, content)
	case phaseDrupalHook:
		return ca.parseDrupalHooks(path, content)
	case phaseDrupalProvider:
		return ca.parseDrupalProvider(path, content)
	default:
		return ca.parseSymfonyClasses(path, content)
	}
}

func (ca *ContainerAnalyzer) rebuild() *bindingSet {
	type placed struct {
		path string
		part part
	}
	set := newBindingSet(defaultBindings(ca.framework))
	parts := make([]placed, 0, len(ca.sources))
	for path, src := range ca.sources {
		for _, p := range src.parts {
			if p.when.holds(ca.environment) {
				parts = append(parts, placed{path, p})
			}
		}
	}
	slices.SortStableFunc(parts, func(a, b placed) int {
		return cmp.Or(cmp.Compare(a.part.phase, b.part.phase), compareWalkOrder(a.path, b.path))
	})
	for _, p := range parts {
		p.part.contribution.apply(set)
	}
	set.bindResources()
	set.resolveParents()
	set.resolveAliases()
	if ca.isDrupal() {
		set.forgetAlteredClasses()
	}
	set.indexInjections()
	set.sortParameters()
	set.resolveHandlerTags()
	return set
}

func compareWalkOrder(a, b string) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		switch {
		case a[i] == b[i]:
			continue
		case a[i] == filepath.Separator:
			return -1
		case b[i] == filepath.Separator:
			return 1
		}
		return cmp.Compare(a[i], b[i])
	}
	return cmp.Compare(len(a), len(b))
}

type bindingSet struct {
	bindings   map[string]*ServiceBinding
	configured map[string]bool
	// bundled holds the ids only a bundle's configuration has defined so far.
	bundled map[string]bool
	// resources is what the configuration says about Sylius resources,
	// bound once every source is applied (sylius_resources.go).
	resources *resourceSet
	// parameters are the container parameters by name, and parameterList
	// the same sorted by name once the set is built.
	parameters    map[string]Parameter
	parameterList []Parameter
	// handlerTags are the Messenger handlers tags register, once their
	// parents are resolved from pendingTags, and messenger the Messenger
	// configuration (messenger_tags.go).
	pendingTags []configuredTag
	handlerTags []frameworksymfony.ConfiguredHandler
	messenger   frameworksymfony.MessengerConfig
	// parents are the parent services of the services defined without a
	// class of their own, which take their parent's.
	parents map[string]string
	// altered are the services whose class something other than their
	// definition changes: a decorator, or a Drupal service provider
	// (drupal_services.go).
	altered map[string]bool
	// injections are the service arguments the configuration passes each
	// class's constructor (injected.go).
	injections map[string]map[string]string
}

func newBindingSet(defaults []ServiceBinding) *bindingSet {
	set := &bindingSet{bindings: make(map[string]*ServiceBinding, len(defaults)), configured: make(map[string]bool), bundled: make(map[string]bool), parameters: make(map[string]Parameter), parents: make(map[string]string), altered: make(map[string]bool)}
	for _, b := range defaults {
		set.bindings[b.Abstract] = &b
	}
	return set
}

func (set *bindingSet) resolve(name string, seen map[string]bool) *ServiceBinding {
	if seen[name] {
		return nil
	}
	seen[name] = true
	binding, ok := set.bindings[name]
	if !ok {
		return nil
	}
	if binding.Alias != "" {
		if resolved := set.resolve(binding.Alias, seen); resolved != nil {
			return resolved
		}
	}
	return binding
}

// resolveParents gives each service defined with a parent and no class the
// class of its nearest ancestor that has one.
func (set *bindingSet) resolveParents() {
	for id, parent := range set.parents {
		child := set.bindings[id]
		seen := map[string]bool{id: true}
		for parent != "" && !seen[parent] {
			seen[parent] = true
			if _, inherits := set.parents[parent]; !inherits {
				if b := set.bindings[parent]; b != nil && (b.Concrete != parent || isClassName(parent)) {
					child.Concrete = b.Concrete
				}
				break
			}
			parent = set.parents[parent]
		}
	}
}

func (set *bindingSet) resolveAliases() {
	resolved := make(map[*ServiceBinding]ServiceBinding)
	for serviceID, binding := range set.bindings {
		if binding.Alias == "" || binding.Concrete != binding.Alias {
			continue
		}
		resolved[binding] = *set.resolve(serviceID, map[string]bool{})
	}
	for binding, target := range resolved {
		binding.Concrete = target.Concrete
		binding.Singleton = target.Singleton
		binding.TypeArgs = target.TypeArgs
	}
}

func (set *bindingSet) ensure(serviceID, sourcePath string, pos textpos.Position) *ServiceBinding {
	definition := textpos.Range{
		Start: pos,
		End:   textpos.Position{Line: pos.Line, Character: pos.Character + len(serviceID)},
	}
	if binding, ok := set.bindings[serviceID]; ok {
		if binding.DefinitionURI == "" {
			binding.DefinitionURI = symbols.PathToURI(sourcePath)
			binding.Definition = definition
		}
		if binding.Source == "" {
			binding.Source = sourcePath
		}
		return binding
	}
	binding := &ServiceBinding{
		Abstract:      serviceID,
		Concrete:      serviceID,
		Singleton:     true,
		Source:        sourcePath,
		DefinitionURI: symbols.PathToURI(sourcePath),
		Definition:    definition,
	}
	set.bindings[serviceID] = binding
	return binding
}

type providerBindings []ServiceBinding

func (p providerBindings) apply(set *bindingSet) {
	for _, b := range p {
		set.bindings[b.Abstract] = &b
	}
}

type classBindings []ServiceBinding

func (c classBindings) apply(set *bindingSet) {
	for _, b := range c {
		if _, exists := set.bindings[b.Abstract]; !exists {
			set.bindings[b.Abstract] = &b
		}
	}
}

type sharing uint8

const (
	sharingKept sharing = iota
	sharingShared
	sharingUnshared
)

type serviceDefinition struct {
	id     string
	source string
	at     textpos.Position
	class  string
	alias  string
	// decorates is the service a YAML definition decorates, which it
	// replaces in the container.
	decorates string
	sharing   sharing
	tags      []string
	// parent is the parent service a PHP definition names, and handlerTags
	// its messenger.message_handler tags (messenger_tags.go).
	parent      string
	handlerTags []handlerTag
	// args are the services the configuration passes the constructor
	// (injected.go), and argCount how many positional arguments it has.
	args     map[string]string
	argCount int
	// firstArgument is ServiceBinding.FirstArgument.
	firstArgument string
}

func (d *serviceDefinition) setAlias(target string) {
	d.alias = target
	d.class = cmp.Or(d.class, target)
}

type serviceDefinitions []serviceDefinition

func (defs serviceDefinitions) apply(set *bindingSet) {
	for _, d := range defs {
		if set.bundled[d.id] {
			// The app redefines a bundle's service: it's defined here now.
			delete(set.bundled, d.id)
			if b := set.bindings[d.id]; b != nil {
				b.DefinitionURI, b.Source = "", ""
			}
		}
		set.define(d)
		set.configured[d.id] = true
	}
}

type attributeAliases []serviceDefinition

func (defs attributeAliases) apply(set *bindingSet) {
	for _, d := range defs {
		if !set.configured[d.id] {
			set.define(d)
		}
	}
}

func (set *bindingSet) define(d serviceDefinition) {
	b := set.ensure(d.id, d.source, d.at)
	if d.class != "" {
		b.Concrete = d.class
		delete(set.parents, d.id)
	} else if d.parent != "" {
		// A definition replaces the one before: the class is the parent's.
		b.Concrete = d.id
		set.parents[d.id] = d.parent
	}
	if d.decorates != "" {
		set.altered[d.decorates] = true
	}
	if d.alias != "" {
		b.Alias = d.alias
	}
	switch d.sharing {
	case sharingShared:
		b.Singleton = true
	case sharingUnshared:
		b.Singleton = false
	}
	b.Tags = append(b.Tags, d.tags...)
	if len(d.args) > 0 {
		b.Arguments = d.args
	}
	b.FirstArgument = d.firstArgument
}
