package main

import (
	"context"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

// --- remote service validation/actions -------------------------------------

func remoteNameError(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "请输入远端名称"
	}
	if strings.HasPrefix(name, "-") {
		return "远端名称不能以 - 开头"
	}
	for _, r := range name {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "远端名称包含无效字符"
		}
		switch r {
		case '~', '^', ':', '?', '*', '[', '\\':
			return "远端名称包含无效字符"
		}
	}
	if strings.Contains(name, "..") || strings.Contains(name, "@{") || name == "@" ||
		strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") ||
		strings.Contains(name, "//") || strings.HasSuffix(name, ".") ||
		strings.HasSuffix(name, ".lock") {
		return "远端名称包含无效字符"
	}
	return ""
}

func checkedRemoteName(op, name string) (string, error) {
	name = strings.TrimSpace(name)
	if msg := remoteNameError(name); msg != "" {
		return "", &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: msg}
	}
	return name, nil
}

// remoteURLError validates the URLs a user can enter for a remote. Git also
// accepts local repository paths, so an absolute path is legitimate input; an
// arbitrary bare word is not a supported clone URL.
func remoteURLError(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "请输入远端 URL"
	}
	if strings.ContainsAny(raw, "\x00\r\n") || strings.ContainsAny(raw, " \t") || strings.HasPrefix(raw, "-") {
		return "远端 URL 包含无效字符"
	}
	if i := strings.Index(raw, "://"); i > 0 {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme == "" {
			return "请输入有效的远端 URL"
		}
		switch strings.ToLower(u.Scheme) {
		case "file":
			if u.Path == "" {
				return "请输入有效的远端 URL"
			}
		case "http", "https", "ssh", "git", "ftp", "ftps":
			if u.Host == "" {
				return "请输入有效的远端 URL"
			}
		default:
			return "不支持的远端 URL 协议：" + u.Scheme
		}
		return ""
	}
	if colon := strings.IndexByte(raw, ':'); colon > 1 && !strings.ContainsAny(raw[:colon], "/\\") {
		prefix, rest := raw[:colon], raw[colon+1:]
		if strings.Contains(prefix, "@") || strings.ContainsAny(rest, "/\\") {
			if rest != "" {
				return ""
			}
		}
		return "不支持的远端 URL 协议：" + prefix
	}
	if filepath.IsAbs(raw) || filepath.VolumeName(raw) != "" ||
		isWindowsDrivePath(raw) ||
		strings.HasPrefix(raw, "./") || strings.HasPrefix(raw, ".\\") ||
		strings.HasPrefix(raw, "../") || strings.HasPrefix(raw, "..\\") {
		return ""
	}
	return "请输入有效的远端 URL（例如 https://…、git@host:path 或本地仓库路径）"
}

// isWindowsDrivePath recognizes C:\repo and C:/repo even when the app runs
// on a Unix-like system, so a remote URL's validation does not depend on the
// host OS. Git itself will still decide whether the path exists.
func isWindowsDrivePath(raw string) bool {
	if len(raw) < 3 || raw[1] != ':' || (raw[2] != '\\' && raw[2] != '/') {
		return false
	}
	return (raw[0] >= 'A' && raw[0] <= 'Z') || (raw[0] >= 'a' && raw[0] <= 'z')
}

func checkedRemoteURL(op, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if msg := remoteURLError(raw); msg != "" {
		return "", &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: msg}
	}
	return raw, nil
}

func (s *gitService) AddRemote(ctx context.Context, rr RepoInfo, name, rawURL string) error {
	name, err := checkedRemoteName("remote-add", name)
	if err != nil {
		return err
	}
	rawURL, err = checkedRemoteURL("remote-add", rawURL)
	if err != nil {
		return err
	}
	return s.writes.Do(ctx, "remote-add", func(ctx context.Context) error {
		return s.g.localWrite(ctx, rr.Root, "remote-add", nil, "remote", "add", name, rawURL)
	})
}

func (s *gitService) RemoveRemote(ctx context.Context, rr RepoInfo, name string) error {
	name, err := checkedRemoteName("remote-remove", name)
	if err != nil {
		return err
	}
	return s.writes.Do(ctx, "remote-remove", func(ctx context.Context) error {
		return s.g.localWrite(ctx, rr.Root, "remote-remove", nil, "remote", "remove", name)
	})
}

