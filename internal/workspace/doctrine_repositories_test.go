package workspace

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const finderRepository = `<?php
namespace App\Repository;
class PostRepository {}
`

const finderEntity = `<?php
namespace App\Entity;

use App\Repository\PostRepository;
use Doctrine\ORM\Mapping as ORM;

#[ORM\Entity(repositoryClass: PostRepository::class)]
class Post
{
    #[ORM\Column]
    private string $title;
}
`

func TestEditingADoctrineRepositoryKeepsItsFinders(t *testing.T) {
	root := t.TempDir()
	write := func(name, source string) (path, uri string) {
		path = filepath.Join(root, "src", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		return path, symbols.PathToURI(path)
	}
	repositoryPath, repositoryURI := write("Repository/PostRepository.php", finderRepository)
	_, entityURI := write("Entity/Post.php", finderEntity)
	cfg := config.DefaultConfig()
	off := false
	cfg.DatabaseEnabled = &off
	ws := New(Options{RootPath: root, Framework: "symfony", Config: cfg, Logger: log.New(io.Discard, "", 0), BuiltinProfile: symbols.BuiltinProfile{PHPVersion: "8.3"}})
	ws.Index.IndexFile(repositoryURI, finderRepository)
	ws.Index.IndexFile(entityURI, finderEntity)
	ws.AnalyzeModels()
	hasFinder := func() bool { return ws.Index.Lookup(`App\Repository\PostRepository::findByTitle`) != nil }
	if !hasFinder() {
		t.Fatal("the analysis gave PostRepository no findByTitle")
	}

	ws.IndexFile(repositoryURI, finderRepository+"\n")
	if !hasFinder() {
		t.Error("an edit in the editor dropped findByTitle")
	}

	write("Repository/PostRepository.php", finderRepository+"\n// saved\n")
	if _, err := ws.Refresh(Refresh{Paths: []string{repositoryPath}}); err != nil {
		t.Fatal(err)
	}
	if !hasFinder() {
		t.Error("an edit on disk dropped findByTitle")
	}

	ws.RemoveFile(repositoryURI)
	ws.IndexFile(repositoryURI, finderRepository)
	if !hasFinder() {
		t.Error("the repository made again has no findByTitle")
	}

	// The class stays known from another file, but no entity names the
	// repository any more.
	ws.RemoveFile(entityURI)
	ws.Index.IndexFile("file:///src/Other.php", "<?php\nnamespace App\\Entity;\nclass Post { private $title; }\n")
	ws.IndexFile(repositoryURI, finderRepository+"\n")
	if hasFinder() {
		t.Error("PostRepository still has findByTitle after its entity's file was removed")
	}
}
