package lsp

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func workspaceFolders(roots ...string) []map[string]interface{} {
	folders := make([]map[string]interface{}, len(roots))
	for i, root := range roots {
		folders[i] = map[string]interface{}{"uri": symbols.PathToURI(root), "name": filepath.Base(root)}
	}
	return folders
}

// startFolders opens the named directories of files, each "folder/path", as
// workspace folders, and returns the directory they are in.
func startFolders(t *testing.T, files map[string]string, capabilities map[string]interface{}, names ...string) (*lspHarness, string) {
	t.Helper()
	dir := t.TempDir()
	writeProjectFiles(t, dir, files)
	h := newHarness(t)
	h.nextID = 1000 // apart from the IDs of the server's own requests
	t.Cleanup(h.close)
	roots := make([]string, len(names))
	for i, name := range names {
		roots[i] = filepath.Join(dir, name)
	}
	h.readResponse(h.send("initialize", map[string]interface{}{
		"processId": nil, "rootUri": symbols.PathToURI(dir), "workspaceFolders": workspaceFolders(roots...), "capabilities": capabilities,
	}))
	h.notify("initialized", map[string]interface{}{})
	for _, f := range h.server.allFolders() {
		h.await("indexing "+f.root, f.settled)
	}
	return h, dir
}

func (h *lspHarness) changeFolders(added, removed []map[string]interface{}) {
	h.t.Helper()
	if added == nil {
		added = workspaceFolders()
	}
	if removed == nil {
		removed = workspaceFolders()
	}
	h.notify("workspace/didChangeWorkspaceFolders", map[string]interface{}{"event": map[string]interface{}{"added": added, "removed": removed}})
}

// awaitFolders waits until the server has the folders at roots, indexed.
func (h *lspHarness) awaitFolders(roots ...string) {
	h.t.Helper()
	waitFor(h.t, "the folders "+strings.Join(roots, ", "), func() bool {
		var open []string
		for _, f := range h.server.allFolders() {
			open = append(open, f.root)
		}
		return slices.Equal(open, roots)
	})
	for _, f := range h.server.allFolders() {
		h.await("indexing "+f.root, f.settled)
	}
}

func (h *lspHarness) open(path, text string) string {
	uri := symbols.PathToURI(path)
	h.notify("textDocument/didOpen", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri, "languageId": "php", "version": 1, "text": text}})
	return uri
}

func (h *lspHarness) at(method, uri string, line, character int) string {
	h.t.Helper()
	return responseText(h.readResponse(h.send(method, map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri},
		"position":     map[string]interface{}{"line": line, "character": character},
	})))
}

// serverWithFolders opens roots in a server whose messages the test handles itself.
func serverWithFolders(t *testing.T, out io.Writer, roots ...string) *Server {
	t.Helper()
	s := newServerWithWorkspace(t, io.Discard)
	s.openFolders(roots)
	s.writer = out
	return s
}

const userOf = "<?php\nnamespace App;\nclass User { public function %s(): void {} }\n"

func userWith(method string) string { return strings.Replace(userOf, "%s", method, 1) }

func TestEveryWorkspaceFolderIsAProjectOfItsOwn(t *testing.T) {
	t.Parallel()
	use := "<?php\nnamespace App;\nfunction go(User $user) { $user->"
	h, dir := startFolders(t, map[string]string{
		"shop/composer.json":  `{"require": {"php": "^8.4"}, "autoload": {"psr-4": {"App\\": "src/"}}}`,
		"shop/src/User.php":   userWith("buy"),
		"blog/composer.json":  `{"require": {"php": "^7.4"}, "autoload": {"psr-4": {"App\\": "src/"}}}`,
		"blog/src/User.php":   userWith("post"),
		"blog/symfony.lock":   "{}",
		"blog/.tusk-php.json": `{"diagnosticsEnabled": false}`,
	}, map[string]interface{}{}, "shop", "blog")

	for name, method := range map[string]string{"shop": "buy", "blog": "post"} {
		uri := h.open(filepath.Join(dir, name, "src/use.php"), use+method+"(); }\n")
		if got := h.at("textDocument/definition", uri, 2, len("function go(User $user) { $user->b")); !strings.Contains(got, "/"+name+"/src/User.php") {
			t.Errorf("%s: the definition is in the folder's own User, got %s", name, got)
		}
	}
	folders := h.server.allFolders()
	if shop, blog := folders[0].workspace.Profile().PHPVersion, folders[1].workspace.Profile().PHPVersion; shop == blog {
		t.Errorf("both folders use PHP %s, want each its composer.json's", shop)
	}
	if !folders[0].config().DiagnosticsEnabled || folders[1].config().DiagnosticsEnabled {
		t.Error("each folder reads its own .tusk-php.json")
	}
	if got := responseText(h.readResponse(h.send("workspace/symbol", map[string]interface{}{"query": "User"}))); !strings.Contains(got, "/shop/src/User.php") || !strings.Contains(got, "/blog/src/User.php") {
		t.Errorf("workspace symbols come from every folder, got %s", got)
	}
}

