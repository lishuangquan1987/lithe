package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

type gitService struct {
	g      *gitRunner
	writes *writeQueue
	cache  *diffCache
}

func newGitService(g *gitRunner) *gitService {
	return &gitService{g: g, writes: newWriteQueue(), cache: newDiffCache()}
}

// writeQueue serializes every repository write. The turn channel holds one
// token initially; a blocking send queues waiters in FIFO order.
type writeQueue struct {
	turn chan struct{}
}

func newWriteQueue() *writeQueue {
	q := &writeQueue{turn: make(chan struct{}, 1)}
	q.turn <- struct{}{}
	return q
}

func (q *writeQueue) Do(ctx context.Context, op string, fn func(context.Context) error) error {
	select {
	case <-ctx.Done():
		return &GitError{Kind: ErrCanceled, Op: op, ExitCode: -1}
	case <-q.turn:
	}
	defer func() { q.turn <- struct{}{} }()

	if ctxErr := ctx.Err(); ctxErr != nil {
		kind := ErrCanceled
		if errors.Is(ctxErr, context.DeadlineExceeded) {
			kind = ErrTimeout
		}
		return &GitError{Kind: kind, Op: op, ExitCode: -1}
	}
	return fn(ctx)
}

func emptyPathError(op string) error {
	return &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: "没有指定路径"}
}

func invalidGitPath(path, reason string) error {
	return &GitError{Kind: ErrGit, Op: "path", ExitCode: -1, Stderr: fmt.Sprintf("无效路径 %q：%s", path, reason)}
}

// cleanGitPaths validates repository-relative Git paths and returns them in
// slash form. UI validation is only a convenience; every write validates again
// inside the write queue before starting a process.
func cleanGitPaths(paths []string) ([]string, error) {
	cleaned := make([]string, 0, len(paths))
	for _, p := range paths {
		if p == "" {
			return nil, invalidGitPath(p, "路径为空")
		}
		if strings.ContainsRune(p, 0) {
			return nil, invalidGitPath(p, "路径包含 NUL")
		}
		if strings.HasPrefix(p, "/") || filepath.IsAbs(p) ||
			filepath.VolumeName(filepath.FromSlash(p)) != "" {
			return nil, invalidGitPath(p, "路径必须是仓库内相对路径")
		}
		if filepath.Separator == '\\' && strings.Contains(p, "\\") {
			return nil, invalidGitPath(p, "路径必须使用 / 分隔")
		}
		clean := filepath.Clean(filepath.FromSlash(p))
		if clean == "." || clean == ".." ||
			strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return nil, invalidGitPath(p, "路径逃出了工作区")
		}
		slash := filepath.ToSlash(clean)
		lower := strings.ToLower(slash)
		if lower == ".git" || strings.HasPrefix(lower, ".git/") {
			return nil, invalidGitPath(p, "不能操作 Git 内部目录")
		}
		cleaned = append(cleaned, slash)
	}
	return cleaned, nil
}

func worktreePath(root, gitPath string) (string, error) {
	cleaned, err := cleanGitPaths([]string{gitPath})
	if err != nil {
		return "", err
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	full := filepath.Join(absRoot, filepath.FromSlash(cleaned[0]))
	rel, err := filepath.Rel(absRoot, full)
	if err != nil || rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", invalidGitPath(gitPath, "路径逃出了工作区")
	}
	return full, nil
}

// pathspecStdin encodes paths for git's --pathspec-from-file=- and
// --pathspec-file-nul options. Passing thousands of paths on argv exceeds
// Windows' CreateProcess command-line limit.
func pathspecStdin(paths []string) []byte {
	var b strings.Builder
	for _, p := range paths {
		b.WriteString(p)
		b.WriteByte(0)
	}
	return []byte(b.String())
}

func (s *gitService) Stage(ctx context.Context, rr RepoInfo, paths []string) error {
	if len(paths) == 0 {
		return emptyPathError("stage")
	}
	return s.writes.Do(ctx, "stage", func(ctx context.Context) error {
		cleaned, err := cleanGitPaths(paths)
		if err != nil {
			return err
		}
		return s.g.localWrite(ctx, rr.Root, "stage", pathspecStdin(cleaned),
			"add", "-A", "--pathspec-from-file=-", "--pathspec-file-nul")
	})
}

