package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

var stashSelectorRE = regexp.MustCompile(`^stash@\{[0-9]+\}$`)

func checkedRemoteArg(op, remote string) (string, error) {
	remote = strings.TrimSpace(remote)
	if remote == "" || strings.HasPrefix(remote, "-") {
		return "", &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: "无效的远程名称"}
	}
	for _, r := range remote {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "", &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: "无效的远程名称"}
		}
	}
	return remote, nil
}

func checkedRevisionArg(op, rev string) (string, error) {
	rev = strings.TrimSpace(rev)
	if rev == "" || strings.HasPrefix(rev, "-") || strings.ContainsAny(rev, "\x00\r\n") {
		return "", &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: "无效的提交或引用"}
	}
	return rev, nil
}

// verifyCommitObject uses Git's own revision parser to require that rev
// resolves to a commit object (a tag pointing at a blob must not pass as a
// branch/tag start).
func verifyCommitObject(ctx context.Context, g *gitRunner, rr RepoInfo, rev string) error {
	rev, err := checkedRevisionArg("verify-commit", rev)
	if err != nil {
		return err
	}
	_, err = g.read(ctx, rr.Root, "verify-commit", 4096, "rev-parse", "--verify", rev+"^{commit}")
	return err
}

func checkedStashSelector(op, selector string) (string, error) {
	selector = strings.TrimSpace(selector)
	if !stashSelectorRE.MatchString(selector) {
		return "", &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: "无效的贮藏引用"}
	}
	return selector, nil
}

func checkedTagName(op, name string) (string, error) {
	name = strings.TrimSpace(name)
	if msg := tagNameError(name); msg != "" {
		return "", &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: msg}
	}
	return name, nil
}

// tagNameError keeps the tag wording specific: the branch validation helper
// reports "分支名称", which is wrong in a tag dialog and its service error.
func tagNameError(name string) string {
	return strings.Replace(branchNameError(name), "分支名称", "标签名称", 1)
}

func (s *gitService) RemoteURLs(ctx context.Context, rr RepoInfo) (map[string]string, error) {
	data, err := s.g.read(ctx, rr.Root, "remote -v", maxStructuredOut, "remote", "-v")
	if err != nil {
		return nil, err
	}
	out := make(map[string]string)
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		name, rest, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		url, fetch := strings.CutSuffix(rest, " (fetch)")
		if !fetch || name == "" || url == "" {
			continue
		}
		out[name] = redactRemoteURL(url)
	}
	return out, nil
}

