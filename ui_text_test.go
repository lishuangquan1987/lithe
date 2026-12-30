package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestExplainGitErrorAllKinds(t *testing.T) {
	args := []string{"commit", "-m", "msg"}
	base := func(kind ErrorKind, stderr string) *GitError {
		return &GitError{Kind: kind, Op: "commit", Args: args, Stderr: stderr}
	}
	type want struct {
		summary, next, raw string
	}
	cases := []struct {
		name string
		err  error
		want want
	}{
		{"ErrGit", base(ErrGit, "fatal: boom\nand more"), want{"boom", "", "git commit -m msg\nfatal: boom"}},
		{"ErrGitMissing", base(ErrGitMissing, ""), want{"未找到 git 命令", "安装 Git 2.30", "git commit -m msg"}},
		{"ErrGitOld", &GitError{Kind: ErrGitOld, Op: "version", Args: []string{"--version"}, Stderr: "git version 2.29.1", Version: "2.29.1"},
			want{"当前 git 版本为 2.29.1", "2.30", "git --version"}},
		{"ErrNotRepo", base(ErrNotRepo, "fatal: not a git repository"), want{"不是 Git 工作区", "选择包含 .git", "not a git repository"}},
		{"ErrUnsafeRepo", base(ErrUnsafeRepo, "fatal: detected dubious ownership"), want{"dubious ownership", "safe.directory", "dubious ownership"}},
		{"ErrLocked", &GitError{Kind: ErrLocked, Op: "commit", Args: args, Stderr: "Unable to create 'C:/repo/.git/index.lock': File exists", LockPath: "C:/repo/.git/index.lock"},
			want{"另一个 git 进程", "不会自动删除", "index.lock"}},
		{"ErrConflict", base(ErrConflict, "CONFLICT (content)"), want{"冲突", "解决", "CONFLICT"}},
		{"ErrAuth", base(ErrAuth, "fatal: Authentication failed"), want{"认证失败", "SSH", "Authentication failed"}},
		{"ErrNetwork", base(ErrNetwork, "fatal: unable to access"), want{"网络", "网络与远程地址", "unable to access"}},
		{"ErrNonFastForward", base(ErrNonFastForward, "! [rejected] non-fast-forward"), want{"推送被拒绝", "推送对话框", "non-fast-forward"}},
		{"ErrNonFastForwardStaleLease", base(ErrNonFastForward, "! [rejected] main -> main (stale info)\nerror: failed to push some refs"), want{"租约已过期", "获取（Fetch）或拉取（Pull）", "stale info"}},
		{"ErrDirtyOverwrite", base(ErrDirtyOverwrite, "error: Your local changes would be overwritten"), want{"本地改动会被覆盖", "先提交或贮藏", "would be overwritten"}},
		{"ErrBranchUnmerged", base(ErrBranchUnmerged, "error: the branch 'x' is not fully merged"), want{"尚未合并", "reflog", "not fully merged"}},
		{"ErrNothingToDo", base(ErrNothingToDo, "nothing to commit"), want{"没有可提交的改动", "", "nothing to commit"}},
		{"ErrTimeout", base(ErrTimeout, ""), want{"操作超时（120 秒）", "检查网络或稍后重试", "git commit -m msg"}},
		{"wrapped", fmt.Errorf("outer: %w", &GitError{Kind: ErrTimeout, Args: []string{"fetch"}}), want{"操作超时（120 秒）", "检查网络或稍后重试", "git fetch"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var ge *GitError
			if !errors.As(tc.err, &ge) {
				t.Fatalf("test error does not wrap *GitError")
			}
			spec := explainGitError("提交", tc.err, "")
			if spec.Title != "提交失败" {
				t.Fatalf("Title = %q, want 提交失败", spec.Title)
			}
			if !strings.Contains(spec.Summary, tc.want.summary) {
				t.Errorf("Summary = %q, want substring %q", spec.Summary, tc.want.summary)
			}
			if tc.want.next == "" {
				if spec.Next != "" {
					t.Errorf("Next = %q, want empty", spec.Next)
				}
			} else if !strings.Contains(spec.Next, tc.want.next) {
				t.Errorf("Next = %q, want substring %q", spec.Next, tc.want.next)
			}
			if spec.Raw == "" || !strings.Contains(spec.Raw, tc.want.raw) {
				t.Errorf("Raw = %q, want substring %q", spec.Raw, tc.want.raw)
			}
		})
	}
}

