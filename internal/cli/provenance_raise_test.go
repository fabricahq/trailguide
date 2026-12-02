// Exercise how release builds raise minTrailguideVersion once for skill provenance, through the compiled CLI: library
// build, project fork skill, project build, and project sync, each reporting the raise and a pinned check workflow.

package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// buildRelease compiles the real entry point as release version.
func buildRelease(t *testing.T, version string) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "trailguide")
	if output, err := exec.Command("go", "build", "-ldflags", "-X main.version="+version, "-o", binary, "../../cmd/trailguide").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, output)
	}
	return binary
}

// writeRepositoryFiles writes files, by path from directory, creating their folders.
func writeRepositoryFiles(t *testing.T, directory string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(directory, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// TestLibraryBuild_RaisesTheMinimumOnceForProvenance builds a stack skill with the first release that records
// provenance, which raises library.yaml's minTrailguideVersion, says so in human and JSON output, warns that the
// pinned check workflow would fail, and names library.yaml among the files to commit; a later release doesn't raise it
// again.
func TestLibraryBuild_RaisesTheMinimumOnceForProvenance(t *testing.T) {
	binary := buildRelease(t, "0.13.0")
	directory := t.TempDir()
	if out, diagnostic, code := runCLI(t, binary, directory, "library", "init"); code != 0 {
		t.Fatalf("exit %d:\n%s%s", code, out, diagnostic)
	}
	manifestPath := filepath.Join(directory, ".trailguide", "library.yaml")
	manifest, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	older := strings.Replace(string(manifest), "minTrailguideVersion: 0.13.0", "minTrailguideVersion: 0.12.0", 1)
	if older == string(manifest) {
		t.Fatalf("library.yaml names no 0.13.0 minimum:\n%s", manifest)
	}
	writeRepositoryFiles(t, directory, map[string]string{
		".trailguide/library.yaml":                   older,
		".github/workflows/trailguide.yml":           "run: |\n          version=0.12.0\n",
		"skills/src/stacks/fk/skills/grill/SKILL.md": "---\nname: grill\ndescription: Grill a plan. Use before building.\n---\n\nAsk.\n",
		"skills/src/stacks/fk/README.md":             "# FK\n",
		"skills/src/skills/standalone/SKILL.md":      "---\nname: standalone\ndescription: Stand alone. Use when alone.\n---\n\nAlone.\n",
	})
	out, diagnostic, code := runCLI(t, binary, directory, "library", "build")
	for _, want := range []string{
		"\nSet minTrailguideVersion in .trailguide/library.yaml to 0.13.0: the built skills record their provenance, which releases before 0.13.0 would call stale and strip.\nTeammates need trailguide 0.13.0 or newer.\n",
		"Warning: .github/workflows/trailguide.yml installs trailguide 0.12.0",
		"\nNext: Commit skills/dist/, skills/README.md, and .trailguide/library.yaml with the sources, then validate the library:\n",
	} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("exit %d, stderr %q, want %q in:\n%s", code, diagnostic, want, out)
		}
	}
	if data, err := os.ReadFile(manifestPath); err != nil || !strings.Contains(string(data), "minTrailguideVersion: 0.13.0\n") {
		t.Fatalf("library.yaml, %v:\n%s", err, data)
	}
	if built, err := os.ReadFile(filepath.Join(directory, "skills/dist/grill/SKILL.md")); err != nil || !strings.Contains(string(built), "  trailguide-stack: \"fk\"\n") {
		t.Fatalf("built skill, %v:\n%s", err, built)
	}

	writeRepositoryFiles(t, directory, map[string]string{".trailguide/library.yaml": older})
	out, _, code = runCLI(t, binary, directory, "--json", "library", "build")
	var result struct {
		OK    bool
		Value struct {
			MinimumRaised string   `json:"minimumRaised"`
			MinimumReason string   `json:"minimumReason"`
			Warnings      []string `json:"warnings"`
		}
	}
	if code != 0 || json.Unmarshal([]byte(out), &result) != nil || !result.OK || result.Value.MinimumRaised != "0.13.0" || !strings.HasPrefix(result.Value.MinimumReason, "the built skills record their provenance") || len(result.Value.Warnings) != 1 {
		t.Fatalf("exit %d:\n%s", code, out)
	}

	// The minimum now shuts out releases before provenance, so a later release builds without raising it.
	writeRepositoryFiles(t, directory, map[string]string{".github/workflows/trailguide.yml": "run: |\n          version=0.13.0\n"})
	out, diagnostic, code = runCLI(t, buildRelease(t, "0.14.0"), directory, "library", "build")
	if code != 0 || strings.Contains(out, "minTrailguideVersion") || !strings.Contains(out, "Built skills are current") {
		t.Fatalf("exit %d, stderr %q:\n%s", code, diagnostic, out)
	}

	// An overview page needs a release that reads it, so the first such release raises the minimum again.
	writeRepositoryFiles(t, directory, map[string]string{"skills/src/skills/standalone/overview.md": "---\ntagline: Stand alone.\n---\n\nStand alone.\n"})
	out, diagnostic, code = runCLI(t, buildRelease(t, "0.14.0"), directory, "library", "build")
	if want := "\nSet minTrailguideVersion in .trailguide/library.yaml to 0.14.0: the skill sources have overview pages, which releases before 0.14.0 would ship in the built skills and call them stale.\n"; code != 0 || !strings.Contains(out, want) {
		t.Fatalf("exit %d, stderr %q, want %q in:\n%s", code, diagnostic, want, out)
	}
}

