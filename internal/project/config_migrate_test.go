package project

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/internal/rules"
)

// version2Configuration is the sync fixture's configuration as Trail Guide 0.10 wrote it, with a comment migrate
// keeps.
const version2Configuration = "schemaVersion: 2\nskillTargets: [claude]\nsources:\n  # The team's library.\n  team:\n    repository: REPOSITORY\n    ref: release/1\n    rules:\n      include:\n        - techs/go/*\n      exclude:\n        - id: techs/go/errors\n          reason: Ours.\n          replacedBy: techs/go/our-errors\n          basedOn: \"1.0.0\"\n"

// TestMigrate_MovesAVersion2Configuration: every command but migrate refuses a configuration of schema version 2,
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
	_, syncErr := Sync(ctx, options, git)
	_, updateErr := PlanUpdate(ctx, options, git, nil, nil)
	_, listErr := ListSkills(ctx, options)
	for _, err := range []error{buildErr, checkErr, syncErr, updateErr, listErr} {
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
