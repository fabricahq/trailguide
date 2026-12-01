// Test moving a project's managed trees out of _managed/, where Trailguide 0.8 and 0.9 kept them, and the skills/
// guide.

package project

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/internal/filetxn"
	"github.com/fabricahq/trailguide/internal/rules"
)

// toPreviousLayout moves the managed trees of the project at root under _managed/, where Trailguide 0.8 and 0.9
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
	// The AGENTS.md section Trailguide 0.9 wrote points into _managed/.
	agents := filepath.Join(filepath.Dir(root.Name()), agentsFile)
	data, err := os.ReadFile(agents)
	if errors.Is(err, fs.ErrNotExist) {
		return
	} else if err != nil {
		t.Fatal(err)
	}
	section, err := inspectAgentsSection(string(data))
	if err != nil || !section.found() {
		t.Fatalf("AGENTS.md has no section to replace: %v", err)
	}
	inner, err := os.ReadFile(filepath.Join("testdata", "agents-section-0.9.md"))
	if err != nil {
		t.Fatal(err)
	}
	old := fmt.Sprintf("<!-- trailguide:begin sha256:%s -->\n%s<!-- trailguide:end -->\n", agentsDigest(string(inner)), inner)
	if err := os.WriteFile(agents, []byte(section.replace(old)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestMigrate_MovesTheManagedTreesOutOfManaged: every other command but sync refuses a project whose vendor/ and
// generated/ are under _managed/, where Trailguide 0.8 and 0.9 kept them, writing nothing; a dry run reports the
// move without writing; and migrate moves them to the top of the Trailguide directory, with RULES.md and SKILLS.md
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
	if agents := readRepositoryFile(t, options, "AGENTS.md"); !strings.Contains(agents, "Read `.trailguide/RULES.md`") || strings.Contains(agents, "_managed") {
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
// Trailguide directory are both present, as a merge of a moved branch with one that wasn't leaves them.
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
	found, err := authoredSkills(rules.Configuration{}, &filetxn.Tree{Files: map[string][]byte{"README.md": []byte(skillsGuide), "fix/SKILL.md": skill}})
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
	workflow := filepath.Join(filepath.Dir(root.Name()), ".github", "workflows", "trailguide.yml")
	if err := os.MkdirAll(filepath.Dir(workflow), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(workflow, []byte("steps:\n  - run: |\n      version=0.10.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pinned := ".github/workflows/trailguide.yml installs trailguide 0.10.0, which refuses this repository once minTrailguideVersion is 0.11.0"
	before := projectTree(t, options)
	planned, err := Migrate(ctx, options, true)
	if err != nil || planned.SetsMinimumVersion != "0.11.0" || !slices.Contains(planned.Changed, "config.yaml") || !slices.ContainsFunc(planned.Warnings, func(w string) bool { return strings.HasPrefix(w, pinned) }) {
		t.Fatalf("dry run: %+v, %v; want a raise to 0.11.0, config.yaml changed, and the pinned-workflow warning", planned, err)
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
	// 0.11.0 and 0.11.1 still work on the project, and reject any other attributes.
	if attributes, err := root.ReadFile("vendor/.gitattributes"); err != nil || string(attributes) != previousVendorAttributes {
		t.Fatalf("vendor/.gitattributes = %q, %v; want %q", attributes, err, previousVendorAttributes)
	}
	requireCurrent(t, options)
}

// TestSync_RaisesTheMinimumVersionWhenItMovesTheLayout: a sync from a release build that moves the previous layout
// sets minTrailguideVersion too, and says so in a warning.
func TestSync_RaisesTheMinimumVersionWhenItMovesTheLayout(t *testing.T) {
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
	changes, err := Sync(ctx, options, git)
	if err != nil || !slices.Contains(changes.Changed, "config.yaml") || !slices.Contains(changes.Warnings, layoutRaiseWarning("0.11.0")) {
		t.Fatalf("got %+v, %v; want config.yaml changed and the raise warning", changes, err)
	}
	if again, err := Sync(ctx, options, git); err != nil || slices.Contains(again.Warnings, layoutRaiseWarning("0.11.0")) {
		t.Fatalf("second sync: %+v, %v; want no raise", again, err)
	}
	requireCurrent(t, options)
}

// TestMigrate_RefreshesAnOlderSkillsGuide replaces the skills/README.md that Trailguide 0.9 wrote, which points to
// _managed/, and keeps one someone edited.
func TestMigrate_RefreshesAnOlderSkillsGuide(t *testing.T) {
	older, err := os.ReadFile(filepath.Join("testdata", "skills-guide-0.9.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, edited := range []bool{false, true} {
		t.Run(fmt.Sprintf("edited=%v", edited), func(t *testing.T) { migrateSkillsGuide(t, string(older), edited) })
	}
}

// migrateSkillsGuide migrates a project in the previous layout whose skills/README.md is older, with a note of the
// project's own when edited, and checks that migrate replaced it only when unedited.
func migrateSkillsGuide(t *testing.T, older string, edited bool) {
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
	guide := older
	if edited {
		guide += "\nOur own note.\n"
	}
	writeFixture(t, root, "skills/README.md", guide)
	planned, err := Migrate(ctx, options, true)
	if err != nil || slices.Contains(planned.Changed, "skills/README.md") == edited {
		t.Fatalf("edited %v: dry run %+v, %v", edited, planned.Changed, err)
	}
	result, err := Migrate(ctx, options, false)
	if err != nil || slices.Contains(result.Changed, "skills/README.md") == edited {
		t.Fatalf("edited %v: %+v, %v", edited, result.Changed, err)
	}
	want := skillsGuide
	if edited {
		want = guide
	}
	if data, err := root.ReadFile("skills/README.md"); err != nil || string(data) != want {
		t.Fatalf("edited %v: skills/README.md:\n%s\n%v", edited, data, err)
	}
	requireCurrent(t, options)
}

// TestMigrate_WritesNothingWhenASnapshotChanged fails, writing nothing, when a vendored file under _managed/ no
// longer matches the lock, and names the file where it is.
func TestMigrate_WritesNothingWhenASnapshotChanged(t *testing.T) {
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
	vendor, err := filetxn.ReadTree(ctx, root, "_managed/vendor")
	if err != nil {
		t.Fatal(err)
	}
	var edited string
	for _, name := range slices.Sorted(maps.Keys(vendor.Files)) {
		if strings.HasSuffix(name, ".md") && !strings.HasSuffix(name, "README.md") {
			edited = name
			break
		}
	}
	writeFixture(t, root, "_managed/vendor/"+edited, "Changed by hand.\n")
	before := projectTree(t, options)
	_, err = Migrate(ctx, options, false)
	var problem *ValidationError
	if !errors.As(err, &problem) || !strings.HasPrefix(problem.Location, "_managed/vendor/") {
		t.Fatalf("got %v; want a snapshot problem located under _managed/vendor/", err)
	}
	if projectTree(t, options).Digest() != before.Digest() {
		t.Fatal("a failed migrate changed the project")
	}
}

// TestVendorAttributes_AnEditIsNamedAndSyncRestoresIt: build names an edited vendor/.gitattributes rather than a
// source, a missing one is no problem, and sync restores it.
func TestVendorAttributes_AnEditIsNamedAndSyncRestoresIt(t *testing.T) {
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
	writeFixture(t, root, "vendor/.gitattributes", vendorAttributes+"*.md text\n")
	_, err = Build(ctx, options)
	var problem *ValidationError
	if !errors.As(err, &problem) || problem.Location != "vendor/.gitattributes" || !strings.Contains(problem.Problem, "was edited") {
		t.Fatalf("got %v; want the edited attributes file named", err)
	}
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	if data, err := root.ReadFile("vendor/.gitattributes"); err != nil || string(data) != previousVendorAttributes {
		t.Fatalf("vendor/.gitattributes = %q, %v; want it restored", data, err)
	}
	if err := root.Remove("vendor/.gitattributes"); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(ctx, options); err != nil {
		t.Fatalf("build without the attributes file: %v", err)
	}
}

// TestVendorAttributes_FollowTheMinimumVersion: sync writes the vendor/.gitattributes that Trailguide 0.10 through
// 0.12.0 wrote, which spells the product's name as two words, while minTrailguideVersion allows those releases, which
// reject any other contents, and the current text once it shuts them out. Either text keeps the project current.
func TestVendorAttributes_FollowTheMinimumVersion(t *testing.T) {
	ctx := context.Background()
	f, options, git := syncProject(t)
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	root, err := openProject(ctx, options, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	config := "schemaVersion: 3\nsources:\n  team:\n    repository: " + f.Repository + "\n    ref: release/1\n"
	for _, c := range []struct {
		minimum string
		want    string
	}{
		{"", previousVendorAttributes},
		{"minTrailguideVersion: 0.12.0\n", previousVendorAttributes},
		{"minTrailguideVersion: 0.12.1\n", vendorAttributes},
		{"minTrailguideVersion: 0.12.0\n", previousVendorAttributes},
	} {
		writeFixture(t, root, configurationFile, strings.Replace(config, "\n", "\n"+c.minimum, 1))
		if _, err := Sync(ctx, options, git); err != nil {
			t.Fatalf("%q: %v", c.minimum, err)
		}
		if data, err := root.ReadFile("vendor/.gitattributes"); err != nil || string(data) != c.want {
			t.Fatalf("%q: vendor/.gitattributes = %q, %v; want %q", c.minimum, data, err, c.want)
		}
		requireCurrent(t, options)
	}
}

// TestSync_RefreshesTheSkillsGuideOf0Point11 replaces the skills/README.md that Trailguide 0.11 and 0.12 wrote,
// which spells the product's name as two words, when nobody edited it.
func TestSync_RefreshesTheSkillsGuideOf0Point11(t *testing.T) {
	ctx := context.Background()
	older, err := os.ReadFile(filepath.Join("testdata", "skills-guide-0.11.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, options, git := syncProject(t)
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	root, err := openProject(ctx, options, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	writeFixture(t, root, "skills/README.md", string(older))
	changes, err := Sync(ctx, options, git)
	if err != nil || !slices.Contains(changes.Changed, "skills/README.md") {
		t.Fatalf("sync: %+v, %v; want skills/README.md refreshed", changes.Changed, err)
	}
	if data, err := root.ReadFile("skills/README.md"); err != nil || string(data) != skillsGuide {
		t.Fatalf("skills/README.md:\n%s\n%v", data, err)
	}
}
