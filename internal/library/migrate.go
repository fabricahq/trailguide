// Move a library of library schema version 2 to version 3: its rules and shared assets from .trailguide/ to rules/
// at the repository root, and its skills from their origin folders in .trailguide/skills/ to skills/src/skills/,
// with every link that moves rewritten, then build its skills.

package library

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"reflect"
	"slices"
	"strings"
	"syscall"

	"github.com/fabricahq/trailguide/internal/decode"
	"github.com/fabricahq/trailguide/internal/errs"
	"github.com/fabricahq/trailguide/internal/filetxn"
	"github.com/fabricahq/trailguide/internal/librarytree"
	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/fabricahq/trailguide/internal/skillbuild"
	"github.com/fabricahq/trailguide/internal/skillrefs"
	"github.com/fabricahq/trailguide/internal/skills"
)

// Move is one folder library migrate moves: From and To are repository paths, and Files counts what it holds.
type Move struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Files int    `json:"files"`
}

// MigrateResult is what library migrate did, or, with DryRun, would do: Moves, the folders it moves, in order;
// Rewritten, the sorted repository paths, after the move, of the files whose links it rewrote; Removed, the sorted
// repository paths of the guides it deletes, which schema 3 doesn't use, or, finishing a migration interrupted after
// it wrote library.yaml, of the nested folders it removes; Problems, each link of a skill that leaves
// the skill's folder for something its build can't copy, by the file's path after the move, which the author must
// fix before library build succeeds; Notes, each change in what projects get that moving the manifest to
// library.yaml makes, which the author should review; ConfigRemoved, that it removes .trailguide/config.yaml, since
// nothing a project reads was left in it; SchemaVersion, the library schema version the manifest declares afterwards;
// Built, what library build wrote, which is zero for a dry run or when Problems isn't empty; and Already, that the
// library was already in schema version 3, so nothing changed.
type MigrateResult struct {
	DryRun        bool     `json:"dryRun"`
	Already       bool     `json:"already"`
	Moves         []Move   `json:"moves"`
	Rewritten     []string `json:"rewritten"`
	Removed       []string `json:"removed"`
	Problems      []string `json:"problems"`
	Notes         []string `json:"notes"`
	ConfigRemoved bool     `json:"configRemoved"`
	// WorkflowUpdated reports that migrate pointed the check workflow an earlier Trail Guide wrote at library.yaml,
	// and Warnings say what to change in a check workflow it can't update, so its next check doesn't fail.
	WorkflowUpdated bool     `json:"workflowUpdated"`
	Warnings        []string `json:"warnings"`
	// Resumed reports that migrate finished a migration an earlier run stopped after it wrote library.yaml: the
	// content had moved already, and Removed lists the old folders it removes.
	Resumed bool `json:"resumed"`
	// BuildProblem is why library build failed after the migration was written, or empty when it built or didn't
	// run; the author fixes it, then runs library build.
	BuildProblem  string      `json:"buildProblem,omitempty"`
	SchemaVersion int         `json:"schemaVersion"`
	Built         BuildResult `json:"built"`
}