func (s *gitService) Unstage(ctx context.Context, rr RepoInfo, paths []string, hasHead bool) error {
	if len(paths) == 0 {
		return emptyPathError("unstage")
	}
	return s.writes.Do(ctx, "unstage", func(ctx context.Context) error {
		cleaned, err := cleanGitPaths(paths)
		if err != nil {
			return err
		}
		var args []string
		if hasHead {
			args = []string{"restore", "--staged", "--pathspec-from-file=-", "--pathspec-file-nul"}
		} else {
			args = []string{"rm", "--cached", "-q", "--pathspec-from-file=-", "--pathspec-file-nul"}
		}
		return s.g.localWrite(ctx, rr.Root, "unstage", pathspecStdin(cleaned), args...)
	})
}

func (s *gitService) Discard(ctx context.Context, rr RepoInfo, paths []string) error {
	if len(paths) == 0 {
		return emptyPathError("discard")
	}
	return s.writes.Do(ctx, "discard", func(ctx context.Context) error {
		cleaned, err := cleanGitPaths(paths)
		if err != nil {
			return err
		}
		return s.g.localWrite(ctx, rr.Root, "discard", pathspecStdin(cleaned),
			"restore", "--worktree", "--pathspec-from-file=-", "--pathspec-file-nul")
	})
}

func submoduleUpdateTarget(op, name string, known []Submodule) (string, error) {
	if strings.ContainsAny(name, "\r\n") {
		return "", invalidGitPath(name, "路径包含换行")
	}
	clean, err := cleanGitPaths([]string{name})
	if err != nil {
		return "", &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: err.Error()}
	}
	path := clean[0]
	if path != name || strings.HasSuffix(path, "/") {
		return "", invalidGitPath(name, "路径必须使用规范形式")
	}
	for _, known := range known {
		if known.Path == path {
			return path, nil
		}
	}
	return "", &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: "不是当前仓库的顶层子模块：" + path}
}

func (s *gitService) UpdateSubmodule(ctx context.Context, rr RepoInfo, subPath string) error {
	return s.writes.Do(ctx, "update-submodule", func(ctx context.Context) error {
		if rr.Root == "" {
			return &GitError{Kind: ErrGit, Op: "update-submodule", ExitCode: -1, Stderr: "仓库路径为空"}
		}
		if err := ctx.Err(); err != nil {
			return classifyGitError("update-submodule", "", -1, err)
		}
		gmPath, err := worktreePath(rr.Root, ".gitmodules")
		if err != nil {
			return err
		}
		if _, err := os.Stat(gmPath); errors.Is(err, os.ErrNotExist) {
			return &GitError{Kind: ErrGit, Op: "update-submodule", ExitCode: -1, Stderr: "当前仓库没有顶层子模块"}
		} else if err != nil {
			return err
		}
		configPath, err := s.g.read(ctx, rr.Root, "update-submodule", maxStructuredOut,
			"config", "-f", ".gitmodules", "--null", "--list")
		if err != nil {
			return err
		}
		path, err := submoduleUpdatePath(ctx, configPath, subPath)
		if err != nil {
			return err
		}
		index, err := s.g.read(ctx, rr.Root, "update-submodule", 1<<10,
			"-c", "core.quotepath=true", "ls-files", "--stage", "--full-name", "--", path)
		if err != nil {
			return err
		}
		oid, err := indexSubmoduleOID(index, path)
		if err != nil {
			return err
		}
		if oid == "" {
			return &GitError{Kind: ErrGit, Op: "update-submodule", ExitCode: -1, Stderr: "路径不是当前仓库记录的顶层子模块：" + path}
		}
		return s.g.localWrite(ctx, rr.Root, "update-submodule", nil, "--literal-pathspecs", "submodule", "update", "--", path)
	})
}

func indexSubmoduleOID(index []byte, path string) (string, error) {
	if strings.ContainsAny(path, "\r\n") {
		return "", fmt.Errorf("update-submodule: invalid index path for %q", path)
	}
	line, found := bytes.CutSuffix(index, []byte{'\n'})
	if !found && len(index) > 0 {
		return "", fmt.Errorf("update-submodule: invalid index record for %q", path)
	}
	if len(line) == 0 {
		return "", nil
	}
	meta, recorded, ok := bytes.Cut(line, []byte{'\t'})
	if !ok {
		return "", fmt.Errorf("update-submodule: invalid index path for %q", path)
	}
	fullPath := unquoteGitIndexPath(recorded)
	if string(fullPath) != path {
		return "", fmt.Errorf("update-submodule: unexpected index path for %q", path)
	}
	fields := bytes.Split(meta, []byte{' '})
	if len(fields) != 3 || len(fields[1]) == 0 || !isHex(string(fields[1])) || string(fields[2]) != "0" {
		return "", fmt.Errorf("update-submodule: invalid index entry for %q", path)
	}
	if string(fields[0]) != "160000" {
		return "", nil
	}
	return string(fields[1]), nil
}

