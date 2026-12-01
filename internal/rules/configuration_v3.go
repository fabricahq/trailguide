// Read a project configuration of schema version 3, where sources name repositories, and the top-level skills and
// rules sections name each source's skills and rules as source:id.

package rules

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/fabricahq/trailguide/internal/decode"
	"github.com/fabricahq/trailguide/internal/errs"
)

// CurrentSchema is the schema version of the project configuration this release writes and reads. A configuration
// of version 2 that isn't a library's moves to it with trailguide project migrate.
const CurrentSchema = 3

// InstallAgents maps each agent that skills.installFor can name to the skill target whose folder it reads skills
// from: .claude/skills/ for Claude Code, and .agents/skills/ for the agents that read the shared folder.
var InstallAgents = map[string]string{
	"claude-code": "claude",
	"codex":       "agents",
	"copilot":     "agents",
	"cursor":      "agents",
	"gemini-cli":  "agents",
	"opencode":    "agents",
}

// TargetAgents maps each skill target to the agent that installFor names for it when Trail Guide writes installFor
// from targets, such as when it migrates skillTargets.
var TargetAgents = map[string]string{"claude": "claude-code", "agents": "codex"}

// installAgentNames lists InstallAgents' keys, for messages.
func installAgentNames() string {
	return strings.Join(slices.Sorted(maps.Keys(InstallAgents)), ", ")
}

// SourceID splits id, a skill or rule another repository supplies as source:id, such as fabrica:skills/review, into
// the source's name and its ID in that source, which may itself name a source the library curates from, such as
// fabrica:pstack:skills/correct. It reports false when id has no source.
func SourceID(id string) (source, rest string, ok bool) {
	source, rest, ok = strings.Cut(id, ":")
	return source, rest, ok && source != "" && rest != ""
}

// QualifiedID returns rest, an ID in source, as source:rest, the way a version 3 configuration names it.
func QualifiedID(source, rest string) string { return source + ":" + rest }

// v3Fields are the top-level fields of a version 3 configuration.
var v3Fields = []string{"schemaVersion", MinimumVersionField, "manageAgentsFile", "sources", "skills", "rules"}

// parseConfigurationV3 validates fields, a version 3 configuration's top level, and returns it as a Configuration,
// each source holding the rules and skills the top-level sections name in it. It checks the shape of each section,
// gathers each source's entries by the source's name, and validates them as a source's own selection, reporting each
// problem at the version 3 field it comes from.
func parseConfigurationV3(fields map[string]json.RawMessage) (Configuration, error) {
	if _, ok := fields["skillTargets"]; ok {
		return Configuration{}, invalid("skillTargets", "a version 3 configuration names the agents to install skills for in skills.installFor, such as [claude-code, codex], and Trail Guide finds their folders; move it there")
	}
	if _, ok := fields["library"]; ok {
		return Configuration{}, invalid("library", "a library's manifest is .trailguide/library.yaml, so the configuration can't have a library section; move it there, as trailguide library migrate does")
	}
	if err := decode.KnownFields(fields, v3Fields, "configuration"); err != nil {
		return Configuration{}, err
	}
	sources, err := decode.Object(fields["sources"], "sources")
	if err != nil {
		return Configuration{}, err
	}
	minimum, err := parseMinimumVersion(fields[MinimumVersionField])
	if err != nil {
		return Configuration{}, err
	}
	result := Configuration{Schema: CurrentSchema, Sources: make([]Source, 0, len(sources)), SkillTargets: []string{}, InstallFor: []string{}, MinimumVersion: minimum}
	if raw, ok := fields["manageAgentsFile"]; ok {
		var manage *bool
		if json.Unmarshal(raw, &manage) != nil || manage == nil {
			return Configuration{}, invalid("manageAgentsFile", "expected true or false")
		}
		result.SkipAgentsFile = !*manage
	}
	gathered := newGathering(sources)
	// folders maps the name of each source with a path to it.
	folders := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(sources)) {
		where := "sources." + name
		source, err := decode.Object(sources[name], where)
		if err != nil {
			return Configuration{}, err
		}
		for _, field := range []string{"rules", "skills"} {
			if _, ok := source[field]; ok {
				return Configuration{}, invalid(where+"."+field, "a version 3 source names only its repository, ref, and optional path; select its "+field+" in the top-level "+field+" section, naming each as "+name+":id, as trailguide project migrate does")
			}
		}
		if err := decode.KnownFields(source, []string{"repository", "ref", "path"}, where); err != nil {
			return Configuration{}, err
		}
		if raw, ok := source["path"]; ok {
			folder, err := ParseSourcePath(raw, where+".path")
			if err != nil {
				return Configuration{}, err
			}
			folders[name] = folder
			delete(source, "path")
		}
		gathered.sources[name] = source
	}
	if raw, ok := fields["skills"]; ok {
		if result.InstallFor, result.SkillTargets, err = gathered.skills(raw); err != nil {
			return Configuration{}, err
		}
	}
	if raw, ok := fields["rules"]; ok {
		if err := gathered.rules(raw); err != nil {
			return Configuration{}, err
		}
	}
	repositories := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(sources)) {
		data, err := json.Marshal(gathered.sources[name])
		if err != nil {
			return Configuration{}, err
		}
		source, err := parseSource(name, data, folders[name], repositories)
		if err != nil {
			return Configuration{}, gathered.translate(err)
		}
		if source.Path != "" && (source.Ref.IsZero() || source.Ref.FollowsReleases()) {
			return Configuration{}, invalid("sources."+name+".ref", PathRefProblem(source.Ref))
		}
		source.Schema = CurrentSchema
		result.Sources = append(result.Sources, source)
	}
	return result, nil
}

