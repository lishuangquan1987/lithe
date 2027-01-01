package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func diffNow(t *testing.T, req DiffRequest) FileDiff {
	t.Helper()
	d, err := loadFileDiff(context.Background(), newGitRunner(), req.Repo, req, 0, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDiffUnstaged(t *testing.T) {
	rr := testRepoInfo(t)
	oldText := "seed\n"
	newText := "seed changed\n"
	writeTestFile(t, rr.Root, "seed.txt", newText)
	got := diffNow(t, DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "seed.txt"})
	want := FileDiff{
		Key: "\x01seed.txt", Kind: DiffText, Old: oldText, New: newText,
		SizeOld: int64(len(oldText)), SizeNew: int64(len(newText)),
	}
	if got != want {
		t.Fatalf("unstaged modify=%+v want=%+v", got, want)
	}

	untrackedText := "hello\n"
	writeTestFile(t, rr.Root, "notes 备注.txt", untrackedText)
	got = diffNow(t, DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "notes 备注.txt", Untracked: true})
	want = FileDiff{
		Key: "\x01notes 备注.txt", Kind: DiffText, New: untrackedText,
		SizeOld: 0, SizeNew: int64(len(untrackedText)),
	}
	if got != want {
		t.Fatalf("untracked=%+v want=%+v", got, want)
	}

	got = diffNow(t, DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "missing.txt"})
	if got.Kind != DiffMissing || got.Key != "\x01missing.txt" || got.Old != "" || got.New != "" || got.SizeNew != -1 {
		t.Fatalf("missing=%+v", got)
	}

	// A tracked file removed from the worktree is a deletion when the change
	// status already expects it, and Missing otherwise.
	writeTestFile(t, rr.Root, "gone.txt", "bye\n")
	testGit(t, rr.Root, "add", "--", "gone.txt")
	if err := os.Remove(filepath.Join(rr.Root, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	got = diffNow(t, DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "gone.txt", ExpectedDeleted: true})
	want = FileDiff{Key: "\x01gone.txt", Kind: DiffText, Old: "bye\n", New: "", SizeOld: 4, SizeNew: 0}
	if got != want {
		t.Fatalf("expected deletion=%+v want=%+v", got, want)
	}
	got = diffNow(t, DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "gone.txt"})
	if got.Kind != DiffMissing || got.Old != "" || got.New != "" {
		t.Fatalf("unexpected deletion=%+v", got)
	}

	if _, err := loadFileDiff(context.Background(), newGitRunner(), rr,
		DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "../escape.txt"}, 0, 0, nil); err == nil {
		t.Fatal("loadFileDiff accepted an escaping worktree path")
	}
}

