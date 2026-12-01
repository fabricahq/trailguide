// Edit a version 3 configuration, whose top-level skills and rules sections hold each source's entries as
// source:id, keeping comments and existing values.

package rules

import (
	"fmt"
	"maps"
	"slices"

	"github.com/fabricahq/trailguide/internal/decode"
	"go.yaml.in/yaml/v4"
)

// NewConfiguration is the configuration project init writes, before it sets the agents to install skills for.
const NewConfiguration = "schemaVersion: 3\nsources: {}\n"

// topSections lists the top-level fields of a version 3 configuration in the order Trail Guide writes them, sources
// before the sections that use them, and skills before rules.
var topSections = []string{"schemaVersion", MinimumVersionField, "manageAgentsFile", "sources", "skills", "rules"}

// section returns the mapping of the top-level field key of root, creating it in topSections order when absent, and
// writes it in block style.
func section(root *yaml.Node, key string) *yaml.Node {
	if existing := mappingValue(root, key); existing != nil {
		existing.Style = 0
		return existing
	}
	value := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	rank := slices.Index(topSections, key)
	at := len(root.Content)
	for i := 0; i+1 < len(root.Content); i += 2 {
		if other := slices.Index(topSections, root.Content[i].Value); other > rank {
			at = i
			break
		}
	}
	root.Content = slices.Insert(root.Content, at, keyNode(key), value)
	root.Style = 0
	return value
}

// child returns the mapping or sequence key of parent, creating an empty one of kind when absent, in the order of
// sectionFields, in block style.
func child(parent *yaml.Node, key string, kind yaml.Kind) *yaml.Node {
	if existing := mappingValue(parent, key); existing != nil {
		existing.Style = 0
		return existing
	}
	tag := "!!map"
	if kind == yaml.SequenceNode {
		tag = "!!seq"
	}
	value := &yaml.Node{Kind: kind, Tag: tag}
	at := len(parent.Content)
	if rank := slices.Index(sectionFields, key); rank >= 0 {
		for i := 0; i+1 < len(parent.Content); i += 2 {
			if other := slices.Index(sectionFields, parent.Content[i].Value); other > rank {
				at = i
				break
			}
		}
	}
	parent.Content = slices.Insert(parent.Content, at, keyNode(key), value)
	parent.Style = 0
	return value
}

// sectionFields lists the fields of the skills and rules sections in the order Trail Guide writes them.
var sectionFields = []string{"installFor", "include", "exclude", "pins", "forks", "aliases", "uses"}

// dropEmpty removes key from parent when its value is an empty mapping or sequence.
func dropEmpty(parent *yaml.Node, key string) {
	if value := mappingValue(parent, key); value != nil && len(value.Content) == 0 {
		removeKey(parent, key)
	}
}

func keyNode(key string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
}

// appendToList appends each of items, as text, to the list key of parent, creating it, and skipping an item it
// already holds.
func appendToList(parent *yaml.Node, key string, items []string) {
	if len(items) == 0 {
		return
	}
	list := child(parent, key, yaml.SequenceNode)
	for _, item := range items {
		if !slices.ContainsFunc(list.Content, func(node *yaml.Node) bool { return node.Value == item }) {
			list.Content = append(list.Content, textNode(item))
		}
	}
}

// forkNode encodes a fork entry: from, basedOn when set, and reason.
func forkNode(from string, basedOn *yaml.Node, reason string) *yaml.Node {
	node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{keyNode("from"), textNode(from)}}
	if basedOn != nil {
		node.Content = append(node.Content, keyNode("basedOn"), basedOn)
	}
	return withField(node, "reason", textNode(reason))
}

func withField(node *yaml.Node, key string, value *yaml.Node) *yaml.Node {
	node.Content = append(node.Content, keyNode(key), value)
	return node
}

// commitNode encodes a commit double-quoted.
func commitNode(commit GitRef) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: commit.Canonical(), Style: yaml.DoubleQuotedStyle}
}

