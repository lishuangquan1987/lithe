package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testLFSVersion = "version https://git-lfs.github.com/spec/v1"

func testLFSPointer(oidByte byte, size int) string {
	return testLFSVersion + "\noid sha256:" + strings.Repeat(string(oidByte), 64) +
		fmt.Sprintf("\nsize %d\n", size)
}

func testLFSPointerAtLength(t *testing.T, n int) string {
	t.Helper()
	prefix := testLFSVersion + "\next-0-"
	suffix := " sha256:" + strings.Repeat("b", 64) + "\noid sha256:" +
		strings.Repeat("a", 64) + "\nsize 123\n"
	pad := n - len(prefix) - len(suffix)
	if pad < 1 {
		t.Fatalf("pointer length %d leaves no extension name", n)
	}
	return prefix + strings.Repeat("a", pad) + suffix
}

func TestIsLFSPointer(t *testing.T) {
	valid := map[string]string{
		"canonical":           testLFSPointer('a', 12345),
		"crlf":                strings.ReplaceAll(testLFSPointer('a', 12345), "\n", "\r\n"),
		"no trailing newline": strings.TrimSuffix(testLFSPointer('a', 12345), "\n"),
		"legacy version": "version https://hawser.github.com/spec/v1\noid sha256:" +
			strings.Repeat("a", 64) + "\nsize 1\n",
		"extensions": testLFSVersion + "\next-0-foo sha256:" + strings.Repeat("b", 64) +
			"\next-1-bar sha256:" + strings.Repeat("c", 64) +
			"\noid sha256:" + strings.Repeat("a", 64) + "\nsize 42\n",
		"zero size":       testLFSPointer('f', 0),
		"1023 byte value": testLFSPointerAtLength(t, 1023),
	}
	for name, data := range valid {
		if !isLFSPointer([]byte(data)) {
			t.Errorf("%s: valid Git LFS pointer not recognized (len %d)", name, len(data))
		}
	}
	invalid := map[string][]byte{
		"empty":           nil,
		"plain text":      []byte("hello\n"),
		"version only":    []byte(testLFSVersion + "\n"),
		"no version":      []byte("oid sha256:" + strings.Repeat("a", 64) + "\nsize 1\n"),
		"bad version":     []byte("version https://example.invalid/spec/v1\noid sha256:" + strings.Repeat("a", 64) + "\nsize 1\n"),
		"no oid":          []byte(testLFSVersion + "\nsize 1\n"),
		"no size":         []byte(testLFSVersion + "\noid sha256:" + strings.Repeat("a", 64) + "\n"),
		"short oid":       []byte(testLFSVersion + "\noid sha256:" + strings.Repeat("a", 63) + "\nsize 1\n"),
		"uppercase oid":   []byte(testLFSVersion + "\noid sha256:" + strings.Repeat("A", 64) + "\nsize 1\n"),
		"bad oid scheme":  []byte(testLFSVersion + "\noid sha1:" + strings.Repeat("a", 64) + "\nsize 1\n"),
		"negative size":   []byte(testLFSVersion + "\noid sha256:" + strings.Repeat("a", 64) + "\nsize -1\n"),
		"nonnumeric size": []byte(testLFSVersion + "\noid sha256:" + strings.Repeat("a", 64) + "\nsize 1.5\n"),
		"duplicate oid":   []byte(testLFSVersion + "\noid sha256:" + strings.Repeat("a", 64) + "\noid sha256:" + strings.Repeat("a", 64) + "\nsize 1\n"),
		"duplicate size":  []byte(testLFSVersion + "\noid sha256:" + strings.Repeat("a", 64) + "\nsize 1\nsize 2\n"),
		"size before oid": []byte(testLFSVersion + "\nsize 1\noid sha256:" + strings.Repeat("a", 64) + "\n"),
		"sorted duplicate ext priority": []byte(testLFSVersion + "\next-0-bar sha256:" + strings.Repeat("c", 64) +
			"\next-0-foo sha256:" + strings.Repeat("b", 64) + "\noid sha256:" + strings.Repeat("a", 64) + "\nsize 1\n"),
		"unsorted ext keys": []byte(testLFSVersion + "\next-1-bar sha256:" + strings.Repeat("c", 64) +
			"\next-0-foo sha256:" + strings.Repeat("b", 64) + "\noid sha256:" + strings.Repeat("a", 64) + "\nsize 1\n"),
		"unknown key":          []byte(testLFSVersion + "\nfoo bar\noid sha256:" + strings.Repeat("a", 64) + "\nsize 1\n"),
		"leading space":        []byte(" " + testLFSPointer('a', 12345)),
		"extra blank line":     []byte(testLFSPointer('a', 12345) + "\n"),
		"bare carriage return": []byte(testLFSVersion + "\roid sha256:" + strings.Repeat("a", 64) + "\nsize 1\n"),
		"bad ext value":        []byte(testLFSVersion + "\next-0-foo sha256:" + strings.Repeat("z", 64) + "\noid sha256:" + strings.Repeat("a", 64) + "\nsize 1\n"),
		"bad ext priority":     []byte(testLFSVersion + "\next-00-foo sha256:" + strings.Repeat("b", 64) + "\noid sha256:" + strings.Repeat("a", 64) + "\nsize 1\n"),
		"bad ext name":         []byte(testLFSVersion + "\next-0- sha256:" + strings.Repeat("b", 64) + "\noid sha256:" + strings.Repeat("a", 64) + "\nsize 1\n"),
		"nul byte":             append([]byte(testLFSPointer('a', 1)), 0),
		"invalid utf8":         []byte(testLFSVersion + "\next-0-foo\xff sha256:" + strings.Repeat("b", 64) + "\noid sha256:" + strings.Repeat("a", 64) + "\nsize 1\n"),
		"1024 byte value":      []byte(testLFSPointerAtLength(t, 1024)),
	}
	for name, data := range invalid {
		if isLFSPointer(data) {
			t.Errorf("%s: non-pointer was recognized (len %d): %q", name, len(data), data)
		}
	}
}

