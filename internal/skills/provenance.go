// Record a skill's provenance, where a fork came from and the stack a skill is in, in the copies of it that Trail
// Guide builds and installs.

package skills

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"unicode"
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

// ParseForkOrigin reads value, a trailguide-forked-from as String writes it, and reports whether it has that form:
// a repository without control characters or spaces, and a skill ID of letters, digits, and . _ - / :, which a skill
// ID never repeats as //, so the last // in value ends the repository. It treats malformed text as absent rather than
// failing, since the value comes from a source's SKILL.md, which a sync shouldn't refuse over a label.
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
	if !originSkill.MatchString(origin.Skill) || strings.IndexFunc(origin.Repository, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 {
		return ForkOrigin{}, false
	}
	return origin, true
}

// originSkill matches the skill ID of a trailguide-forked-from: a path, or a curated skill's source:path.
var originSkill = regexp.MustCompile(`^[A-Za-z0-9._-]+(?:[/:][A-Za-z0-9._-]+)*$`)

// ReadProvenance returns the provenance metadata, a SKILL.md's frontmatter, records: its trailguide-forked-from, when
// ParseForkOrigin reads it, and its trailguide-stack, when it follows the skill name grammar, as every stack's name
// does. It leaves out a value in neither form, so text a source wrote by hand can't reach generated guidance.
func ReadProvenance(metadata Metadata) Provenance {
	var provenance Provenance
	if origin, ok := ParseForkOrigin(metadata.ForkedFrom); ok {
		provenance.ForkedFrom = &origin
	}
	if ValidName(metadata.Stack) {
		provenance.Stack = metadata.Stack
	}
	return provenance
}

// Provenance is what Trail Guide writes into the metadata of the copies of a skill it builds and installs, and
// never into a skill's source: where a fork came from, as trailguide-forked-from, and the stack of a library's skill,
// as trailguide-stack. The zero Provenance writes nothing.
type Provenance struct {
	ForkedFrom *ForkOrigin
	Stack      string
}

// ProvenanceKeys returns the provenance keys metadata has, in a fixed order: trailguide-forked-from, then
// trailguide-stack.
func (metadata Metadata) ProvenanceKeys() []string {
	keys := []string{}
	if metadata.forkedFromKey || metadata.ForkedFrom != "" {
		keys = append(keys, ForkedFromKey)
	}
	if metadata.stackKey || metadata.Stack != "" {
		keys = append(keys, StackKey)
	}
	return keys
}

// Unstamped returns metadata without its provenance, as the source of a built or installed copy has it, for checks
// that a built copy's stamp mustn't fail.
func (metadata Metadata) Unstamped() Metadata {
	metadata.ForkedFrom, metadata.Stack = "", ""
	metadata.forkedFromKey, metadata.stackKey = false, false
	return metadata
}

// ProvenanceProblem explains that key, ForkedFromKey or StackKey, doesn't belong in a skill's source.
func ProvenanceProblem(key string) string {
	return "metadata." + key + " is written by Trail Guide into the copies of a skill it builds and installs; remove it from the skill's source"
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

// WithoutProvenance returns data, a SKILL.md, without the trailguide-forked-from and trailguide-stack of its
// frontmatter's metadata block mapping, and without that mapping when they were all it held. It returns data
// unchanged when it has no frontmatter.
func WithoutProvenance(data []byte) []byte {
	if !bytes.HasPrefix(data, []byte("---\n")) && !bytes.HasPrefix(data, []byte("---\r\n")) {
		return data
	}
	return []byte(withoutProvenance(string(data)))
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
