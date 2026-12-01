// Initialize library repositories and publish authored definitions without replacing existing content.

package library

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/fabricahq/trailguide/internal/filetxn"
	"github.com/fabricahq/trailguide/internal/gitexec"
	"github.com/fabricahq/trailguide/internal/librarytree"
	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/fabricahq/trailguide/internal/skills"
	"github.com/fabricahq/trailguide/trailguide"
)

// AuthoringResult lists the absolute paths of the library files an operation created and changed, and any
// post-commit cleanup warnings.
type AuthoringResult struct {
	Added   []string `json:"added"`
	Changed []string `json:"changed"`
	// LicenseDeclared describes the manifest after initialization, and HasGroups whether the library already had a
	// technology or practice group.
	LicenseDeclared bool     `json:"-"`
	HasGroups       bool     `json:"-"`
	Warnings        []string `json:"warnings"`
	// Moved lists the folders library init moved from where a project keeps its own rules and skills to where a
	// library keeps them, when it made an existing project a library; it is empty otherwise. Problems lists the
	// moved skills' links the build can't keep, as MigrateResult does.
	Moved    []Move   `json:"moved,omitempty"`
	Problems []string `json:"problems,omitempty"`
}

// Written returns every path the operation wrote: its created files, then its changed ones.
func (r AuthoringResult) Written() []string { return append(slices.Clone(r.Added), r.Changed...) }

// Options locates the library itself, independently of any consumer project.
type Options struct {
	Directory string
	// ToolVersion is this build's version. Commands fail with upgrade-required when the library's minTrailguideVersion
	// is newer; a development or prerelease build, or an empty one, skips the check. Initialize also records it and
	// fails unless it's a complete version.
	ToolVersion string
	// Git runs Git in the library's own repository, to read its library releases; zero values use Git from PATH.
	Git gitexec.Options
	// Curated reads the sources the library curates skills from, so check can find their skills; nil leaves them
	// unchecked.
	Curated CuratedReader
	// ReadSkill reads a skill from a source the library declares, which a fork copies.
	ReadSkill SkillReader
	// Forks compares the skills the library forked with the sources it forked them from, so check and release can
	// list what the sources changed; nil leaves them uncompared.
	Forks ForkReader
}

// Terms contains publisher-supplied text; nil Notice omits a notice while an empty value preserves an empty file.
type Terms struct {
	SPDXExpression string
	License        string
	Notice         *string
}

// RuleOptions distinguishes an explicit body from a marked canonical draft in an existing group.
type RuleOptions struct {
	Options
	Body *string
}

// libraryReadme introduces publisher workflows; CLI tests execute its command examples.
//
//go:embed library-guide.md
var libraryReadme string

// checkWorkflow runs trailguide library check on pull requests, with the release the repository's
// minTrailguideVersion names, or the latest release when it names none.
//
//go:embed check-workflow.yml
var checkWorkflow []byte

// checkWorkflowPath is the GitHub Actions workflow library init writes.
const checkWorkflowPath = ".github/workflows/trailguide.yml"

// pinnedWorkflowVersion matches the install step line of a check workflow that a release build of an earlier trailguide
// wrote, which pins the release it installs.
var pinnedWorkflowVersion = regexp.MustCompile(`(?m)^[ \t]*version=([0-9]+\.[0-9]+\.[0-9]+)[ \t]*$`)

// CheckWorkflowRelease returns the Trail Guide release that the check workflow in the repository at root installs,
// reporting false when the repository has no check workflow or its workflow pins no release, such as one that
// installs the release minTrailguideVersion names.
func CheckWorkflowRelease(ctx context.Context, root *os.Root) (rules.ToolVersion, bool, error) {
	data, err := readOptionalBelow(ctx, root, checkWorkflowPath)
	if err != nil || data == nil {
		return rules.ToolVersion{}, false, err
	}
	match := pinnedWorkflowVersion.FindSubmatch(data)
	if match == nil {
		return rules.ToolVersion{}, false, nil
	}
	version, ok := rules.ReleaseVersion(string(match[1]))
	return version, ok, nil
}

// CheckWorkflowRaiseWarning returns the warning that a raise of the repository's minTrailguideVersion to raised
// leaves its check workflow, which installs installed, refusing the library, so its next check fails.
func CheckWorkflowRaiseWarning(installed, raised rules.ToolVersion) string {
	return fmt.Sprintf("%s installs trailguide %s, which refuses this repository once minTrailguideVersion is %s, so its next check fails; change its version=%s line to version=%s.", checkWorkflowPath, installed, raised, installed, raised)
}

