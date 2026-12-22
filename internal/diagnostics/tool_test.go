package diagnostics

import (
	"log"
	"strings"
	"testing"
)

func TestToolEnabled(t *testing.T) {
	on, off := true, false
	for _, tc := range []struct {
		name            string
		startsProcesses bool
		configured      *bool
		want            bool
	}{
		{"unset, where processes start", true, nil, true},
		{"turned on, where processes start", true, &on, true},
		{"turned off, where processes start", true, &off, false},
		{"unset, where processes can't start", false, nil, false},
		{"turned on, where processes can't start", false, &on, false},
	} {
		if got := toolEnabled(tc.startsProcesses, tc.configured); got != tc.want {
			t.Errorf("%s: toolEnabled = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestOutputTuskCannotReadIsLogged(t *testing.T) {
	const (
		paoPHPStan = `{"tool":"phpstan","result":"failed","errors":1,"error_details":{"/a.php":[{"line":2,"message":"x","identifier":"y"}]}}`
		pintAgent  = `{"tool":"pint","result":"fail","files":[{"path":"a.php","fixers":["braces"]}]}`
	)
	long := strings.Repeat("é", 400)
	for _, tc := range []struct {
		name, tool, output string
		logged             string // "" when the output is understood
	}{
		{"PHPStan's report rewritten for an agent", "PHPStan", paoPHPStan, `"tool":"phpstan"`},
		{"PHPStan without JSON", "PHPStan", "No files found to analyse.", "No files found to analyse."},
		{"PHPStan's JSON cut short", "PHPStan", `{"totals":{"errors":0`, `{"totals":{"errors":0`},
		{"PHPStan with findings of another shape", "PHPStan", `{"totals":{},"files":{"/a.php":[]}}`, `"/a.php"`},
		{"PHPStan silent", "PHPStan", "", "nothing"},
		{"PHPStan on a clean file", "PHPStan", `{"totals":{"errors":0,"file_errors":0},"files":[],"errors":[]}`, ""},
		{"Pint's report for an agent", "Pint", pintAgent, `"tool":"pint"`},
		{"Pint's clean report for an agent", "Pint", `{"tool":"pint","result":"passed"}`, `"result":"passed"`},
		{"Pint naming a file and no fixer", "Pint", `{"files":[{"name":"a.php"}]}`, `"name":"a.php"`},
		{"Pint without JSON", "Pint", "PASS", "PASS"},
		{"Pint's JSON cut short", "Pint", `{"files":[`, `{"files":[`},
		{"Pint on a clean file", "Pint", `{"files":[]}`, ""},
		{"a long output", "Pint", long, strings.Repeat("é", 300) + "…"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := &strings.Builder{}
			tool := externalTool{label: tc.tool, logger: log.New(logs, "", 0)}
			var diags []Diagnostic
			if tc.tool == "Pint" {
				diags = (&pintRunner{externalTool: tool}).parseOutput([]byte(tc.output))
			} else {
				diags = (&phpstanRunner{externalTool: tool}).parseOutput([]byte(tc.output), nil)
			}
			if len(diags) != 0 {
				t.Errorf("nothing is reported, got %+v", diags)
			}
			got := logs.String()
			if tc.logged == "" {
				if got != "" {
					t.Errorf("a clean report is not worth a log line, got %q", got)
				}
				return
			}
			if !strings.Contains(got, tc.tool+" answered with output Tusk can't read") || !strings.Contains(got, tc.logged) {
				t.Errorf("the log names the tool and shows its output, got %q", got)
			}
		})
	}
}
