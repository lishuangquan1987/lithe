package main

import (
	"bytes"
	"container/list"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

type DiffRequest struct {
	Repo            RepoInfo
	Source          DiffSource
	Path            string
	OrigPath        string
	Hash            string // DiffCommit 用
	ParentHash      string // DiffCommit 用
	Untracked       bool   // DiffUnstaged 且 ? 行
	ExpectedDeleted bool   // 当前分组状态为 D；新侧允许为空
}

const (
	maxDiffBytes       = 2 << 20
	diffProbeSize      = 8000
	maxLFSPointerBytes = 1024
)

type diffSide struct {
	text      []byte
	size      int64
	truncated bool
	kind      DiffKind
	note      string
	lfs       bool
}

func blankSide() diffSide {
	return diffSide{size: 0}
}

func missingSide(note string) diffSide {
	return diffSide{kind: DiffMissing, size: -1, note: note}
}

func isBinaryExtension(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".bmp", ".ico", ".webp", ".tiff", ".psd",
		".pdf", ".zip", ".gz", ".tgz", ".bz2", ".xz", ".7z", ".rar", ".exe", ".dll",
		".so", ".dylib", ".a", ".o", ".class", ".jar", ".war", ".wasm", ".mp3", ".mp4",
		".m4a", ".mov", ".avi", ".mkv", ".woff", ".woff2", ".ttf", ".otf", ".eot",
		".sqlite", ".db", ".bin":
		return true
	}
	return false
}

func isLFSOID(v string) bool {
	hex, ok := strings.CutPrefix(v, "sha256:")
	if !ok || len(hex) != 64 {
		return false
	}
	for i := 0; i < len(hex); i++ {
		if !(hex[i] >= '0' && hex[i] <= '9' || hex[i] >= 'a' && hex[i] <= 'f') {
			return false
		}
	}
	return true
}

func isLFSSize(v string) bool {
	if v == "" {
		return false
	}
	for i := 0; i < len(v); i++ {
		if v[i] < '0' || v[i] > '9' {
			return false
		}
	}
	_, err := strconv.ParseUint(v, 10, 64)
	return err == nil
}

func isLFSExtensionKey(key string) bool {
	rest, ok := strings.CutPrefix(key, "ext-")
	if !ok {
		return false
	}
	priority, name, ok := strings.Cut(rest, "-")
	if !ok || len(priority) != 1 || priority[0] < '0' || priority[0] > '9' || name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '-') {
			return false
		}
	}
	return true
}