func TestWorkspaceFoldersAreAdvertised(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	defer h.close()
	resp := responseText(h.readResponse(h.send("initialize", initParams())))
	if !strings.Contains(resp, `"workspaceFolders":{"changeNotifications":true,"supported":true}`) {
		t.Errorf("workspace folders aren't advertised: %s", resp)
	}
}

func TestWorkspaceRoots(t *testing.T) {
	t.Parallel()
	a, b := filepath.FromSlash("/w/a"), filepath.FromSlash("/w/b")
	for name, c := range map[string]struct {
		params string
		want   []string
	}{
		"folders win over the root":        {`{"rootUri": "file:///w", "workspaceFolders": [{"uri": "file:///w/a"}, {"uri": "file:///w/b/"}]}`, []string{a, b}},
		"a folder listed twice":            {`{"workspaceFolders": [{"uri": "file:///w/a"}, {"uri": "file:///w/a/"}]}`, []string{a}},
		"a folder that isn't on disk":      {`{"workspaceFolders": [{"uri": "vscode-vfs://github/a"}, {"uri": "file:///w/b"}]}`, []string{b}},
		"no folders":                       {`{"rootUri": "file:///w/a", "workspaceFolders": null}`, []string{a}},
		"an old client's root path":        {`{"rootPath": "/w/a"}`, []string{a}},
		"a client without anything opened": {`{"rootUri": null, "workspaceFolders": []}`, nil},
	} {
		var params protocol.InitializeParams
		if err := json.Unmarshal([]byte(c.params), &params); err != nil {
			t.Fatal(err)
		}
		if got := workspaceRoots(params); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func TestTheDeepestFolderAnswersForAFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	mono, pkg, sibling := filepath.Join(dir, "mono"), filepath.Join(dir, "mono", "packages", "a"), filepath.Join(dir, "mono-old")
	s := serverWithFolders(t, io.Discard, mono, pkg, sibling)
	folders := s.allFolders()
	linked := symbols.PathToURI(filepath.Join(dir, "linked", "Lib.php"))
	folders[2].index().IndexFile(linked, "<?php\nclass Lib {}\n")

	for path, want := range map[string]*folder{
		filepath.Join(mono, "src", "A.php"):        folders[0],
		filepath.Join(pkg, "src", "A.php"):         folders[1],
		pkg:                                        folders[1],
		filepath.Join(sibling, "A.php"):            folders[2],
		filepath.Join(dir, "linked", "Lib.php"):    folders[2],
		filepath.Join(dir, "elsewhere", "Any.php"): folders[0],
	} {
		if got := s.folderFor(symbols.PathToURI(path)); got != want {
			t.Errorf("%s is answered from %s, want %s", path, got.root, want.root)
		}
	}
	if got := s.folderFor("untitled:Untitled-1"); got != folders[0] {
		t.Errorf("a document that is no file is answered from %s, want the first folder", got.root)
	}
	if got := s.foldersWith(symbols.PathToURI(filepath.Join(pkg, "src", "A.php"))); !slices.Equal(got, []*folder{folders[1], folders[0]}) {
		t.Errorf("a package's file is in the package and the monorepo around it, got %d folders", len(got))
	}
}

func TestAnEditInANestedFolderReachesTheOneAroundIt(t *testing.T) {
	t.Parallel()
	h, dir := startFolders(t, map[string]string{
		"mono/src/use.php":             "<?php\nnew Fresh();\n",
		"mono/packages/a/src/Pkg.php":  "<?php\nclass Pkg {}\n",
		"mono/packages/a/src/Gone.php": "<?php\nclass Gone {}\n",
	}, map[string]interface{}{}, "mono", "mono/packages/a")
	user := h.open(filepath.Join(dir, "mono/src/use.php"), "<?php\nnew Fresh();\n")
	waitForDiagnostic(t, h, user, "unknown-class", true)

	pkg := h.open(filepath.Join(dir, "mono/packages/a/src/Pkg.php"), "<?php\nclass Pkg {}\n")
	h.notify("textDocument/didChange", map[string]interface{}{
		"textDocument":   map[string]interface{}{"uri": pkg, "version": 2},
		"contentChanges": []map[string]interface{}{{"text": "<?php\nclass Fresh {}\n"}},
	})
	waitForDiagnostic(t, h, user, "unknown-class", false)

	// Closed without saving: both read the file on disk again.
	h.notify("textDocument/didClose", map[string]interface{}{"textDocument": map[string]interface{}{"uri": pkg}})
	waitForSymbols(t, h, "Fresh", func(names []string) bool { return len(names) == 0 })
	if got := symbolNames(t, h, "Pkg"); !slices.Equal(got, []string{"Pkg"}) {
		t.Errorf("a class both folders index is listed once, got %v", got)
	}
}

func TestSavingInANestedFolderUpdatesTheContainerOfTheOneAroundIt(t *testing.T) {
	t.Parallel()
	provider := func(binding string) string {
		return "<?php\nnamespace App\\Providers;\nuse Illuminate\\Support\\ServiceProvider;\nclass PkgServiceProvider extends ServiceProvider {\n    public function register(): void { $this->app->bind('" + binding + "', \\stdClass::class); }\n}\n"
	}
	h, dir := startFolders(t, map[string]string{
		"mono/artisan": "", "mono/composer.json": `{"require": {"laravel/framework": "^12.0"}}`,
		"mono/app/Providers/PkgServiceProvider.php": provider("before"),
		"mono/app/composer.json":                    `{}`,
	}, map[string]interface{}{}, "mono", "mono/app")
	path := filepath.Join(dir, "mono/app/Providers/PkgServiceProvider.php")
	uri := h.open(path, provider("before"))
	if err := os.WriteFile(path, []byte(provider("after")), 0o644); err != nil {
		t.Fatal(err)
	}
	h.notify("textDocument/didSave", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri}, "text": provider("after")})
	outer := h.server.allFolders()[0]
	waitFor(t, "the monorepo's container to have the new binding", func() bool {
		return outer.workspace.Container.ResolveDependency("after") != nil
	})
}

