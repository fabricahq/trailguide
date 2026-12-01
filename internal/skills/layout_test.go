// Test that a skills/ folder's layout finds each skill in its origin folder and reports each skill in the wrong place.

package skills_test

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/fabricahq/trailguide/internal/skills"
)

func TestDiscoverLayoutReadsOriginFoldersAndTheFlatLayout(t *testing.T) {
	tests := map[string]struct {
		files []string
		want  skills.Layout
	}{
		"origin folders": {
			[]string{"README.md", "acme/fix/SKILL.md", "acme/fix/scripts/run.sh", "pstack/show/SKILL.md"},
			skills.Layout{"fix": "acme", "show": "pstack"},
		},
		"library schema version 1": {[]string{"fix/SKILL.md", "fix/references/SKILL.md"}, skills.Layout{"fix": ""}},
		"a name two origins share": {[]string{"zeta/fix/SKILL.md", "acme/fix/SKILL.md"}, skills.Layout{"fix": "acme"}},
		"invalid names":            {[]string{"Acme/fix/SKILL.md", "acme/Fix/SKILL.md", "acme/notes/README.md"}, skills.Layout{}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			layout := skills.DiscoverLayout(test.files)
			if !reflect.DeepEqual(layout, test.want) {
				t.Fatalf("got %v; want %v", layout, test.want)
			}
			for skill := range layout {
				if got, inside, ok := layout.Split(layout.Path(skill, "SKILL.md")); !ok || got != skill || inside != "SKILL.md" {
					t.Fatalf("split %s = %s, %s, %v", layout.Path(skill, "SKILL.md"), got, inside, ok)
				}
			}
		})
	}
}

func TestLayoutProblemsNamesTheFolderEachSkillBelongsIn(t *testing.T) {
	origins := skills.Origins{Own: "acme", Forks: map[string]string{"show": "pstack"}}
	tests := map[string]struct {
		files, directories []string
		want               []skills.LayoutProblem
	}{
		"a valid layout": {[]string{"README.md", "acme/fix/SKILL.md", "pstack/show/SKILL.md"}, nil, []skills.LayoutProblem{}},
		"a file directly in skills/": {[]string{"notes.md"}, nil, []skills.LayoutProblem{
			{"skills/notes.md", "skills/ holds a folder for each origin, each holding skill folders, and its README.md; move this file into a skill's folder", ""},
		}},
		"a skill directly in skills/": {[]string{"fix/SKILL.md", "show/SKILL.md"}, nil, []skills.LayoutProblem{
			{"skills/fix", "a skill's folder sits in the folder for its origin, so move it to skills/acme/fix/", "skills/acme/fix"},
			{"skills/show", "a skill's folder sits in the folder for its origin, so move it to skills/pstack/show/", "skills/pstack/show"},
		}},
		"a skill directly in skills/ with bundled files": {[]string{"fix/SKILL.md", "fix/README.md", "fix/references/steps.md", "show/SKILL.md"}, []string{"fix/references"}, []skills.LayoutProblem{
			{"skills/fix", "a skill's folder sits in the folder for its origin, so move it to skills/acme/fix/", "skills/acme/fix"},
			{"skills/show", "a skill's folder sits in the folder for its origin, so move it to skills/pstack/show/", "skills/pstack/show"},
		}},
		"a skill directly in skills/ whose origin folder already has its name": {[]string{"fix/SKILL.md", "fix/README.md", "acme/fix/SKILL.md"}, nil, []skills.LayoutProblem{
			{"skills/fix", "skills/acme/fix/ already holds a skill named fix, and a skill's name is its ID, so this folder can't move there; keep one of the two, with any edits you want from the other, and delete the other", ""},
		}},
		"a skill directly in skills/ with its origin folder's name": {[]string{"acme/SKILL.md"}, nil, []skills.LayoutProblem{
			{"skills/acme", "a skill's folder sits in the folder for its origin, skills/acme/, which has this skill's name, so it can't move there directly: move it out of skills/ first, then to skills/acme/acme/, before moving any other skill into skills/acme/", ""},
		}},
		"a file directly in an origin folder": {[]string{"acme/notes.md"}, nil, []skills.LayoutProblem{
			{"skills/acme/notes.md", "an origin folder holds only skill folders; move this file into a skill's folder", ""},
		}},
		"an unknown origin": {[]string{"other/fix/SKILL.md"}, nil, []skills.LayoutProblem{
			{"skills/other", "an origin folder is named for the repository's own skills, acme, or for a source a fork comes from; move its skills to the folder for their origin", ""},
		}},
		"an invalid or incomplete skill folder": {[]string{"acme/Fix/SKILL.md", "acme/tidy/notes.md"}, []string{"acme/empty"}, []skills.LayoutProblem{
			{"skills/acme/Fix", "a skill's folder name is its name, which uses 1 to 64 lowercase letters, digits, and hyphens, without a leading, trailing, or doubled hyphen; rename the folder", ""},
			{"skills/acme/empty", "missing SKILL.md; each folder in an origin folder is a skill, so add its SKILL.md or move the folder out of skills/", ""},
			{"skills/acme/tidy", "missing SKILL.md; each folder in an origin folder is a skill, so add its SKILL.md or move the folder out of skills/", ""},
		}},
		"a skill in the wrong origin": {[]string{"acme/show/SKILL.md", "pstack/fix/SKILL.md"}, nil, []skills.LayoutProblem{
			{"skills/acme/show", "this skill forks a skill of the source pstack, so it sits in that source's folder; move it to skills/pstack/show/", ""},
			{"skills/pstack/fix", "this skill forks no skill of the source pstack, so it's one of the repository's own skills; move it to skills/acme/fix/, or record the fork in sources.pstack.skills.forks", ""},
		}},
		"two skills with one name": {[]string{"acme/show/SKILL.md", "pstack/show/SKILL.md"}, nil, []skills.LayoutProblem{
			{"skills/acme/show", "this skill forks a skill of the source pstack, so it sits in that source's folder; move it to skills/pstack/show/", ""},
			{"skills/pstack/show", "skills/acme/show is also a skill named show, and a skill's name is its ID, skills/show; rename one of them", ""},
		}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			if got := skills.LayoutProblems(test.files, test.directories, origins); !reflect.DeepEqual(got, test.want) {
				t.Fatalf("got %+v\nwant %+v", got, test.want)
			}
		})
	}
}

