package lsp

import (
	"path/filepath"
	"slices"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// allFolders are the folders open in the client, in its order: the project
// each of them is, on its own. The list is replaced whole, never changed in
// place. It is empty before initialize and never after: without a folder in
// the client there is one with no root.
func (s *Server) allFolders() []*folder {
	if folders := s.folders.Load(); folders != nil {
		return *folders
	}
	return nil
}

func (s *Server) setFolders(folders []*folder) {
	s.folders.Store(&folders)
}

// mainFolder is the first folder, or nil before initialize.
func (s *Server) mainFolder() *folder {
	if all := s.allFolders(); len(all) > 0 {
		return all[0]
	}
	return nil
}

// folderFor is the folder that answers for the file or directory at uri.
func (s *Server) folderFor(uri string) *folder {
	return folderAmong(s.allFolders(), uri)
}

// folderAmong is the deepest of folders that contains uri. A file outside
// all of them belongs to the first that indexed it, such as a package
// Composer links from elsewhere, or else to the first.
func folderAmong(folders []*folder, uri string) *folder {
	if len(folders) == 1 {
		return folders[0]
	}
	var owner *folder
	if path, err := symbols.URIToPath(uri); err == nil {
		for _, f := range folders {
			if f.contains(path) && (owner == nil || len(f.root) > len(owner.root)) {
				owner = f
			}
		}
	}
	if owner != nil {
		return owner
	}
	if i := slices.IndexFunc(folders, func(f *folder) bool { return f.index().HasFile(uri) }); i >= 0 {
		return folders[i]
	}
	return folders[0]
}

// foldersWith are the folders whose project has the file at uri: the one that
// answers for it, then those around it. A package open next to the monorepo
// it is in is indexed by both.
func (s *Server) foldersWith(uri string) []*folder {
	all := s.allFolders()
	owner := folderAmong(all, uri)
	with := []*folder{owner}
	for _, f := range all {
		if f != owner && f.workspace.Covers(uri) {
			with = append(with, f)
		}
	}
	return with
}

// inFolder ends a message about f with its name when several folders are open.
func (s *Server) inFolder(f *folder) string {
	if len(s.allFolders()) < 2 {
		return ""
	}
	return " in " + filepath.Base(f.root)
}

// workspaceRoots are the folders the client opens the server with.
func workspaceRoots(params protocol.InitializeParams) []string {
	if roots := addRoots(nil, params.WorkspaceFolders); len(roots) > 0 {
		return roots
	}
	if path, err := symbols.URIToPath(params.RootURI); err == nil {
		return []string{filepath.Clean(path)}
	}
	if params.RootPath != "" {
		return []string{filepath.Clean(params.RootPath)}
	}
	return nil
}

// addRoots adds the paths of folders to roots, without those it has already
// and those that aren't on disk, such as a virtual file system's.
func addRoots(roots []string, folders []protocol.WorkspaceFolder) []string {
	for _, f := range folders {
		path, err := symbols.URIToPath(f.URI)
		if err != nil {
			continue
		}
		if path = filepath.Clean(path); !slices.Contains(roots, path) {
			roots = append(roots, path)
		}
	}
	return roots
}

// folderChanges takes the client's folder changes off the message loop, which
// records the folders it wants; reconcileFolders then opens and closes what
// that takes, however many changes came meanwhile.
type folderChanges struct {
	mu       sync.Mutex
	wanted   []string
	applying sync.Mutex
}

func (c *folderChanges) want(roots []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wanted = roots
}

// roots are the roots of the folders to have open: one without a root when
// the client has none.
func (c *folderChanges) roots() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.wanted) == 0 {
		return []string{""}
	}
	return slices.Clone(c.wanted)
}

func (c *folderChanges) change(added, removed []protocol.WorkspaceFolder) {
	c.mu.Lock()
	defer c.mu.Unlock()
	gone := addRoots(nil, removed)
	kept := slices.DeleteFunc(slices.Clone(c.wanted), func(root string) bool { return slices.Contains(gone, root) })
	c.wanted = addRoots(kept, added)
}

func (s *Server) openFolders(roots []string) {
	s.folderChanges.want(roots)
	var folders []*folder
	for _, root := range s.folderChanges.roots() {
		folders = append(folders, s.openFolder(root))
	}
	s.setFolders(folders)
}

func (s *Server) handleDidChangeWorkspaceFolders(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.DidChangeWorkspaceFoldersParams](msg)
	if !ok {
		return
	}
	s.folderChanges.change(params.Event.Added, params.Event.Removed)
	s.goSafe("reconcileFolders", s.reconcileFolders)
}

// reconcileFolders opens the folders the client added and closes those it
// removed, and gives each open document to the folder that now answers for it.
func (s *Server) reconcileFolders() {
	s.folderChanges.applying.Lock()
	defer s.folderChanges.applying.Unlock()
	before := s.allFolders()
	var after, opened []*folder
	for _, root := range s.folderChanges.roots() {
		i := slices.IndexFunc(before, func(f *folder) bool { return f.root == root })
		if i >= 0 {
			after = append(after, before[i])
			continue
		}
		f := s.openFolder(root)
		after, opened = append(after, f), append(opened, f)
	}
	if slices.Equal(before, after) {
		return
	}
	s.setFolders(after)
	for _, f := range before {
		if !slices.Contains(after, f) {
			f.close()
		}
	}
	s.moveOpenDocuments(before, after)
	s.watchFiles()
	s.syncFormatting()
	s.indexFolders(opened)
	releaseMemory()
}

// moveOpenDocuments gives the open documents another folder answers for since
// before became after to that folder: it indexes the editor's text and checks
// the document again.
func (s *Server) moveOpenDocuments(before, after []*folder) {
	moved := false
	for _, doc := range s.docs.All() {
		from, to := folderAmong(before, doc.URI), folderAmong(after, doc.URI)
		if from == to {
			continue
		}
		moved = true
		from.analysis.Closed(doc.URI)
		if !from.isClosed() && !from.workspace.Covers(doc.URI) {
			from.workspace.RemoveFile(doc.URI)
		}
		if !s.isPHPDocument(doc.URI) {
			// The folder before may have read it as PHP, by its framework.
			s.sendDiagnostics(doc, s.publishes.start(), []protocol.Diagnostic{})
			continue
		}
		s.reindexOpenDocumentNow(doc.URI)
		s.publishDiagnosticsInBackground(doc)
	}
	if moved {
		s.refreshTokens()
		s.refreshCodeLenses()
	}
}

// refreshTokens asks a client that takes it for the semantic tokens again.
func (s *Server) refreshTokens() {
	if s.clientRefreshesTokens {
		s.sendServerRequest("workspace/semanticTokens/refresh", nil)
	}
}
