package lsp

import (
	"testing"
)

func TestCallHierarchyThroughTheServer(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	defer h.close()
	init := h.readResponse(h.send("initialize", initParams()))
	if caps := init["result"].(map[string]interface{})["capabilities"].(map[string]interface{}); caps["callHierarchyProvider"] != true {
		t.Fatalf("callHierarchyProvider not advertised: %v", caps)
	}
	h.notify("initialized", map[string]interface{}{})
	uri := rootURI() + "/call_probe.php"
	text := "<?php\nfunction cpLeaf() {}\nfunction cpMid() { cpLeaf(); }\nfunction cpTop() { cpMid(); cpMid(); }\n"
	h.notify("textDocument/didOpen", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri, "languageId": "php", "version": 1, "text": text},
	})
	resp := h.readResponse(h.send("textDocument/prepareCallHierarchy", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri},
		"position":     map[string]interface{}{"line": 2, "character": 10},
	}))
	items, _ := resp["result"].([]interface{})
	if len(items) != 1 {
		t.Fatalf("prepare: %v", resp)
	}
	mid := items[0].(map[string]interface{})
	if mid["name"] != "cpMid" {
		t.Fatalf("item: %v", mid)
	}
	in := h.readResponse(h.send("callHierarchy/incomingCalls", map[string]interface{}{"item": mid}))
	calls, _ := in["result"].([]interface{})
	if len(calls) != 1 {
		t.Fatalf("incoming: %v", in)
	}
	call := calls[0].(map[string]interface{})
	if call["from"].(map[string]interface{})["name"] != "cpTop" || len(call["fromRanges"].([]interface{})) != 2 {
		t.Errorf("incoming call: %v", call)
	}
	out := h.readResponse(h.send("callHierarchy/outgoingCalls", map[string]interface{}{"item": mid}))
	calls, _ = out["result"].([]interface{})
	if len(calls) != 1 || calls[0].(map[string]interface{})["to"].(map[string]interface{})["name"] != "cpLeaf" {
		t.Errorf("outgoing: %v", out)
	}
	for _, method := range []string{"textDocument/prepareCallHierarchy", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls"} {
		resp := h.readResponse(h.send(method, "not an object"))
		if errObj, _ := resp["error"].(map[string]interface{}); errObj == nil || errObj["code"] != float64(-32602) {
			t.Errorf("%s with invalid params: %v", method, resp)
		}
	}
}