func isLFSPointer(data []byte) bool {
	if len(data) == 0 || len(data) >= maxLFSPointerBytes || !utf8.Valid(data) {
		return false
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	if strings.ContainsRune(text, '\r') {
		return false
	}
	text = strings.TrimSuffix(text, "\n")
	lines := strings.Split(text, "\n")
	if len(lines) < 3 {
		return false
	}
	switch lines[0] {
	case "version https://git-lfs.github.com/spec/v1",
		"version https://hawser.github.com/spec/v1":
	default:
		return false
	}
	haveOID, haveSize := false, false
	var seenExtPriority [10]bool
	previousKey := ""
	for _, line := range lines[1:] {
		key, value, ok := strings.Cut(line, " ")
		if !ok || key == "" || value == "" || strings.ContainsAny(value, " \t\r\n") {
			return false
		}
		if previousKey != "" && key <= previousKey {
			return false
		}
		switch key {
		case "oid":
			if haveOID || !isLFSOID(value) {
				return false
			}
			haveOID = true
		case "size":
			if haveSize || !isLFSSize(value) {
				return false
			}
			haveSize = true
		default:
			if !isLFSExtensionKey(key) || !isLFSOID(value) {
				return false
			}
			priority := int(key[len("ext-")] - '0')
			if seenExtPriority[priority] {
				return false
			}
			seenExtPriority[priority] = true
		}
		previousKey = key
	}
	return haveOID && haveSize
}

func loadFileDiff(ctx context.Context, g *gitRunner, rr RepoInfo, req DiffRequest, repoGen, rev int, cache *diffCache) (FileDiff, error) {
	if req.Path == "" {
		return FileDiff{}, fmt.Errorf("loadFileDiff: empty path")
	}
	switch req.Source {
	case DiffUnstaged, DiffStaged, DiffCommit:
	default:
		return FileDiff{}, fmt.Errorf("loadFileDiff: invalid diff source %d", req.Source)
	}
	repo := rr
	if req.Repo.Root != "" {
		repo = req.Repo
	}
	if repo.Root == "" {
		return FileDiff{}, fmt.Errorf("loadFileDiff: RepoInfo.Root is empty")
	}
	key := diffKeyFor(req)
	cacheKey := diffCacheKey{RepoGen: repoGen, Rev: rev, Key: key}
	if cache != nil {
		if d, ok := cache.get(cacheKey); ok {
			return d, nil
		}
	}

	oldSide, newSide, err := loadDiffSides(ctx, g, repo, req)
	if err != nil {
		return FileDiff{}, err
	}
	result := combineDiffSides(key, oldSide, newSide)
	if cache != nil && (result.Kind == DiffText || result.Kind == DiffTooLarge) {
		cache.put(cacheKey, result)
	}
	return result, nil
}

func diffKeyFor(req DiffRequest) string {
	switch req.Source {
	case DiffStaged:
		return "\x02" + req.Path
	case DiffCommit:
		return "\x03" + req.Hash + "\x00" + req.Path
	default:
		return "\x01" + req.Path
	}
}

func loadDiffSides(ctx context.Context, g *gitRunner, rr RepoInfo, req DiffRequest) (diffSide, diffSide, error) {
	var oldSide, newSide diffSide
	var err error
	switch req.Source {
	case DiffStaged:
		oldPath := req.OrigPath
		if oldPath == "" {
			oldPath = req.Path
		}
		oldSide, err = loadHeadTreeSide(ctx, g, rr, oldPath)
		if err != nil {
			return diffSide{}, diffSide{}, err
		}
		newSide, err = loadIndexSide(ctx, g, rr, req.Path, 0)
		if err != nil {
			return diffSide{}, diffSide{}, err
		}
	case DiffCommit:
		oldPath := req.OrigPath
		if oldPath == "" {
			oldPath = req.Path
		}
		if req.ParentHash != "" {
			oldSide, err = loadTreeSide(ctx, g, rr, req.ParentHash, oldPath)
		} else {
			oldSide = blankSide()
		}
		if err != nil {
			return diffSide{}, diffSide{}, err
		}
		newSide, err = loadTreeSide(ctx, g, rr, req.Hash, req.Path)
		if err != nil {
			return diffSide{}, diffSide{}, err
		}
	case DiffUnstaged:
		if req.Untracked {
			oldSide = blankSide()
		} else {
			oldPath := req.OrigPath
			if oldPath == "" {
				oldPath = req.Path
			}
			oldSide, err = loadIndexSide(ctx, g, rr, oldPath, 2, 0)
			if err != nil {
				return diffSide{}, diffSide{}, err
			}
		}
		newSide, err = loadWorktreeSide(rr.Root, req.Path, req.ExpectedDeleted)
		if err != nil {
			return diffSide{}, diffSide{}, err
		}
	default:
		return diffSide{}, diffSide{}, fmt.Errorf("loadFileDiff: invalid diff source %d", req.Source)
	}
	return oldSide, newSide, nil
}

func combineDiffSides(key string, oldSide, newSide diffSide) FileDiff {
	result := FileDiff{
		Key:     key,
		SizeOld: oldSide.size,
		SizeNew: newSide.size,
	}
	pickNote := func() string {
		if newSide.note != "" {
			return newSide.note
		}
		return oldSide.note
	}
	switch {
	case oldSide.kind == DiffSpecial || newSide.kind == DiffSpecial:
		result.Kind = DiffSpecial
		result.Note = pickNote()
	case oldSide.kind == DiffBinary || newSide.kind == DiffBinary:
		result.Kind = DiffBinary
	case oldSide.kind == DiffMissing || newSide.kind == DiffMissing:
		result.Kind = DiffMissing
	case oldSide.kind == DiffTooLarge || newSide.kind == DiffTooLarge || oldSide.truncated || newSide.truncated:
		result.Kind = DiffTooLarge
		result.Old = string(oldSide.text)
		result.New = string(newSide.text)
		result.OldTruncated = oldSide.truncated
		result.NewTruncated = newSide.truncated
	default:
		result.Kind = DiffText
		result.Old = string(oldSide.text)
		result.New = string(newSide.text)
	}
	switch result.Kind {
	case DiffText, DiffBinary, DiffTooLarge:
		result.LFSPointer = oldSide.lfs || newSide.lfs
	}
	return result
}

type gitEntry struct {
	mode string
	oid  string
}

type indexEntry struct {
	mode  string
	oid   string
	stage int
}

func readTreeEntry(ctx context.Context, g *gitRunner, rr RepoInfo, rev, gitPath string) (gitEntry, bool, error) {
	data, err := g.read(ctx, rr.Root, "ls-tree", maxStructuredOut, "ls-tree", "-z", rev, "--", gitPath)
	if err != nil {
		return gitEntry{}, false, err
	}
	for _, rec := range splitNULFields(data) {
		meta, recPath, ok := bytes.Cut(rec, []byte{'\t'})
		if !ok {
			return gitEntry{}, false, fmt.Errorf("ls-tree: malformed record %q", rec)
		}
		parts := strings.Fields(string(meta))
		if len(parts) != 3 {
			return gitEntry{}, false, fmt.Errorf("ls-tree: malformed record %q", rec)
		}
		if string(recPath) != gitPath {
			continue
		}
		return gitEntry{mode: parts[0], oid: parts[2]}, true, nil
	}
	return gitEntry{}, false, nil
}

func readIndexEntries(ctx context.Context, g *gitRunner, rr RepoInfo, gitPath string) ([]indexEntry, error) {
	data, err := g.read(ctx, rr.Root, "ls-files", maxStructuredOut, "ls-files", "--stage", "-z", "--", gitPath)
	if err != nil {
		return nil, err
	}
	var entries []indexEntry
	for _, rec := range splitNULFields(data) {
		meta, recPath, ok := bytes.Cut(rec, []byte{'\t'})
		if !ok {
			return nil, fmt.Errorf("ls-files: malformed record %q", rec)
		}
		parts := strings.Fields(string(meta))
		if len(parts) != 3 {
			return nil, fmt.Errorf("ls-files: malformed record %q", rec)
		}
		stage, err := strconv.Atoi(parts[2])
		if err != nil || stage < 0 {
			return nil, fmt.Errorf("ls-files: invalid stage in %q", rec)
		}
		if string(recPath) != gitPath {
			continue
		}
		entries = append(entries, indexEntry{mode: parts[0], oid: parts[1], stage: stage})
	}
	return entries, nil
}

func splitNULFields(data []byte) [][]byte {
	fields := bytes.Split(data, []byte{0})
	if n := len(fields); n > 0 && len(fields[n-1]) == 0 {
		fields = fields[:n-1]
	}
	return fields
}

func loadTreeSide(ctx context.Context, g *gitRunner, rr RepoInfo, rev, gitPath string) (diffSide, error) {
	entry, found, err := readTreeEntry(ctx, g, rr, rev, gitPath)
	if err != nil {
		return diffSide{}, err
	}
	if !found {
		return blankSide(), nil
	}
	return loadObjectSide(ctx, g, rr, entry, gitPath)
}

func loadHeadTreeSide(ctx context.Context, g *gitRunner, rr RepoInfo, gitPath string) (diffSide, error) {
	hasHead, err := hasHeadCommit(ctx, g, rr)
	if err != nil {
		return diffSide{}, err
	}
	if !hasHead {
		return blankSide(), nil
	}
	return loadTreeSide(ctx, g, rr, "HEAD", gitPath)
}

func hasHeadCommit(ctx context.Context, g *gitRunner, rr RepoInfo) (bool, error) {
	_, err := g.read(ctx, rr.Root, "rev-parse", 64, "rev-parse", "--verify", "--quiet", "HEAD")
	if err == nil {
		return true, nil
	}
	var ge *GitError
	if errors.As(err, &ge) && ge.Kind == ErrGit && ge.ExitCode == 1 {
		return false, nil
	}
	return false, err
}

func loadIndexSide(ctx context.Context, g *gitRunner, rr RepoInfo, gitPath string, stages ...int) (diffSide, error) {
	entries, err := readIndexEntries(ctx, g, rr, gitPath)
	if err != nil {
		return diffSide{}, err
	}
	for _, stage := range stages {
		for _, entry := range entries {
			if entry.stage == stage {
				return loadObjectSide(ctx, g, rr, gitEntry{mode: entry.mode, oid: entry.oid}, gitPath)
			}
		}
	}
	return blankSide(), nil
}

func loadObjectSide(ctx context.Context, g *gitRunner, rr RepoInfo, entry gitEntry, gitPath string) (diffSide, error) {
	switch entry.mode {
	case "120000":
		size, err := blobSize(ctx, g, rr, entry.oid)
		if err != nil {
			return diffSide{}, err
		}
		data, _, err := readBlob(ctx, g, rr, entry.oid)
		if err != nil {
			return diffSide{}, err
		}
		return diffSide{kind: DiffSpecial, size: size, note: "符号链接 → " + string(data)}, nil
	case "160000":
		return diffSide{kind: DiffSpecial, size: -1, note: "子模块 160000（不预览）"}, nil
	}
	size, err := blobSize(ctx, g, rr, entry.oid)
	if err != nil {
		return diffSide{}, err
	}
	if isBinaryExtension(gitPath) && size >= maxLFSPointerBytes {
		return diffSide{kind: DiffBinary, size: size}, nil
	}
	data, truncated, err := readBlob(ctx, g, rr, entry.oid)
	if err != nil {
		return diffSide{}, err
	}
	if isLFSPointer(data) {
		return diffSide{text: data, size: size, lfs: true}, nil
	}
	if isBinaryExtension(gitPath) {
		return diffSide{kind: DiffBinary, size: size}, nil
	}
	probe := data
	if len(probe) > diffProbeSize {
		probe = probe[:diffProbeSize]
	}
	if bytes.IndexByte(probe, 0) >= 0 {
		return diffSide{kind: DiffBinary, size: size}, nil
	}
	side := diffSide{text: data, size: size, truncated: truncated}
	if truncated {
		side.kind = DiffTooLarge
	}
	return side, nil
}

func blobSize(ctx context.Context, g *gitRunner, rr RepoInfo, oid string) (int64, error) {
	out, err := g.read(ctx, rr.Root, "cat-file", 1<<10, "cat-file", "-s", oid)
	if err != nil {
		return 0, err
	}
	size, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil || size < 0 {
		return 0, fmt.Errorf("cat-file -s %s: invalid size %q", oid, out)
	}
	return size, nil
}

func readBlob(ctx context.Context, g *gitRunner, rr RepoInfo, oid string) ([]byte, bool, error) {
	out, err := g.readAllowTruncated(ctx, rr.Root, "cat-file", maxDiffBytes+1, "cat-file", "blob", oid)
	if err != nil {
		return nil, false, err
	}
	truncated := out.Truncated || len(out.Data) > maxDiffBytes
	data := out.Data
	if len(data) > maxDiffBytes {
		data = data[:maxDiffBytes]
	}
	return data, truncated, nil
}

func loadWorktreeSide(root, gitPath string, expectedDeleted bool) (diffSide, error) {
	full, err := worktreePath(root, gitPath)
	if err != nil {
		return diffSide{}, err
	}
	info, err := os.Lstat(full)
	if err != nil {
		if expectedDeleted {
			return blankSide(), nil
		}
		return missingSide(err.Error()), nil
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(full)
		if err != nil {
			return missingSide(err.Error()), nil
		}
		return diffSide{kind: DiffSpecial, size: info.Size(), note: "符号链接 → " + target}, nil
	}
	if info.IsDir() {
		return diffSide{kind: DiffSpecial, size: -1, note: "子模块 160000（不预览）"}, nil
	}
	if !info.Mode().IsRegular() {
		return diffSide{kind: DiffSpecial, size: -1, note: "特殊文件（不预览）"}, nil
	}
	if isBinaryExtension(gitPath) && info.Size() >= maxLFSPointerBytes {
		return diffSide{kind: DiffBinary, size: info.Size()}, nil
	}
	f, err := os.Open(full)
	if err != nil {
		return missingSide(err.Error()), nil
	}
	defer f.Close()
	side, err := readWorktreeContent(f, info.Size())
	if err != nil {
		return missingSide(err.Error()), nil
	}
	if isLFSPointer(side.text) {
		side.lfs = true
		side.kind = DiffText
		return side, nil
	}
	if isBinaryExtension(gitPath) {
		return diffSide{kind: DiffBinary, size: info.Size()}, nil
	}
	return side, nil
}

func readWorktreeContent(f *os.File, size int64) (diffSide, error) {
	probe := make([]byte, diffProbeSize)
	n, err := io.ReadFull(f, probe)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return diffSide{}, err
	}
	data := append([]byte(nil), probe[:n]...)
	if bytes.IndexByte(data, 0) >= 0 {
		return diffSide{kind: DiffBinary, size: size}, nil
	}
	remaining := int64(maxDiffBytes + 1 - len(data))
	if remaining > 0 {
		extra, readErr := io.ReadAll(io.LimitReader(f, remaining))
		if readErr != nil {
			return diffSide{}, readErr
		}
		data = append(data, extra...)
	}
	truncated := len(data) > maxDiffBytes
	if truncated {
		data = data[:maxDiffBytes]
	}
	side := diffSide{text: data, size: size, truncated: truncated}
	if truncated {
		side.kind = DiffTooLarge
	}
	return side, nil
}

