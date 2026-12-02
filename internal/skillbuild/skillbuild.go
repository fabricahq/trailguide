// Package skillbuild builds the skills a library of library schema version 3 publishes. Authors edit skill sources
// in skills/src/, and Build turns them into built skills, one folder each, which a library writes to skills/dist/.
// A built skill works on its own: its source folder without README.md, the files only README.md links to,
// overview.md, and media/, plus a copy of each shared file or folder its Markdown links to, with those links
// rewritten. There's no build file: the links in a skill's Markdown are its declaration, so check can rebuild without
// running anyone's code.
package skillbuild

import (
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/fabricahq/trailguide/internal/skillrefs"
	"github.com/fabricahq/trailguide/internal/skills"
)

const (
	// SourceFolder is the repository path of a library's skill sources.
	SourceFolder = "skills/src"
	// BuiltFolder is the repository path of a library's built skills.
	BuiltFolder = "skills/dist"
	// Index is the repository path of the generated index of a library's skills.
	Index = "skills/README.md"
	// Readme is the file of a skill's source folder that people read on GitHub, which Skillmart shows as its README
	// tab. It never ships in the built skill; a stack's README.md describes the stack.
	Readme = "README.md"
	// OverviewFile is the file of a skill's or stack's source folder that holds its overview page: a short page for
	// people deciding whether to use it, which catalogs such as Skillmart show as its Overview tab. MediaFolder holds
	// the images and video the page and README.md show. Both names are reserved in every skill folder, and neither
	// ever ships in a built skill.
	OverviewFile = "overview.md"
	MediaFolder  = "media"
	// SkillsFolder, StacksFolder, and SharedFolder are the three folders of skills/src/: standalone skills, one
	// folder per stack, and material every skill of the library may link to. A stack holds SkillsFolder,
	// SharedFolder, its Readme, its OverviewFile, and its MediaFolder.
	SkillsFolder = "skills"
	StacksFolder = "stacks"
	SharedFolder = "shared"
)

// Tree is the content of skills/src/: Files, by path relative to it, Executable, the sorted paths of the executable
// ones, and Directories, the paths of every folder in it, which can leave out folders that hold a file.
type Tree struct {
	Files       map[string][]byte
	Executable  []string
	Directories []string
}

// Source is where one skill's source is: Folder, its path relative to skills/src/, such as skills/fix-bug or
// stacks/fk-stack/skills/fk-build-ui, and Stack, the stack it's in, or empty for a standalone skill.
type Source struct {
	Name, Stack, Folder string
}

// Path returns the repository path of the source's folder, such as skills/src/skills/fix-bug.
func (s Source) Path() string { return SourceFolder + "/" + s.Folder }

// Problem is one problem Build finds, at Location, a repository path.
type Problem struct {
	Location, Problem string
}

// Skill is one built skill: where its Source is, its Files, by path in its built folder, the sorted paths of its
// Executable files, and Shared, the sorted repository paths of the shared files and folders its build copied in.
type Skill struct {
	Source     Source
	Files      map[string][]byte
	Executable []string
	Shared     []string
}

// Library is what Build makes of skills/src/: each built skill by name, and the README.md of each stack by name, or
// nil for a stack without one.
type Library struct {
	Skills map[string]Skill
	Stacks map[string][]byte
}

// Build builds every skill in tree. It returns every problem, sorted by location, and an empty Library when there
// are any: a file or folder skills/src/ or a stack doesn't define, a skill or stack name that breaks the skill name
// grammar, a skill folder without a SKILL.md, two skills with one name, and, in a shipped Markdown file, a link that
// can't be read, one to a file or folder that doesn't exist or doesn't ship, one that leaves the skill's folder for
// anything but a shared folder the skill may use or another skill, and a shared file or folder whose name collides
// with another in the built skill.
func Build(tree Tree) (Library, []Problem) {
	sources, stacks, problems := Sources(tree)
	if len(problems) > 0 {
		return Library{Skills: map[string]Skill{}, Stacks: map[string][]byte{}}, problems
	}
	b := builder{tree: tree, sources: sources, executable: map[string]bool{}, folders: map[string]bool{}}
	for _, name := range tree.Executable {
		b.executable[name] = true
	}
	for name := range tree.Files {
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			b.folders[parent] = true
		}
	}
	for _, directory := range tree.Directories {
		b.folders[directory] = true
	}
	library := Library{Skills: map[string]Skill{}, Stacks: stacks}
	for _, name := range slices.Sorted(maps.Keys(sources)) {
		skill, found := b.build(sources[name])
		problems = append(problems, found...)
		library.Skills[name] = skill
	}
	if len(problems) > 0 {
		sortProblems(problems)
		return Library{Skills: map[string]Skill{}, Stacks: map[string][]byte{}}, problems
	}
	return library, nil
}

