package lsp

import "testing"

// openForRename opens source at a URI outside the workspace and returns a
// function that asks to rename what is offset bytes into needle.
func openForRename(t *testing.T, source string) func(needle string, offset int, newName string) map[string]interface{} {
	t.Helper()
	h := initHarness(t)
	t.Cleanup(h.close)
	const uri = "file:///tmp/rename_refused.php"
	h.notify("textDocument/didOpen", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri, "languageId": "php", "version": 1, "text": source},
	})
	return func(needle string, offset int, newName string) map[string]interface{} {
		return h.readResponse(h.send("textDocument/rename", map[string]interface{}{
			"textDocument": map[string]interface{}{"uri": uri},
			"position":     posOf(t, source, needle, offset),
			"newName":      newName,
		}))
	}
}

func wantRenameRefused(t *testing.T, resp map[string]interface{}, message string) {
	t.Helper()
	rpcErr, _ := resp["error"].(map[string]interface{})
	if resp["result"] != nil || rpcErr == nil || rpcErr["code"] != float64(codeRequestFailed) || rpcErr["message"] != message {
		t.Errorf("got %v, want RequestFailed with %q and no edits", resp, message)
	}
}

func TestRenameToAnInvalidNameIsRefused(t *testing.T) {
	t.Parallel()
	rename := openForRename(t, `<?php
class ZebraToRename {}
function fooToRename(ZebraToRename $x) { return new ZebraToRename(); }
`)
	wantRenameRefused(t, rename("ZebraToRename {", 1, "bad-name"), `"bad-name" isn't a valid PHP class name`)
	wantRenameRefused(t, rename("ZebraToRename {", 1, "123"), `"123" isn't a valid PHP class name`)
	wantRenameRefused(t, rename("ZebraToRename {", 1, "string"), `"string" is reserved by PHP and can't be the class's name`)
	wantRenameRefused(t, rename("$x", 1, "bad-name"), `"bad-name" isn't a valid PHP variable name`)

	resp := rename("ZebraToRename {", 1, "Quagga")
	result, _ := resp["result"].(map[string]interface{})
	if changes, _ := result["changes"].(map[string]interface{}); resp["error"] != nil || len(changes) != 1 {
		t.Errorf("a valid name still renames, got %v", resp)
	}
}

func TestRenameThatWouldMergeVariablesIsRefused(t *testing.T) {
	t.Parallel()
	rename := openForRename(t, `<?php
function priceToRename(int $base, int $fee): int {
    $total = $base * 2;
    return $total + $fee;
}
`)
	wantRenameRefused(t, rename("$total", 1, "fee"), "$fee is already used in the scope of $total: renaming would mix up the two variables")

	resp := rename("$total", 1, "other")
	result, _ := resp["result"].(map[string]interface{})
	if changes, _ := result["changes"].(map[string]interface{}); resp["error"] != nil || len(changes) != 1 {
		t.Errorf("a free name still renames, got %v", resp)
	}
}

func TestRenameToADeclaredNameIsRefused(t *testing.T) {
	t.Parallel()
	rename := openForRename(t, `<?php
class OrderToRename {
    public function total() {}
    public function subtotal() {}
}
`)
	wantRenameRefused(t, rename("total", 1, "subtotal"), "total() can't be renamed: OrderToRename::subtotal() is already declared")
}
