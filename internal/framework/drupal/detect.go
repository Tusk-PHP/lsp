// Package drupal holds what Tusk PHP knows about Drupal.
package drupal

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ComposerPackages are the Composer packages that mark a project as a Drupal
// site when no other framework claims it: core itself, the metapackages a
// site installs it from, and Drupal CMS. drupal/core-dev is usually a
// development requirement of a module or a site.
var ComposerPackages = []string{
	"drupal/core",
	"drupal/core-recommended",
	"drupal/core-dev",
	"drupal/cms",
}

// ComposerTypes are the Composer package types of Drupal extensions, the
// types composer/installers places in a site's modules, themes, profiles and
// recipes folders.
var ComposerTypes = []string{
	"drupal-module",
	"drupal-theme",
	"drupal-profile",
	"drupal-recipe",
	"drupal-custom-module",
	"drupal-custom-theme",
	"drupal-custom-profile",
}

// docRoots are the folders a site's web root is usually in, after the one
// composer.json names: drupal/recommended-project uses web/, Acquia docroot/,
// some hosts html/ or public/; a site installed from a tarball has core/ at
// the top level.
var docRoots = []string{"", "web", "docroot", "html", "public"}

// infoBytes is how much of a .info.yml file is read: they're a few lines.
const infoBytes = 64 << 10

// IsSite reports whether root is a Drupal site: core's lib/Drupal.php is in
// its web root.
func IsSite(root string) bool {
	_, ok := DocRoot(root)
	return ok
}

// DocRoot returns the site's web root, the folder that holds core/, modules/
// and themes/, as an absolute path, and whether root is a Drupal site at all.
// It is the folder composer.json's extra.drupal-scaffold.locations.web-root
// names when that holds core, otherwise the first of root, web/, docroot/,
// html/ and public/ that does.
func DocRoot(root string) (string, bool) {
	candidates := docRoots
	if web := scaffoldWebRoot(root); web != "" {
		candidates = append([]string{web}, docRoots...)
	}
	for _, dir := range candidates {
		path := filepath.Join(root, dir)
		if isFile(filepath.Join(path, "core", "lib", "Drupal.php")) {
			return path, true
		}
	}
	return "", false
}

// scaffoldWebRoot reads the web root composer.json gives Drupal's scaffold
// plugin, relative to root, or "" when it names none or one outside root.
func scaffoldWebRoot(root string) string {
	data, err := os.ReadFile(filepath.Join(root, "composer.json"))
	if err != nil {
		return ""
	}
	var composer struct {
		Extra struct {
			Scaffold struct {
				Locations struct {
					WebRoot string `json:"web-root"`
				} `json:"locations"`
			} `json:"drupal-scaffold"`
		} `json:"extra"`
	}
	if json.Unmarshal(data, &composer) != nil {
		return ""
	}
	web := filepath.Clean(filepath.FromSlash(composer.Extra.Scaffold.Locations.WebRoot))
	if web == "." || filepath.IsAbs(web) || web == ".." || strings.HasPrefix(web, ".."+string(filepath.Separator)) {
		return ""
	}
	return web
}

// IsExtension reports whether root is a module, theme or profile opened on its
// own: a <name>.info.yml at its top level declares that type and the Drupal
// versions it supports.
func IsExtension(root string) bool {
	entries, err := os.ReadDir(root)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".info.yml") {
			continue
		}
		if isExtensionInfo(filepath.Join(root, entry.Name())) {
			return true
		}
	}
	return false
}

// isExtensionInfo reports whether an .info.yml file describes a Drupal
// extension: its top-level type is module, theme or profile, and it says which
// Drupal it is for, with core_version_requirement (8.7.7 and later), core
// (8.x) or, in core's own extensions, version: VERSION.
func isExtensionInfo(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var extensionType, forDrupal bool
	scanner := bufio.NewScanner(io.LimitReader(f, infoBytes))
	for scanner.Scan() {
		key, value, ok := topLevelEntry(scanner.Text())
		if !ok {
			continue
		}
		switch key {
		case "type":
			extensionType = value == "module" || value == "theme" || value == "profile"
		case "core_version_requirement", "core":
			forDrupal = forDrupal || value != ""
		case "version":
			forDrupal = forDrupal || value == "VERSION"
		}
	}
	return extensionType && forDrupal
}

// topLevelEntry splits a YAML line holding a top-level scalar: "key: value",
// without indentation, with the value's quotes and any trailing comment
// removed.
func topLevelEntry(line string) (key, value string, ok bool) {
	if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' {
		return "", "", false
	}
	key, value, ok = strings.Cut(line, ":")
	if !ok {
		return "", "", false
	}
	value = strings.TrimSpace(value)
	if value != "" && (value[0] == '\'' || value[0] == '"') {
		if end := strings.IndexByte(value[1:], value[0]); end >= 0 {
			value = value[1 : end+1]
		}
	} else if i := strings.Index(value, " #"); i >= 0 {
		value = strings.TrimSpace(value[:i])
	}
	return strings.TrimSpace(key), value, true
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
