// Move a project configuration of schema version 2 to version 3.

package rules

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/fabricahq/trailguide/internal/decode"
)

// MigrateConfiguration returns input, a project configuration of schema version 2, as version 3: each source keeps
// its repository and ref, and its rules and skills entries move to the top-level rules and skills sections, each
// named as source:id; a skill fork becomes a skills.forks entry keyed by the fork's own skill, with from naming the
// source's skill; an exclusion with replacedBy becomes a rules.forks entry keyed by the replacing rule; skills.rename
// becomes skills.aliases; and skillTargets becomes skills.installFor, naming claude-code for claude and codex for
// agents. Moved entries keep their values and comments. The result configures the same project, which it checks
// before returning. It fails for a configuration that isn't version 2, and for one with a library section, which
// trailguide library migrate moves first.
func MigrateConfiguration(input []byte) ([]byte, error) {
	document, data, err := decode.YAML(input, "configuration")
	if err != nil {
		return nil, err
	}
	before, err := ParseConfiguration(data)
	if err != nil {
		return nil, err
	}
	switch {
	case before.Schema != 2:
		return nil, invalid("schemaVersion", "expected version 2, which this release moves to version "+strconv.Itoa(CurrentSchema))
	case before.Library != nil:
		return nil, invalid("library", "the configuration is a library's manifest too; run trailguide library migrate first, which moves the library section to library.yaml")
	}
	root := document.Content[0]
	old := root.Content
	root.Content, root.Style = nil, 0
	value := func(key string) (*yaml.Node, *yaml.Node) {
		for i := 0; i+1 < len(old); i += 2 {
			if old[i].Value == key {
				return old[i], old[i+1]
			}
		}
		return nil, nil
	}
	if key, version := value("schemaVersion"); key != nil {
		version.Value, version.Tag, version.Style = strconv.Itoa(CurrentSchema), "!!int", 0
		root.Content = append(root.Content, key, version)
	}
	for _, field := range []string{MinimumVersionField, "manageAgentsFile"} {
		if key, node := value(field); key != nil {
			root.Content = append(root.Content, key, node)
		}
	}
	sourcesKey, sources := value("sources")
	sourceSkills, sourceRules := []sourceSection{}, []sourceSection{}
	if sourcesKey != nil {
		sources.Style = 0
		if len(sources.Content) == 0 {
			sources.Style = yaml.FlowStyle
		}
		for i := 0; i+1 < len(sources.Content); i += 2 {
			name, declaration := sources.Content[i].Value, sources.Content[i+1]
			kept := []*yaml.Node{}
			for j := 0; j+1 < len(declaration.Content); j += 2 {
				switch declaration.Content[j].Value {
				case "skills":
					sourceSkills = append(sourceSkills, sourceSection{name: name, key: declaration.Content[j], fields: declaration.Content[j+1]})
				case "rules":
					sourceRules = append(sourceRules, sourceSection{name: name, key: declaration.Content[j], fields: declaration.Content[j+1]})
				default:
					kept = append(kept, declaration.Content[j], declaration.Content[j+1])
				}
			}
			declaration.Content = kept
		}
		root.Content = append(root.Content, sourcesKey, sources)
	}
	skillFields := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	if key, targets := value("skillTargets"); targets != nil {
		agents := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle, LineComment: targets.LineComment}
		for _, target := range targets.Content {
			agents.Content = append(agents.Content, textNode(TargetAgents[target.Value]))
		}
		installFor := keyNode("installFor")
		installFor.HeadComment, installFor.LineComment = key.HeadComment, key.LineComment
		skillFields.Content = append(skillFields.Content, installFor, agents)
	}
	if err := moveSkills(skillFields, sourceSkills); err != nil {
		return nil, err
	}
	if len(skillFields.Content) > 0 {
		root.Content = append(root.Content, keyNode("skills"), skillFields)
	}
	ruleFields := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	if err := moveRules(ruleFields, sourceRules); err != nil {
		return nil, err
	}
	if len(ruleFields.Content) > 0 {
		root.Content = append(root.Content, keyNode("rules"), ruleFields)
	}
	output, err := encodeYAML(document)
	if err != nil {
		return nil, err
	}
	after, err := ParseConfigurationYAML(output)
	if err != nil {
		return nil, err
	}
	if !sameProjectConfiguration(before, after) {
		return nil, invalid("configuration", "Trail Guide couldn't move the configuration to version "+strconv.Itoa(CurrentSchema)+" without changing what it selects; move it by hand, as the Configuration reference describes")
	}
	return output, nil
}

