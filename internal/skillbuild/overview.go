// Read and check the overview page of a skill or stack: overview.md, a short page for people deciding whether to use
// it, with the images and video in media/ that it shows.

package skillbuild

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/fabricahq/trailguide/internal/decode"
	"github.com/fabricahq/trailguide/internal/rules"
	"github.com/fabricahq/trailguide/trailguide"
)

const (
	// MaxVideoBytes is the largest video an overview page may show: 10 MB, enough for a 60 to 90 second walkthrough
	// at 1080p, and small enough to keep a library's repository small, since Git keeps every recording forever.
	MaxVideoBytes = 10 << 20
	// MaxCaptionsBytes is the largest captions file an overview page's video may have.
	MaxCaptionsBytes = 1 << 20
	// MaxGalleryImages is the most images an overview page's gallery may hold.
	MaxGalleryImages = 12
	// MaxTaglineLength and MaxSummaryLength are the most characters an overview page's tagline and summary may have.
	MaxTaglineLength = 120
	MaxSummaryLength = 100
)

// Overview is a skill's or stack's overview page, parsed from its overview.md. Every file it names is a path relative
// to the folder that holds overview.md, such as media/demo.mp4.
type Overview struct {
	// Tagline is the page's headline: what the skill does for its reader, in one line.
	Tagline string
	// Summary is a shorter line for cards and lists, or empty when the page has none, where a catalog shows Tagline.
	Summary string
	// Cover is the image a catalog shows for the skill on cards and lists: the page's cover, or else its video's
	// poster, or else its first gallery image, or empty when it shows none.
	Cover string
	// Video is the page's video, or nil when it has none.
	Video *OverviewVideo
	// Gallery is the page's slides or screenshots, in order, or empty.
	Gallery []OverviewImage
	// Body is the page's Markdown after the front matter: its pitch, then its sections.
	Body string
}

// OverviewVideo is an overview page's video: File, the video, Poster, the image shown before it plays, Captions, a
// WebVTT file, or empty, and Title, what it shows, or empty.
type OverviewVideo struct {
	File, Poster, Captions, Title string
}

// OverviewImage is one slide or screenshot of an overview page's gallery: File, the image, Alt, what it shows for
// people who can't see it, and Caption, a line shown under it, or empty.
type OverviewImage struct {
	File, Alt, Caption string
}

// reservedName ends a problem with a file that may not be meant as an overview page: a skill's own overview.md from
// before the name was reserved.
const reservedName = "; overview.md is reserved for the page catalogs show, so rename the file if it's part of the skill"

// ParseOverview parses data, an overview.md, whose repository path is location. It checks the front matter's keys
// and values, but not the files they name; OverviewProblems checks those.
func ParseOverview(data []byte, location string) (Overview, error) {
	text := strings.TrimPrefix(string(data), "\ufeff")
	if !strings.HasPrefix(text, "---\n") && !strings.HasPrefix(text, "---\r\n") {
		return Overview{}, overviewInvalid(location, "expected front matter with at least a tagline, between --- lines, then the page's Markdown"+reservedName)
	}
	document, err := trailguide.SplitDocument(text, location)
	if err != nil {
		return Overview{}, overviewInvalid(location, "expected front matter with at least a tagline, between --- lines, then the page's Markdown"+reservedName)
	}
	// The front matter starts on the file's second line, after its opening ---.
	_, value, err := decode.YAMLAt([]byte(document.Frontmatter), location, 2)
	if err != nil {
		return Overview{}, err
	}
	fields, err := decode.Object(value, location)
	if err != nil {
		return Overview{}, err
	}
	if err := decode.KnownFields(fields, []string{"tagline", "summary", "cover", "video", "gallery"}, location); err != nil {
		var invalid *decode.ValidationError
		if errors.As(err, &invalid) {
			return Overview{}, overviewInvalid(invalid.Location, invalid.Problem+reservedName)
		}
		return Overview{}, err
	}
	page := Overview{Gallery: []OverviewImage{}, Body: document.Body}
	if _, ok := fields["tagline"]; !ok {
		return Overview{}, overviewInvalid(location, "expected a tagline: one line that says what the skill does for its reader"+reservedName)
	}
	if page.Tagline, err = shortLine(fields["tagline"], location+".tagline", MaxTaglineLength); err != nil {
		return Overview{}, err
	}
	if raw, ok := fields["summary"]; ok {
		if page.Summary, err = shortLine(raw, location+".summary", MaxSummaryLength); err != nil {
			return Overview{}, err
		}
	}
	if raw, ok := fields["cover"]; ok {
		if page.Cover, err = mediaPath(raw, location+".cover", imageMedia); err != nil {
			return Overview{}, err
		}
	}
	if raw, ok := fields["video"]; ok {
		video, err := parseVideo(raw, location+".video")
		if err != nil {
			return Overview{}, err
		}
		page.Video = &video
	}
	if raw, ok := fields["gallery"]; ok {
		if page.Gallery, err = parseGallery(raw, location+".gallery"); err != nil {
			return Overview{}, err
		}
	}
	if strings.TrimFunc(page.Body, decode.IsSpace) == "" {
		return Overview{}, overviewInvalid(location, "expected Markdown after the front matter: a short pitch, then sections such as Why it exists and How it works")
	}
	switch {
	case page.Cover != "":
	case page.Video != nil:
		page.Cover = page.Video.Poster
	case len(page.Gallery) > 0:
		page.Cover = page.Gallery[0].File
	}
	return page, nil
}

