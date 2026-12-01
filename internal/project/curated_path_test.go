// Test that a library can curate skills from one folder of a repository, as a project's source can take one.

package project

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/internal/imports"
	"github.com/fabricahq/trailguide/internal/test/gitfixture"
)

// newFolderCurating returns a curating whose team, a library of library schema version 3, curates from the
// plugins/pocock folder of pocock at its tag stable and requires deploy. pocock also has a deploy skill at its root,
// which a source of the whole repository would name by the same ID.
func newFolderCurating(t *testing.T, config string) *curating {
	t.Helper()
	return newFolderCuratingAt(t, "plugins/pocock", config)
}

// newFolderCuratingAt returns a curating as newFolderCurating does, except that team curates from folder of pocock.
func newFolderCuratingAt(t *testing.T, folder, config string) *curating {
	t.Helper()
	ctx := context.Background()
	pocock, err := gitfixture.New(ctx, map[string][]byte{
		"plugins/pocock/skills/ops/deploy/SKILL.md":         []byte(deploySkill),
		"plugins/pocock/skills/ops/deploy/scripts/run.sh":   []byte("#!/bin/sh\necho deploy\n"),
		"plugins/pocock/skills/productivity/grill/SKILL.md": []byte(grillSkill),
		"skills/ops/deploy/SKILL.md":                        []byte("---\nname: deploy\ndescription: The root copy.\n---\n# Root deploy\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pocock.Close() })
	if _, err := pocock.Command(ctx, "tag", "stable", pocock.FirstCommit); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"library.yaml":         []byte("schemaVersion: 3\nname: library\nsources:\n  pocock:\n    repository: git@fixture.invalid:pocock\n    ref: stable\n    path: " + folder + "\nskills:\n  required: [pocock:skills/ops/deploy]\n  recommended: [pocock:skills/productivity/grill]\n"),
		"techs/go/_group.yaml": []byte(projectMetadata),
		"techs/go/errors.md":   []byte(projectRule),
	}
	team, err := gitfixture.New(ctx, gitfixture.RootLibrary(files))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = team.Close() })
	if err := team.Release(ctx, 1, firstRelease); err != nil {
		t.Fatal(err)
	}
	environment, err := team.Route(map[string]*gitfixture.Fixture{"team": team, "pocock": pocock})
	if err != nil {
		t.Fatal(err)
	}
	b := &curating{team: team, pocock: pocock, git: imports.Options{GitPath: team.GitPath, Environment: environment}}
	b.root = openTestProject(t)
	b.options = Options{Directory: filepath.Dir(b.root.Name()), ToolVersion: "1.2.3"}
	if _, err := Initialize(ctx, b.options); err != nil {
		t.Fatal(err)
	}
	b.configure(t, config)
	return b
}

func TestSync_ACuratedSourcePathTakesOnlyThatFolder(t *testing.T) {
	ctx := context.Background()
	b := newFolderCurating(t, `{"rules":{"include":["team:techs/go/*"]},"schemaVersion":3,"skills":{"include":["team:pocock:skills/productivity/grill"],"installFor":["claude-code"]},"sources":{"team":{"repository":TEAM}}}`)
	if _, err := Sync(ctx, b.options, b.git); err != nil {
		t.Fatal(err)
	}
	installed := readRepositoryFile(t, b.options, ".claude/skills/deploy/SKILL.md")
	if !strings.Contains(installed, "Run scripts/deploy.sh") || strings.Contains(installed, "Root deploy") {
		t.Fatalf("deploy:\n%s\nwant the folder's copy, not the repository root's", installed)
	}
	if !exists(t, b.options, ".claude/skills/grilling/SKILL.md") {
		t.Error("didn't install the included curated skill from the folder")
	}
	if !exists(t, b.options, ".trailguide/vendor/team/curated/pocock/skills/ops/deploy/scripts/run.sh") {
		t.Error("didn't vendor the curated files by their paths in the folder")
	}
	curated, _ := b.teamRecord(t)["curated"].(map[string]any)
	pocock, _ := curated["pocock"].(map[string]any)
	if pocock["path"] != "plugins/pocock" || pocock["ref"] != "stable" || pocock["commit"] != b.pocock.FirstCommit || pocock["kind"] != "non-library" {
		t.Fatalf("curated record: %v", pocock)
	}
	if files, _ := pocock["files"].(map[string]any); files["skills/ops/deploy/SKILL.md"] == nil {
		t.Errorf("curated files aren't keyed by their paths in the folder: %v", files)
	}
	skillsIndex := readRepositoryFile(t, b.options, ".trailguide/SKILLS.md")
	if want := "curated by `team` from the plugins/pocock folder of git@fixture.invalid:pocock, commit `" + b.pocock.FirstCommit + "`"; !strings.Contains(skillsIndex, want) {
		t.Errorf("SKILLS.md lacks %q:\n%s", want, skillsIndex)
	}
	if result, err := Check(ctx, b.options); err != nil || !result.Current() {
		t.Fatalf("check = %+v, %v", result, err)
	}
}

