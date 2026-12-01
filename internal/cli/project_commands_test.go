// Verify scoped help, flag handling, and usage errors through the real executable.

package cli

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestScopedCommandHelp(t *testing.T) {
	binary := buildCLI(t)
	directory := t.TempDir()
	for _, test := range []struct {
		args         []string
		want, absent []string
	}{
		{nil, []string{"  project ", "  library ", "  add "}, []string{"\n  help ", "  init ", "  local ", "  build ", "  sync ", "  check "}},
		{[]string{"project"}, []string{"Main commands:", "Utility commands:", "  init ", "  add ", "  sync ", "  build ", "  check "}, []string{"  local ", "Available Commands:", "Additional Commands:"}},
		{[]string{"project", "--help"}, []string{"Main commands:", "Utility commands:"}, []string{"Available Commands:"}},
		{[]string{"project", "add"}, []string{"  skill ", "  rule ", "  source "}, []string{"  group ", "  library ", "  repository ", "  local "}},
		{[]string{"project", "create"}, []string{"  skill ", "  group ", "  rule "}, nil},
		{[]string{"project", "fork"}, []string{"  skill ", "  rule "}, nil},
		{[]string{"project", "add", "source", "--help"}, []string{"without fetching", "trailguide project sync", "--repository", "--rules", "--skills"}, nil},
		{[]string{"project", "check", "--help"}, []string{"not whether application code follows"}, []string{"--config"}},
		{[]string{"project", "create", "rule", "-h"}, []string{"trailguide project create rule RULE_PATH", "--body-file"}, nil},
		{[]string{"library"}, []string{"  init ", "  add ", "  check "}, nil},
		{[]string{"library", "add"}, []string{"  skill ", "  rule ", "  group "}, nil},
	} {
		t.Run(strings.Join(test.args, " "), func(t *testing.T) {
			out, diagnostic, code := runCLI(t, binary, directory, test.args...)
			if code != 0 || diagnostic != "" {
				t.Fatal(code, out, diagnostic)
			}
			lastCommand := -1
			for _, want := range test.want {
				if !strings.Contains(out, want) {
					t.Fatalf("missing %q in %s", want, out)
				}

				if strings.HasPrefix(want, "  ") {
					position := strings.Index(out, "\n"+want)
					if position <= lastCommand {
						t.Fatalf("command %q is out of workflow order in %s", want, out)
					}
					lastCommand = position
				}
			}
			for _, absent := range test.absent {
				if strings.Contains(out, absent) {
					t.Fatalf("unexpected %q in %s", absent, out)
				}
			}
		})
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) != 0 {
		t.Fatal("help wrote files", entries, err)
	}
}

func TestScopedUsageErrors(t *testing.T) {
	binary := buildCLI(t)
	directory := t.TempDir()
	if out, diagnostic, code := runCLI(t, binary, directory, "project", "init"); code != 0 {
		t.Fatal(code, out, diagnostic)
	}
	before := projectFileContents(t, directory)
	for _, args := range [][]string{
		{"project", "build", "--config", "--json"},
		{"--json", "project", "build", "--config", "one", "--config", "two"},
		{"project", "--json", "add", "source", "team"},
		{"project", "create", "group", "techs/go", "--json"},
		{"project", "check", "unexpected", "--json"},
		{"project", "build", "--bad", "--json"},
		{"project", "add", "source", "team", "--version", ">= 1.0.0", "--json"},
	} {
		out, diagnostic, code := runCLI(t, binary, directory, args...)
		var result response
		if code != 2 || diagnostic != "" || json.Unmarshal([]byte(out), &result) != nil || result.Error == nil || result.Error.Kind != "usage" {
			t.Fatal(args, code, out, diagnostic)
		}
	}
	if !reflect.DeepEqual(before, projectFileContents(t, directory)) {
		t.Fatal("usage errors wrote files")
	}
}