func TestDiffStaged(t *testing.T) {
	root := newTestRepo(t)
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, root, "modify me.txt", "base\n")
	writeTestFile(t, root, "delete me.txt", "delete base\n")
	writeTestFile(t, root, "rename me.txt", "rename base\n")
	writeTestFile(t, root, "worktree gone.txt", "worktree gone\n")
	testGit(t, root, "add", "--", "modify me.txt", "delete me.txt", "rename me.txt", "worktree gone.txt")
	testGit(t, root, "commit", "-qm", "base")

	writeTestFile(t, root, "new staged.txt", "new content\n")
	testGit(t, root, "add", "--", "new staged.txt")
	got := diffNow(t, DiffRequest{Repo: rr, Source: DiffStaged, Path: "new staged.txt"})
	want := FileDiff{
		Key: "\x02new staged.txt", Kind: DiffText, New: "new content\n",
		SizeOld: 0, SizeNew: int64(len("new content\n")),
	}
	if got != want {
		t.Fatalf("staged add=%+v want=%+v", got, want)
	}

	writeTestFile(t, root, "modify me.txt", "staged change\n")
	testGit(t, root, "add", "--", "modify me.txt")
	writeTestFile(t, root, "modify me.txt", "worktree change\n")
	got = diffNow(t, DiffRequest{Repo: rr, Source: DiffStaged, Path: "modify me.txt"})
	want = FileDiff{
		Key: "\x02modify me.txt", Kind: DiffText, Old: "base\n", New: "staged change\n",
		SizeOld: int64(len("base\n")), SizeNew: int64(len("staged change\n")),
	}
	if got != want {
		t.Fatalf("staged modify=%+v want=%+v", got, want)
	}
	got = diffNow(t, DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "modify me.txt"})
	want = FileDiff{
		Key: "\x01modify me.txt", Kind: DiffText, Old: "staged change\n", New: "worktree change\n",
		SizeOld: int64(len("staged change\n")), SizeNew: int64(len("worktree change\n")),
	}
	if got != want {
		t.Fatalf("unstaged after staging=%+v want=%+v", got, want)
	}

	testGit(t, root, "rm", "-q", "--", "delete me.txt")
	got = diffNow(t, DiffRequest{Repo: rr, Source: DiffStaged, Path: "delete me.txt", ExpectedDeleted: true})
	want = FileDiff{
		Key: "\x02delete me.txt", Kind: DiffText, Old: "delete base\n", New: "",
		SizeOld: int64(len("delete base\n")), SizeNew: 0,
	}
	if got != want {
		t.Fatalf("staged delete=%+v want=%+v", got, want)
	}

	testGit(t, root, "mv", "--", "rename me.txt", "renamed 名字.txt")
	writeTestFile(t, root, "renamed 名字.txt", "rename base\nmore\n")
	testGit(t, root, "add", "--", "renamed 名字.txt")
	got = diffNow(t, DiffRequest{
		Repo: rr, Source: DiffStaged, Path: "renamed 名字.txt", OrigPath: "rename me.txt",
	})
	want = FileDiff{
		Key: "\x02renamed 名字.txt", Kind: DiffText, Old: "rename base\n", New: "rename base\nmore\n",
		SizeOld: int64(len("rename base\n")), SizeNew: int64(len("rename base\nmore\n")),
	}
	if got != want {
		t.Fatalf("staged rename=%+v want=%+v", got, want)
	}

	if err := os.Remove(filepath.Join(root, "worktree gone.txt")); err != nil {
		t.Fatal(err)
	}
	got = diffNow(t, DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "worktree gone.txt", ExpectedDeleted: true})
	want = FileDiff{
		Key: "\x01worktree gone.txt", Kind: DiffText, Old: "worktree gone\n", New: "",
		SizeOld: int64(len("worktree gone\n")), SizeNew: 0,
	}
	if got != want {
		t.Fatalf("worktree delete=%+v want=%+v", got, want)
	}
}

func TestDiffStagedInUnbornRepo(t *testing.T) {
	root := t.TempDir()
	testGit(t, root, "init", "-q", "-b", "main")
	testGit(t, root, "config", "user.name", "Lithe Test")
	testGit(t, root, "config", "user.email", "lithe-test@example.invalid")
	writeTestFile(t, root, "first.txt", "hello\n")
	testGit(t, root, "add", "--", "first.txt")
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	got := diffNow(t, DiffRequest{Repo: rr, Source: DiffStaged, Path: "first.txt"})
	want := FileDiff{
		Key: "\x02first.txt", Kind: DiffText, New: "hello\n",
		SizeOld: 0, SizeNew: int64(len("hello\n")),
	}
	if got != want {
		t.Fatalf("unborn staged add=%+v want=%+v", got, want)
	}
}

func TestDiffUnstagedConflictUsesOursStage(t *testing.T) {
	root := newTestRepo(t)
	writeTestFile(t, root, "conflict.txt", "base\n")
	testGit(t, root, "add", "--", "conflict.txt")
	testGit(t, root, "commit", "-qm", "base")
	testGit(t, root, "checkout", "-q", "-b", "side")
	writeTestFile(t, root, "conflict.txt", "side\n")
	testGit(t, root, "add", "--", "conflict.txt")
	testGit(t, root, "commit", "-qm", "side")
	testGit(t, root, "checkout", "-q", "main")
	writeTestFile(t, root, "conflict.txt", "main\n")
	testGit(t, root, "add", "--", "conflict.txt")
	testGit(t, root, "commit", "-qm", "main")
	if err := exec.Command("git", "-C", root, "merge", "--no-edit", "side").Run(); err == nil {
		t.Fatal("merge unexpectedly succeeded")
	}
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	got := diffNow(t, DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "conflict.txt"})
	if got.Kind != DiffText || got.Old != "main\n" || !strings.Contains(got.New, "<<<<<<<") ||
		got.Key != "\x01conflict.txt" {
		t.Fatalf("conflict diff old=%q new=%q kind=%v", got.Old, got.New, got.Kind)
	}
}

