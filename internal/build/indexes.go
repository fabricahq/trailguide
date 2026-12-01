// Render applicability indexes with complete entries and bounded Markdown pages.

package build

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/fabricahq/trailguide/internal/librarytree"
	"github.com/fabricahq/trailguide/internal/rules"
)

// defaultIndexMaxLines keeps ordinary summaries together before pagination. It is a provisional delivery default,
// not a threshold validated against agent compliance.
const defaultIndexMaxLines = 750

// indexPages counts Markdown source lines, including blank lines and reading instructions.
// LF and CRLF both end one line; visual wrapping does not add lines.
// indexPages splits an index at entry boundaries; every returned file fits maxLines.
// The original path is either the complete page or a complete directory of numbered parts, which partPath names.
// An entry or part directory that can't fit fails generation instead of being omitted; rule bodies are never shortened.
func indexPages(file string, partPath func(page int) string, header string, entries []string, footer string, maxLines int) (map[string]string, error) {
	if !strings.HasSuffix(file, ".md") {
		return nil, invalid(file, "expected a contained Markdown output path")
	}
	if err := validateOutputPaths(map[string]string{file: ""}); err != nil {
		return nil, err
	}
	if maxLines <= 0 {
		return nil, invalid(file, "indexMaxLines must be positive")
	}
	for _, value := range append([]string{file, header, footer}, entries...) {
		if !utf8.ValidString(value) {
			return nil, invalid(file, "index paths and content must be valid UTF-8")
		}
	}
	whole := indexDocument(header, entries, footer)
	if strings.Count(whole, "\n") <= maxLines {
		return map[string]string{file: whole}, nil
	}
	// Navigation is one source line regardless of page count or which adjacent links exist.
	// Reserve its top and bottom spacing before partitioning; render once the total is known.
	navigation := indexPageNavigation(file, partPath, 1, 1)
	overhead := strings.Count(indexDocument(navigation+"\n\n"+header, nil, indexPageFooter(footer, navigation)), "\n")
	parts := [][]string{}
	pending := []string{}
	pageLines := overhead
	for _, entry := range entries {
		entryLines := 0
		if entry != "" {
			entryLines = strings.Count(entry, "\n") + 2
		}
		if pageLines+entryLines > maxLines && len(pending) > 0 {
			parts = append(parts, pending)
			pending = nil
			pageLines = overhead
		}
		if overhead+entryLines > maxLines {
			return nil, invalid(file, "an index entry and its reading instructions exceed indexMaxLines; shorten the metadata or increase the budget")
		}
		pending = append(pending, entry)
		pageLines += entryLines
	}
	if len(pending) > 0 {
		parts = append(parts, pending)
	}
	output := map[string]string{}
	links := []string{}
	for i, entries := range parts {
		page := i + 1
		partFile := partPath(page)
		navigation := indexPageNavigation(file, partPath, page, len(parts))
		pageHeader, pageEntries, pageFooter := header, entries, footer
		if path.Dir(partFile) != path.Dir(file) {
			// Header, entries, and footer link relative to file, so a page in another folder links from its own.
			relink := func(text string) string { return relinkFrom(text, file, partFile) }
			pageHeader, pageFooter = relink(header), relink(footer)
			pageEntries = make([]string, len(entries))
			for i, entry := range entries {
				pageEntries[i] = relink(entry)
			}
		}
		output[partFile] = indexDocument(navigation+"\n\n"+pageHeader, pageEntries, indexPageFooter(pageFooter, navigation))
		links = append(links, fmt.Sprintf("- [Page %d of %d](%s)", page, len(parts), rules.RelativeLink(file, partFile)))
	}
	directory := indexDocument(header, append([]string{"Read every numbered page to inspect this complete index. Rule bodies remain in their linked files."}, links...), footer)
	if strings.Count(directory, "\n") > maxLines {
		return nil, invalid(file, "the complete index part directory exceeds indexMaxLines; increase the budget")
	}
	output[file] = directory
	return output, nil
}

