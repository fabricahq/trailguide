// Name the configuration field that holds each of a source's entries, in the schema of the configuration that
// declares it.

package rules

// v3 reports whether the source comes from a version 3 configuration, whose top-level skills and rules sections
// hold its entries, each named as source:id.
func (s Source) v3() bool { return s.Schema >= CurrentSchema }

// Qualified returns id, one of the source's skills or rules, as the configuration names it: source:id in version 3, and as it is in version 2.
func (s Source) Qualified(id string) string {
	if s.v3() {
		return QualifiedID(s.Name, id)
	}
	return id
}

// section returns the location of field, skills or rules, that holds the source's entries.
func (s Source) section(field string) string {
	if s.v3() {
		return field
	}
	return "sources." + s.Name + "." + field
}

// SkillsLocation returns the location of the section with the source's skills: skills, or sources.<name>.skills.
func (s Source) SkillsLocation() string { return s.section("skills") }

// RulesLocation returns the location of the section with the source's rules: rules, or sources.<name>.rules.
func (s Source) RulesLocation() string { return s.section("rules") }

// SkillIncludeLocation returns the location of the list that selects the source's skills.
func (s Source) SkillIncludeLocation() string { return s.SkillsLocation() + ".include" }

// RuleIncludeLocation returns the location of the list that selects the source's rules.
func (s Source) RuleIncludeLocation() string { return s.RulesLocation() + ".include" }

// SkillExcludeLocation returns the location of the entry that excludes skill id, or of the exclusion of a level,
// such as recommended.
func (s Source) SkillExcludeLocation(id string) string {
	return s.SkillsLocation() + ".exclude." + s.Qualified(id)
}

// SkillForkLocation returns the location of the entry that forks skill id: in version 3, skills.forks keyed by the
// fork's own skill, and in version 2, the source's skills.forks keyed by id. A skill the source doesn't fork is
// located as version 2 locates it, by id.
func (s Source) SkillForkLocation(id string) string {
	if fork, ok := s.SkillForks[id]; ok && s.v3() {
		return "skills.forks." + fork.As
	}
	return s.SkillsLocation() + ".forks." + s.Qualified(id)
}

// SkillForksLocation returns the location of the mapping that holds the source's skill forks.
func (s Source) SkillForksLocation() string { return s.SkillsLocation() + ".forks" }

// SkillForkBasedOnLocation returns the location of the basedOn commit of the fork of skill id.
func (s Source) SkillForkBasedOnLocation(id string) string {
	return s.SkillForkLocation(id) + ".basedOn"
}

// SkillForkAsLocation returns the location that names the authored skill forking skill id: the fork's key in
// version 3, and its as field in version 2.
func (s Source) SkillForkAsLocation(id string) string {
	if s.v3() {
		return s.SkillForkLocation(id)
	}
	return s.SkillForkLocation(id) + ".as"
}

// SkillAliasLocation returns the location of the entry that installs skill id under another name: skills.aliases
// in version 3, and the source's skills.rename in version 2.
func (s Source) SkillAliasLocation(id string) string {
	if s.v3() {
		return "skills.aliases." + s.Qualified(id)
	}
	return s.SkillsLocation() + ".rename." + id
}

// SkillUsesLocation returns the location of the entry that lists the skills that skill id uses.
func (s Source) SkillUsesLocation(id string) string {
	return s.SkillsLocation() + ".uses." + s.Qualified(id)
}

// RuleExcludeLocation returns the location of the entry that excludes rule id, or a selector: in version 3, the
// rules.forks entry of the authored rule that replaces it, when one does, and otherwise its rules.exclude entry.
func (s Source) RuleExcludeLocation(id string) string {
	if exclusion, ok := s.Exclude[id]; ok && exclusion.ReplacedBy != "" && s.v3() {
		return "rules.forks." + exclusion.ReplacedBy
	}
	return s.RulesLocation() + ".exclude." + s.Qualified(id)
}

// RuleExcludesLocation returns the location of the list of the source's rule exclusions.
func (s Source) RuleExcludesLocation() string { return s.RulesLocation() + ".exclude" }

// RulePinLocation returns the location of the entry that pins rule id.
func (s Source) RulePinLocation(id string) string {
	return s.RulesLocation() + ".pins." + s.Qualified(id)
}