// Sources returns where each skill in tree has its source, by name, and the README.md of each stack, by name, or nil
// for a stack without one, with every problem with the folders' layout, sorted by location. With problems, the
// sources are still every skill folder it found, the first of two with one name, so a caller can tell which names
// are taken.
func Sources(tree Tree) (map[string]Source, map[string][]byte, []Problem) {
	var problems []Problem
	add := func(location, problem string) {
		problems = append(problems, Problem{Location: SourceFolder + "/" + location, Problem: problem})
	}
	sources, stacks, withSkillFile := map[string]Source{}, map[string][]byte{}, map[string]bool{}
	reported := map[string]bool{}
	visit := func(entry string, file bool) {
		parts := strings.Split(entry, "/")
		var folder, stack string
		switch parts[0] {
		case SharedFolder:
			return
		case SkillsFolder:
			if len(parts) == 1 {
				return
			}
			if len(parts) == 2 && file {
				add(entry, "skills/src/skills/ holds only a folder for each standalone skill; move the file into a skill's folder, or into skills/src/shared/")
				return
			}
			folder = path.Join(parts[:2]...)
		case StacksFolder:
			if len(parts) == 1 {
				return
			}
			stack = parts[1]
			if len(parts) == 2 {
				if file {
					add(entry, "skills/src/stacks/ holds only a folder for each stack; move the file into a stack's folder")
				} else if _, ok := stacks[stack]; !ok {
					stacks[stack] = nil
				}
				return
			}
			if _, ok := stacks[stack]; !ok {
				stacks[stack] = nil
			}
			switch {
			case parts[2] == Readme && len(parts) == 3 && file:
				stacks[stack] = tree.Files[entry]
				return
			case parts[2] == OverviewFile && len(parts) == 3 && file, parts[2] == MediaFolder:
				return
			case parts[2] == SharedFolder:
				return
			case parts[2] == SkillsFolder && len(parts) == 3:
				return
			case parts[2] == SkillsFolder && len(parts) == 4 && file:
				add(entry, "the skills/ folder of stack "+stack+" holds only a folder for each of its skills; move the file into a skill's folder, or into the stack's shared/ folder")
				return
			case parts[2] == SkillsFolder:
				folder = path.Join(parts[:4]...)
			default:
				location := path.Join(parts[:3]...)
				if !reported[location] {
					reported[location] = true
					add(location, "stack "+stack+" holds only README.md, overview.md, media/, skills/, and shared/; move it into one of them, or delete it")
				}
				return
			}
		default:
			if !reported[parts[0]] {
				reported[parts[0]] = true
				add(parts[0], "skills/src/ holds only skills/, stacks/, and shared/; move it into one of them, or delete it")
			}
			return
		}
		name := path.Base(folder)
		if existing, ok := sources[name]; ok && existing.Folder != folder {
			if !reported[folder] {
				reported[folder] = true
				add(folder, "already a skill named "+name+" at "+existing.Path()+", and a skill's name is its ID; rename one of them")
			}
			return
		}
		sources[name] = Source{Name: name, Stack: stack, Folder: folder}
		if file && strings.TrimPrefix(entry, folder+"/") == skills.File {
			withSkillFile[folder] = true
		}
	}
	entries := map[string]bool{}
	for name := range tree.Files {
		entries[name] = true
	}
	for _, directory := range tree.Directories {
		if _, isFile := entries[directory]; !isFile {
			entries[directory] = false
		}
	}
	for _, entry := range slices.Sorted(maps.Keys(entries)) {
		visit(entry, entries[entry])
	}
	for _, stack := range slices.Sorted(maps.Keys(stacks)) {
		if !skills.ValidName(stack) {
			add(StacksFolder+"/"+stack, "a stack's folder name uses 1 to 64 lowercase letters, digits, and hyphens, without a leading, trailing, or doubled hyphen; rename it")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(sources)) {
		source := sources[name]
		switch {
		case !skills.ValidName(name):
			add(source.Folder, "a skill's folder name is its name, which uses 1 to 64 lowercase letters, digits, and hyphens, without a leading, trailing, or doubled hyphen; rename it")
		case !withSkillFile[source.Folder]:
			add(source.Folder, "missing SKILL.md; each folder in a skills/ folder is a skill. Add its SKILL.md, or move the folder out")
		}
	}
	sortProblems(problems)
	return sources, stacks, problems
}

// builder builds the skills of tree, whose sources are where sources say. executable and folders index tree.
type builder struct {
	tree       Tree
	sources    map[string]Source
	executable map[string]bool
	folders    map[string]bool
}

// kind reports what tree holds at src, a path relative to skills/src/: a file, a folder, or nothing.
func (b *builder) kind(src string) skillrefs.Kind {
	if _, ok := b.tree.Files[src]; ok {
		return skillrefs.File
	}
	if b.folders[src] {
		return skillrefs.Folder
	}
	return skillrefs.Absent
}

// filesAt returns the sorted paths of the files at src, a file or a folder, relative to skills/src/.
func (b *builder) filesAt(src string) []string {
	if _, ok := b.tree.Files[src]; ok {
		return []string{src}
	}
	var files []string
	for name := range b.tree.Files {
		if strings.HasPrefix(name, src+"/") {
			files = append(files, name)
		}
	}
	slices.Sort(files)
	return files
}

// inside reports whether name, a path relative to skills/src/, is folder or in it.
func inside(name, folder string) bool { return name == folder || strings.HasPrefix(name, folder+"/") }

// sharedRoots returns the shared folders source may link into, relative to skills/src/: the library's, and its
// stack's when it's in one.
func sharedRoots(source Source) []string {
	roots := []string{SharedFolder}
	if source.Stack != "" {
		roots = append(roots, StacksFolder+"/"+source.Stack+"/"+SharedFolder)
	}
	return roots
}

// links returns the links of the Markdown file at src, relative to skills/src/, with each Target relative to
// skills/src/ too, or, for a target outside skills/src/, its repository path after a leading slash, or a problem.
func (b *builder) links(src string) ([]skillrefs.Link, *Problem) {
	found, err := skillrefs.Links(SourceFolder+"/"+src, b.tree.Files[src])
	if err != nil {
		return nil, &Problem{Location: SourceFolder + "/" + src, Problem: strings.TrimPrefix(err.Error(), SourceFolder+"/"+src+": ")}
	}
	for i, link := range found {
		target, ok := strings.CutPrefix(link.Target, SourceFolder+"/")
		if !ok {
			target = "/" + link.Target
		}
		found[i].Target = target
	}
	return found, nil
}

// shipped returns the files of source's folder, relative to skills/src/, that ship: every file but README.md, the files
// only it links to, overview.md, and the files in media/, keeping SKILL.md and each file outside media/ that a shipped
// Markdown file links to, or that is in a folder one links to.
func (b *builder) shipped(source Source) ([]string, []Problem) {
	readme := source.Folder + "/" + Readme
	candidates := map[string]bool{}
	if _, ok := b.tree.Files[readme]; ok {
		links, problem := b.links(readme)
		if problem != nil {
			return nil, []Problem{*problem}
		}
		for _, link := range links {
			if inside(link.Target, source.Folder) && link.Target != source.Folder {
				for _, file := range b.filesAt(link.Target) {
					candidates[file] = true
				}
			}
		}
	}
	// SKILL.md always ships, even when README.md links to it.
	skill := source.Folder + "/" + skills.File
	delete(candidates, skill)
	kept := map[string]bool{}
	for _, file := range b.filesAt(source.Folder) {
		if file != readme && !candidates[file] && !pageOnly(source, file) {
			kept[file] = true
		}
	}
	// A file README.md links to still ships when a shipped Markdown file links to it, which can keep more.
	var problems []Problem
	pending := slices.Sorted(maps.Keys(kept))
	for len(pending) > 0 {
		file := pending[0]
		pending = pending[1:]
		if !skillrefs.IsMarkdown(file) {
			continue
		}
		links, problem := b.links(file)
		if problem != nil {
			problems = append(problems, *problem)
			continue
		}
		for _, link := range links {
			for _, target := range b.filesAt(link.Target) {
				if candidates[target] && !kept[target] && !pageOnly(source, target) {
					kept[target] = true
					pending = append(pending, target)
				}
			}
		}
	}
	return slices.Sorted(maps.Keys(kept)), problems
}

// pageOnly reports whether file, a path relative to skills/src/, is source's overview.md or in its media/ folder, which
// never ship.
func pageOnly(source Source, file string) bool {
	return file == source.Folder+"/"+OverviewFile || inside(file, source.Folder+"/"+MediaFolder)
}

// unit is a shared file or folder a built skill copies in, at src, relative to skills/src/, under its name at the
// top of the built skill.
type unit struct {
	src, name string
}

// build builds the skill whose source is source.
func (b *builder) build(source Source) (Skill, []Problem) {
	shipped, problems := b.shipped(source)
	if len(problems) > 0 {
		return Skill{}, problems
	}
	location := SourceFolder + "/" + source.Folder
	// own maps each of the skill's own files that ship, by path in the built skill, to its path in skills/src/.
	own := map[string]string{}
	for _, file := range shipped {
		own[strings.TrimPrefix(file, source.Folder+"/")] = file
	}
	roots := sharedRoots(source)
	// Bring in each shared file or folder a shipped Markdown file links to, including the Markdown files the copies
	// bring, until nothing new is linked. A linked folder replaces the copies of what it holds.
	var units []unit
	scanned := map[string]bool{}
	pending := slices.Sorted(maps.Values(own))
	for len(pending) > 0 {
		src := pending[0]
		pending = pending[1:]
		if scanned[src] || !skillrefs.IsMarkdown(src) {
			continue
		}
		scanned[src] = true
		links, problem := b.links(src)
		if problem != nil {
			problems = append(problems, *problem)
			continue
		}
		for _, link := range links {
			shared := slices.ContainsFunc(roots, func(root string) bool { return inside(link.Target, root) })
			if !shared || b.kind(link.Target) == skillrefs.Absent || slices.ContainsFunc(units, func(u unit) bool { return inside(link.Target, u.src) }) {
				continue
			}
			u := unit{src: link.Target, name: path.Base(link.Target)}
			units = append(slices.DeleteFunc(units, func(existing unit) bool { return inside(existing.src, u.src) }), u)
			pending = append(pending, b.filesAt(u.src)...)
		}
	}
	slices.SortFunc(units, func(a, b unit) int { return strings.Compare(a.src, b.src) })
	tops := map[string]bool{}
	for name := range own {
		top, _, _ := strings.Cut(name, "/")
		tops[top] = true
	}
	named := map[string]string{}
	for _, u := range units {
		switch {
		case named[u.name] != "":
			problems = append(problems, Problem{Location: location, Problem: "the build copies in both " + SourceFolder + "/" + named[u.name] + " and " + SourceFolder + "/" + u.src + ", which the skill links to, as " + u.name + "; rename one of them"})
		case tops[u.name]:
			problems = append(problems, Problem{Location: location, Problem: "the build copies in " + SourceFolder + "/" + u.src + ", which the skill links to, as " + u.name + ", but the skill already has " + u.name + "; rename one of them"})
		}
		named[u.name] = u.src
	}
	if len(problems) > 0 {
		return Skill{}, problems
	}
	built := Skill{Source: source, Files: map[string][]byte{}, Executable: []string{}, Shared: []string{}}
	dist := maps.Clone(own)
	for _, u := range units {
		built.Shared = append(built.Shared, SourceFolder+"/"+u.src)
		for _, file := range b.filesAt(u.src) {
			dist[u.name+strings.TrimPrefix(file, u.src)] = file
		}
	}
	for _, name := range slices.Sorted(maps.Keys(dist)) {
		src := dist[name]
		data := b.tree.Files[src]
		if skillrefs.IsMarkdown(src) {
			var found []Problem
			data, found = b.rewrite(source, name, src, units)
			problems = append(problems, found...)
		}
		built.Files[name] = data
		if b.executable[src] {
			built.Executable = append(built.Executable, name)
		}
	}
	if len(problems) > 0 {
		return Skill{}, problems
	}
	return built, nil
}

// rewrite returns the Markdown file at src, relative to skills/src/, as it ships at name in source's built skill,
// which copies in units: each link to a copied shared file or folder, or to another skill, points at its place in
// skills/dist/. It reports each link that names nothing, a README.md, an overview.md, or a file in media/, which
// never ship, or a place outside the skill's folder that isn't a shared folder it may use or another skill.
func (b *builder) rewrite(source Source, name, src string, units []unit) ([]byte, []Problem) {
	links, problem := b.links(src)
	if problem != nil {
		return nil, []Problem{*problem}
	}
	var problems []Problem
	report := func(link skillrefs.Link, text string) {
		problems = append(problems, Problem{Location: SourceFolder + "/" + src, Problem: "the link to " + link.Destination + " " + text})
	}
	moveShared := "Move it into skills/src/shared/ and link it there, or link a web address"
	if source.Stack != "" {
		moveShared = "Move it into skills/src/shared/ or the shared/ folder of stack " + source.Stack + " and link it there, or link a web address"
	}
	// from is the file's place in skills/dist/, which the rewritten links are relative to. A file keeps each link
	// within the folder it was copied from, its unit's or the skill's own, as written.
	from := source.Name + "/" + name
	home := source.Folder
	for _, u := range units {
		if inside(src, u.src) {
			home = u.src
		}
	}
	rewritten := skillrefs.Rewrite(b.tree.Files[src], links, func(link skillrefs.Link) string {
		target := link.Target
		to := func(place string) string {
			relative := rules.RelativeLink(from, place)
			if pathPart := strings.TrimSuffix(link.Destination, link.Suffix); strings.HasSuffix(pathPart, "/") && !strings.HasSuffix(relative, "/") {
				relative += "/"
			}
			return relative
		}
		if outside, ok := strings.CutPrefix(target, "/"); ok {
			report(link, "leaves skills/src/ for "+outside+", which a built skill can't take with it. "+moveShared)
			return ""
		}
		if b.kind(target) == skillrefs.Absent {
			report(link, "names "+SourceFolder+"/"+target+", which doesn't exist; fix the link, or add the file")
			return ""
		}
		if target == source.Folder+"/"+Readme {
			report(link, "names the skill's README.md, which stays in skills/src/ and never ships; link a file that ships, or a web address")
			return ""
		}
		if target == source.Folder+"/"+OverviewFile {
			report(link, "names the skill's overview.md, which is reserved for the page catalogs show, stays in skills/src/, and never ships; link a file that ships or a web address, or rename the file if the skill needs it")
			return ""
		}
		if inside(target, source.Folder+"/"+MediaFolder) {
			report(link, "names "+SourceFolder+"/"+target+", in the skill's media/ folder, which holds its page's images and video and never ships; move the file out of media/, or link a web address")
			return ""
		}
		if inside(target, home) {
			return ""
		}
		for _, u := range units {
			if inside(target, u.src) {
				return to(source.Name + "/" + u.name + strings.TrimPrefix(target, u.src))
			}
		}
		if inside(target, source.Folder) {
			return to(source.Name + strings.TrimPrefix(target, source.Folder))
		}
		for _, other := range slices.Sorted(maps.Keys(b.sources)) {
			folder := b.sources[other].Folder
			if other == source.Name || !inside(target, folder) {
				continue
			}
			if target == folder+"/"+Readme || target == folder+"/"+OverviewFile || inside(target, folder+"/"+MediaFolder) {
				report(link, "names "+SourceFolder+"/"+target+", which stays with skill "+other+" in skills/src/ and never ships; link its SKILL.md, or a web address")
				return ""
			}
			if target == folder {
				report(link, "names the folder of skill "+other+", which library check can't follow; link its SKILL.md instead")
				return ""
			}
			return to(other + strings.TrimPrefix(target, folder))
		}
		if parts := strings.Split(target, "/"); len(parts) > 2 && parts[0] == StacksFolder && parts[2] == SharedFolder {
			report(link, "names "+SourceFolder+"/"+target+", in the shared/ folder of stack "+parts[1]+", which only that stack's skills can use; move it to skills/src/shared/, or link a web address")
			return ""
		}
		report(link, "leaves the skill's folder for "+SourceFolder+"/"+target+", which a built skill can't take with it. "+moveShared)
		return ""
	})
	return rewritten, problems
}

// sortProblems sorts problems by location, then problem.
func sortProblems(problems []Problem) {
	slices.SortFunc(problems, func(a, b Problem) int {
		if c := strings.Compare(a.Location, b.Location); c != 0 {
			return c
		}
		return strings.Compare(a.Problem, b.Problem)
	})
}
