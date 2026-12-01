// Check that a source with a path takes one folder of a repository as if it were the whole repository.

package project

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/internal/gitexec"
	"github.com/fabricahq/trailguide/internal/test/gitfixture"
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
	if checked, err := Check(ctx, options); err == nil && checked.Current() {
		t.Fatal("check reports a project current after its source's path changed")
	}
}