// gathering collects a version 3 configuration's entries into the source objects of the version 2 shape, keyed by
// source name, that parseSource validates, and remembers where each entry came from.
type gathering struct {
	names []string
	// sources holds each source's fields: repository and ref as written, and the rules and skills objects gathered.
	sources map[string]map[string]json.RawMessage
	// objects holds the gathered rules and skills of each source before they're encoded into sources.
	objects map[string]map[string]map[string]any
	// locations maps a location in a gathered source, such as sources.team.skills.include[0], to the version 3
	// location it came from, such as skills.include[2].
	locations map[string]string
}

func newGathering(sources map[string]json.RawMessage) *gathering {
	return &gathering{names: slices.Sorted(maps.Keys(sources)), sources: map[string]map[string]json.RawMessage{}, objects: map[string]map[string]map[string]any{}, locations: map[string]string{}}
}

// source returns the name of the source that id names, failing at location when it names none or a source the
// configuration doesn't have. what describes the entry, such as "a skill".
func (g *gathering) source(id, location, what, example string) (string, string, error) {
	name, rest, ok := SourceID(id)
	if !ok {
		return "", "", invalid(location, fmt.Sprintf("name %s another repository supplies by its source and ID, such as %s, got %s", what, example, decode.Quote(id)))
	}
	if !slices.Contains(g.names, name) {
		known := "the configuration has no sources; add one with trailguide project add source"
		if len(g.names) > 0 {
			known = "the configuration's sources are " + strings.Join(g.names, ", ")
		}
		return "", "", invalid(location, fmt.Sprintf("%s names no source called %s; %s", decode.Quote(id), name, known))
	}
	return name, rest, nil
}

// section returns the object for field, rules or skills, of source name, creating it.
func (g *gathering) section(name, field string) map[string]any {
	if g.objects[name] == nil {
		g.objects[name] = map[string]map[string]any{}
	}
	if g.objects[name][field] == nil {
		g.objects[name][field] = map[string]any{}
	}
	return g.objects[name][field]
}

// appendTo appends value to the list key of source name's field section and returns the index it was given.
func (g *gathering) appendTo(name, field, key string, value any) int {
	section := g.section(name, field)
	list, _ := section[key].([]any)
	section[key] = append(list, value)
	return len(list)
}

// setIn sets id to value in the mapping key of source name's field section, reporting false when it's already set.
func (g *gathering) setIn(name, field, key, id string, value any) bool {
	section := g.section(name, field)
	mapping, _ := section[key].(map[string]any)
	if mapping == nil {
		mapping = map[string]any{}
		section[key] = mapping
	}
	if _, taken := mapping[id]; taken {
		return false
	}
	mapping[id] = value
	return true
}

// at records that from, a location in a gathered source, came from to.
func (g *gathering) at(from, to string) { g.locations[from] = to }

// encode stores each gathered section in its source's fields.
func (g *gathering) encode() error {
	for name, sections := range g.objects {
		for field, section := range sections {
			data, err := json.Marshal(section)
			if err != nil {
				return err
			}
			g.sources[name][field] = data
		}
	}
	return nil
}

