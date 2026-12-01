// Verify project authoring through the installed command shape with no JavaScript runtime or Git.

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAuthoringCLIProcess creates, extends, builds, and checks a local-only project through the real binary.
func TestAuthoringCLIProcess(t *testing.T) {
	binary := buildCLI(t)
	directory := t.TempDir()
	for _, args := range [][]string{
		{"project", "init", "--non-interactive"},
		{"project", "init"},
		{"project", "create", "group", "techs/go", "--name", "Go", "--description", "Go guidance.", "--when-to-read", "When editing Go."},
		{"project", "create", "rule", "techs/go/errors", "--title", "Return errors", "--impact", "HIGH", "--impact-description", "Preserve failures.", "--when-to-read", "When calling functions.", "--body-file", "body.md"},
		{"project", "build"}, {"project", "check"},
		{"project", "add", "source", "team", "--repository", "https://github.com/acme/rules", "--ref", "v1.2.3", "--rules", "techs/go/*"},
	} {
		if err := os.WriteFile(filepath.Join(directory, "body.md"), []byte("# Return errors\n\nReturn failures to callers.\n"), 0600); err != nil {
			t.Fatal(err)
		}
		stdout, stderr, code := runCLI(t, binary, directory, args...)
		if code != 0 || stderr != "" || stdout == "" {
			t.Fatalf("%v: exit%d stdout=%s stderr=%s", args, code, stdout, stderr)
		}
	}
	for _, args := range [][]string{{"project", "create", "group", "techs/rust"}, {"project", "add", "source", "remote", "--repository", "https://github.com/acme/other", "--ref", "refs/remotes/origin/main"}} {
		stdout, stderr, code := runCLI(t, binary, directory, args...)
		if code != 2 || stdout != "" || !strings.Contains(stderr, "usage") {
			t.Fatal(args, code, stdout, stderr)
		}
	}
	if _, err := os.Stat(filepath.Join(directory, ".trailguide/vendor")); !os.IsNotExist(err) {
		t.Fatal("authoring unexpectedly fetched source", err)
	}
}

// TestProjectAddSource_RecordsAPathOnlyWithABranchTagOrCommit records a source's --path in the configuration, and
// refuses --path without a ref, with a library release ref, and with a path that isn't a folder of the repository,
// with the documented error and without writing anything.
func TestProjectAddSource_RecordsAPathOnlyWithABranchTagOrCommit(t *testing.T) {
	binary := buildCLI(t)
	directory := t.TempDir()
	if _, stderr, code := runCLI(t, binary, directory, "project", "init", "--non-interactive"); code != 0 {
		t.Fatal(code, stderr)
	}
	config := filepath.Join(directory, ".trailguide", "config.yaml")
	before, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	add := []string{"--json", "project", "add", "source", "pstack", "--repository", "https://github.com/cursor/plugins.git"}
	for name, test := range map[string]struct {
		args                 []string
		code, kind, location string
	}{
		"no ref":         {[]string{"--path", "pstack"}, "ref-required", "operation", ""},
		"latest-release": {[]string{"--path", "pstack", "--ref", "latest-release"}, "", "validation", "--ref"},
		"a release":      {[]string{"--path", "pstack", "--ref", "release/3"}, "", "validation", "--ref"},
		"dot segments":   {[]string{"--path", "../pstack", "--ref", "main"}, "", "validation", "--path"},
	} {
		t.Run(name, func(t *testing.T) {
			stdout, _, code := runCLI(t, binary, directory, append(append([]string{}, add...), test.args...)...)
			var result struct {
				OK    bool
				Error struct{ Code, Kind, Location string }
			}
			if code != 1 || json.Unmarshal([]byte(stdout), &result) != nil || result.OK || result.Error.Code != test.code || result.Error.Kind != test.kind || result.Error.Location != test.location {
				t.Fatalf("exit %d: %s", code, stdout)
			}
			if after, err := os.ReadFile(config); err != nil || string(after) != string(before) {
				t.Fatalf("changed the configuration: %v\n%s", err, after)
			}
		})
	}
	args := []string{"project", "add", "source", "pstack", "--repository", "https://github.com/cursor/plugins.git", "--path", "pstack", "--ref", "main", "--skills", "skills/architect", "--non-interactive"}
	if _, stderr, code := runCLI(t, binary, directory, args...); code != 0 {
		t.Fatal(code, stderr)
	}
	after, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(after), "path: pstack") || !strings.Contains(string(after), "pstack:skills/architect") {
		t.Fatalf("configuration:\n%s", after)
	}
}