func TestAddedAndRemovedFolders(t *testing.T) {
	t.Parallel()
	h, dir := startFolders(t, map[string]string{
		"shop/src/Order.php": "<?php\nclass Order {}\n",
		"blog/src/Post.php":  "<?php\nclass Post {}\n",
		"blog/src/use.php":   "<?php\nnew Post();\n",
	}, map[string]interface{}{"workspace": map[string]interface{}{"semanticTokens": map[string]interface{}{"refreshSupport": true}}}, "shop")
	shop, blog := filepath.Join(dir, "shop"), filepath.Join(dir, "blog")
	uri := h.open(filepath.Join(blog, "src/use.php"), "<?php\nnew Post();\nclass Unsaved {}\n")
	waitForDiagnostic(t, h, uri, "unknown-class", true)
	first := h.server.allFolders()[0]

	h.changeFolders(workspaceFolders(blog), nil)
	waitForDiagnostic(t, h, uri, "unknown-class", false)
	h.awaitFolders(shop, blog)
	if h.server.allFolders()[0] != first {
		t.Error("the folder that was open already was opened again")
	}
	if first.index().Lookup("Unsaved") != nil {
		t.Error("the first folder still has the document it answered for before")
	}
	if h.server.allFolders()[1].index().Lookup("Unsaved") == nil {
		t.Error("indexing the added folder replaced the editor's text with the file on disk")
	}

	h.changeFolders(nil, workspaceFolders(shop))
	h.awaitFolders(blog)
	if got := symbolNames(t, h, "Order"); len(got) != 0 {
		t.Errorf("a removed folder's classes are gone, got %v", got)
	}
	if !first.isClosed() {
		t.Error("the removed folder's work goes on")
	}

	h.changeFolders(nil, workspaceFolders(blog))
	h.awaitFolders("")
	waitForDiagnostic(t, h, uri, "unknown-class", true)

	h.changeFolders(workspaceFolders(shop), nil)
	h.awaitFolders(shop)
	if got := symbolNames(t, h, "Order"); !slices.Equal(got, []string{"Order"}) {
		t.Errorf("a folder added to an empty window is indexed, got %v", got)
	}
}

