// Convert test configurations of schema version 2 to version 3, and read their sources back, for the CLI tests.

package cli

import (
	"maps"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/fabricahq/trailguide/internal/rules"
)

// inVersion3 returns config, a project configuration, moved to schema version 3 when it is of version 2 and has no
// library section, so a test can build a configuration from the fields of one source.
func inVersion3(t *testing.T, config string) string {
	t.Helper()
	parsed, err := rules.ParseConfigurationYAML([]byte(config))
	if err != nil || parsed.Schema != 2 || parsed.Library != nil {
		return config
	}
	moved, err := rules.MigrateConfiguration([]byte(config))
	if err != nil {
		t.Fatal(err)
	}
	return string(moved)
}

// sourceView returns the source named name in data, a version 3 configuration, with the include lists of the
// top-level rules and skills sections that name it gathered back under it, without its name, as version 2 kept them.
func sourceView(t *testing.T, data []byte, name string) map[string]any {
	t.Helper()
	var config struct {
		Sources       map[string]map[string]any
		Rules, Skills map[string]any
	}
	if err := yaml.Unmarshal(data, &config); err != nil {
		t.Fatal(string(data), err)
	}
	view := maps.Clone(config.Sources[name])
	for field, section := range map[string]map[string]any{"rules": config.Rules, "skills": config.Skills} {
		list, _ := section["include"].([]any)
		selectors := []any{}
		for _, entry := range list {
			if rest, ok := strings.CutPrefix(entry.(string), name+":"); ok {
				selectors = append(selectors, rest)
			}
		}
		if len(selectors) > 0 {
			view[field] = map[string]any{"include": selectors}
		}
	}
	return view
}
