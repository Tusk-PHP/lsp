package models

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const (
	postRepositoryURI = "file:///src/Repository/PostRepository.php"
	postEntityURI     = "file:///src/Entity/Post.php"
	postRepositoryFQN = `App\Repository\PostRepository`

	postRepositorySource = `<?php
namespace App\Repository;

class PostRepository
{
    public function findBySlug(string $slug): ?string { return null; }
}
`
	repositoryPost = `<?php
namespace App\Entity;

use App\Repository\PostRepository;
use Doctrine\ORM\Mapping as ORM;

#[ORM\Entity(repositoryClass: PostRepository::class)]
class Post
{
    #[ORM\Column]
    private string $title;

    #[ORM\Column]
    private string $slug;
}
`
)

func analyzedRepository(t *testing.T) (*symbols.Index, *DoctrineRepositories) {
	t.Helper()
	idx := symbols.NewIndex()
	idx.IndexFile(postRepositoryURI, postRepositorySource)
	idx.IndexFile(postEntityURI, repositoryPost)
	repositories := &DoctrineRepositories{}
	for _, uri := range []string{postRepositoryURI, postEntityURI} {
		AnalyzeModelFile(idx, "", "symfony", uri, idx.GetFileSource(uri), nil, nil, repositories)
	}
	return idx, repositories
}

// editSymfonyFile indexes source as uri's new text and analyses it again.
func editSymfonyFile(idx *symbols.Index, repositories *DoctrineRepositories, uri, source string, schema *Schema) {
	idx.IndexFile(uri, source)
	AnalyzeModelFile(idx, "", "symfony", uri, source, schema, nil, repositories)
}

func TestEditingARepositoryKeepsItsFinders(t *testing.T) {
	root := t.TempDir()
	idx := symbols.NewIndex()
	repositoryURI, entityURI := writeAndIndex(t, idx, root, "PostRepository.php", postRepositorySource), writeAndIndex(t, idx, root, "Post.php", repositoryPost)
	repositories := &DoctrineRepositories{}
	AnalyzeDoctrineEntities(idx, root, repositories)

	finders := []string{"find", "findAll", "findBy", "findOneBy", "count", "findByTitle", "findOneByTitle", "countByTitle"}
	for _, name := range finders {
		if !hasMember(idx, postRepositoryFQN, name) {
			t.Fatalf("the analysis gave PostRepository no %s", name)
		}
	}

	edited := postRepositorySource + "\n"
	idx.IndexFile(repositoryURI, edited)
	if hasMember(idx, postRepositoryFQN, "findByTitle") {
		t.Fatal("re-indexing an edit kept a finder; this test no longer covers the bug")
	}
	AnalyzeModelFile(idx, root, "symfony", repositoryURI, edited, nil, nil, repositories)
	for _, name := range finders {
		if !hasMember(idx, postRepositoryFQN, name) {
			t.Errorf("after the edit, PostRepository has no %s", name)
		}
	}
	if find := idx.Lookup(postRepositoryFQN + "::findOneByTitle"); find == nil || find.ReturnType.Text() != `?App\Entity\Post` || find.URI != repositoryURI {
		t.Errorf("findOneByTitle = %+v, want one that returns ?App\\Entity\\Post", find)
	}
	if own := idx.Lookup(postRepositoryFQN + "::findBySlug"); own == nil || own.IsVirtual() {
		t.Errorf("findBySlug = %+v, want the repository's own method", own)
	}

	// Analysing everything again starts from the files the index has.
	idx.RemoveFile(entityURI)
	AnalyzeDoctrineEntities(idx, root, repositories)
	if got := repositories.entitiesOf(postRepositoryFQN); len(got) != 0 {
		t.Errorf("after an analysis without the entity, PostRepository serves %q", got)
	}
}

func TestARepositoryDeclaredAfterItsEntityGetsItsFinders(t *testing.T) {
	idx, repositories := symbols.NewIndex(), &DoctrineRepositories{}
	editSymfonyFile(idx, repositories, postEntityURI, repositoryPost, nil)
	editSymfonyFile(idx, repositories, postRepositoryURI, postRepositorySource, nil)
	if !hasMember(idx, postRepositoryFQN, "findByTitle") {
		t.Error("PostRepository has no findByTitle")
	}
}