func unquoteGitIndexPath(path []byte) []byte {
	if len(path) == 0 || path[0] != '"' {
		return path
	}
	if bytes.IndexByte(path, '\n') >= 0 {
		return nil
	}
	var out []byte
	for i := 1; i < len(path); i++ {
		c := path[i]
		if c == '"' {
			if i != len(path)-1 {
				return nil
			}
			return out
		}
		if c != '\\' {
			if c < 0x20 || c == 0x7f {
				return nil
			}
			out = append(out, c)
			continue
		}
		i++
		if i >= len(path) {
			return nil
		}
		switch path[i] {
		case '\\', '"':
			out = append(out, path[i])
		case 'a':
			out = append(out, '\a')
		case 'b':
			out = append(out, '\b')
		case 't':
			out = append(out, '\t')
		case 'n':
			out = append(out, '\n')
		case 'v':
			out = append(out, '\v')
		case 'f':
			out = append(out, '\f')
		case 'r':
			out = append(out, '\r')
		case '0', '1', '2', '3':
			value, ok := unescapeGitOctal(path[i:min(i+3, len(path))])
			if !ok {
				return nil
			}
			out = append(out, value)
			i += 2
		default:
			return nil
		}
	}
	return nil
}

func unescapeGitOctal(path []byte) (byte, bool) {
	if len(path) != 3 || path[0] < '0' || path[0] > '3' {
		return 0, false
	}
	value := int(path[0] - '0')
	for _, c := range path[1:] {
		if c < '0' || c > '7' {
			return 0, false
		}
		value = value*8 + int(c-'0')
	}
	return byte(value), true
}

func submoduleUpdatePath(ctx context.Context, config []byte, requested string) (string, error) {
	var known []Submodule
	if len(config) > 0 && config[len(config)-1] != 0 {
		return "", fmt.Errorf("update-submodule: unterminated config output")
	}
	config = bytes.TrimSuffix(config, []byte{0})
	for len(config) > 0 {
		record, after, ok := bytes.Cut(config, []byte{0})
		if !ok {
			record, after = config, nil
		}
		key, value, ok := bytes.Cut(record, []byte{'\n'})
		if !ok {
			return "", fmt.Errorf("update-submodule: invalid config record")
		}
		name := string(key)
		if strings.HasPrefix(name, "submodule.") && strings.HasSuffix(name, ".path") {
			section := strings.TrimSuffix(strings.TrimPrefix(name, "submodule."), ".path")
			if section == "" || strings.Count(section, ".") > 1 || strings.HasPrefix(section, "\"") ||
				strings.HasPrefix(section, "'") || strings.ContainsAny(section, "\r\n") {
				return "", fmt.Errorf("update-submodule: ambiguous config section %q", section)
			}
			if len(value) == 0 || bytes.IndexByte(value, '\n') >= 0 || bytes.IndexByte(value, '\r') >= 0 {
				return "", fmt.Errorf("update-submodule: config %s has invalid path", name)
			}
			known = append(known, Submodule{Path: string(value)})
		}
		config = after
	}
	path, err := submoduleUpdateTarget("update-submodule", requested, known)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", classifyGitError("update-submodule", "", -1, err)
	}
	return path, nil
}

func (s *gitService) DeleteUntracked(ctx context.Context, rr RepoInfo, paths []string) error {
	if len(paths) == 0 {
		return emptyPathError("delete-untracked")
	}
	if rr.Root == "" {
		return &GitError{Kind: ErrGit, Op: "delete-untracked", ExitCode: -1, Stderr: "仓库路径为空"}
	}
	return s.writes.Do(ctx, "delete-untracked", func(ctx context.Context) error {
		cleaned, err := cleanGitPaths(paths)
		if err != nil {
			return err
		}
		for _, p := range cleaned {
			if ctxErr := ctx.Err(); ctxErr != nil {
				kind := ErrCanceled
				if errors.Is(ctxErr, context.DeadlineExceeded) {
					kind = ErrTimeout
				}
				return &GitError{Kind: kind, Op: "delete-untracked", ExitCode: -1}
			}
			full, err := worktreePath(rr.Root, p)
			if err != nil {
				return err
			}
			info, err := os.Lstat(full)
			if err != nil {
				return &GitError{Kind: ErrGit, Op: "delete-untracked", ExitCode: -1, Stderr: fmt.Sprintf("无法读取 %q：%v", p, err)}
			}
			if info.IsDir() {
				return &GitError{Kind: ErrGit, Op: "delete-untracked", ExitCode: -1, Stderr: fmt.Sprintf("不能删除目录 %q", p)}
			}
			if !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
				return &GitError{Kind: ErrGit, Op: "delete-untracked", ExitCode: -1, Stderr: fmt.Sprintf("只能删除普通文件或符号链接 %q", p)}
			}
			if err := os.Remove(full); err != nil {
				return &GitError{Kind: ErrGit, Op: "delete-untracked", ExitCode: -1, Stderr: fmt.Sprintf("删除 %q 失败：%v", p, err)}
			}
		}
		return nil
	})
}

