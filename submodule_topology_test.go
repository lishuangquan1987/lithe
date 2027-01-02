package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpdateSubmoduleRequiresRecordedTopLevelGitlink(t *testing.T) {
	for _, gitlink := range []bool{false, true} {
		name := "ordinary directory"
		if gitlink {
			name = "unrecorded nested repository"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			root := newTestRepo(t)
			const path = "vendor/child"
			writeTestFile(t, root, path+"/keep.txt", "local data\n")
			testGit(t, root, "add", "--", path)
			testGit(t, root, "commit", "-qm", "add ordinary directory")
			if gitlink {
				child := filepath.Join(root, filepath.FromSlash(path))
				testGit(t, child, "init", "-q")
				testGit(t, child, "config", "user.name", "Lithe Test")
				testGit(t, child, "config", "user.email", "lithe-test@example.invalid")
				testGit(t, child, "add", "--", "keep.txt")
				testGit(t, child, "commit", "-qm", "nested local commit")
				testGit(t, root, "rm", "-rq", "--cached", "--", path)
			}
			writeTestFile(t, root, ".gitmodules", "[submodule \"child\"]\n\tpath = "+path+"\n\turl = ../child.git\n")
			testGit(t, root, "add", "--", ".gitmodules")
			testGit(t, root, "commit", "-qm", "record submodule configuration")
			before := testGit(t, root, "write-tree")
			rr := opsRepoAt(t, root)
			if err := newGitService(newGitRunner()).UpdateSubmodule(ctx, rr, path); err == nil {
				t.Fatal("updated a path without a recorded top-level gitlink")
			}
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(path), ".git")); gitlink && err != nil {
				t.Fatalf("existing nested repository vanished after rejection: %v", err)
			}
			if after := testGit(t, root, "write-tree"); after != before {
				t.Fatalf("parent index changed %s -> %s", before, after)
			}
			got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path), "keep.txt"))
			if err != nil || string(got) != "local data\n" {
				t.Fatalf("directory content changed: %q, %v", got, err)
			}
			entry := testGit(t, root, "ls-files", "--stage", "--", path)
			if gitlink && entry != "" || !gitlink && entry == "" {
				t.Fatalf("unexpected parent tree entry: %q", entry)
			}
		})
	}
}

func TestUpdateSubmodulePreservesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	root := newTestRepo(t)
	rr := opsRepoAt(t, root)
	before := testGit(t, root, "write-tree")
	err := newGitService(newGitRunner()).UpdateSubmodule(ctx, rr, "vendor/child")
	var gitErr *GitError
	if !errors.As(err, &gitErr) || gitErr.Kind != ErrCanceled || gitErr.Op != "update-submodule" {
		t.Fatalf("cancel error = %v", err)
	}
	if after := testGit(t, root, "write-tree"); after != before {
		t.Fatalf("canceled update changed index %s -> %s", before, after)
	}
}

func TestUpdateSubmoduleLeavesFileWithoutConfigUntouched(t *testing.T) {
	root := newTestRepo(t)
	writeTestFile(t, root, "notes.txt", "local notes\n")
	before := testGit(t, root, "write-tree")
	if err := newGitService(newGitRunner()).UpdateSubmodule(context.Background(), opsRepoAt(t, root), "notes.txt"); err == nil {
		t.Fatal("updated a file without submodule configuration")
	}
	got, err := os.ReadFile(filepath.Join(root, "notes.txt"))
	if err != nil || string(got) != "local notes\n" || testGit(t, root, "write-tree") != before {
		t.Fatalf("rejected update changed worktree: %q, %v", got, err)
	}
}

func TestSubmoduleConfigPathParsesExactRecords(t *testing.T) {
	config := []byte("submodule.keep.path\nsubmodule selected\nsubmodule.other.url\nhttps://example.invalid\n\x00submodule.keep.url\nhttps://example.invalid\n\x00")
	if _, err := submoduleUpdatePath(context.Background(), config, "submodule.other.url\nhttps://example.invalid\n"); err == nil {
		t.Fatal("accepted a multi-line path containing a config section name")
	}
	if _, err := submoduleUpdatePath(context.Background(), config, "submodule.selected"); err == nil {
		t.Fatal("accepted a path that was part of another value")
	}
	for _, bad := range [][]byte{
		[]byte("submodule.\n\x00"),
		[]byte("submodule.\"quoted.path\".path\nvendor/nested\n\x00"),
		[]byte("submodule.keep.path\nvendor/nested\n"),
	} {
		if _, err := submoduleUpdatePath(context.Background(), bad, "vendor/nested"); err == nil {
			t.Fatalf("accepted ambiguous or malformed config %q", bad)
		}
	}
}