// appendSourceV3 adds source, named alias, to document, a version 3 configuration: its repository and ref under
// sources, and its rule and skill selections, uses, pins, exclusions, and rule forks in the top-level sections, each
// named as alias:id.
func appendSourceV3(document *yaml.Node, alias string, source Source) error {
	root := document.Content[0]
	sources := section(root, "sources")
	declaration := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{keyNode("repository"), textNode(source.Repository)}}
	if !source.Ref.IsZero() {
		declaration = withField(declaration, "ref", textNode(source.Ref.String()))
	}
	sources.Content = append(sources.Content, keyNode(alias), declaration)
	qualify := func(ids []string) []string {
		result := []string{}
		for _, id := range ids {
			result = append(result, QualifiedID(alias, id))
		}
		return result
	}
	if len(source.Skills) > 0 || len(source.SkillUses) > 0 {
		skillFields := section(root, "skills")
		appendToList(skillFields, "include", qualify(source.Skills))
		if len(source.SkillUses) > 0 {
			uses := child(skillFields, "uses", yaml.MappingNode)
			for _, id := range slices.Sorted(maps.Keys(source.SkillUses)) {
				// YAML quotes a source:id in a flow list, so the list is a block list.
				list := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
				for _, used := range qualify(source.SkillUses[id]) {
					list.Content = append(list.Content, textNode(used))
				}
				uses.Content = append(uses.Content, textNode(QualifiedID(alias, id)), list)
			}
		}
	}
	include := []string{}
	if source.Groups.Pattern != "" {
		include = append(include, source.Groups.Pattern)
	}
	for _, group := range source.Groups.Groups {
		include = append(include, group+"/*")
	}
	include = append(include, source.Rules...)
	if len(include) == 0 {
		return nil
	}
	ruleFields := section(root, "rules")
	appendToList(ruleFields, "include", qualify(include))
	return addRuleEntriesV3(ruleFields, alias, source.Pins, source.Exclude)
}

// addRuleEntriesV3 adds pins, and exclusions, to the rules section ruleFields, an exclusion with a replacement as a
// rules.forks entry keyed by the replacement, naming each rule as alias:id. An entry already there fails.
func addRuleEntriesV3(ruleFields *yaml.Node, alias string, pins map[string]Pin, exclude map[string]Exclusion) error {
	excluded, qualifiedPins := map[string]Exclusion{}, map[string]Pin{}
	for id, exclusion := range exclude {
		if exclusion.ReplacedBy == "" {
			excluded[QualifiedID(alias, id)] = exclusion
		}
	}
	for id, pin := range pins {
		qualifiedPins[QualifiedID(alias, id)] = pin
	}
	// The entries keep the order Trail Guide writes the section in: include, exclude, pins, forks.
	if err := addEntries(ruleFields, "exclude", exclusionNodes(excluded), "rules"); err != nil {
		return err
	}
	if err := addEntries(ruleFields, "pins", pinNodes(qualifiedPins), "rules"); err != nil {
		return err
	}
	for _, id := range slices.Sorted(maps.Keys(exclude)) {
		exclusion := exclude[id]
		if exclusion.ReplacedBy == "" {
			continue
		}
		forks := child(ruleFields, "forks", yaml.MappingNode)
		if mappingValue(forks, exclusion.ReplacedBy) != nil {
			return invalid("rules.forks."+exclusion.ReplacedBy, "the configuration already has this fork; edit it in the configuration instead")
		}
		var basedOn *yaml.Node
		if exclusion.BasedOn != nil {
			basedOn = versionNode(*exclusion.BasedOn)
		}
		forks.Content = append(forks.Content, textNode(exclusion.ReplacedBy), forkNode(QualifiedID(alias, id), basedOn, exclusion.Reason))
	}
	return nil
}

