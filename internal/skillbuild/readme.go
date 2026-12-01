package skillbuild

import (
	"fmt"
	"strings"

	"github.com/fabricahq/trailguide/internal/rules"
)

// MaxReadmeImageBytes is the largest image a skill's README.md may show from its folder: 2 MB, so its page loads
// quickly on GitHub and in Skillmart.
const MaxReadmeImageBytes = 2 << 20

// ReadmeProblems returns the problems, sorted by location, in the README.md of each skill in tree that has one: an
// image without alt text, which people using screen readers depend on, a local image outside the skill's folder or
// missing from it, and a local image over MaxReadmeImageBytes. An image on the web, such as an https URL, needs only
// alt text. A README.md never ships, so these don't stop Build; library check reports them.
func ReadmeProblems(tree Tree) []Problem {
	sources, _, _ := Sources(tree)
	problems := []Problem{}
	for _, source := range sources {
		name := source.Folder + "/" + Readme
		text, ok := tree.Files[name]
		if !ok {
			continue
		}
		location := SourceFolder + "/" + name
		body := string(text)
		body = body[rules.MarkdownBodyStart(body):]
		for _, image := range rules.MarkdownImages(body) {
			if problem := readmeImageProblem(tree, source, location, image); problem != "" {
				problems = append(problems, Problem{Location: location, Problem: problem})
			}
		}
	}
	sortProblems(problems)
	return problems
}

// readmeImageProblem returns what's wrong with image in the README.md at repository path location of source, or empty.
func readmeImageProblem(tree Tree, source Source, location string, image rules.MarkdownImage) string {
	if strings.TrimSpace(image.Alt) == "" {
		return fmt.Sprintf("the image %s has no alt text; describe what it shows, as in ![The dashboard it builds](images/dashboard.png)", image.Destination)
	}
	target, _, local, err := rules.RelativeTarget(image.Destination, location)
	if err != nil {
		return fmt.Sprintf("the image %s can't be read as a link", image.Destination)
	}
	if !local {
		return ""
	}
	folder := source.Path() + "/"
	if !strings.HasPrefix(target, folder) {
		return fmt.Sprintf("the image %s is outside the skill's folder; keep the images its README.md shows in %s", image.Destination, folder)
	}
	data, ok := tree.Files[strings.TrimPrefix(target, SourceFolder+"/")]
	if !ok {
		return fmt.Sprintf("the image %s names %s, which doesn't exist", image.Destination, target)
	}
	if len(data) > MaxReadmeImageBytes {
		return fmt.Sprintf("the image %s is larger than 2 MB; shrink it to 2 MB or less", image.Destination)
	}
	return ""
}