// translate returns err with a location in a gathered source changed to the version 3 location it came from: the
// longest recorded location that is err's location or contains it.
func (g *gathering) translate(err error) error {
	var validation errs.ValidationError
	if !errors.As(err, &validation) {
		return err
	}
	location := validation.ValidationLocation()
	best := ""
	for from := range g.locations {
		if len(from) > len(best) && (location == from || strings.HasPrefix(location, from+".") || strings.HasPrefix(location, from+"[")) {
			best = from
		}
	}
	if best == "" {
		return err
	}
	problem := validation.ValidationProblem()
	// A section that every source shares, such as skills.include, doesn't say which source's entries are at fault.
	if shared := g.locations[best]; slices.Contains([]string{"skills", "skills.include", "rules", "rules.include"}, shared) {
		if name, _, ok := strings.Cut(strings.TrimPrefix(location, "sources."), "."); ok {
			problem = "source " + name + ": " + problem
		}
	}
	return invalid(g.locations[best]+strings.TrimPrefix(location, best), problem)
}

// list decodes a version 3 list at location.
func list(input json.RawMessage, location, expected string) ([]json.RawMessage, error) {
	var items []json.RawMessage
	if json.Unmarshal(input, &items) != nil || items == nil {
		return nil, invalid(location, expected)
	}
	return items, nil
}

// entries decodes a version 3 list of entries with an id at location, and returns each entry's fields with its
// source's name and its ID in the source.
func (g *gathering) entries(input json.RawMessage, location, what, example string, each func(i int, name, id, full string, fields map[string]json.RawMessage) error) error {
	items, err := list(input, location, "expected a list of entries, each with an id such as "+example)
	if err != nil {
		return err
	}
	for i, item := range items {
		where := fmt.Sprintf("%s[%d]", location, i)
		fields, err := decode.Object(item, where)
		if err != nil {
			return err
		}
		full, err := decode.Text(fields["id"], where+".id")
		if err != nil {
			return err
		}
		name, id, err := g.source(full, where+".id", what, example)
		if err != nil {
			return err
		}
		if err := each(i, name, id, full, fields); err != nil {
			return err
		}
	}
	return nil
}

