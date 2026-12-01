// Remove a source from the project, with every skills and rules entry that names it, then sync, so its skills and
// generated rules leave the project when the command returns.

package project

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/fabricahq/trailguide/internal/filetxn"
	"github.com/fabricahq/trailguide/internal/imports"
	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/fabricahq/trailguide/internal/skills"
)

// restoreTimeout bounds restoring the configuration after a failed sync, which runs even after an interrupt.
const restoreTimeout = 30 * time.Second

// RemoveSourceResult reports what RemoveSource took out of the configuration, and the files the sync changed.
type RemoveSourceResult struct {
	Source string `json:"source"`
	rules.SourceRemoval
	FileChanges
}

// RemoveSource removes the source name from the configuration, with every entry of the skills and rules sections
// that names it, and syncs, which removes its vendor snapshot, generated rules, and installed skills. A skill or
// rule of the project's own that forked one of the source's keeps its files, and is the project's own from then on.
// It refuses, writing nothing, while a skill of the project's own still uses a skill or cites a rule of the source.
// When the sync fails, it restores the configuration, so a failed remove leaves the project as it was.
func RemoveSource(ctx context.Context, options Options, git imports.Options, name string) (RemoveSourceResult, error) {
	result := RemoveSourceResult{Source: name}
	var before, after []byte
	_, err := editProject(ctx, options, func(root *os.Root, original []byte, config rules.Configuration) ([]filetxn.File, error) {
		if !slices.ContainsFunc(config.Sources, func(source rules.Source) bool { return source.Name == name }) {
			return nil, unknownSourceError(config, name)
		}
		if err := requireNoOwnCitations(ctx, root, name); err != nil {
			return nil, err
		}
		data, removal, err := rules.RemoveConfigurationSource(original, name)
		if err != nil {
			return nil, err
		}
		before, after, result.SourceRemoval = original, data, removal
		return []filetxn.File{{Path: configurationFile, Content: data, Previous: original}}, nil
	})
	if err != nil {
		return RemoveSourceResult{}, err
	}
	removed := []string{"the source " + name}
	for _, entry := range result.Entries {
		removed = append(removed, entry.Field+" "+entry.Entry)
	}
	changes, err := syncAfterEdit(ctx, options, git, before, after, "removing the source "+name, strings.Join(removed, ", "))
	if err != nil {
		return RemoveSourceResult{}, err
	}
	result.FileChanges = changes
	if !slices.Contains(result.Changed, configurationFile) && !slices.Contains(result.Added, configurationFile) {
		result.Changed = append(result.Changed, configurationFile)
		slices.Sort(result.Changed)
	}
	return result, nil
}

// syncAfterEdit syncs after a command changed the configuration from before to after. When the sync fails, it
// restores before, even when the command was interrupted, which cancels ctx, and says so: change names what the
// command did, such as "removing the source lib", and entries what it changed, for when the restore fails too.
func syncAfterEdit(ctx context.Context, options Options, git imports.Options, before, after []byte, change, entries string) (FileChanges, error) {
	changes, err := Sync(ctx, options, git)
	if err == nil || string(after) == string(before) {
		return changes, err
	}
	restoreCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), restoreTimeout)
	defer cancel()
	if _, restoreErr := restoreConfiguration(restoreCtx, options, after, before); restoreErr != nil {
		return FileChanges{}, fmt.Errorf("%w; restoring .trailguide/config.yaml also failed, so it still has the changes of %s (%s): restore the file from version control, or run trailguide project sync: %v", err, change, entries, restoreErr)
	}
	return FileChanges{}, &RestoredError{Err: err, Change: change}
}

// RestoredError reports a sync that failed after a command changed the configuration, which the command then
// restored, so the project is as it was. Err is why the sync failed.
type RestoredError struct {
	Err    error
	Change string
}

// Error says why the sync failed, and that the configuration is back as it was.
func (e *RestoredError) Error() string {
	cause := e.Err
	// The sync wrote no files of its own, but the command wrote config.yaml and restored it, which this says instead.
	var unchanged *UnchangedError
	if errors.As(cause, &unchanged) && cause == error(unchanged) && !unchanged.Recovered {
		cause = unchanged.Err
	}
	return fmt.Sprintf("%s; the sync after %s failed, so .trailguide/config.yaml is back as it was", strings.TrimSuffix(strings.TrimSpace(cause.Error()), "."), e.Change)
}

// Unwrap returns why the sync failed, so callers still recognize its code and location.
func (e *RestoredError) Unwrap() error { return e.Err }

// requireNoOwnCitations refuses to remove the source name while a skill in .trailguide/skills/ names one of its
// skills in trailguide-skills-used or one of its rules in trailguide-rules-used, which the sync would then refuse.
func requireNoOwnCitations(ctx context.Context, root *os.Root, name string) error {
	tree, err := filetxn.ReadTree(ctx, root, "skills")
	if err != nil || tree == nil {
		return err
	}
	for _, file := range slices.Sorted(maps.Keys(tree.Files)) {
		if path.Base(file) != "SKILL.md" {
			continue
		}
		location := path.Join(".trailguide/skills", strings.TrimPrefix(file, "skills/"))
		metadata, err := skills.ReadMetadata(tree.Files[file], location)
		if err != nil {
			// Sync reports a skill it can't read, whether or not the source stays.
			continue
		}
		for _, used := range []struct {
			key   string
			lines []string
		}{{skills.SkillsUsedKey, metadata.SkillsUsed}, {skills.RulesUsedKey, metadata.RulesUsed}} {
			for _, line := range used.lines {
				if skills.ParseCitation(line).Source == name {
					return &ValidationError{Location: location, Problem: fmt.Sprintf("metadata.%s names %s, from the source %s, so the skill would name a source the project no longer has; remove that line, or name a skill or rule of your own, then remove the source", used.key, line, name)}
				}
			}
		}
	}
	return nil
}

// unknownSourceError refuses name, which is no source of config, listing the sources it has.
func unknownSourceError(config rules.Configuration, name string) error {
	known := "the project has no sources"
	if len(config.Sources) > 0 {
		names := []string{}
		for _, source := range config.Sources {
			names = append(names, source.Name)
		}
		known = "the project's sources are " + strings.Join(names, ", ")
	}
	return &ValidationError{Location: "NAME", Problem: "the project has no source called " + name + "; " + known}
}
