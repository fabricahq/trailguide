// Exercise init's question about which agents to install skills for, in a real terminal.

package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/internal/test/terminalfixture"
)

// TestInteractiveInitAsksInstallFor checks that init in a terminal asks for agents on a new project, takes the
// default for an empty answer, asks again after an unknown agent, and doesn't ask when the flag answers it.
func TestInteractiveInitAsksInstallFor(t *testing.T) {
	binary := buildCLI(t)
	const question = "or none [claude-code, codex]:"
	for _, tc := range []struct {
		name  string
		args  []string
		steps []terminalfixture.Step
		want  string
	}{
		{"default", nil, []terminalfixture.Step{{Prompt: question, Answer: ""}}, "installFor: [claude-code, codex]"},
		{"chosen", nil, []terminalfixture.Step{{Prompt: question, Answer: "cursor, claude-code"}}, "installFor: [cursor, claude-code]"},
		{"none", nil, []terminalfixture.Step{{Prompt: question, Answer: "none"}}, "installFor: []"},
		{"retry", nil, []terminalfixture.Step{{Prompt: question, Answer: "claude"}, {Prompt: question, Answer: "codex"}}, "installFor: [codex]"},
		{"flag", []string{"--install-for", "opencode"}, nil, "installFor: [opencode]"},
		{"non-interactive", []string{"--non-interactive"}, nil, "installFor: [claude-code, codex]"},
		{"json", []string{"--json"}, nil, "installFor: [claude-code, codex]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			directory := t.TempDir()
			args := append([]string{"project", "init"}, tc.args...)
			result, err := terminalfixture.Run(context.Background(), binary, directory, args, tc.steps)
			if err != nil {
				t.Fatal(err, result)
			}
			if result.ExitCode != 0 {
				t.Fatal(result)
			}
			if tc.steps == nil && strings.Contains(result.Transcript, "Which agents") {
				t.Fatal("asked although --install-for answered", result.Transcript)
			}
			if tc.name == "retry" && !strings.Contains(result.Transcript, `"claude" names no agent Trail Guide knows`) {
				t.Fatal("missing retry reason", result.Transcript)
			}
			data, err := os.ReadFile(filepath.Join(directory, ".trailguide/config.yaml"))
			if err != nil || !strings.Contains(string(data), tc.want) {
				t.Fatalf("config.yaml lacks %q: %s %v", tc.want, data, err)
			}
			again, err := terminalfixture.Run(context.Background(), binary, directory, []string{"project", "init"}, nil)
			if err != nil || again.ExitCode != 0 || strings.Contains(again.Transcript, "Which agents") {
				t.Fatal("rerun asked or failed", again, err)
			}
		})
	}
}
