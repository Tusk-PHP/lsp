package models

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const editedModelURI = "file:///app/Models/Post.php"

func postWith(body string) string {
	return "<?php\nnamespace App\\Models;\n\nuse Illuminate\\Database\\Eloquent\\Model;\n\nclass Post extends Model\n{\n" + body + "\n}\n"
}

const (
	authorRelation = "    public function author() { return $this->belongsTo(User::class); }"
	editorRelation = "    public function editor() { return $this->belongsTo(User::class); }"
)

func indexPost(source string) *symbols.Index {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/Model.php", reanalyzeBaseModel)
	idx.IndexFile(editedModelURI, source)
	return idx
}

func TestModelAnalysisReadsTheIndexedText(t *testing.T) {
	idx := indexPost(postWith(authorRelation))
	AnalyzeEloquentModels(idx, "", nil)
	if !hasMember(idx, `App\Models\Post`, "$author") {
		t.Error("Post, whose text is only in the editor, has no $author")
	}
}

// A file edited after the analysis read it is left to the analysis of the
// edit: what the old text declared isn't added to the new class.
func TestModelAnalysisLeavesAFileEditedSinceItWasRead(t *testing.T) {
	idx := indexPost(postWith(authorRelation))
	post := idx.Lookup(`App\Models\Post`)
	source := readModelSource(idx, post)
	edited := postWith(editorRelation)
	idx.IndexFile(editedModelURI, edited)
	AnalyzeModelFile(idx, "", "laravel", editedModelURI, edited, nil, nil, &DoctrineRepositories{})

	if _, current := analyzeReadModel(idx, post, source); current {
		t.Error("the text read before the edit counts as current")
	}
	if hasMember(idx, `App\Models\Post`, "$author") {
		t.Error("Post got the relation the edit removed")
	}
	if !hasMember(idx, `App\Models\Post`, "$editor") {
		t.Error("Post lost the relation the edit added")
	}
}

func TestModelAnalysisReportsTheCastsOfEveryModelInAFile(t *testing.T) {
	idx := indexPost(`<?php
namespace App\Models;

use Illuminate\Database\Eloquent\Model;

class Comment extends Model { protected $casts = ['a' => \App\ACast::class]; }
class Post extends Model { protected $casts = ['b' => \App\BCast::class]; }
class Tag extends Model {}
`)
	var got []string
	AnalyzeEloquentModels(idx, "", func(uri string, classes []string) {
		if uri == editedModelURI {
			got = classes
		}
	})
	if want := []string{`App\ACast`, `App\BCast`}; !slices.Equal(got, want) {
		t.Errorf("the file's casts depend on %q, want %q", got, want)
	}
}

// The columns can reach a class between an edit and the analysis of the
// edit. The members the text declares still win, as when they come first.
func TestAnalyzeModelFileOverColumnsAddedFirst(t *testing.T) {
	const source = `    protected $casts = ['paid' => 'boolean'];
    public function getSlugAttribute(): string { return ''; }
    public function author() { return $this->belongsTo(User::class); }`
	schema := &Schema{Source: SchemaSourceLive, Tables: []SchemaTable{{Name: "posts", Columns: []SchemaColumn{
		{Name: "slug", DataType: "int", ColumnType: "int"},
		{Name: "paid", DataType: "int", ColumnType: "int", IsNullable: true},
		{Name: "author", DataType: "int", ColumnType: "int"},
	}}}}
	members := func(idx *symbols.Index) map[string]string {
		out := map[string]string{}
		for _, name := range []string{"$slug", "$paid", "$author"} {
			if sym := idx.Lookup(`App\Models\Post::` + name); sym != nil {
				out[name] = sym.Type.Text() + " | " + sym.DocComment
			}
		}
		return out
	}
	fresh := indexPost(postWith(source))
	AnalyzeModelFile(fresh, "", "laravel", editedModelURI, postWith(source), schema, nil, &DoctrineRepositories{})
	columnsFirst := indexPost(postWith(source))
	InjectDatabaseSchema(columnsFirst, "", "laravel", schema)
	AnalyzeModelFile(columnsFirst, "", "laravel", editedModelURI, postWith(source), schema, nil, &DoctrineRepositories{})

	want, got := members(fresh), members(columnsFirst)
	if len(want) != 3 {
		t.Fatalf("a fresh analysis gives %q", want)
	}
	for name := range want {
		if got[name] != want[name] {
			t.Errorf("%s = %q, want %q", name, got[name], want[name])
		}
	}
}

const editedEntityURI = "file:///app/Entity/Post.php"

func postEntity(body string) string {
	return "<?php\nnamespace App\\Entity;\n\nuse Doctrine\\ORM\\Mapping as ORM;\n\n#[ORM\\Entity]\n#[ORM\\Table(name: 'posts')]\nclass Post\n{\n" + body + "\n}\n"
}

const (
	targetsUser = "    #[ORM\\ManyToOne(targetEntity: User::class)]\n    private $author;"
	targetsTeam = "    #[ORM\\ManyToOne(targetEntity: Team::class)]\n    private $author;"
)

func TestDoctrineAnalysisReadsTheIndexedText(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile(editedEntityURI, postEntity(targetsUser))
	AnalyzeDoctrineEntities(idx, "", &DoctrineRepositories{})
	if author := idx.Lookup(`App\Entity\Post::$author`); author == nil || author.Type.Text() != `?App\Entity\User` {
		t.Errorf("$author = %+v, want ?App\\Entity\\User", author)
	}
	InjectDatabaseSchema(idx, "", "symfony", &Schema{Source: SchemaSourceLive, Tables: []SchemaTable{{
		Name: "posts", Columns: []SchemaColumn{{Name: "title", DataType: "varchar", ColumnType: "varchar(255)"}},
	}}})
	if !hasMember(idx, `App\Entity\Post`, "$title") {
		t.Error("Post, whose text is only in the editor, has no $title")
	}
}

func TestDoctrineAnalysisLeavesAFileEditedSinceItWasRead(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile(editedEntityURI, postEntity(targetsUser))
	commit := readDoctrineEntities(idx, "", editedEntityURI, &DoctrineRepositories{})
	idx.IndexFile(editedEntityURI, postEntity(targetsTeam))
	commit()
	AnalyzeModelFile(idx, "", "symfony", editedEntityURI, postEntity(targetsTeam), nil, nil, &DoctrineRepositories{})
	if author := idx.Lookup(`App\Entity\Post::$author`); author == nil || author.Type.Text() != `?App\Entity\Team` {
		t.Errorf("$author = %+v, want the edit's ?App\\Entity\\Team", author)
	}
}
