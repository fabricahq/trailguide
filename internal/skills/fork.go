// Rewrite the frontmatter of a skill's SKILL.md for its fork, a copy that a project or library authors.

package skills

import (
	"slices"
	"strconv"
	"strings"
)

// Fork returns data, a SKILL.md whose metadata is metadata, with frontmatter that names the skill name, which a
// SKILL.md from a repository that isn't a library can lack, with skillsUsed and rulesUsed as its
// trailguide-skills-used and trailguide-rules-used, and without the provenance of the copy it was made from, its
// trailguide-forked-from and trailguide-stack, since Trail Guide writes the fork's own into the copies it builds and
// installs. It rewrites only what
// differs, replacing a list it changes with a block string. It reports false when the result doesn't read back as
// exactly that, with the description, type, and reserved keys unchanged, such as for a list inside a flow mapping,
// which it can't edit.
func Fork(data []byte, metadata Metadata, name string, skillsUsed, rulesUsed []string) ([]byte, bool) {
	text := string(data)
	eol := lineEnding(text)
	// A quoted name stays a string even when it reads as a number or a boolean, such as 2048.
	nameLine := "name: " + strconv.Quote(name) + eol
	switch {
	case !metadata.Frontmatter:
		text = "---" + eol + nameLine + "---" + eol + text
	case metadata.Name == "":
		opening, rest, _ := strings.Cut(text, "\n")
		text = opening + "\n" + nameLine + rest
	}
	if !slices.Equal(skillsUsed, metadata.SkillsUsed) {
		text = setMetadata(text, SkillsUsedKey, skillsUsed, true, eol)
	}
	if !slices.Equal(rulesUsed, metadata.RulesUsed) {
		text = setMetadata(text, RulesUsedKey, rulesUsed, true, eol)
	}
	if metadata.ForkedFrom != "" || metadata.Stack != "" {
		text = withoutProvenance(text)
	}
	forked, err := ReadMetadata([]byte(text), "")
	want := metadata
	want.Name, want.SkillsUsed, want.RulesUsed, want.ForkedFrom, want.Stack, want.Frontmatter = name, skillsUsed, rulesUsed, "", "", true
	return []byte(text), err == nil && sameMetadata(forked, want)
}

// sameMetadata reports whether a and b read the same, treating a nil list and an empty one alike.
func sameMetadata(a, b Metadata) bool {
	return a.Name == b.Name && a.Description == b.Description && a.Type == b.Type && a.ForkedFrom == b.ForkedFrom && a.Stack == b.Stack && a.Interface == b.Interface && a.Frontmatter == b.Frontmatter && slices.Equal(a.RulesUsed, b.RulesUsed) && slices.Equal(a.SkillsUsed, b.SkillsUsed) && slices.Equal(a.ReservedKeys, b.ReservedKeys)
}

// setMetadata returns text, a SKILL.md whose frontmatter starts at its first line, with key of the top-level metadata
// block mapping set to values: one per line as a literal block string when block is set, or else the one value,
// written as given, on the key's line. It adds the key, and the mapping, when missing, and removes the key when values
// is nil, and the mapping with it when the key was all it held. eol ends each line it writes. It returns text
// unchanged when the frontmatter has no closing line or metadata isn't a block mapping, which the caller detects by
// reading the result.
func setMetadata(text, key string, values []string, block bool, eol string) string {
	lines := strings.SplitAfter(text, "\n")
	content := func(i int) string { return strings.TrimSpace(lines[i]) }
	indent := func(i int) int { return len(lines[i]) - len(strings.TrimLeft(lines[i], " ")) }
	closing := slices.IndexFunc(lines[1:], func(line string) bool { return strings.TrimRight(line, "\r\n") == "---" }) + 1
	if closing == 0 {
		return text
	}
	entry := func(at int) []string {
		switch {
		case values == nil:
			return nil
		case !block:
			return []string{strings.Repeat(" ", at) + key + ": " + values[0] + eol}
		}
		result := []string{strings.Repeat(" ", at) + key + ": |" + eol}
		for _, value := range values {
			result = append(result, strings.Repeat(" ", at+2)+value+eol)
		}
		return result
	}
	mapping := slices.IndexFunc(lines[1:closing], func(line string) bool { return strings.HasPrefix(line, "metadata:") }) + 1
	if mapping == 0 {
		if values == nil {
			return text
		}
		return strings.Join(slices.Insert(lines, closing, append([]string{"metadata:" + eol}, entry(2)...)...), "")
	}
	if value := strings.TrimSpace(strings.TrimPrefix(content(mapping), "metadata:")); value != "" && !strings.HasPrefix(value, "#") {
		return text
	}
	// last is the mapping's last line, and child the indentation of its keys, or -1 before its first key.
	last, child := mapping, -1
	for i := mapping + 1; i < closing && (content(i) == "" || indent(i) > 0); i++ {
		if content(i) == "" {
			continue
		}
		if child < 0 && !strings.HasPrefix(content(i), "#") {
			child = indent(i)
		}
		last = i
	}
	if child < 0 {
		child = 2
	}
	for i := mapping + 1; i <= last; i++ {
		if indent(i) != child || !strings.HasPrefix(content(i), key+":") {
			continue
		}
		// The value runs to the last line indented more than the key, which covers every scalar style.
		end := i
		for j := i + 1; j <= last && (content(j) == "" || indent(j) > child); j++ {
			if content(j) != "" {
				end = j
			}
		}
		if values == nil && i == mapping+1 && end == last {
			// Removing the mapping's only key removes the mapping, rather than leave it empty.
			i = mapping
		}
		return strings.Join(slices.Replace(lines, i, end+1, entry(child)...), "")
	}
	if values == nil {
		return text
	}
	return strings.Join(slices.Insert(lines, last+1, entry(child)...), "")
}