func TestDiffCommit(t *testing.T) {
	root := newTestRepo(t)
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	headCommit := func() Commit {
		t.Helper()
		model, err := loadLog(context.Background(), newGitRunner(), rr, "HEAD", 400, 1)
		if err != nil {
			t.Fatal(err)
		}
		return model.Commits[0].Commit
	}

	rootCommit := headCommit()
	got := diffNow(t, DiffRequest{Repo: rr, Source: DiffCommit, Hash: rootCommit.Hash, Path: "seed.txt"})
	want := FileDiff{
		Key: "\x03" + rootCommit.Hash + "\x00seed.txt", Kind: DiffText, New: "seed\n",
		SizeOld: 0, SizeNew: int64(len("seed\n")),
	}
	if got != want {
		t.Fatalf("root commit diff=%+v want=%+v", got, want)
	}
	if len(rootCommit.Parents) != 0 {
		t.Fatalf("root commit has parents: %#v", rootCommit.Parents)
	}

	writeTestFile(t, root, "seed.txt", "changed\n")
	writeTestFile(t, root, "to delete.txt", "delete me\n")
	writeTestFile(t, root, "old name.txt", "rename body\n")
	testGit(t, root, "add", "--", "seed.txt", "to delete.txt", "old name.txt")
	testGit(t, root, "commit", "-qm", "A")
	aCommit := headCommit()
	got = diffNow(t, DiffRequest{Repo: rr, Source: DiffCommit, Hash: aCommit.Hash, ParentHash: rootCommit.Hash, Path: "seed.txt"})
	want = FileDiff{
		Key: "\x03" + aCommit.Hash + "\x00seed.txt", Kind: DiffText, Old: "seed\n", New: "changed\n",
		SizeOld: int64(len("seed\n")), SizeNew: int64(len("changed\n")),
	}
	if got != want {
		t.Fatalf("commit modify=%+v want=%+v", got, want)
	}

	testGit(t, root, "mv", "--", "old name.txt", "new name.txt")
	writeTestFile(t, root, "new name.txt", "rename body\nmore\n")
	testGit(t, root, "rm", "-q", "--", "to delete.txt")
	writeTestFile(t, root, "added.txt", "added content\n")
	testGit(t, root, "add", "--", "new name.txt", "added.txt")
	testGit(t, root, "commit", "-qm", "B")
	bCommit := headCommit()
	got = diffNow(t, DiffRequest{Repo: rr, Source: DiffCommit, Hash: bCommit.Hash, ParentHash: aCommit.Hash, Path: "added.txt"})
	want = FileDiff{
		Key: "\x03" + bCommit.Hash + "\x00added.txt", Kind: DiffText, New: "added content\n",
		SizeOld: 0, SizeNew: int64(len("added content\n")),
	}
	if got != want {
		t.Fatalf("commit add=%+v want=%+v", got, want)
	}
	got = diffNow(t, DiffRequest{Repo: rr, Source: DiffCommit, Hash: bCommit.Hash, ParentHash: aCommit.Hash, Path: "to delete.txt"})
	want = FileDiff{
		Key: "\x03" + bCommit.Hash + "\x00to delete.txt", Kind: DiffText, Old: "delete me\n", New: "",
		SizeOld: int64(len("delete me\n")), SizeNew: 0,
	}
	if got != want {
		t.Fatalf("commit delete=%+v want=%+v", got, want)
	}
	got = diffNow(t, DiffRequest{
		Repo: rr, Source: DiffCommit, Hash: bCommit.Hash, ParentHash: aCommit.Hash,
		Path: "new name.txt", OrigPath: "old name.txt",
	})
	want = FileDiff{
		Key: "\x03" + bCommit.Hash + "\x00new name.txt", Kind: DiffText,
		Old: "rename body\n", New: "rename body\nmore\n",
		SizeOld: int64(len("rename body\n")), SizeNew: int64(len("rename body\nmore\n")),
	}
	if got != want {
		t.Fatalf("commit rename=%+v want=%+v", got, want)
	}

	testGit(t, root, "checkout", "-q", "-b", "side")
	writeTestFile(t, root, "side.txt", "from side\n")
	testGit(t, root, "add", "--", "side.txt")
	testGit(t, root, "commit", "-qm", "side work")
	testGit(t, root, "checkout", "-q", "main")
	writeTestFile(t, root, "main.txt", "from main\n")
	testGit(t, root, "add", "--", "main.txt")
	testGit(t, root, "commit", "-qm", "main work")
	testGit(t, root, "merge", "--no-edit", "-q", "side")
	mergeCommit := headCommit()
	if len(mergeCommit.Parents) != 2 {
		t.Fatalf("merge fixture has %d parents", len(mergeCommit.Parents))
	}
	got = diffNow(t, DiffRequest{
		Repo: rr, Source: DiffCommit, Hash: mergeCommit.Hash, ParentHash: mergeCommit.Parents[0], Path: "side.txt",
	})
	want = FileDiff{
		Key: "\x03" + mergeCommit.Hash + "\x00side.txt", Kind: DiffText, New: "from side\n",
		SizeOld: 0, SizeNew: int64(len("from side\n")),
	}
	if got != want {
		t.Fatalf("merge first-parent diff=%+v want=%+v", got, want)
	}
}

