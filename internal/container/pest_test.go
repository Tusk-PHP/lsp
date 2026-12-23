package container

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/framework/pest"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestEngineAsksPestForAClosuresThis(t *testing.T) {
	ca := NewContainerAnalyzer(symbols.NewIndex(), t.TempDir(), "none")
	if NewEngine(symbols.NewIndex(), ca).ClosureThis != nil {
		t.Error("nothing to ask before SetPest")
	}
	ca.SetPest(pest.NewBindings())
	if NewEngine(symbols.NewIndex(), ca).ClosureThis == nil {
		t.Error("the engine doesn't ask Pest")
	}
}
