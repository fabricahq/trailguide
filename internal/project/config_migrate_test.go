// Test that project migrate and sync move a configuration of schema version 2 to version 3, and that other commands refuse it.

package project

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/internal/rules"
)

// version2Configuration is the sync fixture's configuration as Trail Guide 0.10 wrote it, with a comment migrate
// keeps.
const version2Configuration = "schemaVersion: 2\nskillTargets: [claude]\nsources:\n  # The team's library.\n  team:\n    repository: REPOSITORY\n    ref: release/1\n    rules:\n      include:\n        - techs/go/*\n      exclude:\n        - id: techs/go/errors\n          reason: Ours.\n          replacedBy: techs/go/our-errors\n          basedOn: \"1.0.0\"\n"

// TestMigrate_MovesAVersion2Configuration: every command but migrate and sync refuses a configuration of schema version 2,
// naming migrate and writing nothing; a dry run reports the move without writing; and migrate writes version 3 in
// the same transaction as the rest of the project, keeping comments, raising minTrailguideVersion from a release
// build, and leaving a project that is current offline. A second migrate changes nothing.
func TestMigrate_MovesAVersion2Configuration(t *testing.T) {
	ctx := context.Background()
	f, options, git := syncProject(t)
	root, err := openProject(ctx, options, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	// The project is synced at the configuration as version 3 says it, so migrating changes only config.yaml.
	configuration := strings.ReplaceAll(version2Configuration, "REPOSITORY", f.Repository)
	writeFixture(t, root, "rules/techs/go/our-errors.md", forkedRule("Our own rule."))
	writeFixture(t, root, configurationFile, inVersion3(t, configuration))
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, root, configurationFile, configuration)
	before := projectTree(t, options)
	_, buildErr := Build(ctx, options)
	_, checkErr := Check(ctx, options)
	_, updateErr := PlanUpdate(ctx, options, git, nil, nil)
	_, listErr := ListSkills(ctx, options)
	for _, err := range []error{buildErr, checkErr, updateErr, listErr} {
		projectCode(t, err, "config-migration-needed")
		if !strings.Contains(err.Error(), "trailguide project migrate") {
			t.Fatalf("got %v; want it to name trailguide project migrate", err)
		}
	}
	if projectTree(t, options).Digest() != before.Digest() {
		t.Fatal("a refused command changed the project")
	}
	options.ToolVersion = "0.11.0"
	planned, err := Migrate(ctx, options, true)
	if err != nil || !planned.Migrated || !slices.Contains(planned.Changed, "config.yaml") || planned.SetsMinimumVersion != "0.11.0" {
		t.Fatalf("dry run: %+v, %v; want config.yaml changed and a raise to 0.11.0", planned, err)
	}
	if projectTree(t, options).Digest() != before.Digest() {
		t.Fatal("a dry run changed the project")
	}
	result, err := Migrate(ctx, options, false)
	if err != nil || !result.Migrated || !slices.Equal(result.Changed, []string{"config.yaml"}) || len(result.Added)+len(result.Removed) != 0 {
		t.Fatalf("got %+v, %v; want only config.yaml changed", result, err)
	}
	data, err := root.ReadFile(configurationFile)
	if err != nil {
		t.Fatal(err)
	}
	want := "schemaVersion: 3\nminTrailguideVersion: 0.11.0\nsources:\n  # The team's library.\n  team:\n    repository: " + f.Repository + "\n    ref: release/1\nskills:\n  installFor: [claude-code]\nrules:\n  include:\n    - team:techs/go/*\n  forks:\n    techs/go/our-errors:\n      from: team:techs/go/errors\n      basedOn: \"1.0.0\"\n      reason: Ours.\n"
	if string(data) != want {
		t.Fatalf("config.yaml:\n%s\nwant:\n%s", data, want)
	}
	if config, err := rules.ParseConfigurationYAML(data); err != nil || config.Schema != rules.CurrentSchema {
		t.Fatalf("migrated configuration: %+v, %v", config, err)
	}
	requireCurrent(t, options)
	again, err := Migrate(ctx, options, false)
	if err != nil || again.Migrated {
		t.Fatalf("second migrate: %+v, %v", again, err)
	}
}