// --- remote management dialog ----------------------------------------------

type remoteManagerState struct {
	open *ui.Signal[bool]
	name *ui.Signal[string]
	url  *ui.Signal[string]
	err  *ui.Signal[string]
	rev  *ui.Signal[int]

	meta Meta
	rr   RepoInfo
}

func newRemoteManagerState() *remoteManagerState {
	return &remoteManagerState{
		open: ui.NewSignal(false),
		name: ui.NewSignal(""),
		url:  ui.NewSignal(""),
		err:  ui.NewSignal(""),
		rev:  ui.NewSignal(0),
	}
}

func remoteManagerAddReason(name, rawURL string, m Meta) string {
	name = strings.TrimSpace(name)
	rawURL = strings.TrimSpace(rawURL)
	if msg := remoteNameError(name); msg != "" {
		return msg
	}
	for _, existing := range m.Remotes {
		if existing == name {
			return "远端已存在：" + name
		}
	}
	if msg := remoteURLError(rawURL); msg != "" {
		return msg
	}
	return ""
}

func (a *app) openRemoteManager(m Meta) {
	st := a.dialogs().remote
	rr := m.Repo
	if rr.Root == "" {
		rr = a.repoInfo.Peek()
	}
	st.meta, st.rr = m, rr
	st.name.Set("")
	st.url.Set("")
	st.err.Set("")
	st.rev.Set(st.rev.Peek() + 1)
	st.open.Set(true)
}

func openRemoteManager(a *app, m Meta) { a.openRemoteManager(m) }

func (a *app) submitAddRemote() {
	st := a.dialogs().remote
	if a.busyCount.Peek() > 0 {
		st.open.Set(true)
		return
	}
	name := strings.TrimSpace(st.name.Peek())
	rawURL := strings.TrimSpace(st.url.Peek())
	if reason := remoteManagerAddReason(name, rawURL, st.meta); reason != "" {
		st.err.Set(reason)
		st.open.Set(true)
		return
	}
	st.err.Set("")
	st.open.Set(true)
	rr := st.rr
	a.runWriteResult("remote-add", "正在添加远端…", false, func(err error, sameActivation bool) {
		if !sameActivation {
			a.notifyStaleWrite("remote-add", rr.Root, err)
			return
		}
		if err != nil {
			a.reportDialogOpError(st.open, st.err, "添加远端", err)
			return
		}
		st.name.Set("")
		st.url.Set("")
		st.meta.Remotes = append(append([]string(nil), st.meta.Remotes...), name)
		sort.Strings(st.meta.Remotes)
		st.rev.Set(st.rev.Peek() + 1)
		a.notifySuccess("已添加远端 " + name)
	}, func(ctx context.Context) error {
		return a.hooks.addRemote(ctx, a.svc, rr, name, rawURL)
	})
}

func (a *app) submitRemoveRemote(name string) {
	st := a.dialogs().remote
	if a.busyCount.Peek() > 0 {
		st.open.Set(true)
		return
	}
	if strings.TrimSpace(name) == "" {
		return
	}
	st.err.Set("")
	st.open.Set(true)
	rr := st.rr
	a.runWriteResult("remote-remove", "正在移除远端…", false, func(err error, sameActivation bool) {
		if !sameActivation {
			a.notifyStaleWrite("remote-remove", rr.Root, err)
			return
		}
		if err != nil {
			a.reportDialogOpError(st.open, st.err, "移除远端", err)
			return
		}
		kept := make([]string, 0, len(st.meta.Remotes))
		for _, r := range st.meta.Remotes {
			if r != name {
				kept = append(kept, r)
			}
		}
		st.meta.Remotes = kept
		st.rev.Set(st.rev.Peek() + 1)
		a.notifySuccess("已移除远端 " + name)
	}, func(ctx context.Context) error {
		return a.hooks.removeRemote(ctx, a.svc, rr, name)
	})
}

type remoteManagerKey struct {
	RepoGen, Rev int
	Enabled      bool
	Root         string
}

