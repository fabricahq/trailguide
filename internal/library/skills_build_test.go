// Check that library build writes skills/dist/ and skills/README.md, and what library check requires of them.

package library

import (
	"context"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/internal/filetxn"
	"github.com/fabricahq/trailguide/internal/gitexec"
	"github.com/fabricahq/trailguide/internal/test/gitfixture"
)

// writeFiles writes files, each a repository path and its text, under directory.
func writeFiles(t *testing.T, directory string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		full := filepath.Join(directory, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

// failureCode returns the code of err, a *filetxn.Error, or empty.
func failureCode(err error) string {
	var failure *filetxn.Error
	if errors.As(err, &failure) {
		return failure.Code
	}
	return ""
}

func TestBuild_WritesTheBuiltSkillsAndIndexThatCheckRequires(t *testing.T) {
	ctx := context.Background()
	options := Options{Directory: t.TempDir(), ToolVersion: "1.2.3"}
	if _, err := Initialize(ctx, options, "acme", nil); err != nil {
		t.Fatal(err)
	}
	plan, err := PlanSkill(ctx, "fk-build-ui", "fk-stack", options)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Folder() != "skills/src/stacks/fk-stack/skills/fk-build-ui" {
		t.Fatalf("folder = %s", plan.Folder())
	}
	result, err := plan.Commit(ctx, "Builds pages from the FK components. Use when building a page.", "playbook", new(true))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(result.Changed, func(file string) bool { return strings.HasSuffix(file, "skills/dist") }) {
		t.Fatalf("adding a skill didn't build it: %+v", result)
	}
	// The starter overview page fails check first, then the SKILL.md draft, each at its source, where the author
	// edits it.
	if _, err := Check(ctx, options); failureCode(err) != "invalid-skill" || !strings.Contains(err.Error(), "skills/src/stacks/fk-stack/skills/fk-build-ui/overview.md: it's still the starter page") {
		t.Fatalf("check accepted the starter overview page: %v", err)
	}
	if err := os.Remove(filepath.Join(options.Directory, "skills/src/stacks/fk-stack/skills/fk-build-ui/overview.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := Check(ctx, options); err == nil || !strings.Contains(err.Error(), "skills/src/stacks/fk-stack/skills/fk-build-ui/SKILL.md: complete the draft") {
		t.Fatalf("check accepted the draft, or named it elsewhere: %v", err)
	}
	writeFiles(t, options.Directory, map[string]string{
		"skills/src/stacks/fk-stack/README.md":                               "# FK stack\n\nSkills that build with the FK components.\n",
		"skills/src/stacks/fk-stack/skills/fk-build-ui/overview.md":          "---\ntagline: Build pages from the FK components.\nvideo:\n  file: media/demo.mp4\n  poster: media/poster.png\n---\n\nBuild a page.\n",
		"skills/src/stacks/fk-stack/skills/fk-build-ui/media/demo.mp4":       "\x00\x00\x00\x18ftypmp42rest",
		"skills/src/stacks/fk-stack/skills/fk-build-ui/media/poster.png":     "\x89PNG\r\n\x1a\nrest",
		"skills/src/stacks/fk-stack/skills/fk-build-ui/SKILL.md":             "---\nname: fk-build-ui\ndescription: Builds pages from the FK components. Use when building a page.\n---\n\nUse the [components](../../shared/components/).\n",
		"skills/src/stacks/fk-stack/skills/fk-build-ui/README.md":            "# FK build UI\n\n![A dashboard it built](images/dashboard.png)\n",
		"skills/src/stacks/fk-stack/skills/fk-build-ui/images/dashboard.png": "png",
		"skills/src/stacks/fk-stack/shared/components/Button.tsx":            "export const Button = 1\n",
	})
	if _, err := Check(ctx, options); failureCode(err) != "stale-build" || !strings.Contains(err.Error(), "skills/dist/fk-build-ui/ isn't what skills/src/stacks/fk-stack/skills/fk-build-ui/ builds") {
		t.Fatalf("check accepted a stale build: %v", err)
	}
	built, err := Build(ctx, options)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(built.Skills, []string{"skills/fk-build-ui"}) || !slices.Equal(built.Changed, []string{"skills/fk-build-ui"}) || len(built.Written) != 2 {
		t.Fatalf("build = %+v", built)
	}
	skill, err := os.ReadFile(filepath.Join(options.Directory, "skills/dist/fk-build-ui/SKILL.md"))
	if err != nil || !strings.Contains(string(skill), "[components](components/)") {
		t.Fatalf("built SKILL.md = %q, %v", skill, err)
	}
	for _, absent := range []string{"skills/dist/fk-build-ui/README.md", "skills/dist/fk-build-ui/images", "skills/dist/fk-build-ui/overview.md", "skills/dist/fk-build-ui/media"} {
		if _, err := os.Stat(filepath.Join(options.Directory, absent)); !os.IsNotExist(err) {
			t.Errorf("%s shipped: %v", absent, err)
		}
	}
	index, err := os.ReadFile(filepath.Join(options.Directory, "skills/README.md"))
	if err != nil || !strings.Contains(string(index), "## [FK stack](src/stacks/fk-stack/)") || !strings.Contains(string(index), "| [fk-build-ui](src/stacks/fk-stack/skills/fk-build-ui/) | available | acme |") {
		t.Fatalf("index = %s, %v", index, err)
	}
	checked, err := Check(ctx, options)
	if err != nil {
		t.Fatal(err)
	}
	// The stack has no overview page, so check notes it, without failing.
	if !slices.ContainsFunc(checked.Warnings, func(w string) bool {
		return strings.HasPrefix(w, "No overview page yet for skills/src/stacks/fk-stack. Add an overview.md")
	}) {
		t.Fatalf("warnings = %q, want one naming the stack without an overview page", checked.Warnings)
	}
	again, err := Build(ctx, options)
	if err != nil || len(again.Written) != 0 || len(again.Changed) != 0 {
		t.Fatalf("a second build wrote %+v, %v", again, err)
	}

	// A hand edit to the built folder fails check, which names the source to edit instead.
	writeFiles(t, options.Directory, map[string]string{"skills/dist/fk-build-ui/notes.md": "hand-written\n"})
	if _, err := Check(ctx, options); failureCode(err) != "stale-build" || !strings.Contains(err.Error(), "Edit the source, not the built folder") {
		t.Fatalf("check accepted a hand edit: %v", err)
	}
	// Deleting the source leaves an orphaned built folder, which build removes.
	if err := os.RemoveAll(filepath.Join(options.Directory, "skills/src/stacks/fk-stack/skills/fk-build-ui")); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, options.Directory, map[string]string{"skills/src/skills/other/SKILL.md": "---\nname: other\ndescription: Does other things. Use when needed.\n---\n\nOther.\n"})
	if _, err := Check(ctx, options); err == nil || !strings.Contains(err.Error(), "skills/dist/fk-build-ui/ has no source in skills/src/") {
		t.Fatalf("check accepted an orphaned built folder: %v", err)
	}
	if built, err = Build(ctx, options); err != nil || !slices.Equal(built.Removed, []string{"skills/fk-build-ui"}) {
		t.Fatalf("build = %+v, %v", built, err)
	}
	if _, err := Check(ctx, options); err != nil {
		t.Fatal(err)
	}
	// A README image without alt text fails check, though the README never ships.
	writeFiles(t, options.Directory, map[string]string{"skills/src/skills/other/README.md": "# Other\n\n![](shot.png)\n", "skills/src/skills/other/shot.png": "png"})
	if _, err := Check(ctx, options); failureCode(err) != "invalid-skill" || !strings.Contains(err.Error(), "skills/src/skills/other/README.md: the image shot.png has no alt text") {
		t.Fatalf("check accepted an image without alt text: %v", err)
	}
	// So does an overview page that names a file it doesn't have.
	writeFiles(t, options.Directory, map[string]string{"skills/src/skills/other/README.md": "# Other\n\n![The other screen](shot.png)\n", "skills/src/skills/other/overview.md": "---\ntagline: T\ngallery:\n  - file: media/gone.png\n    alt: Gone\n---\n\nPitch.\n"})
	if _, err := Check(ctx, options); failureCode(err) != "invalid-skill" || !strings.Contains(err.Error(), "an overview page has problems:\n  - skills/src/skills/other/overview.md: gallery[0] names media/gone.png, which doesn't exist") {
		t.Fatalf("check accepted an overview page's missing image: %v", err)
	}
}

func TestBuild_RefusesALibraryOfSchemaVersionTwo(t *testing.T) {
	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{".trailguide/config.yaml": "schemaVersion: 2\nsources: {}\nlibrary:\n  schemaVersion: 2\n  name: acme\n"})
	_, err := Build(context.Background(), Options{Directory: directory, ToolVersion: "1.2.3"})
	if failureCode(err) != "needs-schema-3" || !strings.Contains(err.Error(), "run trailguide library migrate first") {
		t.Fatalf("got %v", err)
	}
}

func TestCheck_RejectsContentLeftWhereSchemaVersionTwoKeptIt(t *testing.T) {
	ctx := context.Background()
	options := Options{Directory: t.TempDir(), ToolVersion: "1.2.3"}
	if _, err := Initialize(ctx, options, "acme", nil); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, options.Directory, map[string]string{".trailguide/skills/acme/old/SKILL.md": "---\nname: old\ndescription: Old.\n---\n"})
	if _, err := Check(ctx, options); failureCode(err) != "nested-content" || !strings.Contains(err.Error(), ".trailguide/skills/ isn't empty") || !strings.Contains(err.Error(), "skills/src/") || !strings.Contains(err.Error(), "remove .trailguide/skills/") {
		t.Fatalf("got %v", err)
	}
}

