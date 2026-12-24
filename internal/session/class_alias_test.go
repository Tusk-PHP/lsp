package session

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/workspace"
)

// A class only class_alias() declares, as Drupal's
// Drupal\Core\Serialization\Yaml, is the class it stands for everywhere.
func TestAClassAliasIsItsClassInEveryFeature(t *testing.T) {
	ws := workspace.New(workspace.Options{RootPath: t.TempDir(), Framework: "none"})
	s, idx := New(ws, Options{}), ws.Index
	idx.IndexFile("file:///probe/yaml.php", "<?php\nnamespace Lib;\n/** Reads YAML. */\nclass Yaml { public static function decode(string $raw): Node {} public function depth(): int {} }\nclass Node { public string $tag; }\n")
	idx.IndexFile("file:///probe/registry.php", "<?php\nclass Registry { static function aliasesForIde() { class_alias(\\Lib\\Yaml::class, 'Core\\Serialization\\Yaml'); } }\n")
	idx.MarkReady()

	const uri = "file:///probe/use.php"
	src := `<?php
namespace App;
use Core\Serialization\Yaml;
use Core\Serialization\Ya;
function take(\Lib\Yaml $yaml): void {}
function read(string $raw): string {
    $made = new Yaml();
    $made->depth();
    take($made);
    $made->missing();
    Yaml::decode($raw)->tag;
    Yaml::
}
`
	idx.IndexFile(uri, src)
	for _, at := range []struct {
		anchor string
		offset int
		want   string
	}{
		{`Serialization\Yaml;`, 15, "Reads YAML."}, {"new Yaml", 5, "Reads YAML."}, {"depth()", 1, "int"}, {"->tag", 3, "string"},
	} {
		if h := s.Hover().GetHover(uri, src, positionOf(t, src, at.anchor, at.offset)); h == nil || !strings.Contains(h.Contents.Value, at.want) {
			t.Errorf("hover at %q = %+v, want %q", at.anchor, h, at.want)
		}
	}
	complete := func(anchor string) []string {
		var labels []string
		for _, item := range s.Completion().GetCompletions(uri, src, positionOf(t, src, anchor, len(anchor))) {
			labels = append(labels, item.Label)
		}
		return labels
	}
	if got := complete(`use Core\Serialization\Ya;`[:25]); !slices.Contains(got, "Yaml") {
		t.Errorf("the alias completes in its namespace: %v", got)
	}
	if got := complete("    Yaml::\n"[:10]); !slices.Contains(got, "decode") {
		t.Errorf("the alias has the class's members: %v", got)
	}
	var found []string
	for _, f := range s.NativeFindings(uri, src) {
		if f.Code == rule.UnknownClass || f.Code == rule.UnknownMember {
			found = append(found, f.Message)
		}
	}
	if want := []string{"Unknown member 'missing' on 'Yaml'"}; !slices.Equal(found, want) {
		t.Errorf("findings = %v, want %v", found, want)
	}
}
