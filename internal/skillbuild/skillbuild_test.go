// Check what library build ships for each skill in skills/src/, how it rewrites links, and what it rejects.

package skillbuild

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// tree returns a Tree of files, each a path relative to skills/src/ and its text, with executable listing the
// executable ones.
func tree(files map[string]string, executable ...string) Tree {
	result := Tree{Files: map[string][]byte{}, Executable: executable}
	for name, text := range files {
		result.Files[name] = []byte(text)
	}
	return result
}

func skillFile(name, body string) string {
	return "---\nname: " + name + "\ndescription: Does " + name + ".\n---\n\n" + body
}

func TestBuild_CopiesTheSharedFoldersASkillLinksAndRewritesTheLinks(t *testing.T) {
	library, problems := Build(tree(map[string]string{
		"stacks/fk-stack/README.md":                                   "# FK stack\n",
		"stacks/fk-stack/skills/fk-build-ui/SKILL.md":                 skillFile("fk-build-ui", "Use the [components](../../shared/components/) and [tokens](../../../../shared/brand/tokens.css).\nSee [render](scripts/render.ts) and the [reviewer](../fk-review-ui/SKILL.md).\n"),
		"stacks/fk-stack/skills/fk-build-ui/README.md":                "# Build UI\n\n![The dashboard](images/dashboard.png)\n",
		"stacks/fk-stack/skills/fk-build-ui/images/dashboard.png":     "png",
		"stacks/fk-stack/skills/fk-build-ui/scripts/render.ts":        "render",
		"stacks/fk-stack/skills/fk-review-ui/SKILL.md":                skillFile("fk-review-ui", "Check against [the checklist](references/checklist.md).\n"),
		"stacks/fk-stack/skills/fk-review-ui/references/checklist.md": "- [ ] Use [Button](../../../shared/components/Button.tsx)\n",
		"stacks/fk-stack/shared/components/Button.tsx":                "button",
		"stacks/fk-stack/shared/components/README.md":                 "Components follow the [tokens](../../../../shared/brand/tokens.css).\n",
		"shared/brand/tokens.css":                                     "tokens",
		"skills/show-me-your-work/SKILL.md":                           skillFile("show-me-your-work", "Log decisions.\n"),
		"skills/show-me-your-work/scripts/log.sh":                     "#!/bin/sh\n",
	}, "skills/show-me-your-work/scripts/log.sh"))
	if len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	if got := slices.Sorted(maps.Keys(library.Skills)); !slices.Equal(got, []string{"fk-build-ui", "fk-review-ui", "show-me-your-work"}) {
		t.Fatalf("skills = %v", got)
	}
	ui := library.Skills["fk-build-ui"]
	if got, want := slices.Sorted(maps.Keys(ui.Files)), []string{"SKILL.md", "components/Button.tsx", "components/README.md", "scripts/render.ts", "tokens.css"}; !slices.Equal(got, want) {
		t.Fatalf("fk-build-ui files = %v, want %v (README.md and the image only it links stay in src)", got, want)
	}
	skill := string(ui.Files["SKILL.md"])
	for _, want := range []string{"[components](components/)", "[tokens](tokens.css)", "[render](scripts/render.ts)", "[reviewer](../fk-review-ui/SKILL.md)"} {
		if !strings.Contains(skill, want) {
			t.Errorf("built SKILL.md lacks %s:\n%s", want, skill)
		}
	}
	if got := string(ui.Files["components/README.md"]); !strings.Contains(got, "[tokens](../tokens.css)") {
		t.Errorf("a copied Markdown file's link to another shared file points at its copy: %s", got)
	}
	if want := []string{"skills/src/shared/brand/tokens.css", "skills/src/stacks/fk-stack/shared/components"}; !slices.Equal(ui.Shared, want) {
		t.Errorf("Shared = %v, want %v", ui.Shared, want)
	}
	if ui.Source != (Source{Name: "fk-build-ui", Stack: "fk-stack", Folder: "stacks/fk-stack/skills/fk-build-ui"}) {
		t.Errorf("Source = %+v", ui.Source)
	}
	review := library.Skills["fk-review-ui"]
	if got := string(review.Files["references/checklist.md"]); !strings.Contains(got, "[Button](../Button.tsx)") {
		t.Errorf("a link to one shared file copies only that file: %s", got)
	}
	if _, ok := review.Files["Button.tsx"]; !ok {
		t.Errorf("fk-review-ui lacks Button.tsx: %v", slices.Sorted(maps.Keys(review.Files)))
	}
	if got := library.Skills["show-me-your-work"].Executable; !slices.Equal(got, []string{"scripts/log.sh"}) {
		t.Errorf("Executable = %v", got)
	}
	if got := string(library.Stacks["fk-stack"]); got != "# FK stack\n" {
		t.Errorf("stack README = %q", got)
	}
}