func TestBuild_SkipsFilesGitIgnoresAsCheckDoes(t *testing.T) {
	ctx := context.Background()
	options := Options{Directory: t.TempDir(), ToolVersion: "1.2.3"}
	if out, err := exec.Command("git", "init", "--quiet", options.Directory).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if _, err := Initialize(ctx, options, "acme", nil); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, options.Directory, map[string]string{
		".gitignore":                         ".DS_Store\n",
		"skills/src/.DS_Store":               "finder\n",
		"skills/src/skills/review/.DS_Store": "finder\n",
		"skills/src/skills/review/SKILL.md":  "---\nname: review\ndescription: Review a change. Use when a change is ready.\n---\n\nRead the diff.\n",
	})
	if _, err := Build(ctx, options); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(options.Directory, "skills/dist/review/.DS_Store")); !os.IsNotExist(err) {
		t.Errorf("the build copied an ignored file: %v", err)
	}
	if _, err := Check(ctx, options); err != nil {
		t.Fatal(err)
	}
}

func TestBuild_RecordsEachSkillsProvenanceThatCheckRequires(t *testing.T) {
	ctx := context.Background()
	options := Options{Directory: t.TempDir(), ToolVersion: "0.12.0"}
	if _, err := Initialize(ctx, options, "acme", nil); err != nil {
		t.Fatal(err)
	}
	const commit = "699e1e7488c53c05ca13409f40da83cd37682091"
	writeFiles(t, options.Directory, map[string]string{
		".trailguide/library.yaml":                      "schemaVersion: 3\nminTrailguideVersion: 0.12.0\nname: acme\nsources:\n  pstack:\n    repository: https://github.com/example/pstack.git\n    ref: main\nskills:\n  forks:\n    skills/fk-build:\n      from: pstack:pstack/skills/poteto-mode\n      basedOn: \"" + commit + "\"\n      reason: We build with the FK components.\n",
		"skills/src/stacks/fk/skills/fk-build/SKILL.md": "---\nname: fk-build\ndescription: Builds a feature. Use when building.\nmetadata:\n  trailguide-skill-type: playbook\n---\n\nBuild it.\n",
		"skills/src/skills/plain/SKILL.md":              "---\nname: plain\ndescription: Does plain things. Use when needed.\n---\n\nPlain.\n",
	})
	if _, err := Build(ctx, options); err != nil {
		t.Fatal(err)
	}
	fork, err := os.ReadFile(filepath.Join(options.Directory, "skills/dist/fk-build/SKILL.md"))
	want := "---\nname: fk-build\ndescription: Builds a feature. Use when building.\nmetadata:\n  trailguide-skill-type: playbook\n  trailguide-forked-from: \"https://github.com/example/pstack.git//pstack/skills/poteto-mode@" + commit + "\"\n  trailguide-stack: \"fk\"\n---\n\nBuild it.\n"
	if err != nil || string(fork) != want {
		t.Fatalf("built fork = %q, %v; want %q", fork, err, want)
	}
	// A standalone skill that isn't a fork has no provenance to record, so it builds as written.
	plain, err := os.ReadFile(filepath.Join(options.Directory, "skills/dist/plain/SKILL.md"))
	if err != nil || strings.Contains(string(plain), "trailguide-") {
		t.Fatalf("built plain skill = %q, %v", plain, err)
	}
	if _, err := Check(ctx, options); err != nil {
		t.Fatal(err)
	}
	// The first release that writes provenance raises minTrailguideVersion to itself when building the stamped
	// skills, so older releases, which would call them stale, refuse the library instead.
	newer := options
	newer.ToolVersion = "0.13.0"
	raised, err := Build(ctx, newer)
	manifest, _ := os.ReadFile(filepath.Join(options.Directory, ".trailguide/library.yaml"))
	if err != nil || raised.MinimumRaised != "0.13.0" || !strings.Contains(string(manifest), "minTrailguideVersion: 0.13.0\n") {
		t.Fatalf("build = %+v, %v; library.yaml:\n%s", raised, err, manifest)
	}
	if again, err := Build(ctx, newer); err != nil || again.MinimumRaised != "" || len(again.Written) != 0 {
		t.Fatalf("a second build = %+v, %v", again, err)
	}
	// The raise happens once: later releases build the same skills without raising it again.
	later := options
	later.ToolVersion = "0.14.0"
	if again, err := Build(ctx, later); err != nil || again.MinimumRaised != "" || len(again.Written) != 0 {
		t.Fatalf("a later release's build = %+v, %v", again, err)
	}
	options = newer

	// A hand edit to the recorded origin fails check, like any other edit to a built skill.
	writeFiles(t, options.Directory, map[string]string{"skills/dist/fk-build/SKILL.md": strings.Replace(want, "poteto-mode", "other", 1)})
	if _, err := Check(ctx, options); failureCode(err) != "stale-build" {
		t.Fatalf("check accepted an edited origin: %v", err)
	}
	// Only the build writes provenance, so a source that carries it fails, at the source.
	writeFiles(t, options.Directory, map[string]string{"skills/src/skills/plain/SKILL.md": "---\nname: plain\ndescription: Does plain things. Use when needed.\nmetadata:\n  trailguide-stack: fk\n---\n\nPlain.\n"})
	for name, run := range map[string]func() error{
		"build": func() error { _, err := Build(ctx, options); return err },
		"check": func() error { _, err := Check(ctx, options); return err },
	} {
		if err := run(); failureCode(err) != "invalid-skill" || !strings.Contains(err.Error(), "skills/src/skills/plain/SKILL.md: metadata.trailguide-stack is written by Trailguide into the copies of a skill it builds and installs; remove it from the skill's source") {
			t.Errorf("%s accepted a source with provenance: %v", name, err)
		}
	}
	// Metadata written as a flow mapping can't take the origin, which the build says.
	writeFiles(t, options.Directory, map[string]string{
		"skills/src/skills/plain/SKILL.md":              "---\nname: plain\ndescription: Does plain things. Use when needed.\n---\n\nPlain.\n",
		"skills/src/stacks/fk/skills/fk-build/SKILL.md": "---\nname: fk-build\ndescription: Builds a feature. Use when building.\nmetadata: {trailguide-skill-type: playbook}\n---\n\nBuild it.\n",
	})
	if _, err := Build(ctx, options); failureCode(err) != "invalid-skill" || !strings.Contains(err.Error(), "write the frontmatter's metadata as a block mapping") {
		t.Fatalf("build = %v", err)
	}
}

