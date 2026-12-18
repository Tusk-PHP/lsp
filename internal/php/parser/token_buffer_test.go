package parser

import (
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	"github.com/Tusk-PHP/lsp/internal/php/token"
)

func TestKeptTreeOutlivesItsPooledTokenBuffer(t *testing.T) {
	sources := []string{
		"<?php\n/** Doc. */\nfunction f(int $a): int { return g($a, [1, 2]); }\n",
		"<?php\nclass C extends B { public function m() { return (fn() => $this->x)(); } }\n",
		"#!/usr/bin/env php\n<?php echo 'x';\n",
		"<html><?php if ($a): ?>b<?php endif; ?></html>",
		strings.Repeat("<?php $a = foo(1, 2) + bar(3); ?>\n", 200),
	}
	kept := make([]any, len(sources))
	for i, src := range sources {
		kept[i] = Parse(src, token.Latest)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 50 {
				for _, src := range sources {
					Parse(src, token.Latest)
					ParseCode(src, token.Latest)
				}
			}
		})
	}
	wg.Wait()
	for i, src := range sources {
		if want := Parse(src, token.Latest); !reflect.DeepEqual(kept[i], want) {
			t.Errorf("tree of source %d changed after later parses reused its token buffer", i)
		}
	}
}

func TestOversizedTokenBuffersAreNotPooled(t *testing.T) {
	huge := make([]lexer.Token, 0, maxPooledTokens+1)
	putTokenBuffer(&huge)
	for range 4 {
		if buf := tokenBuffers.Get().(*[]lexer.Token); cap(*buf) > maxPooledTokens {
			t.Fatalf("pooled a buffer of %d tokens", cap(*buf))
		}
	}
}