func (a *app) newRemoteManagerURLsAsync(st *remoteManagerState) *ui.Async[map[string]string] {
	return ui.NewAsync(
		func() remoteManagerKey {
			return remoteManagerKey{RepoGen: a.repoGen.Get(), Rev: st.rev.Get(),
				Enabled: st.open.Get() && st.rr.Root != "", Root: st.rr.Root}
		},
		func(fctx context.Context, key remoteManagerKey) (map[string]string, error) {
			if !key.Enabled || key.Root == "" {
				return map[string]string{}, nil
			}
			return a.hooks.remoteURLs(fctx, a.runner, RepoInfo{Root: key.Root, Name: filepath.Base(key.Root)})
		},
	)
}

func (a *app) mountRemoteManager() {
	st := a.dialogs().remote
	t := ui.Untrack(ui.Current().Theme)
	urls := a.newRemoteManagerURLsAsync(st)
	namesOf := func(m map[string]string) []string {
		names := make([]string, 0, len(m))
		for name := range m {
			names = append(names, name)
		}
		sort.Strings(names)
		return names
	}
	addReason := func() string {
		if st.err.Get() != "" {
			return st.err.Get()
		}
		return remoteManagerAddReason(st.name.Get(), st.url.Get(), st.meta)
	}
	addBlocked := func() bool {
		return a.busyCount.Get() > 0 || remoteManagerAddReason(st.name.Get(), st.url.Get(), st.meta) != ""
	}
	errorView := func(err error, reset func()) {
		ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			ui.Text("读取远端失败").Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(t.Text))
			ui.Text(readableError(err)).Style(s.FontSize(12), s.TextColor(t.TextMuted))
			ant.Button("重试", ant.Primary(), ant.OnClick(func() {
				if reset != nil {
					reset()
				}
			}))
		})
	}
	a.dialogBase(st.open, "远端", 660, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Text("远端仓库").Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(t.Text))
			ui.Errored(errorView, func() {
				ui.Loading(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ant.Spinner()
						ui.Text("正在读取远端…").Style(s.FontSize(12), s.TextColor(t.TextMuted))
					})
				}, func() {
					ui.Dynamic(func() {
						urls := urls.Get()
						names := namesOf(urls)
						if len(names) == 0 {
							ant.Empty(ant.EmptyDescription("没有配置远程仓库"))
							return
						}
						ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Padding(2, 0)).Children(func() {
								ui.Text("名称").Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(150))
								ui.Text("URL").Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Grow(1))
								ui.Box().Style(s.Width(80), s.Shrink(0)).Children(func() {})
							})
							for _, name := range names {
								name := name
								ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Padding(3, 0)).Children(func() {
									ui.Text(name).Style(s.Font("monospace"), s.FontSize(12), s.TextColor(t.Text),
										s.Width(150), s.SingleLine(true)).Tooltip(name)
									ui.Text(func() string { return redactRemoteURL(urls[name]) }).
										Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Grow(1), s.SingleLine(true)).
										Tooltip(redactRemoteURL(urls[name]))
									btn := ant.Button("移除", ant.Danger(), ant.AriaLabel("删除远端 "+name), ant.OnClick(func() {
										a.submitRemoveRemote(name)
									}))
									btn.Disabled(func() bool { return a.busyCount.Get() > 0 })
								})
							}
						})
					})
				})
			})
			ant.Button("刷新", ant.ButtonText(), ant.OnClick(func() {
				st.rev.Set(st.rev.Peek() + 1)
			}))
			ui.Text("添加远端").Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(t.Text))
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				name := ui.TextInput(st.name)
				name.Label("远端名称")
				name.Placeholder("例如 origin")
				name.Style(s.Width(180))
				urlInput := ui.TextInput(st.url)
				urlInput.Label("远端 URL")
				urlInput.Placeholder("https://… 或 git@host:path")
				urlInput.Style(s.Width(s.Fill))
				urlInput.OnSubmit(func() { a.submitAddRemote() })
			})
			ui.Text("运行真实 git remote add/remove。移除远端不会删除任何本地分支或已获取的远程跟踪引用之外的本地工作。").
				Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
			ui.Show(func() bool { return addReason() != "" }, func() {
				ui.Text(addReason).Style(s.FontSize(12), s.TextColor(t.Danger))
			})
			ui.Text("URL 展示会隐藏凭据；远端地址通过 Git 的真实校验，失败显示在内联原因中。").
				Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
		})
	}, modalAction{label: "关闭", onClick: func() { st.open.Set(false) }},
		modalAction{label: "添加远端", primary: true, onClick: func() { a.submitAddRemote() },
			disabled: addBlocked})
}