// TestBuild_RecordsTheRepositoryPathOfAForkFromAFolderSource builds a fork of a skill from a source with a path,
// whose built copy names the skill by its path in the repository, which starts with the source's folder.
func TestBuild_RecordsTheRepositoryPathOfAForkFromAFolderSource(t *testing.T) {
	ctx := context.Background()
	options := Options{Directory: t.TempDir(), ToolVersion: "0.0.0-development"}
	if _, err := Initialize(ctx, options, "acme", nil); err != nil {
		t.Fatal(err)
	}
	const commit = "699e1e7488c53c05ca13409f40da83cd37682091"
	writeFiles(t, options.Directory, map[string]string{
		".trailguide/library.yaml":         "schemaVersion: 3\nname: acme\nsources:\n  pstack:\n    repository: https://github.com/example/plugins.git\n    path: pstack\n    ref: main\nskills:\n  forks:\n    skills/build:\n      from: pstack:skills/poteto-mode\n      basedOn: \"" + commit + "\"\n      reason: Ours.\n",
		"skills/src/skills/build/SKILL.md": "---\nname: build\ndescription: Builds a feature. Use when building.\n---\n\nBuild it.\n",
	})
	if _, err := Build(ctx, options); err != nil {
		t.Fatal(err)
	}
	built, err := os.ReadFile(filepath.Join(options.Directory, "skills/dist/build/SKILL.md"))
	if want := "trailguide-forked-from: \"https://github.com/example/plugins.git//pstack/skills/poteto-mode@" + commit + "\"\n"; err != nil || !strings.Contains(string(built), want) {
		t.Fatalf("built fork = %q, %v; want %q", built, err, want)
	}
}