// indexPartPath names a numbered sibling of the index directory file, or, for RULES.md, a numbered page in generated/,
// since only RULES.md sits beside the configuration.
func indexPartPath(file string) func(page int) string {
	directory := ""
	if file == librarytree.RulesIndex {
		directory = librarytree.Generated + "/"
	}
	return func(page int) string {
		return fmt.Sprintf("%s%s.part-%d.md", directory, strings.TrimSuffix(file, ".md"), page)
	}
}

// markdownLink matches an inline Markdown link's destination, which the builder writes without spaces or parentheses.
var markdownLink = regexp.MustCompile(`\]\(([^()\s]+)\)`)

// relinkFrom rewrites each relative link in text, written for a page at from, to reach the same file from a page at to.
// Links with a scheme, such as https:, and links to a fragment of the same page are left as they are.
func relinkFrom(text, from, to string) string {
	return markdownLink.ReplaceAllStringFunc(text, func(match string) string {
		target := match[2 : len(match)-1]
		if strings.HasPrefix(target, "#") || strings.Contains(strings.SplitN(target, "/", 2)[0], ":") {
			return match
		}
		file, fragment, _ := strings.Cut(target, "#")
		decoded, err := url.PathUnescape(file)
		if err != nil {
			return match
		}
		link := rules.RelativeLink(to, path.Join(path.Dir(from), decoded))
		if fragment != "" {
			link += "#" + fragment
		}
		return "](" + link + ")"
	})
}

// indexPageNavigation identifies the page and links directly to its neighbors and directory.
func indexPageNavigation(file string, partPath func(page int) string, page, total int) string {
	from := partPath(page)
	links := []string{fmt.Sprintf("**Page %d of %d**", page, total), "[All pages](" + rules.RelativeLink(from, file) + ")"}
	if page > 1 {
		links = append(links, "[Previous page]("+rules.RelativeLink(from, partPath(page-1))+")")
	}
	if page < total {
		links = append(links, "[Next page]("+rules.RelativeLink(from, partPath(page+1))+")")
	}
	return strings.Join(links, " | ")
}

// indexPageFooter places navigation last without introducing blank lines for an absent notice.
func indexPageFooter(footer, navigation string) string {
	if footer == "" {
		return navigation
	}
	return footer + "\n\n" + navigation
}

// indexDocument joins content, separates the footer with a thematic break, and adds one final newline.
func indexDocument(header string, entries []string, footer string) string {
	blocks := []string{}
	for _, block := range append([]string{header}, entries...) {
		if block != "" {
			blocks = append(blocks, block)
		}
	}
	if footer != "" {
		blocks = append(blocks, "---", footer)
	}
	return generatedMarkdown(strings.Join(blocks, "\n\n") + "\n")
}

