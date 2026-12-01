// Record a skill's provenance, where a fork came from and the stack a skill is in, in the copies of it that Trail
// Guide builds and installs.

package skills

import (
	"regexp"
	"strconv"
	"strings"
)

// ForkOrigin is where a forked skill came from: the repository that supplies the skill it forks, as the configuration
// writes it, the forked skill's ID there, and the commit whose copy the fork was made from, or empty when the
// configuration records none, such as for a replacement written from scratch.
type ForkOrigin struct {
	Repository string `json:"repository"`
	Skill      string `json:"skill"`
	Commit     string `json:"commit,omitempty"`
}

// String returns origin as trailguide-forked-from writes it: the repository, //, the skill's ID, and, when the origin
// records one, @ and the commit, such as https://github.com/example/pstack.git//skills/poteto-mode@699e1e7488c5….
// The // separates a repository from a path in it, as Terraform module sources and go-getter do.
func (origin ForkOrigin) String() string {
	value := origin.Repository + "//" + origin.Skill
	if origin.Commit != "" {
		value += "@" + origin.Commit
	}
	return value
}

// commitSuffix matches the @ and full commit SHA, SHA-1 or SHA-256, that end a trailguide-forked-from value.
var commitSuffix = regexp.MustCompile(`@([0-9a-f]{40}|[0-9a-f]{64})$`)

// ParseForkOrigin reads value, a trailguide-forked-from as String writes it, and reports whether it has that form.
// A skill ID never holds //, so the last // in value ends the repository.
func ParseForkOrigin(value string) (ForkOrigin, bool) {
	var origin ForkOrigin
	if match := commitSuffix.FindStringSubmatchIndex(value); match != nil {
		origin.Commit = value[match[2]:match[3]]
		value = value[:match[0]]
	}
	at := strings.LastIndex(value, "//")
	if at <= 0 || strings.HasSuffix(value[:at], ":") {
		return ForkOrigin{}, false
	}
	origin.Repository, origin.Skill = value[:at], value[at+2:]
	if origin.Skill == "" || strings.ContainsAny(value, "\n\r") {
		return ForkOrigin{}, false
	}
	return origin, true
}

// Provenance is what Trail Guide writes into the metadata of the copies of a skill it builds and installs, and
// never into a skill's source: where a fork came from, as trailguide-forked-from, and the stack of a library's skill,
// as trailguide-stack. The zero Provenance writes nothing.
type Provenance struct {
	ForkedFrom *ForkOrigin
	Stack      string
}

// IsZero reports whether p records nothing.
func (p Provenance) IsZero() bool { return p.ForkedFrom == nil && p.Stack == "" }

// Stamp returns data, a SKILL.md whose metadata is metadata, with each key provenance records set to its value,
// replacing any value it has, and changing nothing else. It reports false when the result doesn't read back as
// exactly that, such as for a SKILL.md without frontmatter or with metadata written as a flow mapping, which it
// can't edit.
func Stamp(data []byte, metadata Metadata, provenance Provenance) ([]byte, bool) {
	if !metadata.Frontmatter {
		return data, false
	}
	text := string(data)
	eol := lineEnding(text)
	if provenance.ForkedFrom != nil {
		metadata.ForkedFrom = provenance.ForkedFrom.String()
		text = setMetadata(text, ForkedFromKey, []string{strconv.Quote(metadata.ForkedFrom)}, false, eol)
	}
	if provenance.Stack != "" {
		metadata.Stack = provenance.Stack
		text = setMetadata(text, StackKey, []string{strconv.Quote(metadata.Stack)}, false, eol)
	}
	stamped, err := ReadMetadata([]byte(text), "")
	return []byte(text), err == nil && sameMetadata(stamped, metadata)
}

// withoutProvenance returns text, a SKILL.md, without the trailguide-forked-from and trailguide-stack of its
// metadata block mapping.
func withoutProvenance(text string) string {
	eol := lineEnding(text)
	return setMetadata(setMetadata(text, ForkedFromKey, nil, false, eol), StackKey, nil, false, eol)
}

// lineEnding returns the line ending text's first line uses: \r\n or \n.
func lineEnding(text string) string {
	if first, _, _ := strings.Cut(text, "\n"); strings.HasSuffix(first, "\r") {
		return "\r\n"
	}
	return "\n"
}
