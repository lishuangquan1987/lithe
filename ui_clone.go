package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

type CloneRequest struct {
	URL       string
	ParentDir string
	DirName   string
}

func (r CloneRequest) Destination() string {
	return filepath.Join(r.ParentDir, r.DirName)
}

func cloneGitError(op, msg string) error {
	return &GitError{Kind: ErrGit, Op: op, ExitCode: -1, Stderr: msg}
}

func cloneDirNameFromURL(raw string) string {
	s := strings.TrimRight(strings.TrimSpace(raw), "/\\")
	if i := strings.LastIndexAny(s, "/\\:"); i >= 0 {
		s = s[i+1:]
	}
	s = strings.TrimSuffix(s, ".git")
	s = strings.TrimSpace(s)
	if s == "" || s == "." || s == ".." || strings.ContainsAny(s, "/\\") {
		return ""
	}
	return s
}

func cloneDirNameProblem(name string) string {
	if name == "" {
		return "请填写目录名，或使用能推断目录名的来源 URL"
	}
	if name == "." || name == ".." || filepath.Base(name) != name ||
		strings.ContainsAny(name, "/\\") {
		return "目录名不能包含路径分隔符，也不能是 . 或 .."
	}
	if strings.HasPrefix(name, "-") {
		return "目录名不能以 - 开头"
	}
	if strings.ContainsAny(name, "<>:\"|?*") || strings.ContainsAny(name, "\x00\r\n") {
		return "目录名包含无效字符"
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "目录名包含无效字符"
		}
	}
	if strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		return "目录名不能以点或空格结尾"
	}
	return ""
}

// resolveCloneSourceURL makes a relative local clone source absolute against
// the user's original parent directory. That base matters because the clone
// itself runs inside a staging directory. URLs and scp-like remotes keep their
// original form.
func resolveCloneSourceURL(rawURL, parentDir string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" || parentDir == "" || strings.Contains(rawURL, "://") {
		return rawURL
	}
	if filepath.IsAbs(rawURL) {
		return filepath.Clean(rawURL)
	}
	relativeLocal := strings.HasPrefix(rawURL, "./") || strings.HasPrefix(rawURL, ".\\") ||
		strings.HasPrefix(rawURL, "../") || strings.HasPrefix(rawURL, "..\\")
	if !relativeLocal || !filepath.IsAbs(parentDir) {
		return rawURL
	}
	return filepath.Join(parentDir, filepath.FromSlash(rawURL))
}

// cloneInputsReason is the pure, cheap validation used for the enabled state
// of the clone action. Directory existence is checked when the clone starts.
func cloneInputsReason(url, parentDir, dirName string) string {
	url = strings.TrimSpace(url)
	parentDir = strings.TrimSpace(parentDir)
	if msg := remoteURLError(url); msg != "" {
		return "来源 URL 无效：" + msg
	}
	if parentDir == "" {
		return "请选择目标目录"
	}
	if strings.ContainsAny(parentDir, "\x00\r\n") {
		return "目标目录包含无效字符"
	}
	if !filepath.IsAbs(parentDir) {
		return "目标目录必须是绝对路径"
	}
	name := strings.TrimSpace(dirName)
	if name == "" {
		name = cloneDirNameFromURL(url)
	}
	if msg := cloneDirNameProblem(name); msg != "" {
		return msg
	}
	return ""
}

func validateCloneRequest(url, parentDir, dirName string) (CloneRequest, error) {
	url = strings.TrimSpace(url)
	parentDir = strings.TrimSpace(parentDir)
	name := strings.TrimSpace(dirName)
	if name == "" {
		name = cloneDirNameFromURL(url)
	}
	if msg := cloneInputsReason(url, parentDir, dirName); msg != "" {
		return CloneRequest{}, cloneGitError("clone", msg)
	}
	parentDir = filepath.Clean(parentDir)
	info, err := os.Stat(parentDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return CloneRequest{}, cloneGitError("clone", "目标目录不存在："+parentDir)
		}
		return CloneRequest{}, err
	}
	if !info.IsDir() {
		return CloneRequest{}, cloneGitError("clone", "目标路径不是文件夹："+parentDir)
	}
	req := CloneRequest{URL: url, ParentDir: parentDir, DirName: name}
	if _, err := os.Lstat(req.Destination()); err == nil {
		return CloneRequest{}, cloneGitError("clone", "目标目录已存在："+req.Destination())
	} else if !errors.Is(err, os.ErrNotExist) {
		return CloneRequest{}, err
	}
	return req, nil
}

