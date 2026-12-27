package workspace

import (
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/models"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const analyzedPost = `<?php
namespace App\Models;

use Illuminate\Database\Eloquent\Model;

class Post extends Model
{
    protected $casts = ['paid' => 'boolean'];
    public function getSlugAttribute(): string { return ''; }
    public function user() { return $this->belongsTo(User::class); }
}
`

// onWrite is a log writer that calls itself with each line.
type onWrite func(line string)

func (f onWrite) Write(p []byte) (int, error) {
	f(string(p))
	return len(p), nil
}

func newAnalysisWorkspace(t *testing.T, framework string, files map[string]string, cfg *config.Config, logs io.Writer) (*Bootstrapped, func(rel string) string) {
	t.Helper()
	root := t.TempDir()
	for rel, content := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ws := New(Options{RootPath: root, Framework: framework, Config: cfg, Logger: log.New(logs, "", 0), BuiltinProfile: symbols.BuiltinProfile{PHPVersion: "8.3"}})
	uri := func(rel string) string { return symbols.PathToURI(filepath.Join(root, filepath.FromSlash(rel))) }
	ws.Index.IndexFile("file:///vendor/Model.php", "<?php\nnamespace Illuminate\\Database\\Eloquent;\nabstract class Model {}\n")
	for rel, content := range files {
		if strings.HasPrefix(rel, "app/") || strings.HasPrefix(rel, "src/") {
			ws.Index.IndexFile(uri(rel), content)
		}
	}
	return ws, uri
}

// closedPort is a local port nothing listens on, so a connection fails at once.
func closedPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

// The model is edited while the analysis asks the database for its schema,
// after the classes were read and before the columns are known.
func TestEditingAModelWhileTheSchemaIsReadKeepsItsMembers(t *testing.T) {
	const post = "app/Models/Post.php"
	var edit func()
	edited := false
	ws, uri := newAnalysisWorkspace(t, "laravel", map[string]string{
		post:   analyzedPost,
		".env": fmt.Sprintf("DB_CONNECTION=mysql\nDB_HOST=127.0.0.1\nDB_PORT=%d\nDB_DATABASE=app\n", closedPort(t)),
		"database/migrations/2024_01_01_000000_create_posts_table.php": "<?php\nSchema::create('posts', function (Blueprint $table) {\n    $table->string('title');\n    $table->string('slug');\n});\n",
	}, config.DefaultConfig(), onWrite(func(line string) {
		if strings.Contains(line, "Live database schema not read") && !edited {
			edited = true
			edit()
		}
	}))
	has := func(name string) bool { return ws.Index.Lookup(`App\Models\Post::`+name) != nil }
	edit = func() {
		ws.IndexFile(uri(post), strings.Replace(analyzedPost, "function user()", "function author()", 1))
		for _, name := range []string{"$author", "$slug", "$paid"} {
			if !has(name) {
				t.Errorf("while the schema is read, the edited Post has no %s", name)
			}
		}
	}

	ws.AnalyzeModels()
	if !edited {
		t.Fatal("the schema scan never asked the database, so this test no longer covers the edit")
	}
	for _, name := range []string{"$author", "$slug", "$paid", "$title"} {
		if !has(name) {
			t.Errorf("after the analysis, the edited Post has no %s", name)
		}
	}
	if has("$user") {
		t.Error("the relation the edit renamed is back")
	}
}

// An edit made while the columns are being added to the models gives its
// model the columns itself, as the analysis may be past it. The schema is
// not reported live until every model has its columns.
func TestAnEditUsesTheColumnsBeforeEveryModelHasThem(t *testing.T) {
	const post = "app/Models/Post.php"
	ws, uri := newAnalysisWorkspace(t, "laravel", map[string]string{post: analyzedPost}, config.DefaultConfig(), io.Discard)
	ws.AnalyzeModelClasses()
	ws.setModelColumns(&modelColumns{schema: postsSchema("title")})
	ws.IndexFile(uri(post), analyzedPost+"\n")
	if ws.Index.Lookup(`App\Models\Post::$title`) == nil {
		t.Error("the edited Post has no $title")
	}
	if ws.SchemaIsLive() {
		t.Error("the schema is reported live before the models have its columns")
	}
}

func postsSchema(column string) *models.Schema {
	return &models.Schema{Source: models.SchemaSourceLive, Tables: []models.SchemaTable{{
		Name: "posts", Columns: []models.SchemaColumn{{Name: column, DataType: "varchar", ColumnType: "varchar(255)"}},
	}}}
}

// loadHook runs once, when the analysis looks up a class nobody has.
type loadHook struct{ run func() }

func (h *loadHook) Load(string) (symbols.LoadedClass, bool) {
	if run := h.run; run != nil {
		h.run = nil
		run()
	}
	return symbols.LoadedClass{}, false
}

func (*loadHook) Loaded(symbols.LoadedClass) {}

// The columns become known while an edited model is analysed without them.
func TestColumnsFoundDuringAnEditsAnalysisReachTheModel(t *testing.T) {
	const post = "app/Models/Post.php"
	source := strings.Replace(analyzedPost, "'boolean'", "\\App\\MissingCast::class", 1)
	ws, uri := newAnalysisWorkspace(t, "laravel", map[string]string{post: source}, config.DefaultConfig(), io.Discard)
	ws.AnalyzeModelClasses()
	hook := &loadHook{}
	ws.Index.SetClassLoader(hook)
	hook.run = func() { ws.setModelColumns(&modelColumns{schema: postsSchema("title")}) }
	ws.IndexFile(uri(post), source+"\n")
	if hook.run != nil {
		t.Fatal("the analysis looked up no missing class, so this test no longer covers the columns")
	}
	if ws.Index.Lookup(`App\Models\Post::$title`) == nil {
		t.Error("the edited Post has no $title")
	}
}

func TestEditingAnEntityBeforeTheSchemaIsReadKeepsItsTypes(t *testing.T) {
	const post = "src/Entity/Post.php"
	const source = `<?php
namespace App\Entity;

use Doctrine\ORM\Mapping as ORM;

#[ORM\Entity]
class Post
{
    #[ORM\ManyToOne(targetEntity: User::class)]
    private $author;
}
`
	ws, uri := newAnalysisWorkspace(t, "symfony", map[string]string{post: source}, config.DefaultConfig(), io.Discard)
	ws.AnalyzeModelClasses()
	ws.IndexFile(uri(post), source+"\n// edited\n")
	ws.AnalyzeModelSchema()
	if author := ws.Index.Lookup(`App\Entity\Post::$author`); author == nil || author.Type.Text() != `?App\Entity\User` {
		t.Errorf("$author = %+v, want ?App\\Entity\\User", author)
	}
}

func TestEditingAComponentBeforeTheSchemaIsReadKeepsItsComputedProperties(t *testing.T) {
	const counter = "app/Livewire/Counter.php"
	const source = `<?php
namespace App\Livewire;

use Livewire\Attributes\Computed;
use Livewire\Component;

class Counter extends Component
{
    #[Computed]
    public function total(): int { return 1; }
}
`
	ws, uri := newAnalysisWorkspace(t, "laravel", map[string]string{counter: source}, config.DefaultConfig(), io.Discard)
	ws.Index.IndexFile("file:///vendor/Component.php", "<?php\nnamespace Livewire;\nabstract class Component {}\n")
	ws.AnalyzeModelClasses()
	ws.IndexFile(uri(counter), source+"\n// edited\n")
	ws.AnalyzeModelSchema()
	if ws.Index.Lookup(`App\Livewire\Counter::$total`) == nil {
		t.Error("the edited Counter has no $total")
	}
}

// The classes an edited model's casts read are kept when the analysis ends.
func TestEditingAModelsCastsBeforeTheSchemaIsReadKeepsItsDependents(t *testing.T) {
	const order, cast = "app/Models/Order.php", "app/Casts/MoneyCast.php"
	ws, uri := newAnalysisWorkspace(t, "laravel", map[string]string{
		order: strings.Replace(castOrder, "'total' => MoneyCast::class, ", "", 1),
		cast:  moneyCast(`\App\Money`),
	}, config.DefaultConfig(), io.Discard)
	ws.AnalyzeModelClasses()
	ws.IndexFile(uri(order), castOrder)
	ws.AnalyzeModels()
	if got := ws.IndexFile(uri(cast), moneyCast(`\App\Price`)); !slices.Equal(got, []string{uri(order)}) {
		t.Errorf("editing the cast class names %q, want Order's file", got)
	}
}
