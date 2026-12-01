// Test moving the managed trees from _managed/, where Trail Guide 0.8 and 0.9 kept them, to the top of the Trail
// Guide directory, with RULES.md and SKILLS.md beside them, in one transaction.

package filetxn

import (
	"context"
	"errors"
	"io/fs"
	"testing"
)

// TestApply_MovesTheManagedTreesFromThePreviousLayout writes both trees and the index files at the top of the Trail
// Guide directory and removes the trees from _managed/ in one transaction, which a failed input check leaves undone.
func TestApply_MovesTheManagedTreesFromThePreviousLayout(t *testing.T) {
	for _, interrupted := range []bool{false, true} {
		root := openProject(t)
		writeFixture(t, root, "_managed/vendor/team/rule.md", "old rule")
		writeFixture(t, root, "_managed/generated/RULES.md", "old output")
		output := map[Target]map[string][]byte{
			Vendor:            {"team/rule.md": []byte("new rule")},
			Generated:         {"rules/team/rule.md": []byte("new output")},
			RulesIndex:        {"RULES.md": []byte("new index")},
			SkillsIndex:       {"SKILLS.md": []byte("new skills")},
			PreviousVendor:    nil,
			PreviousGenerated: nil,
		}
		err := WithWriter(context.Background(), root, func(w *Writer) error {
			return w.Apply(output, func() error {
				if interrupted {
					return errors.New("inputs changed")
				}
				return nil
			})
		})
		if interrupted {
			if err == nil {
				t.Fatal("a failed input check applied the move")
			}
			for name, want := range map[string]string{"_managed/vendor/team/rule.md": "old rule", "_managed/generated/RULES.md": "old output"} {
				if data, err := root.ReadFile(name); err != nil || string(data) != want {
					t.Fatalf("%s: got %q, want %q: %v", name, data, want, err)
				}
			}
			for _, name := range []string{"vendor", "generated", "RULES.md", "SKILLS.md"} {
				if _, err := root.Stat(name); !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("%s: %v, want it absent", name, err)
				}
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]string{"vendor/team/rule.md": "new rule", "generated/rules/team/rule.md": "new output", "RULES.md": "new index", "SKILLS.md": "new skills"} {
			if data, err := root.ReadFile(name); err != nil || string(data) != want {
				t.Fatalf("%s: got %q, want %q: %v", name, data, want, err)
			}
		}
		// The emptied _managed/ folder goes too.
		if _, err := root.Stat("_managed"); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("_managed: %v, want it removed", err)
		}
		if err := RequireIdle(root); err != nil {
			t.Fatal(err)
		}
	}
}

// TestApply_RemovesSkillsIndex removes SKILLS.md with a nil file map, as a write does when the project stops
// installing skills, and refuses writing into a previous place.
func TestApply_RemovesSkillsIndex(t *testing.T) {
	root := openProject(t)
	writeFixture(t, root, "SKILLS.md", "old skills")
	if err := WithWriter(context.Background(), root, func(w *Writer) error {
		return w.Apply(map[Target]map[string][]byte{SkillsIndex: nil}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Stat("SKILLS.md"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("SKILLS.md: %v, want it removed", err)
	}
	for _, output := range []map[Target]map[string][]byte{
		{PreviousGenerated: {"RULES.md": []byte("x")}},
		{RulesIndex: nil},
	} {
		projectCode(t, WithWriter(context.Background(), root, func(w *Writer) error { return w.Apply(output, nil) }), "invalid-target")
	}
}

// TestRecovery_RefusesTargetsAnOlderJournalCantName refuses a journal older than format 11 that names a tree under
// _managed/, which only format 11 and later can, an older journal than format 13 that names RULES.md, and a format
// 13 journal that writes under _managed/, which format 13 only removes, so recovery never trusts a journal it can't
// have written.
func TestRecovery_RefusesTargetsAnOlderJournalCantName(t *testing.T) {
	for _, c := range []struct {
		version int
		target  Target
	}{
		{10, PreviousGenerated},
		{12, RulesIndex},
		{13, PreviousGenerated},
	} {
		root := openProject(t)
		if err := root.Mkdir(transactionName, 0700); err != nil {
			t.Fatal(err)
		}
		if err := durableJSON(root, transactionName+"/journal.json", journalRecord{FormatVersion: c.version, Entries: []journalEntry{{c.target, treeDigest(nil), digest([]byte("after")), false}}}); err != nil {
			t.Fatal(err)
		}
		projectCode(t, WithWriter(context.Background(), root, func(*Writer) error { return nil }), "recovery-required")
	}
}

// TestRecovery_RestoresAFormat11Move recovers the journal Trail Guide 0.8 and 0.9 left when interrupted moving the
// managed trees from the top of the Trail Guide directory under _managed/, where format 11 names them: uncommitted,
// recovery removes the copy under _managed/ and restores the tree at the top, and committed, it keeps the move and
// discards the backup.
func TestRecovery_RestoresAFormat11Move(t *testing.T) {
	old := &Tree{Files: map[string][]byte{"team/rule.md": []byte("old rule")}, Directories: []string{"team"}, Executable: []string{}}
	moved := &Tree{Files: map[string][]byte{"team/rule.md": []byte("new rule")}, Directories: []string{"team"}, Executable: []string{}}
	for _, committed := range []bool{false, true} {
		root := openProject(t)
		writeFixture(t, root, "_managed/vendor/team/rule.md", "new rule")
		writeFixture(t, root, transactionName+"/"+backupPrefix+entryName(Vendor)+"/team/rule.md", "old rule")
		entries := []journalEntry{
			{PreviousVendor, treeDigest(nil), treeDigest(moved), false},
			{Vendor, treeDigest(old), treeDigest(nil), true},
		}
		if err := durableJSON(root, transactionName+"/journal.json", journalRecord{FormatVersion: 11, Entries: entries}); err != nil {
			t.Fatal(err)
		}
		if committed {
			writeFixture(t, root, transactionName+"/committed.json", "true\n")
		}
		if err := WithWriter(context.Background(), root, func(*Writer) error { return nil }); err != nil {
			t.Fatalf("committed %v: %v", committed, err)
		}
		// An emptied _managed/ may stay, which no command counts as a layout.
		live, absent := "vendor/team/rule.md", "_managed/vendor"
		want := "old rule"
		if committed {
			live, absent, want = "_managed/vendor/team/rule.md", "vendor", "new rule"
		}
		if data, err := root.ReadFile(live); err != nil || string(data) != want {
			t.Fatalf("committed %v: %s = %q, %v; want %q", committed, live, data, err, want)
		}
		if _, err := root.Stat(absent); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("committed %v: %s: %v, want it absent", committed, absent, err)
		}
		if err := RequireIdle(root); err != nil {
			t.Fatal(err)
		}
	}
}
