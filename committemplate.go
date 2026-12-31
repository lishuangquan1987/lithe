package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const maxCommitTemplateBytes = 64 << 10

func readCommitTemplate(ctx context.Context, g *gitRunner, rr RepoInfo) (string, error) {
	if rr.Root == "" {
		return "", fmt.Errorf("readCommitTemplate: RepoInfo.Root is empty")
	}
	raw, err := g.read(ctx, rr.Root, "commit-template", maxCommitTemplateBytes+1,
		"config", "--path", "--get", "commit.template")
	if err != nil {
		var ge *GitError
		if errors.As(err, &ge) && ge.Kind == ErrGit && ge.ExitCode == 1 {
			return "", nil
		}
		return "", err
	}
	path := strings.TrimRight(string(raw), "\r\n")
	if path == "" {
		return "", nil
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(rr.Root, path)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("读取提交模板 %s 失败：%w", path, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxCommitTemplateBytes+1))
	if err != nil {
		return "", fmt.Errorf("读取提交模板 %s 失败：%w", path, err)
	}
	if len(data) > maxCommitTemplateBytes {
		return "", fmt.Errorf("提交模板超过 64 KiB：%s", path)
	}
	out, err := g.run(ctx, gitRequest{
		Dir:         rr.Root,
		Op:          "commit-template",
		Kind:        kindRead,
		Args:        []string{"stripspace", "--strip-comments"},
		Stdin:       data,
		OutputLimit: maxCommitTemplateBytes,
	})
	if err != nil {
		return "", err
	}
	if out.Truncated {
		return "", fmt.Errorf("整理后的提交模板超过 64 KiB")
	}
	return string(out.Data), nil
}
