package lsp

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// TestEditingAModelWhileTheDatabaseIsAskedKeepsItsMembers edits a model
// after the analysis read it, while the schema scan waits for a database
// that never answers, and checks that completion offers what the edited
// text gives the model.
func TestEditingAModelWhileTheDatabaseIsAskedKeepsItsMembers(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 4)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			accepted <- conn
		}
	}()

	const post = `<?php
namespace App\Models;

use Illuminate\Database\Eloquent\Model;

class Post extends Model
{
    protected $casts = ['paid' => 'boolean'];
    public function getSlugAttribute(): string { return ''; }
    public function writer() { return $this->belongsTo(User::class); }
}
`
	root := t.TempDir()
	for path, content := range map[string]string{
		"composer.json":       `{"require": {"laravel/framework": "^11.0"}, "autoload": {"psr-4": {"App\\": "app/"}}}`,
		".env":                fmt.Sprintf("DB_CONNECTION=mysql\nDB_HOST=127.0.0.1\nDB_PORT=%d\nDB_DATABASE=app\n", listener.Addr().(*net.TCPAddr).Port),
		".tusk-php.json":      `{"db": {"connectTimeoutMs": 120000}}`,
		"app/Models/Post.php": post,
		"app/Models/User.php": "<?php\nnamespace App\\Models;\nclass User extends \\Illuminate\\Database\\Eloquent\\Model {}\n",
	} {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	h := newHarness(t)
	defer h.close()
	h.readResponse(h.send("initialize", map[string]interface{}{"rootUri": symbols.PathToURI(root), "capabilities": map[string]interface{}{}}))
	h.notify("initialized", map[string]interface{}{})
	h.await("indexing", h.server.mainFolder().indexed)
	select {
	case conn := <-accepted:
		// Kept open, so the schema scan waits for the rest of the test.
		defer conn.Close()
	case <-time.After(serverTimeout):
		t.Fatal("the schema scan never asked the database, so this test no longer covers the wait")
	}

	uri := func(name string) string { return symbols.PathToURI(filepath.Join(root, "app/Models", name)) }
	open := func(name, text string) {
		h.notify("textDocument/didOpen", map[string]interface{}{
			"textDocument": map[string]interface{}{"uri": uri(name), "languageId": "php", "version": 1, "text": text},
		})
	}
	open("probe.php", "<?php\nnamespace App\\Models;\n\nfunction probe(Post $post) {\n    $post->\n}\n")
	open("Post.php", post)
	h.notify("textDocument/didChange", map[string]interface{}{
		"textDocument":   map[string]interface{}{"uri": uri("Post.php"), "version": 2},
		"contentChanges": []map[string]interface{}{{"text": strings.Replace(post, "function writer()", "function editor()", 1)}},
	})
	got := responseText(h.readResponse(h.send("textDocument/completion", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri("probe.php")},
		"position":     map[string]interface{}{"line": 4, "character": 11},
	})))
	for _, name := range []string{"editor", "slug", "paid"} {
		if !strings.Contains(got, `App\Models\Post::$`+name+`: `) {
			t.Errorf("completion on the edited Post lacks %s: %s", name, got)
		}
	}
	if strings.Contains(got, `"label":"writer"`) {
		t.Error("completion still offers the relation the edit renamed")
	}
	select {
	case <-h.server.mainFolder().modelsAnalyzed:
		t.Error("the model analysis ended, so this test no longer covers an edit during it")
	default:
	}
}
