// Check source-relative destinations and CommonMark integration through the public link API.

package rules_test

import (
	"reflect"
	"testing"

	"github.com/fabricahq/trailguide/internal/librarytree"
	"github.com/fabricahq/trailguide/internal/rules"
)

// TestMarkdownTargets covers CommonMark dependencies without treating code or metadata as links.
func TestMarkdownTargets(t *testing.T) {
	for _, test := range []struct {
		document string
		want     []string
	}{
		{"plain", []string{}},
		{"[one](a.md) [two](a.md#part)", []string{"techs/go/a.md"}},
		{"![image](assets/r/a.png)", []string{"techs/go/assets/r/a.png"}},
		{"[link][ref]\n\n[ref]: /assets/a%20b.md \"Title\"", []string{"assets/a b.md"}},
		{"[unused]: /assets/a.md", []string{"assets/a.md"}},
		{"`[code](none)`\n\n```\n[code](none)\n```", []string{}},
		{"[external](https://example.com) [fragment](#part)", []string{"techs/go/r.md"}},
		{"[nested](assets/r/a(b).png)", []string{"techs/go/assets/r/a(b).png"}},
		{"[entity](assets/r/a&amp;b.png)", []string{"techs/go/assets/r/a&b.png"}},
		{"---\nfield: \"[skip](secret)\"\n---\n[body](a.md)", []string{"techs/go/a.md"}},
		{"[self]()", []string{"techs/go/r.md"}},
		{"---\n[x](a.md)", []string{"techs/go/a.md"}},
		{"\ufeff---\nfield: '[skip](secret)'\n---\n[x](a.md)", []string{"techs/go/a.md"}},
		{"[one](assets/r/a\\(b\\).png) ![pic][ref]\n\n[ref]: </assets/a%20b.png>\n[unused]: other.md\n\n`[code](none)`", []string{"assets/a b.png", "techs/go/assets/r/a(b).png", "techs/go/other.md"}},
	} {
		got, err := rules.MarkdownTargets(test.document, "techs/go/r.md")
		if err != nil || !reflect.DeepEqual(got, test.want) {
			t.Errorf("%q: %v, %v", test.document, got, err)
		}
	}
}

// TestRelativeTarget distinguishes remote links, safe normalization, fragments, and escapes.
func TestRelativeTarget(t *testing.T) {
	for _, test := range []struct {
		url, target, suffix string
		local, invalid      bool
	}{
		{"../other.md#part", "techs/other.md", "#part", true, false},
		{"/assets/a%20b.png?raw=1#x", "assets/a b.png", "?raw=1#x", true, false},
		{"#part", "techs/go/errors.md", "#part", true, false},
		{"https://example.com/x", "", "", false, false},
		{"../../../outside", "", "", false, true},
		{"%2e%2e/%2e%2e/%2e%2e/outside", "", "", false, true},
		{"%5csecret", "", "", false, true},
		{"%zz", "", "", false, true},
	} {
		target, suffix, local, err := rules.RelativeTarget(test.url, "techs/go/errors.md")
		if (err != nil) != test.invalid || target != test.target || suffix != test.suffix || local != test.local {
			t.Errorf("%s: %s %s %v %v", test.url, target, suffix, local, err)
		}
	}
}

