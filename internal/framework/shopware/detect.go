// Package shopware holds what Tusk PHP knows about Shopware 6. A Shopware
// shop or plugin is a Symfony project as well, so it gets every Symfony
// feature; this package adds what is Shopware's own.
package shopware

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
)

// CorePackages mark a Shopware shop: shopware/production requires
// shopware/core, and shopware/platform is the repository core is split from.
// Other shopware/* packages (the app SDK, the deployment helper) can be
// required by any PHP project and don't count.
var CorePackages = []string{"shopware/core", "shopware/platform"}

// PluginType is the Composer type of a Shopware 6 plugin.
const PluginType = "shopware-platform-plugin"

// PluginDirs are the folders of a shop its own plugins are in, as the
// shopware/production layout places them.
var PluginDirs = []string{"custom/plugins", "custom/static-plugins"}

// composerJSON is the part of a composer.json detection reads.
type composerJSON struct {
	Name    string            `json:"name"`
	Type    string            `json:"type"`
	Require map[string]string `json:"require"`
	Extra   struct {
		PluginClass string `json:"shopware-plugin-class"`
	} `json:"extra"`
}

func readComposer(dir string) (composerJSON, bool) {
	var c composerJSON
	data, err := os.ReadFile(filepath.Join(dir, "composer.json"))
	if err != nil || json.Unmarshal(data, &c) != nil {
		return composerJSON{}, false
	}
	return c, true
}

// isPlugin reports whether a composer.json is a Shopware plugin's.
func (c composerJSON) isPlugin() bool {
	return c.Type == PluginType || c.Extra.PluginClass != ""
}

// Detect reports whether root is a Shopware 6 project: a shop that requires
// Shopware's core, Shopware's own repository, or a plugin opened on its own.
func Detect(root string) bool {
	c, ok := readComposer(root)
	if !ok {
		return false
	}
	if c.isPlugin() {
		return true
	}
	for _, pkg := range CorePackages {
		if _, required := c.Require[pkg]; required || c.Name == pkg {
			return true
		}
	}
	return false
}

// PluginClasses are the plugin classes of the project at root, each a bundle
// of the shop's container: the root's own when it is a plugin opened on its
// own, else those of the plugins under PluginDirs, sorted. A plugin names its
// class in composer.json's extra.shopware-plugin-class.
func PluginClasses(root string) []string {
	if c, ok := readComposer(root); ok && c.isPlugin() {
		if c.Extra.PluginClass == "" {
			return nil
		}
		return []string{c.Extra.PluginClass}
	}
	var classes []string
	for _, dir := range PluginDirs {
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			if c, ok := readComposer(filepath.Join(root, filepath.FromSlash(dir), e.Name())); ok && c.isPlugin() && c.Extra.PluginClass != "" {
				classes = append(classes, c.Extra.PluginClass)
			}
		}
	}
	sort.Strings(classes)
	return classes
}
