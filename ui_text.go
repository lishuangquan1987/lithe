package main

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// dialogSpec is the text a dialog shows. The type itself lives in app.go; the
// functions here only produce its strings, never elements.

// explainGitError turns a failed action and its error into the error dialog's
// text. ErrCanceled (and context.Canceled) returns the zero spec: it opens no
// modal. All other errors keep a non-empty Title so the caller can tell that a
// dialog should show.
func explainGitError(action string, err error, repoPath string) dialogSpec {
	if err == nil {
		return dialogSpec{}
	}
	if action == "" {
		action = "操作"
	}
	if errors.Is(err, context.Canceled) {
		return dialogSpec{}
	}

	var ge *GitError
	hasGE := errors.As(err, &ge)
	kind := ErrGit
	if hasGE {
		kind = ge.Kind
	}

	spec := dialogSpec{Title: action + "失败", Raw: rawGitErrorText(ge, err)}
	switch kind {
	case ErrCanceled:
		return dialogSpec{}
	case ErrTimeout:
		timeout := networkTimeout
		if hasGE && ge.Timeout > 0 {
			timeout = ge.Timeout
		} else if hasGE && ge.Op == "clone" {
			timeout = cloneTimeout
		}
		spec.Summary = fmt.Sprintf("操作超时（%d 秒）", int(timeout/time.Second))
		spec.Next = "检查网络或稍后重试"
	case ErrGitMissing:
		spec.Summary = "未找到 git 命令，请安装 Git 2.30 或更新版本，并确认其在 PATH 中"
		spec.Next = "安装 Git 2.30 或更新版本，并确认它在 PATH 中"
	case ErrGitOld:
		if hasGE && ge.Version != "" {
			spec.Summary = "当前 git 版本为 " + ge.Version + "，Lithe 需要 2.30 或更新版本"
		} else {
			spec.Summary = "当前 git 版本过低，Lithe 需要 2.30 或更新版本"
		}
		spec.Next = "升级到 Git 2.30 或更新版本后重试"
	case ErrUnsafeRepo:
		spec.Summary = "Git 拒绝了此仓库，疑似所有者不匹配（dubious ownership）"
		if repoPath != "" {
			spec.Next = "在终端执行以下命令后重试（Lithe 不会自动修改 Git 配置）：\n" +
				"git config --global --add safe.directory " + quoteGitPath(repoPath)
		} else {
			spec.Next = "在终端执行以下命令后重试（Lithe 不会自动修改 Git 配置）：\n" +
				"git config --global --add safe.directory <仓库路径>"
		}
	case ErrLocked:
		spec.Summary = "另一个 git 进程正在操作此仓库"
		if hasGE && ge.LockPath != "" {
			spec.Next = "等待其他操作结束。锁文件：" + ge.LockPath + "；Lithe 不会自动删除它"
		} else {
			spec.Next = "等待其他操作结束；Lithe 不会自动删除锁文件"
		}
	case ErrAuth:
		spec.Summary = "远程仓库认证失败，请检查凭据助手或 SSH 密钥。"
		spec.Next = "检查凭据助手或 SSH 密钥配置"
	case ErrNetwork:
		spec.Summary = "网络连接失败，请检查网络与远程地址。"
		spec.Next = "检查网络与远程地址"
	case ErrNonFastForward:
		spec.Summary = "推送被拒绝：远程有本地没有的提交"
		spec.Next = "先拉取（Pull）并检查远端更新后再推送；确认覆盖时可在推送对话框使用 --force-with-lease（需二次确认）"
		if hasGE && strings.Contains(strings.ToLower(ge.Stderr), "stale info") {
			spec.Summary = "强制推送被拒绝：远端已更新，--force-with-lease 租约已过期"
			spec.Next = "先获取（Fetch）或拉取（Pull）远端最新状态，确认要覆盖的提交后再重新强制推送"
		}
	case ErrDirtyOverwrite:
		spec.Summary = "本地改动会被覆盖"
		spec.Next = "先提交或贮藏改动"
	case ErrBranchUnmerged:
		spec.Summary = "分支尚未合并到当前分支"
		spec.Next = "确认后可强制删除；强制删除后独有的提交只能通过 reflog 找回，且不保证永久保留"
	case ErrNothingToDo:
		spec.Summary = "没有可提交的改动"
	case ErrConflict:
		spec.Summary = "操作产生了未合并的冲突"
		spec.Next = "解决冲突后暂存并提交，或中止当前操作"
	case ErrNotRepo:
		spec.Summary = "所选目录不是 Git 工作区"
		spec.Next = "选择包含 .git 的目录，或先初始化仓库"
	default:
		spec.Summary = firstGitMessage(ge, err)
	}
	return spec
}

