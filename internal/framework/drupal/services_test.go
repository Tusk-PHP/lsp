package drupal

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

func parseTree(src string) *ast.File {
	return parser.Parse(src, token.Latest)
}

func relative(t *testing.T, root string, paths []string) []string {
	t.Helper()
	out := make([]string, len(paths))
	for i, path := range paths {
		rel, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = filepath.ToSlash(rel)
	}
	return out
}

// A site's core and extensions, core first, then modules, profiles, themes
// and sites, without test modules, the
// files of sites, dependencies, or a services file no extension owns.
func TestContainerFilesOfSite(t *testing.T) {
	info := "type: module\ncore_version_requirement: ^11\n"
	root := writeTree(t, map[string]string{
		"web/core/lib/Drupal.php":                                   "<?php\n",
		"web/core/core.services.yml":                                "services: {}\n",
		"web/core/lib/Drupal/Core/CoreServiceProvider.php":          "<?php\n",
		"web/core/modules/node/src/NodeServiceProvider.php":         "<?php\n",
		"web/core/modules/node/src/Sub/NotServiceProvider.php":      "<?php\n",
		"web/libraries/x/src/XServiceProvider.php":                  "<?php\n",
		"web/core/modules/node/node.info.yml":                       info,
		"web/core/modules/node/node.services.yml":                   "services: {}\n",
		"web/core/modules/node/src/Hook/NodeHooks.php":              "<?php\n",
		"web/core/modules/node/tests/modules/nt/nt.info.yml":        info,
		"web/core/modules/node/tests/modules/nt/nt.services.yml":    "services: {}\n",
		"web/modules/contrib/token/token.info.yml":                  info,
		"web/modules/contrib/token/token.services.yml":              "services: {}\n",
		"web/modules/contrib/token/modules/tk/tk.info.yml":          info,
		"web/modules/contrib/token/modules/tk/tk.services.yml":      "services: {}\n",
		"web/modules/contrib/token/vendor/x/x.info.yml":             info,
		"web/modules/contrib/token/vendor/x/x.services.yml":         "services: {}\n",
		"web/modules/custom/greet/greet.info.yml":                   info,
		"web/modules/custom/greet/src/Hook/Sub/GreetHooks.php":      "<?php\n",
		"web/modules/custom/greet/src/Plugin/Block/Hello.php":       "<?php\n",
		"web/modules/custom/greet/other.services.yml":               "services: {}\n",
		"web/sites/default/files/cache/cache.info.yml":              info,
		"web/sites/default/files/cache/cache.services.yml":          "services: {}\n",
		"web/sites/example.com/modules/local/local.info.yml":        info,
		"web/sites/example.com/modules/local/local.services.yml":    "services: {}\n",
		"web/themes/contrib/gin/gin.info.yml":                       "type: theme\ncore_version_requirement: ^11\n",
		"web/themes/contrib/gin/gin.services.yml":                   "services: {}\n",
		"vendor/drupal/core/core.services.yml":                      "services: {}\n",
		"web/libraries/somelib/src/Hook/NotAnExtension.php":         "<?php\n",
		"web/modules/custom/greet/node_modules/a/src/Hook/Nope.php": "<?php\n",
	})
	files := ContainerFiles(root)
	services, hooks := files.Services, files.Hooks
	wantServices := []string{
		"web/core/core.services.yml",
		"web/core/modules/node/node.services.yml",
		"web/modules/contrib/token/modules/tk/tk.services.yml",
		"web/modules/contrib/token/token.services.yml",
		"web/themes/contrib/gin/gin.services.yml",
		"web/sites/example.com/modules/local/local.services.yml",
	}
	if got := relative(t, root, services); !reflect.DeepEqual(got, wantServices) {
		t.Errorf("services = %v\nwant %v", got, wantServices)
	}
	wantHooks := []string{"web/core/modules/node/src/Hook/NodeHooks.php", "web/modules/custom/greet/src/Hook/Sub/GreetHooks.php"}
	if got := relative(t, root, hooks); !reflect.DeepEqual(got, wantHooks) {
		t.Errorf("hooks = %v\nwant %v", got, wantHooks)
	}
	wantProviders := []string{"web/core/lib/Drupal/Core/CoreServiceProvider.php", "web/core/modules/node/src/NodeServiceProvider.php"}
	if got := relative(t, root, files.Providers); !reflect.DeepEqual(got, wantProviders) {
		t.Errorf("providers = %v\nwant %v", got, wantProviders)
	}
	for path, want := range map[string]bool{
		"web/core/lib/Drupal/Core/CoreServiceProvider.php":     true,
		"web/core/modules/node/src/NodeServiceProvider.php":    true,
		"web/core/modules/node/src/Sub/NotServiceProvider.php": false,
		"web/libraries/x/src/XServiceProvider.php":             false,
	} {
		if got := IsServiceProviderFile(filepath.Join(root, path)); got != want {
			t.Errorf("IsServiceProviderFile(%s) = %v", path, got)
		}
	}
	if !IsServicesFile(filepath.Join(root, "web/modules/contrib/token/token.services.yml")) || IsServicesFile(filepath.Join(root, "web/modules/custom/greet/other.services.yml")) {
		t.Error("IsServicesFile doesn't tell an extension's services file from another")
	}
	if !IsHookFile(filepath.Join(root, "web/modules/custom/greet/src/Hook/Sub/GreetHooks.php")) || IsHookFile(filepath.Join(root, "web/modules/custom/greet/src/Plugin/Block/Hello.php")) {
		t.Error("IsHookFile doesn't tell a hook class from another")
	}
}