func TestBuild_ShipsAFileReadmeLinksWhenAShippedFileLinksItToo(t *testing.T) {
	library, problems := Build(tree(map[string]string{
		"skills/a/SKILL.md":          skillFile("a", "Read [the guide](guide.md).\n"),
		"skills/a/README.md":         "[Guide](guide.md) and ![shot](shot.png)\n",
		"skills/a/guide.md":          "See ![the diagram](diagram.png).\n",
		"skills/a/diagram.png":       "png",
		"skills/a/shot.png":          "png",
		"skills/a/notes/unlinked.md": "Ships, since nothing says otherwise.\n",
	}))
	if len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	if got, want := slices.Sorted(maps.Keys(library.Skills["a"].Files)), []string{"SKILL.md", "diagram.png", "guide.md", "notes/unlinked.md"}; !slices.Equal(got, want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
}

func TestBuild_ShipsSkillMDAndWhatItLinksWhenReadmeLinksThem(t *testing.T) {
	library, problems := Build(tree(map[string]string{
		"skills/a/SKILL.md":  skillFile("a", "Follow [the steps](steps.md).\n"),
		"skills/a/README.md": "Start with [the skill](SKILL.md) and [its steps](steps.md).\n",
		"skills/a/steps.md":  "1. Do it.\n",
	}))
	if len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	if got, want := slices.Sorted(maps.Keys(library.Skills["a"].Files)), []string{"SKILL.md", "steps.md"}; !slices.Equal(got, want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
}

func TestBuild_RejectsLinksABuiltSkillCantKeep(t *testing.T) {
	for _, test := range []struct {
		name, link, want string
	}{
		{"another stack's shared folder", "../../../other/shared/x.md", "in the shared/ folder of stack other, which only that stack's skills can use"},
		{"a file outside skills/src", "../../../../../../rules/techs/go/errors.md", "leaves skills/src/ for rules/techs/go/errors.md"},
		{"a missing file", "missing.md", "names skills/src/stacks/fk/skills/a/missing.md, which doesn't exist"},
		{"a stack's README", "../../README.md", "leaves the skill's folder for skills/src/stacks/fk/README.md"},
		{"its own README", "README.md", "names the skill's README.md, which stays in skills/src/"},
		{"another skill's folder", "../../../other/skills/b/", "names the folder of skill b, which library check can't follow; link its SKILL.md instead"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, problems := Build(tree(map[string]string{
				"stacks/fk/README.md":            "# FK\n",
				"stacks/fk/skills/a/SKILL.md":    skillFile("a", "See [it]("+test.link+").\n"),
				"stacks/fk/skills/a/README.md":   "# A\n",
				"stacks/other/shared/x.md":       "x\n",
				"stacks/other/skills/b/SKILL.md": skillFile("b", "b\n"),
			}))
			if len(problems) != 1 || problems[0].Location != "skills/src/stacks/fk/skills/a/SKILL.md" || !strings.Contains(problems[0].Problem, test.want) {
				t.Fatalf("problems = %+v, want one at a's SKILL.md containing %q", problems, test.want)
			}
		})
	}
}

func TestBuild_RejectsASharedCopyWhoseNameCollides(t *testing.T) {
	_, problems := Build(tree(map[string]string{
		"stacks/fk/skills/a/SKILL.md":        skillFile("a", "Use [these](../../shared/components/) and [those](../../../../shared/components/).\n"),
		"stacks/fk/skills/a/scripts/x.sh":    "x",
		"stacks/fk/skills/b/SKILL.md":        skillFile("b", "Use [scripts](../../shared/scripts/).\n"),
		"stacks/fk/skills/b/scripts/run.sh":  "run",
		"stacks/fk/shared/components/a.tsx":  "a",
		"stacks/fk/shared/scripts/helper.sh": "helper",
		"shared/components/b.tsx":            "b",
	}))
	if len(problems) != 2 {
		t.Fatalf("problems = %+v, want two", problems)
	}
	if !strings.Contains(problems[0].Problem, "copies in both skills/src/shared/components and skills/src/stacks/fk/shared/components") || problems[0].Location != "skills/src/stacks/fk/skills/a" {
		t.Errorf("first problem = %+v", problems[0])
	}
	if !strings.Contains(problems[1].Problem, "but the skill already has scripts") || problems[1].Location != "skills/src/stacks/fk/skills/b" {
		t.Errorf("second problem = %+v", problems[1])
	}
}

func TestSources_ReportsWhatSkillsSrcDoesntDefine(t *testing.T) {
	_, _, problems := Sources(tree(map[string]string{
		"notes.md":                       "stray",
		"stacks/fk/skill/a/SKILL.md":     skillFile("a", ""),
		"stacks/fk/skills/b/notes.md":    "no SKILL.md",
		"stacks/fk/skills/stray.md":      "stray",
		"skills/c/SKILL.md":              skillFile("c", ""),
		"stacks/other/skills/c/SKILL.md": skillFile("c", ""),
		"skills/Bad_Name/SKILL.md":       skillFile("bad", ""),
		"shared/anything/at/all.md":      "fine",
	}))
	got := []string{}
	for _, problem := range problems {
		got = append(got, problem.Location)
	}
	want := []string{"skills/src/notes.md", "skills/src/skills/Bad_Name", "skills/src/stacks/fk/skill", "skills/src/stacks/fk/skills/b", "skills/src/stacks/fk/skills/stray.md", "skills/src/stacks/other/skills/c"}
	if !slices.Equal(got, want) {
		t.Fatalf("locations = %v, want %v\n%+v", got, want, problems)
	}
	if !strings.Contains(problems[2].Problem, "stack fk holds only README.md, overview.md, media/, skills/, and shared/") {
		t.Errorf("a typo in a stack names the stack: %+v", problems[2])
	}
	if !strings.Contains(problems[5].Problem, "already a skill named c at skills/src/skills/c") {
		t.Errorf("duplicate names: %+v", problems[5])
	}
}

func TestReadmeProblems_RequiresAltTextAndSmallImagesInTheSkillsFolder(t *testing.T) {
	problems := ReadmeProblems(tree(map[string]string{
		"skills/a/SKILL.md":       skillFile("a", "A.\n"),
		"skills/a/README.md":      "# A\n\n![The dashboard](images/ok.png)\n![](images/ok.png)\n![Big](images/big.png)\n![Gone](images/gone.png)\n![Elsewhere](../b/shot.png)\n![Remote](https://example.com/x.png)\n![](https://example.com/y.png)\n",
		"skills/a/images/ok.png":  "png",
		"skills/a/images/big.png": strings.Repeat("x", MaxReadmeImageBytes+1),
		"skills/b/SKILL.md":       skillFile("b", "B.\n"),
		"skills/b/shot.png":       "png",
		"skills/c/SKILL.md":       skillFile("c", "No README.\n"),
	}))
	got := []string{}
	for _, problem := range problems {
		if problem.Location != "skills/src/skills/a/README.md" {
			t.Errorf("problem at %s: %s", problem.Location, problem.Problem)
		}
		got = append(got, problem.Problem)
	}
	for _, want := range []string{
		"the image images/ok.png has no alt text",
		"the image https://example.com/y.png has no alt text",
		"the image images/big.png is larger than 2 MB",
		"the image images/gone.png names skills/src/skills/a/images/gone.png, which doesn't exist",
		"the image ../b/shot.png is outside the skill's folder; keep the images its README.md shows in skills/src/skills/a/",
	} {
		if !slices.ContainsFunc(got, func(problem string) bool { return strings.HasPrefix(problem, want) }) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if len(got) != 5 {
		t.Errorf("problems = %q, want 5", got)
	}
}

func TestReadmeProblems_RejectsHTMLImagesOutsideCode(t *testing.T) {
	problems := ReadmeProblems(tree(map[string]string{
		"skills/a/SKILL.md":  skillFile("a", "A.\n"),
		"skills/a/README.md": "# A\n\n<IMG src=\"shot.png\" alt=\"Shot\">\n",
		"skills/a/shot.png":  "png",
		"skills/b/SKILL.md":  skillFile("b", "B.\n"),
		"skills/b/README.md": "# B\n\nWrite `<img src=x>` as Markdown.\n\n```html\n<img src=\"x.png\">\n```\n",
	}))
	if len(problems) != 1 || problems[0].Location != "skills/src/skills/a/README.md" || !strings.HasPrefix(problems[0].Problem, "an HTML <img> tag") {
		t.Fatalf("problems = %+v", problems)
	}
}