// Migrate moves the library in options.Directory from library schema version 2 to 3, under the writer of its Trail
// Guide directory: it moves .trailguide/rules/ to rules/, .trailguide/assets/ to rules/assets/, and each skill in
// .trailguide/skills/<origin>/<name>/, or, as a project keeps them, .trailguide/skills/<name>/, to
// skills/src/skills/<name>/, rewrites each link a moved Markdown file makes
// to a file that moves, moves the library section of .trailguide/config.yaml to .trailguide/library.yaml, as
// rules.SplitLibraryConfiguration splits it, removing config.yaml when nothing a project reads is left in it,
// removes the guides of the old folders, and builds the skills. A library section of schema 3, as Trail Guide wrote
// it before library.yaml, only moves to library.yaml, and so does one beside a library.yaml an interrupted
// migration wrote. With dryRun, it returns what it would do and writes nothing. A library whose manifest is
// library.yaml already reports Already and changes nothing. It fails with migrate-conflict when rules/,
// skills/src/, skills/dist/, or skills/README.md already exists, and when two origin folders hold skills of one
// name, and with not-a-library when the repository has neither library.yaml nor a library section. A skill link the
// build can't keep is listed in Problems, not a failure: the files still move, and the author fixes the link, then
// runs library build.
func Migrate(ctx context.Context, options Options, dryRun bool) (MigrateResult, error) {
	root, err := openLibrary(ctx, options, false)
	if err != nil {
		return MigrateResult{}, err
	}
	defer root.Close()
	dir, err := openTrailGuideDirectory(ctx, root, false)
	if err != nil {
		return MigrateResult{}, err
	}
	defer dir.Close()
	var result MigrateResult
	err = filetxn.WithWriter(ctx, dir, func(_ *filetxn.Writer) error {
		if err := requireToolVersion(ctx, root, options.ToolVersion); err != nil {
			return err
		}
		config, err := filetxn.ReadOptional(ctx, root, manifestPath)
		if err != nil {
			return err
		}
		file, err := filetxn.ReadOptional(ctx, root, libraryFilePath)
		if err != nil {
			return err
		}
		section, err := hasLibrarySection(config)
		if err != nil {
			return err
		}
		if !section {
			if file == nil {
				return failure("not-a-library", "the repository has neither "+libraryFilePath+" nor a library section in "+manifestPath+", so there's no library to migrate; run trailguide library init to make the repository a library", nil)
			}
			declared, err := rules.ParseLibraryFile(file, libraryFilePath)
			if err != nil {
				return err
			}
			result = MigrateResult{DryRun: dryRun, Already: true, SchemaVersion: declared.SchemaVersion, Moves: []Move{}, Rewritten: []string{}, Removed: []string{}, Problems: []string{}, Notes: []string{}, Warnings: []string{}, Built: unbuilt()}
			return nil
		}
		split, err := rules.SplitLibraryConfiguration(config, options.ToolVersion)
		if err != nil {
			return err
		}
		// library.yaml beside a library section is what an interrupted migration wrote, unless it was edited since,
		// or the section came back, as a merge can bring it, beside a library.yaml that moved on.
		if file != nil && !sameManifest(file, split.Library) {
			return failure("migrate-conflict", manifestPath+" has a library section, but "+libraryFilePath+" already exists and says something else, so migrating would replace it. Keep the manifest you want in "+libraryFilePath+", remove the library section from "+manifestPath+", then run trailguide library check", nil)
		}
		plan := &migration{}
		// A library of schema 3 whose manifest is still its library section, as Trail Guide wrote it before
		// library.yaml, has its content at the root already; so does a migration interrupted after it wrote
		// library.yaml, which then only splits the configuration and removes the nested folders, once it confirms
		// that their content is what it moved.
		nested := !librarytree.LayoutFor(librarytree.DeclaredSchemaVersion(config)).AtRoot()
		switch {
		case nested && file == nil:
			plan, err = planMigration(ctx, root, false)
		case nested:
			plan, err = resumedMigration(ctx, root)
		}
		if err != nil {
			return err
		}
		plan.library, plan.config, plan.notes, plan.nested = split.Library, split.Configuration, split.Notes, nested
		workflow, err := readOptionalBelow(ctx, root, checkWorkflowPath)
		if err != nil {
			return err
		}
		plan.workflow, plan.warnings = migratedWorkflow(workflow, options.ToolVersion)
		result = plan.result(dryRun)
		if dryRun {
			return nil
		}
		if err := plan.write(ctx, root); err != nil {
			return err
		}
		if len(result.Problems) > 0 {
			return nil
		}
		// The migration is written, so a build that fails, such as on a skill the move left invalid, is reported
		// beside what changed, not in its place.
		result.Built, err = buildIn(ctx, root, options.Git, options.ToolVersion)
		var failed *filetxn.Error
		var invalid errs.ValidationError
		if errors.As(err, &failed) || errors.As(err, &invalid) {
			result.BuildProblem, result.Built, err = err.Error(), unbuilt(), nil
		}
		return err
	})
	return result, err
}

// migration is the move planned for one library: the files of rules/ and skills/src/ after it, by path in each,
// with the executable ones, the files whose links it rewrote, the guides it removes, the library.yaml it writes, the
// configuration it leaves, which is nil when nothing a project reads is left in it, both nil when the manifest stays
// as it is, as when library init moves a project's content, the notes on what projects get that the split changes,
// and whether the library was in the nested layout, whose folders it removes.
type migration struct {
	moves                       []Move
	rules, sources              map[string][]byte
	rulesExecutable, executable []string
	rewritten, removed          []string
	library, config             []byte
	notes                       []string
	nested, resumed             bool
	// from maps the repository path of each file the move writes to the path it moves from.
	from map[string]string
	// workflow is the check workflow, pointed at library.yaml, or nil to leave it as it is; warnings say what to
	// change in a workflow migrate can't update.
	workflow []byte
	warnings []string
}

