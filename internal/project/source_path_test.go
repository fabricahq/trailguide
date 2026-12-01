// Check that a source with a path takes one folder of a repository as if it were the whole repository.

package project

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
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