func TestExplainGitErrorCanceledAndNil(t *testing.T) {
	if spec := explainGitError("提交", nil, ""); spec != (dialogSpec{}) {
		t.Errorf("nil error spec = %+v, want zero", spec)
	}
	if spec := explainGitError("提交", &GitError{Kind: ErrCanceled, Op: "fetch"}, ""); spec != (dialogSpec{}) {
		t.Errorf("canceled spec = %+v, want zero (no modal)", spec)
	}
	if spec := explainGitError("提交", context.Canceled, ""); spec != (dialogSpec{}) {
		t.Errorf("context.Canceled spec = %+v, want zero", spec)
	}
}

func TestExplainGitErrorPlainError(t *testing.T) {
	spec := explainGitError("拉取", errors.New("connection lost\nsecond line"), "")
	if spec.Title != "拉取失败" || spec.Summary != "connection lost" {
		t.Fatalf("plain error spec = %+v", spec)
	}
	if spec.Raw != "connection lost\nsecond line" {
		t.Errorf("Raw = %q, want the original message", spec.Raw)
	}
	if spec.Next != "" {
		t.Errorf("Next = %q, want empty", spec.Next)
	}
}

func TestExplainGitErrorUnsafeRepoQuotesPath(t *testing.T) {
	path := `C:\repos\my repo`
	spec := explainGitError("打开仓库", &GitError{Kind: ErrUnsafeRepo}, path)
	if !strings.Contains(spec.Next, "git config --global --add safe.directory") {
		t.Fatalf("Next = %q, want the safe.directory suggestion", spec.Next)
	}
	if !strings.Contains(spec.Next, path) {
		t.Errorf("Next = %q, want the quoted path", spec.Next)
	}
	if strings.Contains(spec.Next, "&&") || strings.Contains(spec.Next, "|") {
		t.Errorf("Next = %q, should be a single plain command", spec.Next)
	}
}

func TestExplainGitErrorLockedUsesExtractedPathOnly(t *testing.T) {
	stderr := "fatal: Unable to create '/tmp/x/.git/index.lock': File exists."
	ge := &GitError{Kind: ErrLocked, Op: "commit", Stderr: stderr, LockPath: "/tmp/x/.git/index.lock"}
	spec := explainGitError("提交", ge, "")
	if !strings.Contains(spec.Next, "/tmp/x/.git/index.lock") {
		t.Fatalf("Next = %q, want the structured LockPath", spec.Next)
	}
	if strings.Contains(spec.Next, "rm ") || strings.Contains(spec.Summary, "rm ") {
		t.Fatal("locked suggestion must never tell the user to delete anything")
	}
	noPath := explainGitError("提交", &GitError{Kind: ErrLocked, Op: "commit", Stderr: stderr}, "")
	if !strings.Contains(noPath.Next, "不会自动删除") {
		t.Errorf("locked without LockPath Next = %q", noPath.Next)
	}
}

func TestExplainGitErrorRedactsRaw(t *testing.T) {
	ge := &GitError{
		Kind:   ErrGit,
		Op:     "fetch",
		Args:   []string{"fetch", "https://user:secretpass@example.com/repo.git"},
		Stderr: "Authorization: Bearer abc123\npassword=hunter2\nfatal: boom",
	}
	spec := explainGitError("获取", ge, "")
	for _, secret := range []string{"secretpass", "abc123", "hunter2"} {
		if strings.Contains(spec.Raw, secret) {
			t.Errorf("Raw leaks %q: %q", secret, spec.Raw)
		}
	}
	if !strings.Contains(spec.Raw, "***@example.com") || !strings.Contains(spec.Raw, "password=***") {
		t.Errorf("Raw was not redacted as documented: %q", spec.Raw)
	}
}

