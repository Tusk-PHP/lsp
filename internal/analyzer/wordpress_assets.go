package analyzer

import (
	frameworkwordpress "github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
)

// SetWordPressAssets gives definition the places that register a WordPress
// project's scripts and styles.
func (a *Analyzer) SetWordPressAssets(assets *frameworkwordpress.Assets) {
	a.wordpressAssets = assets
}

// wordpressAssetDefinition is where the script or style whose handle the
// cursor is on is registered, or nil.
func (a *Analyzer) wordpressAssetDefinition(ctx *sourcectx.CursorContext) *protocol.Location {
	arg, _ := ctx.CallArg()
	handle, ok := a.wordpressAssets.HandleArg(arg)
	if !ok {
		return nil
	}
	asset, ok := a.wordpressAssets.Find(ctx.URI, handle)
	if !ok {
		return nil
	}
	return &protocol.Location{URI: asset.URI, Range: asset.Range}
}
