// Test moving a project's authored skills out of the origin folders Trail Guide 0.9 kept them in.

package project

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/internal/filetxn"
	"github.com/fabricahq/trailguide/internal/rules"
)

// toOriginFolders moves each of skills, a map from a skill folder directly in the project's skills/ to its origin,
// into skills/<origin>/, as Trail Guide 0.9 kept them.
func toOriginFolders(t *testing.T, root *os.Root, skills map[string]string) {
	t.Helper()
	for name, origin := range skills {
		if err := root.MkdirAll(filepath.Join("skills", origin), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := root.Rename(filepath.Join("skills", name), filepath.Join("skills", origin, name)); err != nil {
			t.Fatal(err)
		}
	}
}

// TestMigrate_MovesSkillsOutOfTheirOriginFolders: every command but sync and migrate, init included, refuses a project whose skills
// sit in origin folders, as Trail Guide 0.9 kept them, and so does adding a skill, writing nothing; a dry
// run reports the moves without writing; and migrate moves each skill to skills/<name>/ in one transaction, keeping
// its executable bits and rewriting its links for the move, then removes the emptied origin folders. The moved
// project is current offline, and a second migrate changes nothing.
func TestMigrate_MovesSkillsOutOfTheirOriginFolders(t *testing.T) {
	ctx := context.Background()
	f, _ := skillLibrary(t)
	options, git := skillProject(t, f, skillConfig(""))
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	forkSkill(t, options, "team:skills/build-feature", "We build with make.")
	root, err := openProject(ctx, options, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := os.MkdirAll(filepath.Join(options.Directory, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(options.Directory, "docs/notes.md"), []byte("# Notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ours := "---\nname: ours\ndescription: Ours.\n---\nBuild with [the fork](%s), review with [the source's skill](%s), read [the notes](%s), and see [below](#ours).\n"
	flat := strings.Replace(strings.Replace(strings.Replace(ours, "%s", "../build-feature/SKILL.md", 1), "%s", "../review/SKILL.md", 1), "%s", "../../../docs/notes.md", 1)
	writeFixture(t, root, "skills/ours/SKILL.md", flat)
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	toOriginFolders(t, root, map[string]string{"ours": "local", "build-feature": "team"})
	nested := strings.Replace(strings.Replace(strings.Replace(ours, "%s", "../../team/build-feature/SKILL.md", 1), "%s", "../../team/review/SKILL.md", 1), "%s", "../../../../docs/notes.md", 1)
	writeFixture(t, root, "skills/local/ours/SKILL.md", nested)
	before := projectTree(t, options)

	_, buildErr := Build(ctx, options)
	_, checkErr := Check(ctx, options)
	_, updateErr := PlanUpdate(ctx, options, git, nil, nil)
	_, addErr := PlanLocalSkill(ctx, "tidy", options)
	review, err := ParseSkillForkSource("team:skills/review")
	if err != nil {
		t.Fatal(err)
	}
	_, forkErr := PlanSkillFork(ctx, review, options)
	_, initErr := Initialize(ctx, options)
	for name, err := range map[string]error{"build": buildErr, "check": checkErr, "update": updateErr, "add skill": addErr, "fork": forkErr, "init": initErr} {
		var failure *filetxn.Error
		if !errors.As(err, &failure) || failure.Code != "layout-migration-needed" || !strings.Contains(err.Error(), "trailguide project migrate") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if projectTree(t, options).Digest() != before.Digest() {
		t.Fatal("a command that asked to migrate changed the project")
	}

	preview, err := Migrate(ctx, options, true)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Migrated || !preview.DryRun || !slices.Contains(preview.Added, "skills/ours/SKILL.md") || !slices.Contains(preview.Removed, "skills/local/ours/SKILL.md") || projectTree(t, options).Digest() != before.Digest() {
		t.Fatalf("dry run = %+v; want the moves reported and nothing written", preview)
	}
	result, err := Migrate(ctx, options, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"skills/build-feature/SKILL.md", "skills/build-feature/scripts/run.sh", "skills/ours/SKILL.md"} {
		if !slices.Contains(result.Added, name) {
			t.Errorf("added = %v; want %s", result.Added, name)
		}
	}
	for _, name := range []string{"skills/team/build-feature/SKILL.md", "skills/local/ours/SKILL.md"} {
		if !slices.Contains(result.Removed, name) {
			t.Errorf("removed = %v; want %s", result.Removed, name)
		}
	}
	if got := readRepositoryFile(t, options, ".trailguide/skills/ours/SKILL.md"); got != flat {
		t.Errorf("the moved skill's links weren't rewritten for the move:\n%s", got)
	}
	if info, err := root.Stat("skills/build-feature/scripts/run.sh"); err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("the moved fork's script lost its executable bit: %v, %v", info, err)
	}
	for _, origin := range []string{"skills/local", "skills/team"} {
		if _, err := root.Stat(origin); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: %v, want it removed", origin, err)
		}
	}
	if lever := linkedFile(t, options, ".claude/skills/ours/SKILL.md", "the fork"); lever != ".claude/skills/build-feature/SKILL.md" {
		t.Errorf("the installed skill links to %s", lever)
	}
	requireCurrent(t, options)
	again, err := Migrate(ctx, options, false)
	if err != nil || again.Migrated || len(again.Added)+len(again.Changed)+len(again.Removed) > 0 {
		t.Fatalf("second migrate = %+v, %v; want nothing to do", again, err)
	}
}

// TestMigrate_RefusesTwoSkillsWithOneName fails, writing nothing, when two origin folders hold a skill with one name,
// since a skill's name is its ID and only one of them can move to skills/<name>/.
func TestMigrate_RefusesTwoSkillsWithOneName(t *testing.T) {
	ctx := context.Background()
	f, _ := skillLibrary(t)
	options, git := skillProject(t, f, skillConfig(""))
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	root, err := openProject(ctx, options, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	writeFixture(t, root, "skills/local/tidy/SKILL.md", "---\nname: tidy\ndescription: Tidy.\n---\n")
	writeFixture(t, root, "skills/team/tidy/SKILL.md", "---\nname: tidy\ndescription: Tidy too.\n---\n")
	before := projectTree(t, options)
	_, err = Migrate(ctx, options, false)
	var validation *ValidationError
	if !errors.As(err, &validation) || validation.Location != ".trailguide/skills/team/tidy" || !strings.Contains(validation.Problem, "skills/local/tidy is also a skill named tidy") {
		t.Fatalf("got %v", err)
	}
	if projectTree(t, options).Digest() != before.Digest() {
		t.Fatal("a refused migrate changed the project")
	}
}

// TestMigrate_MovesASkillNamedForItsOriginFolder moves skills/local/local, a skill with its origin folder's name, to
// skills/local/, with the folder's other skill, in one transaction that leaves no journal behind.
func TestMigrate_MovesASkillNamedForItsOriginFolder(t *testing.T) {
	ctx := context.Background()
	f, _ := skillLibrary(t)
	options, git := skillProject(t, f, skillConfig(""))
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	root, err := openProject(ctx, options, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	writeFixture(t, root, "skills/local/local/SKILL.md", "---\nname: local\ndescription: Local.\n---\nSee [ours](../ours/SKILL.md).\n")
	writeFixture(t, root, "skills/local/ours/SKILL.md", "---\nname: ours\ndescription: Ours.\n---\nSee [local](../local/SKILL.md).\n")
	if _, err := Migrate(ctx, options, false); err != nil {
		t.Fatal(err)
	}
	if got := readRepositoryFile(t, options, ".trailguide/skills/local/SKILL.md"); !strings.Contains(got, "See [ours](../ours/SKILL.md).") {
		t.Errorf("skills/local/SKILL.md:\n%s", got)
	}
	if got := readRepositoryFile(t, options, ".trailguide/skills/ours/SKILL.md"); !strings.Contains(got, "See [local](../local/SKILL.md).") {
		t.Errorf("skills/ours/SKILL.md:\n%s", got)
	}
	if exists(t, options, ".trailguide/skills/local/local") || exists(t, options, ".trailguide/skills/local/ours") {
		t.Error("the origin folder's skills are still there")
	}
	requireCurrent(t, options)
}

// TestMigrate_NamesWhereAnUnmovedSkillSits fails, writing nothing, for a draft marker in a skill still in its origin
// folder, and names the skill's SKILL.md where it sits, not where migrate would move it.
func TestMigrate_NamesWhereAnUnmovedSkillSits(t *testing.T) {
	ctx := context.Background()
	f, _ := skillLibrary(t)
	options, git := skillProject(t, f, skillConfig(""))
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	root, err := openProject(ctx, options, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	writeFixture(t, root, "skills/local/tidy/SKILL.md", "---\nname: tidy\ndescription: Tidy.\n---\n\n"+rules.DraftMarker+"\nSteps.\n")
	before := projectTree(t, options)
	_, err = Migrate(ctx, options, false)
	var validation *ValidationError
	if !errors.As(err, &validation) || validation.Location != "skills/local/tidy/SKILL.md" {
		t.Fatalf("got %v; want the error at skills/local/tidy/SKILL.md", err)
	}
	if projectTree(t, options).Digest() != before.Digest() {
		t.Fatal("a refused migrate changed the project")
	}
}

// TestSync_MovesSkillsOutOfTheirOriginFolders: sync, like migrate, moves a skill out of its origin folder, and an
// empty origin folder left behind, as an interrupted move can leave one, blocks nothing.
func TestSync_MovesSkillsOutOfTheirOriginFolders(t *testing.T) {
	ctx := context.Background()
	f, _ := skillLibrary(t)
	options, git := skillProject(t, f, skillConfig(""))
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	root, err := openProject(ctx, options, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	writeFixture(t, root, "skills/local/tidy/SKILL.md", "---\nname: tidy\ndescription: Tidy.\n---\nSee [review](../../team/review/SKILL.md).\n")
	changes, err := Sync(ctx, options, git)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(changes.Added, "skills/tidy/SKILL.md") || !slices.Contains(changes.Removed, "skills/local/tidy/SKILL.md") {
		t.Fatalf("changes = %+v; want the move", changes)
	}
	if got := readRepositoryFile(t, options, ".trailguide/skills/tidy/SKILL.md"); !strings.Contains(got, "See [review](../review/SKILL.md).") {
		t.Errorf("skills/tidy/SKILL.md:\n%s", got)
	}
	if err := root.MkdirAll("skills/local", 0o755); err != nil {
		t.Fatal(err)
	}
	requireCurrent(t, options)
}

// TestProjectInputRecheckRejectsAMovedSkill fails with concurrent-change when a skill moves out of its origin folder
// by hand after the project was read, though both layouts flatten to the same skills.
func TestProjectInputRecheckRejectsAMovedSkill(t *testing.T) {
	ctx := context.Background()
	f, _ := skillLibrary(t)
	options, git := skillProject(t, f, skillConfig(""))
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	root, err := openProject(ctx, options, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	writeFixture(t, root, "skills/local/tidy/SKILL.md", "---\nname: tidy\ndescription: Tidy.\n---\n")
	state, err := readProject(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Rename("skills/local/tidy", "skills/tidy"); err != nil {
		t.Fatal(err)
	}
	projectCode(t, requireUnchanged(ctx, root, state), "concurrent-change")
}