func TestAFolderRemovedAndAddedAtOnceIsKept(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	s := serverWithFolders(t, io.Discard, root)
	kept := s.mainFolder()
	folders := []protocol.WorkspaceFolder{{URI: symbols.PathToURI(root)}}
	s.folderChanges.change(folders, folders)
	s.reconcileFolders()
	if got := s.allFolders(); len(got) != 1 || got[0] != kept || kept.isClosed() {
		t.Error("a folder removed and added again was opened anew")
	}
}

func TestMalformedFolderChangesAreIgnored(t *testing.T) {
	t.Parallel()
	s := newServerWithWorkspace(t, io.Discard)
	before := s.mainFolder()
	s.handleMessage(notification(t, "workspace/didChangeWorkspaceFolders", "nonsense"))
	if s.mainFolder() != before {
		t.Error("a malformed change replaced the folders")
	}
}

func TestAFileOnlyTheFolderBeforeReadAsPHPLosesItsDiagnostics(t *testing.T) {
	t.Parallel()
	h, dir := startFolders(t, map[string]string{
		"site/composer.json":     `{"require": {"drupal/core": "^11"}}`,
		"site/.tusk-php.json":    `{"framework": "drupal"}`,
		"site/lib/helpers.inc":   "<?php\nnew Missing();\n",
		"site/lib/composer.json": `{}`,
	}, map[string]interface{}{}, "site")
	uri := h.open(filepath.Join(dir, "site/lib/helpers.inc"), "<?php\nnew Missing();\n")
	waitForDiagnostic(t, h, uri, "unknown-class", true)
	h.changeFolders(workspaceFolders(filepath.Join(dir, "site/lib")), nil)
	h.awaitDiagnostics(uri, func(diags []map[string]interface{}) bool { return len(diags) == 0 })
}

func TestAFolderWithAnOpenDocumentIsIndexedNext(t *testing.T) {
	t.Parallel()
	a, b, c := t.TempDir(), t.TempDir(), t.TempDir()
	s := serverWithFolders(t, io.Discard, a, b, c)
	folders := s.allFolders()
	s.folderQueue.running = true // so nothing takes them but the test
	s.indexFolders(folders)
	s.indexFolders(folders)
	s.openDocument(symbols.PathToURI(filepath.Join(c, "a.php")), 1, "<?php\n")
	folders[0].close()

	var order []string
	for f := s.nextFolder(); f != nil; f = s.nextFolder() {
		order = append(order, f.root)
	}
	if !slices.Equal(order, []string{c, b}) {
		t.Errorf("indexed %q, want the one with an open document first, each once, and none that closed", order)
	}
	if s.folderQueue.running {
		t.Error("an empty queue still counts as running, so a folder added later is never indexed")
	}
}

func TestMessagesNameTheFolderWhenThereAreSeveral(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := serverWithFolders(t, io.Discard, filepath.Join(dir, "shop"))
	if got := s.inFolder(s.mainFolder()); got != "" {
		t.Errorf("the only folder needs no name, got %q", got)
	}
	s.openFolders([]string{filepath.Join(dir, "shop"), filepath.Join(dir, "blog")})
	if got := s.inFolder(s.allFolders()[1]); got != " in blog" {
		t.Errorf("got %q", got)
	}
}

