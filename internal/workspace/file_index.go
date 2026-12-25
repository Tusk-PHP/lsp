package workspace

import (
	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// IndexFile indexes uri's new text source and re-analyses what it declares.
// castDependents are the other model files whose attribute cast types were
// read from a class uri declares, before or after the edit: pass them to
// RefreshModels, in the background.
func (ws *Bootstrapped) IndexFile(uri, source string) (castDependents []string) {
	if indexing.IsBlade(uri) {
		ws.indexViewClass(uri, source)
		ws.Index.AddTemplateFile(uri)
		ws.indexViewNames(uri, source)
		return nil
	}
	tracked := false
	var before []string
	if path, err := symbols.URIToPath(uri); err == nil && indexing.IsIDEHelperFile(path) {
		ws.Index.IndexIDEHelperFile(uri, source)
	} else {
		tracked = ws.castDependents.tracking()
		if tracked {
			before = declaredClasses(ws.Index, uri)
		}
		ws.Index.IndexFile(uri, source)
	}
	ws.indexViewNames(uri, source)
	ws.updateFromTree(uri, source)
	if tracked {
		castDependents = ws.castDependents.of(append(before, declaredClasses(ws.Index, uri)...), uri)
	}
	return castDependents
}

// indexViewNames reads the view data and Livewire events a file names. It
// comes after the index update, the other way round from IndexWorkspace: when
// both read a file at once and the index ends with this text, so do these. A
// server compares only the index's text with the editor's afterwards.
func (ws *Bootstrapped) indexViewNames(uri, source string) {
	ws.ViewData.IndexFile(uri, source)
	ws.LivewireEvents.IndexFile(uri, source)
}

// indexViewClass indexes the class a Livewire single-file component declares
// in its view, or a Volt one's functions stand for, so the view's `$this` and
// its members are known, or drops the one the view declared before.
func (ws *Bootstrapped) indexViewClass(uri, source string) {
	if class, block := livewire.FunctionalClass(uri, source); class != nil {
		ws.Index.IndexFile(uri, block)
		ws.Index.DeclareClass(uri, class)
		livewire.AddMembers(ws.Index, uri)
		return
	}
	class, ok := livewire.ClassSource(source)
	if !ok && len(ws.Index.GetFileSymbols(uri)) == 0 {
		return
	}
	ws.Index.IndexFile(uri, class)
	if ok {
		livewire.AddMembers(ws.Index, uri)
	}
}

// reparsed completes a file parsed again under another version of PHP.
func (ws *Bootstrapped) reparsed(uri, source string) {
	if class, _ := livewire.FunctionalClass(uri, source); class != nil && indexing.IsBlade(uri) {
		ws.Index.DeclareClass(uri, class)
	}
	ws.updateFromTree(uri, source)
}

func (ws *Bootstrapped) updateFromTree(uri, source string) {
	if path, err := symbols.URIToPath(uri); err != nil || !indexing.IsIDEHelperFile(path) {
		ws.UpdateFile(uri, source)
		ws.ValidationExtensions.IndexFile(uri, source)
		ws.ValidationHelpers.IndexFile(uri, source)
		ws.WordPressTemplates.IndexFile(uri, source)
		ws.WordPressThemes.AddFile(uri)
		if ws.WordPressHooks != nil {
			_, file, _ := ws.Index.IndexedParse(uri, source)
			ws.WordPressHooks.IndexFile(uri, source, file)
			ws.WordPressAssets.IndexFile(uri, source, file)
			// The index changed first: an answer worked out meanwhile from
			// the hooks as they were isn't kept.
			ws.Index.AnswersChanged()
		}
		_, file, _ := ws.Index.IndexedParse(uri, source)
		if ws.Pest.IndexFile(uri, source, file) {
			ws.Index.AnswersChanged() // as above
		}
		ws.TwigData.IndexFile(uri, source)
	}
	if ws.RouteIndex != nil {
		ws.RouteIndex.IndexFile(uri, source)
	}
	ws.Authorization.IndexFile(uri, source)
}

// RemoveFile drops uri from the index. castDependents are as for IndexFile.
func (ws *Bootstrapped) RemoveFile(uri string) (castDependents []string) {
	if ws.castDependents.tracking() {
		castDependents = ws.castDependents.of(declaredClasses(ws.Index, uri), uri)
	}
	ws.Index.RemoveFile(uri)
	ws.ValidationExtensions.IndexFile(uri, "")
	ws.forgetProjectFile(uri)
	return castDependents
}

func (ws *Bootstrapped) forgetProjectFile(uri string) {
	ws.castDependents.set(uri, nil)
	ws.repositories.Forget(uri)
	ws.ViewData.IndexFile(uri, "")
	ws.LivewireEvents.IndexFile(uri, "")
	ws.WordPressTemplates.IndexFile(uri, "")
	ws.WordPressThemes.RemoveFile(uri)
	if ws.WordPressHooks != nil {
		ws.WordPressHooks.IndexFile(uri, "", nil)
		ws.WordPressAssets.IndexFile(uri, "", nil)
		ws.Index.AnswersChanged()
	}
	if ws.Pest.IndexFile(uri, "", nil) {
		ws.Index.AnswersChanged()
	}
	ws.TwigData.IndexFile(uri, "")
	ws.ValidationHelpers.IndexFile(uri, "")
	ws.SymfonyCommands.UpdateFile(uri, "")
	ws.SymfonyMessageHandlers.UpdateFile(ws.Index, uri)
	ws.SymfonyForms.UpdateFile(uri)
	ws.DrupalHooks.UpdateFile(ws.Index, uri)
	ws.DrupalPlugins.UpdateFile(ws.Index, uri)
	ws.DrupalRoutes.UpdateFile(ws.Index, uri)
	ws.Container.UpdateShopwareEntities(uri)
	if ws.RouteIndex != nil {
		ws.RouteIndex.RemoveFile(uri)
	}
	ws.Authorization.IndexFile(uri, "")
}