// nestedFolders are the folders schema 2 keeps library content in, which a migration empties and removes.
var nestedFolders = []string{librarytree.NestedLayout.RulesFolder(), librarytree.NestedLayout.AssetsFolder(), librarytree.NestedLayout.SkillsFolder()}

// planMigration reads the nested content of the library at root and plans its move, without writing anything. Unless
// resumed, for a migration that already wrote it, it fails with migrate-conflict when the root layout's folders exist.
func planMigration(ctx context.Context, root *os.Root, resumed bool) (*migration, error) {
	targets := []string{librarytree.RootLayout.RulesFolder(), skillbuild.SourceFolder, skillbuild.BuiltFolder, skillbuild.Index}
	if resumed {
		targets = nil
	}
	for _, target := range targets {
		if _, err := root.Lstat(target); err == nil {
			return nil, failure("migrate-conflict", target+" already exists, so the library's content can't move there; move or remove it, then run the command again", nil)
		} else if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			return nil, err
		}
	}
	// moved maps each file's repository path before the move to its path after it.
	moved := map[string]string{}
	content := map[string][]byte{}
	executable := map[string]bool{}
	plan := &migration{rules: map[string][]byte{}, sources: map[string][]byte{}, rulesExecutable: []string{}, executable: []string{}, rewritten: []string{}, removed: []string{}, nested: true, from: map[string]string{}}
	read := func(folder string) (*filetxn.Tree, error) {
		tree, err := filetxn.ReadTree(ctx, root, folder)
		if tree == nil || err != nil {
			return nil, err
		}
		for name, data := range tree.Files {
			content[folder+"/"+name] = data
		}
		for _, name := range tree.Executable {
			executable[folder+"/"+name] = true
		}
		return tree, nil
	}
	for _, folder := range []string{librarytree.NestedLayout.RulesFolder(), librarytree.NestedLayout.AssetsFolder()} {
		tree, err := read(folder)
		if err != nil {
			return nil, err
		}
		if tree == nil {
			continue
		}
		count := 0
		for name := range tree.Files {
			file := folder + "/" + name
			library, ok := librarytree.NestedLayout.LibraryPath(file)
			if !ok {
				// The folder's guide, .trailguide/rules/README.md, holds no library file.
				plan.removed = append(plan.removed, file)
				continue
			}
			moved[file] = librarytree.RootLayout.RepositoryPath(library)
			count++
		}
		if count > 0 {
			to := librarytree.RootLayout.RulesFolder()
			if folder == librarytree.NestedLayout.AssetsFolder() {
				to = librarytree.RootLayout.AssetsFolder()
			}
			plan.moves = append(plan.moves, Move{From: folder + "/", To: to + "/", Files: count})
		}
	}
	skillsFolder := librarytree.NestedLayout.SkillsFolder()
	tree, err := read(skillsFolder)
	if err != nil {
		return nil, err
	}
	if tree != nil {
		// owner maps each skill name to its folder, to find two origins with one name.
		owner, counts := map[string]string{}, map[string]int{}
		// direct holds each skill folder directly in skills/, as a project keeps them; a library of schema 2 keeps
		// them in origin folders.
		direct := map[string]bool{}
		for name := range tree.Files {
			if folder, ok := strings.CutSuffix(name, "/"+skills.File); ok && !strings.Contains(folder, "/") {
				direct[folder] = true
			}
		}
		for _, name := range slices.Sorted(maps.Keys(tree.Files)) {
			parts := strings.SplitN(name, "/", 3)
			var folder, skill, inside string
			switch {
			case len(parts) >= 2 && direct[parts[0]]:
				folder, skill, inside = parts[0], parts[0], strings.TrimPrefix(name, parts[0]+"/")
			case len(parts) < 3:
				// The folder's guide, and anything else outside a skill's folder, which schema 2 doesn't read either.
				plan.removed = append(plan.removed, skillsFolder+"/"+name)
				continue
			default:
				folder, skill, inside = parts[0]+"/"+parts[1], parts[1], parts[2]
			}
			if other, taken := owner[skill]; taken && other != folder {
				return nil, failure("migrate-conflict", fmt.Sprintf("%s/%s/ and %s/%s/ both hold a skill named %s, but skills/src/skills/ holds one folder per name; rename or remove one, then run the command again", skillsFolder, other, skillsFolder, folder, skill), nil)
			}
			owner[skill] = folder
			counts[folder]++
			moved[skillsFolder+"/"+name] = skillbuild.SourceFolder + "/" + skillbuild.SkillsFolder + "/" + skill + "/" + inside
		}
		for _, folder := range slices.Sorted(maps.Keys(counts)) {
			name := path.Base(folder)
			plan.moves = append(plan.moves, Move{From: skillsFolder + "/" + folder + "/", To: skillbuild.SourceFolder + "/" + skillbuild.SkillsFolder + "/" + name + "/", Files: counts[folder]})
		}
	}
	for _, from := range slices.Sorted(maps.Keys(moved)) {
		to := moved[from]
		plan.from[to] = from
		data, err := rewriteMovedLinks(from, to, content[from], moved)
		if err != nil {
			return nil, err
		}
		if string(data) != string(content[from]) {
			plan.rewritten = append(plan.rewritten, to)
		}
		if relative, ok := strings.CutPrefix(to, librarytree.RootLayout.RulesFolder()+"/"); ok {
			plan.rules[relative] = data
			if executable[from] {
				plan.rulesExecutable = append(plan.rulesExecutable, relative)
			}
		} else {
			relative := strings.TrimPrefix(to, skillbuild.SourceFolder+"/")
			plan.sources[relative] = data
			if executable[from] {
				plan.executable = append(plan.executable, relative)
			}
		}
	}
	slices.Sort(plan.rewritten)
	slices.Sort(plan.removed)
	slices.Sort(plan.rulesExecutable)
	slices.Sort(plan.executable)
	return plan, nil
}

