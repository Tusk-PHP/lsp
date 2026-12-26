package analyzer

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/models"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// assertRenames renames what is at marker in uri and checks the whole text of
// every file afterwards: replace holds, in pairs, what changes in sources.
func assertRenames(t *testing.T, a *Analyzer, sources map[string]string, uri, marker, newName string, replace map[string][]string) {
	t.Helper()
	read := func(u string) string { return sources[u] }
	pos := positionOf(t, sources[uri], marker)
	if a.PrepareRename(uri, sources[uri], pos) == nil {
		t.Errorf("%q: rename isn't offered", marker)
	}
	edit, err := a.Rename(t.Context(), uri, sources[uri], pos, newName, read)
	if edit == nil {
		t.Fatalf("%q: no rename: %v", marker, err)
	}
	for u := range edit.Changes {
		if replace[u] == nil {
			t.Errorf("%q: %s is edited: %+v", marker, u, edit.Changes[u])
		}
	}
	for u, pairs := range replace {
		want := strings.NewReplacer(pairs...).Replace(sources[u])
		if got := applyEdits(sources[u], edit.Changes[u]); got != want {
			t.Errorf("%q: %s is\n%s\nwant\n%s", marker, u, got, want)
		}
	}
}

func assertNoRename(t *testing.T, a *Analyzer, sources map[string]string, uri, marker, newName string) {
	t.Helper()
	pos := positionOf(t, sources[uri], marker)
	if got := a.PrepareRename(uri, sources[uri], pos); got != nil {
		t.Errorf("%q: rename is offered: %+v", marker, got)
	}
	if edit, _ := a.Rename(t.Context(), uri, sources[uri], pos, newName, func(u string) string { return sources[u] }); edit != nil {
		t.Errorf("%q: got edits %+v", marker, edit.Changes)
	}
}

const (
	imageURI = "file:///Image.php"
	drawURI  = "file:///draw.php"
)

func imageSources() map[string]string {
	return map[string]string{
		imageURI: `<?php

/**
 * @method string getWidth()
 * @property-read int $size
 * @property-write int|string $size
 */
class Image {}
class Photo extends Image { public function getWidth() { return ''; } }
`,
		drawURI: `<?php
function draw(Image $image, Photo $photo) {
    $image->getWidth();
    $photo->getWidth();
    return $image->size;
}
`,
	}
}

func TestRenameOfADocMemberRenamesItsTag(t *testing.T) {
	sources := imageSources()
	a, _ := setupRenameAnalyzer(sources)
	width := map[string][]string{imageURI: {"getWidth", "width"}, drawURI: {"getWidth", "width"}}
	assertRenames(t, a, sources, drawURI, "getWidth();\n    $photo", "width", width)
	assertRenames(t, a, sources, imageURI, "getWidth()\n", "width", width) // from the tag
	// From a real method that overrides it too.
	assertRenames(t, a, sources, imageURI, "getWidth() {", "width", width)
	// Each tag of the property.
	size := map[string][]string{imageURI: {"$size", "$bytes"}, drawURI: {"size", "bytes"}}
	assertRenames(t, a, sources, drawURI, "size;", "bytes", size)
	assertRenames(t, a, sources, drawURI, "size;", "$bytes", size)
}

func TestRenameOfARealMemberRenamesTheTagsThatDescribeIt(t *testing.T) {
	const uri = "file:///base.php"
	sources := map[string]string{
		uri: `<?php
class Base { public function getWidth() { return 1; } public int $size = 1; }
/** @method int getWidth() */
class Child extends Base {}
/**
 * @method int getwidth() described on the class that has it
 * @property int $size
 */
class Both { public function getWidth() { return 1; } public $size; }
/** @method int getSize() */
class Sized { const getSize = 1; }
echo Sized::getSize;
`,
		// Nothing but its tag names the member.
		"file:///tag.php":   "<?php\n/** @method int getWidth() */\nclass Tag extends Base {}\n",
		"file:///other.php": "<?php\n/** @method int getWidth() */\nclass Other {}\n",
	}
	a, _ := setupRenameAnalyzer(sources)
	assertRenames(t, a, sources, uri, "getWidth() { return 1; } public int", "width", map[string][]string{
		uri:               {"function getWidth() { return 1; } public int", "function width() { return 1; } public int", "/** @method int getWidth", "/** @method int width"},
		"file:///tag.php": {"getWidth", "width"},
	})
	assertRenames(t, a, sources, uri, "getWidth() { return 1; } public $size", "width", map[string][]string{
		uri: {"function getWidth() { return 1; } public $size", "function width() { return 1; } public $size", "getwidth", "width"},
	})
	assertRenames(t, a, sources, uri, "$size; }", "$bytes", map[string][]string{
		uri: {"public $size", "public $bytes", "@property int $size", "@property int $bytes"},
	})
	// A constant shares no name with a method.
	assertRenames(t, a, sources, uri, "getSize = 1", "SIZE", map[string][]string{
		uri: {"const getSize", "const SIZE", "Sized::getSize", "Sized::SIZE"},
	})
}

func TestReferencesAndDefinitionOfADocMemberPointToItsTag(t *testing.T) {
	sources := imageSources()
	a, read := setupRenameAnalyzer(sources)
	pos := positionOf(t, sources[drawURI], "getWidth();\n    $photo")
	if got := a.FindDefinition(drawURI, sources[drawURI], pos); got == nil || got.URI != imageURI || got.Range.Start != positionOf(t, sources[imageURI], "getWidth") {
		t.Errorf("definition: %+v", got)
	}
	refs := a.FindAllReferences(drawURI, sources[drawURI], pos, read)
	if len(refs) != 4 || !slices.ContainsFunc(refs, func(l protocol.Location) bool {
		return l.URI == imageURI && l.Range.Start == positionOf(t, sources[imageURI], "getWidth")
	}) {
		t.Errorf("references: %+v", refs)
	}
}