func TestSubmoduleIndexEntryParsesGitQuotedPaths(t *testing.T) {
	const oid = "0123456789abcdef0123456789abcdef01234567"
	for _, tc := range []struct{ name, index string }{
		{"unicode", "160000 " + oid + " 0\t\"vendor/\\344\\270\\255\\346\\226\\207 module\"\n"},
		{"unicode with literal newline", "160000 " + oid + " 0\t\"vendor/\\n\"\n"},
		{"backslash and quote", "160000 " + oid + " 0\t\"vendor/\\\\ \\\"module\\\"\"\n"},
		{"tab and high byte", "160000 " + oid + " 0\t\"vendor/\\t\\377\"\n"},
		{"ordinary", "160000 " + oid + " 0\tvendor/lib (copy)\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := map[string]string{
				"unicode": "vendor/中文 module", "unicode with literal newline": "vendor/\n", "backslash and quote": `vendor/\ "module"`,
				"tab and high byte": "vendor/\t\xff", "ordinary": "vendor/lib (copy)",
			}[tc.name]
			got, err := indexSubmoduleOID([]byte(tc.index), path)
			if (tc.name == "unicode with literal newline" && err == nil) || (tc.name != "unicode with literal newline" && (err != nil || got != oid)) {
				t.Fatalf("index = %q, %v", got, err)
			}
		})
	}
	for _, bad := range []string{
		"100644 " + oid + " 0\tnotes.txt\n",
		"160000 " + oid + " 1\tvendor/lib\n",
		"160000 " + oid + " 0\tvendor/lib/*\n",
		"160000 " + oid + " 0\tvendor/lib\n160000 " + oid + " 0\tvendor/next\n",
		"160000 " + oid + " 0\t\"vendor/\\400\"\n",
		"160000 " + oid + " 0\tnotes.txt\n",
		"160000 nothex 0\tvendor/lib\n",
		"160000 " + oid + " 1\tvendor/lib\n",
	} {
		got, err := indexSubmoduleOID([]byte(bad), "vendor/lib")
		if err == nil && got != "" {
			t.Fatalf("accepted malformed index %q as %q", bad, got)
		}
		if strings.Contains(bad, "\\400") && err == nil {
			t.Fatalf("accepted out of byte range path %q", bad)
		}
	}
	if got, err := indexSubmoduleOID([]byte("100644 "+oid+" 0\tnotes.txt\n"), "notes.txt"); err != nil || got != "" {
		t.Fatalf("ordinary index entry = %q, %v", got, err)
	}
}

func TestSubmoduleUpdateCancelsWhileQueuedOnRead(t *testing.T) {
	ctx := context.Background()
	rr, svc := submoduleUpdateRepo(t)
	started, release := make(chan struct{}), make(chan struct{})
	first := make(chan error, 1)
	go func() {
		first <- svc.writes.Do(ctx, "hold", func(context.Context) error {
			close(started)
			<-release
			return nil
		})
	}()
	defer func() {
		close(release)
		if err := <-first; err != nil {
			t.Error(err)
		}
	}()
	<-started
	cancelCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- svc.UpdateSubmodule(cancelCtx, rr, "vendor/my lib (copy)") }()
	cancel()
	err := <-done
	var ge *GitError
	if !errors.As(err, &ge) || ge.Kind != ErrCanceled || ge.Op != "update-submodule" {
		t.Fatalf("cancel waiting update = %v", err)
	}
	status, err := loadMeta(ctx, svc.g, rr)
	if err != nil || len(status.Submodules) != 1 || status.Submodules[0].State != SubmoduleUninitialized {
		t.Fatalf("queued cancel changed submodule: %+v, %v", status.Submodules, err)
	}
}

func TestSubmoduleUpdatePathDoesNotReadSiblingStatus(t *testing.T) {
	ctx := context.Background()
	records := append([]byte("submodule.absent.path\nvendor/absent"), 0)
	records = append(records, []byte("submodule.target.path\nvendor/target")...)
	records = append(records, 0)
	records = append(records, []byte("submodule.target.url\nhttps://example.invalid/repo.git")...)
	records = append(records, 0)
	got, err := submoduleUpdatePath(ctx, records, "vendor/target")
	if err != nil || got != "vendor/target" {
		t.Fatalf("path lookup = %q, %v", got, err)
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	var gitErr *GitError
	if _, err := submoduleUpdatePath(cancelCtx, records, "vendor/target"); !errors.As(err, &gitErr) || gitErr.Kind != ErrCanceled {
		t.Fatalf("canceled path lookup returned %v", err)
	}
}