func TestDiffBinaryAndMissing(t *testing.T) {
	t.Run("binary extension wins without parsing content", func(t *testing.T) {
		rr := testRepoInfo(t)
		content := "plain text pretending to be an image\n"
		writeTestFile(t, rr.Root, "fake.png", content)
		got := diffNow(t, DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "fake.png", Untracked: true})
		want := FileDiff{
			Key: "\x01fake.png", Kind: DiffBinary, SizeOld: 0, SizeNew: int64(len(content)),
		}
		if got != want {
			t.Fatalf("binary extension=%+v want=%+v", got, want)
		}
	})

	t.Run("nul byte within probe", func(t *testing.T) {
		rr := testRepoInfo(t)
		content := "abc\x00def\n"
		const name = "payload.txt"
		writeTestFile(t, rr.Root, name, content)
		got := diffNow(t, DiffRequest{Repo: rr, Source: DiffUnstaged, Path: name, Untracked: true})
		want := FileDiff{
			Key: "\x01" + name, Kind: DiffBinary, SizeOld: 0, SizeNew: int64(len(content)),
		}
		if got != want {
			t.Fatalf("nul=%+v want=%+v", got, want)
		}
	})

	t.Run("large text on both sides", func(t *testing.T) {
		rr := testRepoInfo(t)
		oldText := strings.Repeat("a", maxDiffBytes+1)
		newText := strings.Repeat("b", maxDiffBytes+2)
		writeTestFile(t, rr.Root, "big.txt", oldText)
		testGit(t, rr.Root, "add", "--", "big.txt")
		testGit(t, rr.Root, "commit", "-qm", "big")
		writeTestFile(t, rr.Root, "big.txt", newText)
		got := diffNow(t, DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "big.txt"})
		if got.Kind != DiffTooLarge || !got.OldTruncated || !got.NewTruncated ||
			len(got.Old) != maxDiffBytes || len(got.New) != maxDiffBytes ||
			got.Old[0] != 'a' || got.New[0] != 'b' ||
			got.SizeOld != int64(len(oldText)) || got.SizeNew != int64(len(newText)) ||
			got.Key != "\x01big.txt" {
			t.Fatalf("large kinds=%v trunc=%v/%v lens=%d/%d sizes=%d/%d",
				got.Kind, got.OldTruncated, got.NewTruncated, len(got.Old), len(got.New), got.SizeOld, got.SizeNew)
		}
	})

	t.Run("large untracked text has blank old side", func(t *testing.T) {
		rr := testRepoInfo(t)
		content := strings.Repeat("c", maxDiffBytes+1)
		writeTestFile(t, rr.Root, "fresh big.log", content)
		got := diffNow(t, DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "fresh big.log", Untracked: true})
		if got.Kind != DiffTooLarge || got.Old != "" || got.OldTruncated || !got.NewTruncated ||
			len(got.New) != maxDiffBytes || got.SizeOld != 0 || got.SizeNew != int64(len(content)) {
			t.Fatalf("large untracked=%+v len(New)=%d", got, len(got.New))
		}
	})

	t.Run("missing and expected deletion", func(t *testing.T) {
		rr := testRepoInfo(t)
		got := diffNow(t, DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "not here.txt"})
		if got.Kind != DiffMissing || got.Old != "" || got.New != "" || got.SizeNew != -1 ||
			got.Key != "\x01not here.txt" {
			t.Fatalf("missing=%+v", got)
		}
	})
}

