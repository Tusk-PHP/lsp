package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

func TestSecretsComeFromAFileThatIsThenDeleted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte("from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LSPBENCH_TEST_KEY", "from-env")
	t.Setenv("LSPBENCH_TEST_KEY_FILE", path)
	specs := []ServerSpec{{ID: "x", InitOptions: map[string]interface{}{"key": "{{env:LSPBENCH_TEST_KEY}}"}}}

	if got := takeSecrets(specs)["LSPBENCH_TEST_KEY"]; got != "from-file" {
		t.Errorf("secret = %q, want the file's", got)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("the secret's file is still there")
	}
	for _, name := range []string{"LSPBENCH_TEST_KEY", "LSPBENCH_TEST_KEY_FILE"} {
		if _, ok := os.LookupEnv(name); ok {
			t.Errorf("%s is still in the environment", name)
		}
	}

	t.Setenv("LSPBENCH_TEST_KEY_FILE", path)
	if got := takeSecrets(specs)["LSPBENCH_TEST_KEY"]; got != "" {
		t.Errorf("a missing file gave %q, want no secret", got)
	}
}

func TestRedactRunCoversEveryField(t *testing.T) {
	secrets := map[string]string{"K": `s3"cret`}
	run := redactRun(ServerRun{
		Command:    []string{"server", `--key=s3"cret`},
		Version:    `1.0 s3"cret`,
		Error:      `bad s3"cret`,
		StderrTail: `s3"cret`,
		Notes:      `s3"cret`,
		Cases: []CaseResult{{ID: "c", Detail: `got s3"cret`, Tags: []string{`s3"cret`}, Meta: map[string]interface{}{
			`s3"cret`: []interface{}{`s3"cret`, 1.0, map[string]interface{}{"k": `s3"cret`}},
			"list":    []string{`s3"cret`},
		}}},
	}, secrets)
	raw, _ := json.Marshal(run)
	if strings.Contains(string(raw), "s3") {
		t.Errorf("a secret survived: %s", raw)
	}
	if run.Cases[0].Detail != "got [redacted]" || run.Command[1] != "--key=[redacted]" {
		t.Errorf("redacted run = %+v", run)
	}
	if same := redactRun(ServerRun{Error: "x"}, map[string]string{"K": ""}); same.Error != "x" {
		t.Errorf("no secret changed the run: %+v", same)
	}
}