// TestSync_MovesAVersion2ConfigurationChangedSinceTheLastSync: a version 2 configuration edited after the last sync
// doesn't match the project's snapshots, so migrate, which builds offline from them, can't move it; sync moves it as
// it takes the edit, and the project is current afterwards.
func TestSync_MovesAVersion2ConfigurationChangedSinceTheLastSync(t *testing.T) {
	ctx := context.Background()
	f, options, git := syncProject(t)
	root, err := openProject(ctx, options, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	writeFixture(t, root, configurationFile, "schemaVersion: 3\nsources:\n  team:\n    repository: "+f.Repository+"\n    ref: release/1\n")
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	// On Trail Guide 0.10, someone includes the team's Go rules and doesn't sync before upgrading.
	writeFixture(t, root, configurationFile, strings.ReplaceAll(version2Configuration, "REPOSITORY", f.Repository))
	writeFixture(t, root, "rules/techs/go/our-errors.md", forkedRule("Our own rule."))
	older, err := os.ReadFile(filepath.Join("testdata", "skills-guide-0.10.md"))
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, root, "skills/README.md", string(older))
	before := projectTree(t, options)
	if _, err := Migrate(ctx, options, false); err == nil || !strings.Contains(err.Error(), "run trailguide project sync") {
		t.Fatalf("migrate: %v; want it to name trailguide project sync", err)
	}
	if projectTree(t, options).Digest() != before.Digest() {
		t.Fatal("a failed migrate changed the project")
	}
	synced, err := Sync(ctx, options, git)
	if err != nil || !slices.Contains(synced.Changed, "skills/README.md") {
		t.Fatalf("sync: %+v, %v; want skills/README.md refreshed", synced.Changed, err)
	}
	if guide, err := root.ReadFile("skills/README.md"); err != nil || string(guide) != skillsGuide {
		t.Fatalf("skills/README.md after sync:\n%s\n%v", guide, err)
	}
	data, err := root.ReadFile(configurationFile)
	if err != nil {
		t.Fatal(err)
	}
	if config, err := rules.ParseConfigurationYAML(data); err != nil || config.Schema != rules.CurrentSchema || !strings.Contains(string(data), "# The team's library.") {
		t.Fatalf("config.yaml after sync:\n%s\n%v", data, err)
	}
	requireCurrent(t, options)
}

// TestMigrate_ReportsALibraryConfiguration: a configuration with a library section of library schema version 2 stays
// at configuration schema version 2 until library migrate moves its manifest out, so project migrate changes nothing
// and says why, rather than reporting the project current.
func TestMigrate_ReportsALibraryConfiguration(t *testing.T) {
	ctx := context.Background()
	root := openTestProject(t)
	options := Options{Directory: filepath.Dir(root.Name())}
	if _, err := Initialize(ctx, options); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, root, configurationFile, "schemaVersion: 2\nsources: {}\nlibrary: {schemaVersion: 2, name: library}\n")
	result, err := Migrate(ctx, options, false)
	if err != nil || result.Migrated || !result.LibraryConfiguration {
		t.Fatalf("got %+v, %v; want nothing migrated and the library configuration reported", result, err)
	}
}

// TestMigrate_RefreshesTheSkillsGuideOf0Point10: the skills/README.md that Trail Guide 0.10 wrote names version 2
// fields, so migrating its configuration replaces the guide too, when nobody edited it.
func TestMigrate_RefreshesTheSkillsGuideOf0Point10(t *testing.T) {
	ctx := context.Background()
	older, err := os.ReadFile(filepath.Join("testdata", "skills-guide-0.10.md"))
	if err != nil {
		t.Fatal(err)
	}
	f, options, git := syncProject(t)
	root, err := openProject(ctx, options, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	configuration := strings.ReplaceAll(version2Configuration, "REPOSITORY", f.Repository)
	writeFixture(t, root, "rules/techs/go/our-errors.md", forkedRule("Our own rule."))
	writeFixture(t, root, configurationFile, inVersion3(t, configuration))
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, root, configurationFile, configuration)
	writeFixture(t, root, "skills/README.md", string(older))
	result, err := Migrate(ctx, options, false)
	if err != nil || !slices.Contains(result.Changed, "skills/README.md") {
		t.Fatalf("got %+v, %v; want skills/README.md changed", result.Changed, err)
	}
	if data, err := root.ReadFile("skills/README.md"); err != nil || string(data) != skillsGuide {
		t.Fatalf("skills/README.md:\n%s\n%v", data, err)
	}
}