func TestDiffSpecial(t *testing.T) {
	t.Run("directory is special", func(t *testing.T) {
		rr := testRepoInfo(t)
		if err := os.Mkdir(filepath.Join(rr.Root, "sub dir"), 0o755); err != nil {
			t.Fatal(err)
		}
		got := diffNow(t, DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "sub dir", Untracked: true})
		if got.Kind != DiffSpecial || got.Note != "子模块 160000（不预览）" || got.Old != "" || got.New != "" {
			t.Fatalf("directory special=%+v", got)
		}
	})

	t.Run("git symlink entry", func(t *testing.T) {
		rr := testRepoInfo(t)
		targetFile := filepath.Join(t.TempDir(), "target")
		if err := os.WriteFile(targetFile, []byte("seed.txt"), 0o644); err != nil {
			t.Fatal(err)
		}
		oid := testGit(t, rr.Root, "hash-object", "-w", targetFile)
		testGit(t, rr.Root, "update-index", "--add", "--cacheinfo", "120000", oid, "git-link")
		got := diffNow(t, DiffRequest{Repo: rr, Source: DiffStaged, Path: "git-link"})
		if got.Kind != DiffSpecial || got.Note != "符号链接 → seed.txt" || got.Old != "" || got.New != "" {
			t.Fatalf("git symlink special=%+v", got)
		}
	})

	t.Run("gitlink entry is a submodule", func(t *testing.T) {
		rr := testRepoInfo(t)
		head := testGit(t, rr.Root, "rev-parse", "HEAD")
		testGit(t, rr.Root, "update-index", "--add", "--cacheinfo", "160000", head, "git-sub")
		got := diffNow(t, DiffRequest{Repo: rr, Source: DiffStaged, Path: "git-sub"})
		if got.Kind != DiffSpecial || got.Note != "子模块 160000（不预览）" || got.Old != "" || got.New != "" {
			t.Fatalf("gitlink special=%+v", got)
		}
	})

	t.Run("worktree symlink", func(t *testing.T) {
		rr := testRepoInfo(t)
		if err := os.Symlink("seed.txt", filepath.Join(rr.Root, "os-link")); err != nil {
			t.Skipf("cannot create symlink on this platform: %v", err)
		}
		got := diffNow(t, DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "os-link", Untracked: true})
		if got.Kind != DiffSpecial || got.Note != "符号链接 → seed.txt" || got.Old != "" || got.New != "" {
			t.Fatalf("worktree symlink special=%+v", got)
		}
	})
}

