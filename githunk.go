package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"regexp"
	"strings"
)

var hunkHeaderRE = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@(?: .*)?$`)

func splitPatchLines(text string) []string {
	lines := strings.SplitAfter(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func parseDiffPatch(raw []byte) (DiffPatch, error) {
	if len(raw) == 0 {
		return DiffPatch{UnsupportedNote: "没有可用的文本差异"}, nil
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	var header strings.Builder
	var hunks []DiffHunk
	var hunkLines []string
	var curHeader string
	sawFile := false
	seenFingerprint := make(map[string]bool)

	flush := func() error {
		if curHeader == "" {
			return nil
		}
		patch := strings.Join(hunkLines, "")
		fp := hunkFingerprintFor(digest, patch)
		if seenFingerprint[fp] {
			return fmt.Errorf("parseDiffPatch: duplicate hunk fingerprint %s", fp)
		}
		seenFingerprint[fp] = true
		lines := make([]DiffHunkLine, 0, len(hunkLines)-1)
		for _, rawLine := range hunkLines[1:] {
			noNL := strings.TrimSuffix(rawLine, "\n")
			if noNL == "" {
				lines = append(lines, DiffHunkLine{Kind: ' ', Text: ""})
				continue
			}
			switch noNL[0] {
			case ' ', '+', '-', '\\':
				lines = append(lines, DiffHunkLine{Kind: noNL[0], Text: noNL[1:]})
			default:
				return fmt.Errorf("parseDiffPatch: malformed hunk line %q", rawLine)
			}
		}
		hunks = append(hunks, DiffHunk{
			Header:      curHeader,
			Lines:       lines,
			Patch:       patch,
			Fingerprint: fp,
		})
		curHeader = ""
		hunkLines = nil
		return nil
	}

	for _, rawLine := range splitPatchLines(string(raw)) {
		switch {
		case strings.HasPrefix(rawLine, "diff --git "):
			if sawFile || curHeader != "" {
				return DiffPatch{}, fmt.Errorf("parseDiffPatch: multiple file sections are not supported")
			}
			sawFile = true
			header.WriteString(rawLine)
		case strings.HasPrefix(rawLine, "@@ "):
			if err := flush(); err != nil {
				return DiffPatch{}, err
			}
			curHeader = strings.TrimSuffix(strings.TrimSuffix(rawLine, "\n"), "\r")
			if !hunkHeaderRE.MatchString(curHeader) {
				return DiffPatch{}, fmt.Errorf("parseDiffPatch: malformed hunk header %q", curHeader)
			}
			if !sawFile {
				return DiffPatch{}, fmt.Errorf("parseDiffPatch: hunk without file header")
			}
			hunkLines = []string{rawLine}
		case curHeader != "":
			noNL := strings.TrimSuffix(rawLine, "\n")
			if noNL == "" {
				hunkLines = append(hunkLines, rawLine)
				continue
			}
			switch noNL[0] {
			case ' ', '+', '-', '\\':
				hunkLines = append(hunkLines, rawLine)
			default:
				return DiffPatch{}, fmt.Errorf("parseDiffPatch: malformed hunk line %q", rawLine)
			}
		default:
			header.WriteString(rawLine)
		}
	}
	if err := flush(); err != nil {
		return DiffPatch{}, err
	}
	doc := DiffPatch{Header: header.String(), Hunks: hunks, Digest: digest}
	if len(hunks) == 0 {
		lower := strings.ToLower(doc.Header)
		if strings.Contains(lower, "binary files ") || strings.Contains(lower, "git binary patch") {
			doc.UnsupportedNote = "二进制文件没有可按块操作的文本差异"
		} else {
			doc.UnsupportedNote = "没有可按块操作的文本差异"
		}
	}
	return doc, nil
}

func hunkFingerprintFor(docDigest, patch string) string {
	h := sha256.New()
	h.Write([]byte(docDigest))
	h.Write([]byte{0})
	h.Write([]byte(patch))
	return fmt.Sprintf("%x", h.Sum(nil))
}

func hunkPatchByFingerprint(doc DiffPatch, fingerprint string) ([]byte, error) {
	if fingerprint == "" {
		return nil, fmt.Errorf("缺少 hunk 指纹")
	}
	match := 0
	var chosen DiffHunk
	for _, h := range doc.Hunks {
		if hunkFingerprintFor(doc.Digest, h.Patch) == fingerprint {
			match++
			chosen = h
		}
	}
	if match != 1 {
		return nil, fmt.Errorf("所选差异块已变化或不再存在，请刷新后重试")
	}
	if doc.Header == "" {
		return nil, fmt.Errorf("差异补丁缺少文件头")
	}
	header := doc.Header
	if !strings.HasSuffix(header, "\n") {
		header += "\n"
	}
	patch := chosen.Patch
	if !strings.HasSuffix(patch, "\n") {
		patch += "\n"
	}
	return []byte(header + patch), nil
}

func loadDiffPatch(ctx context.Context, g *gitRunner, rr RepoInfo, req DiffRequest) (DiffPatch, error) {
	if rr.Root == "" {
		return DiffPatch{}, fmt.Errorf("loadDiffPatch: RepoInfo.Root is empty")
	}
	if req.Source != DiffUnstaged && req.Source != DiffStaged {
		return DiffPatch{UnsupportedNote: "只有文件状态视图的文本差异可以按块操作"}, nil
	}
	if req.Source == DiffUnstaged && req.Untracked {
		return DiffPatch{UnsupportedNote: "未跟踪文件只能整文件暂存"}, nil
	}
	if req.Path == "" {
		return DiffPatch{}, fmt.Errorf("loadDiffPatch: empty path")
	}
	if req.OrigPath != "" && req.OrigPath != req.Path {
		return DiffPatch{UnsupportedNote: "重命名或复制的差异暂不支持按块操作"}, nil
	}
	paths, err := cleanGitPaths([]string{req.Path})
	if err != nil {
		return DiffPatch{}, err
	}
	special, err := specialDiffPath(ctx, g, rr, req)
	if err != nil {
		return DiffPatch{}, err
	}
	if special {
		return DiffPatch{UnsupportedNote: "符号链接或子模块不能按块操作"}, nil
	}
	args := []string{
		"-c", "diff.suppressBlankEmpty=false",
		"diff", "--no-color", "--no-ext-diff", "--no-textconv", "--no-relative",
		"--src-prefix=a/", "--dst-prefix=b/", "--unified=3",
	}
	if req.Source == DiffStaged {
		args = append(args, "--cached")
	}
	args = append(args, "--", paths[0])
	out, err := g.readAllowTruncated(ctx, rr.Root, "diff", maxDiffBytes, args...)
	if err != nil {
		return DiffPatch{}, err
	}
	if out.Truncated {
		return DiffPatch{UnsupportedNote: "差异过大（超过 2 MiB），不能按块操作"}, nil
	}
	doc, err := parseDiffPatch(out.Data)
	if err != nil {
		return DiffPatch{}, err
	}
	if patchHeaderHasLine(doc.Header, "rename from ") ||
		patchHeaderHasLine(doc.Header, "rename to ") ||
		patchHeaderHasLine(doc.Header, "copy from ") ||
		patchHeaderHasLine(doc.Header, "copy to ") {
		doc.UnsupportedNote = "重命名或复制的差异暂不支持按块操作"
		doc.Hunks = nil
		return doc, nil
	}
	if req.Source == DiffUnstaged &&
		(patchHeaderHasLine(doc.Header, "new file mode ") || patchHeaderHasLine(doc.Header, "--- /dev/null")) {
		doc.UnsupportedNote = "未暂存的新增文件只能整文件暂存"
		doc.Hunks = nil
	}
	return doc, nil
}

func patchHeaderHasLine(header, prefix string) bool {
	for _, line := range strings.Split(header, "\n") {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

func specialDiffPath(ctx context.Context, g *gitRunner, rr RepoInfo, req DiffRequest) (bool, error) {
	entries, err := readIndexEntries(ctx, g, rr, req.Path)
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if entry.mode == "120000" || entry.mode == "160000" {
			return true, nil
		}
	}
	if req.Source == DiffStaged {
		hasHead, err := hasHeadCommit(ctx, g, rr)
		if err != nil {
			return false, err
		}
		if hasHead {
			oldPath := req.OrigPath
			if oldPath == "" {
				oldPath = req.Path
			}
			entry, found, err := readTreeEntry(ctx, g, rr, "HEAD", oldPath)
			if err != nil {
				return false, err
			}
			if found && (entry.mode == "120000" || entry.mode == "160000") {
				return true, nil
			}
		}
	}
	if req.Source == DiffUnstaged {
		full, err := worktreePath(rr.Root, req.Path)
		if err != nil {
			return false, err
		}
		if info, err := os.Lstat(full); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return true, nil
		}
	}
	return false, nil
}

func (s *gitService) ApplyHunk(ctx context.Context, rr RepoInfo, req DiffRequest,
	fingerprint string, action HunkAction) error {
	op := "hunk-stage"
	args := []string{"apply", "--whitespace=nowarn", "--cached"}
	switch action {
	case HunkStage:
		if req.Source != DiffUnstaged {
			return &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: "只能暂存未暂存的差异块"}
		}
	case HunkUnstage:
		op = "hunk-unstage"
		if req.Source != DiffStaged {
			return &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: "只能取消暂存已暂存的差异块"}
		}
		args = append(args, "--reverse")
	case HunkDiscard:
		op = "hunk-discard"
		args = []string{"apply", "--whitespace=nowarn", "--reverse"}
		if req.Source != DiffUnstaged {
			return &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: "只能丢弃未暂存的差异块"}
		}
	default:
		return &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: "不支持的 hunk 操作"}
	}
	if fingerprint == "" {
		return &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: "缺少 hunk 指纹"}
	}
	return s.writes.Do(ctx, op, func(ctx context.Context) error {
		doc, err := loadDiffPatch(ctx, s.g, rr, req)
		if err != nil {
			return err
		}
		if doc.UnsupportedNote != "" {
			return &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: doc.UnsupportedNote}
		}
		patch, err := hunkPatchByFingerprint(doc, fingerprint)
		if err != nil {
			return &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: err.Error()}
		}
		return s.g.localWrite(ctx, rr.Root, op, patch, args...)
	})
}