// TestCheck_NeedsNoChangeNoteForProvenanceAlone checks a library whose latest release built its stack skill before
// library build recorded provenance: rebuilding adds trailguide-stack to the built SKILL.md, which isn't a change to
// the skill, while an edit to its steps still is.
func TestCheck_NeedsNoChangeNoteForProvenanceAlone(t *testing.T) {
	ctx := context.Background()
	unstamped := "---\nname: grill-me\ndescription: Grill a plan. Use before building.\n---\n\nAsk hard questions.\n"
	fixture, err := gitfixture.New(ctx, map[string][]byte{
		".trailguide/library.yaml":                      []byte("schemaVersion: 3\nminTrailguideVersion: 0.14.0\nname: acme\nlicense:\n  spdxExpression: MIT\n  file: LICENSE.md\n  notices: []\n"),
		"LICENSE.md":                                    []byte("MIT License\n"),
		"skills/src/stacks/fk/README.md":                []byte("# FK\n"),
		"skills/src/stacks/fk/skills/grill-me/SKILL.md": []byte(unstamped),
		"skills/dist/.gitattributes":                    []byte(builtAttributes),
		"skills/dist/grill-me/SKILL.md":                 []byte(unstamped),
		"skills/README.md":                              []byte("stale\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fixture.Close() })
	record := "Library release 1.\n---\nschemaVersion: 1\nrelease: 1\nrules: {}\nskills:\n  versions:\n    skills/grill-me: 1.0.0\n  changes:\n    skills/grill-me:\n      change: new\n      summaries:\n        - Add the skill.\n"
	if _, err := fixture.Command(ctx, "tag", "--annotate", "--cleanup=verbatim", "--message", record, "release/1"); err != nil {
		t.Fatal(err)
	}
	dir, err := fixture.Clone(ctx)
	if err != nil {
		t.Fatal(err)
	}
	options := Options{Directory: dir, Git: gitexec.Options{GitPath: fixture.GitPath, Environment: fixture.Environment}}
	if _, err := Build(ctx, options); err != nil {
		t.Fatal(err)
	}
	if built, err := os.ReadFile(filepath.Join(dir, "skills/dist/grill-me/SKILL.md")); err != nil || !strings.Contains(string(built), "trailguide-stack: \"fk\"") {
		t.Fatalf("built SKILL.md = %q, %v", built, err)
	}
	result, err := Check(ctx, options)
	if err != nil || len(result.PendingRelease.Skills) != 0 {
		t.Fatalf("check = %+v, %v; want no skill changes", result.PendingRelease, err)
	}
	writeFiles(t, dir, map[string]string{"skills/src/stacks/fk/skills/grill-me/SKILL.md": strings.Replace(unstamped, "hard", "harder", 1)})
	if _, err := Build(ctx, options); err != nil {
		t.Fatal(err)
	}
	if _, err := Check(ctx, options); failureCode(err) != "change-notes" || !strings.Contains(err.Error(), "skills/grill-me changed since release/1") {
		t.Fatalf("check accepted an edited skill without a note: %v", err)
	}
}

// TestCheckAndRelease_PublishOverviewPageChangesAlone checks that a change to only a skill's overview page and its
// media, which built skills never ship, is still pending for the next library release, since catalogs read
// overview pages from library releases.
func TestCheckAndRelease_PublishOverviewPageChangesAlone(t *testing.T) {
	ctx := context.Background()
	skill := "---\nname: grill-me\ndescription: Grill a plan. Use before building.\n---\n\nAsk hard questions.\n"
	fixture, err := gitfixture.New(ctx, map[string][]byte{
		".trailguide/library.yaml":                      []byte("schemaVersion: 3\nminTrailguideVersion: 0.14.0\nname: acme\nlicense:\n  spdxExpression: MIT\n  file: LICENSE.md\n  notices: []\n"),
		"LICENSE.md":                                    []byte("MIT License\n"),
		"skills/src/stacks/fk/README.md":                []byte("# FK\n"),
		"skills/src/stacks/fk/skills/grill-me/SKILL.md": []byte(skill),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fixture.Close() })
	dir, err := fixture.Clone(ctx)
	if err != nil {
		t.Fatal(err)
	}
	options := Options{Directory: dir, Git: gitexec.Options{GitPath: fixture.GitPath, Environment: fixture.Environment}}
	if _, err := Build(ctx, options); err != nil {
		t.Fatal(err)
	}
	commit := func(message string) {
		t.Helper()
		for _, args := range [][]string{{"add", "--all"}, {"commit", "--quiet", "--message", message}} {
			if _, err := fixture.CommandIn(ctx, dir, args...); err != nil {
				t.Fatal(err)
			}
		}
	}
	commit("Build")
	record := "Library release 1.\n---\nschemaVersion: 1\nrelease: 1\nrules: {}\nskills:\n  versions:\n    skills/grill-me: 1.0.0\n  changes:\n    skills/grill-me:\n      change: new\n      summaries:\n        - Add the skill.\n"
	if _, err := fixture.CommandIn(ctx, dir, "tag", "--annotate", "--cleanup=verbatim", "--message", record, "release/1"); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, dir, map[string]string{
		"skills/src/stacks/fk/overview.md":     "---\ntagline: Grill it.\ngallery:\n  - file: media/slide.png\n    alt: A slide\n---\n\nGrill your plan.\n",
		"skills/src/stacks/fk/media/slide.png": "\x89PNG\r\n\x1a\nrest",
	})
	if _, err := Build(ctx, options); err != nil {
		t.Fatal(err)
	}
	want := []string{"skills/src/stacks/fk/media/slide.png", "skills/src/stacks/fk/overview.md"}
	result, err := Check(ctx, options)
	if err != nil || len(result.PendingRelease.Skills) != 0 || !slices.Equal(result.PendingRelease.LibraryFiles, want) {
		t.Fatalf("check = %+v, %v; want library files %q and no skill changes", result.PendingRelease, err, want)
	}
	commit("Add the stack's overview page")
	git, err := openLibraryGit(ctx, dir, options.Git)
	if err != nil {
		t.Fatal(err)
	}
	history, err := git.history(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if files, err := git.changedPageFiles(ctx, "HEAD", history.latest); err != nil || !slices.Equal(files, want) {
		t.Fatalf("a release of HEAD changes pages %q, %v; want %q", files, err, want)
	}
	if _, err := fixture.CommandIn(ctx, dir, "push", "--quiet", "origin", "HEAD", "release/1"); err != nil {
		t.Fatal(err)
	}
	released, err := Release(ctx, ReleaseRequest{Options: options, DryRun: true})
	if err != nil || released.Release != 2 || len(released.Skills) != 0 || !slices.Equal(released.LibraryFiles, want) {
		t.Fatalf("release = %+v, %v; want library release 2 with library files %q and no skill changes", released, err, want)
	}
}

// The first library release lists every overview page and media file, as it lists every library-wide file, though
// check's preview of it lists none. Once released, deleting skills/src/ deletes the pages, and check lists them.
func TestCheckAndRelease_ListOverviewPagesOfTheFirstReleaseAndTheirDeletion(t *testing.T) {
	ctx := context.Background()
	fixture, err := gitfixture.New(ctx, map[string][]byte{
		".trailguide/library.yaml":         []byte("schemaVersion: 3\nminTrailguideVersion: 0.14.0\nname: acme\nlicense:\n  spdxExpression: MIT\n  file: LICENSE.md\n  notices: []\n"),
		"LICENSE.md":                       []byte("MIT License\n"),
		"skills/src/stacks/fk/README.md":   []byte("# FK\n"),
		"skills/src/stacks/fk/overview.md": []byte("---\ntagline: Grill it.\n---\n\nGrill your plan.\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fixture.Close() })
	dir, err := fixture.Clone(ctx)
	if err != nil {
		t.Fatal(err)
	}
	options := Options{Directory: dir, Git: gitexec.Options{GitPath: fixture.GitPath, Environment: fixture.Environment}}
	result, err := Check(ctx, options)
	if err != nil || len(result.PendingRelease.LibraryFiles) != 0 {
		t.Fatalf("check before the first release = %+v, %v; want no library files", result.PendingRelease, err)
	}
	git, err := openLibraryGit(ctx, dir, options.Git)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"skills/src/stacks/fk/overview.md"}
	if files, err := git.changedPageFiles(ctx, "HEAD", nil); err != nil || !slices.Equal(files, want) {
		t.Fatalf("the first release changes pages %q, %v; want %q", files, err, want)
	}
	record := "Library release 1.\n---\nschemaVersion: 1\nrelease: 1\nrules: {}\n"
	if _, err := fixture.CommandIn(ctx, dir, "tag", "--annotate", "--cleanup=verbatim", "--message", record, "release/1"); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, "skills")); err != nil {
		t.Fatal(err)
	}
	if result, err = Check(ctx, options); err != nil || !slices.Equal(result.PendingRelease.LibraryFiles, want) {
		t.Fatalf("check after deleting skills/src/ = %+v, %v; want library files %q", result.PendingRelease, err, want)
	}
}

// A library whose stacks have overview pages but no skills yet still raises minTrailguideVersion when it builds.
func TestBuild_RaisesTheMinimumForOverviewPagesWithoutSkills(t *testing.T) {
	ctx := context.Background()
	options := Options{Directory: t.TempDir(), ToolVersion: "0.13.0"}
	if _, err := Initialize(ctx, options, "acme", nil); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, options.Directory, map[string]string{
		".trailguide/library.yaml":         "schemaVersion: 3\nminTrailguideVersion: 0.13.0\nname: acme\n",
		"skills/src/stacks/fk/README.md":   "# FK\n",
		"skills/src/stacks/fk/overview.md": "---\ntagline: Grill it.\n---\n\nGrill your plan.\n",
	})
	options.ToolVersion = "0.14.0"
	built, err := Build(ctx, options)
	manifest, _ := os.ReadFile(filepath.Join(options.Directory, ".trailguide/library.yaml"))
	if err != nil || built.MinimumRaised != "0.14.0" || !strings.Contains(string(manifest), "minTrailguideVersion: 0.14.0\n") {
		t.Fatalf("build = %+v, %v; library.yaml:\n%s", built, err, manifest)
	}
}

// A media/ folder without a written page raises the minimum too, with a reason that names the media, and a minimum
// that already admits only overview-aware releases isn't raised again.
func TestBuild_RaisesTheMinimumForMediaAloneAndNotPastAnOverviewAwareMinimum(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, minimum, raised, reason string
	}{
		{"media alone", "0.13.0", "0.15.0", "the skill sources have files in media/ folders, which releases before 0.14.0"},
		{"already 0.14.0", "0.14.0", "", ""},
	} {
		options := Options{Directory: t.TempDir(), ToolVersion: "0.13.0"}
		if _, err := Initialize(ctx, options, "acme", nil); err != nil {
			t.Fatal(err)
		}
		writeFiles(t, options.Directory, map[string]string{
			".trailguide/library.yaml":             "schemaVersion: 3\nminTrailguideVersion: " + tc.minimum + "\nname: acme\n",
			"skills/src/stacks/fk/README.md":       "# FK\n",
			"skills/src/stacks/fk/media/slide.png": "\x89PNG\r\n\x1a\nrest",
		})
		options.ToolVersion = "0.15.0"
		built, err := Build(ctx, options)
		if err != nil || built.MinimumRaised != tc.raised || !strings.HasPrefix(built.MinimumReason, tc.reason) || (tc.reason == "") != (built.MinimumReason == "") {
			t.Errorf("%s: build = %+v, %v; want minimum raised to %q because %q", tc.name, built, err, tc.raised, tc.reason)
		}
	}
}

// Check refuses overview pages or media while minTrailguideVersion still admits a release that would ship them, as a
// development build leaves it.
func TestCheck_RequiresTheOverviewMinimumForPagesAndMedia(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, minimum string
		files         map[string]string
		want          string
	}{
		{"a page under 0.13.0", "minTrailguideVersion: 0.13.0\n", map[string]string{"skills/src/stacks/fk/overview.md": "---\ntagline: Grill it.\n---\n\nGrill your plan.\n"}, "skills/src/ has overview pages, which releases of trailguide before 0.14.0 would ship in the built skills, but minTrailguideVersion in .trailguide/library.yaml is 0.13.0."},
		{"media without a minimum", "", map[string]string{"skills/src/stacks/fk/media/slide.png": "\x89PNG\r\n\x1a\nrest"}, "skills/src/ has files in media/ folders, which releases of trailguide before 0.14.0 would ship in the built skills, but minTrailguideVersion in .trailguide/library.yaml isn't set."},
		{"a page at 0.14.0", "minTrailguideVersion: 0.14.0\n", map[string]string{"skills/src/stacks/fk/overview.md": "---\ntagline: Grill it.\n---\n\nGrill your plan.\n"}, ""},
		{"skills.overviewPages under 0.13.0", "", map[string]string{".trailguide/library.yaml": "schemaVersion: 3\nminTrailguideVersion: 0.13.0\nname: acme\nskills:\n  overviewPages: off\n"}, ".trailguide/library.yaml sets skills.overviewPages, which releases of trailguide before 0.14.0 reject, but its minTrailguideVersion is 0.13.0"},
	} {
		options := Options{Directory: t.TempDir(), ToolVersion: "0.13.0"}
		if _, err := Initialize(ctx, options, "acme", nil); err != nil {
			t.Fatal(err)
		}
		// A development build, which never raises the minimum.
		options.ToolVersion = "dev"
		files := map[string]string{
			".trailguide/library.yaml":       "schemaVersion: 3\n" + tc.minimum + "name: acme\n",
			"skills/src/stacks/fk/README.md": "# FK\n",
		}
		maps.Copy(files, tc.files)
		writeFiles(t, options.Directory, files)
		if _, err := Build(ctx, options); err != nil {
			t.Fatalf("%s: build: %v", tc.name, err)
		}
		_, err := Check(ctx, options)
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: check err = %v, want %q", tc.name, err, tc.want)
		}
	}
}

