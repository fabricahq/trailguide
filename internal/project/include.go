// Add a source's skills or rules to the project's include lists, adding the source when the project has none for
// its repository, then sync, so what add skill and add rule name is installed when they return.

package project

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fabricahq/trailguide/internal/filetxn"
	"github.com/fabricahq/trailguide/internal/imports"
	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/fabricahq/trailguide/internal/skills"
)

// IncludeTarget is one selector that add skill or add rule takes, SOURCE:SELECTOR: SOURCE is a source the project
// has, a GitHub repository written owner/name, or a Git address, and SELECTOR is a selector in that source, such as
// skills/review, recommended, practices/testing/*, or a curated skill's curated:skills/x. Include splits it, because
// where SOURCE ends depends on the project's sources.
type IncludeTarget struct {
	value string
}

// ParseIncludeTarget checks that value has the shape SOURCE:SELECTOR, a colon with text on both sides; example is a
// target for the message that refuses it.
func ParseIncludeTarget(value, example string) (IncludeTarget, error) {
	if colon := strings.Index(value, ":"); colon <= 0 || strings.HasSuffix(value, ":") {
		return IncludeTarget{}, &ValidationError{Location: "SOURCE:SELECTOR", Problem: fmt.Sprintf("expected SOURCE:SELECTOR, a source and a selector in it, such as %s", example)}
	}
	return IncludeTarget{value: value}, nil
}

