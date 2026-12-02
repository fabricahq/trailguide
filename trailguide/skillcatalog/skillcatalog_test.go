// Check what a catalog reads of a library's skills through the public API, from a release's files as bytes.

package skillcatalog_test

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/trailguide"
	"github.com/fabricahq/trailguide/trailguide/skillcatalog"
)

var paths = []string{
	".trailguide/library.yaml",
	"skills/src/skills/fix-bug/SKILL.md",
	"skills/src/skills/fix-bug/README.md",
	"skills/src/stacks/fk-stack/README.md",
	"skills/src/stacks/fk-stack/skills/fk-build-ui/SKILL.md",
	"skills/src/stacks/fk-stack/skills/fk-build-ui/README.md",
	"skills/src/stacks/fk-stack/skills/fk-build-ui/images/dashboard.png",
	"skills/dist/fk-build-ui/SKILL.md",
}

func TestSkillSourcePath_FindsStandaloneAndStackSkills(t *testing.T) {
	for name, want := range map[string]skillcatalog.Source{
		"fix-bug":     {Path: "skills/src/skills/fix-bug"},
		"fk-build-ui": {Path: "skills/src/stacks/fk-stack/skills/fk-build-ui", Stack: "fk-stack"},
	} {
		if got, ok := skillcatalog.SkillSourcePath(paths, name); !ok || got != want {
			t.Errorf("%s: got %+v, %v; want %+v", name, got, ok, want)
		}
	}
	if got, ok := skillcatalog.SkillSourcePath(paths, "missing"); ok {
		t.Errorf("found a missing skill at %+v", got)
	}
	if got := skillcatalog.SkillBuiltPath("fk-build-ui"); got != "skills/dist/fk-build-ui" {
		t.Errorf("SkillBuiltPath = %s", got)
	}
}

func TestSkillReadme_ListsTheImagesInTheSkillsFolder(t *testing.T) {
	source := skillcatalog.Source{Path: "skills/src/stacks/fk-stack/skills/fk-build-ui", Stack: "fk-stack"}
	text := "# Build UI\n\n![The dashboard](images/dashboard.png)\n![Again](./images/dashboard.png)\n![Remote](https://example.com/x.png)\n![Outside](../../README.md)\n"
	readme, ok := skillcatalog.SkillReadme(map[string][]byte{source.Path + "/README.md": []byte(text)}, source)
	if !ok || readme.Path != source.Path+"/README.md" || string(readme.Text) != text {
		t.Fatalf("got %+v, %v", readme, ok)
	}
	if want := []string{source.Path + "/images/dashboard.png"}; !slices.Equal(readme.Images, want) {
		t.Errorf("Images = %v, want %v", readme.Images, want)
	}
	if _, ok := skillcatalog.SkillReadme(map[string][]byte{}, source); ok {
		t.Error("found a README that isn't there")
	}
}

// TestForks_NamesWhereEachForkedSkillCameFrom reads a library.yaml's forks, and the forks of a library of library
// schema version 2, which its configuration's sources record.
func TestForks_NamesWhereEachForkedSkillCameFrom(t *testing.T) {
	want := map[string]skillcatalog.Fork{"our-tdd": {Source: "pstack", Repository: "https://github.com/acme/pstack", ID: "skills/tdd", BasedOn: "0123456789abcdef0123456789abcdef01234567", Reason: "We test differently."}}
	for name, manifest := range map[string]string{
		"library.yaml with a field a later release adds": "schemaVersion: 3\nname: acme\nlater: true\nsources:\n  pstack: {repository: https://github.com/acme/pstack, ref: main}\nskills:\n  forks:\n    skills/our-tdd:\n      from: pstack:skills/tdd\n      basedOn: \"0123456789abcdef0123456789abcdef01234567\"\n      reason: We test differently.\n",
		"library.yaml": "schemaVersion: 3\nname: acme\nsources:\n  pstack: {repository: https://github.com/acme/pstack, ref: main}\nskills:\n  forks:\n    skills/our-tdd:\n      from: pstack:skills/tdd\n      basedOn: \"0123456789abcdef0123456789abcdef01234567\"\n      reason: We test differently.\n",
		"config.yaml":  "schemaVersion: 2\nsources:\n  pstack:\n    repository: https://github.com/acme/pstack\n    ref: main\n    skills:\n      forks:\n        skills/tdd:\n          as: skills/our-tdd\n          basedOn: 0123456789abcdef0123456789abcdef01234567\n          reason: We test differently.\nlibrary:\n  schemaVersion: 2\n  name: acme\n",
	} {
		forks, err := skillcatalog.Forks([]byte(manifest))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !maps.Equal(forks, want) {
			t.Errorf("%s: got %+v, want %+v", name, forks, want)
		}
	}
	var validation *trailguide.ValidationError
	if _, err := skillcatalog.Forks([]byte("schemaVersion: 2\nsources: 3\n")); !errors.As(err, &validation) {
		t.Errorf("an invalid configuration failed with %v", err)
	}
	if _, err := skillcatalog.Forks([]byte("schemaVersion: 3\nname: acme\nskills: {forks: {skills/a: {from: q:skills/a, reason: Ours.}}}\n")); !errors.As(err, &validation) {
		t.Errorf("an invalid library.yaml failed with %v", err)
	}
}