// openLibrary opens the library repository's root, enforcing the same final-root no-link policy as project
// authoring. It fails, closing the root, when the repository is in the library layout before version 2 or keeps
// its Trail Guide directory under the name Code Rules used.
func openLibrary(ctx context.Context, options Options, create bool) (*os.Root, error) {
	directory := options.Directory
	if directory == "" {
		directory = "."
	}
	var root *os.Root
	var err error
	if create {
		root, err = filetxn.Create(ctx, directory)
	} else {
		root, err = filetxn.Open(ctx, directory)
	}
	if errors.Is(err, os.ErrNotExist) && !create {
		return nil, failure("needs-init", directory+": missing library directory; run trailguide library init first", err)
	}
	if err != nil {
		return nil, err
	}
	if err := requireLibraryLayout(ctx, root); err != nil {
		root.Close()
		return nil, err
	}
	if err := requireCurrentDirectory(root); err != nil {
		root.Close()
		return nil, err
	}
	if err := requireToolVersion(ctx, root, options.ToolVersion); err != nil {
		root.Close()
		return nil, err
	}
	return root, nil
}

// editIn is filetxn.EditIn, except that prepare runs only once requireToolVersion accepts version for the
// configuration as the writer found it, after recovering an interrupted command, which can restore a configuration
// that requires a newer release.
func editIn(ctx context.Context, writer, root *os.Root, version string, prepare func() ([]filetxn.File, error)) (filetxn.Changes, error) {
	return filetxn.EditIn(ctx, writer, root, func() ([]filetxn.File, error) {
		if err := requireToolVersion(ctx, root, version); err != nil {
			return nil, err
		}
		return prepare()
	})
}

// requireToolVersion fails with upgrade-required when rules.UpgradeRequired refuses version, this build's version, for
// the library's configuration, before anything else reads the configuration, whose fields this version may not know.
func requireToolVersion(ctx context.Context, root *os.Root, version string) error {
	data, err := filetxn.ReadOptional(ctx, root, manifestPath)
	if err != nil {
		return err
	}
	if problem, required := rules.UpgradeRequired(data, version); required {
		return failure("upgrade-required", problem, nil)
	}
	return nil
}

// manifestPath is where the manifest lives in the library's repository.
var manifestPath = librarytree.RepositoryPath(librarytree.Manifest)

// declaredTerms validates the configuration in manifest, which must have a library section, before reading the
// contained term files it declares, using planned bytes, by library path, during initialization. The returned
// inventory holds the manifest and terms by library path.
func declaredTerms(ctx context.Context, root *os.Root, manifest []byte, planned map[string][]byte) (map[string][]byte, *trailguide.LicenseDeclaration, error) {
	declaration, err := rules.ParseLibraryManifest(manifest, manifestPath)
	if err != nil {
		return nil, nil, err
	}
	if declaration == nil {
		return nil, nil, failure("needs-init", manifestPath+" has no library section, so this repository isn't a library; run trailguide library init to add one", nil)
	}
	inventory := map[string][]byte{librarytree.Manifest: manifest}
	for _, name := range rules.LicensePaths(declaration.License) {
		data, ok := planned[name]
		if !ok {
			file := librarytree.RepositoryPath(name)
			if err = checkParents(root, file); err != nil {
				return nil, nil, err
			}
			data, err = filetxn.ReadOptional(ctx, root, file)
			if err != nil {
				return nil, nil, err
			}
			if data == nil {
				return nil, nil, failure("missing-license", file+": missing declared license or notice", nil)
			}
		}
		inventory[name] = data
	}
	return inventory, declaration.License, nil
}

// checkParents refuses observed symlinks in every term-file parent without traversing unrelated repository files.
func checkParents(root *os.Root, name string) error {
	parts := strings.Split(name, "/")
	for i := 1; i < len(parts); i++ {
		prefix := strings.Join(parts[:i], "/")
		info, err := root.Lstat(prefix)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return failure("unsafe-path", prefix+": expected directories without symlinks", nil)
		}
	}
	return nil
}

// libraryManifest requires an initialized manifest and valid declared terms.
func libraryManifest(ctx context.Context, root *os.Root) (map[string][]byte, *trailguide.LicenseDeclaration, error) {
	data, err := readOptionalBelow(ctx, root, manifestPath)
	if err != nil {
		return nil, nil, err
	}
	if data == nil {
		return nil, nil, failure("needs-init", "missing "+manifestPath+"; run trailguide library init first", nil)
	}
	return declaredTerms(ctx, root, data, nil)
}