func sensitiveURLKey(key string) bool {
	lower := strings.ToLower(key)
	for _, marker := range []string{"token", "password", "passwd", "secret", "auth", "signature", "credential", "accesskey", "api_key"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func redactRemoteURL(raw string) string {
	clean := strings.TrimSpace(raw)
	// Strip userinfo before url.Parse: an unescaped @ inside a password is
	// still credential material even if it makes the URL non-canonical.
	if scheme := strings.Index(clean, "://"); scheme >= 0 {
		authorityStart := scheme + 3
		authorityEnd := len(clean)
		if rel := strings.IndexAny(clean[authorityStart:], "/?#"); rel >= 0 {
			authorityEnd = authorityStart + rel
		}
		authority := clean[authorityStart:authorityEnd]
		if at := strings.LastIndexByte(authority, '@'); at >= 0 {
			clean = clean[:authorityStart] + authority[at+1:] + clean[authorityEnd:]
		}
	}
	if u, err := url.Parse(clean); err == nil && u.Scheme != "" && u.Host != "" {
		q := u.Query()
		changed := false
		for key := range q {
			if sensitiveURLKey(key) {
				q.Set(key, "***")
				changed = true
			}
		}
		if changed {
			u.RawQuery = q.Encode()
		}
		clean = u.String()
	}
	return redactSecrets(clean)
}

func (s *gitService) FetchWithOptions(ctx context.Context, rr RepoInfo, o FetchOptions) error {
	args := []string{"fetch"}
	if o.AllRemotes {
		args = append(args, "--all")
	}
	if o.Prune {
		args = append(args, "--prune")
	}
	if o.Tags {
		args = append(args, "--tags")
	}
	return s.writes.Do(ctx, "fetch", func(ctx context.Context) error {
		return s.g.networkWrite(ctx, rr.Root, "fetch", args...)
	})
}

func pullArgs(req PullRequest) ([]string, error) {
	remote, err := checkedRemoteArg("pull", req.Remote)
	if err != nil {
		return nil, err
	}
	remoteBranch := strings.TrimSpace(req.RemoteBranch)
	if msg := branchNameError(remoteBranch); msg != "" {
		return nil, &GitError{Kind: ErrGit, Op: "pull", ExitCode: -1, Stderr: "远端分支名称无效：" + msg}
	}
	localBranch := strings.TrimSpace(req.LocalBranch)
	if localBranch != "" {
		if msg := branchNameError(localBranch); msg != "" {
			return nil, &GitError{Kind: ErrGit, Op: "pull", ExitCode: -1, Stderr: "本地分支名称无效：" + msg}
		}
	}
	if req.Rebase && (req.NoFastForward || req.IncludeMessages || !req.CommitMerge) {
		return nil, &GitError{Kind: ErrGit, Op: "pull", ExitCode: -1, Stderr: "用变基代替合并时，不能同时使用快进相关选项或取消提交"}
	}
	if req.IncludeMessages && !req.CommitMerge {
		return nil, &GitError{Kind: ErrGit, Op: "pull", ExitCode: -1, Stderr: "取消立即提交时不能包含被合并提交的信息"}
	}
	args := []string{"pull"}
	if !req.Rebase {
		args = append(args, "--no-edit", "--no-rebase")
	}
	if !req.CommitMerge {
		args = append(args, "--no-commit")
	}
	if req.IncludeMessages {
		args = append(args, "--log")
	}
	if req.NoFastForward {
		args = append(args, "--no-ff")
	}
	if req.Rebase {
		args = append(args, "--rebase")
	}
	args = append(args, remote, remoteBranch)
	return args, nil
}

func (s *gitService) PullWithOptions(ctx context.Context, rr RepoInfo, req PullRequest) error {
	args, err := pullArgs(req)
	if err != nil {
		return err
	}
	return s.writes.Do(ctx, "pull", func(ctx context.Context) error {
		localBranch := strings.TrimSpace(req.LocalBranch)
		if localBranch != "" {
			current, err := s.currentBranchShort(ctx, rr)
			if err != nil {
				return err
			}
			if current != localBranch {
				if err := s.g.localWrite(ctx, rr.Root, "pull", nil, "switch", "--", localBranch); err != nil {
					return err
				}
			}
		}
		return s.g.networkWrite(ctx, rr.Root, "pull", args...)
	})
}

func (s *gitService) currentBranchShort(ctx context.Context, rr RepoInfo) (string, error) {
	raw, err := s.g.read(ctx, rr.Root, "symbolic-ref", 1024, "symbolic-ref", "-q", "--short", "HEAD")
	if err != nil {
		var ge *GitError
		if errors.As(err, &ge) && ge.Kind == ErrGit && ge.ExitCode == 1 {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(string(raw)), nil
}

func pushCommands(req PushRequest) ([][]string, error) {
	remote, err := checkedRemoteArg("push", req.Remote)
	if err != nil {
		return nil, err
	}
	if len(req.Branches) == 0 && !req.AllTags {
		return nil, &GitError{Kind: ErrGit, Op: "push", ExitCode: -1, Stderr: "没有要推送的分支或标签"}
	}
	var out [][]string
	for _, plan := range req.Branches {
		local := strings.TrimSpace(plan.Local)
		if msg := branchNameError(local); msg != "" {
			return nil, &GitError{Kind: ErrGit, Op: "push", ExitCode: -1, Stderr: "本地分支名称无效：" + msg}
		}
		remoteBranch := strings.TrimSpace(plan.RemoteBranch)
		if remoteBranch == "" {
			remoteBranch = local
		}
		if msg := branchNameError(remoteBranch); msg != "" {
			return nil, &GitError{Kind: ErrGit, Op: "push", ExitCode: -1, Stderr: "远程分支名称无效：" + msg}
		}
		args := []string{"push"}
		if plan.Track {
			args = append(args, "-u")
		}
		if plan.Force {
			args = append(args, "--force-with-lease")
		}
		args = append(args, remote, local+":"+remoteBranch)
		out = append(out, args)
	}
	if req.AllTags {
		out = append(out, []string{"push", remote, "--tags"})
	}
	return out, nil
}

func (s *gitService) PushWithOptions(ctx context.Context, rr RepoInfo, req PushRequest) error {
	commands, err := pushCommands(req)
	if err != nil {
		return err
	}
	return s.writes.Do(ctx, "push", func(ctx context.Context) error {
		for _, args := range commands {
			if err := s.g.networkWrite(ctx, rr.Root, "push", args...); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *gitService) CreateBranchEx(ctx context.Context, rr RepoInfo, name, start string, checkout bool) error {
	name, err := checkedBranchName("create-branch", name)
	if err != nil {
		return err
	}
	start = strings.TrimSpace(start)
	if start != "" {
		start, err = checkedRevisionArg("create-branch", start)
		if err != nil {
			return err
		}
	}
	return s.writes.Do(ctx, "create-branch", func(ctx context.Context) error {
		if checkout {
			args := []string{"switch", "-c", name}
			if start != "" {
				args = append(args, start)
			}
			return s.g.localWrite(ctx, rr.Root, "create-branch", nil, args...)
		}
		args := []string{"branch", "--", name}
		if start != "" {
			args = append(args, start)
		}
		return s.g.localWrite(ctx, rr.Root, "create-branch", nil, args...)
	})
}

// RenameBranch renames only the local ref selected by oldName. Keep the
// written names intact so whitespace or NUL cannot address another branch.
func (s *gitService) RenameBranch(ctx context.Context, rr RepoInfo, oldName, newName string) error {
	oldName, err := checkedBranchRenameName(oldName)
	if err != nil {
		return err
	}
	newName, err = checkedBranchRenameName(newName)
	if err != nil {
		return err
	}
	return s.writes.Do(ctx, "rename-branch", func(ctx context.Context) error {
		return s.g.localWrite(ctx, rr.Root, "rename-branch", nil, "branch", "-m", "--", oldName, newName)
	})
}

func checkedBranchRenameName(name string) (string, error) {
	// checkedBranchName trims surrounding whitespace; check the original first
	// so that "main " is an error, not a rename of main.
	if strings.TrimSpace(name) != name {
		return "", &GitError{Kind: ErrGit, Op: "rename-branch", ExitCode: -1, Stderr: "分支名称包含首尾空白"}
	}
	return checkedBranchName("rename-branch", name)
}

func (s *gitService) DeleteRemoteBranch(ctx context.Context, rr RepoInfo, remote, branch string) error {
	remote, err := checkedRemoteArg("delete-remote-branch", remote)
	if err != nil {
		return err
	}
	branch, err = checkedBranchName("delete-remote-branch", branch)
	if err != nil {
		return err
	}
	return s.writes.Do(ctx, "delete-remote-branch", func(ctx context.Context) error {
		return s.g.networkWrite(ctx, rr.Root, "delete-remote-branch", "push", remote, "--delete", branch)
	})
}

func mergeArgs(rev string, o MergeOptions) ([]string, error) {
	rev, err := checkedRevisionArg("merge", rev)
	if err != nil {
		return nil, err
	}
	if o.Rebase {
		if o.NoCommit || o.IncludeMessages || o.NoFastForward || o.RenameThreshold != 0 {
			return nil, &GitError{Kind: ErrGit, Op: "merge", ExitCode: -1, Stderr: "变基模式不能同时使用合并提交、快进或重命名阈值选项"}
		}
		return []string{"rebase", rev}, nil
	}
	if o.NoCommit && o.IncludeMessages {
		return nil, &GitError{Kind: ErrGit, Op: "merge", ExitCode: -1, Stderr: "取消立即提交时不能包含被合并提交的信息"}
	}
	args := []string{"merge"}
	if !o.NoCommit {
		args = append(args, "--no-edit")
	} else {
		args = append(args, "--no-commit")
	}
	if o.IncludeMessages {
		args = append(args, "--log")
	}
	if o.NoFastForward {
		args = append(args, "--no-ff")
	}
	if o.RenameThreshold != 0 {
		if o.RenameThreshold < 1 || o.RenameThreshold > 100 {
			return nil, &GitError{Kind: ErrGit, Op: "merge", ExitCode: -1, Stderr: "重命名检测阈值必须在 1–100 之间"}
		}
		args = append(args, "-X", fmt.Sprintf("find-renames=%d%%", o.RenameThreshold))
	}
	args = append(args, rev)
	return args, nil
}

func (s *gitService) Merge(ctx context.Context, rr RepoInfo, rev string, o MergeOptions) error {
	args, err := mergeArgs(rev, o)
	if err != nil {
		return err
	}
	op := "merge"
	if o.Rebase {
		op = "rebase"
	}
	return s.writes.Do(ctx, op, func(ctx context.Context) error {
		return s.g.localWrite(ctx, rr.Root, op, nil, args...)
	})
}

func (s *gitService) Rebase(ctx context.Context, rr RepoInfo, onto string) error {
	rev, err := checkedRevisionArg("rebase", onto)
	if err != nil {
		return err
	}
	return s.writes.Do(ctx, "rebase", func(ctx context.Context) error {
		return s.g.localWrite(ctx, rr.Root, "rebase", nil, "rebase", rev)
	})
}

func (s *gitService) CherryPick(ctx context.Context, rr RepoInfo, rev string) error {
	rev, err := checkedRevisionArg("cherry-pick", rev)
	if err != nil {
		return err
	}
	return s.writes.Do(ctx, "cherry-pick", func(ctx context.Context) error {
		return s.g.localWrite(ctx, rr.Root, "cherry-pick", nil, "cherry-pick", rev)
	})
}

func (s *gitService) Revert(ctx context.Context, rr RepoInfo, rev string) error {
	rev, err := checkedRevisionArg("revert", rev)
	if err != nil {
		return err
	}
	return s.writes.Do(ctx, "revert", func(ctx context.Context) error {
		return s.g.localWrite(ctx, rr.Root, "revert", nil, "revert", "--no-edit", rev)
	})
}

func (s *gitService) Reset(ctx context.Context, rr RepoInfo, rev, mode string) error {
	rev, err := checkedRevisionArg("reset", rev)
	if err != nil {
		return err
	}
	switch mode {
	case "soft", "mixed", "hard":
	default:
		return &GitError{Kind: ErrGit, Op: "reset", ExitCode: -1, Stderr: "不支持的 reset 模式"}
	}
	return s.writes.Do(ctx, "reset", func(ctx context.Context) error {
		return s.g.localWrite(ctx, rr.Root, "reset", nil, "reset", "--"+mode, rev)
	})
}

func opControlArgs(op, control string) ([]string, error) {
	op = strings.TrimSpace(strings.ToLower(op))
	if control != "continue" && control != "abort" && control != "skip" {
		return nil, &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: "不支持的操作控制"}
	}
	if control == "skip" && op == "merge" {
		return nil, &GitError{Kind: ErrGit, Op: "merge", ExitCode: -1, Stderr: "合并操作不支持跳过"}
	}
	switch op {
	case "merge", "rebase", "cherry-pick", "revert":
		return []string{op, "--" + control}, nil
	default:
		return nil, &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: "未知的进行中操作"}
	}
}

func (s *gitService) opControl(ctx context.Context, rr RepoInfo, op, control string) error {
	args, err := opControlArgs(op, control)
	if err != nil {
		return err
	}
	return s.writes.Do(ctx, op, func(ctx context.Context) error {
		return s.g.localWrite(ctx, rr.Root, op, nil, args...)
	})
}

func (s *gitService) AbortOp(ctx context.Context, rr RepoInfo, op string) error {
	return s.opControl(ctx, rr, op, "abort")
}

func (s *gitService) ContinueOp(ctx context.Context, rr RepoInfo, op string) error {
	return s.opControl(ctx, rr, op, "continue")
}

func (s *gitService) SkipOp(ctx context.Context, rr RepoInfo, op string) error {
	return s.opControl(ctx, rr, op, "skip")
}

func stashArgs(o StashOptions, stagedSupported bool) ([]string, error) {
	if o.AllStash && (o.IncludeUntracked || o.StagedOnly || o.KeepIndex || len(o.Paths) > 0) {
		return nil, &GitError{Kind: ErrGit, Op: "stash", ExitCode: -1, Stderr: "“所有”不能与其他范围选项同时使用"}
	}
	if o.StagedOnly && (o.KeepIndex || o.IncludeUntracked || len(o.Paths) > 0) {
		return nil, &GitError{Kind: ErrGit, Op: "stash", ExitCode: -1, Stderr: "“已暂存文件”不能与保留暂存、未跟踪或选中文件同时使用"}
	}
	if o.KeepIndex && o.IncludeUntracked {
		return nil, &GitError{Kind: ErrGit, Op: "stash", ExitCode: -1, Stderr: "“保留暂存的更改”不能与未跟踪文件同时使用"}
	}
	if o.StagedOnly && !stagedSupported {
		return nil, &GitError{Kind: ErrGit, Op: "stash", ExitCode: -1, Stderr: "当前 Git 版本不支持只贮藏已暂存文件（需要 Git 2.35 或更新版本）"}
	}
	args := []string{"stash", "push"}
	if o.AllStash {
		args = append(args, "--all")
	} else {
		if o.StagedOnly {
			args = append(args, "--staged")
		}
		if o.KeepIndex {
			args = append(args, "--keep-index")
		}
		if o.IncludeUntracked {
			args = append(args, "--include-untracked")
		}
	}
	if o.Message != "" {
		args = append(args, "-m", o.Message)
	}
	if len(o.Paths) > 0 {
		paths, err := cleanGitPaths(o.Paths)
		if err != nil {
			return nil, err
		}
		args = append(args, "--")
		args = append(args, paths...)
	}
	return args, nil
}

func (s *gitService) StashPush(ctx context.Context, rr RepoInfo, o StashOptions) error {
	supported, err := s.g.supportsStashStaged(ctx)
	if err != nil {
		return err
	}
	args, err := stashArgs(o, supported)
	if err != nil {
		return err
	}
	return s.writes.Do(ctx, "stash", func(ctx context.Context) error {
		if len(o.Paths) == 0 && (o.IncludeUntracked || o.AllStash || o.KeepIndex) {
			return s.g.localWriteWithoutLiteralPathspec(ctx, rr.Root, "stash", nil, args...)
		}
		return s.g.localWrite(ctx, rr.Root, "stash", nil, args...)
	})
}

func (s *gitService) StashApply(ctx context.Context, rr RepoInfo, selector string, pop bool) error {
	sel, err := checkedStashSelector("stash", selector)
	if err != nil {
		return err
	}
	action := "apply"
	op := "stash-apply"
	if pop {
		action = "pop"
		op = "stash-pop"
	}
	return s.writes.Do(ctx, "stash", func(ctx context.Context) error {
		err := s.g.localWrite(ctx, rr.Root, op, nil, "stash", action, sel)
		if err == nil {
			return nil
		}
		var ge *GitError
		if !errors.As(err, &ge) || ge.Kind != ErrGit {
			return err
		}
		// Git reports stash-pop conflicts on stdout, while the runner keeps
		// stderr in GitError. Ask the index directly so the UI can show the
		// conflict notice instead of a generic failure; the stash itself is
		// kept by Git until it was applied successfully.
		unmerged, readErr := s.g.read(ctx, rr.Root, "stash-conflict", 4096,
			"diff", "--name-only", "--diff-filter=U", "--")
		if readErr == nil && strings.TrimSpace(string(unmerged)) != "" {
			ge.Kind = ErrConflict
			ge.Stderr = "CONFLICT: " + strings.TrimSpace(string(unmerged))
		}
		return err
	})
}

func (s *gitService) StashDrop(ctx context.Context, rr RepoInfo, selector string) error {
	sel, err := checkedStashSelector("stash", selector)
	if err != nil {
		return err
	}
	return s.writes.Do(ctx, "stash", func(ctx context.Context) error {
		return s.g.localWrite(ctx, rr.Root, "stash", nil, "stash", "drop", sel)
	})
}

func loadStashDetail(ctx context.Context, g *gitRunner, rr RepoInfo, stash Stash) (StashDetail, error) {
	selector, err := checkedStashSelector("stash", stash.Selector)
	if err != nil {
		return StashDetail{}, err
	}
	stash.Selector = selector
	hash := strings.TrimSpace(stash.Hash)
	if hash == "" || (len(hash) != 40 && len(hash) != 64) || !isHex(hash) {
		return StashDetail{}, &GitError{Kind: ErrGit, Op: "stash", ExitCode: -1, Stderr: "贮藏缺少提交哈希"}
	}
	// The hash is immutable, while the selector is ordered by time and can
	// move when another stash is added or dropped.
	baseOut, err := g.read(ctx, rr.Root, "stash", 1024, "rev-parse", "--verify", hash+"^1")
	if err != nil {
		return StashDetail{}, err
	}
	base := strings.TrimSpace(string(baseOut))
	data, err := g.read(ctx, rr.Root, "stash-diff", maxStructuredOut,
		"diff", "--no-ext-diff", "--no-textconv", "--name-status", "-z", "-M", base, hash, "--")
	if err != nil {
		return StashDetail{}, err
	}
	files, err := parseNameStatus(data)
	if err != nil {
		return StashDetail{}, err
	}
	return StashDetail{Stash: stash, Files: files, Base: base}, nil
}

func (s *gitService) CreateTag(ctx context.Context, rr RepoInfo, o TagOptions) error {
	name, err := checkedTagName("tag", o.Name)
	if err != nil {
		return err
	}
	target := strings.TrimSpace(o.Target)
	if target == "" {
		target = "HEAD"
	}
	target, err = checkedRevisionArg("tag", target)
	if err != nil {
		return err
	}
	if o.Lightweight && strings.TrimSpace(o.Message) != "" {
		return &GitError{Kind: ErrGit, Op: "tag", ExitCode: -1, Stderr: "轻量级标签不能带说明"}
	}
	if !o.Lightweight && strings.TrimSpace(o.Message) == "" {
		return &GitError{Kind: ErrGit, Op: "tag", ExitCode: -1, Stderr: "请输入标签说明"}
	}
	pushRemote := strings.TrimSpace(o.PushRemote)
	if pushRemote != "" {
		pushRemote, err = checkedRemoteArg("tag", pushRemote)
		if err != nil {
			return err
		}
	}
	args := []string{"tag"}
	if o.ForceMove {
		args = append(args, "-f")
	}
	if !o.Lightweight {
		args = append(args, "-a", "-m", o.Message)
	}
	args = append(args, name, target)
	return s.writes.Do(ctx, "tag", func(ctx context.Context) error {
		if err := s.g.localWrite(ctx, rr.Root, "tag", nil, args...); err != nil {
			return err
		}
		if pushRemote != "" {
			return s.pushTagRemote(ctx, rr, pushRemote, name, o.ForceMove)
		}
		return nil
	})
}

// PushTag pushes an existing local tag. A force move is never pushed with a
// bare --force: it uses --force-with-lease against the remote tag value read
// immediately before the push, so a concurrent remote update is rejected.
func (s *gitService) PushTag(ctx context.Context, rr RepoInfo, remote, name string, force bool) error {
	remote, err := checkedRemoteArg("tag", remote)
	if err != nil {
		return err
	}
	name, err = checkedTagName("tag", name)
	if err != nil {
		return err
	}
	return s.writes.Do(ctx, "tag", func(ctx context.Context) error {
		return s.pushTagRemote(ctx, rr, remote, name, force)
	})
}

func parseRemoteTagOID(data []byte, ref string) string {
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == ref && isHex(fields[0]) {
			return fields[0]
		}
	}
	return ""
}

func (s *gitService) pushTagRemote(ctx context.Context, rr RepoInfo, remote, name string, force bool) error {
	if !force {
		return s.g.networkWrite(ctx, rr.Root, "tag-push", "push", remote, "refs/tags/"+name)
	}
	ref := "refs/tags/" + name
	out, err := s.g.read(ctx, rr.Root, "tag-push", 64*1024, "ls-remote", "--tags", remote, ref)
	if err != nil {
		return err
	}
	expected := parseRemoteTagOID(out, ref)
	args := []string{"push", "--force-with-lease=" + ref + ":" + expected, remote, ref}
	return s.g.networkWrite(ctx, rr.Root, "tag-push", args...)
}

func (s *gitService) DeleteTag(ctx context.Context, rr RepoInfo, name string) error {
	name, err := checkedTagName("tag", name)
	if err != nil {
		return err
	}
	return s.writes.Do(ctx, "tag", func(ctx context.Context) error {
		return s.g.localWrite(ctx, rr.Root, "tag", nil, "tag", "-d", name)
	})
}

func (s *gitService) DeleteTagRemote(ctx context.Context, rr RepoInfo, remote, name string) error {
	remote, err := checkedRemoteArg("tag", remote)
	if err != nil {
		return err
	}
	name, err = checkedTagName("tag", name)
	if err != nil {
		return err
	}
	return s.writes.Do(ctx, "tag", func(ctx context.Context) error {
		return s.g.networkWrite(ctx, rr.Root, "tag-delete", "push", remote, "--delete", "refs/tags/"+name)
	})
}