// resumedMigration plans the rest of a migration that was interrupted after it wrote library.yaml: the nested content
// of the library at root is in rules/ and skills/src/ already, so it moves nothing and removes the nested folders,
// which Removed lists. It fails with migrate-conflict when a file the move would write isn't there with the content
// the move gives it, since the nested copy changed or the moved one did, so removing the nested folders would lose
// one of them.
func resumedMigration(ctx context.Context, root *os.Root) (*migration, error) {
	plan, err := planMigration(ctx, root, true)
	if err != nil {
		return nil, err
	}
	for folder, want := range map[string]map[string][]byte{librarytree.RootLayout.RulesFolder(): plan.rules, skillbuild.SourceFolder: plan.sources} {
		tree, err := filetxn.ReadTree(ctx, root, folder)
		if err != nil {
			return nil, err
		}
		for _, name := range slices.Sorted(maps.Keys(want)) {
			if tree == nil || !bytes.Equal(tree.Files[name], want[name]) {
				moved := folder + "/" + name
				return nil, failure("migrate-conflict", fmt.Sprintf("%s, which an earlier migration stopped after moving, doesn't match %s, which it left behind, so removing the old folders would lose one of them. Keep the version you want at %s, remove %s, then run the command again", moved, plan.from[moved], moved, plan.from[moved]), nil)
			}
		}
	}
	resumed := &migration{removed: []string{}, nested: true, resumed: true}
	for _, folder := range nestedFolders {
		if _, err := root.Lstat(folder); err == nil {
			resumed.removed = append(resumed.removed, folder+"/")
		} else if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			return nil, err
		}
	}
	return resumed, nil
}