// defaultLibraryName returns the library name folder, the library folder's name, suggests: in lowercase, with each
// run of other characters than letters and digits as one hyphen, and without leading digits and hyphens or a
// trailing hyphen, such as acme-rules for Acme_Rules. A folder whose name leaves nothing, or leaves local, which
// names a project's own skills, suggests library.
func defaultLibraryName(folder string) string {
	var name strings.Builder
	for _, r := range strings.ToLower(folder) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9' && name.Len() > 0:
			name.WriteRune(r)
		case name.Len() > 0 && !strings.HasSuffix(name.String(), "-"):
			name.WriteByte('-')
		}
	}
	result := strings.TrimSuffix(name.String(), "-")
	if !skills.ValidSourceName(result) || result == skills.LocalOrigin {
		return "library"
	}
	return result
}

// Initialize creates missing scaffolding and explicit terms without overwriting existing terms, README, or check
// workflow. It adds a library section to .trailguide/config.yaml, creating the configuration when it's missing and
// keeping an existing one's sources and comments; an existing library section stays unchanged. The new section's
// name is name, or, when name is empty, the library folder's name when that is a valid library name. A new
// configuration from a release build records options.ToolVersion as its minTrailguideVersion. The workflow installs
// the release that minTrailguideVersion names when it runs, so it follows the raises project update makes, or the
// latest release when the configuration names none, as one a development build wrote doesn't.
func Initialize(ctx context.Context, options Options, name string, terms *Terms) (AuthoringResult, error) {
	if err := requireCompleteVersion(options.ToolVersion); err != nil {
		return AuthoringResult{}, err
	}
	root, err := openLibrary(ctx, options, true)
	if err != nil {
		return AuthoringResult{}, err
	}
	defer root.Close()
	dir, err := openTrailGuideDirectory(ctx, root, true)
	if err != nil {
		return AuthoringResult{}, err
	}
	defer dir.Close()
	var license *trailguide.LicenseDeclaration
	// created reports that the configuration had no library section, so the repository becomes a library now.
	created := false
	changes, err := editIn(ctx, dir, root, options.ToolVersion, func() ([]filetxn.File, error) {
		var files []filetxn.File
		existing, err := filetxn.ReadOptional(ctx, root, manifestPath)
		if err != nil {
			return nil, err
		}
		manifest := existing
		var declared *rules.Library
		if existing != nil {
			if declared, err = rules.ParseLibraryManifest(existing, manifestPath); err != nil {
				return nil, err
			}
		}
		if declared != nil && terms != nil {
			return nil, failure("already-initialized", manifestPath+" already has a library section; edit its license declaration there", nil)
		}
		planned := map[string][]byte{}
		created = declared == nil
		if created && requireNoNestedContent(root) != nil {
			// Planning the move of the project's own content first keeps a move that can't happen from writing a
			// library section that would leave that content behind.
			if _, err := planMigration(ctx, root); err != nil {
				return nil, err
			}
		}
		if declared == nil {
			// A struct keeps schemaVersion first in the section, where a map would sort it after license.
			if name == "" {
				name = defaultLibraryName(filepath.Base(root.Name()))
			}
			section := struct {
				SchemaVersion int            `yaml:"schemaVersion"`
				Name          string         `yaml:"name"`
				License       map[string]any `yaml:"license,omitempty"`
			}{SchemaVersion: trailguide.LibrarySchemaVersion, Name: name}
			if terms != nil {
				notices := []string{}
				if terms.Notice != nil {
					notices = append(notices, "NOTICE.md")
				}
				section.License = map[string]any{"spdxExpression": terms.SPDXExpression, "file": "LICENSE.md", "notices": notices}
			}
			if existing == nil {
				minimum := ""
				if version, release := rules.ReleaseVersion(options.ToolVersion); release {
					minimum = version.String()
				}
				manifest, err = yamlText(struct {
					SchemaVersion  int            `yaml:"schemaVersion"`
					MinimumVersion string         `yaml:"minTrailguideVersion,omitempty"`
					Sources        map[string]any `yaml:"sources"`
					Library        any            `yaml:"library"`
				}{2, minimum, map[string]any{}, section})
			} else {
				manifest, err = rules.AppendConfigurationLibrary(existing, section)
			}
			if err != nil {
				return nil, err
			}
			files = append(files, filetxn.File{Path: manifestPath, Content: manifest, Previous: existing})
		}
		if terms != nil {
			planned["LICENSE.md"] = []byte(terms.License)
			files = append(files, filetxn.File{Path: "LICENSE.md", Content: planned["LICENSE.md"]})
			if terms.Notice != nil {
				planned["NOTICE.md"] = []byte(*terms.Notice)
				files = append(files, filetxn.File{Path: "NOTICE.md", Content: planned["NOTICE.md"]})
			}
		}
		_, license, err = declaredTerms(ctx, root, manifest, planned)
		if err != nil {
			return nil, err
		}
		readme, err := filetxn.ReadOptional(ctx, root, "README.md")
		if err != nil {
			return nil, err
		}
		if readme == nil {
			files = append(files, filetxn.File{Path: "README.md", Content: []byte(libraryReadme)})
		}
		existingWorkflow, err := readOptionalBelow(ctx, root, checkWorkflowPath)
		if err != nil {
			return nil, err
		}
		if existingWorkflow == nil {
			files = append(files, filetxn.File{Path: checkWorkflowPath, Content: checkWorkflow})
		}
		return files, nil
	})
	if err != nil {
		return AuthoringResult{}, err
	}
	result, err := authoringResult(changes, err)
	result.LicenseDeclared = license != nil
	if created {
		// A project's own rules and skills become the new library's, where schema 3 keeps them.
		if moveErr := filetxn.WithWriter(ctx, dir, func(_ *filetxn.Writer) error {
			if requireNoNestedContent(root) == nil {
				return nil
			}
			plan, err := planMigration(ctx, root)
			if err != nil {
				return err
			}
			moved := plan.result(false)
			if err := plan.write(ctx, root); err != nil {
				return err
			}
			result.Moved, result.Problems = moved.Moves, moved.Problems
			if len(moved.Problems) == 0 {
				_, err = buildIn(ctx, root, options.Git)
			}
			return err
		}); moveErr != nil {
			return AuthoringResult{}, unfinishedMove(moveErr)
		}
	}
	layout, layoutErr := readLayout(ctx, root)
	if layoutErr != nil {
		return AuthoringResult{}, layoutErr
	}
	for _, group := range []string{"practices", "techs"} {
		if entries, readErr := fs.ReadDir(root.FS(), layout.RepositoryPath(group)); readErr == nil && len(entries) > 0 {
			result.HasGroups = true
		}
	}
	return result, err
}