func TestExplainGitErrorRawWithoutStderr(t *testing.T) {
	spec := explainGitError("提交", &GitError{Kind: ErrGitMissing, Op: "commit", Args: []string{"commit", "-m", "hello"}}, "")
	if spec.Raw != "git commit -m hello" {
		t.Errorf("Raw = %q, want only the command", spec.Raw)
	}
	if strings.Contains(spec.Raw, "PATH=") || strings.Contains(spec.Raw, "GIT_") {
		t.Errorf("Raw leaks environment: %q", spec.Raw)
	}
}

func TestFormatRelativeTime(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 4, 5, 0, time.Local)
	cases := []struct {
		name string
		t    time.Time
		want string
	}{
		{"future", now.Add(time.Hour), "刚刚"},
		{"now", now, "刚刚"},
		{"59s", now.Add(-59 * time.Second), "刚刚"},
		{"60s", now.Add(-60 * time.Second), "1 分钟前"},
		{"59m59s", now.Add(-(59*time.Minute + 59*time.Second)), "59 分钟前"},
		{"60m", now.Add(-60 * time.Minute), "1 小时前"},
		{"23h59m", now.Add(-(23*time.Hour + 59*time.Minute)), "23 小时前"},
		{"24h", now.Add(-24 * time.Hour), "1 天前"},
		{"29d23h", now.Add(-(29*24*time.Hour + 23*time.Hour)), "29 天前"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatRelativeTime(now, tc.t); got != tc.want {
				t.Fatalf("formatRelativeTime = %q, want %q", got, tc.want)
			}
		})
	}
	old := now.Add(-30 * 24 * time.Hour)
	if got, want := formatRelativeTime(now, old), old.Local().Format("2006-01-02"); got != want {
		t.Fatalf("30-day boundary = %q, want local date %q", got, want)
	}
}

func TestFormatBytes(t *testing.T) {
	cases := []struct {
		n    int64
		want string
	}{
		{0, "0 B"},
		{1023, "1023 B"},
		{1024, "1.0 KB"},
		{1258291, "1.2 MB"},
		{1024 * 1024 * 1024, "1.0 GB"},
		{-5, "0 B"},
	}
	for _, tc := range cases {
		if got := formatBytes(tc.n); got != tc.want {
			t.Errorf("formatBytes(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}

func TestConfirmListLines(t *testing.T) {
	if got := confirmListLines(nil); got != nil {
		t.Errorf("empty list = %#v, want nil", got)
	}
	five := []string{"a", "b", "c", "d", "e"}
	if got := confirmListLines(five); !strings.EqualFold(strings.Join(got, "|"), "a|b|c|d|e") {
		t.Errorf("five = %q", got)
	}
	got := confirmListLines([]string{"a", "b", "c", "d", "e", "f", "g"})
	want := []string{"a", "b", "c", "d", "e", "…以及另外 2 个文件"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("seven = %q, want %q", got, want)
	}
	if len(confirmListLines([]string{"a", "b", "c", "d", "e", "f"})) != 6 {
		t.Error("six-item list should keep five names and one summary")
	}
}

func TestDialogDetailText(t *testing.T) {
	spec := dialogSpec{Summary: "摘要", Next: "下一步", Raw: "git status\nfatal: x"}
	got := dialogDetailText(spec)
	for _, want := range []string{"摘要", "下一步", "git status"} {
		if !strings.Contains(got, want) {
			t.Errorf("detail text %q missing %q", got, want)
		}
	}
	if strings.Index(got, "摘要") > strings.Index(got, "下一步") || strings.Index(got, "下一步") > strings.Index(got, "git status") {
		t.Errorf("detail text order = %q, want Summary, Next, Raw", got)
	}
	if got := dialogDetailText(dialogSpec{Summary: "only"}); got != "only" {
		t.Errorf("empty parts should not add blank lines: %q", got)
	}
}