// renderIndexes selects complete inline groups when both budgets permit, otherwise paginates summaries. It returns
// the group pages by path in generated/, and RULES.md, with any numbered pages, by path in the Trail Guide directory,
// where RULES.md sits beside the configuration and its numbered pages in generated/.
func renderIndexes(resolved resolution, maxLines, inlineMaxBytes int) (map[string]string, map[string]string, error) {
	if maxLines <= 0 {
		return nil, nil, invalid("indexMaxLines", "indexMaxLines must be positive")
	}
	if inlineMaxBytes < 0 {
		return nil, nil, invalid("groupInlineMaxBytes", "groupInlineMaxBytes must be nonnegative")
	}
	paths := renderSourcePaths(resolved)
	output := map[string]string{}
	groupEntries := []string{}
	for _, group := range resolved.Groups {
		file := "groups/" + group.ID + ".md"
		name := groupTitle(group)
		cues := groupReadingGuidance(group)
		groupEntries = append(groupEntries, "### "+name+"\n\n"+cues+"\n\n**Open group:** ["+name+"]("+rules.EncodeLinkPath(librarytree.Generated+"/"+file)+")")
		footer := "For other technology and practice groups, open [RULES.md](" + rules.RelativeLink(librarytree.Generated+"/"+file, librarytree.RulesIndex) + "). These files are generated. Edit source rules or configuration and rebuild to change them."
		if inlineMaxBytes > 0 && len(group.Rules) > 0 {
			page, fits, err := inlineGroupPage(group, paths, file, footer, inlineMaxBytes)
			if err != nil {
				return nil, nil, err
			}
			if fits && strings.Count(page, "\n") <= maxLines {
				output[file] = page
				continue
			}
		}
		entries := []string{}
		for _, active := range group.Rules {
			r := active.Rule
			version := ""
			if active.Origin.Version != nil {
				version = "Version: " + active.Origin.Version.String() + "\n\n"
			}
			entries = append(entries, "### "+escapeText(r.Title)+"\n\nRule ID: `"+r.ID+"`\n\n"+version+"**When to read:** "+escapeText(r.WhenToRead)+"\n\n**Impact:** "+escapeText(string(r.Impact))+"\n\n**Why it matters:** "+escapeText(r.ImpactDescription)+"\n\n**Read full rule:** ["+escapeText(r.Title)+"]("+rules.RelativeLink(file, rulePath(r))+")")
		}
		if len(entries) == 0 {
			entries = append(entries, "No active rules in this group.")
		}
		header := groupIndexHeader(group.ID, name, cues, false)
		pages, err := indexPages(file, indexPartPath(file), header, entries, footer, maxLines)
		if err != nil {
			return nil, nil, err
		}
		for path, text := range pages {
			output[path] = text
		}
	}
	header := indexHeader(resolved.Groups, len(resolved.Skills) > 0)
	index, err := indexPages(librarytree.RulesIndex, indexPartPath(librarytree.RulesIndex), header, groupEntries, "These files are generated. Edit source rules or configuration and rebuild to change them.", maxLines)
	if err != nil {
		return nil, nil, err
	}
	if err := validateOutputPaths(output); err != nil {
		return nil, nil, err
	}
	if err := validateOutputPaths(index); err != nil {
		return nil, nil, err
	}
	return output, index, nil
}

// inlineGroupPage returns a whole group or a size miss, without truncation or partial output.
func inlineGroupPage(group resolvedGroup, paths map[string][]string, file, footer string, maxBytes int) (string, bool, error) {
	header := groupIndexHeader(group.ID, groupTitle(group), groupReadingGuidance(group), true)
	bytes := len(indexDocument(header, nil, footer))
	entries := []string{}
	for _, active := range group.Rules {
		section, err := renderRule(active, paths[active.Origin.Source], file)
		if err != nil {
			return "", false, err
		}
		section = strings.TrimSuffix(section, "\n")
		bytes += len(section) + 2
		if bytes > maxBytes {
			return "", false, nil
		}
		entries = append(entries, section)
	}
	return indexDocument(header, entries, footer), true, nil
}

// groupTitle joins distinct effective names in deterministic order.
func groupTitle(group resolvedGroup) string {
	names := []string{}
	for _, guidance := range group.EffectiveGuidance {
		names = append(names, guidance.Metadata.Name)
	}
	slices.Sort(names)
	names = slices.Compact(names)
	for i, name := range names {
		names[i] = escapeText(name)
	}
	return strings.Join(names, " / ")
}

