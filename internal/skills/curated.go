// Read the skill IDs and curated sources a raw library section lists, before the manifest parser validates it.

package skills

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
)

// ListedIDs returns the skill IDs that list, a library.skills list as JSON, names, in order: each entry's text, or
// the id of an entry that gives an alias, {id: ..., alias: ...}. It skips entries it can't read and returns nil for
// a list it can't read, without validating anything, since the manifest's parser reports those.
func ListedIDs(list json.RawMessage) []string {
	var items []json.RawMessage
	if json.Unmarshal(list, &items) != nil {
		return nil
	}
	ids := []string{}
	for _, item := range items {
		var id string
		if json.Unmarshal(item, &id) != nil {
			var entry struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(item, &entry) != nil {
				continue
			}
			id = entry.ID
		}
		ids = append(ids, id)
	}
	return ids
}

// CuratedSources returns, sorted, the names of the sources the skills of section, a raw library section, curate
// from, reading only the lists in Lists, without validating anything else.
func CuratedSources(section json.RawMessage) []string {
	var library struct {
		Skills map[string]json.RawMessage `json:"skills"`
	}
	if json.Unmarshal(section, &library) != nil {
		return []string{}
	}
	names := map[string]bool{}
	for _, list := range Lists {
		for _, id := range ListedIDs(library.Skills[list]) {
			if name, _, curated := strings.Cut(id, ":"); curated {
				names[name] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(names))
}