func parseLsRemoteHeads(data []byte) []string {
	var heads []string
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		_, ref, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		branch, ok := strings.CutPrefix(strings.TrimSpace(ref), "refs/heads/")
		if ok && branch != "" {
			heads = append(heads, branch)
		}
	}
	sort.Strings(heads)
	return heads
}

func probeCloneSource(ctx context.Context, g *gitRunner, rawURL string) ([]string, error) {
	out, err := g.run(ctx, gitRequest{
		Dir:         os.TempDir(),
		Op:          "clone-probe",
		Kind:        kindNetwork,
		Args:        []string{"ls-remote", "--heads", rawURL},
		Timeout:     networkTimeout,
		OutputLimit: maxStructuredOut,
	})
	if err != nil {
		return nil, err
	}
	return parseLsRemoteHeads(out.Data), nil
}

// cloneProgressLines splits Git's carriage-return progress records and keeps
// them useful for a single-line status label.
func cloneProgressLines(record string) string {
	text := strings.TrimSpace(record)
	// Strip common ANSI SGR sequences; terminal styling is meaningless in a
	// text binding and would show as literal escape characters.
	for {
		start := strings.Index(text, "\x1b[")
		if start < 0 {
			break
		}
		end := start + 2
		for end < len(text) && (text[end] < '@' || text[end] > '~') {
			end++
		}
		if end < len(text) {
			text = text[:start] + text[end+1:]
		} else {
			break
		}
	}
	return strings.TrimSpace(text)
}

// tailDiagnostic keeps the end of Git's stderr, where fatal diagnostics are
// printed, instead of the first 64 KiB. The visible marker says the beginning
// was dropped so error classification never silently loses the conclusion.
type tailDiagnostic struct {
	buf       []byte
	limit     int
	truncated bool
}

func (b *tailDiagnostic) Write(p []byte) (int, error) {
	if b.limit <= 0 {
		b.limit = maxDiagnostic
	}
	if len(p) >= b.limit {
		if len(b.buf) > 0 || len(p) > b.limit {
			b.truncated = true
		}
		b.buf = append(b.buf[:0], p[len(p)-b.limit:]...)
		return len(p), nil
	}
	if len(b.buf)+len(p) > b.limit {
		keep := b.limit - len(p)
		copy(b.buf, b.buf[len(b.buf)-keep:])
		b.buf = b.buf[:keep]
		b.truncated = true
	}
	b.buf = append(b.buf, p...)
	return len(p), nil
}

func (b *tailDiagnostic) String() string {
	if !b.truncated {
		return string(b.buf)
	}
	return "……（前段输出已截断，仅保留末尾 64 KiB）\n" + string(b.buf)
}

// cloneProgressWriter splits carriage-return progress records as data arrives
// from os/exec's stderr copy goroutine. It keeps only an unfinished record.
type cloneProgressWriter struct {
	buf        []byte
	onProgress func(string)
}

func (w *cloneProgressWriter) Write(p []byte) (int, error) {
	if w.onProgress == nil {
		return len(p), nil
	}
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexAny(w.buf, "\r\n")
		if i < 0 {
			break
		}
		raw := string(w.buf[:i])
		w.buf = append(w.buf[:0], w.buf[i+1:]...)
		w.emit(raw)
	}
	return len(p), nil
}

func (w *cloneProgressWriter) emit(raw string) {
	if w.onProgress == nil {
		return
	}
	line := cloneProgressLines(raw)
	if line == "" {
		return
	}
	runes := []rune(line)
	if len(runes) > 400 {
		line = string(runes[:400]) + "…"
	}
	w.onProgress(line)
}

func (w *cloneProgressWriter) Flush() {
	if len(w.buf) > 0 {
		raw := string(w.buf)
		w.buf = w.buf[:0]
		w.emit(raw)
	}
}

func cloneClassifiedError(stderr string, exit int, ctxErr error) *GitError {
	ge := classifyGitError("clone", stderr, exit, ctxErr)
	if ge.Kind == ErrTimeout {
		ge.Timeout = cloneTimeout
	}
	return ge
}

