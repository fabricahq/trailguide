// Check that links to a rule from a source with a path name the rule's file in the repository.

package build

import "testing"

// TestSourceLink_NamesTheFileUnderTheSourcePath links a rule of a source with a path to its file under that folder.
func TestSourceLink_NamesTheFileUnderTheSourcePath(t *testing.T) {
	origin := ruleOrigin{Source: "team", File: "techs/go/errors.md", Repository: "https://github.com/example/mono.git", Path: "team", Commit: "0123456789abcdef0123456789abcdef01234567", rootLayout: true}
	link, err := sourceLink(origin, "rules/team/techs/go/errors.md")
	if err != nil {
		t.Fatal(err)
	}
	if want := "https://github.com/example/mono/blob/0123456789abcdef0123456789abcdef01234567/team/rules/techs/go/errors.md"; link != want {
		t.Fatalf("link = %s, want %s", link, want)
	}
}