func TestForks_NamesTheFolderAForkedSkillCameFrom(t *testing.T) {
	manifest := "schemaVersion: 3\nname: acme\nsources:\n  pstack: {repository: https://github.com/cursor/plugins, ref: main, path: pstack}\nskills:\n  forks:\n    skills/our-build: {from: pstack:skills/build, reason: Ours.}\n"
	forks, err := skillcatalog.Forks([]byte(manifest))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]skillcatalog.Fork{"our-build": {Source: "pstack", Repository: "https://github.com/cursor/plugins", Path: "pstack", ID: "skills/build", Reason: "Ours."}}
	if !maps.Equal(forks, want) {
		t.Errorf("got %+v, want %+v", forks, want)
	}
}

func TestInstallCommands_QuoteWhatTheShellWouldSplit(t *testing.T) {
	got := skillcatalog.InstallCommands("acme", "https://github.com/acme/skills", "skills/fix-bug")
	want := []string{"trailguide project add source acme --repository https://github.com/acme/skills --ref latest-release --skills skills/fix-bug --non-interactive", "trailguide project sync"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	if got := skillcatalog.InstallCommands("acme", "/srv/it's here", "skills/a")[0]; !strings.Contains(got, `--repository '/srv/it'"'"'s here'`) {
		t.Errorf("unquoted: %s", got)
	}
}

func TestStandaloneSkill_AddsTheCitedRules(t *testing.T) {
	built := map[string][]byte{"SKILL.md": []byte("---\nname: a\ndescription: A.\n---\n\nDo it.\n"), "scripts/run.sh": []byte("run")}
	files, err := skillcatalog.StandaloneSkill(built, map[string][]byte{"techs/go/errors": []byte("# Errors\n")})
	if err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(maps.Keys(files)); !slices.Equal(got, []string{"SKILL.md", "rules/techs/go/errors.md", "scripts/run.sh"}) {
		t.Errorf("files = %v", got)
	}
	if skill := string(files["SKILL.md"]); !strings.HasSuffix(skill, "- [techs/go/errors](rules/techs/go/errors.md)\n") || !strings.Contains(skill, "Do it.\n\n## Rules this skill applies") {
		t.Errorf("SKILL.md = %s", skill)
	}
	if string(built["SKILL.md"]) != "---\nname: a\ndescription: A.\n---\n\nDo it.\n" {
		t.Error("StandaloneSkill changed its input")
	}
	var validation *trailguide.ValidationError
	if _, err := skillcatalog.StandaloneSkill(map[string][]byte{}, nil); !errors.As(err, &validation) {
		t.Errorf("a skill without SKILL.md: got %v", err)
	}
	taken := map[string][]byte{"SKILL.md": built["SKILL.md"], "rules/techs/go/errors.md": []byte("mine")}
	if _, err := skillcatalog.StandaloneSkill(taken, map[string][]byte{"techs/go/errors": []byte("# Errors\n")}); !errors.As(err, &validation) || validation.Location != "rules/techs/go/errors.md" {
		t.Errorf("a taken rule path: got %v", err)
	}
	for _, id := range []string{"techs/go/../../../evil", "../evil", "skills/x"} {
		if _, err := skillcatalog.StandaloneSkill(built, map[string][]byte{id: []byte("x")}); !errors.As(err, &validation) {
			t.Errorf("rule ID %q: got %v", id, err)
		}
	}
}

func TestSkillOverview_ReturnsThePageWithRepositoryPaths(t *testing.T) {
	source := skillcatalog.Source{Path: "skills/src/stacks/fk-stack/skills/fk-build-ui", Stack: "fk-stack"}
	files := map[string][]byte{
		source.Path + "/overview.md": []byte("---\ntagline: Build the UI your designers drew.\nsummary: Build UI from designs.\nvideo:\n  file: media/demo.mp4\n  poster: media/poster.png\ngallery:\n  - file: media/one.png\n    alt: The first screen\n    caption: Start here.\n---\n\nBuild it.\n\n![The result](media/result.png) ![Remote](https://example.com/x.png)\n"),
	}
	page, ok, err := skillcatalog.SkillOverview(files, source)
	if err != nil || !ok {
		t.Fatalf("ok, err = %v, %v", ok, err)
	}
	media := source.Path + "/media/"
	if page.Path != source.Path+"/overview.md" || page.Tagline != "Build the UI your designers drew." || page.Summary != "Build UI from designs." || page.Cover != media+"poster.png" {
		t.Errorf("page = %+v", page)
	}
	if page.Video == nil || *page.Video != (skillcatalog.Video{File: media + "demo.mp4", Poster: media + "poster.png"}) {
		t.Errorf("video = %+v", page.Video)
	}
	if len(page.Gallery) != 1 || page.Gallery[0] != (skillcatalog.Image{File: media + "one.png", Alt: "The first screen", Caption: "Start here."}) {
		t.Errorf("gallery = %+v", page.Gallery)
	}
	if !slices.Equal(page.Images, []string{media + "result.png"}) || !strings.HasPrefix(strings.TrimSpace(string(page.Body)), "Build it.") {
		t.Errorf("images, body = %q, %q", page.Images, page.Body)
	}
	if _, ok, err := skillcatalog.FolderOverview(files, skillcatalog.StackSourcePath("fk-stack")); ok || err != nil {
		t.Errorf("a stack without a page: ok, err = %v, %v", ok, err)
	}
	files[skillcatalog.StackSourcePath("fk-stack")+"/overview.md"] = []byte("---\nsummary: No tagline.\n---\n\nPitch.\n")
	var validation *trailguide.ValidationError
	if _, _, err := skillcatalog.FolderOverview(files, skillcatalog.StackSourcePath("fk-stack")); !errors.As(err, &validation) || validation.Location != "skills/src/stacks/fk-stack/overview.md" {
		t.Errorf("err = %v, want a ValidationError at the stack's overview.md", err)
	}
}
