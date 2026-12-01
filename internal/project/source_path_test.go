// Check that a source with a path takes one folder of a repository as if it were the whole repository.

package project

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/internal/errs"
	"github.com/fabricahq/trailguide/internal/gitexec"
	"github.com/fabricahq/trailguide/internal/test/gitfixture"
	"github.com/fabricahq/trailguide/trailguide"
)

// pathFixture returns a repository that keeps two plugins in folders, each with skills/, as a plugin marketplace does.
func pathFixture(t *testing.T) *gitfixture.Fixture {
	t.Helper()
	f, err := gitfixture.New(context.Background(), map[string][]byte{
		"pstack/skills/architect/SKILL.md": []byte("---\nname: architect\ndescription: Plan the architecture.\n---\n\n# Architect\n"),
		"pstack/skills/how/SKILL.md":       []byte("---\nname: how\ndescription: Explain how.\n---\n\n# How\n"),
		"other/skills/review/SKILL.md":     []byte("---\nname: review\ndescription: Review a change.\n---\n\n# Review\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

// TestSync_ASourcePathTakesOnlyThatFolder installs the skills of one folder of a repository, named by IDs relative to
// that folder, records the path in the lockfile, and leaves the repository's other folders out.
func TestSync_ASourcePathTakesOnlyThatFolder(t *testing.T) {
	ctx := context.Background()
	f := pathFixture(t)
	options, git := skillProject(t, f, `{"schemaVersion":3,"skills":{"include":["pstack:*"],"installFor":["claude-code"]},"sources":{"pstack":{"ref":"main","path":"pstack","repository":REPOSITORY}}}`)
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"architect", "how"} {
		if installed := readRepositoryFile(t, options, ".claude/skills/"+name+"/SKILL.md"); !strings.Contains(installed, "name: "+name) {
			t.Fatalf("installed %s:\n%s", name, installed)
		}
	}
	if exists(t, options, ".claude/skills/review") {
		t.Fatal("a skill outside the source's path was installed")
	}
	lock := readRepositoryFile(t, options, ".trailguide/lock.json")
	if !strings.Contains(lock, `"path": "pstack"`) || !strings.Contains(lock, `"skills/architect"`) {
		t.Fatalf("lock.json doesn't record the path and the IDs relative to it:\n%s", lock)
	}
	requireCurrent(t, options)
	if _, err := updateProject(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	requireCurrent(t, options)
}

// TestSync_ASourcePathSelectsSkillsByIDsInTheFolder installs one skill named by its ID in the folder, as
// pstack:skills/architect, and the same repository's other folder through a second source.
func TestSync_ASourcePathSelectsSkillsByIDsInTheFolder(t *testing.T) {
	ctx := context.Background()
	f := pathFixture(t)
	options, git := skillProject(t, f, `{"schemaVersion":3,"skills":{"include":["pstack:skills/architect","other:skills/review"],"installFor":["claude-code"]},"sources":{"pstack":{"ref":"main","path":"pstack","repository":REPOSITORY},"other":{"ref":"main","path":"other","repository":REPOSITORY}}}`)
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	if !exists(t, options, ".claude/skills/architect/SKILL.md") || !exists(t, options, ".claude/skills/review/SKILL.md") {
		t.Fatal("the selected skills weren't installed")
	}
	if exists(t, options, ".claude/skills/how") {
		t.Fatal("a skill the configuration didn't select was installed")
	}
	requireCurrent(t, options)
}

// TestSync_AMissingSourcePathFails fails with code path-not-found, naming the path, for a folder the repository
// doesn't have.
func TestSync_AMissingSourcePathFails(t *testing.T) {
	f := pathFixture(t)
	options, git := skillProject(t, f, `{"schemaVersion":3,"skills":{"include":["pstack:*"]},"sources":{"pstack":{"ref":"main","path":"plugins/pstack","repository":REPOSITORY}}}`)
	_, err := Sync(context.Background(), options, git)
	var failure *gitexec.Error
	if !errors.As(err, &failure) || failure.Code != "path-not-found" {
		t.Fatalf("wanted path-not-found, got %v", err)
	}
	if !strings.Contains(err.Error(), "sources.pstack.path") || !strings.Contains(err.Error(), "plugins/pstack") {
		t.Fatalf("error doesn't name the path: %v", err)
	}
	if exists(t, options, ".trailguide/lock.json") || exists(t, options, ".trailguide/vendor/pstack") {
		t.Fatal("a failed sync wrote the lock or the source's snapshot")
	}
}

// TestCheck_AnEditedSourcePathNeedsSync reports a project out of date after its source's path changes, since the
// lockfile records the folder it took.
func TestCheck_AnEditedSourcePathNeedsSync(t *testing.T) {
	ctx := context.Background()
	f := pathFixture(t)
	options, git := skillProject(t, f, `{"schemaVersion":3,"skills":{"include":["pstack:*"],"installFor":["claude-code"]},"sources":{"pstack":{"ref":"main","path":"pstack","repository":REPOSITORY}}}`)
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(options.Directory, ".trailguide", configurationFile)
	data, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data), `"path":"pstack"`, `"path":"other"`, 1)
	if edited == string(data) {
		t.Fatalf("configuration has no path to edit:\n%s", data)
	}
	if err := os.WriteFile(config, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	_, err = Check(ctx, options)
	var validation errs.ValidationError
	if !errors.As(err, &validation) || validation.ValidationLocation() != "lock.json.sources.pstack" {
		t.Fatalf("got %v; want a problem at lock.json.sources.pstack", err)
	}
}

// snapshotProject returns every file of the project's repository but .git, by path, to compare before and after a
// command that promises to write nothing.
func snapshotProject(t *testing.T, options Options) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(options.Directory, func(name string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			if entry != nil && entry.Name() == ".git" {
				return filepath.SkipDir
			}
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

// TestSync_AnEditedSourcePathTakesTheNewFolder syncs after the path moves to another folder of the same repository,
// installing that folder's skills and removing the old folder's.
func TestSync_AnEditedSourcePathTakesTheNewFolder(t *testing.T) {
	ctx := context.Background()
	f := pathFixture(t)
	options, git := skillProject(t, f, `{"schemaVersion":3,"skills":{"include":["pstack:*"],"installFor":["claude-code"]},"sources":{"pstack":{"ref":"main","path":"pstack","repository":REPOSITORY}}}`)
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(options.Directory, ".trailguide", configurationFile)
	data, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte(strings.Replace(string(data), `"path":"pstack"`, `"path":"other"`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	if !exists(t, options, ".claude/skills/review/SKILL.md") || exists(t, options, ".claude/skills/architect") {
		t.Fatal("sync didn't move the installed skills to the new folder")
	}
	if lock := readRepositoryFile(t, options, ".trailguide/lock.json"); !strings.Contains(lock, `"path": "other"`) {
		t.Fatalf("lock.json:\n%s", lock)
	}
	requireCurrent(t, options)
}

// TestUpdate_AFolderThatDisappearsFails fails update with path-not-found when the branch's newest commit deletes the
// source's folder, and leaves the project as it was.
func TestUpdate_AFolderThatDisappearsFails(t *testing.T) {
	ctx := context.Background()
	f := pathFixture(t)
	options, git := skillProject(t, f, `{"schemaVersion":3,"skills":{"include":["pstack:*"],"installFor":["claude-code"]},"sources":{"pstack":{"ref":"main","path":"pstack","repository":REPOSITORY}}}`)
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Commit(ctx, f.Worktree(), "Move pstack out", map[string][]byte{"pstack/skills/architect/SKILL.md": nil, "pstack/skills/how/SKILL.md": nil}); err != nil {
		t.Fatal(err)
	}
	before := snapshotProject(t, options)
	_, err := updateProject(ctx, options, git)
	var failure *gitexec.Error
	if !errors.As(err, &failure) || failure.Code != "path-not-found" {
		t.Fatalf("wanted path-not-found, got %v", err)
	}
	if after := snapshotProject(t, options); !reflect.DeepEqual(after, before) {
		t.Fatal("a failed update changed the project")
	}
}

// TestInclude_ARepositoryAddressDoesntNameAFolderSource treats a repository address as the whole repository, even
// when a source takes one folder of it, and points to that source in its error.
func TestInclude_ARepositoryAddressDoesntNameAFolderSource(t *testing.T) {
	ctx := context.Background()
	f := pathFixture(t)
	options, git := skillProject(t, f, `{"schemaVersion":3,"skills":{"include":["pstack:*"],"installFor":["claude-code"]},"sources":{"pstack":{"ref":"main","path":"pstack","repository":REPOSITORY}}}`)
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	target, err := ParseIncludeTarget(f.Repository+":pstack/skills/how", "x:y")
	if err != nil {
		t.Fatal(err)
	}
	_, err = Include(ctx, options, git, "skills", []IncludeTarget{target})
	projectCode(t, err, "ref-required")
	if !strings.Contains(err.Error(), "sources.pstack takes the pstack folder of this repository") {
		t.Fatalf("error doesn't point to the folder source: %v", err)
	}
}

// TestPlanFork_RefusesAFolderSource refuses to fork a rule from a source with a path, whose folder has no releases.
func TestPlanFork_RefusesAFolderSource(t *testing.T) {
	ctx := context.Background()
	f := pathFixture(t)
	options, git := skillProject(t, f, `{"schemaVersion":3,"skills":{"include":["pstack:*"]},"sources":{"pstack":{"ref":"main","path":"pstack","repository":REPOSITORY}}}`)
	_, err := PlanFork(ctx, "techs/go/errors", ForkSource{Library: "pstack", Version: trailguide.RuleVersion{Major: 1}}, options, git)
	var validation *ValidationError
	if !errors.As(err, &validation) || !strings.Contains(validation.Problem, "takes the pstack folder") {
		t.Fatalf("got %v; want the folder refusal", err)
	}
}

// TestSync_AFolderLibraryImportsItsRules takes the rules of a library a repository keeps in a folder, by IDs relative
// to the folder, without versions, and warns that the folder has no library releases.
func TestSync_AFolderLibraryImportsItsRules(t *testing.T) {
	ctx := context.Background()
	f, err := gitfixture.New(ctx, map[string][]byte{
		"README.md":                       []byte("# Mono\n"),
		"team/.trailguide/library.yaml":   []byte("schemaVersion: 3\nname: team\nlicense:\n  spdxExpression: MIT\n  file: LICENSE.md\n  notices: []\n"),
		"team/LICENSE.md":                 []byte("MIT License text\n"),
		"team/rules/techs/go/_group.yaml": []byte("name: Go\ndescription: Go guidance.\nwhenToRead: When editing Go.\n"),
		"team/rules/techs/go/errors.md":   []byte("---\ntitle: Return errors\nwhenToRead: When calling functions.\nimpact: HIGH\nimpactDescription: Keep failures.\n---\n\nReturn errors to callers.\n"),
		"rules/techs/go/_group.yaml":      []byte("name: Root\ndescription: Not a library.\nwhenToRead: Never.\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	options, git := skillProject(t, f, `{"schemaVersion":3,"rules":{"include":["team:techs/go/*"]},"sources":{"team":{"ref":"main","path":"team","repository":REPOSITORY}}}`)
	result, err := Sync(ctx, options, git)
	if err != nil {
		t.Fatal(err)
	}
	if rule := readRepositoryFile(t, options, ".trailguide/generated/rules/team/techs/go/errors.md"); !strings.Contains(rule, "Rule ID: `team:techs/go/errors`") {
		t.Fatalf("generated rule:\n%s", rule)
	}
	if !exists(t, options, ".trailguide/vendor/team/library.yaml") {
		t.Fatal("the folder's manifest wasn't retained")
	}
	if lock := readRepositoryFile(t, options, ".trailguide/lock.json"); !strings.Contains(lock, `"techs/go/errors": {"release": null, "rootLayout": true, "version": null}`) {
		t.Fatalf("lock.json doesn't record the rule without a version:\n%s", lock)
	}
	if !slices.ContainsFunc(result.Warnings, func(warning string) bool { return strings.Contains(warning, "takes the team folder of its repository") }) {
		t.Fatalf("warnings = %q", result.Warnings)
	}
	requireCurrent(t, options)
}

// TestUpdate_AFolderSourceTakesOnlyItsFolderChanges moves a folder source on a branch to its newest commit, taking the
// folder's changed skill.
func TestUpdate_AFolderSourceTakesOnlyItsFolderChanges(t *testing.T) {
	ctx := context.Background()
	f := pathFixture(t)
	options, git := skillProject(t, f, `{"schemaVersion":3,"skills":{"include":["pstack:*"],"installFor":["claude-code"]},"sources":{"pstack":{"ref":"main","path":"pstack","repository":REPOSITORY}}}`)
	if _, err := Sync(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Commit(ctx, f.Worktree(), "Change both folders", map[string][]byte{
		"pstack/skills/how/SKILL.md":   []byte("---\nname: how\ndescription: Explain how.\n---\n\n# How\n\nMore.\n"),
		"other/skills/review/SKILL.md": []byte("---\nname: review\ndescription: Review a change.\n---\n\n# Review\n\nNot taken.\n"),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := updateProject(ctx, options, git); err != nil {
		t.Fatal(err)
	}
	if installed := readRepositoryFile(t, options, ".claude/skills/how/SKILL.md"); !strings.Contains(installed, "More.") {
		t.Fatalf("installed how:\n%s", installed)
	}
	if exists(t, options, ".claude/skills/review") {
		t.Fatal("update installed a skill from outside the folder")
	}
	requireCurrent(t, options)
}

// TestSync_AnIDFromTheRepositoryRootPointsToTheFolderID refuses a skill named by its path from the repository root,
// as before the source had a path, and names the ID relative to the folder.
func TestSync_AnIDFromTheRepositoryRootPointsToTheFolderID(t *testing.T) {
	f := pathFixture(t)
	options, git := skillProject(t, f, `{"schemaVersion":3,"skills":{"include":["pstack:pstack/skills/architect"]},"sources":{"pstack":{"ref":"main","path":"pstack","repository":REPOSITORY}}}`)
	_, err := Sync(context.Background(), options, git)
	if err == nil || !strings.Contains(err.Error(), "the skill at pstack/skills/architect in the repository is skills/architect") {
		t.Fatalf("got %v", err)
	}
}

// TestSync_APathThatNamesAFileFails refuses a path that names a file, rather than a folder, of the repository.
func TestSync_APathThatNamesAFileFails(t *testing.T) {
	f := pathFixture(t)
	options, git := skillProject(t, f, `{"schemaVersion":3,"skills":{"include":["pstack:*"]},"sources":{"pstack":{"ref":"main","path":"pstack/skills/how/SKILL.md","repository":REPOSITORY}}}`)
	_, err := Sync(context.Background(), options, git)
	var failure *gitexec.Error
	if !errors.As(err, &failure) || failure.Code != "path-not-found" || !strings.Contains(err.Error(), "is a file at commit") {
		t.Fatalf("got %v", err)
	}
}
