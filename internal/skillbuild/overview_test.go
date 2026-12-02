// Check how overview pages parse, what library check reports about them, and that they never ship.

package skillbuild

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// Minimal valid file headers, so the content checks recognize each format.
const (
	png  = "\x89PNG\r\n\x1a\n" + "rest"
	mp4  = "\x00\x00\x00\x18ftypmp42" + "rest"
	webm = "\x1a\x45\xdf\xa3" + "rest"
	vtt  = "WEBVTT\n\n00:00.000 --> 00:02.000\nHello\n"
)

const fullOverview = `---
tagline: Let your agent do more on its own by verifying its own work.
summary: Prove each change on the running app.
video:
  file: media/demo.mp4
  poster: media/poster.png
  captions: media/demo.vtt
  title: Prove a feature on the running app
gallery:
  - file: media/slide-1.png
    alt: Writing a change takes minutes; proving it takes longer
    caption: Checking is now the slow part.
  - file: media/slide-2.png
    alt: The four steps
---

Generate a verify skill for your project.

## Why it exists

![The gap between tests and users](media/gap.png)
`

func TestParseOverview_ReadsEveryFieldAndPicksTheCover(t *testing.T) {
	page, err := ParseOverview([]byte(fullOverview), "skills/src/skills/a/overview.md")
	if err != nil {
		t.Fatal(err)
	}
	if page.Tagline != "Let your agent do more on its own by verifying its own work." || page.Summary != "Prove each change on the running app." {
		t.Errorf("tagline, summary = %q, %q", page.Tagline, page.Summary)
	}
	if page.Video == nil || *page.Video != (OverviewVideo{File: "media/demo.mp4", Poster: "media/poster.png", Captions: "media/demo.vtt", Title: "Prove a feature on the running app"}) {
		t.Errorf("video = %+v", page.Video)
	}
	if len(page.Gallery) != 2 || page.Gallery[0] != (OverviewImage{File: "media/slide-1.png", Alt: "Writing a change takes minutes; proving it takes longer", Caption: "Checking is now the slow part."}) {
		t.Errorf("gallery = %+v", page.Gallery)
	}
	if page.Cover != "media/poster.png" {
		t.Errorf("cover = %q, want the video's poster", page.Cover)
	}
	if !strings.HasPrefix(strings.TrimSpace(page.Body), "Generate a verify skill") {
		t.Errorf("body = %q", page.Body)
	}
	for _, test := range []struct{ name, frontMatter, want string }{
		{"an explicit cover", "tagline: T\ncover: media/c.png\ngallery:\n  - file: media/g.png\n    alt: G\n", "media/c.png"},
		{"the first gallery image", "tagline: T\ngallery:\n  - file: media/g.png\n    alt: G\n", "media/g.png"},
		{"nothing to show", "tagline: T\n", ""},
	} {
		page, err := ParseOverview([]byte("---\n"+test.frontMatter+"---\n\nPitch.\n"), "overview.md")
		if err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
		if page.Cover != test.want {
			t.Errorf("%s: cover = %q, want %q", test.name, page.Cover, test.want)
		}
	}
}