// A module opened on its own reads the core its Composer dependencies
// install.
func TestContainerFilesOfExtension(t *testing.T) {
	info := "type: module\ncore_version_requirement: ^11\n"
	root := writeTree(t, map[string]string{
		"greet.info.yml":                                    info,
		"greet.services.yml":                                "services: {}\n",
		"src/Hook/GreetHooks.php":                           "<?php\n",
		"vendor/drupal/core/core.services.yml":              "services: {}\n",
		"vendor/drupal/core/modules/node/node.info.yml":     info,
		"vendor/drupal/core/modules/node/node.services.yml": "services: {}\n",
		"vendor/acme/lib/lib.info.yml":                      info,
		"vendor/acme/lib/lib.services.yml":                  "services: {}\n",
	})
	files := ContainerFiles(root)
	services, hooks := files.Services, files.Hooks
	want := []string{"vendor/drupal/core/core.services.yml", "vendor/drupal/core/modules/node/node.services.yml", "greet.services.yml"}
	if got := relative(t, root, services); !reflect.DeepEqual(got, want) {
		t.Errorf("services = %v, want %v", got, want)
	}
	if got := relative(t, root, hooks); !reflect.DeepEqual(got, []string{"src/Hook/GreetHooks.php"}) {
		t.Errorf("hooks = %v", got)
	}
}

func TestIsServiceCall(t *testing.T) {
	for code, want := range map[string]bool{
		`\Drupal::service('a')`: true,
		`Drupal::service('a')`:  true,
		`\drupal::SERVICE('a')`: true,
		`\Drupal::get('a')`:     false,
		`\Other::service('a')`:  false,
		`$x::service('a')`:      false,
	} {
		src := "<?php\n" + code + ";\n"
		var got bool
		ast.Walk(parseTree(src), func(n ast.Node) bool {
			if call, ok := n.(*ast.StaticCall); ok {
				got = IsServiceCall(src, call)
			}
			return true
		})
		if got != want {
			t.Errorf("%s: got %v, want %v", code, got, want)
		}
		arg, ok := ast.CallArgAt(parseTree(src), src, uint32(len(src)-5))
		if !ok {
			t.Errorf("%s: no argument at its id", code)
		} else if IsServiceArg(arg) != want {
			t.Errorf("%s: IsServiceArg = %v, want %v", code, !want, want)
		}
	}
}

// Files of other kinds are none of the container's, whatever folder they're
// in, and the watcher sees every services file.
func TestContainerFileKinds(t *testing.T) {
	root := writeTree(t, map[string]string{
		"greet/greet.info.yml":               "type: module\ncore_version_requirement: ^11\n",
		"greet/greet.services.yml":           "services: {}\n",
		"greet/greet.routing.yml":            "{}\n",
		"greet/src/Hook/README.md":           "hooks\n",
		"greet/src/GreetServiceProvider.txt": "",
	})
	at := func(rel string) string { return filepath.Join(root, rel) }
	if IsServicesFile(at("greet/greet.routing.yml")) || !IsServicesFile(at("greet/greet.services.yml")) {
		t.Error("IsServicesFile: a routing file, or not the services file")
	}
	if IsHookFile(at("greet/src/Hook/README.md")) {
		t.Error("IsHookFile: a Markdown file")
	}
	if IsServiceProviderFile(at("greet/src/GreetServiceProvider.txt")) {
		t.Error("IsServiceProviderFile: not a PHP file")
	}
	for uri, want := range map[string]bool{
		"file:///site/web/modules/greet/greet.services.yml": true,
		"file:///site/web/core/core.services.yml":           true,
		"file:///site/web/modules/greet/greet.routing.yml":  false,
		"file:///app/config/services.yaml":                  false,
	} {
		if got := IsServicesYAML(uri); got != want {
			t.Errorf("IsServicesYAML(%s) = %v", uri, got)
		}
	}
	if got := ServicesWatchGlobs(); !reflect.DeepEqual(got, []string{"**/*.services.yml"}) {
		t.Errorf("watch globs = %v", got)
	}
}
