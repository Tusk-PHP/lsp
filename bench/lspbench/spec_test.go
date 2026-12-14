package main

import (
	"os"
	"testing"
)

func TestSecretsReachOnlyTheSpecThatNamesThem(t *testing.T) {
	t.Setenv("LSPBENCH_TEST_KEY", "s3cret")
	specs, err := LoadServers("../servers.json")
	if err != nil {
		t.Fatal(err)
	}
	specs = append(specs, ServerSpec{ID: "x", InitOptions: map[string]interface{}{"key": "{{env:LSPBENCH_TEST_KEY}}"}})

	secrets := takeSecrets(specs)
	if _, ok := os.LookupEnv("LSPBENCH_TEST_KEY"); ok {
		t.Fatal("the secret is still in the environment, so every server would inherit it")
	}
	if _, ok := secrets["INTELEPHENSE_LICENCE_KEY"]; !ok {
		t.Error("servers.json's Intelephense licence key wasn't taken")
	}

	vars := secretVars(map[string]string{"tools": "/t"}, secrets)
	opts := expandMap(specs[len(specs)-1].InitOptions, vars)
	if opts["key"] != "s3cret" {
		t.Errorf("init option = %q, want the secret", opts["key"])
	}
	if got := expandVars("{{tools}} {{env:LSPBENCH_TEST_OTHER}}", vars); got != "/t " {
		t.Errorf("a variable no spec names expands to %q, want nothing", got)
	}
	if got := redact("licence s3cret rejected", secrets); got != "licence [redacted] rejected" {
		t.Errorf("redact = %q", got)
	}
}