// TestLibraryTarget resolves a library file's links from where the file lives in the repository and returns
// library paths, refusing local destinations that hold no library file.
func TestLibraryTarget(t *testing.T) {
	for _, test := range []struct {
		url, file, target, suffix string
		local, invalid            bool
	}{
		{"assets/errors/diagram.png", "techs/go/errors.md", "techs/go/assets/errors/diagram.png", "", true, false},
		{"../../../assets/retry.svg#top", "techs/go/errors.md", "assets/retry.svg", "#top", true, false},
		{"../../../../LICENSE.md", "techs/go/errors.md", "LICENSE.md", "", true, false},
		{"/assets/retry.svg?raw=1", "techs/go/errors.md", "assets/retry.svg", "?raw=1", true, false},
		{"/rules/techs/go/assets/errors/x.png", "techs/go/errors.md", "techs/go/assets/errors/x.png", "", true, false},
		{"/LICENSE.md", "techs/go/errors.md", "", "", false, true},
		{"/.trailguide/assets/retry.svg", "techs/go/errors.md", "", "", false, true},
		{"../../practices/testing/retries.md", "techs/go/errors.md", "practices/testing/retries.md", "", true, false},
		{"retry.svg", "assets/guide.md", "assets/retry.svg", "", true, false},
		{"#part", "techs/go/errors.md", "techs/go/errors.md", "#part", true, false},
		{"https://example.com/x", "techs/go/errors.md", "", "", false, false},
		{"../../assets/retry.svg", "techs/go/errors.md", "", "", false, true},
		{"../../../vendor/team/LICENSE.md", "techs/go/errors.md", "", "", false, true},
		{"../../../../techs/go/errors.md", "techs/go/errors.md", "", "", false, true},
		{"../../../../../outside", "techs/go/errors.md", "", "", false, true},
	} {
		target, suffix, local, err := rules.LibraryTarget(test.url, test.file, librarytree.NestedLayout)
		if (err != nil) != test.invalid || target != test.target || suffix != test.suffix || local != test.local {
			t.Errorf("%s from %s: %s %s %v %v", test.url, test.file, target, suffix, local, err)
		}
	}
	targets, err := rules.LibraryTargets("[a](../../../assets/retry.svg) [b](assets/errors/x.png) [c](../../../assets/retry.svg)", "techs/go/errors.md", librarytree.NestedLayout)
	if err != nil || !reflect.DeepEqual(targets, []string{"assets/retry.svg", "techs/go/assets/errors/x.png"}) {
		t.Fatal(targets, err)
	}
}

// TestLibraryTargetInTheRootLayout resolves a rule's links from rules/ at the repository root, as a library of library
// schema version 3 keeps it, with a leading slash naming the repository root, as GitHub renders it.
func TestLibraryTargetInTheRootLayout(t *testing.T) {
	for _, test := range []struct {
		url, target string
		invalid     bool
	}{
		{"../../assets/retry.svg", "assets/retry.svg", false},
		{"/rules/assets/retry.svg", "assets/retry.svg", false},
		{"../../../LICENSE.md", "LICENSE.md", false},
		{"assets/errors/x.png", "techs/go/assets/errors/x.png", false},
		{"../../../assets/retry.svg", "", true},
		{"/assets/retry.svg", "", true},
		{"../../../skills/dist/review/SKILL.md", "", true},
		{"../../../.trailguide/rules/techs/go/errors.md", "", true},
	} {
		target, _, local, err := rules.LibraryTarget(test.url, "techs/go/errors.md", librarytree.RootLayout)
		if (err != nil) != test.invalid || target != test.target || local == test.invalid {
			t.Errorf("%s: %q %v %v", test.url, target, local, err)
		}
	}
}

// TestAllowedTargets keeps rules independent while permitting self-links and supporting material.
func TestAllowedTargets(t *testing.T) {
	for _, test := range []struct {
		name, file, target string
		allowed            bool
	}{
		{"same group", "techs/go/errors.md", "techs/go/other.md", false},
		{"other group", "techs/go/errors.md", "techs/rust/other.md", false},
		{"shared attachment", "assets/guide.md", "techs/go/errors.md", false},
		{"owned attachment", "techs/go/assets/errors/guide.md", "techs/go/errors.md", false},
		{"self", "techs/go/errors.md", "techs/go/errors.md", true},
		{"shared Markdown", "techs/go/errors.md", "assets/guide.md", true},
		{"own Markdown", "techs/go/errors.md", "techs/go/assets/errors/guide.md", true},
		{"declared license", "techs/go/errors.md", "LICENSE.md", true},
		{"declared group term", "techs/go/errors.md", "techs/go/terms.md", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := rules.RequireAllowedTarget(test.file, test.target, []string{"LICENSE.md", "techs/go/terms.md"})
			if (err == nil) != test.allowed {
				t.Fatalf("allowed=%v: %v", test.allowed, err)
			}
		})
	}
}

// TestHTMLTargets finds genuine attributes without treating code, comments, or script text as links.
func TestHTMLTargets(t *testing.T) {
	text := "<a href=\"other.md#details\">rule</a> <img src=\"/assets/a.png\">\n\n" +
		"`<a href=\"code.md\">`\n\n```html\n<img src=\"fenced.md\">\n```\n\n" +
		"<!-- <a href=\"comment.md\"> -->\n\n<script>const example = '<a href=\"script.md\">';</script>\n"
	got, err := rules.MarkdownTargets(text, "techs/go/errors.md")
	want := []string{"assets/a.png", "techs/go/other.md"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, %v; want %v", got, err, want)
	}
}