func TestDiffCacheLRU(t *testing.T) {
	cache := newDiffCache()
	if cache.maxItems != 8 || cache.maxBytes != 16<<20 {
		t.Fatalf("capacities items=%d bytes=%d", cache.maxItems, cache.maxBytes)
	}
	mk := func(name string, size int) FileDiff {
		return FileDiff{Key: name, Kind: DiffText, Old: strings.Repeat("x", size)}
	}
	var keys []diffCacheKey
	for i := 0; i < 8; i++ {
		k := diffCacheKey{RepoGen: 1, Rev: 1, Key: fmt.Sprintf("k%d", i)}
		keys = append(keys, k)
		cache.put(k, mk(k.Key, 1))
	}
	if cache.bytes != 8 || len(cache.items) != 8 {
		t.Fatalf("after fill bytes=%d items=%d", cache.bytes, len(cache.items))
	}
	if _, ok := cache.get(keys[0]); !ok {
		t.Fatal("k0 missing before eviction")
	}
	eighth := diffCacheKey{RepoGen: 1, Rev: 1, Key: "k8"}
	cache.put(eighth, mk("k8", 1))
	if _, ok := cache.get(keys[1]); ok {
		t.Fatal("least recently used entry was not evicted")
	}
	if _, ok := cache.get(keys[0]); !ok {
		t.Fatal("recently used entry was evicted")
	}
	if _, ok := cache.get(eighth); !ok {
		t.Fatal("new entry was not stored")
	}
	if len(cache.items) != 8 || cache.bytes != 8 {
		t.Fatalf("after LRU eviction bytes=%d items=%d", cache.bytes, len(cache.items))
	}

	for _, kind := range []DiffKind{DiffBinary, DiffSpecial, DiffMissing} {
		k := diffCacheKey{RepoGen: 1, Rev: 1, Key: fmt.Sprintf("kind-%d", kind)}
		cache.put(k, FileDiff{Key: k.Key, Kind: kind, Old: "should not be cached"})
		if _, ok := cache.get(k); ok {
			t.Fatalf("kind %v was cached", kind)
		}
	}
	large := diffCacheKey{RepoGen: 1, Rev: 1, Key: "toolarge"}
	cache.put(large, FileDiff{Key: "toolarge", Kind: DiffTooLarge, Old: "abc", OldTruncated: true})
	if got, ok := cache.get(large); !ok || got.Kind != DiffTooLarge || got.OldTruncated != true {
		t.Fatalf("DiffTooLarge cache=%+v ok=%v", got, ok)
	}

	if _, ok := cache.get(diffCacheKey{RepoGen: 2, Rev: 1, Key: "k0"}); ok {
		t.Fatal("cache key ignored RepoGen")
	}
	if _, ok := cache.get(diffCacheKey{RepoGen: 1, Rev: 2, Key: "k0"}); ok {
		t.Fatal("cache key ignored Rev")
	}

	small := newDiffCache()
	small.maxBytes = 10
	k1 := diffCacheKey{RepoGen: 1, Rev: 1, Key: "six"}
	k2 := diffCacheKey{RepoGen: 1, Rev: 1, Key: "five"}
	small.put(k1, FileDiff{Key: "six", Kind: DiffText, Old: "123456"})
	small.put(k2, FileDiff{Key: "five", Kind: DiffText, Old: "12345"})
	if _, ok := small.get(k1); ok {
		t.Fatal("byte-budget LRU did not evict oldest entry")
	}
	if got, ok := small.get(k2); !ok || got.Old != "12345" || small.bytes != 5 {
		t.Fatalf("byte-budget kept=%+v ok=%v bytes=%d", got, ok, small.bytes)
	}
	oversize := diffCacheKey{RepoGen: 1, Rev: 1, Key: "oversize"}
	small.put(oversize, FileDiff{Key: "oversize", Kind: DiffText, Old: strings.Repeat("z", 11)})
	if _, ok := small.get(oversize); ok {
		t.Fatal("oversized entry was cached")
	}
	if _, ok := small.get(k2); !ok {
		t.Fatal("oversized put evicted an existing entry")
	}
	small.put(k2, FileDiff{Key: "five", Kind: DiffText, Old: "abc"})
	if small.bytes != 3 || len(small.items) != 1 {
		t.Fatalf("replace accounting bytes=%d items=%d", small.bytes, len(small.items))
	}
	if got, _ := small.get(k2); got.Old != "abc" {
		t.Fatalf("replaced entry=%+v", got)
	}
}

func TestDiffCacheConcurrent(t *testing.T) {
	cache := newDiffCache()
	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 300; i++ {
				k := diffCacheKey{RepoGen: worker % 2, Rev: i % 3, Key: fmt.Sprintf("k%d", i%12)}
				if i%2 == 0 {
					cache.put(k, FileDiff{Key: k.Key, Kind: DiffText, Old: strings.Repeat("x", i%5)})
				} else {
					cache.get(k)
				}
			}
		}(worker)
	}
	wg.Wait()
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if len(cache.items) > cache.maxItems || cache.bytes > cache.maxBytes {
		t.Fatalf("capacity exceeded items=%d bytes=%d", len(cache.items), cache.bytes)
	}
	sum := 0
	for _, d := range cache.items {
		sum += len(d.Old) + len(d.New)
	}
	if sum != cache.bytes {
		t.Fatalf("bytes accounting=%d want %d", cache.bytes, sum)
	}
}

