// Follow interactive rule authoring through editing the draft and executing the displayed completion commands.

package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/internal/test/terminalfixture"
)

func TestRuleAuthoringGuidance(t *testing.T) {
	binary := buildCLI(t)
	for _, scope := range []string{"project", "library"} {
		for _, custom := range []bool{false, true} {
			if custom && scope == "project" {
				continue
			}
			name := scope
			if custom {
				name += "/custom"
			}
			t.Run(name, func(t *testing.T) {
				directory := t.TempDir()
				var location []string
				if custom {
					location = []string{"--directory", "shared 'rules'"}
				}
				run := func(args ...string) string {
					t.Helper()
					out, diagnostic, code := runCLI(t, binary, directory, append(args, location...)...)
					if code != 0 || diagnostic != "" {
						t.Fatal(code, out, diagnostic)
					}
					return out
				}
				run(scope, "init")
				groupOutput := run(scope, authorVerb(scope), "group", "techs/go", "--name", "Go", "--description", "Go guidance.", "--when-to-read", "When writing Go.")
				steps := []terminalfixture.Step{
					{Prompt: "Rule title:", Answer: "Return errors to the caller"},
					{Prompt: "When to read:", Answer: "When calling fallible operations."},
					{Prompt: "Impact (CRITICAL, HIGH, MEDIUM-HIGH, MEDIUM, LOW-MEDIUM, LOW):", Answer: "HIGH"},
					{Prompt: "Why it matters:", Answer: "Keep failures visible."},
				}
				var example string
				for _, line := range strings.Split(groupOutput, "\n") {
					if strings.HasPrefix(strings.TrimSpace(line), "trailguide ") {
						example = strings.TrimSpace(line)
						break
					}
				}
				if !strings.HasPrefix(example, "trailguide "+scope+" "+authorVerb(scope)+" rule techs/go/my-rule") {
					t.Fatal("missing group-specific rule command", groupOutput)
				}
				// Follow the displayed command after choosing a slug; retain its quoted location options.
				example = strings.Replace(example, "my-rule", "return-errors", 1)
				example = strings.Replace(example, "trailguide", "'"+strings.ReplaceAll(binary, "'", "'\"'\"'")+"'", 1)
				result, err := terminalfixture.Run(context.Background(), "/bin/sh", directory, []string{"-c", example}, steps)
				if err != nil || result.ExitCode != 0 {
					t.Fatal(err, result)
				}
				heading := "Adding a rule at: techs/go/return-errors"
				if scope == "project" {
					heading = "Adding a project-only rule at: techs/go/return-errors"
					for _, text := range []string{"This rule belongs to this project.", "Its file is stored in:", ".trailguide/rules/techs/go/return-errors.md"} {
						if !strings.Contains(result.Transcript, text) {
							t.Fatal("missing project ownership", result.Transcript)
						}
					}
				}
				discovery := "Project-only groups and rules are discovered automatically when you build; you don't need to list them in config.yaml."
				for _, output := range []string{groupOutput, result.Stdout} {
					if strings.Contains(output, discovery) != (scope == "project") {
						t.Fatal("incorrect discovery scope", output)
					}
				}
				for _, text := range []string{heading, "- A rule gives agents guidance", `- The path "techs/go/return-errors" uniquely identifies this rule.`, "Enter your rule's details below.", "Example rule:", "Title: Test boundary conditions", "Rule text:", "Then edit the created Markdown file"} {
					if !strings.Contains(result.Transcript, text) {
						t.Fatalf("missing orientation %q: %s", text, result.Transcript)
					}
				}
				if strings.Count(result.Transcript, "Example rule:") != 1 || strings.Index(result.Transcript, "Example rule:") > strings.Index(result.Transcript, "Rule title:") {
					t.Fatal("example must precede prompts once", result.Transcript)
				}
				root := filepath.Join(directory, ".trailguide", "rules")
				if scope == "library" {
					root = filepath.Join(directory, "rules")
				}
				if custom {
					root = filepath.Join(directory, "shared 'rules'", "rules")
				}
				file := filepath.Join(root, "techs/go/return-errors.md")
				data, err := os.ReadFile(file)
				if err != nil || !strings.Contains(string(data), "title: Return errors to the caller") || strings.Contains(string(data), "Test boundary conditions") {
					t.Fatal("example replaced author input", err, string(data))
				}
				for _, text := range []string{"Rule draft created.\nAdded:\n", "techs/go/return-errors.md\n", "Open the Markdown file above in your editor", "Keep the Overview to the obligation", "correct and incorrect examples", "Replace <...> placeholders", "After writing the rule text,"} {
					if !strings.Contains(result.Stdout, text) {
						t.Fatalf("missing completion step %q: %s", text, result.Stdout)
					}
				}
				if !strings.Contains(result.Stdout, "Remove the <!-- trailguide:draft --> marker") {
					t.Fatal(result.Stdout)
				}
				header, _, found := strings.Cut(string(data), "\n---\n")
				if !found {
					t.Fatal("missing metadata", string(data))
				}
				if err := os.WriteFile(file, []byte(header+"\n---\n\n## Return errors to the caller\n\nReturn a descriptive error when an operation fails.\n"), 0600); err != nil {
					t.Fatal(err)
				}
				commands := 0
				for _, line := range strings.Split(result.Stdout, "\n") {
					command := strings.TrimSpace(line)
					if !strings.HasPrefix(command, "trailguide ") {
						continue
					}
					command = strings.Replace(command, "trailguide", "'"+strings.ReplaceAll(binary, "'", "'\"'\"'")+"'", 1)
					child := exec.Command("/bin/sh", "-eu", "-c", command)
					child.Dir = directory
					if output, err := child.CombinedOutput(); err != nil {
						t.Fatal(command, err, string(output))
					}
					commands++
				}
				expected := 2
				if scope == "library" {
					expected = 1
				}
				if commands != expected {
					t.Fatal("missing completion commands", result.Stdout)
				}
				// Supplying existing text creates a rule without draft-only completion instructions.
				bodyFile := filepath.Join(directory, "body.md")
				if err := os.WriteFile(bodyFile, []byte("Preserve error context.\n"), 0600); err != nil {
					t.Fatal(err)
				}
				out := run(scope, authorVerb(scope), "rule", "techs/go/context", "--title", "Preserve context", "--when-to-read", "When returning errors.", "--impact", "HIGH", "--impact-description", "Keep failures actionable.", "--body-file", bodyFile)
				if !strings.Contains(out, "Rule created from --body-file.\nAdded:\n") || strings.Contains(out, "Replace <...>") || strings.Contains(out, "Example rule:") {
					t.Fatal("wrong supplied-body guidance", out)
				}
			})
		}
	}
}
