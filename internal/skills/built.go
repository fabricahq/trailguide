// Read the folder of built skills a library of library schema version 3 publishes: one folder per skill, directly
// in it, with no origin folders.

package skills

import (
	"maps"
	"slices"
	"strings"
)

// BuiltAttributes is the one file directly in a library's built skills folder, skills/dist/, besides its skill
// folders: the .gitattributes file that marks the folder as generated, so pull request diffs collapse it.
const BuiltAttributes = ".gitattributes"

// ReadBuilt returns the skills of a library's built skills folder, by ID, skills/<name>, from files, keyed by path
// relative to the folder, with executable, the paths of the executable ones, and directories, the paths of its
// folders, which can be nil when every folder holds a file. Each folder directly in it is a skill, whose Origin is
// empty. folder is the built folder's repository path, such as skills/dist, which locates the problems. It returns
// every problem, sorted by location, and no skills when there are any: a file directly in the folder other than
// BuiltAttributes, a folder whose name breaks the skill name grammar, and a folder without a SKILL.md.
func ReadBuilt[V any](files map[string]V, executable, directories []string, folder string) (map[string]Skill[V], []LayoutProblem) {
	problems := []LayoutProblem{}
	add := func(location, problem string) {
		problems = append(problems, LayoutProblem{Location: folder + "/" + location, Problem: problem})
	}
	withSkillFile, folders := map[string]bool{}, map[string]bool{}
	for _, file := range slices.Sorted(maps.Keys(files)) {
		name, inside, nested := strings.Cut(file, "/")
		switch {
		case !nested && file == BuiltAttributes:
		case !nested:
			add(file, "the built skills folder holds only a folder for each skill, which trailguide library build writes; run trailguide library build, or delete the file")
		default:
			folders[name] = true
			withSkillFile[name] = withSkillFile[name] || inside == File
		}
	}
	for _, directory := range directories {
		name, _, _ := strings.Cut(directory, "/")
		folders[name] = true
	}
	for _, name := range slices.Sorted(maps.Keys(folders)) {
		switch {
		case !ValidName(name):
			add(name, "a skill's folder name is its name, which uses 1 to 64 lowercase letters, digits, and hyphens, without a leading, trailing, or doubled hyphen; rename its source folder, then run trailguide library build")
		case !withSkillFile[name]:
			add(name, "missing SKILL.md; each folder in the built skills folder is a skill, which trailguide library build writes; run trailguide library build")
		}
	}
	if len(problems) > 0 {
		slices.SortFunc(problems, func(a, b LayoutProblem) int { return strings.Compare(a.Location, b.Location) })
		return nil, problems
	}
	result := map[string]Skill[V]{}
	for name := range folders {
		result[AuthoredID(name)] = Skill[V]{Name: name, Files: map[string]V{}, Executable: []string{}}
	}
	for file, value := range files {
		if name, inside, nested := strings.Cut(file, "/"); nested {
			result[AuthoredID(name)].Files[inside] = value
		}
	}
	for _, file := range slices.Sorted(slices.Values(executable)) {
		if name, inside, nested := strings.Cut(file, "/"); nested {
			skill := result[AuthoredID(name)]
			skill.Executable = append(skill.Executable, inside)
			result[AuthoredID(name)] = skill
		}
	}
	return result, nil
}