// runGitClone runs the actual clone through the shared four-slot git process
// semaphore and the network environment, without taking the repository write
// queue. It has its own 600 s clone deadline and returns classified errors.
func runGitClone(ctx context.Context, g *gitRunner, req CloneRequest, onProgress func(string)) error {
	req.URL = resolveCloneSourceURL(req.URL, req.ParentDir)
	select {
	case g.sem <- struct{}{}:
	case <-ctx.Done():
		return classifyGitError("clone", "", -1, ctx.Err())
	}
	defer func() { <-g.sem }()
	runCtx, cancel := context.WithTimeout(ctx, cloneTimeout)
	defer cancel()
	args := []string{"clone", "--progress", "--", req.URL, req.DirName}
	fullArgs := gitCommandArgs(args)
	cmd := exec.CommandContext(runCtx, g.exe, fullArgs...)
	cmd.Dir = req.ParentDir
	cmd.Env = gitEnvMode(kindNetwork, false)
	cmd.Stdout = io.Discard
	progress := &cloneProgressWriter{onProgress: onProgress}
	diag := &tailDiagnostic{limit: maxDiagnostic}
	cmd.Stderr = io.MultiWriter(progress, diag)
	hideGitWindow(cmd)
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return &GitError{Kind: ErrGitMissing, Op: "clone", Args: redactArgs(fullArgs), ExitCode: -1, Stderr: redactSecrets(err.Error())}
		}
		ctxErr := runCtx.Err()
		if ctxErr == nil {
			ctxErr = ctx.Err()
		}
		return cloneClassifiedError(err.Error(), -1, ctxErr)
	}
	runErr := cmd.Wait()
	progress.Flush()
	if runErr == nil {
		return nil
	}
	exitCode := -1
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		exitCode = exitErr.ExitCode()
	}
	ctxErr := runCtx.Err()
	if ctxErr == nil {
		ctxErr = ctx.Err()
	}
	ge := cloneClassifiedError(diag.String(), exitCode, ctxErr)
	ge.Args = redactArgs(fullArgs)
	return ge
}

func cloneRequestFromInputs(url, parentDir, dirName string) CloneRequest {
	url = strings.TrimSpace(url)
	parentDir = strings.TrimSpace(parentDir)
	dirName = strings.TrimSpace(dirName)
	if dirName == "" {
		dirName = cloneDirNameFromURL(url)
	}
	if parentDir != "" {
		parentDir = filepath.Clean(parentDir)
	}
	return CloneRequest{URL: url, ParentDir: parentDir, DirName: dirName}
}

func cloneGitRepository(ctx context.Context, g *gitRunner, req CloneRequest, onProgress func(string)) (RepoInfo, error) {
	req, err := validateCloneRequest(req.URL, req.ParentDir, req.DirName)
	if err != nil {
		return RepoInfo{}, err
	}
	dest := req.Destination()
	req.URL = resolveCloneSourceURL(req.URL, req.ParentDir)
	tempBase, err := os.MkdirTemp(req.ParentDir, ".lithe-clone-")
	if err != nil {
		return RepoInfo{}, err
	}
	defer os.RemoveAll(tempBase)
	tempReq := req
	tempReq.ParentDir = tempBase
	if err := runGitClone(ctx, g, tempReq, onProgress); err != nil {
		// Only the fresh temp directory is ours to remove. A destination that
		// appeared while the clone was running is never touched.
		return RepoInfo{}, err
	}
	staged := filepath.Join(tempBase, req.DirName)
	if _, statErr := os.Lstat(dest); statErr == nil {
		return RepoInfo{}, cloneGitError("clone", "目标目录已存在："+dest)
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return RepoInfo{}, statErr
	}
	if err := os.Rename(staged, dest); err != nil {
		if _, statErr := os.Lstat(dest); statErr == nil {
			return RepoInfo{}, cloneGitError("clone", "目标目录已存在："+dest)
		}
		return RepoInfo{}, fmt.Errorf("无法完成克隆：%w", err)
	}
	rr, err := openRepo(ctx, g, dest)
	if err != nil {
		return RepoInfo{}, err
	}
	return rr, nil
}

// --- clone dialog ------------------------------------------------------------

type cloneDialogState struct {
	open     *ui.Signal[bool]
	rev      *ui.Signal[int]
	url      *ui.Signal[string]
	parent   *ui.Signal[string]
	dirName  *ui.Signal[string]
	progress *ui.Signal[string]
	err      *ui.Signal[string]
	probeSeq *ui.Signal[int]
	probeURL *ui.Signal[string]
}