func TestParseOverview_RejectsWhatACatalogCantShow(t *testing.T) {
	for _, test := range []struct{ name, text, want string }{
		{"no front matter", "# A\n", "expected front matter with at least a tagline"},
		{"no tagline", "---\nsummary: S\n---\n\nPitch.\n", "expected a tagline"},
		{"an unknown key", "---\ntagline: T\nhero: x\n---\n\nPitch.\n", "hero"},
		{"a skill's own overview.md", "---\ntitle: Overview\n---\n\nHow the skill works.\n", "overview.md is reserved for the page catalogs show, so rename the file"},
		{"a long tagline", "---\ntagline: " + strings.Repeat("a", MaxTaglineLength+1) + "\n---\n\nPitch.\n", "keep it to 120 or fewer"},
		{"a long summary", "---\ntagline: T\nsummary: " + strings.Repeat("a", MaxSummaryLength+1) + "\n---\n\nPitch.\n", "keep it to 100 or fewer"},
		{"a video without a poster", "---\ntagline: T\nvideo:\n  file: media/v.mp4\n---\n\nPitch.\n", "expected poster"},
		{"a gallery image without alt text", "---\ntagline: T\ngallery:\n  - file: media/g.png\n---\n\nPitch.\n", "expected alt"},
		{"an empty gallery", "---\ntagline: T\ngallery: []\n---\n\nPitch.\n", "expected a list of images"},
		{"a path that leaves the folder", "---\ntagline: T\ncover: ../x.png\n---\n\nPitch.\n", "contained relative path"},
		{"a cover outside media/", "---\ntagline: T\ncover: shot.png\n---\n\nPitch.\n", "shot.png isn't in media/"},
		{"a video that isn't MP4 or WebM", "---\ntagline: T\nvideo:\n  file: media/v.mov\n  poster: media/p.png\n---\n\nPitch.\n", "media/v.mov isn't an MP4 or WebM video"},
		{"an SVG poster", "---\ntagline: T\nvideo:\n  file: media/v.mp4\n  poster: media/p.svg\n---\n\nPitch.\n", "media/p.svg isn't a PNG, JPEG, WebP, or GIF image"},
		{"captions that aren't WebVTT", "---\ntagline: T\nvideo:\n  file: media/v.mp4\n  poster: media/p.png\n  captions: media/c.srt\n---\n\nPitch.\n", "media/c.srt isn't a WebVTT file"},
		{"thirteen gallery images", "---\ntagline: T\ngallery:\n" + strings.Repeat("  - file: media/g.png\n    alt: G\n", MaxGalleryImages+1) + "---\n\nPitch.\n", "has 13 images; keep it to 12 or fewer"},
		{"invalid YAML on its own line", "---\nsummary: S\ntagline: Ship faster: verify\n---\n\nPitch.\n", "line 3"},
		{"no body", "---\ntagline: T\n---\n\n", "expected Markdown after the front matter"},
		{"an uppercase extension", "---\ntagline: T\ncover: media/c.PNG\n---\n\nPitch.\n", "media/c.PNG has the extension .PNG; rename it to end in .png"},
	} {
		_, err := ParseOverview([]byte(test.text), "overview.md")
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: err = %v, want it to contain %q", test.name, err, test.want)
		}
	}
}

func TestOverviewProblems_ChecksEveryFileThePageShows(t *testing.T) {
	problems := OverviewProblems(tree(map[string]string{
		"skills/a/SKILL.md":           skillFile("a", "A.\n"),
		"skills/a/overview.md":        fullOverview,
		"skills/a/media/demo.mp4":     mp4,
		"skills/a/media/poster.png":   png,
		"skills/a/media/demo.vtt":     vtt,
		"skills/a/media/slide-1.png":  png,
		"skills/a/media/slide-2.png":  png,
		"skills/a/media/gap.png":      png,
		"skills/b/SKILL.md":           skillFile("b", "B.\n"),
		"skills/b/overview.md":        "---\ntagline: T\ncover: media/lfs.png\nvideo:\n  file: media/v.mp4\n  poster: media/big.png\n  captions: media/c.vtt\ngallery:\n  - file: media/gone.png\n    alt: Gone\n  - file: media/fake.png\n    alt: Fake\n---\n\nPitch. ![](media/x.png) ![Out](../a/media/gap.png) ![Loose](notes.png) ![Bare](media/bare) ![Wrong](media/wrong.jpg) ![Shout](media/shout.PNG) <img src=\"x.png\">\n",
		"skills/b/media/lfs.png":      "version https://git-lfs.github.com/spec/v1\noid sha256:abc\nsize 12\n",
		"skills/b/notes.png":          png,
		"skills/b/media/v.mp4":        webm,
		"skills/b/media/big.png":      png + strings.Repeat("x", MaxReadmeImageBytes),
		"skills/b/media/c.vtt":        "1\n00:00:00,000 --> 00:00:02,000\nHi\n",
		"skills/b/media/fake.png":     "not an image",
		"skills/b/media/bare":         png,
		"skills/b/media/wrong.jpg":    png,
		"skills/b/media/shout.PNG":    png,
		"skills/f/SKILL.md":           skillFile("f", "F.\n"),
		"skills/f/overview.md":        "---\ntagline: T\nvideo:\n  file: media/v.mp4\n  poster: media/p.png\n  captions: media/c.vtt\n---\n\nPitch.\n",
		"skills/f/media/v.mp4":        mp4,
		"skills/f/media/p.png":        png,
		"skills/f/media/c.vtt":        "WEBVTT\n\n" + strings.Repeat("x", MaxCaptionsBytes),
		"skills/d/SKILL.md":           skillFile("d", "D.\n"),
		"skills/d/overview.md":        string(OverviewDraft()),
		"skills/e/SKILL.md":           skillFile("e", "E.\n"),
		"skills/e/overview.md":        "---\ntagline: " + strings.Repeat("a", MaxTaglineLength+1) + "\n---\n\nPitch.\n",
		"stacks/fk/overview.md":       "---\ntagline: T\nvideo:\n  file: media/v.webm\n  poster: media/p.png\n---\n\nPitch.\n",
		"stacks/fk/media/v.webm":      webm + strings.Repeat("x", MaxVideoBytes),
		"stacks/fk/media/p.png":       png,
		"stacks/fk/skills/c/SKILL.md": skillFile("c", "C.\n"),
	}))
	got := map[string][]string{}
	for _, problem := range problems {
		got[problem.Location] = append(got[problem.Location], problem.Problem)
	}
	if a := got["skills/src/skills/a/overview.md"]; len(a) > 0 {
		t.Errorf("a's valid page has problems: %q", a)
	}
	b := got["skills/src/skills/b/overview.md"]
	for _, want := range []string{
		"cover names media/lfs.png, which is a Git LFS pointer",
		"video.file names media/v.mp4, which isn't an MP4 or WebM video",
		"video.poster names media/big.png, which is larger than 2 MB",
		"video.captions names media/c.vtt, which isn't a WebVTT file",
		"gallery[0] names media/gone.png, which doesn't exist in skills/src/skills/b/",
		"gallery[1] names media/fake.png, which isn't a PNG, JPEG, WebP, or GIF image",
		"the image media/x.png has no alt text",
		"the image ../a/media/gap.png is outside skills/src/skills/b/",
		"the image notes.png names notes.png, which isn't in media/",
		// A catalog shows only images with an image's extension, so check refuses the rest.
		"the image media/bare names media/bare, which isn't a PNG, JPEG, WebP, or GIF image with its extension",
		"the image media/wrong.jpg names media/wrong.jpg, which isn't a PNG, JPEG, WebP, or GIF image with its extension",
		"the image media/shout.PNG names media/shout.PNG, which has the extension .PNG; rename it to end in .png",
		"an HTML <img> tag",
	} {
		if !slices.ContainsFunc(b, func(problem string) bool { return strings.HasPrefix(problem, want) }) {
			t.Errorf("missing %q in %q", want, b)
		}
	}
	if len(b) != 13 {
		t.Errorf("b's problems = %q, want 13", b)
	}
	if f := got["skills/src/skills/f/overview.md"]; len(f) != 1 || f[0] != "video.captions names media/c.vtt, which is larger than 1 MB" {
		t.Errorf("large captions' problems = %q, want one about their size", f)
	}
	if d := got["skills/src/skills/d/overview.md"]; len(d) != 1 || !strings.HasPrefix(d[0], "it's still the starter page") {
		t.Errorf("the starter page's problems = %q, want one saying it's the starter", d)
	}
	if e := got["skills/src/skills/e/overview.md"]; len(e) != 1 || e[0] != "tagline: is 121 characters; keep it to 120 or fewer" {
		t.Errorf("a long tagline's problems = %q, want one naming the field", e)
	}
	if fk := got["skills/src/stacks/fk/overview.md"]; len(fk) != 1 || !strings.Contains(fk[0], "larger than 10 MB") {
		t.Errorf("stack's problems = %q, want one about the video's size", fk)
	}
}

