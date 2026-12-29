package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestStagedRenameUnstageRestoresBothSides(t *testing.T) {
	root := newTestRepo(t)
	writeTestFile(t, root, "a.txt", "one\n")
	testGit(t, root, "add", "--", "a.txt")
	testGit(t, root, "commit", "-qm", "a")
	testGit(t, root, "mv", "a.txt", "b.txt")
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	m, err := loadMeta(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	var renamed *Change
	for i := range m.Changes {
		if m.Changes[i].Group == GroupStaged && m.Changes[i].OrigPath == "a.txt" {
			renamed = &m.Changes[i]
		}
	}
	if renamed == nil {
		t.Fatalf("staged rename not found: %#v", m.Changes)
	}
	if err := newGitService(newGitRunner()).Unstage(context.Background(), rr,
		unstagePathList(*renamed), true); err != nil {
		t.Fatal(err)
	}
	m, err = loadMeta(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range m.Changes {
		if c.Group == GroupStaged {
			t.Fatalf("staged entry remained after unstage: %#v", m.Changes)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "b.txt")); err != nil {
		t.Fatalf("renamed worktree file missing: %v", err)
	}
}
