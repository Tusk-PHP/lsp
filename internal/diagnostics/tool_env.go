package diagnostics

import "strings"

// agentVariables are the environment variables laravel/agent-detector reads.
// A server started by an AI agent inherits them, and tools that find one
// answer the agent, in their own JSON, instead of in the format Tusk asks for:
// Pint does it itself, and laravel/pao does it for PHPStan.
var agentVariables = map[string]bool{
	"AI_AGENT":                       true,
	"AMP_CURRENT_THREAD_ID":          true,
	"ANTIGRAVITY_AGENT":              true,
	"ANTIGRAVITY_CLI_ALIAS":          true,
	"AUGMENT_AGENT":                  true,
	"CLAUDECODE":                     true,
	"CLAUDE_CODE":                    true,
	"CLINE_ACTIVE":                   true,
	"CODEX_CI":                       true,
	"CODEX_SANDBOX":                  true,
	"CODEX_SANDBOX_NETWORK_DISABLED": true,
	"CODEX_THREAD_ID":                true,
	"COPILOT_AGENT_SESSION_ID":       true,
	"COPILOT_ALLOW_ALL":              true,
	"COPILOT_CLI":                    true,
	"COPILOT_GITHUB_TOKEN":           true,
	"COPILOT_MODEL":                  true,
	"CRUSH":                          true,
	"CURSOR_AGENT":                   true,
	"GEMINI_CLI":                     true,
	"GOOSE_TERMINAL":                 true,
	"GROK_PLUGIN_DATA":               true,
	"GROK_PLUGIN_ROOT":               true,
	"JUNIE_DATA":                     true,
	"JUNIE_SHIM_PATH":                true,
	"KIMI_PLUGIN_ROOT":               true,
	"KIRO_AGENT_PATH":                true,
	"MATTERHORN_SESSION_ID":          true,
	"OPENCLAW_SHELL":                 true,
	"OPENCODE":                       true,
	"OPENCODE_CLIENT":                true,
	"PI_CODING_AGENT":                true,
	"QWEN_CODE":                      true,
	"REPL_ID":                        true,
	"TERM_PROGRAM":                   true, // Zed and Kiro
	"WINDSURF_CASCADE_TERMINAL":      true,
	"ZCODE_ENV":                      true,
}

// toolEnviron is environ as an external tool gets it: without the variables
// that announce an AI agent, and with laravel/pao off.
func toolEnviron(environ []string) []string {
	kept := make([]string, 0, len(environ)+1)
	for _, entry := range environ {
		if name, _, _ := strings.Cut(entry, "="); !agentVariables[name] && name != "PAO_DISABLE" {
			kept = append(kept, entry)
		}
	}
	return append(kept, "PAO_DISABLE=1")
}