func newCloneDialogState() *cloneDialogState {
	return &cloneDialogState{
		open: ui.NewSignal(false), rev: ui.NewSignal(0),
		url: ui.NewSignal(""), parent: ui.NewSignal(""), dirName: ui.NewSignal(""),
		progress: ui.NewSignal(""), err: ui.NewSignal(""),
		probeSeq: ui.NewSignal(0), probeURL: ui.NewSignal(""),
	}
}

func openCloneDialog(a *app, _ Meta) {
	st := a.dialogs().clone
	st.url.Set("")
	st.parent.Set("")
	st.dirName.Set("")
	st.progress.Set("")
	st.err.Set("")
	st.probeURL.Set("")
	st.probeSeq.Set(0)
	st.rev.Set(st.rev.Peek() + 1)
	st.open.Set(true)
}

func (a *app) submitClone() {
	st := a.dialogs().clone
	if a.busyCount.Peek() > 0 || a.openBusy.Peek() {
		st.open.Set(true)
		return
	}
	if msg := cloneInputsReason(st.url.Peek(), st.parent.Peek(), st.dirName.Peek()); msg != "" {
		st.err.Set(msg)
		st.open.Set(true)
		return
	}
	req := cloneRequestFromInputs(st.url.Peek(), st.parent.Peek(), st.dirName.Peek())
	st.err.Set("")
	st.progress.Set("")
	st.probeSeq.Set(0)
	st.open.Set(true)
	openRev := st.rev.Peek()
	var cloned RepoInfo
	a.runWriteWithTimeout("clone", "正在克隆仓库…", true, cloneTimeout,
		nil,
		func(writeErr error, sameActivation bool) {
			if !sameActivation {
				if writeErr != nil {
					a.notifyWarning("克隆失败：" + readableError(writeErr))
				} else if cloned.Root != "" {
					a.notifySuccess("克隆完成：" + cloned.Root)
				}
				return
			}
			if writeErr != nil {
				a.reportDialogOpError(st.open, st.err, "克隆仓库", writeErr)
				return
			}
			st.progress.Set("")
			st.open.Set(false)
			a.acceptRepo(cloned)
		},
		func(ctx context.Context) error {
			progress := func(line string) {
				a.post(func() {
					if st.rev.Peek() == openRev {
						st.progress.Set(line)
					}
				})
			}
			rr, err := a.hooks.cloneRepo(ctx, a.runner, req, progress)
			cloned = rr
			return err
		})
}

func (a *app) verifyCloneSource() {
	st := a.dialogs().clone
	st.rev.Peek()
	rawURL := strings.TrimSpace(st.url.Get())
	if msg := remoteURLError(rawURL); msg != "" {
		st.err.Set("来源验证：" + msg)
		st.open.Set(true)
		return
	}
	st.err.Set("")
	st.probeURL.Set(rawURL)
	st.probeSeq.Set(st.probeSeq.Peek() + 1)
	st.open.Set(true)
}

type cloneProbeKey struct {
	Rev, Seq int
	Enabled  bool
	URL      string
}

type cloneProbeResult struct {
	Rev, Seq int
	URL      string
	Heads    []string
	Err      string
	Done     bool
}

func (a *app) newCloneProbeAsync(st *cloneDialogState) *ui.Async[cloneProbeResult] {
	return ui.NewAsync(
		func() cloneProbeKey {
			return cloneProbeKey{Rev: st.rev.Get(), Seq: st.probeSeq.Get(),
				Enabled: st.open.Get() && st.probeSeq.Get() > 0, URL: st.probeURL.Get()}
		},
		func(fctx context.Context, key cloneProbeKey) (cloneProbeResult, error) {
			if !key.Enabled || key.URL == "" {
				return cloneProbeResult{Rev: key.Rev, Seq: key.Seq, URL: key.URL, Done: true}, nil
			}
			heads, err := a.hooks.probeCloneSource(fctx, a.runner, key.URL)
			if err != nil {
				return cloneProbeResult{Rev: key.Rev, Seq: key.Seq, URL: key.URL, Err: readableError(err), Done: true}, nil
			}
			return cloneProbeResult{Rev: key.Rev, Seq: key.Seq, URL: key.URL, Heads: heads, Done: true}, nil
		},
	)
}