func TestEditingARepositoryFollowsItsEntity(t *testing.T) {
	tests := []struct {
		name   string
		change func(idx *symbols.Index, repositories *DoctrineRepositories)
		want   []string
		absent []string
	}{
		{"a renamed property", func(idx *symbols.Index, repositories *DoctrineRepositories) {
			editSymfonyFile(idx, repositories, postEntityURI, strings.Replace(repositoryPost, "$title", "$headline", 1), nil)
		}, []string{"find", "findByHeadline"}, []string{"findByTitle"}},
		{"another repository class", func(idx *symbols.Index, repositories *DoctrineRepositories) {
			editSymfonyFile(idx, repositories, postEntityURI, strings.ReplaceAll(repositoryPost, "PostRepository", "OtherRepository"), nil)
		}, nil, []string{"find", "findByTitle"}},
		{"no longer an entity", func(idx *symbols.Index, repositories *DoctrineRepositories) {
			editSymfonyFile(idx, repositories, postEntityURI, "<?php\nnamespace App\\Entity;\nclass Post { private $title; }\n", nil)
		}, nil, []string{"find", "findByTitle"}},
		{"a removed file", func(idx *symbols.Index, repositories *DoctrineRepositories) {
			idx.RemoveFile(postEntityURI)
			repositories.Forget(postEntityURI)
		}, nil, []string{"find", "findByTitle"}},
		{"a class gone from the index", func(idx *symbols.Index, _ *DoctrineRepositories) {
			idx.RemoveFile(postEntityURI)
		}, nil, []string{"find", "findByTitle"}},
		{"a column only the database has", func(idx *symbols.Index, repositories *DoctrineRepositories) {
			schema := &Schema{Source: SchemaSourceLive, Tables: []SchemaTable{{Name: "post", Columns: []SchemaColumn{{Name: "legacy_flag", DataType: "tinyint"}}}}}
			editSymfonyFile(idx, repositories, postEntityURI, repositoryPost, schema)
			if !hasMember(idx, `App\Entity\Post`, "$legacy_flag") {
				t.Error("Post has no $legacy_flag; this test no longer covers the column")
			}
		}, []string{"find", "findByTitle"}, []string{"findByLegacy_flag"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idx, repositories := analyzedRepository(t)
			tt.change(idx, repositories)
			editSymfonyFile(idx, repositories, postRepositoryURI, postRepositorySource+"\n", nil)
			for _, name := range tt.want {
				if !hasMember(idx, postRepositoryFQN, name) {
					t.Errorf("PostRepository has no %s", name)
				}
			}
			for _, name := range tt.absent {
				if hasMember(idx, postRepositoryFQN, name) {
					t.Errorf("PostRepository has %s", name)
				}
			}
		})
	}
}

// Two entities can name one repository class. The finders come from both, in
// the order the analysis of the whole project adds them.
func TestEditingARepositoryOfTwoEntities(t *testing.T) {
	const pageURI = "file:///src/Entity/Page.php"
	page := strings.NewReplacer("class Post\n", "class Page\n", "$title", "$path").Replace(repositoryPost)
	idx, repositories := analyzedRepository(t)
	editSymfonyFile(idx, repositories, pageURI, page, nil)
	edit := func(comment string) {
		editSymfonyFile(idx, repositories, postRepositoryURI, postRepositorySource+comment, nil)
	}

	edit("// one\n")
	for _, name := range []string{"findByTitle", "findByPath"} {
		if !hasMember(idx, postRepositoryFQN, name) {
			t.Errorf("PostRepository has no %s", name)
		}
	}
	if find := idx.Lookup(postRepositoryFQN + "::find"); find == nil || find.ReturnType.Text() != `?App\Entity\Page` {
		t.Errorf("find = %+v, want the first entity's, Page", find)
	}

	idx.RemoveFile(pageURI)
	repositories.Forget(pageURI)
	edit("// two\n")
	if hasMember(idx, postRepositoryFQN, "findByPath") || !hasMember(idx, postRepositoryFQN, "findByTitle") {
		t.Error("removing Page should leave Post's finders only")
	}
}

func TestDoctrineRepositoriesKeepsNothingOfForgottenFiles(t *testing.T) {
	_, repositories := analyzedRepository(t)
	repositories.Forget(postEntityURI)
	repositories.Forget("file:///never/seen.php")
	if len(repositories.byFile) != 0 || len(repositories.byRepository) != 0 {
		t.Errorf("kept %v and %v", repositories.byFile, repositories.byRepository)
	}
}

func writeAndIndex(t *testing.T, idx *symbols.Index, root, name, source string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	uri := symbols.PathToURI(path)
	idx.IndexFile(uri, source)
	return uri
}
