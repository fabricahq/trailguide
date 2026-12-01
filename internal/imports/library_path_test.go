// Test that a library's readers of its sources, which library check and library fork skill use, read only the
// folder a source's path takes.

package imports

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/fabricahq/trailguide/internal/test/gitfixture"
)

// folderPlugins returns a repository whose pstack folder has skills/architect and skills/how, beside a decoy
// skills/architect at its root, with how changed in a second commit, and the options that route
// git@fixture.invalid:plugins to it, and the main ref.
func folderPlugins(t *testing.T) (*gitfixture.Fixture, Options, rules.GitRef) {
	t.Helper()
	ctx := context.Background()
	skill := func(name, body string) []byte {
		return []byte("---\nname: " + name + "\ndescription: " + name + ".\nlicense: MIT\n---\n# " + name + "\n\n" + body + "\n")
	}
	plugins, err := gitfixture.New(ctx, map[string][]byte{
		"pstack/skills/architect/SKILL.md": skill("architect", "Folder copy."),
		"pstack/skills/how/SKILL.md":       skill("how", "Folder how."),
		"skills/architect/SKILL.md":        skill("architect", "Root decoy."),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = plugins.Close() })
	if _, err := plugins.Commit(ctx, plugins.Worktree(), "Change how", map[string][]byte{"pstack/skills/how/SKILL.md": skill("how", "Folder how, changed.")}); err != nil {
		t.Fatal(err)
	}
	environment, err := plugins.Route(map[string]*gitfixture.Fixture{"plugins": plugins})
	if err != nil {
		t.Fatal(err)
	}
	main, err := rules.ParseGitRef("main", "ref")
	if err != nil {
		t.Fatal(err)
	}
	return plugins, Options{GitPath: plugins.GitPath, Environment: environment}, main
}

func TestCuratedSkillNames_ReadsOnlyTheSourcesFolder(t *testing.T) {
	_, options, main := folderPlugins(t)
	declared := rules.CuratedSource{Repository: "git@fixture.invalid:plugins", Ref: main, Path: "pstack", Manifest: ".trailguide/library.yaml"}
	found, at, err := CuratedSkillNames(context.Background(), "pstack", declared, []string{"skills/architect", "pstack/skills/how"}, options)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := found["skills/architect"]; !ok || at != "main" {
		t.Fatalf("found %v at %s; want skills/architect from the folder at main", found, at)
	}
	if _, ok := found["pstack/skills/how"]; ok {
		t.Error("found a skill by its ID from the repository root")
	}
	declared.Path = "gone"
	_, _, err = CuratedSkillNames(context.Background(), "pstack", declared, []string{"skills/architect"}, options)
	var failure *Error
	if !errors.As(err, &failure) || failure.Code != "path-not-found" || !strings.HasPrefix(failure.Problem, "The library curates skills from the gone folder of its source pstack: ") || !strings.HasSuffix(failure.Problem, "Fix sources.pstack.path in .trailguide/library.yaml.") {
		t.Fatalf("got %v; want path-not-found in the maintainer's words", err)
	}
}

func TestReadSourceSkill_CopiesTheFoldersSkill(t *testing.T) {
	plugins, options, main := folderPlugins(t)
	declared := rules.CuratedSource{Repository: "git@fixture.invalid:plugins", Ref: main, Path: "pstack"}
	skill, err := ReadSourceSkill(context.Background(), "pstack", declared, "skills/architect", options)
	if err != nil {
		t.Fatal(err)
	}
	if text := string(skill.Files["SKILL.md"]); !strings.Contains(text, "Folder copy.") || skill.Commit == plugins.FirstCommit {
		t.Fatalf("read %q at %s; want the folder's copy at the newest commit", text, skill.Commit)
	}
}

func TestLibraryForks_ListsTheFoldersChanges(t *testing.T) {
	plugins, options, main := folderPlugins(t)
	declared := rules.CuratedSource{Repository: "git@fixture.invalid:plugins", Ref: main, Path: "pstack"}
	basedOn, err := rules.ParseGitRef(plugins.FirstCommit, "basedOn")
	if err != nil {
		t.Fatal(err)
	}
	forks := map[string]rules.SkillFork{"skills/how": {As: "skills/how", Reason: "Ours.", BasedOn: basedOn}, "skills/architect": {As: "skills/our-architect", Reason: "Ours.", BasedOn: basedOn}}
	rows, err := LibraryForks(context.Background(), "pstack", declared, forks, options)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != "skills/how" || !slices.Equal(rows[0].Files, []string{"SKILL.md"}) {
		t.Fatalf("rows = %+v; want only the folder's changed skills/how", rows)
	}
}