// sourceSection is the rules or skills mapping of the source named name in a version 2 configuration, under key.
type sourceSection struct {
	name   string
	key    *yaml.Node
	fields *yaml.Node
	// carried reports that the comments on key moved to an entry already.
	carried bool
}

// field returns the value of field in the section, with the comments on its key, and on the section's key until an
// earlier field took them, moved to the first of items, the field's moved entries or keys, so migrate keeps them.
func (s *sourceSection) field(field string) *yaml.Node {
	for i := 0; i+1 < len(s.fields.Content); i += 2 {
		if s.fields.Content[i].Value != field {
			continue
		}
		key, value := s.fields.Content[i], s.fields.Content[i+1]
		if len(value.Content) == 0 {
			return value
		}
		first := value.Content[0]
		// The value's own comments go too, such as one beside a flow list, whose items move without it.
		moveComments(first, value)
		moveComments(first, key)
		if !s.carried {
			s.carried = true
			moveComments(first, s.key)
		}
		return value
	}
	return nil
}

// moveComments moves the comments of from, a key Trail Guide drops, to the head of to, ahead of its own.
func moveComments(to, from *yaml.Node) {
	parts := []string{}
	for _, comment := range []string{from.HeadComment, from.LineComment, from.FootComment, to.HeadComment} {
		if comment != "" {
			parts = append(parts, comment)
		}
	}
	to.HeadComment = strings.Join(parts, "\n")
	from.HeadComment, from.LineComment, from.FootComment = "", "", ""
}

// qualify prefixes a scalar node's value with name, the source's name, as name:value.
func qualify(node *yaml.Node, name string) *yaml.Node {
	node.Value = QualifiedID(name, node.Value)
	if node.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) != 0 {
		node.Style = 0
	}
	return node
}

// qualifyEntries prefixes the id of each entry of list, a sequence of mappings, with name.
func qualifyEntries(list *yaml.Node, name string) []*yaml.Node {
	for _, entry := range list.Content {
		if id := mappingValue(entry, "id"); id != nil {
			qualify(id, name)
		}
	}
	return list.Content
}

// moveSkills adds each source's skills entries to skillFields, the version 3 skills section.
func moveSkills(skillFields *yaml.Node, sections []sourceSection) error {
	lists := map[string]*yaml.Node{}
	list := func(key string, kind yaml.Kind) *yaml.Node {
		if lists[key] == nil {
			lists[key] = child(skillFields, key, kind)
		}
		return lists[key]
	}
	taken := map[string]bool{}
	for _, field := range []string{"include", "exclude", "forks", "aliases", "uses"} {
		for i := range sections {
			section := &sections[i]
			name := section.name
			switch field {
			case "include":
				if include := section.field("include"); include != nil {
					target := list("include", yaml.SequenceNode)
					for _, item := range include.Content {
						target.Content = append(target.Content, qualify(item, name))
					}
				}
			case "exclude":
				if exclude := section.field("exclude"); exclude != nil {
					target := list("exclude", yaml.SequenceNode)
					target.Content = append(target.Content, qualifyEntries(exclude, name)...)
				}
			case "forks":
				forks := section.field("forks")
				for i := 0; forks != nil && i+1 < len(forks.Content); i += 2 {
					key, fork := forks.Content[i], forks.Content[i+1]
					as := mappingValue(fork, "as")
					if taken[as.Value] {
						return invalid("sources."+name+".skills.forks."+key.Value+".as", fmt.Sprintf("another fork is also %s, and version %d keys each fork by your skill; give each fork its own skill", as.Value, CurrentSchema))
					}
					taken[as.Value] = true
					entry := forkEntry(fork, qualify(textNode(key.Value), name), "as")
					newKey := textNode(as.Value)
					newKey.HeadComment, newKey.LineComment, newKey.FootComment = key.HeadComment, key.LineComment, key.FootComment
					target := list("forks", yaml.MappingNode)
					target.Content = append(target.Content, newKey, entry)
				}
			case "aliases":
				renames := section.field("rename")
				for i := 0; renames != nil && i+1 < len(renames.Content); i += 2 {
					target := list("aliases", yaml.MappingNode)
					target.Content = append(target.Content, qualify(renames.Content[i], name), renames.Content[i+1])
				}
			case "uses":
				uses := section.field("uses")
				for i := 0; uses != nil && i+1 < len(uses.Content); i += 2 {
					// YAML quotes a source:id in a flow list, so the qualified list is a block list.
					uses.Content[i+1].Style = 0
					for _, used := range uses.Content[i+1].Content {
						qualify(used, name)
					}
					target := list("uses", yaml.MappingNode)
					target.Content = append(target.Content, qualify(uses.Content[i], name), uses.Content[i+1])
				}
			}
		}
	}
	return nil
}

