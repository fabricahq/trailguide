// Sync after a command changed only the configuration, restoring the configuration when the sync commits nothing,
// so add skill, add rule, and remove source leave the project as it was when they fail.

package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/fabricahq/trailguide/internal/filetxn"
	"github.com/fabricahq/trailguide/internal/imports"
	"github.com/fabricahq/trailguide/internal/rules"
)

// restoreTimeout bounds restoring the configuration after a failed sync, which runs even after an interrupt.
const restoreTimeout = 30 * time.Second

// syncAfterEdit syncs after a command changed the configuration from before to after. When the sync fails without
// committing anything, it restores before, even when the command was interrupted, which cancels ctx, and says so.
// change completes "the sync after ...", such as "removing the source lib", and entries lists what the command
// changed, for when the configuration can't be restored.
func syncAfterEdit(ctx context.Context, options Options, git imports.Options, before, after []byte, change, entries string) (FileChanges, error) {
	changes, err := Sync(ctx, options, git)
	if err == nil || string(after) == string(before) {
		return changes, err
	}
	var unchanged *UnchangedError
	if !errors.As(err, &unchanged) || unchanged.Recovered {
		// The sync committed files, or recovered an earlier command's, so they now follow the edit: keep it.
		return FileChanges{}, fmt.Errorf("%w; the sync after %s committed some changes, so .trailguide/config.yaml keeps them: fix the problem and run trailguide project sync", err, change)
	}
	restoreCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), restoreTimeout)
	defer cancel()
	restored, restoreErr := restoreConfiguration(restoreCtx, options, after, before)
	switch {
	case restoreErr != nil:
		return FileChanges{}, fmt.Errorf("%s; restoring .trailguide/config.yaml also failed, so it still has the changes of %s (%s): restore the file from version control, or run trailguide project sync: %w", syncProblem(err), change, entries, restoreErr)
	case !restored:
		return FileChanges{}, fmt.Errorf("%s; .trailguide/config.yaml changed while the sync after %s ran, so it was left as it is: check it, then run trailguide project sync: %w", syncProblem(err), change, err)
	}
	return FileChanges{}, &RestoredError{Err: err, Change: change}
}

// restoreConfiguration writes previous back over the configuration when it still holds written, and reports whether
// it did; it changes nothing when someone changed the configuration since.
func restoreConfiguration(ctx context.Context, options Options, written, previous []byte) (bool, error) {
	restored := false
	_, err := editProject(ctx, options, func(_ *os.Root, original []byte, _ rules.Configuration) ([]filetxn.File, error) {
		if string(original) != string(written) {
			return nil, nil
		}
		restored = true
		return []filetxn.File{{Path: configurationFile, Content: previous, Previous: original}}, nil
	})
	return restored && err == nil, err
}

// RestoredError reports a sync that failed without committing anything after a command changed the configuration,
// which the command then restored, so the project is as it was. Err is why the sync failed.
type RestoredError struct {
	Err error
	// Change completes "the sync after ...", such as "removing the source lib".
	Change string
}

// Error says why the sync failed, or that it was cancelled, and that the configuration is back as it was.
func (e *RestoredError) Error() string {
	if errors.Is(e.Err, context.Canceled) {
		return fmt.Sprintf("cancelled; the sync after %s stopped, so .trailguide/config.yaml is back as it was", e.Change)
	}
	return fmt.Sprintf("%s; the sync after %s failed, so .trailguide/config.yaml is back as it was", syncProblem(e.Err), e.Change)
}

// Unwrap returns why the sync failed, so callers still recognize its code and location.
func (e *RestoredError) Unwrap() error { return e.Err }

// syncProblem returns why a sync failed without its note that it wrote no files, which a command that changed the
// configuration replaces with what happened to it, and without a final period.
func syncProblem(err error) string {
	var unchanged *UnchangedError
	if errors.As(err, &unchanged) && err == error(unchanged) && !unchanged.Recovered {
		err = unchanged.Err
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	return strings.TrimSuffix(strings.TrimSpace(err.Error()), ".")
}
