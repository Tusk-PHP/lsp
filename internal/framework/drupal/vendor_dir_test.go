package drupal

import (
	"reflect"
	"testing"
)

// An extension opened on its own has core in the vendor-dir it configures,
// and the other packages there aren't extensions of the project.
func TestContainerFilesOfExtensionWithAConfiguredVendorDir(t *testing.T) {
	const info = "type: module\ncore_version_requirement: ^11\n"
	root := writeTree(t, map[string]string{
		"composer.json":                          `{"config": {"vendor-dir": "packages"}}`,
		"greet.info.yml":                         info,
		"greet.services.yml":                     "services: {}\n",
		"packages/drupal/core/core.services.yml": "services: {}\n",
		"packages/acme/lib/lib.info.yml":         info,
		"packages/acme/lib/lib.services.yml":     "services: {}\n",
	})
	want := []string{"packages/drupal/core/core.services.yml", "greet.services.yml"}
	if got := relative(t, root, ContainerFiles(root).Services); !reflect.DeepEqual(got, want) {
		t.Errorf("services = %v, want %v", got, want)
	}
}
