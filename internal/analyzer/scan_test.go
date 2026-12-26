package analyzer

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// Each scan of the project uses every CPU, so one waits for another to end,
// and stops waiting once it is cancelled.
func TestScansOfTheProjectTakeTurns(t *testing.T) {
	const uri = "file:///box.php"
	const source = "<?php\nnamespace App;\nclass Box { function go($size) {} }\n(new Box)->go(size: 1);\n"
	at := func(needle string) protocol.Position { return positionOf(t, source, needle) }
	for name, scan := range map[string]func(ctx context.Context, a *Analyzer, read func(string) string) bool{
		"references": func(ctx context.Context, a *Analyzer, read func(string) string) bool {
			return len(a.References(ctx, uri, source, at("Box {"), read).Locations) > 0
		},
		"rename": func(ctx context.Context, a *Analyzer, read func(string) string) bool {
			edit, _ := a.Rename(ctx, uri, source, at("$size"), "$length", read)
			return edit != nil
		},
		"moved classes": func(ctx context.Context, a *Analyzer, read func(string) string) bool {
			moves := newClassMoves()
			moves.add(uri, fileClass{"App", "Box"}, fileClass{"Shop", "Box"}, []string{"Box"})
			return len(a.moveClasses(ctx, moves, read)) > 0
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				idx := symbols.NewIndex()
				idx.IndexFile(uri, source)
				a := NewAnalyzer(idx, nil)
				release := make(chan struct{})
				go a.FindAllReferences(uri, source, at("Box {"), func(string) string {
					<-release
					return source
				})
				synctest.Wait()

				reads := 0
				read := func(string) string { reads++; return source }
				ctx, cancel := context.WithCancel(t.Context())
				cancelled, finished := make(chan bool, 1), make(chan bool, 1)
				go func() { cancelled <- scan(ctx, a, read) }()
				synctest.Wait()
				cancel()
				synctest.Wait()
				select {
				case <-cancelled:
				default:
					t.Fatal("a cancelled scan still waits for its turn")
				}
				go func() { finished <- scan(t.Context(), a, read) }()
				synctest.Wait()
				if reads != 0 || len(finished) != 0 {
					t.Errorf("a scan read %d files while another ran", reads)
				}
				close(release)
				if !<-finished {
					t.Error("the scan finds nothing once its turn comes")
				}
			})
		})
	}
}