type diffCacheKey struct {
	RepoGen, Rev int
	Key          string
}

type diffCache struct {
	mu       sync.Mutex
	items    map[diffCacheKey]FileDiff
	order    *list.List
	bytes    int
	maxItems int
	maxBytes int
}

func newDiffCache() *diffCache {
	return &diffCache{
		items:    make(map[diffCacheKey]FileDiff),
		order:    list.New(),
		maxItems: 8,
		maxBytes: 16 << 20,
	}
}

func diffCacheCost(d FileDiff) int {
	return len(d.Old) + len(d.New)
}

func (c *diffCache) get(k diffCacheKey) (FileDiff, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, ok := c.items[k]
	if !ok {
		return FileDiff{}, false
	}
	for e := c.order.Front(); e != nil; e = e.Next() {
		if e.Value == k {
			c.order.MoveToFront(e)
			break
		}
	}
	return d, true
}

func (c *diffCache) put(k diffCacheKey, d FileDiff) {
	if d.Kind != DiffText && d.Kind != DiffTooLarge {
		return
	}
	cost := diffCacheCost(d)
	if cost > c.maxBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, ok := c.items[k]; ok {
		c.bytes -= diffCacheCost(old)
		delete(c.items, k)
		for e := c.order.Front(); e != nil; e = e.Next() {
			if e.Value == k {
				c.order.Remove(e)
				break
			}
		}
	}
	c.items[k] = d
	c.order.PushFront(k)
	c.bytes += cost
	for len(c.items) > c.maxItems || c.bytes > c.maxBytes {
		back := c.order.Back()
		if back == nil {
			break
		}
		oldKey := back.Value.(diffCacheKey)
		old, ok := c.items[oldKey]
		c.order.Remove(back)
		if ok {
			delete(c.items, oldKey)
			c.bytes -= diffCacheCost(old)
		}
	}
}