func TestCompletionItemsAreResolvedInTheirFolder(t *testing.T) {
	t.Parallel()
	doc := func(text string) string {
		return "<?php\nclass Svc {\n    /** " + text + " */\n    public function send(): void {}\n}\n"
	}
	resolves := map[string]interface{}{"textDocument": map[string]interface{}{"completion": map[string]interface{}{
		"completionItem": map[string]interface{}{"resolveSupport": map[string]interface{}{"properties": []string{"documentation"}}},
	}}}
	h, dir := startFolders(t, map[string]string{"shop/Svc.php": doc("Sends an order."), "blog/Svc.php": doc("Sends a post.")}, resolves, "shop", "blog")
	uri := h.open(filepath.Join(dir, "blog/use.php"), "<?php\nfunction run(Svc $s): void {\n    $s->\n}\n")
	resp := h.readResponse(h.send("textDocument/completion", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri},
		"position":     map[string]interface{}{"line": 2, "character": 8},
	}))
	items, _ := resp["result"].([]interface{})
	i := slices.IndexFunc(items, func(item interface{}) bool { return item.(map[string]interface{})["label"] == "send" })
	if i < 0 {
		t.Fatalf("no send in %s", responseText(resp))
	}
	if got := responseText(h.readResponse(h.send("completionItem/resolve", items[i]))); !strings.Contains(got, "Sends a post.") {
		t.Errorf("resolved from another folder: %s", got)
	}
	h.changeFolders(nil, workspaceFolders(filepath.Join(dir, "blog")))
	h.awaitFolders(filepath.Join(dir, "shop"))
	if got := responseText(h.readResponse(h.send("completionItem/resolve", items[i]))); strings.Contains(got, "Sends") {
		t.Errorf("an item of a folder that closed is sent back as it was, got %s", got)
	}
}

func TestWatchersFollowTheFolders(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	shop, site := t.TempDir(), t.TempDir()
	writeProjectFiles(t, site, map[string]string{".tusk-php.json": `{"framework": "drupal"}`})
	s := serverWithFolders(t, &out, shop)
	s.clientWatchesFiles = true
	sent := func() string {
		defer out.Reset()
		return out.String()
	}

	s.watchFiles()
	if got := sent(); !strings.Contains(got, `"id":"tusk-php/watched-files/1"`) || strings.Contains(got, "unregister") || strings.Contains(got, ".module") {
		t.Errorf("first registration: %s", got)
	}
	s.setFolders([]*folder{s.mainFolder(), s.openFolder(site)})
	sent()
	s.watchFiles()
	got := sent()
	if !strings.Contains(got, `"id":"tusk-php/watched-files/2"`) || !strings.Contains(got, "**/*.module") {
		t.Errorf("an added folder's files are watched too: %s", got)
	}
	if strings.Count(got, `"**/*.php"`) != 1 {
		t.Errorf("a pattern of both folders is sent once: %s", got)
	}
	if register, unregister := strings.Index(got, "client/registerCapability"), strings.Index(got, "client/unregisterCapability"); unregister < register {
		t.Errorf("the old registration ends once the new one is there: %s", got)
	}
	s.setFolders([]*folder{s.openFolder("")})
	sent()
	s.watchFiles()
	if got := sent(); strings.Contains(got, "client/registerCapability") || !strings.Contains(got, `"id":"tusk-php/watched-files/2"`) {
		t.Errorf("without folders nothing is watched: %s", got)
	}
}

func TestChangedFilesAreReadByTheFoldersTheyAreIn(t *testing.T) {
	t.Parallel()
	h, dir := startFolders(t, map[string]string{"shop/src/A.php": "<?php\nclass A {}\n", "blog/src/B.php": "<?php\nclass B {}\n"}, watchingClient(), "shop", "blog")
	writeProjectFiles(t, dir, map[string]string{"blog/src/Added.php": "<?php\nclass Added {}\n", "blog/.tusk-php.json": `{"diagnosticsEnabled": false}`})
	h.notify("workspace/didChangeWatchedFiles", map[string]interface{}{"changes": []map[string]interface{}{
		{"uri": symbols.PathToURI(filepath.Join(dir, "blog/src/Added.php")), "type": 1},
		{"uri": symbols.PathToURI(filepath.Join(dir, "blog/.tusk-php.json")), "type": 1},
	}})
	shop, blog := h.server.allFolders()[0], h.server.allFolders()[1]
	waitFor(t, "the change to be read", func() bool {
		return blog.index().Lookup("Added") != nil && !blog.config().DiagnosticsEnabled
	})
	if shop.index().Lookup("Added") != nil || !shop.config().DiagnosticsEnabled {
		t.Error("a change in one folder reached the other")
	}
	shop.watch.mu.Lock()
	defer shop.watch.mu.Unlock()
	if shop.watch.timer != nil {
		t.Error("a folder none of the changes are in is refreshed")
	}
}

