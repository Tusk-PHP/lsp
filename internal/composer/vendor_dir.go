package composer

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// VendorDir is the folder Composer installs the packages of the project at
// rootPath in: the one composer.json's config.vendor-dir names, from the root
// unless it is absolute, or vendor/.
func VendorDir(rootPath string) string {
	var manifest struct {
		Config struct {
			VendorDir string `json:"vendor-dir"`
		} `json:"config"`
	}
	data, err := os.ReadFile(filepath.Join(rootPath, "composer.json"))
	if err != nil || json.Unmarshal(data, &manifest) != nil || manifest.Config.VendorDir == "" {
		return filepath.Join(rootPath, "vendor")
	}
	dir := filepath.FromSlash(manifest.Config.VendorDir)
	if filepath.IsAbs(dir) {
		return filepath.Clean(dir)
	}
	return filepath.Join(rootPath, dir)
}