func TestMissingOverviews_ListsSkillsAndStacksWithoutAPage(t *testing.T) {
	missing := MissingOverviews(tree(map[string]string{
		"skills/a/SKILL.md":           skillFile("a", "A.\n"),
		"skills/a/overview.md":        "---\ntagline: T\n---\n\nPitch.\n",
		"skills/b/SKILL.md":           skillFile("b", "B.\n"),
		"stacks/fk/README.md":         "# FK\n",
		"stacks/fk/skills/c/SKILL.md": skillFile("c", "C.\n"),
	}))
	if want := []string{"skills/src/skills/b", "skills/src/stacks/fk", "skills/src/stacks/fk/skills/c"}; !slices.Equal(missing, want) {
		t.Fatalf("missing = %q, want %q", missing, want)
	}
}

func TestBuild_NeverShipsTheOverviewPageOrMedia(t *testing.T) {
	library, problems := Build(tree(map[string]string{
		"stacks/fk/README.md":               "# FK\n\n![The canvas](media/canvas.png)\n",
		"stacks/fk/overview.md":             "---\ntagline: T\n---\n\nPitch.\n",
		"stacks/fk/media/canvas.png":        png,
		"stacks/fk/skills/a/SKILL.md":       skillFile("a", "Read [the guide](guide.md).\n"),
		"stacks/fk/skills/a/guide.md":       "Guide.\n",
		"stacks/fk/skills/a/README.md":      "# A\n\n![Shot](media/shot.png)\n",
		"stacks/fk/skills/a/overview.md":    fullOverview,
		"stacks/fk/skills/a/media/shot.png": png,
		"stacks/fk/skills/a/media/demo.mp4": mp4,
	}))
	if len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	if got, want := slices.Sorted(maps.Keys(library.Skills["a"].Files)), []string{"SKILL.md", "guide.md"}; !slices.Equal(got, want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
}

func TestBuild_RejectsALinkToTheOverviewPageOrMedia(t *testing.T) {
	for _, test := range []struct{ name, link, want string }{
		{"its overview page", "overview.md", "names the skill's overview.md, which is reserved for the page catalogs show, stays in skills/src/, and never ships"},
		{"its media", "media/demo.mp4", "in the skill's media/ folder, which holds its page's images and video and never ships"},
		{"another skill's overview page", "../b/overview.md", "names skills/src/skills/b/overview.md, which stays with skill b in skills/src/ and never ships"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, problems := Build(tree(map[string]string{
				"skills/a/SKILL.md":       skillFile("a", "See [it]("+test.link+").\n"),
				"skills/a/overview.md":    "---\ntagline: T\n---\n\nPitch.\n",
				"skills/a/media/demo.mp4": mp4,
				"skills/b/SKILL.md":       skillFile("b", "B.\n"),
				"skills/b/overview.md":    "---\ntagline: T\n---\n\nPitch.\n",
			}))
			if len(problems) != 1 || !strings.Contains(problems[0].Problem, test.want) {
				t.Fatalf("problems = %+v, want one containing %q", problems, test.want)
			}
		})
	}
}