func (s *gitService) Commit(ctx context.Context, rr RepoInfo, message string, amend bool) error {
	if strings.TrimSpace(message) == "" {
		return &GitError{Kind: ErrNothingToDo, Op: "commit", ExitCode: -1, Stderr: "提交信息为空"}
	}
	return s.writes.Do(ctx, "commit", func(ctx context.Context) error {
		args := []string{"commit", "-F", "-"}
		if amend {
			args = append(args, "--amend")
		}
		err := s.g.localWrite(ctx, rr.Root, "commit", []byte(message), args...)
		if err == nil {
			return nil
		}
		var ge *GitError
		if errors.As(err, &ge) && ge.Kind == ErrGit && !amend {
			// git prints "nothing to commit" on stdout, not stderr, so the
			// stderr classifier cannot see it. Confirm the index state here
			// instead of parsing the (unavailable) stdout.
			if snap, statusErr := readStatus(ctx, s.g, rr); statusErr == nil {
				staged, conflicted := false, false
				for _, c := range snap.Changes {
					if c.Group == GroupStaged {
						staged = true
					}
					if c.Conflict {
						conflicted = true
					}
				}
				if !staged && !conflicted {
					return &GitError{Kind: ErrNothingToDo, Op: "commit", ExitCode: ge.ExitCode, Stderr: "没有可提交的改动"}
				}
			}
		}
		return err
	})
}

func (s *gitService) HeadMessage(ctx context.Context, rr RepoInfo) (string, error) {
	raw, err := s.g.read(ctx, rr.Root, "head-message", maxStructuredOut, "log", "-1", "--format=%B", "HEAD", "--")
	if err != nil {
		return "", err
	}
	// git log appends a separator newline after the format; strip exactly that
	// one so the returned text is the commit's stored message.
	return strings.TrimSuffix(string(raw), "\n"), nil
}

func branchNameError(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "请输入分支名称"
	}
	if strings.HasPrefix(name, "-") {
		return "分支名称不能以 - 开头"
	}
	for _, r := range name {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "分支名称包含无效字符"
		}
		switch r {
		case '~', '^', ':', '?', '*', '[', '\\':
			return "分支名称包含无效字符"
		}
	}
	if strings.Contains(name, "..") || strings.Contains(name, "@{") || name == "@" ||
		strings.HasPrefix(name, ".") || strings.HasPrefix(name, "/") ||
		strings.HasSuffix(name, ".") || strings.HasSuffix(name, "/") ||
		strings.Contains(name, "//") || strings.HasSuffix(name, ".lock") {
		return "分支名称包含无效字符"
	}
	return ""
}

func checkedBranchName(op, name string) (string, error) {
	name = strings.TrimSpace(name)
	if msg := branchNameError(name); msg != "" {
		return "", &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: msg}
	}
	return name, nil
}

func (s *gitService) CheckoutBranch(ctx context.Context, rr RepoInfo, name string) error {
	return s.writes.Do(ctx, "checkout-branch", func(ctx context.Context) error {
		name, err := checkedBranchName("checkout-branch", name)
		if err != nil {
			return err
		}
		return s.g.localWrite(ctx, rr.Root, "checkout-branch", nil, "switch", "--", name)
	})
}

func (s *gitService) CheckoutCommit(ctx context.Context, rr RepoInfo, hash string) error {
	hash = strings.TrimSpace(hash)
	if hash == "" {
		return &GitError{Kind: ErrGit, Op: "checkout-commit", ExitCode: -1, Stderr: "缺少提交哈希"}
	}
	return s.writes.Do(ctx, "checkout-commit", func(ctx context.Context) error {
		return s.g.localWrite(ctx, rr.Root, "checkout-commit", nil, "switch", "--detach", "--", hash)
	})
}