// rewriteMovedLinks returns data, the file at repository path from that moves to to, with each relative link to a
// file or folder rewritten for where both are after the move, as moved maps repository paths, keeping a folder
// link's trailing slash. A link to a file that doesn't
// move keeps its target. In a rule, group, or shared asset, a link that starts with / names a path in .trailguide/,
// and after the move names it from the repository root, where schema 3 resolves such links. A file that isn't
// Markdown is returned as it is.
func rewriteMovedLinks(from, to string, data []byte, moved map[string]string) ([]byte, error) {
	if !skillrefs.IsMarkdown(from) {
		return data, nil
	}
	text := string(data)
	start := rules.MarkdownBodyStart(text)
	destinations, err := rules.MarkdownDestinations(text[start:])
	if err != nil {
		return nil, failure("invalid-link", from+": its links can't be located in the Markdown, so they can't be moved: "+err.Error(), nil)
	}
	var out []byte
	last := 0
	for _, destination := range destinations {
		target, suffix, local, err := rules.RelativeTarget(destination.Value, from)
		if err != nil || !local || strings.HasPrefix(destination.Value, "#") || strings.HasPrefix(destination.Value, "?") {
			continue
		}
		absolute := strings.HasPrefix(destination.Value, "/")
		if absolute {
			// In the nested layout, a link from / names a path in the Trail Guide directory.
			target = librarytree.Directory + "/" + target
		}
		after := target
		if next, moves := movedPath(target, moved); moves {
			after = next
		}
		if !absolute {
			// A link whose text still names its target from the new place, such as one to a file that moves with
			// it, keeps its text, so the move changes no bytes it doesn't have to.
			if kept, _, _, err := rules.RelativeTarget(destination.Value, to); err == nil && kept == after {
				continue
			}
		}
		value := rules.RelativeLink(to, after)
		if absolute {
			value = "/" + rules.EncodeLinkPath(after)
		}
		if strings.HasSuffix(strings.TrimSuffix(destination.Value, suffix), "/") && !strings.HasSuffix(value, "/") {
			value += "/"
		}
		value += suffix
		if value == destination.Value {
			continue
		}
		out = append(out, data[last:start+destination.Start]...)
		out = append(out, rules.EscapeDestination(value)...)
		last = start + destination.End
	}
	if out == nil {
		return data, nil
	}
	return append(out, data[last:]...), nil
}

// result returns what the migration does, as MigrateResult reports it, with the problems the moved skills' build
// would report.
func (m *migration) result(dryRun bool) MigrateResult {
	result := MigrateResult{DryRun: dryRun, Moves: m.moves, Rewritten: m.rewritten, Removed: m.removed, Problems: []string{}, Notes: m.notes, ConfigRemoved: m.config == nil, WorkflowUpdated: m.workflow != nil, Warnings: m.warnings, Resumed: m.resumed, SchemaVersion: librarytree.RootLayoutSchema, Built: unbuilt()}
	for _, list := range []*[]string{&result.Rewritten, &result.Removed, &result.Notes, &result.Warnings} {
		if *list == nil {
			*list = []string{}
		}
	}
	if result.Moves == nil {
		result.Moves = []Move{}
	}
	if len(m.sources) > 0 {
		_, problems := skillbuild.Build(skillbuild.Tree{Files: m.sources, Executable: m.executable})
		for _, problem := range problems {
			result.Problems = append(result.Problems, problem.Location+": "+problem.Problem)
		}
	}
	return result
}