// splitTarget splits value into its source and selector. A source name of config, or a GitHub owner/name, ends at
// the first colon, since a selector can hold one, as curated:skills/x does. Otherwise SOURCE is a Git address, which
// ends at the colon after its host: the first one after https://host (a port's colon, followed by digits and a
// slash, isn't), or the second in git@host:owner/name. Any other value ends at the first colon, so that
// includedSource can say it names no source: an address has :// or user@ before its first colon. It reports false
// for an address without a selector.
func splitTarget(config rules.Configuration, value string) (string, string, bool) {
	colon := strings.Index(value, ":")
	prefix := value[:colon]
	known := slices.ContainsFunc(config.Sources, func(source rules.Source) bool { return source.Name == prefix })
	address := strings.HasPrefix(value[colon:], "://") || strings.Contains(prefix, "@")
	if !known && !githubShorthand.MatchString(prefix) && address {
		start := colon + 1
		if scheme := strings.Index(value, "://"); scheme >= 0 && scheme == colon {
			start = scheme + 3
		}
		for i := start; i < len(value); i++ {
			if value[i] != ':' {
				continue
			}
			if digits := strings.IndexFunc(value[i+1:], func(r rune) bool { return r < '0' || r > '9' }); start != colon+1 && digits > 0 && value[i+1+digits] == '/' {
				continue
			}
			return value[:i], value[i+1:], true
		}
		return value, "", false
	}
	return prefix, value[colon+1:], true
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
// configuration it changed, so a failed add leaves the project as it was, apart from an initialization, which the
// error then names.
func Include(ctx context.Context, options Options, git imports.Options, kind string, targets []IncludeTarget) (IncludeResult, error) {
	result := IncludeResult{AddedSources: map[string]string{}, Included: []string{}, AlreadyIncluded: []string{}}
	if !Initialized(options.Directory) {
		// A source name can't resolve before the project has sources, so refuse it before initializing.
		for _, target := range targets {
			if source, _, ok := splitTarget(rules.Configuration{}, target.value); !ok {
				return IncludeResult{}, noSelectorError()
			} else if !strings.ContainsAny(source, "/:") {
				return IncludeResult{}, noSourceError(rules.Configuration{}, source)
			}
		}
		initialized, err := Initialize(ctx, options)
		if err != nil {
			return IncludeResult{}, err
		}
		result.Initialized = true
		// Init reports absolute paths, and sync paths relative to the Trail Guide directory, as this result does.
		relative := func(files []string) []string {
			out := []string{}
			for _, file := range files {
				if rel, err := filepath.Rel(Directory(options.Directory), file); err == nil && filepath.IsAbs(file) {
					file = filepath.ToSlash(rel)
				}
				out = append(out, file)
			}
			return out
		}
		result.Added = relative(initialized.Added)
		result.Changed = relative(initialized.Changed)
	}
	var before, after []byte
	_, err := editProject(ctx, options, func(_ *os.Root, original []byte, config rules.Configuration) ([]filetxn.File, error) {
		before, after = original, original
		names := map[string]string{}
		seen := map[string]bool{}
		for _, target := range targets {
			if seen[target.value] {
				continue
			}
			seen[target.value] = true
			source, selector, ok := splitTarget(config, target.value)
			if !ok {
				return nil, noSelectorError()
			}
			name, ok := names[source]
			if !ok {
				var added *rules.Source
				var err error
				if name, added, err = includedSource(ctx, config, source, git); err != nil {
					return nil, err
				}
				if added != nil {
					if after, err = rules.AppendConfigurationSource(after, name, *added); err != nil {
						return nil, err
					}
					if config, err = rules.ParseConfigurationYAML(after); err != nil {
						return nil, err
					}
					result.AddedSources[name] = added.Ref.String()
				}
				names[source] = name
			}
			data, included, err := rules.AddConfigurationIncludes(after, name, kind, []string{selector})
			if err != nil {
				return nil, err
			}
			after = data
			if len(included) == 0 {
				result.AlreadyIncluded = append(result.AlreadyIncluded, rules.QualifiedID(name, selector))
			}
			result.Included = append(result.Included, included...)
		}
		if string(after) == string(original) {
			return nil, nil
		}
		return []filetxn.File{{Path: configurationFile, Content: after, Previous: original}}, nil
	})
	if err != nil {
		return IncludeResult{}, initializedFirst(result, err)
	}
	changes, err := Sync(ctx, options, git)
	if err != nil {
		if string(after) != string(before) {
			// Restore even when the sync stopped because the command was interrupted, which cancels ctx.
			restoreCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			if _, restoreErr := restoreConfiguration(restoreCtx, options, after, before); restoreErr != nil {
				left := append(slices.Sorted(maps.Keys(result.AddedSources)), result.Included...)
				return IncludeResult{}, initializedFirst(result, fmt.Errorf("%w; restoring .trailguide/config.yaml also failed, so it still has what this command added (%s): run trailguide project sync, or remove those entries: %v", err, strings.Join(left, ", "), restoreErr))
			}
		}
		return IncludeResult{}, initializedFirst(result, err)
	}
	initAdded, initChanged := result.Added, result.Changed
	result.FileChanges = changes
	result.Added = append(append([]string{}, changes.Added...), initAdded...)
	if string(after) != string(before) {
		initChanged = append(initChanged, configurationFile)
	}
	for _, file := range initChanged {
		if !slices.Contains(result.Added, file) && !slices.Contains(result.Changed, file) {
			result.Changed = append(result.Changed, file)
		}
	}
	// A file init added and the sync changed is added.
	result.Changed = slices.DeleteFunc(result.Changed, func(file string) bool { return slices.Contains(result.Added, file) })
	result.Added = slices.Compact(slices.Sorted(slices.Values(result.Added)))
	if result.Added == nil {
		result.Added = []string{}
	}
	slices.Sort(result.Changed)
	return result, nil
}

// initializedFirst returns err, saying that the initialization result reports stays when it reports one, since a
// failure after it would otherwise say no files were written.
func initializedFirst(result IncludeResult, err error) error {
	if !result.Initialized {
		return err
	}
	return fmt.Errorf("trailguide project init ran first and its files stay: %s; then %w", strings.Join(append(append([]string{}, result.Added...), result.Changed...), ", "), err)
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
		return "", nil, noSourceError(config, value)
	}
	identity, err := repositoryIdentity(repository, "SOURCE:SELECTOR")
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
		return "", nil, fmt.Errorf("list the library releases of %s: %w", repository, err)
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

// noSelectorError refuses a repository named without a selector.
func noSelectorError() error {
	return &ValidationError{Location: "SOURCE:SELECTOR", Problem: "the target names a repository but no selector; write the repository, a colon, and a selector, such as fabricahq/public-library:skills/review"}
}

// noSourceError refuses value, which names no source of config and no repository.
func noSourceError(config rules.Configuration, value string) error {
	names := []string{}
	for _, source := range config.Sources {
		names = append(names, source.Name)
	}
	known := "the project has no sources yet"
	if len(names) > 0 {
		known = "the project's sources are " + strings.Join(names, ", ")
	}
	return &ValidationError{Location: "SOURCE:SELECTOR", Problem: fmt.Sprintf("%s names no source of the project and no repository (%s); write a source's name, a GitHub repository such as fabricahq/public-library, or a Git address", value, known)}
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
	if name == "" || name[0] < 'a' || name[0] > 'z' {
		name = strings.TrimSuffix("source-"+name, "-")
	}
	taken := func(candidate string) bool {
		return candidate == "local" || !skills.ValidSourceName(candidate) || slices.ContainsFunc(config.Sources, func(source rules.Source) bool { return source.Name == candidate })
	}
	candidate := name
	for i := 2; taken(candidate); i++ {
		candidate = fmt.Sprintf("%s-%d", name, i)
	}
	return candidate
}