func TestLoadFileDiffDetectsLFSPointer(t *testing.T) {
	ctx := context.Background()
	g := newGitRunner()
	root := newTestRepo(t)
	rr, err := openRepo(ctx, g, root)
	if err != nil {
		t.Fatal(err)
	}
	load := func(req DiffRequest) FileDiff {
		t.Helper()
		got, err := loadFileDiff(ctx, g, rr, req, 0, 0, nil)
		if err != nil {
			t.Fatalf("loadFileDiff(%+v): %v", req, err)
		}
		return got
	}
	oldPointer := testLFSPointer('a', 12345)
	newPointer := testLFSPointer('b', 67890)
	writeTestFile(t, root, "asset.bin", oldPointer)

	untracked := load(DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "asset.bin", Untracked: true})
	if untracked.Kind != DiffText || !untracked.LFSPointer || untracked.Old != "" ||
		untracked.New != oldPointer || untracked.SizeNew != int64(len(oldPointer)) {
		t.Fatalf("untracked LFS pointer diff = %+v", untracked)
	}

	testGit(t, root, "add", "--", "asset.bin")
	staged := load(DiffRequest{Repo: rr, Source: DiffStaged, Path: "asset.bin"})
	if staged.Kind != DiffText || !staged.LFSPointer || staged.Old != "" || staged.New != oldPointer {
		t.Fatalf("staged LFS pointer diff = %+v", staged)
	}
	testGit(t, root, "commit", "-qm", "add lfs pointer")

	if err := os.WriteFile(filepath.Join(root, "asset.bin"), []byte{0, 1, 2, 'x'}, 0o644); err != nil {
		t.Fatal(err)
	}
	actualBinary := load(DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "asset.bin"})
	if actualBinary.Kind != DiffBinary || !actualBinary.LFSPointer || actualBinary.Old != "" || actualBinary.New != "" ||
		actualBinary.SizeOld != int64(len(oldPointer)) || actualBinary.SizeNew != 4 {
		t.Fatalf("pointer-to-binary diff = %+v", actualBinary)
	}

	writeTestFile(t, root, "asset.bin", newPointer)
	testGit(t, root, "add", "--", "asset.bin")
	testGit(t, root, "commit", "-qm", "update lfs pointer")
	parentHash := testGit(t, root, "rev-parse", "HEAD~1")
	newHash := testGit(t, root, "rev-parse", "HEAD")
	commitDiff := load(DiffRequest{Repo: rr, Source: DiffCommit, Path: "asset.bin", Hash: newHash, ParentHash: parentHash})
	if commitDiff.Kind != DiffText || !commitDiff.LFSPointer || commitDiff.Old != oldPointer || commitDiff.New != newPointer {
		t.Fatalf("commit LFS pointer diff = %+v", commitDiff)
	}

	writeTestFile(t, root, "tiny.bin", "tiny non pointer\n")
	tiny := load(DiffRequest{Repo: rr, Source: DiffUnstaged, Path: "tiny.bin", Untracked: true})
	if tiny.Kind != DiffBinary || tiny.LFSPointer {
		t.Fatalf("tiny non-pointer binary = %+v", tiny)
	}
}