// parseVideo parses an overview page's video at location.
func parseVideo(raw json.RawMessage, location string) (OverviewVideo, error) {
	fields, err := decode.Object(raw, location)
	if err != nil {
		return OverviewVideo{}, err
	}
	if err := decode.KnownFields(fields, []string{"file", "poster", "captions", "title"}, location); err != nil {
		return OverviewVideo{}, err
	}
	var video OverviewVideo
	for _, required := range []string{"file", "poster"} {
		if _, ok := fields[required]; !ok {
			return OverviewVideo{}, overviewInvalid(location, "expected "+required+": the video's file and poster, the image shown before it plays")
		}
	}
	if video.File, err = mediaPath(fields["file"], location+".file", videoMedia); err != nil {
		return OverviewVideo{}, err
	}
	if video.Poster, err = mediaPath(fields["poster"], location+".poster", imageMedia); err != nil {
		return OverviewVideo{}, err
	}
	if raw, ok := fields["captions"]; ok {
		if video.Captions, err = mediaPath(raw, location+".captions", captionsMedia); err != nil {
			return OverviewVideo{}, err
		}
	}
	if raw, ok := fields["title"]; ok {
		if video.Title, err = decode.Line(raw, location+".title"); err != nil {
			return OverviewVideo{}, err
		}
	}
	return video, nil
}

// parseGallery parses an overview page's gallery at location.
func parseGallery(raw json.RawMessage, location string) ([]OverviewImage, error) {
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil || len(items) == 0 {
		return nil, overviewInvalid(location, "expected a list of images, each with a file and alt text")
	}
	if len(items) > MaxGalleryImages {
		return nil, overviewInvalid(location, fmt.Sprintf("has %d images; keep it to %d or fewer", len(items), MaxGalleryImages))
	}
	gallery := []OverviewImage{}
	for i, item := range items {
		where := fmt.Sprintf("%s[%d]", location, i)
		fields, err := decode.Object(item, where)
		if err != nil {
			return nil, err
		}
		if err := decode.KnownFields(fields, []string{"file", "alt", "caption"}, where); err != nil {
			return nil, err
		}
		for _, required := range []string{"file", "alt"} {
			if _, ok := fields[required]; !ok {
				return nil, overviewInvalid(where, "expected "+required+": each image needs its file and alt text that says what it shows")
			}
		}
		var image OverviewImage
		if image.File, err = mediaPath(fields["file"], where+".file", imageMedia); err != nil {
			return nil, err
		}
		if image.Alt, err = decode.Line(fields["alt"], where+".alt"); err != nil {
			return nil, err
		}
		if raw, ok := fields["caption"]; ok {
			if image.Caption, err = decode.Line(raw, where+".caption"); err != nil {
				return nil, err
			}
		}
		gallery = append(gallery, image)
	}
	return gallery, nil
}

// shortLine returns the one-line text at location, failing when it's longer than limit characters.
func shortLine(raw json.RawMessage, location string, limit int) (string, error) {
	line, err := decode.Line(raw, location)
	if err != nil {
		return "", err
	}
	if n := utf8.RuneCountInString(line); n > limit {
		return "", overviewInvalid(location, fmt.Sprintf("is %d characters; keep it to %d or fewer", n, limit))
	}
	return line, nil
}

// mediaKind is a kind of file an overview page shows: the extensions it may have, and what it must be.
type mediaKind struct {
	extensions []string
	want       string
}