func TestOverviewProblems_ReportsADefaultCoversProblemOnce(t *testing.T) {
	problems := OverviewProblems(tree(map[string]string{
		"skills/a/SKILL.md":    skillFile("a", "A.\n"),
		"skills/a/overview.md": "---\ntagline: T\nvideo:\n  file: media/v.mp4\n  poster: media/p.png\n---\n\nPitch.\n",
		"skills/a/media/v.mp4": mp4,
		"skills/a/media/p.png": png + strings.Repeat("x", MaxReadmeImageBytes),
	}))
	if len(problems) != 1 || !strings.HasPrefix(problems[0].Problem, "video.poster names media/p.png, which is larger than 2 MB") {
		t.Fatalf("problems = %+v, want one about the poster", problems)
	}
}

func TestParseOverview_AcceptsEachLimit(t *testing.T) {
	text := "---\ntagline: " + strings.Repeat("é", MaxTaglineLength) + "\nsummary: " + strings.Repeat("é", MaxSummaryLength) +
		"\ngallery:\n" + strings.Repeat("  - file: media/g.png\n    alt: G\n", MaxGalleryImages) + "---\n\nPitch.\n"
	page, err := ParseOverview([]byte(text), "overview.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Gallery) != MaxGalleryImages {
		t.Errorf("gallery has %d images, want %d", len(page.Gallery), MaxGalleryImages)
	}
}

// TestIsPageFile finds the overview pages and media of standalone skills, stacks, and stack skills, and nothing else.
func TestIsPageFile(t *testing.T) {
	for file, want := range map[string]bool{
		"skills/build/overview.md":              true,
		"skills/build/media/a.png":              true,
		"skills/build/media/sub/b.webm":         true,
		"stacks/5k/overview.md":                 true,
		"stacks/5k/media/slide.png":             true,
		"stacks/5k/skills/build/overview.md":    true,
		"stacks/5k/skills/build/media/demo.mp4": true,
		"skills/build/SKILL.md":                 false,
		"skills/build/references/overview.md":   false,
		"skills/build/media":                    false,
		"stacks/5k/shared/media/a.png":          false,
		"stacks/5k/skills/media/a.png":          false,
		"shared/media/a.png":                    false,
		"shared/overview.md":                    false,
	} {
		if got := IsPageFile(file); got != want {
			t.Errorf("IsPageFile(%q) = %v, want %v", file, got, want)
		}
	}
}

// A starter page can't be released, so it alone doesn't count as an overview page that raises minTrailguideVersion.
func TestOverviewContent_CountsWrittenPagesAndMediaButNotTheStarterPage(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"starter page", map[string]string{"skills/a/SKILL.md": skillFile("a", "A.\n"), "skills/a/overview.md": string(OverviewDraft())}, ""},
		{"written page", map[string]string{"skills/a/SKILL.md": skillFile("a", "A.\n"), "skills/a/overview.md": "---\ntagline: T\n---\n\nPitch.\n"}, "overview pages"},
		{"media only", map[string]string{"skills/a/SKILL.md": skillFile("a", "A.\n"), "skills/a/media/x.png": "png"}, "files in media/ folders"},
		{"starter page and media", map[string]string{"skills/a/SKILL.md": skillFile("a", "A.\n"), "skills/a/overview.md": string(OverviewDraft()), "skills/a/media/x.png": "png"}, "files in media/ folders"},
	} {
		if got := OverviewContent(tree(tc.files)); got != tc.want {
			t.Errorf("%s: OverviewContent = %q, want %q", tc.name, got, tc.want)
		}
	}
}
