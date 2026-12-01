// Check that commands refuse a project in the layout Trail Guide 0.8 and 0.9 wrote until migrate moves it.

package cli

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestProjectInit_RefusesTheLegacyLayout runs init again in a project whose generated guidance is still in
// .trailguide/_managed/generated/, as an upgrade leaves it. Pointing AGENTS.md to .trailguide/RULES.md before the
// files move would leave agents without their rules, so init fails with layout-migration-needed, changing nothing,
// and migrate then moves the project.
func TestProjectInit_RefusesTheLegacyLayout(t *testing.T) {
	binary := buildCLI(t)
	directory := t.TempDir()
	for _, args := range [][]string{{"project", "init"}, {"project", "build"}} {
		if out, diagnostic, code := runCLI(t, binary, directory, args...); code != 0 {
			t.Fatalf("%v: exit %d\n%s%s", args, code, out, diagnostic)
		}
	}
	trailguide := filepath.Join(directory, ".trailguide")
	if err := os.Remove(filepath.Join(trailguide, "generated", "GUIDE.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(trailguide, "RULES.md"), filepath.Join(trailguide, "generated", "RULES.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(trailguide, "_managed"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(trailguide, "generated"), filepath.Join(trailguide, "_managed", "generated")); err != nil {
		t.Fatal(err)
	}
	before := readFiles(t, directory)
	out, diagnostic, code := runCLI(t, binary, directory, "--json", "project", "init")
	var result struct {
		OK    bool
		Error struct{ Code string }
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil || code != 1 || result.OK || result.Error.Code != "layout-migration-needed" {
		t.Fatalf("exit %d, %v:\n%s%s", code, err, out, diagnostic)
	}
	if after := readFiles(t, directory); !maps.Equal(before, after) {
		t.Fatal("init changed the project before migrate moved it")
	}
	out, diagnostic, code = runCLI(t, binary, directory, "project", "migrate", "--dry-run")
	if code != 0 || !strings.Contains(out, "Dry run: nothing was changed.") || !strings.Contains(out, "Add: RULES.md") {
		t.Fatalf("migrate --dry-run: exit %d\n%s%s", code, out, diagnostic)
	}
	if after := readFiles(t, directory); !maps.Equal(before, after) {
		t.Fatal("a dry run changed the project")
	}
	var migrated struct {
		OK    bool
		Value struct {
			Migrated, DryRun bool
			Added, Changed   []string
			Removed          []string
		}
	}
	out, diagnostic, code = runCLI(t, binary, directory, "--json", "project", "migrate", "--dry-run")
	if err := json.Unmarshal([]byte(out), &migrated); err != nil || code != 0 || diagnostic != "" || !migrated.OK || !migrated.Value.Migrated || !migrated.Value.DryRun || !slices.Contains(migrated.Value.Added, "RULES.md") || !slices.Contains(migrated.Value.Removed, "_managed/generated/RULES.md") {
		t.Fatalf("migrate --dry-run --json: exit %d, %v:\n%s%s", code, err, out, diagnostic)
	}
	if after := readFiles(t, directory); !maps.Equal(before, after) {
		t.Fatal("a JSON dry run changed the project")
	}
	out, diagnostic, code = runCLI(t, binary, directory, "project", "migrate")
	if code != 0 || !strings.Contains(out, "Next: Review the diff and commit .trailguide/.") {
		t.Fatalf("migrate: exit %d\n%s%s", code, out, diagnostic)
	}
	migrated.Value.Migrated = true
	out, diagnostic, code = runCLI(t, binary, directory, "--json", "project", "migrate")
	if err := json.Unmarshal([]byte(out), &migrated); err != nil || code != 0 || diagnostic != "" || !migrated.OK || migrated.Value.Migrated || len(migrated.Value.Added)+len(migrated.Value.Changed)+len(migrated.Value.Removed) != 0 {
		t.Fatalf("second migrate --json: exit %d, %v:\n%s%s", code, err, out, diagnostic)
	}
	for _, name := range []string{"RULES.md", "generated/GUIDE.md"} {
		if _, err := os.Stat(filepath.Join(trailguide, name)); err != nil {
			t.Fatalf("migrate didn't write %s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(trailguide, "vendor", ".gitattributes")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("vendor/.gitattributes: %v, want none in a project without sources", err)
	}
	if _, err := os.Stat(filepath.Join(trailguide, "_managed")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("_managed: %v, want it removed", err)
	}
	if out, diagnostic, code := runCLI(t, binary, directory, "project", "check"); code != 0 {
		t.Fatalf("check: exit %d\n%s%s", code, out, diagnostic)
	}
}

// readFiles returns every regular file under directory by its path there.
func readFiles(t *testing.T, directory string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(directory, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(name)
		files[name] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// TestProjectMigrate_MovesSkillsOutOfTheirOriginFolders adds a skill, completes it, then moves it to .trailguide/skills/local/, as
// Trail Guide 0.9 kept a project's skills. build fails with layout-migration-needed in both output modes, naming
// migrate and changing nothing, and migrate lists the move and makes it.
func TestProjectMigrate_MovesSkillsOutOfTheirOriginFolders(t *testing.T) {
	binary := buildCLI(t)
	directory := t.TempDir()
	for _, args := range [][]string{{"project", "init"}, {"project", "create", "skill", "tidy", "--description", "Tidy up.", "--non-interactive"}} {
		if out, diagnostic, code := runCLI(t, binary, directory, args...); code != 0 {
			t.Fatalf("%v: exit %d\n%s%s", args, code, out, diagnostic)
		}
	}
	skills := filepath.Join(directory, ".trailguide", "skills")
	draft, err := os.ReadFile(filepath.Join(skills, "tidy", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skills, "tidy", "SKILL.md"), []byte(strings.Replace(string(draft), "<!-- trailguide:draft -->\n", "", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(skills, "local"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(skills, "tidy"), filepath.Join(skills, "local", "tidy")); err != nil {
		t.Fatal(err)
	}
	before := readFiles(t, directory)
	out, diagnostic, code := runCLI(t, binary, directory, "project", "build")
	if code != 1 || !strings.Contains(diagnostic, "as Trail Guide 0.9 did. Run trailguide project migrate once") {
		t.Fatalf("build: exit %d\n%s%s", code, out, diagnostic)
	}
	out, diagnostic, code = runCLI(t, binary, directory, "--json", "project", "build")
	var result struct {
		OK    bool
		Error struct{ Code string }
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil || code != 1 || result.OK || result.Error.Code != "layout-migration-needed" {
		t.Fatalf("build --json: exit %d, %v:\n%s%s", code, err, out, diagnostic)
	}
	if after := readFiles(t, directory); !maps.Equal(before, after) {
		t.Fatal("build changed the project before migrate moved its skill")
	}
	var migrated struct {
		OK    bool
		Value struct {
			Migrated       bool
			Added, Removed []string
		}
	}
	out, diagnostic, code = runCLI(t, binary, directory, "--json", "project", "migrate")
	if err := json.Unmarshal([]byte(out), &migrated); err != nil || code != 0 || !migrated.OK || !migrated.Value.Migrated || !slices.Contains(migrated.Value.Added, "skills/tidy/SKILL.md") || !slices.Contains(migrated.Value.Removed, "skills/local/tidy/SKILL.md") {
		t.Fatalf("migrate --json: exit %d, %v:\n%s%s", code, err, out, diagnostic)
	}
	if _, err := os.Stat(filepath.Join(skills, "local")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("skills/local: %v, want it removed", err)
	}
}

// TestProjectMigrate_MovesAVersion2Configuration: build refuses a configuration of schema version 2, naming
// migrate; migrate moves it to version 3 and says so; and the project is then current.
func TestProjectMigrate_MovesAVersion2Configuration(t *testing.T) {
	binary := buildCLI(t)
	directory := t.TempDir()
	for _, args := range [][]string{{"project", "init"}, {"project", "build"}} {
		if out, diagnostic, code := runCLI(t, binary, directory, args...); code != 0 {
			t.Fatalf("%v: exit %d\n%s%s", args, code, out, diagnostic)
		}
	}
	config := filepath.Join(directory, ".trailguide", "config.yaml")
	if err := os.WriteFile(config, []byte("schemaVersion: 2\n# Where skills install.\nskillTargets: [claude, agents]\nsources: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, diagnostic, code := runCLI(t, binary, directory, "project", "build")
	if code != 1 || !strings.Contains(diagnostic, "the configuration is of version 2, which Trail Guide 0.10 and earlier wrote. Run trailguide project migrate once") {
		t.Fatalf("build: exit %d\n%s%s", code, out, diagnostic)
	}
	out, diagnostic, code = runCLI(t, binary, directory, "project", "build", "--json")
	var refused struct {
		OK    bool `json:"ok"`
		Error struct {
			Code string `json:"code"`
			Kind string `json:"kind"`
		} `json:"error"`
	}
	if code != 1 || json.Unmarshal([]byte(out), &refused) != nil || refused.OK || refused.Error.Code != "config-migration-needed" || refused.Error.Kind != "operation" {
		t.Fatalf("build --json: exit %d\n%s%s", code, out, diagnostic)
	}
	for _, args := range [][]string{{"project", "init"}, {"project", "init", "--install-for", "claude-code"}} {
		if out, diagnostic, code := runCLI(t, binary, directory, args...); code != 1 || !strings.Contains(diagnostic, "Run trailguide project migrate once") {
			t.Fatalf("%v: exit %d\n%s%s", args, code, out, diagnostic)
		}
	}
	if data, err := os.ReadFile(config); err != nil || !strings.HasPrefix(string(data), "schemaVersion: 2\n") {
		t.Fatalf("a refused init changed config.yaml:\n%s\n%v", data, err)
	}
	out, diagnostic, code = runCLI(t, binary, directory, "project", "migrate")
	if code != 0 || diagnostic != "" || !strings.Contains(out, "  Change: config.yaml\n") || !strings.Contains(out, "Next: Review the diff and commit .trailguide/.\n") {
		t.Fatalf("migrate: exit %d\n%s%s", code, out, diagnostic)
	}
	data, err := os.ReadFile(config)
	if err != nil || string(data) != "schemaVersion: 3\nsources: {}\nskills:\n  # Where skills install.\n  installFor: [claude-code, codex]\n" {
		t.Fatalf("config.yaml:\n%s\n%v", data, err)
	}
	if out, diagnostic, code := runCLI(t, binary, directory, "project", "check"); code != 0 {
		t.Fatalf("check: exit %d\n%s%s", code, out, diagnostic)
	}
}

// TestProjectMigrate_ExplainsWhatItCantMove: a configuration with a library section stays at version 2 until library
// migrate moves its manifest out, which project migrate says in each output mode, and a version 2 configuration that
// version 3 can't hold fails with config-migration-failed, writing nothing.
func TestProjectMigrate_ExplainsWhatItCantMove(t *testing.T) {
	binary := buildCLI(t)
	directory := t.TempDir()
	if out, diagnostic, code := runCLI(t, binary, directory, "project", "init"); code != 0 {
		t.Fatalf("init: exit %d\n%s%s", code, out, diagnostic)
	}
	config := filepath.Join(directory, ".trailguide", "config.yaml")
	if err := os.WriteFile(config, []byte("schemaVersion: 2\nsources: {}\nlibrary: {schemaVersion: 2, name: library}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, diagnostic, code := runCLI(t, binary, directory, "project", "migrate")
	if code != 0 || !strings.Contains(out, "Run trailguide library migrate.") {
		t.Fatalf("migrate: exit %d\n%s%s", code, out, diagnostic)
	}
	out, diagnostic, code = runCLI(t, binary, directory, "project", "migrate", "--json")
	var library struct {
		OK    bool `json:"ok"`
		Value struct {
			Migrated             bool `json:"migrated"`
			LibraryConfiguration bool `json:"libraryConfiguration"`
		} `json:"value"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &library) != nil || !library.OK || library.Value.Migrated || !library.Value.LibraryConfiguration {
		t.Fatalf("migrate --json: exit %d\n%s%s", code, out, diagnostic)
	}
	conflicting := "schemaVersion: 2\nskillTargets: [claude]\nsources:\n  a:\n    repository: https://example.com/a.git\n    ref: main\n    rules: {include: [techs/go/*], exclude: [{id: techs/go/x, reason: R., replacedBy: techs/go/ours}]}\n  b:\n    repository: https://example.com/b.git\n    ref: main\n    rules: {include: [techs/go/*], exclude: [{id: techs/go/x, reason: R., replacedBy: techs/go/ours}]}\n"
	if err := os.WriteFile(config, []byte(conflicting), 0o644); err != nil {
		t.Fatal(err)
	}
	out, diagnostic, code = runCLI(t, binary, directory, "project", "migrate", "--json")
	var failed struct {
		OK    bool `json:"ok"`
		Error struct {
			Code    string `json:"code"`
			Kind    string `json:"kind"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if code != 1 || json.Unmarshal([]byte(out), &failed) != nil || failed.OK || failed.Error.Code != "config-migration-failed" || failed.Error.Kind != "operation" || !strings.Contains(failed.Error.Message, "sources.b.rules.exclude[0].replacedBy") {
		t.Fatalf("migrate --json: exit %d\n%s%s", code, out, diagnostic)
	}
	if data, err := os.ReadFile(config); err != nil || string(data) != conflicting {
		t.Fatalf("a failed migrate changed config.yaml:\n%s\n%v", data, err)
	}
}