func (s *gitService) CheckoutRemote(ctx context.Context, rr RepoInfo, name string) error {
	return s.writes.Do(ctx, "checkout-remote", func(ctx context.Context) error {
		name = strings.TrimSpace(name)
		if name == "" {
			return &GitError{Kind: ErrGit, Op: "checkout-remote", ExitCode: -1, Stderr: "缺少远程分支名称"}
		}
		local, err := s.remoteLocalName(ctx, rr, name)
		if err != nil {
			return err
		}
		local, err = checkedBranchName("checkout-remote", local)
		if err != nil {
			return err
		}
		return s.g.localWrite(ctx, rr.Root, "checkout-remote", nil, "switch", "--", local)
	})
}

// remoteLocalName maps a remote-tracking short name such as origin/feature to
// the local branch name that "git switch <name>" DWIMs. git switch only guesses
// from the local short name; passing origin/feature itself is rejected.
func (s *gitService) remoteLocalName(ctx context.Context, rr RepoInfo, name string) (string, error) {
	raw, err := s.g.read(ctx, rr.Root, "checkout-remote", maxStructuredOut, "remote")
	if err != nil {
		return "", err
	}
	for _, remote := range parseRemotes(raw) {
		prefix := remote + "/"
		if strings.HasPrefix(name, prefix) && len(name) > len(prefix) {
			return name[len(prefix):], nil
		}
	}
	return name, nil
}

func (s *gitService) CreateBranch(ctx context.Context, rr RepoInfo, name, start string) error {
	if strings.TrimSpace(name) == "" {
		return &GitError{Kind: ErrGit, Op: "create-branch", ExitCode: -1, Stderr: "请输入分支名称"}
	}
	return s.writes.Do(ctx, "create-branch", func(ctx context.Context) error {
		name, err := checkedBranchName("create-branch", name)
		if err != nil {
			return err
		}
		args := []string{"branch", "--", name}
		if start = strings.TrimSpace(start); start != "" {
			args = append(args, start)
		}
		return s.g.localWrite(ctx, rr.Root, "create-branch", nil, args...)
	})
}

func (s *gitService) DeleteBranch(ctx context.Context, rr RepoInfo, name string, force bool) error {
	if strings.TrimSpace(name) == "" {
		return &GitError{Kind: ErrGit, Op: "delete-branch", ExitCode: -1, Stderr: "请输入分支名称"}
	}
	return s.writes.Do(ctx, "delete-branch", func(ctx context.Context) error {
		name, err := checkedBranchName("delete-branch", name)
		if err != nil {
			return err
		}
		flag := "-d"
		if force {
			flag = "-D"
		}
		return s.g.localWrite(ctx, rr.Root, "delete-branch", nil, "branch", flag, "--", name)
	})
}

func (s *gitService) Fetch(ctx context.Context, rr RepoInfo) error {
	return s.writes.Do(ctx, "fetch", func(ctx context.Context) error {
		return s.g.networkWrite(ctx, rr.Root, "fetch", "fetch", "--all", "--prune")
	})
}

func (s *gitService) Pull(ctx context.Context, rr RepoInfo) error {
	return s.writes.Do(ctx, "pull", func(ctx context.Context) error {
		return s.g.networkWrite(ctx, rr.Root, "pull", "pull", "--no-edit", "--no-rebase")
	})
}

// pushArgsFor only selects the push arguments; it never runs git. A non-empty
// blocked reason means the caller must not execute the command.
func pushArgsFor(branch BranchInfo, remotes []string) (args []string, blocked string) {
	if branch.Detached || !branch.HasHead || branch.Name == "" {
		return nil, "当前不在可推送的分支上"
	}
	if branch.Upstream != "" {
		return []string{"push"}, ""
	}
	if len(remotes) == 0 {
		return nil, "没有配置远程仓库"
	}
	remote := ""
	hasOrigin := false
	for _, r := range remotes {
		if r == "origin" {
			hasOrigin = true
			break
		}
	}
	if hasOrigin {
		remote = "origin"
	} else if len(remotes) == 1 {
		remote = remotes[0]
	} else {
		return nil, "存在多个远程，请先在终端设置上游（M2 提供选择）"
	}
	if remote == "" {
		return nil, "没有配置远程仓库"
	}
	return []string{"push", "-u", remote, branch.Name}, ""
}

func (s *gitService) Push(ctx context.Context, rr RepoInfo, branch BranchInfo, remotes []string) error {
	args, blocked := pushArgsFor(branch, remotes)
	if blocked != "" {
		return &GitError{Kind: ErrGit, Op: "push", ExitCode: -1, Stderr: blocked}
	}
	return s.writes.Do(ctx, "push", func(ctx context.Context) error {
		return s.g.networkWrite(ctx, rr.Root, "push", args...)
	})
}
