package container

import (
	"path/filepath"

	frameworkmagento "github.com/Tusk-PHP/lsp/internal/framework/magento"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// Magento's layout XML says which block renders each template, and the
// template's `$block` is that block: the container reads the layout files
// with di.xml and types `$block` from them (resolve.Engine.TemplateVar).

// loadMagentoLayouts reads the project's layout XML when it's a Magento
// project, serialized with the di.xml loads.
func (ca *ContainerAnalyzer) loadMagentoLayouts() {
	if ca.framework != "magento" {
		return
	}
	ca.magentoMu.Lock()
	defer ca.magentoMu.Unlock()
	ca.magentoLayouts.Store(frameworkmagento.LoadLayouts(ca.rootPath))
}

// MagentoLayouts is what the project's layout XML says; nil unless the
// project is Magento and has been analyzed.
func (ca *ContainerAnalyzer) MagentoLayouts() *frameworkmagento.Layouts {
	if ca == nil {
		return nil
	}
	return ca.magentoLayouts.Load()
}

// magentoTemplateVar types `$block` in a template as the blocks layout XML
// renders it with: a virtual type as the class it's made from, and only
// classes the index knows, so a block class from a module that isn't
// installed doesn't become a type nothing can be looked up on.
func (ca *ContainerAnalyzer) magentoTemplateVar(_ *resolve.Resolver, uri, name string) resolve.ResolvedType {
	if name != "$block" {
		return resolve.ResolvedType{}
	}
	path, err := symbols.URIToPath(uri)
	if err != nil || filepath.Ext(path) != ".phtml" {
		return resolve.ResolvedType{}
	}
	classes := ca.MagentoLayouts().BlockClasses(path)
	if len(classes) == 0 {
		return resolve.ResolvedType{}
	}
	di := ca.MagentoDI()
	parts := make([]resolve.ResolvedType, 0, len(classes))
	for _, class := range classes {
		class = di.ConcreteType(class)
		if sym := ca.index.Lookup(class); sym != nil {
			parts = append(parts, resolve.ResolvedType{FQN: sym.FQN})
		}
	}
	return resolve.MakeUnion(parts, false)
}
