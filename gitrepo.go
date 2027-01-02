package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func openRepo(ctx context.Context, g *gitRunner, dir string) (RepoInfo, error) {
	if err := ensureGit(ctx, g); err != nil {
		return RepoInfo{}, err
	}
	st, err := os.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return RepoInfo{}, fmt.Errorf("repository path %q: %w", dir, os.ErrNotExist)
		}
		return RepoInfo{}, err
	}
	if !st.IsDir() {
		return RepoInfo{}, &GitError{Kind: ErrNotRepo, Op: "open", ExitCode: -1, Stderr: "路径不是目录"}
	}

	raw, err := g.read(ctx, dir, "rev-parse", maxStructuredOut,
		"rev-parse", "--show-toplevel", "--is-inside-work-tree", "--absolute-git-dir")
	if err != nil {
		var ge *GitError
		if errors.As(err, &ge) && ge.Kind == ErrGit {
			lower := strings.ToLower(ge.Stderr)
			if strings.Contains(lower, "not a git repository") {
				ge.Kind = ErrNotRepo
			}
		}
		return RepoInfo{}, err
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 3 || strings.TrimSpace(lines[1]) != "true" {
		return RepoInfo{}, &GitError{Kind: ErrNotRepo, Op: "rev-parse", ExitCode: -1, Stderr: "目录不是 Git 工作区"}
	}
	root := filepath.Clean(strings.TrimSpace(lines[0]))
	gitDir := filepath.Clean(strings.TrimSpace(lines[2]))
	if !filepath.IsAbs(root) || !filepath.IsAbs(gitDir) {
		return RepoInfo{}, &GitError{Kind: ErrNotRepo, Op: "rev-parse", ExitCode: -1, Stderr: "Git 返回了非绝对路径"}
	}

	commonRaw, err := g.read(ctx, root, "rev-parse", 4096, "rev-parse", "--git-common-dir")
	if err != nil {
		return RepoInfo{}, err
	}
	commonDir := strings.TrimSpace(string(commonRaw))
	if !filepath.IsAbs(commonDir) {
		commonDir = filepath.Join(root, commonDir)
	}
	commonDir, err = filepath.Abs(filepath.Clean(commonDir))
	if err != nil {
		return RepoInfo{}, err
	}
	return RepoInfo{
		Root:      root,
		GitDir:    gitDir,
		CommonDir: commonDir,
		Name:      filepath.Base(root),
	}, nil
}

func detectOps(gitDir string) (OpsState, error) {
	var ops OpsState
	exists := func(name string) (bool, error) {
		_, err := os.Stat(filepath.Join(gitDir, name))
		if err == nil {
			return true, nil
		}
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	var err error
	if ops.Merge, err = exists("MERGE_HEAD"); err != nil {
		return OpsState{}, err
	}
	rebaseMerge, err := exists("rebase-merge")
	if err != nil {
		return OpsState{}, err
	}
	rebaseApply, err := exists("rebase-apply")
	if err != nil {
		return OpsState{}, err
	}
	if ops.CherryPick, err = exists("CHERRY_PICK_HEAD"); err != nil {
		return OpsState{}, err
	}
	if ops.Revert, err = exists("REVERT_HEAD"); err != nil {
		return OpsState{}, err
	}
	ops.Rebase = rebaseMerge || rebaseApply
	return ops, nil
}
