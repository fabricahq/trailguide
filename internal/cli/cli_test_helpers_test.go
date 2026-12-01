// Test helpers shared by the authoring tests.

package cli

// authorVerb returns the verb that writes a group, rule, or skill of the scope's own: project create, or library add.
func authorVerb(scope string) string {
	if scope == "project" {
		return "create"
	}
	return "add"
}