func TestNewSettingsReachEveryFolder(t *testing.T) {
	t.Parallel()
	h, _ := startFolders(t, map[string]string{"shop/a.php": "<?php\n", "blog/b.php": "<?php\n"}, map[string]interface{}{}, "shop", "blog")
	h.notify("workspace/didChangeConfiguration", map[string]interface{}{"settings": map[string]interface{}{"diagnosticsEnabled": false}})
	waitFor(t, "both folders to apply the settings", func() bool {
		return !slices.ContainsFunc(h.server.allFolders(), func(f *folder) bool { return f.config().DiagnosticsEnabled })
	})
}

func TestAClosedFolderStopsWaitingToBeIndexed(t *testing.T) {
	t.Parallel()
	s := newServerWithWorkspace(t, io.Discard)
	f := s.mainFolder()
	s.queueRefresh(f, []string{filepath.Join(f.root, "a.php")}, false)
	f.dependents.timer = time.AfterFunc(time.Hour, func() {})
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.refreshWorkspace(f)
	}()
	s.handleMessage(notification(t, "shutdown", nil))
	select {
	case <-done:
	case <-time.After(serverTimeout):
		t.Fatal("a refresh waits for a folder that will never be indexed")
	}
	if f.watch.timer.Stop() || f.dependents.timer.Stop() {
		t.Error("a closed folder's timers still run")
	}
	f.close()
}

func TestCoverageComesFromEveryFolder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	mono, pkg := filepath.Join(dir, "mono"), filepath.Join(dir, "mono", "pkg")
	clover := func(files ...string) string {
		out := `<?xml version="1.0"?><coverage generated="1793000000"><project timestamp="1793000000">`
		for _, file := range files {
			out += `<file name="` + filepath.Join(mono, file) + `"><line num="3" type="stmt" count="1"/></file>`
		}
		return out + `</project></coverage>`
	}
	writeProjectFiles(t, mono, map[string]string{"src/A.php": "<?php\n", "pkg/src/B.php": "<?php\n", "pkg/src/C.php": "<?php\n"})
	writeProjectFiles(t, mono, map[string]string{
		"clover.xml":     clover("src/A.php", "pkg/src/B.php", "pkg/src/C.php"),
		"pkg/clover.xml": strings.Replace(clover("pkg/src/B.php"), `count="1"`, `count="0"`, 1),
	})
	newest := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(mono, "clover.xml"), newest, newest); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t)
	defer h.close()
	h.readResponse(h.send("initialize", map[string]interface{}{"workspaceFolders": workspaceFolders(mono, pkg, t.TempDir()), "capabilities": map[string]interface{}{}}))
	h.notify("initialized", map[string]interface{}{})

	var report protocol.CoverageReport
	raw, _ := json.Marshal(h.readResponse(h.send("tusk/coverageReport", nil))["result"])
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	covered := map[string]int{}
	for _, file := range report.Files {
		covered[strings.TrimPrefix(file.URI, symbols.PathToURI(mono)+"/")] = file.CoveredLines
	}
	if len(report.Files) != 3 || covered["src/A.php"] != 1 || covered["pkg/src/B.php"] != 0 || covered["pkg/src/C.php"] != 1 {
		t.Errorf("want each file once, from the deepest folder with a report on it, got %+v", report.Files)
	}
	if report.Path != filepath.Join(mono, "clover.xml") {
		t.Errorf("the report is named after the newest, got %s", report.Path)
	}
	if got, _ := fileCoverageRequest(h, filepath.Join(pkg, "src/C.php")).(map[string]interface{}); got == nil {
		t.Error("a file the package's own report leaves out is looked up in the monorepo's")
	}
}