// TestLayoutProblemsInAProjectsFlatSkillsFolder checks a skills/ folder without origin folders, as a project keeps
// it: a skill in an origin folder, as Trail Guide 0.9 kept them, has a move to skills/<name>/, and a problem
// a move can't fix has none.
func TestLayoutProblemsInAProjectsFlatSkillsFolder(t *testing.T) {
	flat := skills.Origins{Own: skills.LocalOrigin, Flat: true}
	tests := map[string]struct {
		files, directories []string
		want               []skills.LayoutProblem
	}{
		"the flat layout": {[]string{"README.md", "fix/SKILL.md", "fix/scripts/run.sh", "show/SKILL.md"}, nil, []skills.LayoutProblem{}},
		"skills in origin folders": {[]string{"local/fix/SKILL.md", "local/fix/scripts/run.sh", "pstack/show/SKILL.md"}, nil, []skills.LayoutProblem{
			{"skills/local/fix", "Trail Guide 0.9 kept skills in a folder for their origin; this one moves to skills/fix/", "skills/fix"},
			{"skills/pstack/show", "Trail Guide 0.9 kept skills in a folder for their origin; this one moves to skills/show/", "skills/show"},
		}},
		"a skill in an origin folder with the name of one directly in skills/": {[]string{"fix/SKILL.md", "local/fix/SKILL.md"}, nil, []skills.LayoutProblem{
			{"skills/local/fix", "skills/fix is also a skill named fix, and a skill's name is its ID; keep one of the two, with any edits you want from the other, and delete the other", ""},
		}},
		"two origin folders with a skill of one name": {[]string{"local/fix/SKILL.md", "pstack/fix/SKILL.md"}, nil, []skills.LayoutProblem{
			{"skills/local/fix", "Trail Guide 0.9 kept skills in a folder for their origin; this one moves to skills/fix/", "skills/fix"},
			{"skills/pstack/fix", "skills/local/fix is also a skill named fix, and a skill's name is its ID; keep one of the two, with any edits you want from the other, and delete the other", ""},
		}},
		"a skill inside another skill's folder": {[]string{"fix/SKILL.md", "fix/references/steps.md", "fix/child/SKILL.md"}, nil, []skills.LayoutProblem{
			{"skills/fix/child", "a skill folder can't hold another skill's SKILL.md, which would install as part of fix; move this folder out of the skill, or rename its SKILL.md", ""},
		}},
		"an empty folder, which Git doesn't keep": {nil, []string{"empty", "local"}, []skills.LayoutProblem{}},
		"a non-skill folder in an origin folder, and a skill inside a moved skill": {[]string{"local/fix/SKILL.md", "local/fix/child/SKILL.md", "local/notes/todo.md", "local/assets/logo.png"}, []string{"local/empty"}, []skills.LayoutProblem{
			{"skills/local/assets", "Trail Guide 0.9 kept skills in a folder for their origin, which holds only skill folders, and this folder has no SKILL.md; add its SKILL.md, or move it into a skill's folder or out of skills/", ""},
			{"skills/local/fix", "Trail Guide 0.9 kept skills in a folder for their origin; this one moves to skills/fix/", "skills/fix"},
			{"skills/local/fix/child", "a skill folder can't hold another skill's SKILL.md, which would install as part of fix; move this folder out of the skill, or rename its SKILL.md", ""},
			{"skills/local/notes", "Trail Guide 0.9 kept skills in a folder for their origin, which holds only skill folders, and this folder has no SKILL.md; add its SKILL.md, or move it into a skill's folder or out of skills/", ""},
		}},
		"a file directly in skills/ and a folder without SKILL.md": {[]string{"notes.md", "empty/notes.md"}, nil, []skills.LayoutProblem{
			{"skills/empty", "missing SKILL.md; each folder in skills/ is a skill, so add its SKILL.md or move the folder out of skills/", ""},
			{"skills/notes.md", "skills/ holds a folder for each skill, and its README.md; move this file into a skill's folder", ""},
		}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			if got := skills.LayoutProblems(test.files, test.directories, flat); !reflect.DeepEqual(got, test.want) {
				t.Fatalf("got %+v\nwant %+v", got, test.want)
			}
		})
	}
}