var (
	imageMedia    = mediaKind{[]string{".png", ".jpg", ".jpeg", ".webp", ".gif"}, "a PNG, JPEG, WebP, or GIF image"}
	videoMedia    = mediaKind{[]string{".mp4", ".webm"}, "an MP4 or WebM video; encode it as MP4 with H.264, or as WebM"}
	captionsMedia = mediaKind{[]string{".vtt"}, "a WebVTT file, ending in .vtt"}
)

// IsOverviewImage reports whether name, a path relative to a skill's or stack's folder, is where an overview page
// may keep an image: in media/, with an image's extension.
func IsOverviewImage(name string) bool {
	return inMedia(name) && slices.Contains(imageMedia.extensions, path.Ext(name))
}

// IsPageFile reports whether file, a path relative to skills/src/, is a skill's or stack's overview.md or in its
// media/ folder: a file catalogs show and built skills never ship.
func IsPageFile(file string) bool {
	parts := strings.Split(file, "/")
	// rest is file's path relative to the skill's or stack's folder.
	var rest []string
	switch {
	case len(parts) >= 5 && parts[0] == StacksFolder && parts[2] == SkillsFolder:
		rest = parts[4:]
	case len(parts) >= 3 && (parts[0] == SkillsFolder || parts[0] == StacksFolder):
		rest = parts[2:]
	default:
		return false
	}
	return (len(rest) == 1 && rest[0] == OverviewFile) || (len(rest) > 1 && rest[0] == MediaFolder)
}

// inMedia reports whether name, a clean path relative to a page's folder, is in its media/ folder.
func inMedia(name string) bool { return strings.HasPrefix(name, MediaFolder+"/") }

// mediaPath returns the path at location, which must be in the page's media/ folder, with an extension of kind, so a
// catalog that serves the page's files by their extension serves only images, video, and captions.
func mediaPath(raw json.RawMessage, location string, kind mediaKind) (string, error) {
	name, err := decode.Path(raw, location)
	if err != nil {
		return "", err
	}
	if !inMedia(name) {
		return "", overviewInvalid(location, name+" isn't in media/; keep the page's images and video in its media/ folder")
	}
	if problem := uppercaseExtension(name); problem != "" {
		return "", overviewInvalid(location, name+" "+problem)
	}
	if !slices.Contains(kind.extensions, path.Ext(name)) {
		return "", overviewInvalid(location, name+" isn't "+kind.want)
	}
	return name, nil
}

// uppercaseExtension returns what's wrong with name when its extension has capital letters, as a phrase that follows
// the name, or empty: catalogs serve a page's files by their extension, and may not recognize .PNG as an image.
func uppercaseExtension(name string) string {
	if ext := path.Ext(name); ext != strings.ToLower(ext) {
		return "has the extension " + ext + "; rename it to end in " + strings.ToLower(ext) + ", since catalogs serve the page's files by their extension"
	}
	return ""
}

func overviewInvalid(location, problem string) error {
	return &decode.ValidationError{Location: location, Problem: problem}
}

// OverviewFolders returns the folders of tree, relative to skills/src/, that can hold an overview page: each skill's
// source folder and each stack's, sorted.
func OverviewFolders(tree Tree) []string {
	sources, stacks, _ := Sources(tree)
	folders := []string{}
	for _, source := range sources {
		folders = append(folders, source.Folder)
	}
	for stack := range maps.Keys(stacks) {
		folders = append(folders, StacksFolder+"/"+stack)
	}
	slices.Sort(folders)
	return folders
}

// MissingOverviews returns the repository paths of the folders OverviewFolders returns that have no overview.md.
func MissingOverviews(tree Tree) []string {
	missing := []string{}
	for _, folder := range OverviewFolders(tree) {
		if _, ok := tree.Files[folder+"/"+OverviewFile]; !ok {
			missing = append(missing, SourceFolder+"/"+folder)
		}
	}
	return missing
}