// TestForkSkill_RaisesTheMinimumOnceForProvenance forks a skill with the first release that records provenance,
// which raises config.yaml's minTrailguideVersion and says so; project build and project sync raise it the same way
// for a project whose fork an older release made, and a later release raises it no further.
func TestForkSkill_RaisesTheMinimumOnceForProvenance(t *testing.T) {
	u, _ := newSkillForkFixture(t)
	development := u.binary
	u.binary = buildRelease(t, "0.13.0")
	config := filepath.Join(u.directory, ".trailguide", "config.yaml")
	minimum := func() string {
		t.Helper()
		data, err := os.ReadFile(config)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			if value, ok := strings.CutPrefix(line, "minTrailguideVersion: "); ok {
				return value
			}
		}
		return ""
	}
	out, diagnostic, code := u.run(t, "project", "fork", "skill", "team:skills/build-feature", "--reason", "We build with make.", "--non-interactive")
	if want := "\nSet minTrailguideVersion in .trailguide/config.yaml to 0.13.0: the fork's installed copy records where\nit came from, which releases before 0.13.0 would call stale and strip. Teammates need trailguide 0.13.0 or newer.\n"; code != 0 || !strings.Contains(out, want) || minimum() != "0.13.0" {
		t.Fatalf("exit %d, stderr %q, want %q in:\n%s", code, diagnostic, want, out)
	}

	// A project an older release forked in: build raises the minimum as it installs the fork's stamped copy, and
	// warns about the pinned check workflow.
	writeRepositoryFiles(t, u.directory, map[string]string{".github/workflows/trailguide.yml": "run: |\n          version=0.12.0\n"})
	lower := func() {
		t.Helper()
		data, err := os.ReadFile(config)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(config, []byte(strings.Replace(string(data), "minTrailguideVersion: 0.13.0", "minTrailguideVersion: 0.12.0", 1)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	lower()
	for _, command := range []string{"build", "sync"} {
		out, diagnostic, code = u.run(t, "project", command)
		if code != 0 || minimum() != "0.13.0" || !strings.Contains(out, "Set minTrailguideVersion to 0.13.0") || !strings.Contains(out, ".github/workflows/trailguide.yml installs trailguide 0.12.0") {
			t.Fatalf("%s: exit %d, stderr %q, minimum %q:\n%s", command, code, diagnostic, minimum(), out)
		}
		lower()
	}
	// Once the minimum is the first provenance release, later releases leave it alone.
	writeRepositoryFiles(t, u.directory, map[string]string{".github/workflows/trailguide.yml": "run: |\n          version=0.13.0\n"})
	if out, diagnostic, code := u.run(t, "project", "build"); code != 0 || minimum() != "0.13.0" {
		t.Fatalf("exit %d, stderr %q:\n%s", code, diagnostic, out)
	}
	u.binary = buildRelease(t, "0.14.0")
	for _, command := range []string{"build", "sync"} {
		if out, diagnostic, code := u.run(t, "project", command); code != 0 || minimum() != "0.13.0" || strings.Contains(out, "minTrailguideVersion") {
			t.Fatalf("%s: exit %d, stderr %q:\n%s", command, code, diagnostic, out)
		}
	}
	// A development build records no minimum.
	lower()
	u.binary = development
	if out, diagnostic, code := u.run(t, "project", "build"); code != 0 || minimum() != "0.12.0" {
		t.Fatalf("exit %d, stderr %q:\n%s", code, diagnostic, out)
	}
}