func TestDiffCacheUsedByLoader(t *testing.T) {
	rr := testRepoInfo(t)
	cache := newDiffCache()
	g := newGitRunner()
	ctx := context.Background()
	req := DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "seed.txt"}
	writeTestFile(t, rr.Root, "seed.txt", "first\n")
	first, err := loadFileDiff(ctx, g, rr, req, 1, 1, cache)
	if err != nil || first.New != "first\n" {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	writeTestFile(t, rr.Root, "seed.txt", "second\n")
	again, err := loadFileDiff(ctx, g, rr, req, 1, 1, cache)
	if err != nil || again != first {
		t.Fatalf("same generation should hit cache: %+v err=%v", again, err)
	}
	next, err := loadFileDiff(ctx, g, rr, req, 1, 2, cache)
	if err != nil || next.New != "second\n" {
		t.Fatalf("new rev should miss cache: %+v err=%v", next, err)
	}
	writeTestFile(t, rr.Root, "seed.txt", "third\n")
	repoChanged, err := loadFileDiff(ctx, g, rr, req, 2, 2, cache)
	if err != nil || repoChanged.New != "third\n" {
		t.Fatalf("new repoGen should miss cache: %+v err=%v", repoChanged, err)
	}

	// Missing is not cached; once the file exists the next read must succeed.
	missingReq := DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "later.txt"}
	missing, err := loadFileDiff(ctx, g, rr, missingReq, 1, 3, cache)
	if err != nil || missing.Kind != DiffMissing {
		t.Fatalf("missing=%+v err=%v", missing, err)
	}
	writeTestFile(t, rr.Root, "later.txt", "now here\n")
	recovered, err := loadFileDiff(ctx, g, rr, missingReq, 1, 3, cache)
	if err != nil || recovered.Kind != DiffText || recovered.New != "now here\n" {
		t.Fatalf("missing result was cached: %+v err=%v", recovered, err)
	}
}

func TestDiffKindsAndKeys(t *testing.T) {
	rr := testRepoInfo(t)
	got := diffNow(t, DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "a b/\u4e2d.txt", Untracked: true})
	if got.Key != "\x01a b/\u4e2d.txt" {
		t.Fatalf("unstaged key=%q", got.Key)
	}
	if got2 := diffNow(t, DiffRequest{Repo: rr, Source: DiffStaged, Path: "a b/\u4e2d.txt"}); got2.Key != "\x02a b/\u4e2d.txt" {
		t.Fatalf("staged key=%q", got2.Key)
	}
	commit := Commit{Hash: strings.Repeat("ab", 32)}
	wantCommitKey := "\x03" + commit.Hash + "\x00a b/\u4e2d.txt"
	if diffKeyFor(DiffRequest{Source: DiffCommit, Hash: commit.Hash, Path: "a b/\u4e2d.txt"}) != wantCommitKey {
		t.Fatalf("commit key mismatch")
	}
	for _, source := range []DiffSource{DiffUnstaged, DiffStaged} {
		if _, err := loadFileDiff(context.Background(), newGitRunner(), rr, DiffRequest{
			Repo: rr, Source: source, Path: "",
		}, 0, 0, nil); err == nil {
			t.Fatalf("source %v accepted empty path", source)
		}
	}
	var invalid DiffRequest
	invalid.Repo = rr
	invalid.Path = "x"
	invalid.Source = DiffSource(99)
	if _, err := loadFileDiff(context.Background(), newGitRunner(), rr, invalid, 0, 0, nil); err == nil {
		t.Fatal("invalid diff source accepted")
	}
	if diffNow(t, DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "a b/\u4e2d.txt", Untracked: true}).Kind != DiffMissing {
		t.Fatalf("non-existent untracked path kind=%v", got.Kind)
	}
}
