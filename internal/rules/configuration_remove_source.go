// Remove a source from a version 3 configuration, with every entry of the skills and rules sections that names it.

package rules

import (
	"fmt"
	"slices"

	"github.com/fabricahq/trailguide/internal/decode"
	"go.yaml.in/yaml/v4"
)

// RemovedEntry is one entry RemoveConfigurationSource removed: the field that held it, such as skills.include or
// rules.pins, and the entry, as the field names it: a selector, an ID, or, for forks, the project's own ID.
type RemovedEntry struct {
	Field string `json:"field"`
	Entry string `json:"entry"`
}

// SourceRemoval is what RemoveConfigurationSource took out of a configuration besides the source.
type SourceRemoval struct {
	// Entries lists each entry removed, in the order the configuration had them.
	Entries []RemovedEntry `json:"entries"`
	// SkillForks and RuleForks list the IDs of the project's own skills and rules whose fork entries named the
	// source. Their files stay, and are the project's own from then on.
	SkillForks []string `json:"skillForks"`
	RuleForks  []string `json:"ruleForks"`
}

// RemoveConfigurationSource removes the source name from input, a version 3 configuration, and every entry of the
// skills and rules sections that names it as name:id: include selectors, exclude and pin entries, the forks whose
// from names it, and the aliases and uses of its skills. It keeps comments elsewhere, drops a field, or a section,
// that its removals leave empty, keeping one that was empty already, and validates the result before returning any bytes.
func RemoveConfigurationSource(input []byte, name string) ([]byte, SourceRemoval, error) {
	removal := SourceRemoval{Entries: []RemovedEntry{}, SkillForks: []string{}, RuleForks: []string{}}
	document, data, err := decode.YAML(input, "configuration")
	if err != nil {
		return nil, removal, err
	}
	config, err := ParseConfiguration(data)
	if err != nil {
		return nil, removal, err
	}
	if config.Schema < CurrentSchema {
		return nil, removal, invalid("schemaVersion", fmt.Sprintf("the configuration is of version %d; run trailguide project migrate first", config.Schema))
	}
	if !slices.ContainsFunc(config.Sources, func(source Source) bool { return source.Name == name }) {
		return nil, removal, invalid("sources."+name, "source doesn't exist")
	}
	root := document.Content[0]
	sources := mappingValue(root, "sources")
	removeKey(sources, name)
	if len(sources.Content) == 0 {
		sources.Style = yaml.FlowStyle
	}
	names := func(value string) bool {
		source, _, ok := SourceID(value)
		return ok && source == name
	}
	for _, kind := range []string{"skills", "rules"} {
		fields := mappingValue(root, kind)
		if fields == nil || fields.Kind != yaml.MappingNode {
			continue
		}
		emptied := false
		forks := &removal.SkillForks
		if kind == "rules" {
			forks = &removal.RuleForks
		}
		for _, field := range sectionFields {
			value := mappingValue(fields, field)
			if value == nil {
				continue
			}
			where := kind + "." + field
			before := len(removal.Entries)
			switch field {
			case "include":
				removeItems(value, func(item *yaml.Node) string { return item.Value }, names, where, &removal)
			case "exclude", "pins":
				removeItems(value, func(item *yaml.Node) string {
					if id := mappingValue(item, "id"); id != nil {
						return id.Value
					}
					return ""
				}, names, where, &removal)
			case "forks":
				for i := 0; i+1 < len(value.Content); {
					own, fork := value.Content[i].Value, value.Content[i+1]
					if from := mappingValue(fork, "from"); from != nil && names(from.Value) {
						removal.Entries = append(removal.Entries, RemovedEntry{where, own})
						*forks = append(*forks, own)
						value.Content = slices.Delete(value.Content, i, i+2)
						continue
					}
					i += 2
				}
			case "aliases", "uses":
				for i := 0; i+1 < len(value.Content); {
					if key := value.Content[i].Value; names(key) {
						removal.Entries = append(removal.Entries, RemovedEntry{where, key})
						value.Content = slices.Delete(value.Content, i, i+2)
						continue
					}
					i += 2
				}
			}
			if len(removal.Entries) > before {
				dropEmpty(fields, field)
				emptied = true
			}
		}
		if emptied {
			dropEmpty(root, kind)
		}
	}
	output, err := encodeConfiguration(document)
	return output, removal, err
}

// removeItems removes from list, a sequence, each item whose key names reports, recording each as where and the key.
func removeItems(list *yaml.Node, key func(*yaml.Node) string, names func(string) bool, where string, removal *SourceRemoval) {
	list.Content = slices.DeleteFunc(list.Content, func(item *yaml.Node) bool {
		if value := key(item); names(value) {
			removal.Entries = append(removal.Entries, RemovedEntry{where, value})
			return true
		}
		return false
	})
}