func TestSplitFolderTakesASourceNameAndASkillName(t *testing.T) {
	for folder, want := range map[string]bool{
		"pstack/show-me-your-work": true,
		"team--tools/hello":        true,
		"team/hello--there":        false,
		"Team/hello":               false,
		"team-/hello":              true,
		"hello":                    false,
		"team/hello/nested":        false,
	} {
		if _, _, ok := skills.SplitFolder(folder); ok != want {
			t.Errorf("SplitFolder(%q) reports %v; want %v", folder, ok, want)
		}
	}
}

func TestReadReturnsEachSkillWithItsOriginOrEveryProblem(t *testing.T) {
	origins := skills.Origins{Own: "acme", Forks: map[string]string{"show": "team--tools"}}
	files := map[string]string{"README.md": "guide", "acme/fix/SKILL.md": "fix", "acme/fix/scripts/run.sh": "run", "team--tools/show/SKILL.md": "show"}
	found, problems := skills.Read(files, []string{"acme/fix/scripts/run.sh"}, nil, origins)
	want := map[string]skills.Skill[string]{
		"skills/fix":  {Name: "fix", Origin: "acme", Files: map[string]string{"SKILL.md": "fix", "scripts/run.sh": "run"}, Executable: []string{"scripts/run.sh"}},
		"skills/show": {Name: "show", Origin: "team--tools", Files: map[string]string{"SKILL.md": "show"}, Executable: []string{}},
	}
	if len(problems) != 0 || !reflect.DeepEqual(found, want) {
		t.Fatalf("got %+v, %+v; want %+v", found, problems, want)
	}
	if folder := found["skills/show"].Folder(); folder != "team--tools/show" || found["skills/show"].ID() != "skills/show" {
		t.Fatalf("folder %s, ID %s", folder, found["skills/show"].ID())
	}
	// A second skill named fix, in an origin folder origins don't name: DiscoverLayout would keep one of them, but
	// Read keeps no skill and reports the folder.
	files["aaa/fix/SKILL.md"] = "other fix"
	found, problems = skills.Read(files, nil, nil, origins)
	if found != nil || len(problems) != 1 || problems[0].Location != "skills/aaa" {
		t.Fatalf("got %+v, %+v; want the unknown origin", found, problems)
	}
	if layout := skills.DiscoverLayout(slices.Collect(maps.Keys(files))); layout["fix"] != "aaa" {
		t.Fatalf("DiscoverLayout placed fix in %q; the test expects it to pick aaa", layout["fix"])
	}
}