func cloneProbeSummary(p cloneProbeResult) string {
	if p.Err != "" {
		return "来源验证失败：" + p.Err
	}
	if len(p.Heads) == 0 {
		return "来源可访问，但未发现分支"
	}
	names := p.Heads
	if len(names) > 5 {
		names = append(append([]string{}, names[:5]...), "…")
	}
	return "来源可访问，发现 " + strconv.Itoa(len(p.Heads)) + " 个分支：" + strings.Join(names, "、")
}

func (a *app) mountCloneDialog() {
	st := a.dialogs().clone
	t := ui.Untrack(ui.Current().Theme)
	probe := a.newCloneProbeAsync(st)
	a.dialogBase(st.open, "克隆仓库", 640, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			urlInput := ui.TextInput(st.url)
			urlInput.Label("来源 URL")
			urlInput.Placeholder("https://…、git@host:path 或本地仓库路径")
			urlInput.OnChange(func() { st.err.Set("") })
			urlInput.OnSubmit(func() { a.submitClone() })
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.End)).Children(func() {
				parent := ui.TextInput(st.parent)
				parent.Label("目标目录")
				parent.Placeholder("选择或输入已存在的文件夹")
				parent.Style(s.Width(s.Fill))
				choose := ant.Button("选择…", ant.OnClick(func() {
					path, ok := a.hooks.chooseDir()
					if ok {
						st.parent.Set(path)
						st.err.Set("")
					}
				}))
				choose.Disabled(func() bool { return a.busyCount.Get() > 0 })
			})
			name := ui.TextInput(st.dirName)
			name.Label("目录名（可选）")
			name.Placeholder("留空则使用来源 URL 的仓库名")
			name.OnChange(func() { st.err.Set("") })
			ui.Text(func() string {
				url := strings.TrimSpace(st.url.Get())
				parent := strings.TrimSpace(st.parent.Get())
				dn := strings.TrimSpace(st.dirName.Get())
				if dn == "" {
					dn = cloneDirNameFromURL(url)
				}
				if parent == "" || dn == "" {
					return ""
				}
				return "将克隆到：" + filepath.Join(parent, dn)
			}).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))

			verify := ant.Button("验证来源", ant.OnClick(func() { a.verifyCloneSource() }))
			verify.Disabled(func() bool { return a.busyCount.Get() > 0 || strings.TrimSpace(st.url.Get()) == "" })
			ui.Text("来源验证是可选的：只运行 git ls-remote --heads 读取可访问的分支，不执行克隆。").
				Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
			ui.Dynamic(func() {
				p := probe.Get()
				seq := st.probeSeq.Get()
				curURL := strings.TrimSpace(st.url.Get())
				if seq == 0 {
					return
				}
				if !p.Done || p.Rev != st.rev.Get() || p.Seq != seq {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ant.Spinner()
						ui.Text("正在验证来源…").Style(s.FontSize(12), s.TextColor(t.TextMuted))
					})
					return
				}
				if p.URL != curURL {
					return
				}
				if p.Err != "" {
					ui.Text(cloneProbeSummary(p)).Style(s.FontSize(12), s.TextColor(t.Danger))
				} else {
					ui.Text(cloneProbeSummary(p)).Style(s.FontSize(12), s.TextColor(t.TextMuted))
				}
			})
			ui.Show(func() bool { return a.busyCount.Get() > 0 }, func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ant.Spinner()
					ui.Text(func() string {
						p := st.progress.Get()
						if p != "" {
							return p
						}
						return a.busyLabel.Get()
					}).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Font("monospace"), s.Width(s.Fill))
				})
			})
			ui.Show(func() bool { return st.err.Get() != "" }, func() {
				ui.Text(st.err).Style(s.FontSize(12), s.TextColor(t.Danger), s.Width(s.Fill))
			})
		})
	}, modalAction{label: "取消", onClick: func() { a.cancelDialogNetwork(st.open) }},
		modalAction{label: "克隆", primary: true, disabled: func() bool {
			return a.busyCount.Get() > 0 || a.openBusy.Get() ||
				cloneInputsReason(st.url.Get(), st.parent.Get(), st.dirName.Get()) != ""
		}, onClick: func() { a.submitClone() }})
}