// indexHeader explains empty selections or guides agents to the resolved groups and rules, and, when the project
// installs skills, points to SKILLS.md.
func indexHeader(groups []resolvedGroup, installsSkills bool) string {
	blocks := []string{
		"# Trail Guide",
		"This project uses [Fabrica Trail Guide](https://trailguide.fabricahq.com) to declare its adopted engineering practices.",
	}
	if installsSkills {
		blocks = append(blocks, "This project also installs agent skills. See [SKILLS.md](SKILLS.md) for what each one does and where it's installed.")
	}
	hasRules := false
	for _, group := range groups {
		if len(group.Rules) > 0 {
			hasRules = true
			break
		}
	}
	if !hasRules {
		blocks = append(blocks, "**No active rules are selected for this project.**", "There is no Trail Guide guidance to load. Continue using the project’s other instructions.")
		if len(groups) > 0 {
			blocks = append(blocks, "## Technology and practice group indexes", "The selected groups below contain no active rules.")
		}
		return strings.Join(blocks, "\n\n")
	}
	return strings.Join(append(blocks,
		"## How to use this file",
		"Before planning, implementing, reviewing, testing, or diagnosing, complete these steps. Exclusions and replacements are already applied to the generated rules.",
		"1. **Assess every group.** Read every entry under **Technology and practice group indexes**, including entries on every numbered page if the index is paginated. Compare each **When to read this group** cue with your task, the code’s behavior, and surrounding contracts. Use **Description** to understand the group’s subject; use **When to read this group** to decide whether to open it. Consider practices as well as technologies; testing guidance can apply even when no test files have changed. During review or diagnosis, make this selection independently of the implementer’s selection.",
		"2. **Open every relevant or plausibly relevant group.** Follow its **Open group** link when any of its reading cues matches or could match your task. If applicability is uncertain, open the group and inspect its rules before deciding to skip it.",
		"3. **Read every rule in each opened group completely.** Follow the group’s **How to use this group** instructions. Read full rules on the page, or follow every **Read full rule** link when the page contains summaries. Follow pagination links until you have read every rule in that group. Retrieve any truncated text before continuing. If a required file cannot be read, report the missing guidance before proceeding with work that depends on it.",
		"4. **Apply the rules that govern your task.** Determine applicability from each rule’s reading cue, full guidance, and exceptions. Follow every applicable rule regardless of impact. For each reported violation, cite the rule ID, its version when the rule lists one, and concrete evidence. Determine finding severity from actual consequences; selecting a group or rule does not establish a violation.",
		"5. **Reassess when context changes.** When the task’s scope changes, repeat group selection and read any newly relevant groups. After compaction, reread this file and the rules needed for the current task before continuing.",
		"## Technology and practice group indexes",
	), "\n\n")
}

// groupIndexHeader combines resolved selection cues with the reading procedure for full rules or summaries.
func groupIndexHeader(id, name, cues string, inline bool) string {
	mode := "This page contains summaries. Before planning, implementing, reviewing, testing, or diagnosing, complete these steps."
	read := "1. **Read every rule in full.** Open every “Read full rule” link below. Read the entire rule, including its guidance and exceptions. If a read is truncated, retrieve and read the missing text before continuing."
	if inline {
		mode = "Before planning, implementing, reviewing, testing, or diagnosing, complete these steps."
		read = "1. **Read every rule below in full.** Read the entire rule, including its guidance and exceptions. If a read is truncated, retrieve and read the missing text before continuing."
	}
	return strings.Join([]string{
		"# " + name,
		"**Group ID:** `" + id + "`",
		cues,
		"## How to use this group",
		mode,
		read,
		"2. **Determine which rules apply.** Compare each rule’s “When to read” cue, guidance, and exceptions with your task, the code’s behavior, and surrounding contracts. If a rule plausibly applies, inspect the relevant code and context before deciding to skip it.",
		"3. **Follow every applicable rule.** Apply its guidance and respect its exceptions, regardless of impact. When present, use Implementation guidance for planning or code changes and Validation guidance for reviews, tests, or diagnosis. Use both when the task includes both activities.",
		"4. **Support each reported violation with evidence.** During review or diagnosis, determine applicability independently of the implementer’s rule selection. For each finding, cite the rule ID, its version when the rule lists one, and concrete evidence showing how the code violates the rule. Assess severity from the actual consequences; do not copy the rule’s impact level. Selecting a rule does not establish a violation.",
		"5. **Recheck after changes.** When the task’s scope changes, reassess which rules apply. After compaction, reread the rules needed for the current task before continuing.",
		"## Rules",
	}, "\n\n")
}

// groupReadingGuidance repeats resolved descriptions and reading cues, labeling multiple definitions by source.
func groupReadingGuidance(group resolvedGroup) string {
	blocks := []string{}
	for _, guidance := range group.EffectiveGuidance {
		metadata := guidance.Metadata
		text := "**Description:** " + escapeText(metadata.Description) + "\n\n**When to read this group:** " + escapeText(metadata.WhenToRead)
		if len(group.EffectiveGuidance) > 1 {
			text = "**" + escapeText(guidance.Source) + ": " + escapeText(metadata.Name) + ":**\n\n" + text
		}
		blocks = append(blocks, text)
	}
	return strings.Join(blocks, "\n\n")
}
