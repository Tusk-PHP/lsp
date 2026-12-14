package main

import "testing"

func TestExpandVarsReadsTheEnvironment(t *testing.T) {
	t.Setenv("LSPBENCH_TEST_KEY", "secret")
	vars := map[string]string{"tools": "/t"}

	if got := expandVars("{{tools}}/x {{env:LSPBENCH_TEST_KEY}}", vars); got != "/t/x secret" {
		t.Fatalf("got %q", got)
	}
	if got := expandVars("{{env:LSPBENCH_TEST_UNSET}}", vars); got != "" {
		t.Fatalf("an unset variable expands to %q, want empty", got)
	}
}
