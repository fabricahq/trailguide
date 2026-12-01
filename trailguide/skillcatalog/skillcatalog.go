// Package skillcatalog reads what a catalog shows for each skill a library publishes, such as Skillmart's skill page:
// where the skill's built and source folders are in the library's repository, the README.md that is its page and
// the images it shows, where a forked skill came from, the commands that install it, and the files of a copy people
// can install by hand.
//
// It covers libraries of library schema version 3 and later, which keep each skill's source in skills/src/ and
// publish the skill built from it in skills/dist/<name>/. Like the trailguide package, it parses bytes the caller
// has already read, such as the files of a library release's commit from Git, and does no Git, filesystem, or network
// access. Invalid input fails with a *trailguide.ValidationError. This is a public API that follows Trail Guide's own
// version, and may change before Trail Guide 1.0.0.
package skillcatalog

import (
	"errors"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/fabricahq/trailguide/internal/errs"
	"github.com/fabricahq/trailguide/internal/librarytree"
	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/fabricahq/trailguide/internal/skillbuild"
	"github.com/fabricahq/trailguide/internal/skills"
	"github.com/fabricahq/trailguide/trailguide"
)

// SourceFolder is the repository path of a library's skill sources, and BuiltFolder of the skills it publishes,
// which trailguide library build writes from them.
const (
	SourceFolder = skillbuild.SourceFolder
	BuiltFolder  = skillbuild.BuiltFolder
)

// SkillBuiltPath returns the repository path of the folder of the skill named name that a library publishes, such as
// skills/dist/fix-bug: the folder projects install.
func SkillBuiltPath(name string) string { return BuiltFolder + "/" + name }

// Source is where a skill's source is in its library's repository: Path, its folder, such as
// skills/src/skills/fix-bug or skills/src/stacks/fk-stack/skills/fk-build-ui, and Stack, the stack it belongs to, or
// empty for a standalone skill.
type Source struct {
	Path, Stack string
}

// SkillSourcePath returns where the source of the skill named name is, given paths, the repository paths of the
// files of a library's commit, such as its git ls-tree listing. It reports false when no skill of that name has a
// SKILL.md in skills/src/. A stack makes the folder depend on the tree, so it takes the paths.
func SkillSourcePath(paths []string, name string) (Source, bool) {
	standalone := SourceFolder + "/" + skillbuild.SkillsFolder + "/" + name
	stacks := SourceFolder + "/" + skillbuild.StacksFolder + "/"
	suffix := "/" + skillbuild.SkillsFolder + "/" + name + "/" + skills.File
	found := Source{}
	for _, file := range paths {
		if file == standalone+"/"+skills.File {
			return Source{Path: standalone}, true
		}
		stack, rest, ok := strings.Cut(strings.TrimPrefix(file, stacks), "/")
		if ok && strings.HasPrefix(file, stacks) && "/"+rest == suffix && found.Path == "" {
			found = Source{Path: stacks + stack + "/" + skillbuild.SkillsFolder + "/" + name, Stack: stack}
		}
	}
	return found, found.Path != ""
}

// Readme is a skill's README.md, its page for people: Path, its repository path, Text, its bytes, and Images, the
// sorted repository paths of the images in the skill's folder that it shows. Images on the web, such as an https
// URL, aren't listed; a page shows them as they are.
type Readme struct {
	Path   string
	Text   []byte
	Images []string
}

// SkillReadme returns the README.md of the skill whose source is at source, from files, the files of the library's
// commit by repository path, which must hold at least that README.md. It reports false when the skill has no
// README.md. It lists only the images that are in the skill's folder; trailguide library check fails a library whose
// README.md shows any other local image, or one without alt text or over 2 MB.
func SkillReadme(files map[string][]byte, source Source) (Readme, bool) {
	name := source.Path + "/" + skillbuild.Readme
	text, ok := files[name]
	if !ok {
		return Readme{}, false
	}
	readme := Readme{Path: name, Text: text, Images: []string{}}
	body := string(text)
	for _, image := range rules.MarkdownImages(body[rules.MarkdownBodyStart(body):]) {
		target, _, local, err := rules.RelativeTarget(image.Destination, name)
		if err == nil && local && strings.HasPrefix(target, source.Path+"/") && !slices.Contains(readme.Images, target) {
			readme.Images = append(readme.Images, target)
		}
	}
	slices.Sort(readme.Images)
	return readme, true
}

// Fork is where a skill a library forked came from: Source, the name of the source in the library's manifest,
// Repository, its repository as written, Path, the folder of that repository the source takes, or empty for the
// whole repository, ID, the forked skill's ID in the source, which starts from Path, such as skills/tdd, BasedOn,
// the commit the fork was copied from, or empty when the manifest records none, and Reason, why the library
// publishes its own version.
type Fork struct {
	Source, Repository, Path, ID, BasedOn, Reason string
}

