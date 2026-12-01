// Package gitfixture supplies disposable real Git repositories for tests and the development lab.
package gitfixture

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/fabricahq/trailguide/internal/librarytree"
)

// Fixture owns a local repository and a private SSH transport that runs Git upload-pack or receive-pack over stdio,
// so clients can fetch with partial-clone filters and push. Clients use Git protocol version 2, as with GitHub, so
// they can fetch objects by ID, including the blobs a partial clone omits. No listener, external network, user Git
// configuration, or process-wide environment change is needed.
type Fixture struct {
	Directory    string
	Repository   string
	FirstCommit  string
	LatestCommit string
	GitPath      string
	Environment  []string
}

// New creates two real commits, a lightweight v1.0.0 tag, and an annotated v1.2.0 tag.
func New(ctx context.Context, files map[string][]byte) (_ *Fixture, err error) {
	executable, err := exec.LookPath("git")
	if err != nil {
		return nil, fmt.Errorf("fixture requires Git: %w", err)
	}
	executable, err = filepath.Abs(executable)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "trailguide-git-fixture-*")
	if err != nil {
		return nil, err
	}
	f := &Fixture{Directory: dir, Repository: "git@fixture.invalid:rules", GitPath: executable}
	defer func() {
		if err != nil {
			err = errors.Join(err, f.Close())
		}
	}()
	home := filepath.Join(dir, "home")
	repo := filepath.Join(dir, "repository")
	for _, name := range []string{home, repo} {
		if err := os.Mkdir(name, 0700); err != nil {
			return nil, err
		}
	}
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		if !strings.HasPrefix(key, "GIT_") && key != "HOME" && key != "XDG_CONFIG_HOME" {
			f.Environment = append(f.Environment, item)
		}
	}
	f.Environment = append(f.Environment, "HOME="+home, "XDG_CONFIG_HOME="+home, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=Fixture", "GIT_AUTHOR_EMAIL=fixture@example.invalid", "GIT_COMMITTER_NAME=Fixture", "GIT_COMMITTER_EMAIL=fixture@example.invalid", "GIT_TERMINAL_PROMPT=0")
	if _, err = f.Command(ctx, "init", "--quiet", "--template=", "--initial-branch=main"); err != nil {
		return nil, err
	}
	// Accept pushes to the checked-out main branch by updating the fixture's working tree too.
	if _, err = f.Command(ctx, "config", "receive.denyCurrentBranch", "updateInstead"); err != nil {
		return nil, err
	}
	for name, data := range files {
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\\x00") {
			return nil, fmt.Errorf("invalid fixture file path")
		}
		for _, part := range strings.Split(name, "/") {
			if strings.EqualFold(part, ".git") {
				return nil, fmt.Errorf("reserved fixture file path")
			}
		}
		file := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(file, data, 0600); err != nil {
			return nil, err
		}
	}
	if _, err = f.Command(ctx, "add", "--all"); err != nil {
		return nil, err
	}
	if _, err = f.Command(ctx, "commit", "--quiet", "--allow-empty", "-m", "Fixture first revision"); err != nil {
		return nil, err
	}
	f.FirstCommit, err = f.Command(ctx, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	if _, err = f.Command(ctx, "tag", "v1.0.0"); err != nil {
		return nil, err
	}
	if _, err = f.Command(ctx, "commit", "--quiet", "--allow-empty", "-m", "Fixture second revision"); err != nil {
		return nil, err
	}
	f.LatestCommit, err = f.Command(ctx, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	if _, err = f.Command(ctx, "tag", "-a", "v1.2.0", "-m", "Fixture annotated release"); err != nil {
		return nil, err
	}
	transport := filepath.Join(dir, "ssh")
	// This trusted helper serves only this owned fixture repository, choosing the service Git requested.
	script := "#!/bin/sh\n" + serve(executable, repo) + "\n"
	if err := os.WriteFile(transport, []byte(script), 0700); err != nil {
		return nil, err
	}
	f.Environment = append(f.Environment, "GIT_SSH_COMMAND="+Quote(transport), "GIT_SSH_VARIANT=ssh")
	return f, nil
}

// serve returns shell that runs receive-pack for a push and upload-pack, with partial-clone filters allowed, otherwise.
// Git passes the requested service in the helper's arguments.
func serve(executable, repo string) string {
	return "case \"$*\" in *git-receive-pack*) exec " + Quote(executable) + " receive-pack " + Quote(repo) + " ;; *) exec " + Quote(executable) + " -c uploadpack.allowFilter=true upload-pack " + Quote(repo) + " ;; esac"
}

// Command mutates or inspects only the owned fixture repository using isolated Git configuration.
func (f *Fixture) Command(ctx context.Context, args ...string) (string, error) {
	return f.CommandIn(ctx, filepath.Join(f.Directory, "repository"), args...)
}

// CommandIn runs Git in dir, such as a clone from Clone, with the fixture's isolated configuration and transport.
// It returns stdout without surrounding whitespace.
func (f *Fixture) CommandIn(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, f.GitPath, append([]string{"-c", "core.hooksPath=/dev/null", "-c", "gc.auto=0", "-c", "maintenance.auto=false", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = f.Environment
	data, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("fixture Git setup failed: %w", err)
	}
	return strings.TrimSpace(string(data)), nil
}

// Clone makes a full clone of the fixture repository in a new directory the fixture owns, as a library author's
// checkout: origin is the fixture's repository address, so fetches and pushes go through its transport.
func (f *Fixture) Clone(ctx context.Context) (string, error) {
	parent, err := os.MkdirTemp(f.Directory, "clone-*")
	if err != nil {
		return "", err
	}
	dir := filepath.Join(parent, "checkout")
	if _, err := f.CommandIn(ctx, parent, "clone", "--quiet", "--template=", f.Repository, dir); err != nil {
		return "", err
	}
	return dir, nil
}

// Commit writes files in dir, deleting those mapped to nil, and commits every change. It returns the new commit.
func (f *Fixture) Commit(ctx context.Context, dir, message string, files map[string][]byte) (string, error) {
	for name, data := range files {
		if !fs.ValidPath(name) || name == "." {
			return "", fmt.Errorf("invalid fixture file path")
		}
		file := filepath.Join(dir, filepath.FromSlash(name))
		if data == nil {
			if err := os.Remove(file); err != nil {
				return "", err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			return "", err
		}
		if err := os.WriteFile(file, data, 0600); err != nil {
			return "", err
		}
	}
	if _, err := f.CommandIn(ctx, dir, "add", "--all"); err != nil {
		return "", err
	}
	if _, err := f.CommandIn(ctx, dir, "commit", "--quiet", "--allow-empty", "-m", message); err != nil {
		return "", err
	}
	return f.CommandIn(ctx, dir, "rev-parse", "HEAD")
}

// Tag creates an annotated tag on dir's HEAD, such as release/1 with a release tag's message.
func (f *Fixture) Tag(ctx context.Context, dir, name, message string) error {
	_, err := f.CommandIn(ctx, dir, "tag", "--annotate", "--cleanup=verbatim", "--message", message, name)
	return err
}

// Worktree returns the fixture repository's working tree, for Commit, Tag, and Release on the served repository itself.
func (f *Fixture) Worktree() string { return filepath.Join(f.Directory, "repository") }

// Release publishes library release number on the served repository's HEAD, as trailguide library release would:
// an annotated release/<number> tag whose message is release notes, a line containing only ---, and record,
// the release record's YAML.
func (f *Fixture) Release(ctx context.Context, number int, record string) error {
	return f.Tag(ctx, f.Worktree(), fmt.Sprintf("release/%d", number), fmt.Sprintf("Library release %d.\n\n---\n%s", number, record))
}

// Close releases all repository and helper files owned by the fixture.
func (f *Fixture) Close() error {
	if f == nil || f.Directory == "" {
		return nil
	}
	return os.RemoveAll(f.Directory)
}

// Quote escapes a trusted local path for a generated shell helper's literal argument.
func Quote(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }

// Route installs a private dispatcher in the owner fixture for multiple known repository aliases.
// Returned environment values are invocation-local and never alter the user's Git settings.
func (f *Fixture) Route(fixtures map[string]*Fixture) ([]string, error) {
	script := "#!/bin/sh\ncase \"$*\" in\n"
	for alias, entry := range fixtures {
		if alias == "" || strings.ContainsAny(alias, "'\"\\\n\r`$*?[]()|;&<> ") {
			return nil, fmt.Errorf("invalid fixture alias")
		}
		script += "  *\"'" + alias + "'\"*) " + serve(f.GitPath, filepath.Join(entry.Directory, "repository")) + " ;;\n"
	}
	script += "  *) exit 1 ;;\nesac\n"
	helper := filepath.Join(f.Directory, "ssh-router")
	if err := os.WriteFile(helper, []byte(script), 0700); err != nil {
		return nil, err
	}
	env := []string{}
	for _, value := range f.Environment {
		if !strings.HasPrefix(value, "GIT_SSH_COMMAND=") {
			env = append(env, value)
		}
	}
	return append(env, "GIT_SSH_COMMAND="+Quote(helper)), nil
}

// Library returns files, a library's files keyed by library path, keyed by where a library repository keeps them,
// as librarytree.RepositoryPath places them, for New and Commit. Files outside the library, such as a license at
// the repository root, keep their paths, and nil entries, which Commit deletes, stay nil.
func Library(files map[string][]byte) map[string][]byte {
	placed := make(map[string][]byte, len(files))
	for name, data := range files {
		placed[librarytree.RepositoryPath(name)] = data
	}
	return placed
}

// RootLibrary is Library for a library of library schema version 3, which keeps its rules and shared assets at the
// repository root, as librarytree.RootLayout places them.
func RootLibrary(files map[string][]byte) map[string][]byte {
	placed := make(map[string][]byte, len(files))
	for name, data := range files {
		placed[librarytree.RootLayout.RepositoryPath(name)] = data
	}
	return placed
}
