// Remove a source from the project, with every skills and rules entry that names it, then sync, so its skills and
// generated rules leave the project when the command returns.

package project

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/fabricahq/trailguide/internal/filetxn"
	"github.com/fabricahq/trailguide/internal/imports"
	"github.com/fabricahq/trailguide/internal/rules"
)

// RemoveSourceResult reports what RemoveSource took out of the configuration, and the files the sync changed.
type RemoveSourceResult struct {
	Source string `json:"source"`
	rules.SourceRemoval
	FileChanges
}

// RemoveSource removes the source name from the configuration, with every entry of the skills and rules sections
// that names it, and syncs, which removes its vendor snapshot, generated rules, and installed skills. A skill or
// rule of the project's own that forked one of the source's keeps its files, and is the project's own from then on.
// When the sync fails, it restores the configuration, so a failed remove leaves the project as it was.
func RemoveSource(ctx context.Context, options Options, git imports.Options, name string) (RemoveSourceResult, error) {
	result := RemoveSourceResult{Source: name}
	var before, after []byte
	_, err := editProject(ctx, options, func(_ *os.Root, original []byte, config rules.Configuration) ([]filetxn.File, error) {
		if !slices.ContainsFunc(config.Sources, func(source rules.Source) bool { return source.Name == name }) {
			return nil, unknownSourceError(config, name)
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
	changes, err := Sync(ctx, options, git)
	if err != nil {
		// Restore even when the sync stopped because the command was interrupted, which cancels ctx.
		restoreCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if _, restoreErr := restoreConfiguration(restoreCtx, options, after, before); restoreErr != nil {
			return RemoveSourceResult{}, fmt.Errorf("%w; restoring .trailguide/config.yaml also failed, so it no longer has the source %s: run trailguide project sync, or add the source back: %v", err, name, restoreErr)
		}
		return RemoveSourceResult{}, err
	}
	result.FileChanges = changes
	if !slices.Contains(result.Changed, configurationFile) && !slices.Contains(result.Added, configurationFile) {
		result.Changed = append(result.Changed, configurationFile)
		slices.Sort(result.Changed)
	}
	return result, nil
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