// Forks returns, by name, where each skill the library forked came from, as manifest, the library's manifest,
// records it: in library schema version 3, its .trailguide/library.yaml, whose skills.forks names each fork's
// source, and in version 2, its .trailguide/config.yaml, whose sources' skills.forks do. It reads library.yaml as
// trailguide.ParseLibraryFile does, ignoring fields it doesn't know, and fails when the manifest is invalid.
func Forks(manifest []byte) (map[string]Fork, error) {
	if librarytree.ManifestName(manifest) == librarytree.LibraryFile {
		library, err := trailguide.ParseLibraryFile(manifest, librarytree.RepositoryPath(librarytree.LibraryFile))
		if err != nil {
			return nil, err
		}
		forks := map[string]Fork{}
		for id, fork := range library.Forks {
			source, skill, _ := strings.Cut(fork.From, ":")
			forks[strings.TrimPrefix(id, skills.Directory+"/")] = Fork{Source: source, Repository: library.Curated[source].Repository, Path: library.Curated[source].Path, ID: skill, BasedOn: fork.BasedOn, Reason: fork.Reason}
		}
		return forks, nil
	}
	configuration, err := rules.ParseLibraryConfiguration(manifest)
	if err != nil {
		return nil, translate(err)
	}
	forks := map[string]Fork{}
	for _, source := range configuration.Sources {
		for _, id := range slices.Sorted(maps.Keys(source.SkillForks)) {
			fork := source.SkillForks[id]
			entry := Fork{Source: source.Name, Repository: source.Repository, ID: id, Reason: fork.Reason}
			if !fork.BasedOn.IsZero() {
				entry.BasedOn = fork.BasedOn.String()
			}
			forks[strings.TrimPrefix(fork.As, skills.Directory+"/")] = entry
		}
	}
	return forks, nil
}

// InstallCommands returns the shell commands that add the skill with ID id, such as skills/fix-bug, from the library
// at repository to a project as a source named source, following its newest library release, then install it. They
// suit a project that trailguide project init set up and that has no source named source yet; a project that
// already takes the library adds id to that source's skills.include in .trailguide/config.yaml and runs
// trailguide project sync instead.
func InstallCommands(source, repository, id string) []string {
	return []string{
		"trailguide project add source " + shellWord(source) + " --repository " + shellWord(repository) + " --ref latest-release --skills " + shellWord(id) + " --non-interactive",
		"trailguide project sync",
	}
}

// shellWord returns word quoted for a POSIX shell when it holds anything but letters, digits, and -_./:@+=,.
func shellWord(word string) string {
	if word != "" && !strings.ContainsFunc(word, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:@+=,", r))
	}) {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'"'"'`) + "'"
}

// StandaloneRulesFolder is the folder of a by-hand copy of a skill that holds the rules it cites.
const StandaloneRulesFolder = "rules"

// StandaloneSkill returns the files of a copy of a skill that people can install by hand, without Trail Guide, by
// path in the skill's folder: built, the files of its built folder by path in it, with each rule in cited, the rules
// it cites by ID, such as techs/go/errors, and their Markdown, added at rules/<ID>.md, and a section at the end of
// its SKILL.md that names them. A skill that cites no rules is returned unchanged. It fails when built has no
// SKILL.md, already has a file where a rule would go, or cited has an ID that isn't a rule ID.
func StandaloneSkill(built map[string][]byte, cited map[string][]byte) (map[string][]byte, error) {
	skill, ok := built[skills.File]
	if !ok {
		return nil, &trailguide.ValidationError{Location: skills.File, Problem: "the built skill has no SKILL.md"}
	}
	files := maps.Clone(built)
	if len(cited) == 0 {
		return files, nil
	}
	section := "\n\n## Rules this skill applies\n\nThis copy includes the rules this skill cites. Read each one before the step that applies it:\n\n"
	for _, id := range slices.Sorted(maps.Keys(cited)) {
		if err := librarytree.ValidateRuleID(id, "rules"); err != nil {
			return nil, translate(err)
		}
		name := path.Join(StandaloneRulesFolder, id+".md")
		if _, taken := files[name]; taken {
			return nil, &trailguide.ValidationError{Location: name, Problem: "the built skill already has a file where the rule " + id + " goes"}
		}
		files[name] = cited[id]
		section += "- [" + id + "](" + name + ")\n"
	}
	files[skills.File] = append([]byte(strings.TrimRight(string(skill), "\n")), section...)
	return files, nil
}

func translate(err error) error {
	var validation errs.ValidationError
	if errors.As(err, &validation) {
		return &trailguide.ValidationError{Location: validation.ValidationLocation(), Problem: validation.ValidationProblem()}
	}
	return err
}