func TestCheck_TreatsMissingOverviewPagesAsSkillsOverviewPagesSays(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, setting string
		// warns is whether check notes the stack without a page; fails is the failure it reports, or empty.
		warns bool
		fails string
	}{
		{"by default", "", true, ""},
		{"optional", "skills:\n  overviewPages: optional\n", true, ""},
		{"off", "skills:\n  overviewPages: off\n", false, ""},
		{"required", "skills:\n  overviewPages: required\n", false, "skills.overviewPages in .trailguide/library.yaml is required, but these have no overview page:\n  - skills/src/stacks/fk"},
		{"an unknown value", "skills:\n  overviewPages: always\n", false, "skills.overviewPages: expected required, optional, or off, got \"always\""},
	} {
		options := Options{Directory: t.TempDir(), ToolVersion: "0.14.0"}
		if _, err := Initialize(ctx, options, "acme", nil); err != nil {
			t.Fatal(err)
		}
		writeFiles(t, options.Directory, map[string]string{
			".trailguide/library.yaml":       "schemaVersion: 3\nminTrailguideVersion: 0.14.0\nname: acme\nlicense:\n  spdxExpression: MIT\n  file: LICENSE.md\n  notices: []\n" + tc.setting,
			"LICENSE.md":                     "MIT\n",
			"skills/src/stacks/fk/README.md": "# FK\n",
		})
		if _, err := Build(ctx, options); err != nil && tc.fails == "" {
			t.Fatalf("%s: build: %v", tc.name, err)
		}
		checked, err := Check(ctx, options)
		if tc.fails != "" {
			if err == nil || !strings.Contains(err.Error(), tc.fails) {
				t.Errorf("%s: check err = %v, want %q", tc.name, err, tc.fails)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: check: %v", tc.name, err)
		}
		warned := slices.ContainsFunc(checked.Warnings, func(w string) bool { return strings.HasPrefix(w, "No overview page yet for skills/src/stacks/fk.") })
		if warned != tc.warns {
			t.Errorf("%s: warnings = %q, want the missing-page note %t", tc.name, checked.Warnings, tc.warns)
		}
	}
}

func TestBuild_RaisesTheMinimumForSkillsOverviewPages(t *testing.T) {
	ctx := context.Background()
	options := Options{Directory: t.TempDir(), ToolVersion: "0.13.0"}
	if _, err := Initialize(ctx, options, "acme", nil); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, options.Directory, map[string]string{".trailguide/library.yaml": "schemaVersion: 3\nminTrailguideVersion: 0.13.0\nname: acme\nskills:\n  overviewPages: off\n"})
	options.ToolVersion = "0.14.0"
	raised, err := Build(ctx, options)
	manifest, _ := os.ReadFile(filepath.Join(options.Directory, ".trailguide/library.yaml"))
	if err != nil || raised.MinimumRaised != "0.14.0" || !strings.Contains(raised.MinimumReason, "sets skills.overviewPages") || !strings.Contains(string(manifest), "minTrailguideVersion: 0.14.0") {
		t.Fatalf("build = %+v, %v; library.yaml:\n%s", raised, err, manifest)
	}
}
