package session

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

const drushCommands = `<?php
namespace Drupal\shop\Drush\Commands;

class ShopCommands {
    public function list(): string {
        return dt('Orders: @count', ['@count' => 3]) . acme_helper();
    }
}
`

// A module's Drush commands know dt(), which Drush defines in a file no
// autoloader names, and not what another package keeps in one.
func TestDrushFunctionsInADrupalSite(t *testing.T) {
	s, root := openProject(t, map[string]string{
		"composer.json":                                    `{"name": "app/app"}`,
		"core/lib/Drupal.php":                              "<?php\nclass Drupal {}\n",
		"vendor/composer/installed.json":                   `{"packages": [{"name": "drush/drush", "install-path": "../drush/drush"}, {"name": "acme/lib", "install-path": "../acme/lib"}]}`,
		"vendor/drush/drush/includes/output.inc":           "<?php\n/**\n * Rudimentary translation system.\n */\nfunction dt($string, $args = []): string {}\n",
		"vendor/acme/lib/includes/helpers.inc":             "<?php\nfunction acme_helper() {}\n",
		"modules/shop/src/Drush/Commands/ShopCommands.php": drushCommands,
	})
	uri := siteURI(root, "modules/shop/src/Drush/Commands/ShopCommands.php")
	at := positionOf(t, drushCommands, "dt('", 1)

	if h := s.Hover().GetHover(uri, drushCommands, at); h == nil || !strings.Contains(h.Contents.Value, "Rudimentary translation system") {
		t.Errorf("hover on dt() = %+v", h)
	}
	loc := s.Analyzer().FindDefinition(uri, drushCommands, at)
	if loc == nil {
		t.Fatal("dt() has no definition")
	}
	if got := locationNames(t, root, []protocol.Location{*loc}); got[0] != "vendor/drush/drush/includes/output.inc:4" {
		t.Errorf("dt() is defined in %s", got[0])
	}
	var labels []string
	for _, item := range s.Completion().GetCompletions(uri, drushCommands, positionOf(t, drushCommands, "dt('", 2)) {
		labels = append(labels, item.Label)
	}
	if !slices.Contains(labels, "dt") {
		t.Errorf("completion after dt offers %v", labels)
	}
	var unknown []string
	for _, d := range s.Analyze(uri, drushCommands) {
		if d.Code == "unknown-function" {
			unknown = append(unknown, d.Message)
		}
	}
	if len(unknown) != 1 || !strings.Contains(unknown[0], "acme_helper") {
		t.Errorf("unknown functions = %v, want only acme_helper", unknown)
	}
}
