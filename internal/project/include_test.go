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
		"https://github.com/acme/2fa-rules.git":           "source-2fa-rules",
		"https://example.com/local.git":                   "local-2",
	} {
		if got := sourceName(config, repository); got != want {
			t.Errorf("%s: %q, want %q", repository, got, want)
		}
	}
}

func TestSplitTarget_EndsTheSourceWhereTheProjectsSourcesSay(t *testing.T) {
	config := rules.Configuration{Sources: []rules.Source{{Name: "team"}}}
	for value, want := range map[string][2]string{
		"team:skills/review":                                {"team", "skills/review"},
		"team:curated:skills/x":                             {"team", "curated:skills/x"},
		"fabricahq/public-library:curated:skills/x":         {"fabricahq/public-library", "curated:skills/x"},
		"git@github.com:fabricahq/lib.git:curated:skills/x": {"git@github.com:fabricahq/lib.git", "curated:skills/x"},
		"https://example.com/lib:practices/testing/*":       {"https://example.com/lib", "practices/testing/*"},
		"https://example.com:8443/lib:curated:skills/x":     {"https://example.com:8443/lib", "curated:skills/x"},
		"git@fixture.invalid:rules:techs/go/errors":         {"git@fixture.invalid:rules", "techs/go/errors"},
		"other:curated:skills/x":                            {"other", "curated:skills/x"},
		"other:skills/review":                               {"other", "skills/review"},
	} {
		if source, selector, ok := splitTarget(config, value); !ok || source != want[0] || selector != want[1] {
			t.Errorf("%s: %q, %q; want %q, %q", value, source, selector, want[0], want[1])
		}
	}
}

func TestSplitTarget_RefusesARepositoryWithoutASelector(t *testing.T) {
	for _, value := range []string{"https://github.com/o/r", "git@github.com:o/r.git"} {
		if _, _, ok := splitTarget(rules.Configuration{}, value); ok {
			t.Errorf("%s: split", value)
		}
	}
}

func TestParseIncludeTarget_RefusesWhatHasNoSourceOrSelector(t *testing.T) {
	for _, value := range []string{"practices/testing", ":skills/review", "team:"} {
		if _, err := ParseIncludeTarget(value, "x"); err == nil {
			t.Errorf("%q: no error", value)
		}
	}
}
