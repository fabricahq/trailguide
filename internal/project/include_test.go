// Test how add skill and add rule name a source they add, and read SOURCE:SELECTOR.

package project

import (
	"testing"

	"github.com/fabricahq/trailguide/internal/rules"
)

func TestSourceName_NamesASourceAfterItsRepository(t *testing.T) {
	config := rules.Configuration{Sources: []rules.Source{{Name: "public-library"}}}
	for repository, want := range map[string]string{
		"https://github.com/fabricahq/public-library.git": "public-library-2",
		"https://github.com/fabricahq/.trailguide.git":    "fabricahq",
		"git@github.com:fabricahq/.trailguide.git":        "fabricahq",
		"git@fixture.invalid:rules":                       "rules",
		"https://example.com/Team_Skills/":                "team-skills",
	} {
		if got := sourceName(config, repository); got != want {
			t.Errorf("%s: %q, want %q", repository, got, want)
		}
	}
}

func TestParseIncludeTarget_SplitsAtTheLastColon(t *testing.T) {
	target, err := ParseIncludeTarget("git@github.com:fabricahq/public-library.git:practices/testing/*", "x")
	if err != nil || target.Source != "git@github.com:fabricahq/public-library.git" || target.Selector != "practices/testing/*" {
		t.Fatal(target, err)
	}
	for _, value := range []string{"practices/testing", ":skills/review", "team:"} {
		if _, err := ParseIncludeTarget(value, "x"); err == nil {
			t.Errorf("%q: no error", value)
		}
	}
}