// rawGitErrorText builds the raw section: the redacted git command followed by
// its diagnostic, with no environment or user input added. A GitError without
// stderr still shows its command. Non-git errors show their own message.
func rawGitErrorText(ge *GitError, err error) string {
	if ge == nil {
		return err.Error()
	}
	cmd := "git"
	if len(ge.Args) > 0 {
		args := make([]string, len(ge.Args))
		for i, arg := range ge.Args {
			args[i] = redactSecrets(arg)
		}
		cmd += " " + strings.Join(args, " ")
	} else if ge.Op != "" {
		cmd += " " + ge.Op
	}
	stderr := strings.TrimRight(redactSecrets(ge.Stderr), "\r\n")
	if stderr == "" {
		return cmd
	}
	return cmd + "\n" + stderr
}

// firstGitMessage picks the readable first line out of a fallback GitError's
// diagnostic: the first fatal:/error: line, else the first non-empty line.
func firstGitMessage(ge *GitError, err error) string {
	stderr := ""
	if ge != nil {
		stderr = ge.Stderr
	}
	for _, line := range strings.Split(stderr, "\n") {
		trimmed := strings.TrimSpace(strings.TrimRight(line, "\r"))
		if trimmed == "" {
			continue
		}
		lower := strings.ToLower(trimmed)
		if i := strings.Index(lower, "fatal:"); i >= 0 {
			return strings.TrimSpace(trimmed[i+len("fatal:"):])
		}
		if i := strings.Index(lower, "error:"); i >= 0 {
			return strings.TrimSpace(trimmed[i+len("error:"):])
		}
	}
	for _, line := range strings.Split(stderr, "\n") {
		if trimmed := strings.TrimSpace(strings.TrimRight(line, "\r")); trimmed != "" {
			return trimmed
		}
	}
	if msg := firstLine(err.Error()); msg != "" {
		return msg
	}
	return "Git 操作失败"
}

// quoteGitPath quotes a repository path for the copyable safe.directory
// command. On Windows a simple path stays bare and a path that needs quoting
// follows the CommandLineToArgvW rules; on the other platforms POSIX single
// quotes keep the path literal. The command is only a suggestion: Lithe never
// runs it.
func quoteGitPath(p string) string {
	if p == "" {
		return "''"
	}
	if runtime.GOOS == "windows" {
		if !strings.ContainsAny(p, " \t\n\r\"") && !strings.HasSuffix(p, `\`) {
			return p
		}
		var b strings.Builder
		b.WriteByte('"')
		backslashes := 0
		for _, r := range p {
			switch r {
			case '\\':
				backslashes++
				continue
			case '"':
				b.WriteString(strings.Repeat(`\`, backslashes*2+1))
				b.WriteByte('"')
			default:
				if backslashes > 0 {
					b.WriteString(strings.Repeat(`\`, backslashes))
					backslashes = 0
				}
				b.WriteRune(r)
			}
		}
		if backslashes > 0 {
			b.WriteString(strings.Repeat(`\`, backslashes*2))
		}
		b.WriteByte('"')
		return b.String()
	}
	safe := p
	for _, r := range safe {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			strings.ContainsRune("@%+=:,./-_", r)) {
			return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
		}
	}
	return safe
}

// formatRelativeTime is the commit-time column rule of docs/data-model.md §9.
// A negative difference (clock skew) shows as 刚刚.
func formatRelativeTime(now, t time.Time) string {
	d := now.Sub(t)
	if d < 0 || d < time.Minute {
		return "刚刚"
	}
	if d < time.Hour {
		return strconv.Itoa(int(d/time.Minute)) + " 分钟前"
	}
	if d < 24*time.Hour {
		return strconv.Itoa(int(d/time.Hour)) + " 小时前"
	}
	if d < 30*24*time.Hour {
		return strconv.Itoa(int(d/(24*time.Hour))) + " 天前"
	}
	return t.Local().Format("2006-01-02")
}

// formatBytes is the 1024-based size text of docs/data-model.md §9: bytes with
// no decimal, every larger unit with one decimal.
func formatBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	if n < 1024 {
		return strconv.FormatInt(n, 10) + " B"
	}
	units := []string{"KB", "MB", "GB", "TB", "PB", "EB"}
	v := float64(n)
	unit := "B"
	for _, u := range units {
		v /= 1024
		unit = u
		if v < 1024 {
			break
		}
	}
	return fmt.Sprintf("%.1f %s", v, unit)
}

const confirmListMax = 5

// confirmListLines is the path list of a destructive confirmation: at most
// five paths and, past that, "…以及另外 N 个文件".
func confirmListLines(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	if len(paths) <= confirmListMax {
		return append([]string(nil), paths...)
	}
	lines := append([]string(nil), paths[:confirmListMax]...)
	return append(lines, fmt.Sprintf("…以及另外 %d 个文件", len(paths)-confirmListMax))
}

// dialogDetailText is what "复制详情" puts on the clipboard: the readable
// summary, the next step and the raw command/output, separated by newlines.
func dialogDetailText(spec dialogSpec) string {
	parts := make([]string, 0, 3)
	for _, part := range []string{spec.Summary, spec.Next, spec.Raw} {
		if strings.TrimSpace(part) != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "\n")
}
