// Add a source's skills or rules to the project's include lists, adding the source when the project has none for
// its repository, then sync, so what add skill and add rule name is installed when they return.

package project

import (
	"context"
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/fabricahq/trailguide/internal/filetxn"
	"github.com/fabricahq/trailguide/internal/imports"
	"github.com/fabricahq/trailguide/internal/rules"
)

// IncludeTarget is one selector that add skill or add rule takes, SOURCE:SELECTOR: Source is a source the project
// has, a GitHub repository written owner/name, or a Git address, and Selector is a selector in that source, such as
// skills/review, recommended, or practices/testing/*.
type IncludeTarget struct {
	Source   string
	Selector string
}

// ParseIncludeTarget reads SOURCE:SELECTOR, splitting at the last colon, because a Git address can contain colons and
// a selector can't.
func ParseIncludeTarget(value, example string) (IncludeTarget, error) {
	colon := strings.LastIndex(value, ":")
	if colon <= 0 || colon == len(value)-1 {
		return IncludeTarget{}, &ValidationError{Location: value, Problem: fmt.Sprintf("expected SOURCE:SELECTOR, a source and a selector in it, such as %s", example)}
	}
	return IncludeTarget{Source: value[:colon], Selector: value[colon+1:]}, nil
}

// IncludeResult reports what Include changed: the sources it added, each with the ref it recorded, the selectors it
// added to the include list, as source:selector, the selectors the list already held, and the files the sync
// changed.
type IncludeResult struct {
	Initialized     bool              `json:"initialized"`
	AddedSources    map[string]string `json:"addedSources"`
	Included        []string          `json:"included"`
	AlreadyIncluded []string          `json:"alreadyIncluded"`
	FileChanges
}

// githubShorthand matches owner/name, the way Skillmart and GitHub write a repository.
var githubShorthand = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)

// Include adds targets to the top-level include list of kind, "skills" or "rules", and syncs. It initializes a
// repository without a configuration first, and adds a source, at ref latest-release, for each target whose source
// names a repository the project doesn't have yet, named after the repository; a repository without library releases
// fails with ref-required, asking for project add source with --ref. When the sync fails, it restores the
// configuration it changed, so a failed add leaves the project as it was, apart from an initialization.
func Include(ctx context.Context, options Options, git imports.Options, kind string, targets []IncludeTarget) (IncludeResult, error) {
	result := IncludeResult{AddedSources: map[string]string{}, Included: []string{}, AlreadyIncluded: []string{}}
	if _, err := os.Stat(path.Join(options.Directory, ".trailguide", configurationFile)); os.IsNotExist(err) {
		if _, err := Initialize(ctx, options); err != nil {
			return IncludeResult{}, err
		}
		result.Initialized = true
	}
	var before, after []byte
	_, err := editProject(ctx, options, func(_ *os.Root, original []byte, config rules.Configuration) ([]filetxn.File, error) {
		before, after = original, original
		names := map[string]string{}
		for _, target := range targets {
			name, ok := names[target.Source]
			if !ok {
				var source *rules.Source
				var err error
				if name, source, err = includedSource(ctx, config, target.Source, git); err != nil {
					return nil, err
				}
				if source != nil {
					if after, err = rules.AppendConfigurationSource(after, name, *source); err != nil {
						return nil, err
					}
					if config, err = rules.ParseConfigurationYAML(after); err != nil {
						return nil, err
					}
					result.AddedSources[name] = source.Ref.String()
				}
				names[target.Source] = name
			}
			data, added, err := rules.AddConfigurationIncludes(after, name, kind, []string{target.Selector})
			if err != nil {
				return nil, err
			}
			after = data
			if len(added) == 0 {
				result.AlreadyIncluded = append(result.AlreadyIncluded, rules.QualifiedID(name, target.Selector))
			}
			result.Included = append(result.Included, added...)
		}
		if string(after) == string(original) {
			return nil, nil
		}
		return []filetxn.File{{Path: configurationFile, Content: after, Previous: original}}, nil
	})
	if err != nil {
		return IncludeResult{}, err
	}
	changes, err := Sync(ctx, options, git)
	if err != nil {
		if string(after) != string(before) {
			if _, restoreErr := restoreConfiguration(ctx, options, after, before); restoreErr != nil {
				return IncludeResult{}, fmt.Errorf("%w; restoring .trailguide/config.yaml also failed: %v", err, restoreErr)
			}
		}
		return IncludeResult{}, err
	}
	result.FileChanges = changes
	if string(after) != string(before) && !slices.Contains(result.Changed, configurationFile) {
		result.Changed = append(result.Changed, configurationFile)
		slices.Sort(result.Changed)
	}
	return result, nil
}

