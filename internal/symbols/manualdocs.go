package symbols

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"io"
	"strings"
	"sync"

	"github.com/Tusk-PHP/parser/token"
)

// builtinManualGz is the hover text of PHP's functions and methods, taken
// from the PHP manual (https://github.com/php/doc-en, CC BY 3.0) by
// `php scripts/generate-builtins.php manual`.
//
//go:embed builtin_manual.json.gz
var builtinManualGz []byte

// ManualDoc is what the PHP manual says of a builtin function or method.
type ManualDoc struct {
	Summary string
	// Params holds each documented parameter's description by name ("$url").
	Params  map[string]string
	Returns string
}

type manualEntry struct {
	S string      `json:"s"`
	P [][2]string `json:"p"`
	R string      `json:"r"`
}

// builtinManual is decoded on the first hover that needs it, and kept: about
// 1.3 MB for every function and method in the manual.
var builtinManual = sync.OnceValue(func() map[string]manualEntry { return decodeManual(builtinManualGz) })

// decodeManual reads the gzipped JSON the generator writes. Data it can't
// read gives no entries, so hover goes without the manual's text.
func decodeManual(gz []byte) map[string]manualEntry {
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil
	}
	var entries map[string]manualEntry
	if json.Unmarshal(raw, &entries) != nil {
		return nil
	}
	return entries
}

// PHPManualDoc returns the PHP manual's description of a builtin function, or
// of a method given the class that declares it, or nil when sym isn't one of
// PHP's own builtins or the manual has no page for it.
func PHPManualDoc(sym *Symbol, owner *Symbol) *ManualDoc {
	if sym == nil || !inPHPManual(sym) {
		return nil
	}
	var key string
	switch sym.Kind {
	case KindFunction:
		key = token.FoldName(strings.TrimLeft(fqnOrName(sym), "\\"))
	case KindMethod:
		if owner == nil {
			return nil
		}
		key = token.FoldName(strings.TrimLeft(fqnOrName(owner), "\\")) + "::" + token.FoldName(sym.Name)
	default:
		return nil
	}
	entry, ok := builtinManual()[key]
	if !ok {
		return nil
	}
	doc := &ManualDoc{Summary: entry.S, Returns: entry.R, Params: make(map[string]string, len(entry.P))}
	for _, p := range entry.P {
		doc.Params[p[0]] = p[1]
	}
	return doc
}