// editSourceV3 applies edit to the source named alias of document, a version 3 configuration that config parses,
// as EditConfigurationSource describes.
func editSourceV3(document *yaml.Node, config Configuration, alias string, edit SourceEdit) error {
	root := document.Content[0]
	declaration := mappingValue(mappingValue(root, "sources"), alias)
	index := slices.IndexFunc(config.Sources, func(source Source) bool { return source.Name == alias })
	if declaration == nil || index < 0 {
		return invalid("sources."+alias, "source doesn't exist")
	}
	source := config.Sources[index]
	declaration.Style = 0
	if !edit.Ref.IsZero() {
		setRef(declaration, edit.Ref)
	}
	if len(edit.SkillUnrename)+len(edit.SkillForks)+len(edit.SkillForkBasedOn) > 0 {
		skillFields := section(root, "skills")
		for _, id := range edit.SkillUnrename {
			if !removeKey(mappingValue(skillFields, "aliases"), QualifiedID(alias, id)) {
				return invalid(source.SkillAliasLocation(id), "the configuration has no such entry to remove")
			}
		}
		dropEmpty(skillFields, "aliases")
		for _, id := range slices.Sorted(maps.Keys(edit.SkillForks)) {
			fork := edit.SkillForks[id]
			if _, forked := source.SkillForks[id]; forked {
				return invalid(source.SkillForkLocation(id), "the project already forks this skill; remove the entry to fork it again")
			}
			forks := child(skillFields, "forks", yaml.MappingNode)
			if mappingValue(forks, fork.As) != nil {
				return invalid("skills.forks."+fork.As, "the configuration already has a fork with this ID; remove the entry to fork the skill again")
			}
			var basedOn *yaml.Node
			if !fork.BasedOn.IsZero() {
				basedOn = commitNode(fork.BasedOn)
			}
			forks.Content = append(forks.Content, textNode(fork.As), forkNode(QualifiedID(alias, id), basedOn, fork.Reason))
		}
		for _, id := range slices.Sorted(maps.Keys(edit.SkillForkBasedOn)) {
			fork, forked := source.SkillForks[id]
			entry := mappingValue(mappingValue(skillFields, "forks"), fork.As)
			if !forked || entry == nil {
				return invalid(source.SkillForkLocation(id), "the project doesn't fork this skill, so it has no basedOn commit to set")
			}
			setBasedOn(entry, commitNode(edit.SkillForkBasedOn[id]))
		}
		dropEmpty(root, "skills")
	}
	if len(edit.Pins)+len(edit.Exclude)+len(edit.Unpin)+len(edit.BasedOn) == 0 {
		return nil
	}
	if !source.HasRules() {
		return invalid(source.RuleIncludeLocation(), "the configuration includes no rules from "+alias+", so it has no rules to pin or exclude")
	}
	ruleFields := section(root, "rules")
	qualified := []string{}
	for _, id := range edit.Unpin {
		qualified = append(qualified, QualifiedID(alias, id))
	}
	if err := removeEntries(ruleFields, "pins", qualified, "rules"); err != nil {
		return err
	}
	if err := addRuleEntriesV3(ruleFields, alias, edit.Pins, edit.Exclude); err != nil {
		return err
	}
	for _, id := range slices.Sorted(maps.Keys(edit.BasedOn)) {
		replacement := source.Exclude[id].ReplacedBy
		if added, ok := edit.Exclude[id]; ok {
			replacement = added.ReplacedBy
		}
		entry := mappingValue(mappingValue(ruleFields, "forks"), replacement)
		if replacement == "" || entry == nil {
			return invalid(source.RuleExcludeLocation(id), "the project doesn't replace this rule with one of its own, so it has no basedOn version to set")
		}
		setBasedOn(entry, versionNode(edit.BasedOn[id]))
	}
	return nil
}

// setBasedOn sets the basedOn field of a fork entry to value, keeping a replaced value's comment, or adds it after
// from.
func setBasedOn(entry *yaml.Node, value *yaml.Node) {
	if existing := mappingValue(entry, "basedOn"); existing != nil {
		existing.Kind, existing.Tag, existing.Value, existing.Style = value.Kind, value.Tag, value.Value, value.Style
		return
	}
	entry.Style = 0
	at := len(entry.Content)
	for i := 0; i+1 < len(entry.Content); i += 2 {
		if entry.Content[i].Value == "from" {
			at = i + 2
		}
	}
	entry.Content = slices.Insert(entry.Content, at, keyNode("basedOn"), value)
}