const (
	postURI   = "file:///Post.php"
	blogURI   = "file:///blog.php"
	helperURI = "file:///_ide_helper_models.php"
)

func modelSources() map[string]string {
	return map[string]string{
		"file:///Eloquent.php": `<?php
namespace Illuminate\Database\Eloquent { abstract class Model {} }
namespace Illuminate\Database\Eloquent\Relations { abstract class Relation {} class HasMany extends Relation {} }
namespace Illuminate\Database\Eloquent\Casts { class Attribute {} }
`,
		postURI: `<?php
namespace App;
use Illuminate\Database\Eloquent\Casts\Attribute;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\HasMany;
/** @property-read array $tags */
class Post extends Model {
    public function comments(): HasMany { return $this->hasMany(Post::class); }
    public function tags(): HasMany { return $this->hasMany(Post::class); }
    protected function slug(): Attribute { return new Attribute; }
    public function getFullNameAttribute(): string { return ''; }
}
`,
		blogURI: `<?php
namespace App;
function blog(Post $post) {
    $post->comments;
    $post->comments()->get();
    $post->tags;
    $post->tags()->get();
    $post->slug;
    $post->full_name;
    $post->email;
    $post->helped;
}
`,
	}
}

func setupModels(t *testing.T, sources map[string]string) *Analyzer {
	t.Helper()
	a, _ := setupRenameAnalyzer(sources)
	models.AnalyzeEloquentModels(a.index, "", nil)
	a.index.AddVirtualMember(`App\Post`, &symbols.Symbol{Name: "$email", FQN: `App\Post::$email`, Kind: symbols.KindProperty, URI: postURI, Flags: symbols.FlagVirtual, DocComment: "(database column)"})
	a.index.IndexIDEHelperFile(helperURI, "<?php\nnamespace App;\n/**\n * @property int $helped\n * @property-read array $comments\n */\nclass Post {}\n")
	return a
}

func TestRenameIsRefusedForAMemberNoCodeNames(t *testing.T) {
	sources := modelSources()
	a := setupModels(t, sources)
	for _, name := range []string{"email", "full_name", "helped"} {
		assertNoRename(t, a, sources, blogURI, name+";", "other")
	}
	// Nor is the top of the model's file one of its references.
	for _, ref := range a.FindAllReferences(blogURI, sources[blogURI], positionOf(t, sources[blogURI], "email;"), func(u string) string { return sources[u] }) {
		if ref.URI != blogURI {
			t.Errorf("reference of a column at %+v", ref)
		}
	}
}

func TestRenameOfARelationRenamesItsMethodAndProperty(t *testing.T) {
	sources := modelSources()
	a := setupModels(t, sources)
	for relation, tag := range map[string]string{"comments": "", "tags": "$tags"} {
		post := []string{"function " + relation, "function renamed"}
		if tag != "" {
			post = append(post, tag, "$renamed")
		}
		want := map[string][]string{postURI: post, blogURI: {relation, "renamed"}}
		assertRenames(t, a, sources, blogURI, relation+";", "renamed", want)
		assertRenames(t, a, sources, blogURI, relation+"()", "renamed", want)
		assertRenames(t, a, sources, postURI, relation+"()", "renamed", want)
	}
}

func TestRenameOfARelationNeedsBothNamesFree(t *testing.T) {
	sources := modelSources()
	a := setupModels(t, sources)
	for _, marker := range []string{"comments;", "comments()"} {
		for _, taken := range []string{"email", "tags"} {
			edit, err := a.Rename(t.Context(), blogURI, sources[blogURI], positionOf(t, sources[blogURI], marker), taken, nil)
			if edit != nil || err == nil || !strings.Contains(err.Error(), "already declared") {
				t.Errorf("%s to %s: edit %v, error %v", marker, taken, edit, err)
			}
		}
	}
}

func TestRenameOfAnAccessorKeepsBothNamesTheSameWord(t *testing.T) {
	sources := modelSources()
	a := setupModels(t, sources)
	want := map[string][]string{postURI: {"slug", "url"}, blogURI: {"slug", "url"}}
	assertRenames(t, a, sources, blogURI, "slug;", "url", want)
	assertRenames(t, a, sources, postURI, "slug()", "url", want)
	// fullSlug() would be read as full_slug.
	for _, name := range []string{"full_slug", "fullSlug"} {
		edit, err := a.Rename(t.Context(), blogURI, sources[blogURI], positionOf(t, sources[blogURI], "slug;"), name, nil)
		if edit != nil || err == nil || !strings.Contains(err.Error(), "accessor") {
			t.Errorf("to %s: edit %v, error %v", name, edit, err)
		}
	}
}

func TestRenameOfASharedParameterLeavesDocMethodsAlone(t *testing.T) {
	const uri = "file:///p.php"
	sources := map[string]string{uri: `<?php
class Base { public function scale(int $by) { return $by; } }
/** @method int scale(int $by) */
class Child extends Base {}
`}
	a, read := setupRenameAnalyzer(sources)
	edit, err := a.Rename(t.Context(), uri, sources[uri], positionOf(t, sources[uri], "$by) {"), "$factor", read)
	if edit == nil {
		t.Fatal(err)
	}
	if got, want := applyEdits(sources[uri], edit.Changes[uri]), strings.Replace(sources[uri], "$by) { return $by", "$factor) { return $factor", 1); got != want || len(slices.Collect(maps.Keys(edit.Changes))) != 1 {
		t.Errorf("got\n%s", got)
	}
}