// moveRules adds each source's rules entries to ruleFields, the version 3 rules section, turning each exclusion with
// replacedBy into a rules.forks entry.
func moveRules(ruleFields *yaml.Node, sections []sourceSection) error {
	lists := map[string]*yaml.Node{}
	list := func(key string, kind yaml.Kind) *yaml.Node {
		if lists[key] == nil {
			lists[key] = child(ruleFields, key, kind)
		}
		return lists[key]
	}
	taken := map[string]bool{}
	for _, field := range []string{"include", "exclude", "pins", "forks"} {
		for i := range sections {
			section := &sections[i]
			name := section.name
			switch field {
			case "include":
				if include := section.field("include"); include != nil {
					target := list("include", yaml.SequenceNode)
					for _, item := range include.Content {
						target.Content = append(target.Content, qualify(item, name))
					}
				}
			case "pins":
				if pins := section.field("pins"); pins != nil {
					target := list("pins", yaml.SequenceNode)
					target.Content = append(target.Content, qualifyEntries(pins, name)...)
				}
			case "exclude", "forks":
				exclude := section.field("exclude")
				if exclude == nil {
					continue
				}
				for k, entry := range exclude.Content {
					replacement := mappingValue(entry, "replacedBy")
					switch {
					case field == "exclude" && replacement == nil:
						qualify(mappingValue(entry, "id"), name)
						target := list("exclude", yaml.SequenceNode)
						target.Content = append(target.Content, entry)
					case field == "forks" && replacement != nil:
						if taken[replacement.Value] {
							return invalid(fmt.Sprintf("sources.%s.rules.exclude[%d].replacedBy", name, k), fmt.Sprintf("another exclusion is also replaced by %s, and version %d keys each fork by your rule; give each its own rule", replacement.Value, CurrentSchema))
						}
						taken[replacement.Value] = true
						id := mappingValue(entry, "id")
						fork := forkEntry(entry, qualify(textNode(id.Value), name), "id", "replacedBy")
						target := list("forks", yaml.MappingNode)
						key := textNode(replacement.Value)
						key.HeadComment = entry.HeadComment
						target.Content = append(target.Content, key, fork)
					}
				}
			}
		}
	}
	for _, key := range []string{"exclude", "forks"} {
		dropEmpty(ruleFields, key)
	}
	return nil
}

// forkEntry returns a version 3 fork entry naming from, with entry's basedOn and reason fields, keeping their keys and
// comments, and with the comments of entry's dropped fields moved onto from's key.
func forkEntry(entry, from *yaml.Node, dropped ...string) *yaml.Node {
	fromKey := keyNode("from")
	fork := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{fromKey, from}}
	for _, kept := range []string{"basedOn", "reason"} {
		for i := 0; i+1 < len(entry.Content); i += 2 {
			if entry.Content[i].Value == kept {
				fork.Content = append(fork.Content, entry.Content[i], entry.Content[i+1])
			}
		}
	}
	for i := 0; i+1 < len(entry.Content); i += 2 {
		if slices.Contains(dropped, entry.Content[i].Value) {
			moveComments(fromKey, entry.Content[i+1])
			moveComments(fromKey, entry.Content[i])
		}
	}
	return fork
}

// sameProjectConfiguration reports whether before, a version 2 configuration, and after, its version 3 migration,
// configure the same sources, selections, and skill targets.
func sameProjectConfiguration(before, after Configuration) bool {
	normalize := func(config Configuration) Configuration {
		config.Schema, config.InstallFor = 0, nil
		config.SkillTargets = slices.Sorted(slices.Values(config.SkillTargets))
		config.Sources = slices.Clone(config.Sources)
		for i := range config.Sources {
			config.Sources[i].Schema = 0
		}
		return config
	}
	return reflect.DeepEqual(normalize(before), normalize(after))
}