// setInstallFor sets skills.installFor of document, a version 3 configuration, to the agents that read targets,
// keys of SkillTargetFolders, keeping the agents it already names for a target it keeps.
func setInstallFor(document *yaml.Node, config Configuration, targets []string) {
	agents := []string{}
	for _, agent := range config.InstallFor {
		if slices.Contains(targets, InstallAgents[agent]) {
			agents = append(agents, agent)
		}
	}
	for _, target := range targets {
		if !slices.ContainsFunc(agents, func(agent string) bool { return InstallAgents[agent] == target }) {
			agents = append(agents, TargetAgents[target])
		}
	}
	writeInstallFor(document, agents)
}

// writeInstallFor sets skills.installFor of document, a version 3 configuration, to agents, in flow style.
func writeInstallFor(document *yaml.Node, agents []string) {
	list := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}
	for _, agent := range agents {
		list.Content = append(list.Content, textNode(agent))
	}
	skillFields := section(document.Content[0], "skills")
	if existing := mappingValue(skillFields, "installFor"); existing != nil {
		*existing = *list
		return
	}
	skillFields.Content = slices.Insert(skillFields.Content, 0, keyNode("installFor"), list)
}

// SetConfigurationInstallFor sets skills.installFor of input, a version 3 configuration, to agents, keys of
// InstallAgents, in the order given, without dropping comments. The result is validated before any bytes are
// returned, so an unknown or repeated agent fails as the configuration would.
func SetConfigurationInstallFor(input []byte, agents []string) ([]byte, error) {
	document, data, err := decode.YAML(input, "configuration")
	if err != nil {
		return nil, err
	}
	config, err := ParseConfiguration(data)
	if err != nil {
		return nil, err
	}
	if config.Schema < CurrentSchema {
		return nil, invalid("schemaVersion", fmt.Sprintf("the configuration is of version %d; run trailguide project migrate first", config.Schema))
	}
	writeInstallFor(document, agents)
	return encodeConfiguration(document)
}

// InstallAgentNames lists the agents skills.installFor can name, sorted, for messages and prompts.
func InstallAgentNames() []string {
	return slices.Sorted(maps.Keys(InstallAgents))
}

// AddConfigurationIncludes adds selectors, each named as alias:selector, to the top-level include list of kind,
// "skills" or "rules", of input, a version 3 configuration that declares the source alias, skipping each selector the
// list already holds, without dropping comments. It returns the configuration and the qualified selectors it added,
// validating the result before returning any bytes.
func AddConfigurationIncludes(input []byte, alias, kind string, selectors []string) ([]byte, []string, error) {
	document, data, err := decode.YAML(input, "configuration")
	if err != nil {
		return nil, nil, err
	}
	config, err := ParseConfiguration(data)
	if err != nil {
		return nil, nil, err
	}
	if config.Schema < CurrentSchema {
		return nil, nil, invalid("schemaVersion", fmt.Sprintf("the configuration is of version %d; run trailguide project migrate first", config.Schema))
	}
	if !slices.ContainsFunc(config.Sources, func(source Source) bool { return source.Name == alias }) {
		return nil, nil, invalid("sources."+alias, "source doesn't exist")
	}
	// Look up the list without section, which restyles the section, so a selector the list already holds leaves
	// the configuration byte for byte as it was.
	var existing *yaml.Node
	if current := mappingValue(document.Content[0], kind); current != nil {
		existing = mappingValue(current, "include")
	}
	added := []string{}
	for _, selector := range selectors {
		qualified := QualifiedID(alias, selector)
		if existing != nil && slices.ContainsFunc(existing.Content, func(node *yaml.Node) bool { return node.Value == qualified }) || slices.Contains(added, qualified) {
			continue
		}
		added = append(added, qualified)
	}
	if len(added) == 0 {
		return input, added, nil
	}
	appendToList(section(document.Content[0], kind), "include", added)
	output, err := encodeConfiguration(document)
	return output, added, err
}
