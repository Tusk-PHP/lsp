package models

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// ModelRelationsOf must give, for every model, exactly the entries of the
// project-wide ModelRelations whose SourceModel is that model.
func TestModelRelationsOfMatchesFilteredProjectRelations(t *testing.T) {
	idx := symbols.NewIndex()
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		idx.IndexFile(symbols.PathToURI(path), content)
	}
	write("Model.php", `<?php
namespace Illuminate\Database\Eloquent;
abstract class Model {}
`)
	write("Relations.php", `<?php
namespace Illuminate\Database\Eloquent\Relations;
class HasMany {}
class BelongsTo {}
`)
	write("User.php", `<?php
namespace App\Models;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\HasMany;

class User extends Model {
    public function posts(): HasMany { return $this->hasMany(Post::class); }
    public function roles() { return $this->belongsToMany(Role::class); }
    public function avatar() { return $this->morphOne(Image::class, 'imageable'); }
    public function name() { return 'not a relation'; }
}
`)
	write("Post.php", `<?php
namespace App\Models;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

class Post extends Model {
    public function author(): BelongsTo { return $this->belongsTo(User::class); }
    public function images() { return $this->morphMany(Image::class, 'imageable'); }
    public function comments() { return $this->hasMany(Comment::class); }
}

class Comment extends Model {
    public function post() { return $this->belongsTo(Post::class); }
}
`)
	write("Image.php", `<?php
namespace App\Models;
use Illuminate\Database\Eloquent\Model;

class Image extends Model {
    public function imageable() { return $this->morphTo(); }
}

class Role extends Model {
    public function users() { return $this->belongsToMany(User::class); }
}
`)
	write("Service.php", `<?php
namespace App\Services;

class Service {
    public function posts() { return $this->hasMany(\App\Models\Post::class); }
}
`)

	all := ModelRelations(idx, dir, "laravel")
	if len(all) < 8 {
		t.Fatalf("fixture yields too few relations to compare: %v", all)
	}
	fqns := []string{`App\Services\Service`, `App\Models\Missing`, `Illuminate\Database\Eloquent\Model`}
	for _, model := range ModelClasses(idx, dir, "laravel") {
		fqns = append(fqns, model.FQN)
	}
	for _, fqn := range fqns {
		if got, want := ModelRelationsOf(idx, dir, "laravel", fqn), filterRelations(all, fqn); !reflect.DeepEqual(got, want) {
			t.Errorf("ModelRelationsOf(%s):\n got %v\nwant %v", fqn, got, want)
		}
	}
}

func TestModelRelationsOfDoctrineMatchesFilteredProjectRelations(t *testing.T) {
	idx, root := setupDoctrineIndex(t, `<?php
namespace App\Entity;
use Doctrine\ORM\Mapping as ORM;

#[ORM\Entity]
class Post {
    #[ORM\ManyToOne(targetEntity: Author::class, inversedBy: 'posts')]
    private $author;
    #[ORM\ManyToMany(targetEntity: Tag::class)]
    private $tags;
}

#[ORM\Entity]
class Author {
    #[ORM\OneToMany(targetEntity: Post::class, mappedBy: 'author')]
    private $posts;
}
`)
	all := ModelRelations(idx, root, "symfony")
	for _, fqn := range []string{`App\Entity\Post`, `App\Entity\Author`, `App\Entity\Tag`} {
		if got, want := ModelRelationsOf(idx, root, "symfony", fqn), filterRelations(all, fqn); !reflect.DeepEqual(got, want) {
			t.Errorf("ModelRelationsOf(%s):\n got %v\nwant %v", fqn, got, want)
		}
	}
	if got := ModelRelationsOf(idx, root, "unknown", `App\Entity\Post`); got != nil {
		t.Errorf("unknown framework: got %v, want nil", got)
	}
}

func filterRelations(all []Relation, fqn string) []Relation {
	var result []Relation
	for _, relation := range all {
		if relation.SourceModel == fqn {
			result = append(result, relation)
		}
	}
	return result
}
