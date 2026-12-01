// Check how Trail Guide writes and reads a skill's provenance in SKILL.md metadata.

package skills_test

import (
	"strings"
	"testing"

	"github.com/fabricahq/trailguide/internal/skills"
)

const testCommit = "699e1e7488c53c05ca13409f40da83cd37682091"

func TestParseForkOrigin_ReadsWhatStringWrites(t *testing.T) {
	for _, origin := range []skills.ForkOrigin{
		{Repository: "https://github.com/example/pstack.git", Skill: "pstack/skills/poteto-mode", Commit: testCommit},
		{Repository: "git@github.com:example/pstack.git", Skill: "skills/tdd"},
		{Repository: "file:///tmp/lab/source", Skill: "skills/tdd", Commit: strings.Repeat("a", 64)},
		{Repository: "https://github.com/example/library.git", Skill: "pocock:skills/fix-bug", Commit: testCommit},
	} {
		got, ok := skills.ParseForkOrigin(origin.String())
		if !ok || got != origin {
			t.Errorf("skills.ParseForkOrigin(%q) = %+v, %v; want %+v", origin.String(), got, ok, origin)
		}
	}
	for _, value := range []string{"", "skills/tdd", "https://github.com/example/pstack.git", "//skills/tdd", "https://github.com/example/pstack.git//", "https://github.com/x//y\nz"} {
		if got, ok := skills.ParseForkOrigin(value); ok {
			t.Errorf("skills.ParseForkOrigin(%q) = %+v, want no origin", value, got)
		}
	}
}

func TestStamp_WritesProvenanceIntoTheMetadataMapping(t *testing.T) {
	origin := skills.ForkOrigin{Repository: "https://github.com/example/pstack.git", Skill: "skills/tdd", Commit: testCommit}
	stamp := `  trailguide-forked-from: "https://github.com/example/pstack.git//skills/tdd@` + testCommit + `"` + "\n" + `  trailguide-stack: "fk"` + "\n"
	for name, test := range map[string]struct{ in, want string }{
		"no metadata":      {"---\nname: tdd\n---\nBody\n", "---\nname: tdd\nmetadata:\n" + stamp + "---\nBody\n"},
		"other keys":       {"---\nname: tdd\nmetadata:\n  author: example\n---\nBody\n", "---\nname: tdd\nmetadata:\n  author: example\n" + stamp + "---\nBody\n"},
		"replaces a value": {"---\nname: tdd\nmetadata:\n  trailguide-stack: old\n  author: example\n---\nBody\n", "---\nname: tdd\nmetadata:\n  trailguide-stack: \"fk\"\n  author: example\n  trailguide-forked-from: \"https://github.com/example/pstack.git//skills/tdd@" + testCommit + "\"\n---\nBody\n"},
	} {
		metadata, err := skills.ReadMetadata([]byte(test.in), "SKILL.md")
		if err != nil {
			t.Fatal(err)
		}
		got, ok := skills.Stamp([]byte(test.in), metadata, skills.Provenance{ForkedFrom: &origin, Stack: "fk"})
		if !ok || string(got) != test.want {
			t.Errorf("%s: Stamp = %q, %v; want %q", name, got, ok, test.want)
		}
		read, err := skills.ReadMetadata(got, "SKILL.md")
		if err != nil || read.ForkedFrom != origin.String() || read.Stack != "fk" || len(read.ReservedKeys) != 0 {
			t.Errorf("%s: stamped metadata = %+v, %v", name, read, err)
		}
	}
	for _, in := range []string{"Body\n", "---\nname: tdd\nmetadata: {author: example}\n---\nBody\n"} {
		metadata, _ := skills.ReadMetadata([]byte(in), "SKILL.md")
		if _, ok := skills.Stamp([]byte(in), metadata, skills.Provenance{Stack: "fk"}); ok {
			t.Errorf("skills.Stamp(%q) reported success", in)
		}
	}
}

func TestCheck_RejectsProvenanceInASource(t *testing.T) {
	metadata, err := skills.ReadMetadata([]byte("---\nname: tdd\ndescription: Test first.\nmetadata:\n  trailguide-forked-from: x//y\n  trailguide-stack: fk\n---\n"), "SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	problems := skills.Check("tdd", metadata, false)
	if len(problems) != 2 || !strings.Contains(problems[0], "trailguide-forked-from is written by Trail Guide") || !strings.Contains(problems[1], "trailguide-stack is written by Trail Guide") {
		t.Fatalf("problems = %q", problems)
	}
}

func TestFork_DropsTheProvenanceOfTheCopyItForks(t *testing.T) {
	in := "---\nname: tdd\ndescription: Test first.\nmetadata:\n  author: example\n  trailguide-forked-from: \"x//y\"\n  trailguide-stack: \"fk\"\n---\nBody\n"
	metadata, err := skills.ReadMetadata([]byte(in), "SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	got, ok := skills.Fork([]byte(in), metadata, "tdd", nil, nil)
	if want := "---\nname: tdd\ndescription: Test first.\nmetadata:\n  author: example\n---\nBody\n"; !ok || string(got) != want {
		t.Fatalf("Fork = %q, %v; want %q", got, ok, want)
	}
}

// TestReadMetadata_IgnoresProvenanceItCantRead reads a skill whose provenance values aren't strings, as a repository
// that isn't a library can have, without failing and without provenance, while Check still rejects the keys in a
// skill's source, and Unstamped drops them for a built copy's check.
func TestReadMetadata_IgnoresProvenanceItCantRead(t *testing.T) {
	metadata, err := skills.ReadMetadata([]byte("---\nname: tdd\ndescription: Test first.\nmetadata:\n  trailguide-forked-from: [x]\n  trailguide-stack: {a: b}\n---\n"), "SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if provenance := skills.ReadProvenance(metadata); !provenance.IsZero() {
		t.Fatalf("provenance = %+v", provenance)
	}
	if problems := skills.Check("tdd", metadata, false); len(problems) != 2 {
		t.Fatalf("problems = %q", problems)
	}
	if problems := skills.Check("tdd", metadata.Unstamped(), false); len(problems) != 0 {
		t.Fatalf("problems without provenance = %q", problems)
	}
}