// write makes the migration in root: it writes rules/ and skills/src/, then library.yaml, if the migration has one,
// then the check workflow, if it changes, then removes the nested folders, then writes the configuration, removing it
// when nothing is left in it. An interruption before library.yaml's
// write leaves the old content to migrate again once the new folders are removed; one after it leaves a migration
// that a second run finishes.
func (m *migration) write(ctx context.Context, root *os.Root) error {
	if len(m.rules) > 0 {
		if err := filetxn.ReplaceTree(ctx, root, librarytree.RootLayout.RulesFolder(), m.rules, m.rulesExecutable); err != nil {
			return err
		}
	}
	if len(m.sources) > 0 {
		if err := root.MkdirAll(path.Dir(skillbuild.SourceFolder), 0o755); err != nil {
			return err
		}
		if err := filetxn.ReplaceTree(ctx, root, skillbuild.SourceFolder, m.sources, m.executable); err != nil {
			return err
		}
	}
	if m.library != nil {
		if err := filetxn.ReplaceFile(ctx, root, libraryFilePath, m.library); err != nil {
			return err
		}
	}
	// The workflow goes before the configuration, whose library section a second run looks for to finish.
	if m.workflow != nil {
		if err := filetxn.ReplaceFile(ctx, root, checkWorkflowPath, m.workflow); err != nil {
			return err
		}
	}
	// The old folders go before the configuration too, so a run interrupted before it finishes leaves the
	// section that tells a second run to finish.
	if m.nested {
		for _, folder := range nestedFolders {
			if err := root.RemoveAll(folder); err != nil {
				return err
			}
		}
	}
	if m.library == nil {
		return nil
	}
	if m.config != nil {
		return filetxn.ReplaceFile(ctx, root, manifestPath, m.config)
	}
	if err := root.Remove(manifestPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// movedPath returns where target, a repository path, is after the move moved maps: the file's new path, or, for a
// folder whose files move, the folder they move to. It reports false when target doesn't move.
func movedPath(target string, moved map[string]string) (string, bool) {
	if next, ok := moved[target]; ok {
		return next, true
	}
	for _, from := range slices.Sorted(maps.Keys(moved)) {
		if rest, inside := strings.CutPrefix(from, target+"/"); inside {
			if folder, ok := strings.CutSuffix(moved[from], "/"+rest); ok {
				return folder, true
			}
		}
	}
	return "", false
}

// legacyWorkflowVersion is the line of the check workflow that Trail Guide wrote before library.yaml, which reads
// minTrailguideVersion from config.yaml, and workflowVersion the lines it writes now, which read it from the manifest.
const (
	legacyWorkflowVersion = "          version=$(yq -r '.minTrailguideVersion // \"\"' .trailguide/config.yaml)\n"
	workflowVersion       = "          manifest=.trailguide/library.yaml\n          [[ -f \"$manifest\" ]] || manifest=.trailguide/config.yaml\n          version=$(yq -r '.minTrailguideVersion // \"\"' \"$manifest\")\n"
)

// migratedWorkflow returns workflow, the library's check workflow, or nil for none, with the line that reads
// minTrailguideVersion from config.yaml, as an earlier Trail Guide wrote it, reading it from library.yaml instead, or
// nil when it has no such line. For a workflow that pins a release older than running, or reads config.yaml some
// other way, it returns a warning instead, naming running, this build's version, as the release to install when it's a release.
func migratedWorkflow(workflow []byte, running string) ([]byte, []string) {
	switch {
	case workflow == nil:
		return nil, nil
	case bytes.Contains(workflow, []byte(legacyWorkflowVersion)):
		return bytes.Replace(workflow, []byte(legacyWorkflowVersion), []byte(workflowVersion), 1), nil
	}
	if match := pinnedWorkflowVersion.FindSubmatch(workflow); match != nil {
		release := "a release that reads library.yaml"
		if version, ok := rules.ReleaseVersion(running); ok {
			// A pin at this release or a later one reads library.yaml already.
			if pinned, ok := rules.ReleaseVersion(string(match[1])); ok && pinned.Compare(version) >= 0 {
				return nil, nil
			}
			release = version.String()
		}
		return nil, []string{fmt.Sprintf("%s installs trailguide %s, which can't read library.yaml, so its next check fails; change its version=%s line to install %s.", checkWorkflowPath, match[1], match[1], release)}
	}
	if bytes.Contains(workflow, []byte(manifestPath)) && !bytes.Contains(workflow, []byte(libraryFilePath)) {
		return nil, []string{checkWorkflowPath + " reads " + manifestPath + ", which no longer holds the library's manifest; read minTrailguideVersion from " + libraryFilePath + " instead."}
	}
	return nil, nil
}

// sameManifest reports whether a and b, two library.yaml files, declare the same, apart from minTrailguideVersion,
// comments, and formatting. A file that doesn't parse is the same as none.
func sameManifest(a, b []byte) bool {
	values := [2]map[string]any{}
	for i, text := range [][]byte{a, b} {
		_, data, err := decode.YAML(text, libraryFilePath)
		if err != nil || json.Unmarshal(data, &values[i]) != nil {
			return false
		}
		delete(values[i], rules.MinimumVersionField)
	}
	return reflect.DeepEqual(values[0], values[1])
}

// hasLibrarySection reports whether config, a configuration, or nil for none, holds a library section, the manifest
// of library schema version 2. It fails when config isn't YAML.
func hasLibrarySection(config []byte) (bool, error) {
	if config == nil {
		return false, nil
	}
	_, data, err := decode.YAML(config, manifestPath)
	if err != nil {
		return false, err
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return false, nil
	}
	_, ok := fields["library"]
	return ok, nil
}

// requireNoLibrarySection fails with invalid-library when the configuration of the library at root, whose manifest is
// library.yaml, still has a library section, which nothing reads, as an interrupted migration or a hand edit leaves
// it.
func requireNoLibrarySection(ctx context.Context, root *os.Root) error {
	config, err := readOptionalBelow(ctx, root, manifestPath)
	if err != nil {
		return err
	}
	// A configuration that isn't YAML is the project's to fix, which project commands report; it holds no section.
	if section, _ := hasLibrarySection(config); !section {
		return nil
	}
	return failure("invalid-library", manifestPath+" still has a library section, but from library schema version 3 on the library's manifest is "+libraryFilePath+", and nothing reads that section. Run trailguide library migrate to finish moving it, or remove the section", nil)
}