// skills gathers the skills section's include, exclude, forks, aliases, and uses into the sources, and returns
// installFor as written and the skill targets it installs into.
func (g *gathering) skills(input json.RawMessage) ([]string, []string, error) {
	fields, err := decode.Object(input, "skills")
	if err != nil {
		return nil, nil, err
	}
	if _, ok := fields["rename"]; ok {
		return nil, nil, invalid("skills.rename", "a version 3 configuration gives a skill another name in skills.aliases, a mapping of skill IDs to names, such as fabrica:skills/review: team-review")
	}
	if err := decode.KnownFields(fields, []string{"installFor", "include", "exclude", "forks", "aliases", "uses"}, "skills"); err != nil {
		return nil, nil, err
	}
	agents, targets, err := parseInstallFor(fields["installFor"])
	if err != nil {
		return nil, nil, err
	}
	for _, name := range g.names {
		g.at("sources."+name+".skills.include", "skills.include")
		g.at("sources."+name+".skills", "skills")
	}
	if raw, ok := fields["include"]; ok {
		items, err := list(raw, "skills.include", "expected a list of skill selectors, such as [fabrica:recommended, fabrica:skills/review]")
		if err != nil {
			return nil, nil, err
		}
		for i, item := range items {
			where := fmt.Sprintf("skills.include[%d]", i)
			full, err := decode.Text(item, where)
			if err != nil {
				return nil, nil, err
			}
			name, selector, err := g.source(full, where, "a skill", "fabrica:skills/review, fabrica:recommended, or fabrica:*")
			if err != nil {
				return nil, nil, err
			}
			k := g.appendTo(name, "skills", "include", selector)
			g.at(fmt.Sprintf("sources.%s.skills.include[%d]", name, k), where)
		}
	}
	if raw, ok := fields["exclude"]; ok {
		err := g.entries(raw, "skills.exclude", "a skill", "fabrica:skills/review", func(i int, name, id, full string, entry map[string]json.RawMessage) error {
			k := g.appendTo(name, "skills", "exclude", withID(id, entry))
			g.at(fmt.Sprintf("sources.%s.skills.exclude[%d]", name, k), fmt.Sprintf("skills.exclude[%d]", i))
			g.at("sources."+name+".skills.exclude."+id, "skills.exclude."+full)
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}
	if err := g.skillForks(fields["forks"]); err != nil {
		return nil, nil, err
	}
	if err := g.mapped(fields["aliases"], "skills.aliases", "rename", "a mapping of skill IDs to the names they install as, such as fabrica:skills/review: team-review", func(name, full string, value json.RawMessage) (any, error) {
		return value, nil
	}); err != nil {
		return nil, nil, err
	}
	if err := g.mapped(fields["uses"], "skills.uses", "uses", "a mapping of skill IDs to the skills each uses, such as fabrica:skills/plan: [fabrica:skills/tdd]", func(name, full string, value json.RawMessage) (any, error) {
		where := "skills.uses." + full
		items, err := list(value, where, "list the skills "+full+" uses, such as [fabrica:skills/tdd]")
		if err != nil {
			return nil, err
		}
		used := []any{}
		for i, item := range items {
			at := fmt.Sprintf("%s[%d]", where, i)
			other, err := decode.Text(item, at)
			if err != nil {
				return nil, err
			}
			source, rest, err := g.source(other, at, "a skill", "fabrica:skills/tdd")
			if err != nil {
				return nil, err
			}
			if source != name {
				return nil, invalid(at, fmt.Sprintf("a skill uses skills from its own source, so %s names a skill of %s, such as %s", full, name, QualifiedID(name, rest)))
			}
			used = append(used, rest)
		}
		return used, nil
	}); err != nil {
		return nil, nil, err
	}
	return agents, targets, g.encode()
}

// mapped gathers a mapping keyed by skill ID, such as skills.aliases, into key of each source's skills section,
// with each value as value returns it.
func (g *gathering) mapped(input json.RawMessage, location, key, expected string, value func(name, full string, raw json.RawMessage) (any, error)) error {
	if input == nil {
		return nil
	}
	fields, err := decode.Object(input, location)
	if err != nil {
		return invalid(location, "expected "+expected)
	}
	for _, full := range slices.Sorted(maps.Keys(fields)) {
		where := location + "." + full
		name, id, err := g.source(full, where, "a skill", "fabrica:skills/review")
		if err != nil {
			return err
		}
		item, err := value(name, full, fields[full])
		if err != nil {
			return err
		}
		g.setIn(name, "skills", key, id, item)
		g.at("sources."+name+".skills."+key+"."+id, where)
	}
	return nil
}

// skillForks gathers skills.forks, a mapping of each fork's own skill ID to its from, basedOn, and reason, into the
// forks of the source each from names, keyed by the source's skill.
func (g *gathering) skillForks(input json.RawMessage) error {
	if input == nil {
		return nil
	}
	forks, err := decode.Object(input, "skills.forks")
	if err != nil {
		return invalid("skills.forks", "expected a mapping of your skills' IDs to forks, such as skills/fix-bug: {from: fabrica:skills/fix-bug, reason: ...}")
	}
	forkOf := map[string]string{}
	for _, own := range slices.Sorted(maps.Keys(forks)) {
		where := "skills.forks." + own
		fields, err := decode.Object(forks[own], where)
		if err != nil {
			return err
		}
		if err := decode.KnownFields(fields, []string{"from", "basedOn", "reason"}, where); err != nil {
			return err
		}
		if fields["from"] == nil {
			return invalid(where+".from", "expected the source's skill this skill is installed in place of, such as fabrica:skills/fix-bug")
		}
		from, err := decode.Text(fields["from"], where+".from")
		if err != nil {
			return err
		}
		name, id, err := g.source(from, where+".from", "the skill this one forks", "fabrica:skills/fix-bug")
		if err != nil {
			return err
		}
		if other, taken := forkOf[from]; taken {
			return invalid(where+".from", fmt.Sprintf("%s already forks %s; one skill of yours replaces each source's skill", other, from))
		}
		forkOf[from] = own
		fork := map[string]json.RawMessage{"as": mustJSON(own)}
		for _, field := range []string{"basedOn", "reason"} {
			if raw, ok := fields[field]; ok {
				fork[field] = raw
			}
		}
		g.setIn(name, "skills", "forks", id, fork)
		prefix := "sources." + name + ".skills.forks." + id
		g.at(prefix, where)
		g.at(prefix+".as", where)
	}
	return nil
}

// rules gathers the rules section's include, exclude, pins, and forks into the sources.
func (g *gathering) rules(input json.RawMessage) error {
	fields, err := decode.Object(input, "rules")
	if err != nil {
		return err
	}
	if err := decode.KnownFields(fields, []string{"include", "exclude", "pins", "forks"}, "rules"); err != nil {
		return err
	}
	if raw, ok := fields["include"]; ok {
		items, err := list(raw, "rules.include", "expected a list of rule selectors, such as [fabrica:techs/go/*]")
		if err != nil {
			return err
		}
		for i, item := range items {
			where := fmt.Sprintf("rules.include[%d]", i)
			full, err := decode.Text(item, where)
			if err != nil {
				return err
			}
			name, selector, err := g.source(full, where, "a rule", "fabrica:techs/go/* or fabrica:techs/go/wrap-errors")
			if err != nil {
				return err
			}
			k := g.appendTo(name, "rules", "include", selector)
			g.at(fmt.Sprintf("sources.%s.rules.include[%d]", name, k), where)
		}
	}
	for _, name := range g.names {
		g.at("sources."+name+".rules.include", "rules.include")
		g.at("sources."+name+".rules", "rules")
	}
	if raw, ok := fields["pins"]; ok {
		err := g.entries(raw, "rules.pins", "a rule", "fabrica:techs/go/wrap-errors", func(i int, name, id, full string, entry map[string]json.RawMessage) error {
			k := g.appendTo(name, "rules", "pins", withID(id, entry))
			g.at(fmt.Sprintf("sources.%s.rules.pins[%d]", name, k), fmt.Sprintf("rules.pins[%d]", i))
			g.at("sources."+name+".rules.pins."+id, "rules.pins."+full)
			return nil
		})
		if err != nil {
			return err
		}
	}
	// excluded holds each rule rules.exclude names, so a fork of one says what it conflicts with.
	excluded := map[string]bool{}
	if raw, ok := fields["exclude"]; ok {
		err := g.entries(raw, "rules.exclude", "a rule", "fabrica:techs/go/wrap-errors", func(i int, name, id, full string, entry map[string]json.RawMessage) error {
			excluded[full] = true
			for _, field := range []string{"replacedBy", "basedOn"} {
				if _, ok := entry[field]; ok {
					return invalid(fmt.Sprintf("rules.exclude[%d].%s", i, field), "a rule of yours used in place of a source's rule is a rules.forks entry, keyed by your rule's ID, such as techs/go/our-errors: {from: "+full+", basedOn: \"1.0.0\", reason: ...}; move it there")
				}
			}
			k := g.appendTo(name, "rules", "exclude", withID(id, entry))
			g.at(fmt.Sprintf("sources.%s.rules.exclude[%d]", name, k), fmt.Sprintf("rules.exclude[%d]", i))
			g.at("sources."+name+".rules.exclude."+id, "rules.exclude."+full)
			return nil
		})
		if err != nil {
			return err
		}
	}
	if raw, ok := fields["forks"]; ok {
		forks, err := decode.Object(raw, "rules.forks")
		if err != nil {
			return invalid("rules.forks", "expected a mapping of your rules' IDs to forks, such as techs/go/our-errors: {from: fabrica:techs/go/wrap-errors, reason: ...}")
		}
		forkOf := map[string]string{}
		for _, own := range slices.Sorted(maps.Keys(forks)) {
			where := "rules.forks." + own
			fields, err := decode.Object(forks[own], where)
			if err != nil {
				return err
			}
			if err := decode.KnownFields(fields, []string{"from", "basedOn", "reason"}, where); err != nil {
				return err
			}
			if fields["from"] == nil {
				return invalid(where+".from", "expected the source's rule this rule is used in place of, such as fabrica:techs/go/wrap-errors")
			}
			from, err := decode.Text(fields["from"], where+".from")
			if err != nil {
				return err
			}
			name, id, err := g.source(from, where+".from", "the rule this one forks", "fabrica:techs/go/wrap-errors")
			if err != nil {
				return err
			}
			if other, taken := forkOf[from]; taken {
				return invalid(where+".from", fmt.Sprintf("%s already forks %s; one rule of yours replaces each source's rule", other, from))
			}
			if excluded[from] {
				return invalid(where+".from", fmt.Sprintf("rules.exclude also names %s; a rule is either excluded or forked, so remove one of the entries", from))
			}
			forkOf[from] = own
			entry := map[string]json.RawMessage{"replacedBy": mustJSON(own)}
			for _, field := range []string{"basedOn", "reason"} {
				if raw, ok := fields[field]; ok {
					entry[field] = raw
				}
			}
			k := g.appendTo(name, "rules", "exclude", withID(id, entry))
			prefix := "sources." + name + ".rules.exclude"
			g.at(fmt.Sprintf("%s[%d]", prefix, k), where)
			g.at(prefix+"."+id, where)
			g.at(prefix+"."+id+".replacedBy", where)
			// A problem with the rule the entry names is a problem with from.
			g.at(fmt.Sprintf("%s[%d].id", prefix, k), where+".from")
			g.at(prefix+"."+id+".id", where+".from")
		}
	}
	return g.encode()
}

// withID returns entry's fields with id as its id.
func withID(id string, entry map[string]json.RawMessage) map[string]json.RawMessage {
	result := maps.Clone(entry)
	result["id"] = mustJSON(id)
	return result
}

// mustJSON encodes text as a JSON string.
func mustJSON(text string) json.RawMessage {
	data, _ := json.Marshal(text)
	return data
}

// parseInstallFor validates skills.installFor, a list of InstallAgents keys, each at most once, and returns it with
// the skill targets the agents read, sorted, each once. A missing field installs no copies.
func parseInstallFor(input json.RawMessage) ([]string, []string, error) {
	agents, targets := []string{}, []string{}
	if input == nil {
		return agents, targets, nil
	}
	items, err := list(input, "skills.installFor", "expected a list of agents to install skills for, such as [claude-code, codex], or [] to install no copies")
	if err != nil {
		return nil, nil, err
	}
	for i, item := range items {
		where := fmt.Sprintf("skills.installFor[%d]", i)
		var agent string
		if json.Unmarshal(item, &agent) != nil {
			return nil, nil, invalid(where, "expected an agent, one of "+installAgentNames())
		}
		target, known := InstallAgents[agent]
		if !known {
			return nil, nil, invalid(where, "expected an agent Trail Guide installs skills for, one of "+installAgentNames()+", got "+decode.Quote(agent))
		}
		if slices.Contains(agents, agent) {
			return nil, nil, invalid(where, agent+" is listed more than once; list each agent once")
		}
		agents = append(agents, agent)
		if !slices.Contains(targets, target) {
			targets = append(targets, target)
		}
	}
	slices.Sort(targets)
	return agents, targets, nil
}

// PathRefProblem explains why a source with a path can't take ref, a library release, latest-release, or the zero
// GitRef for no ref at all.
func PathRefProblem(ref GitRef) string {
	if ref.IsZero() {
		return "a source with a path needs a ref: a branch, tag, or commit, such as main; library releases tag a whole repository, so a folder of one has none"
	}
	return "a source with a path takes a branch, tag, or commit as its ref, such as main; library releases tag a whole repository, so " + ref.String() + " can't select a folder of one"
}

// ParseSourcePath validates raw, a source's path at location: a folder of the repository, relative to its root and
// written with forward slashes, such as pstack or plugins/pstack, without a leading or trailing slash, dot segments,
// backslashes, colons, or control characters, and at most maxPathSegments folders deep. It returns the path as written.
func ParseSourcePath(raw json.RawMessage, location string) (string, error) {
	folder, err := decode.Text(raw, location)
	if err != nil {
		return "", err
	}
	if err := ValidateSourcePath(folder, location); err != nil {
		return "", err
	}
	return folder, nil
}

// maxPathSegments is the most folders a source's path may name.
const maxPathSegments = 32

// ValidateSourcePath checks folder, a source's path at location, as ParseSourcePath describes.
func ValidateSourcePath(folder, location string) error {
	if folder == "" || folder == "." || !fs.ValidPath(folder) || strings.ContainsAny(folder, "\\:\x00") || !utf8.ValidString(folder) ||
		strings.ContainsFunc(folder, func(r rune) bool { return r < 32 || r == 127 }) || len(strings.Split(folder, "/")) > maxPathSegments {
		return invalid(location, fmt.Sprintf("expected a folder of the repository, relative to its root, such as pstack or plugins/pstack, at most %d folders deep, without a leading or trailing slash, . and .. segments, backslashes, colons, or control characters, got %s", maxPathSegments, decode.Quote(folder)))
	}
	return nil
}
