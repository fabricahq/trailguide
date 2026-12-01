// Test moving a project's managed trees out of _managed/, where Trail Guide 0.8 to 0.10 kept them, and the skills/
// guide.

package project

import (
	"bytes"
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

// toPreviousLayout moves the managed trees of the project at root under _managed/, where Trail Guide 0.8 to 0.10
// kept them, with RULES.md and SKILLS.md in generated/, and drops the files those versions didn't write.
func toPreviousLayout(t *testing.T, root *os.Root) {
	t.Helper()
	for _, name := range []string{"generated/GUIDE.md", "vendor/.gitattributes"} {
		if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"RULES.md", "SKILLS.md"} {
		if err := root.Rename(name, "generated/"+name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
	if err := root.Mkdir("_managed", 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"vendor", "generated"} {
		if err := root.Rename(name, "_managed/"+name); err != nil {
			t.Fatal(err)
		}
	}
}

// TestMigrate_MovesTheManagedTreesOutOfManaged: every other command but sync refuses a project whose vendor/ and
// generated/ are under _managed/, where Trail Guide 0.8 to 0.10 kept them, writing nothing; a dry run reports the
// move without writing; and migrate moves them to the top of the Trail Guide directory, with RULES.md and SKILLS.md
// beside the configuration, in one transaction, offline, keeping the lockfile and every vendored file. The moved
// project is current offline, and a second migrate changes nothing.
func TestMigrate_MovesTheManagedTreesOutOfManaged(t *testing.T) {
	ctx := context.Background()
	_, options, git := syncProject(t)
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	root, err := openProject(ctx, options, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	toPreviousLayout(t, root)
	before := projectTree(t, options)
	_, buildErr := Build(ctx, options)
	_, checkErr := Check(ctx, options)
	_, updateErr := PlanUpdate(ctx, options, git, nil, nil)
	_, listErr := ListSkills(ctx, options)
	for name, err := range map[string]error{"build": buildErr, "check": checkErr, "update": updateErr, "list skills": listErr} {
		var failure *filetxn.Error
		if !errors.As(err, &failure) || failure.Code != "layout-migration-needed" || !strings.Contains(err.Error(), "Run trailguide project migrate once") {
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
	if !preview.Migrated || !preview.DryRun || !slices.Contains(preview.Added, "RULES.md") || projectTree(t, options).Digest() != before.Digest() {
		t.Fatalf("dry run = %+v; want the move reported and nothing written", preview)
	}
	result, err := Migrate(ctx, options, false)
	if err != nil {
		t.Fatal(err)
	}
	changes := result.FileChanges
	if !slices.Contains(changes.Removed, "_managed/generated/RULES.md") || !slices.Contains(changes.Added, "RULES.md") || !slices.Contains(changes.Added, "generated/GUIDE.md") || !slices.Contains(changes.Removed, "_managed/vendor/team/rules/techs/go/errors.md") || !slices.Contains(changes.Added, "vendor/team/rules/techs/go/errors.md") || slices.Contains(changes.Changed, lockFile) {
		t.Errorf("changes = %+v; want vendor/ and generated/ moved, RULES.md beside the configuration, and the lockfile unchanged", changes)
	}
	after := projectTree(t, options)
	for name, data := range before.Files {
		if moved, ok := strings.CutPrefix(name, "_managed/"); ok && strings.HasPrefix(moved, "vendor/") && !bytes.Equal(after.Files[moved], data) {
			t.Errorf("the move changed %s", name)
		}
	}
	if !bytes.Equal(after.Files[lockFile], before.Files[lockFile]) {
		t.Error("the move changed the lockfile")
	}
	if _, err := root.Stat("_managed"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("_managed: %v, want it removed", err)
	}
	if agents := readRepositoryFile(t, options, "AGENTS.md"); !strings.Contains(agents, "Read `.trailguide/RULES.md`") {
		t.Errorf("AGENTS.md doesn't point to the moved rules:\n%s", agents)
	}
	requireCurrent(t, options)
	again, err := Migrate(ctx, options, false)
	if err != nil || again.Migrated || len(again.Added)+len(again.Changed)+len(again.Removed) > 0 {
		t.Fatalf("second migrate = %+v, %v; want nothing to do", again, err)
	}
}

// TestSync_MovesTheManagedTreesOutOfManaged: sync moves a project in the previous layout too, as it did before
// migrate existed.
func TestSync_MovesTheManagedTreesOutOfManaged(t *testing.T) {
	ctx := context.Background()
	_, options, git := syncProject(t)
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	root, err := openProject(ctx, options, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	toPreviousLayout(t, root)
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Stat("_managed"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("_managed: %v, want it removed", err)
	}
	requireCurrent(t, options)
}

// TestProject_RefusesAMixedLayout fails, writing nothing, when a tree under _managed/ and a tree at the top of the
// Trail Guide directory are both present, as a merge of a moved branch with one that wasn't leaves them.
func TestProject_RefusesAMixedLayout(t *testing.T) {
	ctx := context.Background()
	_, options, git := syncProject(t)
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	root, err := openProject(ctx, options, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	writeFixture(t, root, "_managed/generated/RULES.md", "Older rules.\n")
	before := projectTree(t, options)
	_, buildErr := Build(ctx, options)
	_, syncErr := Sync(ctx, options, git)
	_, migrateErr := Migrate(ctx, options, false)
	for name, err := range map[string]error{"build": buildErr, "sync": syncErr, "migrate": migrateErr} {
		var failure *filetxn.Error
		if !errors.As(err, &failure) || failure.Code != "mixed-layout" || !strings.Contains(err.Error(), ".trailguide/_managed/generated/") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if projectTree(t, options).Digest() != before.Digest() {
		t.Fatal("a refusal changed the project")
	}
}

// TestMigrate_MovesTheManagedTreesPastAnEmptyFolder: a move that rolled back can leave an empty vendor/ or
// generated/ beside the trees under _managed/, and the next migrate still moves them.
func TestMigrate_MovesTheManagedTreesPastAnEmptyFolder(t *testing.T) {
	ctx := context.Background()
	_, options, git := syncProject(t)
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	root, err := openProject(ctx, options, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	toPreviousLayout(t, root)
	if err := root.Mkdir("generated", 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Migrate(ctx, options, false); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Stat("_managed"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("_managed: %v, want it removed", err)
	}
	requireCurrent(t, options)
}

// TestAuthoredSkills_LeaveOutTheFoldersGuide reads skills/README.md as the folder's guide, not a skill, and still
// refuses any other file directly in skills/.
func TestAuthoredSkills_LeaveOutTheFoldersGuide(t *testing.T) {
	skill := []byte("---\nname: fix\ndescription: Fix a bug.\n---\n\nFix it.\n")
	found, err := authoredSkills(rules.Configuration{}, &filetxn.Tree{Files: map[string][]byte{"README.md": []byte(skillsGuide), "local/fix/SKILL.md": skill}})
	if err != nil || len(found) != 1 || found["skills/fix"].Files["SKILL.md"] == nil {
		t.Fatalf("got %+v, %v; want only skills/fix", found, err)
	}
	if _, err := authoredSkills(rules.Configuration{}, &filetxn.Tree{Files: map[string][]byte{"NOTES.md": nil}}); err == nil || !strings.Contains(err.Error(), "skills/NOTES.md") {
		t.Fatalf("got %v; want NOTES.md refused", err)
	}
}

// TestAddSkill_WritesTheFoldersGuideOnce writes skills/README.md beside the first skill a project authors and leaves
// a guide the project edited alone.
func TestAddSkill_WritesTheFoldersGuideOnce(t *testing.T) {
	ctx := context.Background()
	_, options := localProject(t)
	guide := filepath.Join(options.Directory, ".trailguide", "skills", "README.md")
	if err := os.Remove(guide); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"fix", "review"} {
		plan, err := PlanLocalSkill(ctx, name, options)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := plan.Commit(ctx, "Fix a bug.", ""); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(guide)
		if err != nil {
			t.Fatal(err)
		}
		if name == "fix" && string(data) != skillsGuide {
			t.Fatalf("skills/README.md = %q", data)
		}
		if name == "fix" {
			if err := os.WriteFile(guide, []byte("# Our skills\n"), 0600); err != nil {
				t.Fatal(err)
			}
		} else if string(data) != "# Our skills\n" {
			t.Fatalf("add skill replaced an edited guide: %q", data)
		}
	}
}

// TestMigrate_RaisesTheMinimumVersion: from a release build, migrate sets minTrailguideVersion to its own version, so
// the releases that wrote the previous layout refuse the project instead of moving it back, and the moved project is
// current. A dry run reports the raise without writing it.
func TestMigrate_RaisesTheMinimumVersion(t *testing.T) {
	ctx := context.Background()
	_, options, git := syncProject(t)
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	root, err := openProject(ctx, options, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	toPreviousLayout(t, root)
	options.ToolVersion = "0.11.0"
	before := projectTree(t, options)
	planned, err := Migrate(ctx, options, true)
	if err != nil || planned.SetsMinimumVersion != "0.11.0" || !slices.Contains(planned.Changed, "config.yaml") {
		t.Fatalf("dry run: %+v, %v; want a raise to 0.11.0 and config.yaml changed", planned, err)
	}
	if projectTree(t, options).Digest() != before.Digest() {
		t.Fatal("a dry run changed the project")
	}
	result, err := Migrate(ctx, options, false)
	if err != nil || result.SetsMinimumVersion != "0.11.0" {
		t.Fatalf("got %+v, %v; want a raise to 0.11.0", result, err)
	}
	config, err := root.ReadFile("config.yaml")
	if err != nil || !strings.Contains(string(config), "minTrailguideVersion: 0.11.0") {
		t.Fatalf("config.yaml:\n%s\n%v", config, err)
	}
	if attributes, err := root.ReadFile("vendor/.gitattributes"); err != nil || string(attributes) != vendorAttributes {
		t.Fatalf("vendor/.gitattributes = %q, %v; want %q", attributes, err, vendorAttributes)
	}
	requireCurrent(t, options)
}
