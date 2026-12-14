package container

import (
	frameworkmagento "github.com/Tusk-PHP/lsp/internal/framework/magento"
)

// Magento's dependency injection is configured in di.xml, which the
// container reads apart from the bindings: its preferences type the members
// code calls through an interface, and its mentions of classes are
// references to them.

// loadMagentoDI reads the project's di.xml files when it's a Magento
// project. Loads are serialized, so a slower earlier load can't replace a
// newer one.
func (ca *ContainerAnalyzer) loadMagentoDI() {
	if ca.framework != "magento" {
		return
	}
	ca.magentoMu.Lock()
	defer ca.magentoMu.Unlock()
	ca.magentoDI.Store(frameworkmagento.LoadDI(ca.rootPath))
}

// MagentoDI is what the project's di.xml files say; nil unless the project
// is Magento and has been analyzed.
func (ca *ContainerAnalyzer) MagentoDI() *frameworkmagento.DIConfig {
	if ca == nil {
		return nil
	}
	return ca.magentoDI.Load()
}

// preferences gives the classes di.xml prefers for an interface.
func (ca *ContainerAnalyzer) preferences(fqn string) []string {
	return ca.MagentoDI().Preferences(fqn)
}