// unfinishedMove returns err, which stopped library init moving a project's own rules and skills after it wrote the
// library section, saying what init left and how to finish, with err's code.
func unfinishedMove(err error) error {
	const left = "library init wrote the library section, then couldn't move the project's own rules and skills: "
	const finish = ". Finish the move by hand, as trailguide library check explains"
	var coded *filetxn.Error
	if errors.As(err, &coded) {
		return failure(coded.Code, left+coded.Problem+finish, coded.Cause)
	}
	return fmt.Errorf("%s%w%s", left, err, finish)
}

// requireCompleteVersion fails with invalid-version unless version, the running build's, is a complete semantic
// version without a v prefix, such as 0.2.0 or 0.0.0-development.
func requireCompleteVersion(version string) error {
	if canonical, err := rules.TagVersion(version, "version"); err != nil || canonical != version {
		return failure("invalid-version", "Trail Guide version "+strconv.Quote(version)+" is not a complete semantic version", err)
	}
	return nil
}

// readOptionalBelow reads a file whose parent directories may be missing; nil means the file is absent.
// Observed symlinks in its parents fail.
func readOptionalBelow(ctx context.Context, root *os.Root, name string) ([]byte, error) {
	if err := checkParents(root, name); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return filetxn.ReadOptional(ctx, root, name)
}

// editLibrary revalidates manifest and the target category under the writer of the Trail Guide directory before
// publication; prepare returns files by repository path, which layout, the manifest's, places.
func editLibrary(ctx context.Context, options Options, group string, prepare func(*os.Root, librarytree.Layout) ([]filetxn.File, error)) (AuthoringResult, error) {
	root, err := openLibrary(ctx, options, false)
	if err != nil {
		return AuthoringResult{}, err
	}
	defer root.Close()
	dir, err := openTrailGuideDirectory(ctx, root, false)
	if err != nil {
		return AuthoringResult{}, err
	}
	defer dir.Close()
	changes, err := editIn(ctx, dir, root, options.ToolVersion, func() ([]filetxn.File, error) {
		manifest, _, err := libraryManifest(ctx, root)
		if err != nil {
			return nil, err
		}
		layout := librarytree.ManifestLayout(manifest[librarytree.Manifest])
		if _, err := filetxn.ReadTree(ctx, root, layout.RepositoryPath(strings.Split(group, "/")[0])); err != nil {
			return nil, err
		}
		return prepare(root, layout)
	})
	return authoringResult(changes, err)
}

