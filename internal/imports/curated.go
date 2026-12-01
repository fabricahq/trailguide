// Fetch the skills a library curates from other repositories, from those repositories, at revisions each project
// resolves for itself.

package imports

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/fabricahq/trailguide/internal/library"
	"github.com/fabricahq/trailguide/internal/librarytree"
	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/fabricahq/trailguide/internal/skillrefs"
	"github.com/fabricahq/trailguide/internal/skills"
	"github.com/fabricahq/trailguide/trailguide"
)

// curating says which revision of each source a library curates from an import takes skills from.
type curating struct {
	// recorded holds each source's snapshot from the last sync, keyed by source name. Its curated revisions stay
	// while the library still names the same repository and ref for them, since sync never moves a source.
	recorded map[string]library.Snapshot
	// planned maps the name of a library source to the curated revisions an update planned for it, by the commit
	// that supplies the library's skills, then by curated source name, which the import takes as they are.
	planned map[string]map[string]map[string]library.CuratedSource
}

// curatedSkill is a curated skill a project takes from a library source: its ID in the library, such as
// mattpocock:skills/to-spec, and the level the library lists it at. included reports that the project's selection
// takes it, and usedBy lists, sorted, the library's own installed skills that use it, by their IDs in the library.
type curatedSkill struct {
	id, level string
	included  bool
	usedBy    []string
}