func TestSync_OnlyAProjectSourceOfTheSameFolderOverridesACuratedFolder(t *testing.T) {
	ctx := context.Background()
	for name, test := range map[string]struct {
		mine, skill string
		overrides   bool
	}{
		"the whole repository": {`{"ref":"main","repository":POCOCK}`, "plugins/pocock/skills/productivity/grill", false},
		"another folder":       {`{"path":"plugins","ref":"main","repository":POCOCK}`, "pocock/skills/productivity/grill", false},
		"the same folder":      {`{"path":"plugins/pocock","ref":"main","repository":POCOCK}`, "skills/productivity/grill", true},
	} {
		t.Run(name, func(t *testing.T) {
			b := newFolderCurating(t, `{"rules":{"include":["team:techs/go/*"]},"schemaVersion":3,"skills":{"include":["mine:`+test.skill+`"],"installFor":["claude-code"]},"sources":{"mine":`+test.mine+`,"team":{"repository":TEAM}}}`)
			changes, err := Sync(ctx, b.options, b.git)
			if err != nil {
				t.Fatal(err)
			}
			curated, _ := b.teamRecord(t)["curated"].(map[string]any)
			pocock, _ := curated["pocock"].(map[string]any)
			if overridden := pocock["source"] == "mine"; overridden != test.overrides {
				t.Fatalf("curated record: %v; want overridden %v", pocock, test.overrides)
			}
			// A source of another part of the repository is told why it doesn't override, and how to.
			warned := slices.ContainsFunc(changes.Warnings, func(warning string) bool {
				return strings.HasPrefix(warning, "sources.mine declares the repository library team curates skills from as pocock") && strings.HasSuffix(warning, "To override it, set sources.mine.path to plugins/pocock.")
			})
			if warned == test.overrides {
				t.Errorf("warnings %q; want the other-folder warning only when mine doesn't override", changes.Warnings)
			}
			if result, err := Check(ctx, b.options); err != nil || !result.Current() {
				t.Fatalf("check = %+v, %v", result, err)
			}
		})
	}
}

func TestSync_AMissingCuratedFolderFailsWithoutWriting(t *testing.T) {
	ctx := context.Background()
	b := newFolderCuratingAt(t, "plugins/gone", `{"rules":{"include":["team:techs/go/*"]},"schemaVersion":3,"skills":{"installFor":["claude-code"]},"sources":{"team":{"repository":TEAM}}}`)
	before := snapshotProject(t, b.options)
	_, err := Sync(ctx, b.options, b.git)
	var failure *imports.Error
	if !errors.As(err, &failure) || failure.Code != "path-not-found" || !strings.HasPrefix(failure.Problem, "Library team curates skills from the plugins/gone folder of its source pocock: the repository has no folder plugins/gone") || !strings.Contains(failure.Problem, "sources.pocock.path in its .trailguide/library.yaml") {
		t.Fatalf("got %v; want path-not-found naming the library's folder", err)
	}
	if after := snapshotProject(t, b.options); !maps.Equal(before, after) {
		t.Error("a failed sync changed the project")
	}
	if _, err := os.Stat(filepath.Join(b.options.Directory, ".claude/skills/deploy")); !os.IsNotExist(err) {
		t.Errorf("installed deploy: %v", err)
	}
}