// Renamed and created files, and lenses, are answered by the folder each is in.
func TestFileOperationsAndLensesFollowTheirFolder(t *testing.T) {
	t.Parallel()
	composer := `{"require": {"php": "^8.4"}, "autoload": {"psr-4": {"%s\\": "src/"}}}`
	use := "<?php\nnamespace %s;\nfunction go(User $user) {}\n"
	files := map[string]string{"shop/src/Fresh.php": "", "blog/src/Fresh.php": ""}
	for name, namespace := range map[string]string{"shop": "Shop", "blog": "Blog"} {
		files[name+"/composer.json"] = strings.Replace(composer, "%s", namespace, 1)
		files[name+"/src/User.php"] = "<?php\nnamespace " + namespace + ";\nclass User {}\n"
		files[name+"/src/use.php"] = strings.Replace(use, "%s", namespace, 1)
	}
	h, dir := startFolders(t, files, map[string]interface{}{"workspace": map[string]interface{}{"applyEdit": true}}, "shop", "blog")
	uri := func(path string) string { return symbols.PathToURI(filepath.Join(dir, path)) }

	renames := map[string]interface{}{"files": []map[string]string{
		{"oldUri": uri("shop/src/User.php"), "newUri": uri("shop/src/Buyer.php")},
		{"oldUri": uri("blog/src/User.php"), "newUri": uri("blog/src/Author.php")},
	}}
	changes := changesOf(t, h.readResponse(h.send("workspace/willRenameFiles", renames))["result"])
	for path, want := range map[string]string{
		"shop/src/User.php": "Buyer", "shop/src/use.php": "Buyer",
		"blog/src/User.php": "Author", "blog/src/use.php": "Author",
	} {
		if got := changes[uri(path)]; !slices.Equal(got, []string{want}) {
			t.Errorf("%s: edits %q, want %q", path, got, want)
		}
	}

	for _, f := range h.server.allFolders() {
		namespace := map[string]string{"shop": "Shop", "blog": "Blog"}[filepath.Base(f.root)]
		h.notify("workspace/didCreateFiles", map[string]interface{}{"files": []map[string]string{{"uri": uri(filepath.Base(f.root) + "/src/Fresh.php")}}})
		if got := h.readServerRequest("workspace/applyEdit"); !strings.Contains(responseText(got), "namespace "+namespace+";") {
			t.Errorf("%s: skeleton %s", namespace, responseText(got))
		}
		lens := protocol.CodeLens{Data: protocol.CodeLensData{URI: uri(filepath.Base(f.root) + "/src/User.php"), FQN: namespace + `\User`}}
		if got := responseText(h.readResponse(h.send("codeLens/resolve", lens))); !strings.Contains(got, "1 reference") {
			t.Errorf("%s: lens %s", namespace, got)
		}
	}
}

// What waits for a folder to be indexed stops once the folder is closed.
func TestAClosedFolderKeepsNothingWaiting(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	out := &bytes.Buffer{}
	s := serverWithFolders(t, out, root)
	f := s.mainFolder()
	f.close()
	if _, ok := s.lensTurn(t.Context(), f); ok {
		t.Error("a closed folder has no lens to count")
	}
	s.clientAppliesEdits = true
	file := symbols.PathToURI(filepath.Join(root, "A.php"))
	for method, handle := range map[string]func(*jsonRPCMessage){
		"workspace/willRenameFiles": s.handleWillRenameFiles, "workspace/didCreateFiles": s.handleDidCreateFiles,
	} {
		params, _ := json.Marshal(map[string]interface{}{"files": []map[string]string{{"uri": file, "oldUri": file, "newUri": file}}})
		id := json.RawMessage("1")
		handle(&jsonRPCMessage{ID: &id, Method: method, Params: params})
	}
	waitFor(t, "the answer to the rename", func() bool {
		s.writeMu.Lock()
		defer s.writeMu.Unlock()
		return strings.Contains(out.String(), `"id":1`)
	})
}