// OverviewProblems returns the problems, sorted by location, in each overview.md in tree: front matter it can't
// parse, and each image, video, poster, or captions file it names that is missing, outside the folder's media/
// folder, of the wrong format, or too large. Images in the page's Markdown need alt text and must be in media/ too,
// unless they're on the web, and an HTML <img> tag, which it can't check, is a problem. An overview page never
// ships, so these don't stop Build; library check reports them.
//
// A page that still carries rules.DraftMarker, as OverviewDraft writes it, is a problem of its own, so a starter page
// can't reach a catalog.
func OverviewProblems(tree Tree) []Problem {
	problems := []Problem{}
	for _, folder := range OverviewFolders(tree) {
		data, ok := tree.Files[folder+"/"+OverviewFile]
		if !ok {
			continue
		}
		location := SourceFolder + "/" + folder + "/" + OverviewFile
		if rules.HasDraftMarker(data) {
			problems = append(problems, Problem{Location: location, Problem: "it's still the starter page; write its tagline, pitch, and media, then remove its trailguide:draft marker, or delete overview.md"})
			continue
		}
		page, err := ParseOverview(data, location)
		if err != nil {
			problem := err.Error()
			var validation *decode.ValidationError
			if errors.As(err, &validation) {
				problem = validation.Problem
				if field := strings.TrimPrefix(validation.Location, location+"."); field != validation.Location {
					problem = field + ": " + problem
				}
			}
			problems = append(problems, Problem{Location: location, Problem: problem})
			continue
		}
		add := func(problem string) { problems = append(problems, Problem{Location: location, Problem: problem}) }
		media := &mediaCheck{tree: tree, folder: folder}
		// A cover that's also the poster or a gallery image is checked with it, so its problems show once.
		if page.Cover != "" && !page.showsElsewhere(page.Cover) {
			if problem := media.image("cover", page.Cover); problem != "" {
				add(problem)
			}
		}
		if page.Video != nil {
			for _, problem := range []string{media.video(page.Video.File), media.image("video.poster", page.Video.Poster), media.captions(page.Video.Captions)} {
				if problem != "" {
					add(problem)
				}
			}
		}
		for i, image := range page.Gallery {
			if problem := media.image(fmt.Sprintf("gallery[%d]", i), image.File); problem != "" {
				add(problem)
			}
		}
		if htmlImage(page.Body) {
			add("an HTML <img> tag shows an image that library check can't verify; write it in Markdown, as in ![The question tree](media/tree.png)")
		}
		for _, image := range rules.MarkdownImages(page.Body) {
			if strings.TrimSpace(image.Alt) == "" {
				add(fmt.Sprintf("the image %s has no alt text; describe what it shows, as in ![The question tree](media/tree.png)", image.Destination))
				continue
			}
			target, _, local, err := rules.RelativeTarget(image.Destination, location)
			if err != nil {
				add(fmt.Sprintf("the image %s can't be read as a link", image.Destination))
				continue
			}
			if !local {
				continue
			}
			relative, inFolder := strings.CutPrefix(target, SourceFolder+"/"+folder+"/")
			if !inFolder {
				add(fmt.Sprintf("the image %s is outside %s; keep the images the page shows in its media/ folder", image.Destination, SourceFolder+"/"+folder+"/"))
				continue
			}
			if problem := media.image("the image "+image.Destination, relative); problem != "" {
				add(problem)
			}
		}
	}
	sortProblems(problems)
	return problems
}

// showsElsewhere reports whether file is the page's video poster or one of its gallery images.
func (page Overview) showsElsewhere(file string) bool {
	if page.Video != nil && page.Video.Poster == file {
		return true
	}
	return slices.ContainsFunc(page.Gallery, func(image OverviewImage) bool { return image.File == file })
}

// mediaCheck checks the files an overview page in folder, relative to skills/src/ in tree, names.
type mediaCheck struct {
	tree   Tree
	folder string
}

// file returns the content of name, a path relative to the page's folder, or a problem naming what's wrong with it,
// which field names.
func (m *mediaCheck) file(field, name string) ([]byte, string) {
	clean := path.Clean(name)
	if clean != MediaFolder && !strings.HasPrefix(clean, MediaFolder+"/") {
		return nil, fmt.Sprintf("%s names %s, which isn't in media/; keep the page's images and video in %s/%s/", field, name, SourceFolder, m.folder+"/"+MediaFolder)
	}
	data, ok := m.tree.Files[m.folder+"/"+clean]
	if !ok {
		return nil, fmt.Sprintf("%s names %s, which doesn't exist in %s/, or Git ignores it", field, name, SourceFolder+"/"+m.folder)
	}
	if problem := uppercaseExtension(name); problem != "" {
		return nil, field + " names " + name + ", which " + problem
	}
	if strings.HasPrefix(strings.ReplaceAll(string(data[:min(len(data), 128)]), "\r\n", "\n"), "version https://git-lfs.github.com/spec/v1\n") {
		return nil, fmt.Sprintf("%s names %s, which is a Git LFS pointer; skills/src/ holds files in Git itself, so commit the file without LFS", field, name)
	}
	return data, ""
}