// restoreConfiguration writes previous back over the configuration when it still holds written, and changes
// nothing when someone changed it since.
func restoreConfiguration(ctx context.Context, options Options, written, previous []byte) (AuthoringResult, error) {
	return editProject(ctx, options, func(_ *os.Root, original []byte, _ rules.Configuration) ([]filetxn.File, error) {
		if string(original) != string(written) {
			return nil, nil
		}
		return []filetxn.File{{Path: configurationFile, Content: previous, Previous: original}}, nil
	})
}

// includedSource returns the name of the source that value names: a source of config, or the source of config whose
// repository value names. When none has that repository, it returns a new source for it, at ref latest-release,
// named after the repository, which the caller adds.
func includedSource(ctx context.Context, config rules.Configuration, value string, git imports.Options) (string, *rules.Source, error) {
	for _, source := range config.Sources {
		if source.Name == value {
			return value, nil, nil
		}
	}
	repository := value
	if githubShorthand.MatchString(value) {
		repository = "https://github.com/" + strings.TrimSuffix(value, ".git") + ".git"
	} else if !strings.ContainsAny(value, "/:") {
		names := []string{}
		for _, source := range config.Sources {
			names = append(names, source.Name)
		}
		return "", nil, &ValidationError{Location: value, Problem: fmt.Sprintf("%s names no source of the project (%s) and no repository; write a source's name, a GitHub repository such as fabricahq/public-library, or a Git address", value, strings.Join(names, ", "))}
	}
	identity, err := repositoryIdentity(repository, value)
	if err != nil {
		return "", nil, err
	}
	for _, source := range config.Sources {
		if existing, err := repositoryIdentity(source.Repository, source.Name); err == nil && existing == identity {
			return source.Name, nil, nil
		}
	}
	newest, err := imports.NewestRelease(ctx, repository, git)
	if err != nil {
		return "", nil, err
	}
	if newest == 0 {
		return "", nil, &filetxn.Error{Code: "ref-required", Problem: fmt.Sprintf("%s has no release/<number> tags, so it isn't a library or hasn't published its first library release; add it with trailguide project add source NAME --repository %s --ref REF, naming the branch, tag, or commit to take it from, then run this command again with NAME", repository, repository)}
	}
	ref, err := ParseSourceRef("latest-release")
	if err != nil {
		return "", nil, err
	}
	return sourceName(config, repository), &rules.Source{Repository: repository, Ref: ref}, nil
}

// sourceName names a new source for repository after its last path segment, without .git or a leading dot, such as
// public-library, or after its owner for a repository named .trailguide, adding a number when the configuration has
// a source of that name.
func sourceName(config rules.Configuration, repository string) string {
	segments := strings.Split(strings.TrimSuffix(strings.TrimRight(repository, "/"), ".git"), "/")
	// afterHost drops what precedes the path in an address such as git@github.com:owner, leaving owner.
	afterHost := func(segment string) string { return segment[strings.LastIndex(segment, ":")+1:] }
	name := strings.TrimPrefix(afterHost(segments[len(segments)-1]), ".")
	if (name == "trailguide" || name == "") && len(segments) > 1 {
		name = afterHost(segments[len(segments)-2])
	}
	name = strings.ToLower(regexp.MustCompile(`[^A-Za-z0-9-]+`).ReplaceAllString(name, "-"))
	name = strings.Trim(name, "-")
	if name == "" {
		name = "source"
	}
	taken := func(candidate string) bool {
		return slices.ContainsFunc(config.Sources, func(source rules.Source) bool { return source.Name == candidate })
	}
	candidate := name
	for i := 2; taken(candidate); i++ {
		candidate = fmt.Sprintf("%s-%d", name, i)
	}
	return candidate
}