// AddGroup creates complete metadata without changing existing library content.
func AddGroup(ctx context.Context, id string, metadata trailguide.GroupMetadata, options Options) (AuthoringResult, error) {
	if err := librarytree.ValidateGroupID(id, "group"); err != nil {
		return AuthoringResult{}, err
	}
	data, err := rules.RenderGroup(metadata)
	if err != nil {
		return AuthoringResult{}, err
	}
	return editLibrary(ctx, options, id, func(root *os.Root, layout librarytree.Layout) ([]filetxn.File, error) {
		if err := checkNewGroup(ctx, root, layout, id); err != nil {
			return nil, err
		}
		return groupFiles(layout, id, data), nil
	})
}

// hasGroupMetadata validates an existing group definition without creating it.
func hasGroupMetadata(ctx context.Context, root *os.Root, layout librarytree.Layout, id string) (bool, error) {
	file := layout.RepositoryPath(id + "/_group.yaml")
	if err := checkParents(root, file); err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	data, err := filetxn.ReadOptional(ctx, root, file)
	if err != nil || data == nil {
		return false, err
	}
	_, err = trailguide.ParseGroupMetadata(data, id)
	return err == nil, err
}

// AddRule creates supplied guidance or a marked unfinished canonical draft, in an existing group.
func AddRule(ctx context.Context, id string, metadata rules.RuleMetadata, options RuleOptions) (AuthoringResult, error) {
	group, err := librarytree.GroupFromPath(id+".md", "rule")
	if err != nil {
		return AuthoringResult{}, err
	}
	data, err := rules.RenderRule(id, metadata, options.Body)
	if err != nil {
		return AuthoringResult{}, err
	}
	return editLibrary(ctx, options.Options, group, func(root *os.Root, layout librarytree.Layout) ([]filetxn.File, error) {
		if err := checkNewRule(ctx, root, layout, id, options.Options); err != nil {
			return nil, err
		}
		return []filetxn.File{{Path: layout.RepositoryPath(id + ".md"), Content: data}}, nil
	})
}

// authoringResult returns published paths and cleanup warnings only after a successful write.
func authoringResult(changes filetxn.Changes, err error) (AuthoringResult, error) {
	if err != nil {
		return AuthoringResult{}, err
	}
	return AuthoringResult{Added: changes.Added, Changed: changes.Changed, Warnings: changes.Warnings}, nil
}

func yamlText(value any) ([]byte, error) {
	var out bytes.Buffer
	e := yaml.NewEncoder(&out)
	e.SetIndent(2)
	if err := e.Encode(value); err != nil {
		return nil, err
	}
	return out.Bytes(), e.Close()
}

// depthWords names the number of directories between a group's folder and the repository root, by count.
var depthWords = map[int]string{2: "two", 3: "three", 4: "four", 5: "five", 6: "six"}

func failure(code, problem string, cause error) error {
	return &filetxn.Error{Code: code, Problem: problem, Cause: cause}
}

// groupFiles returns the files of the new group id, in the folder layout places it in: its metadata and its guide.
func groupFiles(layout librarytree.Layout, id string, metadata []byte) []filetxn.File {
	directory := layout.RepositoryPath(id)
	instructions := fmt.Sprintf("## Add or edit rules\n\nRun commands from the repository root, %s directories above this folder.\nUse `trailguide library add rule %s/<rule-name>` to add a rule; run `trailguide library add rule --help` for metadata and body options.\nEdit existing rule files directly, then run `trailguide library check`. Resolve errors before committing or publishing the library.\n\nA consuming project selects this group in its configuration and runs sync. Its .trailguide/_managed/generated/RULES.md identifies the adopted rules after exclusions and replacements.\n", depthWords[strings.Count(directory, "/")+1], id)
	return []filetxn.File{{Path: path.Join(directory, "_group.yaml"), Content: metadata}, {Path: path.Join(directory, "README.md"), Content: rules.GroupGuide(id, instructions)}}
}