// imageFormat returns the extensions an image's format is written with, judged from how data starts: a PNG, JPEG,
// GIF, or WebP image's, or none when data is none of those.
func imageFormat(data []byte) []string {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return []string{".png"}
	case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
		return []string{".jpg", ".jpeg"}
	case bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")):
		return []string{".gif"}
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return []string{".webp"}
	}
	return nil
}

// image returns what's wrong with the image name, or empty: it must be a PNG, JPEG, WebP, or GIF of at most
// MaxReadmeImageBytes.
func (m *mediaCheck) image(field, name string) string {
	data, problem := m.file(field, name)
	if problem != "" {
		return problem
	}
	if !slices.Contains(imageFormat(data), path.Ext(name)) || !IsOverviewImage(path.Clean(name)) {
		return fmt.Sprintf("%s names %s, which isn't a PNG, JPEG, WebP, or GIF image with its extension, such as .png", field, name)
	}
	if len(data) > MaxReadmeImageBytes {
		return fmt.Sprintf("%s names %s, which is larger than 2 MB; shrink it to 2 MB or less", field, name)
	}
	return ""
}

// video returns what's wrong with the video name, or empty: it must be an MP4 or WebM of at most MaxVideoBytes.
func (m *mediaCheck) video(name string) string {
	data, problem := m.file("video.file", name)
	if problem != "" {
		return problem
	}
	mp4 := strings.EqualFold(path.Ext(name), ".mp4") && len(data) >= 8 && string(data[4:8]) == "ftyp"
	webm := strings.EqualFold(path.Ext(name), ".webm") && bytes.HasPrefix(data, []byte{0x1a, 0x45, 0xdf, 0xa3})
	if !mp4 && !webm {
		return fmt.Sprintf("video.file names %s, which isn't an MP4 or WebM video; encode it as MP4 with H.264, or as WebM", name)
	}
	if len(data) > MaxVideoBytes {
		return fmt.Sprintf("video.file names %s, which is larger than 10 MB; shorten it or lower its bitrate", name)
	}
	return ""
}

// captions returns what's wrong with the captions file name, or empty, also when there's none: it must be a WebVTT
// file of at most MaxCaptionsBytes.
func (m *mediaCheck) captions(name string) string {
	if name == "" {
		return ""
	}
	data, problem := m.file("video.captions", name)
	if problem != "" {
		return problem
	}
	if path.Ext(name) != ".vtt" || !bytes.HasPrefix(bytes.TrimPrefix(data, []byte("\ufeff")), []byte("WEBVTT")) {
		return fmt.Sprintf("video.captions names %s, which isn't a WebVTT file; it starts with WEBVTT and ends in .vtt", name)
	}
	if len(data) > MaxCaptionsBytes {
		return fmt.Sprintf("video.captions names %s, which is larger than 1 MB", name)
	}
	return ""
}

// OverviewDraft returns the starter overview page trailguide library add skill writes for a new skill: front matter
// and sections for the author to replace, marked with rules.DraftMarker, which library check reports until the
// author removes it.
func OverviewDraft() []byte {
	return []byte(`---
tagline: <Say what the reader gets, and how the skill delivers it, in one line of at most 120 characters.>
summary: <Optional. A shorter line for lists, at most 100 characters.>
# video:
#   file: media/demo.mp4
#   poster: media/poster.png
#   captions: media/demo.vtt
#   title: <What the walkthrough shows>
# gallery:
#   - file: media/slide-1.png
#     alt: <What the slide shows, for people who can't see it>
#     caption: <Optional. A line under the slide.>
---

` + rules.DraftMarker + `

<Pitch the skill in the imperative, in a sentence or two: "Generate a verify skill for your project...".>

## Why it exists

<The problem it solves, for someone deciding whether to install it.>

## What you get

<What the skill produces or changes.>
`)
}

// OverviewContent describes what tree, the files of skills/src/, holds for overview pages in its skills' and stacks'
// folders, which releases before 0.14.0 would ship: "overview pages" when a folder has a written page, "files in
// media/ folders" when folders have only media, or empty when they have neither. A page that still carries the draft
// marker doesn't count: check refuses it, so it can't be released, and a starter page alone shouldn't make older
// releases unable to build the library.
func OverviewContent(tree Tree) string {
	media := false
	for _, folder := range OverviewFolders(tree) {
		if data, ok := tree.Files[folder+"/"+OverviewFile]; ok && !rules.HasDraftMarker(data) {
			return "overview pages"
		}
		for name := range tree.Files {
			if strings.HasPrefix(name, folder+"/"+MediaFolder+"/") {
				media = true
				break
			}
		}
	}
	if media {
		return "files in media/ folders"
	}
	return ""
}