// curatedSkills returns, by curated source name, the curated skills source takes from manifest, its library's:
// every required one, the recommended ones when skills.include names recommended, each offered one that it
// names or includes with "*", but no dependency, which only the library's skills that use it bring, less those a level exclusion leaves out, as rules.Source.ExcludesLevel says, which, as for a source's own skills, leaves out one in a folder whose name starts with
// a dot, and each one that used, as curatedUses gives it for the library's skills the source installs, says one of
// them uses, and each listed one skills.forks names, so updates can compare it with its fork. It fails when
// skills.include or skills.exclude names a curated skill the library doesn't list, since a curated skill reaches
// projects only through the library's lists, though a fork of one the library stopped listing stays, when
// skills.exclude or skills.forks names a required one, since a project that uses the library can't diverge from it, and when an installed skill
// of the library uses a curated skill the library doesn't list.
func curatedSkills(manifest *rules.Library, source rules.Source, release int, used map[string][]string) (map[string][]curatedSkill, error) {
	listed := offeredLevels(manifest, used)
	curated := listed.Curated()
	for _, field := range []struct {
		name string
		ids  []string
	}{{source.SkillIncludeLocation(), source.Skills}, {source.SkillsLocation() + ".exclude", slices.Sorted(maps.Keys(source.SkillExclude))}} {
		for _, id := range field.ids {
			if _, _, isCurated := library.SplitCurated(id); isCurated && !slices.Contains(curated, id) {
				return nil, &ValidationError{Location: field.name, Problem: fmt.Sprintf("the library doesn't list %s at any level or as a dependency, and a library's curated skills reach projects only through its lists; check the skill ID, or ask the library's maintainer to list it", id)}
			}
		}
	}
	diverging := source.SkillDivergences()
	for _, id := range slices.Sorted(maps.Keys(diverging)) {
		if slices.Contains(listed.Required, id) {
			return nil, &ValidationError{Location: diverging[id], Problem: rules.RequiredSkillProblem(source.Name, id, release)}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(used)) {
		if !slices.Contains(curated, id) {
			return nil, fail("unsupported-content", fmt.Sprintf("sources.%s: the library's skill %s uses %s, which the library doesn't list at any level or as a dependency, so Trail Guide can't install it. Ask the library's maintainer to list it in library.skills; trailguide library check catches this.", source.Name, used[id][0], id), nil)
		}
	}
	result := map[string][]curatedSkill{}
	for _, id := range curated {
		level := listed.Level(id)
		_, folder, _ := library.SplitCurated(id)
		included := level == skills.LevelRequired ||
			slices.Contains(source.Skills, id) ||
			slices.Contains(source.Skills, skills.Wildcard) && !library.HiddenSkill(folder) && level != skills.LevelDependency ||
			level == skills.LevelRecommended && slices.Contains(source.Skills, skills.Recommended)
		_, forked := source.SkillForks[id]
		included = included && !source.ExcludesLevel(id, level) || forked
		if !included && len(used[id]) == 0 {
			continue
		}
		name, _, _ := library.SplitCurated(id)
		result[name] = append(result[name], curatedSkill{id: id, level: level, included: included, usedBy: used[id]})
	}
	return result, nil
}

// curateSkills adds to imported, source's import, the curated skills the source takes from its library, with their
// files from the repositories the library curates from, and records each curated source's revision. all holds every
// source's import, so a project source that declares a curated repository supplies its revision instead of the
// library's ref.
func curateSkills(ctx context.Context, configuration rules.Configuration, source rules.Source, imported *Library, all map[string]Library, curate curating, options Options) error {
	if imported.Snapshot.NonLibrary {
		return nil
	}
	name, data := librarytree.ManifestOf(imported.Snapshot.Files)
	manifest, err := rules.ParsePublishedManifest(name, data, source.Name+"/"+librarytree.RepositoryPath(name))
	if err != nil {
		return err
	}
	used, err := curatedUses(imported.Snapshot.Skills, imported.Snapshot.Files, librarytree.Vendor+"/"+source.Name)
	if err != nil {
		return err
	}
	selected, err := curatedSkills(manifest, source, imported.Snapshot.Release, used)
	if err != nil {
		return err
	}
	// The skills the library offers of each curated repository, whether the project takes them or not: the ones it
	// lists, and those the library's skills the project installs use.
	levels := offeredLevels(manifest, used)
	for _, id := range levels.Curated() {
		imported.Snapshot.AvailableSkills[id] = library.ImportedSkill{Level: levels.Level(id)}
	}
	for _, name := range slices.Sorted(maps.Keys(selected)) {
		origin := curatedSource{library: source.Name, source: source, name: name, declared: manifest.Curated[name], exclude: curatedExclusions(source, name), forks: curatedForks(source, name), aliases: manifest.Skills.Aliases}
		origin.override = overridingSource(configuration, source.Name, origin.declared)
		if origin.override != nil {
			origin.overridden = all[origin.override.Name].Snapshot
		} else if other := otherFolderSource(configuration, source.Name, origin.declared); other != nil {
			imported.Warnings = append(imported.Warnings, otherFolderWarning(*other, source.Name, name, origin.declared))
		}
		recorded := curate.recorded[source.Name].Curated[name]
		planned, isPlanned := curate.planned[source.Name][imported.Snapshot.Commit][name]
		if err := origin.curate(ctx, imported, selected[name], recorded, planned, isPlanned, options); err != nil {
			return err
		}
	}
	slices.Sort(imported.Snapshot.Executable)
	return nil
}

// offeredLevels returns the levels of manifest, a library's, or none for nil, as rules.Library.ProjectLevels gives
// them for used, the skills the library's skills use, as curatedUses gives them.
func offeredLevels(manifest *rules.Library, used map[string][]string) trailguide.SkillLevels {
	if manifest == nil {
		return trailguide.SkillLevels{}
	}
	return manifest.ProjectLevels(slices.Sorted(maps.Keys(used)))
}

// overridingSource returns the project's source, other than the library source named library, that declares the
// repository and folder of declared, a curated source of the library, or nil when none does. Repository identity and
// path, not the source's name, decide the match, so a source of the whole repository doesn't override a curated
// source of one of its folders, nor the reverse.
func overridingSource(configuration rules.Configuration, library string, declared rules.CuratedSource) *rules.Source {
	identity := repositoryIdentity(declared.Repository)
	for i, source := range configuration.Sources {
		if source.Name != library && source.Path == declared.Path && identity != "" && repositoryIdentity(source.Repository) == identity {
			return &configuration.Sources[i]
		}
	}
	return nil
}

// otherFolderSource returns the first project source, other than the library source named library, that declares
// the repository of declared, a curated source of the library, at another folder or as a whole, and so doesn't
// override it, or nil when none does.
func otherFolderSource(configuration rules.Configuration, library string, declared rules.CuratedSource) *rules.Source {
	identity := repositoryIdentity(declared.Repository)
	for i, source := range configuration.Sources {
		if source.Name != library && source.Path != declared.Path && identity != "" && repositoryIdentity(source.Repository) == identity {
			return &configuration.Sources[i]
		}
	}
	return nil
}

// otherFolderWarning explains that other, a project source of the repository that library curates skills from as
// name, which declared describes, takes another part of it, so it doesn't override the library's ref.
func otherFolderWarning(other rules.Source, library, name string, declared rules.CuratedSource) string {
	part := func(folder string) string {
		if folder == "" {
			return "the whole repository"
		}
		return "its " + folder + " folder"
	}
	fix := "set sources." + other.Name + ".path to " + declared.Path
	if declared.Path == "" {
		fix = "add a source of the whole repository"
	}
	return fmt.Sprintf("sources.%s declares the repository library %s curates skills from as %s, but takes %s while the library takes %s, so it doesn't override the library's ref for those skills. To override it, %s.", other.Name, library, name, part(other.Path), part(declared.Path), fix)
}

// repositoryIdentity returns the identity of a repository address, or "" for one that doesn't parse.
func repositoryIdentity(address string) string {
	parsed, err := rules.ParseRepository(quote(address), "repository")
	if err != nil {
		return ""
	}
	return parsed.Identity
}

// curatedSource is one source a library curates skills from, as one project resolves it.
type curatedSource struct {
	// library names the project's library source, and name the curated source in the library's manifest, which
	// declares it as declared.
	library, name string
	// source is the project's source of the library, when a project reads it.
	source   rules.Source
	declared rules.CuratedSource
	// override is the project's own source that declares the same repository, and overridden its import; override
	// is nil when no source does.
	override   *rules.Source
	overridden library.Snapshot
	// maintained reports that the library's own maintainer is reading the source, such as library check does, so
	// advice names the library's configuration as theirs to fix rather than a project's.
	maintained bool
	// exclude and forks hold the library source's exclusions and forks of the skills it takes from the curated source,
	// by their IDs in its repository; a fork's basedOn is a commit of that repository.
	exclude map[string]rules.SkillExclusion
	forks   map[string]rules.SkillFork
	// aliases maps the library ID of each curated skill the library offers under a name of its own to that name.
	aliases map[string]string
}

// librarySource returns the project's source of the library, or, when the library's maintainer reads it, a source
// named for the library.
func (l curatedSource) librarySource() rules.Source {
	if l.source.Name != "" {
		return l.source
	}
	return rules.Source{Name: l.library}
}

// repositorySource returns the source whose repository the curated skills come from: the overriding source, when
// there is one, or else the repository and folder the library declares, under the curated source's name.
func (l curatedSource) repositorySource() rules.Source {
	if l.override != nil {
		return rules.Source{Name: l.name, Repository: l.override.Repository, Path: l.override.Path}
	}
	return rules.Source{Name: l.name, Repository: l.declared.Repository, Path: l.declared.Path}
}

// curate fetches the curated source's revision and adds the files of chosen, its skills the project takes, to
// imported. The revision is the overriding source's, when there is one; else planned, when an update planned one;
// else recorded's, when it records the ref the library names; else the library's ref, resolved now.
func (l curatedSource) curate(ctx context.Context, imported *Library, chosen []curatedSkill, recorded library.CuratedSource, planned library.CuratedSource, isPlanned bool, options Options) (err error) {
	defer func() { err = l.folderProblem(err) }()
	ctx, cancel, err := withTimeout(ctx, options)
	if err != nil {
		return err
	}
	defer cancel()
	repo, err := openRepository(ctx, l.repositorySource(), options)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := repo.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	revision, kept, _, err := l.revision(ctx, repo, recorded, planned, isPlanned)
	if err != nil {
		return err
	}
	if err := repo.requireBasedOn(ctx, l.forks, basedOnField(l.librarySource(), l.name)); err != nil {
		return err
	}
	retained := 0
	for _, data := range imported.Snapshot.Files {
		retained += len(data)
	}
	read, err := l.read(ctx, repo, revision, chosen, kept, retained)
	if err != nil {
		return err
	}
	// The curated repository deleted every skill chosen names, each one the library source forks, so the project
	// installs nothing from it.
	if len(read.skills) == 0 {
		return nil
	}
	// The library's own skills use a curated skill by its ID in the library, which they're recorded under too.
	ownUsers := map[string][]string{}
	for _, skill := range chosen {
		ownUsers[skill.id] = skill.usedBy
	}
	for id, skill := range read.skills {
		usedBy := slices.Clone(ownUsers[l.name+":"+id])
		for _, user := range skill.UsedBy {
			usedBy = append(usedBy, l.name+":"+user)
		}
		if usedBy == nil {
			usedBy = []string{}
		}
		slices.Sort(usedBy)
		// A skill installed only because another curated skill uses it keeps the level the library lists it at, if any.
		level := skill.Level
		if listed, ok := imported.Snapshot.AvailableSkills[l.name+":"+id]; ok {
			level = listed.Level
		}
		imported.Snapshot.Skills[l.name+":"+id] = library.ImportedSkill{Level: level, Included: skill.Included, UsedBy: usedBy, Alias: l.aliases[l.name+":"+id]}
	}
	prefix := library.CuratedDirectory + "/" + l.name + "/"
	for name, data := range read.files {
		imported.Snapshot.Files[prefix+name] = data
	}
	for _, name := range read.executable {
		imported.Snapshot.Executable = append(imported.Snapshot.Executable, prefix+name)
	}
	if imported.Snapshot.Curated == nil {
		imported.Snapshot.Curated = map[string]library.CuratedSource{}
	}
	imported.Snapshot.Curated[l.name] = revision
	return nil
}

// read reads, from repo at revision, the curated source's skills that chosen names and every skill they use, as a
// source's own skills bring the skills they use, by their IDs in the curated repository, with their files by path
// in that repository. kept and retained are as missing and readFiles take them.
func (l curatedSource) read(ctx context.Context, repo *repository, revision library.CuratedSource, chosen []curatedSkill, kept bool, retained int) (importedSkills, error) {
	tree, err := repo.repositoryTree(ctx, revision.Commit)
	if err != nil {
		return importedSkills{}, err
	}
	folders, err := repo.installableSkillFolders(ctx, tree, !revision.NonLibrary, "sources."+l.library+": the curated source "+l.name, revisionName(revision.Release, revision.Commit))
	if err != nil {
		return importedSkills{}, err
	}
	ids, levels, usedOnly := []string{}, map[string]string{}, map[string]bool{}
	for _, skill := range chosen {
		_, id, _ := library.SplitCurated(skill.id)
		if _, ok := folders[id]; !ok {
			// The curated repository deleted a skill the library source forks, and the fork stays.
			if isForked(l.forks, id) {
				continue
			}
			return importedSkills{}, l.missing(skill.id, revision, kept)
		}
		ids, levels[id], usedOnly[id] = append(ids, id), skill.level, !skill.included
	}
	// The project's uses name its own source's skills, not the curated ones, so only the source's name and schema,
	// which place messages, carry over.
	project := l.librarySource()
	origin := rules.Source{Name: project.Name, Schema: project.Schema}
	plan := sourcePlan{release: revision.Release, commit: revision.Commit}
	// A curated library's skills can use skills it curates in turn, which levels don't chain to, so they aren't
	// followed.
	uses, err := repo.skillUses(ctx, origin, folders, ids, !revision.NonLibrary, slices.Collect(maps.Keys(l.forks)))
	if err != nil {
		return importedSkills{}, err
	}
	installed, err := installedSkills(origin, plan, ids, uses)
	if err != nil {
		return importedSkills{}, err
	}
	result := importedSkills{skills: map[string]library.ImportedSkill{}}
	files := map[string]treeEntry{}
	taken := map[string]map[string]treeEntry{}
	for _, id := range slices.Sorted(maps.Keys(installed)) {
		level, ok := levels[id]
		if !ok {
			level = skills.LevelAvailable
		}
		// A skill the library's own skills use, which the project's selection doesn't take, is installed for them.
		result.skills[id] = library.ImportedSkill{Level: level, Included: installed[id].Included && !usedOnly[id], UsedBy: installed[id].UsedBy}
		maps.Copy(files, folders[id])
		taken[id] = folders[id]
	}
	if result.files, result.executable, err = repo.readFiles(ctx, l.library, files, retained); err != nil {
		return importedSkills{}, err
	}
	for _, data := range result.files {
		retained += len(data)
	}
	layout, err := repo.treeLayout(ctx, tree)
	if err != nil {
		return importedSkills{}, err
	}
	references, err := repo.retainReferences(ctx, referenceInput{tree: tree, origin: skillrefs.Origin{Library: !revision.NonLibrary, Layout: layout}, folders: taken, delivered: deliveredSkills(slices.Collect(maps.Keys(taken)), l.exclude, l.forks), excluded: excludedSkills(slices.Collect(maps.Keys(taken)), l.exclude), files: result.files, retained: retained, source: "sources." + l.library + ", curated from " + l.name, revision: revision.Commit})
	if err != nil {
		return importedSkills{}, err
	}
	maps.Copy(result.files, references)
	return result, nil
}

// revision returns the revision the curated source's skills come from, fetched, and reports whether a lock entry
// locked it, which sync never moves, and, for a ref it resolved now, what the ref named, a tag or a branch; resolved
// is empty for any other revision.
func (l curatedSource) revision(ctx context.Context, repo *repository, recorded, planned library.CuratedSource, isPlanned bool) (_ library.CuratedSource, kept bool, resolved rules.GitRefKind, _ error) {
	if l.override != nil {
		revision := library.CuratedSource{Repository: l.override.Repository, Ref: l.override.Ref, Path: l.override.Path, Release: l.overridden.Release, Commit: l.overridden.Commit, Source: l.override.Name, NonLibrary: l.overridden.NonLibrary}
		return revision, true, "", repo.fetchCommits(ctx, []string{revision.Commit}, fmt.Sprintf("The commit that .trailguide/lock.json records for sources.%s is missing from its repository, so the repository may have rewritten its history. Run trailguide project sync again, or run trailguide project sync --retake %s to resolve sources.%s again.", l.override.Name, l.override.Name, l.override.Name))
	}
	if isPlanned && l.declares(planned) {
		return planned, false, "", repo.fetchCommits(ctx, []string{planned.Commit}, l.vanished("trailguide project update "+l.library))
	}
	if recorded.Source == "" && l.declares(recorded) {
		missing := fmt.Sprintf("The commit that .trailguide/lock.json records for the skills library %s curates from %s is missing from that repository, so it may have rewritten its history. Run trailguide project update %s to resolve the library's ref for %s again.", l.library, l.name, l.library, l.name)
		if err := repo.fetchCommits(ctx, []string{recorded.Commit}, missing); err != nil {
			return library.CuratedSource{}, false, "", err
		}
		isLibrary, err := repo.isLibrary(ctx, recorded.Commit)
		recorded.NonLibrary = !isLibrary
		return recorded, true, "", err
	}
	revision, resolved, err := l.resolve(ctx, repo)
	return revision, false, resolved, err
}

// vanished explains a commit of the curated source that its repository no longer has, although Trail Guide just read it,
// and names command, what to run again.
func (l curatedSource) vanished(command string) string {
	return fmt.Sprintf("A commit of the repository library %s curates skills from as %s disappeared while Trail Guide read it, so the repository's history changed. Run %s again.", l.library, l.name, command)
}

// declares reports whether revision records the repository, folder, and ref the library declares for the curated source.
func (l curatedSource) declares(revision library.CuratedSource) bool {
	return revision.Commit != "" && revision.Repository == l.declared.Repository && revision.Path == l.declared.Path && revision.Ref.Equal(l.declared.Ref)
}

// resolve resolves the ref the library declares for the curated source, or, for latest-release, and for no ref, which
// library.yaml allows for a repository that publishes library releases, as a library release published before refs
// were required does, the repository's newest library release, and fetches the revision. It fails with ref-required
// when that repository has no library releases, and for no ref in a maintainer's library section of config.yaml,
// whose sources all need one. It reports what a ref named: a commit, a tag, or a branch, or "" for
// the newest library release.
func (l curatedSource) resolve(ctx context.Context, repo *repository) (_ library.CuratedSource, resolved rules.GitRefKind, _ error) {
	p := &planner{ctx: ctx, repo: repo, source: rules.Source{Name: l.name, Repository: l.declared.Repository, Ref: l.declared.Ref, Path: l.declared.Path}}
	revision := library.CuratedSource{Repository: l.declared.Repository, Ref: l.declared.Ref, Path: l.declared.Path}
	// A library section of config.yaml, the manifest of library schema version 2, needs a ref for each source, as
	// every source of a configuration does.
	if l.declared.Ref.IsZero() && l.maintained && l.manifest() == librarytree.RepositoryPath(librarytree.Manifest) {
		return library.CuratedSource{}, "", fail("ref-required", fmt.Sprintf("The library curates skills from its source %s, which has no ref. Set sources.%s.ref in %s to a library release, such as release/4, or latest-release, or to a branch, tag, or full commit SHA.", l.name, l.name, l.manifest()), nil)
	}
	// library.yaml can leave the ref out for a repository that publishes library releases, and so can a library
	// release published before Trail Guide required a ref, which follows the newest library release, as
	// latest-release does.
	if l.declared.Ref.IsZero() || l.declared.Ref.LatestRelease() {
		history, err := p.releases()
		if err != nil {
			return library.CuratedSource{}, "", err
		}
		newest := history.newest()
		if newest == nil {
			return library.CuratedSource{}, "", fail("ref-required", fmt.Sprintf("%s curates skills from its source %s, whose repository has no release/<number> tags, so the library must name a ref for it: a branch, tag, or full commit SHA. %s", l.subject(), l.name, l.fixRef("set")), nil)
		}
		revision.Release, revision.Commit = newest.number, newest.commit
	} else {
		ref, err := p.resolveRef()
		if err != nil {
			return library.CuratedSource{}, "", l.libraryRef(err)
		}
		revision.Release, revision.Commit, resolved = ref.release, ref.commit, ref.kind
	}
	if err := repo.fetchCommits(ctx, []string{revision.Commit}, l.vanished("the command")); err != nil {
		return library.CuratedSource{}, "", err
	}
	isLibrary, err := repo.isLibrary(ctx, revision.Commit)
	revision.NonLibrary = !isLibrary
	return revision, resolved, err
}

// libraryRef rewords a failure resolving the ref the library declares, which names sources.<name>.ref as if it
// were the project's, to name the library's configuration.
func (l curatedSource) libraryRef(err error) error {
	var failure *Error
	if !errors.As(err, &failure) || !strings.HasPrefix(failure.Problem, "sources."+l.name+".ref") {
		return err
	}
	return fail(failure.Code, fmt.Sprintf("%s curates skills from its source %s at ref %s, which the repository doesn't resolve: %s %s", l.subject(), l.name, l.declared.Ref, strings.TrimSpace(strings.TrimPrefix(failure.Problem, "sources."+l.name+".ref:")), l.fixRef("fix")), nil)
}

// folderProblem rewords a path-not-found failure reading the curated source's folder, which names
// sources.<name>.path as if it were the project's, to name the source that declares the folder: the project's
// overriding source, or else the library's manifest.
func (l curatedSource) folderProblem(err error) error {
	var failure *Error
	prefix := "sources." + l.name + ".path: "
	if !errors.As(err, &failure) || failure.Code != "path-not-found" || !strings.HasPrefix(failure.Problem, prefix) {
		return err
	}
	problem := strings.TrimPrefix(failure.Problem, prefix)
	if l.override != nil {
		return fail(failure.Code, "sources."+l.override.Name+".path: "+problem, nil)
	}
	fix := fmt.Sprintf("Ask the library's maintainer to fix sources.%s.path in its %s, or %s.", l.name, l.manifest(), l.ownSource("a ref whose revision has that folder"))
	if l.maintained {
		fix = fmt.Sprintf("Fix sources.%s.path in %s.", l.name, l.manifest())
	}
	return fail(failure.Code, fmt.Sprintf("%s curates skills from the %s folder of its source %s: %s %s", l.subject(), l.declared.Path, l.name, problem, fix), nil)
}

// subject names the library in advice: by its source name in a project, and as the library to its maintainer.
func (l curatedSource) subject() string {
	if l.maintained {
		return "The library"
	}
	return "Library " + l.library
}

// fixRef advises how to fix the ref the library declares for the curated source, with verb, such as set or fix:
// the maintainer edits the library's manifest, and a project asks them to or overrides the ref.
func (l curatedSource) fixRef(verb string) string {
	manifest := l.manifest()
	if l.maintained {
		return fmt.Sprintf("%s sources.%s.ref in %s.", strings.ToUpper(verb[:1])+verb[1:], l.name, manifest)
	}
	return fmt.Sprintf("Ask the library's maintainer to %s sources.%s.ref in its %s, or %s.", verb, l.name, manifest, l.ownSource("a ref"))
}

// ownSource advises declaring the curated source as a project source of the user's own with what, such as a ref,
// which overrides the library's ref only when it takes the same folder, if any.
func (l curatedSource) ownSource(what string) string {
	if l.declared.Path != "" {
		return fmt.Sprintf("declare the repository as a source of your own with path %s and %s, which overrides the library's ref", l.declared.Path, what)
	}
	return fmt.Sprintf("declare the repository as a source of your own with %s, which overrides the library's", what)
}

// manifest returns the repository path of the library's manifest that declares the curated source.
func (l curatedSource) manifest() string {
	if l.declared.Manifest == "" {
		return librarytree.RepositoryPath(librarytree.Manifest)
	}
	return l.declared.Manifest
}

// missing explains a curated skill, id, that the curated source's revision doesn't have: a revision a record or an
// overriding source locks needs an update or another ref, and any other means the library lists a skill its
// curated repository lacks.
func (l curatedSource) missing(id string, revision library.CuratedSource, kept bool) error {
	where := revisionName(revision.Release, revision.Commit)
	switch {
	case l.override != nil:
		return fail("skill-not-in-revision", fmt.Sprintf("Library %s lists %s, which isn't in %s, the revision of sources.%s, which declares the same repository and so supplies the skills the library curates from it. Run trailguide project update %s, or set sources.%s.ref to a revision that has the skill, then run trailguide project sync.", l.library, id, where, l.override.Name, l.override.Name, l.override.Name), nil)
	case kept:
		return fail("skill-not-in-revision", fmt.Sprintf("Library %s lists %s, which isn't in %s, the revision .trailguide/lock.json records for the skills it curates from %s. Sync never moves that revision; run trailguide project update %s, which resolves the library's ref for %s again.", l.library, id, where, l.name, l.library, l.name), nil)
	}
	if l.declared.Path != "" {
		return &ValidationError{Location: "sources." + l.library, Problem: fmt.Sprintf("library %s lists %s, which the %s folder of repository %s doesn't have at %s; ask the library's maintainer to fix library.skills, sources.%s.ref, or sources.%s.path", l.library, id, l.declared.Path, l.declared.Repository, where, l.name, l.name)}
	}
	return &ValidationError{Location: "sources." + l.library, Problem: fmt.Sprintf("library %s lists %s, which its repository %s doesn't have at %s; ask the library's maintainer to fix library.skills or sources.%s.ref", l.library, id, l.declared.Repository, where, l.name)}
}

// planCurated plans the revision of each source a library curates skills from, given manifest, the library's
// manifest, its .trailguide/library.yaml or .trailguide/config.yaml, at a revision the update can take source's skills from, used, the curated skills the
// library's skills that the source installs there use, as curatedUses gives them, and recorded, the source's snapshot,
// or nil. It resolves the ref the library names again, as an update of the whole source does, unless keep is set,
// which keeps the recorded revision while the library still names its repository and ref, as sync does. A curated repository that
// a project source declares too comes from overridden, that source's revision once the update is applied, by source
// name. A non-nil only limits the plan to the curated sources it reports true for, given each one's name and the
// project source that overrides it, or nil. It returns the revisions it
// resolved, by curated source name, leaving out overridden ones, and a preview row for each curated source whose
// commit or skills differ from those recorded, including one the project no longer takes any skills from.
func planCurated(ctx context.Context, configuration rules.Configuration, source rules.Source, manifest []byte, used map[string][]string, recorded *library.Snapshot, keep bool, overridden map[string]library.Snapshot, only func(name string, override *rules.Source) bool, options Options) (map[string]library.CuratedSource, []CuratedUpdate, error) {
	name := librarytree.ManifestName(manifest)
	parsed, err := rules.ParsePublishedManifest(name, manifest, source.Name+"/"+librarytree.RepositoryPath(name))
	if err != nil {
		return nil, nil, err
	}
	selected, err := curatedSkills(parsed, source, 0, used)
	if err != nil {
		return nil, nil, err
	}
	before := library.Snapshot{}
	if recorded != nil {
		before = *recorded
	}
	revisions, rows := map[string]library.CuratedSource{}, []CuratedUpdate{}
	names := maps.Clone(selected)
	for name := range before.Curated {
		if _, ok := names[name]; !ok {
			names[name] = nil
		}
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		was := before.CuratedFrom(name)
		origin := curatedSource{library: source.Name, source: source, name: name, declared: parsed.Curated[name], exclude: curatedExclusions(source, name), forks: curatedForks(source, name), aliases: parsed.Skills.Aliases}
		origin.override = overridingSource(configuration, source.Name, origin.declared)
		if only != nil && !only(name, origin.override) {
			continue
		}
		if len(selected[name]) == 0 {
			// The project takes no skills from the source any more, so the update removes those it installed.
			gone := before.Curated[name]
			row := curatedMove(name, gone, library.CuratedSource{Repository: gone.Repository, Ref: gone.Ref, Path: gone.Path}, skillChanges(&was, importedSkills{}))
			for i := range row.Changes {
				row.Changes[i].ID = name + ":" + row.Changes[i].ID
			}
			rows = append(rows, row)
			continue
		}
		if origin.override != nil {
			origin.overridden = overridden[origin.override.Name]
		}
		revision, row, err := origin.plan(ctx, selected[name], was, before.Curated[name], keep, options)
		if err != nil {
			return nil, nil, err
		}
		if origin.override == nil {
			revisions[name] = revision
		}
		if row != nil {
			rows = append(rows, *row)
		}
	}
	return revisions, rows, nil
}

// plan fetches the curated source's revision in a repository of its own, within one import deadline, and returns it,
// and the preview row for it when its commit or the skills the project takes from it differ from was's, which holds
// the skills the project recorded from the source, as Snapshot.CuratedFrom gives them. The revision is the
// overriding source's, when there is one; else recorded, when keep is set and it records the ref the library names;
// else the library's ref, resolved now. The row compares the files of chosen, the skills the project takes, and of
// the skills they use, at the two commits, as skillChanges compares a source's own skills.
func (l curatedSource) plan(ctx context.Context, chosen []curatedSkill, was library.Snapshot, recorded library.CuratedSource, keep bool, options Options) (_ library.CuratedSource, _ *CuratedUpdate, err error) {
	defer func() { err = l.folderProblem(err) }()
	ctx, cancel, err := withTimeout(ctx, options)
	if err != nil {
		return library.CuratedSource{}, nil, err
	}
	defer cancel()
	repo, err := openRepository(ctx, l.repositorySource(), options)
	if err != nil {
		return library.CuratedSource{}, nil, err
	}
	defer func() {
		if closeErr := repo.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	recordedRevision := recorded
	if !keep {
		recorded = library.CuratedSource{}
	}
	revision, kept, resolved, err := l.revision(ctx, repo, recorded, library.CuratedSource{}, false)
	if err != nil {
		return library.CuratedSource{}, nil, err
	}
	read, err := l.read(ctx, repo, revision, chosen, kept, 0)
	if err != nil {
		return library.CuratedSource{}, nil, err
	}
	// A skill the library source excludes isn't installed, so its changes aren't listed; a forked one's are listed
	// against the copy its fork is based on instead.
	changes := slices.DeleteFunc(skillChanges(&was, read), func(change SkillUpdate) bool {
		_, excluded := l.exclude[change.ID]
		_, forked := l.forks[change.ID]
		return excluded || forked
	})
	row := curatedMove(l.name, recordedRevision, revision, changes)
	row.TagMoved = row.Commit != nil && row.Commit.From != "" && resolved == rules.GitRefTag && recordedRevision.Ref.Equal(revision.Ref)
	if row.Replaced, err = repo.replacedRows(ctx, l.library, l.forks, basedOnField(l.librarySource(), l.name), l.name+":", recordedRevision.Commit, revision.Commit); err != nil {
		return library.CuratedSource{}, nil, err
	}
	if row.Commit == nil && row.PathMove == nil && len(row.Changes) == 0 && len(row.Replaced) == 0 {
		return revision, nil, nil
	}
	for i := range row.Changes {
		row.Changes[i].ID = l.name + ":" + row.Changes[i].ID
	}
	return revision, &row, nil
}

// CuratedSkillNames resolves the ref a library declares for its curated source name, or, without one, the
// repository's newest library release, as a project that uses the library would when it updates, for the library's
// maintainer. It returns, by the skill's ID in the repository, the name each skill of ids installs under, as project
// sync names it, and the skills of the repository it uses, and the same for each skill those use, which a project
// installs with them, leaving out the IDs the repository has no skill for there. It also returns the revision's name,
// such as main or release/3. It fails as retainReferences does when those skills' links name a file a project
// couldn't retain.
func CuratedSkillNames(ctx context.Context, name string, declared rules.CuratedSource, ids []string, options Options) (_ map[string]library.CuratedSkill, _ string, err error) {
	ctx, cancel, err := withTimeout(ctx, options)
	if err != nil {
		return nil, "", err
	}
	defer cancel()
	repo, err := openRepository(ctx, rules.Source{Name: name, Repository: declared.Repository, Path: declared.Path}, options)
	if err != nil {
		return nil, "", err
	}
	defer func() {
		if closeErr := repo.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	origin := curatedSource{name: name, declared: declared, maintained: true}
	defer func() { err = origin.folderProblem(err) }()
	revision, _, err := origin.resolve(ctx, repo)
	if err != nil {
		return nil, "", err
	}
	tree, err := repo.repositoryTree(ctx, revision.Commit)
	if err != nil {
		return nil, "", err
	}
	at := revisionName(revision.Release, revision.Commit)
	if !declared.Ref.IsZero() && !declared.Ref.LatestRelease() {
		at = declared.Ref.String()
	}
	folders, err := repo.installableSkillFolders(ctx, tree, !revision.NonLibrary, "the curated source "+name, at)
	if err != nil {
		return nil, "", err
	}
	result := map[string]library.CuratedSkill{}
	for pending := ids; len(pending) > 0; {
		entries := map[string]treeEntry{}
		for _, id := range pending {
			if folder, ok := folders[id]; ok {
				file := library.SkillFolderIn(folder, id) + "/" + skills.File
				entries[file] = folder[file]
			}
		}
		files, _, err := repo.readFiles(ctx, name, entries, 0)
		if err != nil {
			return nil, "", err
		}
		next := []string{}
		for _, id := range pending {
			data, ok := files[library.SkillFolderIn(files, id)+"/"+skills.File]
			if _, seen := result[id]; !ok || seen {
				continue
			}
			location := name + ":" + id + "/" + skills.File
			metadata, err := skills.ReadMetadata(data, location)
			if err != nil {
				return nil, "", err
			}
			installName, err := skills.InstallName(id, metadata, location)
			if err != nil {
				return nil, "", err
			}
			// A skill of the repository it uses has no source name; one with a source name comes from elsewhere.
			uses := []string{}
			for _, used := range metadata.SkillsUsed {
				if !strings.Contains(used, ":") {
					uses = append(uses, used)
					next = append(next, used)
				}
			}
			result[id] = library.CuratedSkill{Name: installName, Uses: uses}
		}
		pending = next
	}
	// A project that installs the skills keeps every file their links reach from the same revision, so a link the
	// revision can't satisfy fails the library's check.
	taken := map[string]map[string]treeEntry{}
	entries := map[string]treeEntry{}
	for id := range result {
		taken[id] = folders[id]
		maps.Copy(entries, folders[id])
	}
	files, _, err := repo.readFiles(ctx, name, entries, 0)
	if err != nil {
		return nil, "", err
	}
	retained := 0
	for _, data := range files {
		retained += len(data)
	}
	layout, err := repo.treeLayout(ctx, tree)
	if err != nil {
		return nil, "", err
	}
	if _, err := repo.retainReferences(ctx, referenceInput{tree: tree, origin: skillrefs.Origin{Library: !revision.NonLibrary, Layout: layout}, folders: taken, delivered: slices.Sorted(maps.Keys(taken)), files: files, retained: retained, source: "sources." + name, revision: revision.Commit}); err != nil {
		return nil, "", err
	}
	return result, at, nil
}

// curatedMove returns the preview row of the curated source name moving from the revision from, which the project
// recorded, or the zero CuratedSource for one it didn't curate from before, to the revision to, whose Commit is empty
// when the update removes the source's skills, with the changes to its skills. It leaves TagMoved to the caller,
// which knows whether to's ref named a tag.
func curatedMove(name string, from, to library.CuratedSource, changes []SkillUpdate) CuratedUpdate {
	row := CuratedUpdate{Name: name, Repository: to.Repository, Ref: to.Ref.String(), Path: to.Path, Changes: changes, Replaced: []ReplacedSkillUpdate{}}
	if from.Commit != "" && to.Commit != "" && from.Path != to.Path {
		row.PathMove = &PathMove{From: from.Path, To: to.Path}
	}
	if from.Commit == to.Commit {
		return row
	}
	row.Commit = &CommitMove{From: from.Commit, To: to.Commit}
	if from.Release != 0 && to.Release != 0 && (to.Ref.IsZero() || to.Ref.FollowsReleases()) {
		row.Release = &SharedFilesUpdate{From: from.Release, To: to.Release}
	}
	return row
}

// manifestAt returns the library path and contents of the manifest of a fetched commit, its .trailguide/library.yaml
// or else its .trailguide/config.yaml, whose contents are nil when it has neither.
func (r *repository) manifestAt(ctx context.Context, commit string) (string, []byte, error) {
	tree, err := r.repositoryTree(ctx, commit)
	if err != nil {
		return "", nil, err
	}
	name, data, _, err := r.manifest(ctx, tree)
	return name, data, err
}
