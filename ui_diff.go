package main

import (
	"context"
	"fmt"
	"os"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

// changeStatusName is the Chinese label of a change status in docs/data-model.md §3.
func changeStatusName(st ChangeStatus) string {
	switch st {
	case 'A':
		return "新增"
	case 'M':
		return "修改"
	case 'D':
		return "删除"
	case 'R':
		return "重命名"
	case 'C':
		return "复制"
	case 'T':
		return "类型变更"
	case 'U':
		return "冲突"
	case '?':
		return "未跟踪"
	default:
		return string(rune(st))
	}
}

// changeStatusTone maps a status to the semantic token of its data-model tone.
// ui.Theme has no Info field; its Info tone is the accent blue.
func changeStatusTone(t *ui.Theme, st ChangeStatus) s.Color {
	switch st {
	case 'A', '?':
		return t.Success
	case 'M', 'T':
		return t.Warning
	case 'D', 'U':
		return t.Danger
	default:
		return t.Accent
	}
}

func diffLayoutIndex(layout string) int {
	if layout == "unified" {
		return 1
	}
	return 0
}

func diffLayoutName(index int) string {
	if index == 1 {
		return "unified"
	}
	return "split"
}

// setDiffLayout applies a layout choice to the shared signal and persists it
// at once. It runs from event handlers only.
func setDiffLayout(a *app, layout string) {
	if layout != "split" && layout != "unified" {
		return
	}
	if a.diffLayout.Peek() == layout {
		return
	}
	a.diffLayout.Set(layout)
	cfg := a.cfg
	cfg.DiffLayout = layout
	a.saveConfig(cfg)
}

// diffLayoutControl is the 并排/统一 segmented control shared by the working
// copy and history diff panes.
func diffLayoutControl(a *app) ui.Element {
	selected := ui.NewSignal(diffLayoutIndex(a.diffLayout.Peek()))
	ui.Watch(func() string { return a.diffLayout.Get() }, func(layout, _ string) {
		selected.Set(diffLayoutIndex(layout))
	})
	return ant.Segmented(selected, []string{"并排", "统一"}, ant.AriaLabel("差异布局"), ant.OnChange(func() {
		setDiffLayout(a, diffLayoutName(selected.Peek()))
	}))
}

// commitDiffRequest is the DiffRequest of one file in a commit; a root
// commit has no parent and therefore compares against an empty side.
func commitDiffRequest(commit Commit, file FileChange) DiffRequest {
	req := DiffRequest{
		Source:          DiffCommit,
		Path:            file.Path,
		OrigPath:        file.OrigPath,
		Hash:            commit.Hash,
		ExpectedDeleted: file.Status == 'D',
	}
	if len(commit.Parents) > 0 {
		req.ParentHash = commit.Parents[0]
	}
	return req
}

func diffTitle(req DiffRequest) string {
	if req.OrigPath != "" && req.OrigPath != req.Path {
		return req.OrigPath + " → " + req.Path
	}
	return req.Path
}

func formatDiffBytes(n int64) string {
	if n < 0 {
		return ""
	}
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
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

func diffSize(d FileDiff) int64 {
	if d.SizeNew >= 0 {
		return d.SizeNew
	}
	return d.SizeOld
}

// openWorktreeAllowed reports whether the "打开" action applies to a request:
// only the working-tree side of an unstaged/untracked change.
func openWorktreeAllowed(req DiffRequest, d FileDiff) bool {
	return req.Source == DiffUnstaged && !req.ExpectedDeleted && d.Kind != DiffMissing
}

// Packages behind the two local file actions are replaceable in tests.
var (
	openPathFunc   = mygo.Shell.OpenPath
	revealPathFunc = mygo.Shell.RevealItem
)

func (a *app) runWorktreeAction(action, rel string, fn func(string) error) {
	rr := a.repoInfo.Peek()
	go func() {
		full, err := worktreePath(rr.Root, rel)
		if err == nil {
			if _, statErr := os.Lstat(full); statErr != nil {
				err = statErr
			}
		}
		if err == nil {
			err = fn(full)
		}
		if err == nil {
			return
		}
		a.post(func() { a.notifyWarning(action + "失败：" + firstLine(err.Error())) })
	}()
}

func (a *app) openWorktreeFile(rel string) {
	a.runWorktreeAction("打开文件", rel, openPathFunc)
}

func (a *app) revealWorktreeFile(rel string) {
	a.runWorktreeAction("显示文件", rel, revealPathFunc)
}

// diffRenderKey remounts the viewer when the selected file's diff data or the
// layout changes. Diff is a comparable value, so an unchanged refresh keeps
// the mounted DiffView and its scroll position.
type diffRenderKey struct {
	Layout string
	Diff   FileDiff
}

// diffPane is the one read-only diff area for both the working copy and
// history. An empty request Path means no file is selected.
func diffPane(a *app, req DiffRequest, status ChangeStatus) {
	if req.Path == "" {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ant.Empty(ant.EmptyDescription("选择文件查看差异"))
		})
		return
	}
	diff := a.newFileDiffAsync(req)
	var patch *ui.Async[DiffPatch]
	if req.Source == DiffUnstaged || req.Source == DiffStaged {
		patch = a.newDiffPatchAsync(req)
	}
	ui.Errored(func(err error, _ func()) {
		diffErrorView(a, err)
	}, func() {
		ui.Loading(func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(12)).Children(func() {
				ant.Skeleton(ant.SkeletonRows(8), ant.SkeletonTitle(false))
			})
		}, func() {
			ui.DynamicOn(func() diffRenderKey {
				return diffRenderKey{Layout: a.diffLayout.Get(), Diff: diff.Get()}
			}, func(key diffRenderKey) {
				diffLoaded(a, req, status, diff, patch, key)
			})
		})
	})
}

func diffErrorView(a *app, err error) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(
		s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center),
		s.Gap(8), s.Padding(24),
	).Children(func() {
		ui.Text("加载差异失败").Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(t.Text))
		ui.Text(readableError(err)).Style(s.FontSize(13), s.TextColor(t.TextMuted))
		ant.Button("重试", ant.OnClick(a.refreshNow))
	})
}

func diffLoaded(a *app, req DiffRequest, status ChangeStatus, diff *ui.Async[FileDiff], patch *ui.Async[DiffPatch], key diffRenderKey) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1)).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(6, 10), s.Shrink(0),
		).Children(func() {
			title := diffTitle(req)
			ui.Text(title).Style(
				s.Font("monospace"), s.SingleLine(true), s.Grow(1), s.TextColor(t.Text),
			).TruncateMiddle().Tooltip(title)
			ui.Text("·").Style(s.TextColor(t.TextMuted))
			if status != 0 {
				ant.Tag(changeStatusName(status), ant.TagColor(changeStatusTone(t, status)))
			}
			ui.Box().Style(s.Grow(1)).Children(func() {})
			ui.Show(func() bool {
				return ui.IsPending(func() { diff.Get() })
			}, func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(4), s.Shrink(0)).Children(func() {
					ant.Spinner()
					ui.Text("正在刷新…").Style(s.FontSize(12), s.TextColor(t.TextMuted))
				})
			})
			diffLayoutControl(a)
			if req.Source != DiffCommit {
				btn := ant.Button("打开", ant.OnClick(func() { a.openWorktreeFile(req.Path) }))
				btn.Disabled(func() bool { return !openWorktreeAllowed(req, key.Diff) })
			}
		})
		diffBody(a, req, key, patch)
	})
}

func diffBody(a *app, req DiffRequest, key diffRenderKey, patch *ui.Async[DiffPatch]) {
	t := ui.Untrack(ui.Current().Theme)
	d := key.Diff
	switch d.Kind {
	case DiffBinary:
		size := formatDiffBytes(diffSize(d))
		text := "二进制文件不可预览"
		if size != "" {
			text += " · " + size
		}
		diffMessage(t, text)
	case DiffSpecial:
		note := d.Note
		if note == "" {
			note = "特殊条目（不预览）"
		}
		diffMessage(t, note)
	case DiffMissing:
		ui.Column().Style(
			s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center),
			s.Gap(8), s.Padding(24),
		).Children(func() {
			ui.Text("文件不存在或已被删除").Style(s.FontSize(13), s.TextColor(t.TextMuted))
			ant.Button("刷新", ant.OnClick(a.refreshNow))
		})
	case DiffTooLarge:
		ui.Column().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			alert := ant.Alert("文件过大，仅显示前 2 MiB（截断）", ant.AlertType(ant.StatusWarning), ant.AlertShowIcon(true), ant.AlertBanner())
			alert.Style(s.Padding(4, 8), s.Shrink(0))
			if patch != nil {
				a.hunkPatchArea(req, patch)
			}
			diffEditor(req, d, key.Layout)
		})
	default:
		if patch != nil {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1)).Children(func() {
				a.hunkPatchArea(req, patch)
				diffEditor(req, d, key.Layout)
			})
			return
		}
		diffEditor(req, d, key.Layout)
	}
}

func diffMessage(t *ui.Theme, text string) {
	ui.Box().Style(
		s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(24),
	).Children(func() {
		ui.Text(text).Style(s.FontSize(13), s.TextColor(t.TextMuted))
	})
}

func diffEditor(req DiffRequest, d FileDiff, layout string) {
	editor.DiffView(diffStateFor(req, d, layout)).Style(s.Grow(1))
}

// diffStateFor builds the read-only DiffState for an already loaded text
// diff. It is separate from the mount so tests can assert Editable and Layout.
func diffStateFor(req DiffRequest, d FileDiff, layout string) *editor.DiffState {
	oldBuf := editor.NewBuffer(d.Old)
	newBuf := editor.NewBuffer(d.New)
	lang := editor.LanguageFor(req.Path)
	oldBuf.SetLanguage(lang)
	newBuf.SetLanguage(lang)
	state := &editor.DiffState{Old: oldBuf, New: newBuf, Editable: false}
	if layout == "unified" {
		state.Layout = editor.DiffUnified
	} else {
		state.Layout = editor.DiffSplit
	}
	return state
}

// diffPatchKey is the comparable identity of the rendered hunk panel. Digest
// covers every hunk's fingerprint; the unsupported note and the request decide
// the rest, so an unchanged refresh does not remount the panel.
type diffPatchKey struct {
	Request DiffRequest
	Digest  string
	Note    string
}

// hunkPatchArea is the top half of a working-copy text diff. It loads its own
// DiffPatch async so a hunk action always works from a fresh patch, and keeps
// the read-only file diff below it usable while the patch loads.
func (a *app) hunkPatchArea(req DiffRequest, patch *ui.Async[DiffPatch]) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Errored(func(err error, reset func()) {
		ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(4), s.Padding(4, 8)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text("加载可操作的差异块失败").Style(s.FontSize(12), s.TextColor(t.Danger))
				if reset != nil {
					ant.Button("重试", ant.ButtonText(), ant.Size(ant.Small), ant.OnClick(reset))
				}
			})
			ui.Text(readableError(err)).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.SingleLine(true), s.Grow(1))
		})
	}, func() {
		ui.Loading(func() {
			ui.Row().Style(s.Padding(4, 8), s.Align(s.Center), s.Gap(4)).Children(func() {
				ant.Spinner()
				ui.Text("正在加载差异块…").Style(s.FontSize(12), s.TextColor(t.TextMuted))
			})
		}, func() {
			ui.Show(func() bool { return ui.IsPending(func() { patch.Get() }) }, func() {
				ui.Row().Style(s.Padding(2, 8), s.Align(s.Center), s.Gap(4)).Children(func() {
					ant.Spinner()
					ui.Text("正在刷新差异块…").Style(s.FontSize(12), s.TextColor(t.TextMuted))
				})
			})
			ui.DynamicOn(func() diffPatchKey {
				p := patch.Get()
				return diffPatchKey{Request: req, Digest: p.Digest, Note: p.UnsupportedNote}
			}, func(key diffPatchKey) {
				a.hunkPatchPanel(req, patch.Peek())
			})
		})
	})
}

func hunkLineText(line DiffHunkLine) string {
	switch line.Kind {
	case '+', '-':
		return string(line.Kind) + line.Text
	case ' ':
		return " " + line.Text
	case '\\':
		return "\\" + line.Text
	default:
		return line.Text
	}
}

func hunkLineTone(t *ui.Theme, kind byte) s.Color {
	switch kind {
	case '+':
		return t.Success
	case '-':
		return t.Danger
	case '\\':
		return t.TextMuted
	default:
		return t.Text
	}
}

func (a *app) hunkPatchPanel(req DiffRequest, p DiffPatch) {
	t := ui.Untrack(ui.Current().Theme)
	if p.UnsupportedNote != "" {
		ui.Text(p.UnsupportedNote).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Padding(4, 8))
		return
	}
	if len(p.Hunks) == 0 {
		ui.Text("没有可按块操作的差异").Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Padding(4, 8))
		return
	}
	ui.Column().Style(
		s.Width(s.Fill), s.Shrink(0), s.Gap(4), s.Padding(4, 8),
		s.Background(t.Background),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text(fmt.Sprintf("差异块 (%d)", len(p.Hunks))).Style(
				s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(t.Text),
			)
			ui.Box().Style(s.Grow(1)).Children(func() {})
			ui.Text("丢弃此块需要确认，且不可恢复").Style(s.FontSize(11), s.TextColor(t.TextMuted))
		})
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(220)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				for i := range p.Hunks {
					a.hunkBlock(req, p.Hunks[i])
				}
			})
		})
	})
}

func (a *app) hunkBlock(req DiffRequest, h DiffHunk) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(
		s.Width(s.Fill), s.Gap(1), s.Padding(4, 6),
		s.Background(t.Surface), s.Radius(t.Radius),
	).Children(func() {
		ui.Text(h.Header).Style(
			s.Font("monospace"), s.FontSize(12), s.TextColor(t.TextMuted),
			s.SingleLine(true), s.Grow(1),
		).Tooltip(h.Header)
		for _, line := range h.Lines {
			ui.Text(hunkLineText(line)).Style(
				s.Font("monospace"), s.FontSize(12), s.TextColor(hunkLineTone(t, line.Kind)),
				s.Width(s.Fill),
			)
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Padding(2, 0)).Children(func() {
			fp := h.Fingerprint
			switch req.Source {
			case DiffUnstaged:
				stage := ant.Button("暂存此块", ant.ButtonText(), ant.Size(ant.Small), ant.OnClick(func() {
					a.applyHunk(req, fp, HunkStage)
				}))
				stage.Disabled(func() bool { return a.busyCount.Get() > 0 })
				discard := ant.Button("丢弃此块", ant.ButtonText(), ant.Size(ant.Small), ant.Danger(), ant.OnClick(func() {
					a.openHunkDiscard(req, fp, h.Header)
				}))
				discard.Disabled(func() bool { return a.busyCount.Get() > 0 })
			case DiffStaged:
				unstage := ant.Button("取消暂存此块", ant.ButtonText(), ant.Size(ant.Small), ant.OnClick(func() {
					a.applyHunk(req, fp, HunkUnstage)
				}))
				unstage.Disabled(func() bool { return a.busyCount.Get() > 0 })
			}
		})
	})
}

// workcopyApplyHunk is the service call behind a hunk button; tests replace it
// to observe the exact fingerprint and action the write queue received.
var workcopyApplyHunk = func(ctx context.Context, a *app, rr RepoInfo, req DiffRequest, fingerprint string, action HunkAction) error {
	return a.svc.ApplyHunk(ctx, rr, req, fingerprint, action)
}

func hunkWriteText(action HunkAction) (op, label, done string) {
	switch action {
	case HunkStage:
		return "hunk-stage", "暂存差异块中…", "已暂存此块"
	case HunkUnstage:
		return "hunk-unstage", "取消暂存差异块中…", "已取消暂存此块"
	default:
		return "hunk-discard", "丢弃差异块中…", "已丢弃此块"
	}
}

func (a *app) applyHunk(req DiffRequest, fingerprint string, action HunkAction) {
	if a.busyCount.Peek() > 0 {
		return
	}
	rr := a.repoInfo.Peek()
	if req.Repo.Root != "" {
		rr = req.Repo
	}
	op, label, done := hunkWriteText(action)
	workcopyWrite(a, op, label, false, func() {
		a.notifySuccess(done)
	}, func(ctx context.Context) error {
		return workcopyApplyHunk(ctx, a, rr, req, fingerprint, action)
	})
}

// hunkDiscardState is the confirmation modal of "丢弃此块". The dialog lives
// in the shared file area so both File Status and History's uncommitted view
// get it; only the discard action needs confirmation.
type hunkDiscardState struct {
	open        *ui.Signal[bool]
	req         DiffRequest
	fingerprint string
	header      string
}

func newHunkDiscardState() *hunkDiscardState {
	return &hunkDiscardState{open: ui.NewSignal(false)}
}

func (a *app) openHunkDiscard(req DiffRequest, fingerprint, header string) {
	if a.busyCount.Peek() > 0 {
		return
	}
	st := a.hunkDiscard
	st.req, st.fingerprint, st.header = req, fingerprint, header
	st.open.Set(true)
}

func (a *app) acceptHunkDiscard() {
	st := a.hunkDiscard
	if a.busyCount.Peek() > 0 {
		return
	}
	req, fp := st.req, st.fingerprint
	st.open.Set(false)
	st.req, st.fingerprint, st.header = DiffRequest{}, "", ""
	a.applyHunk(req, fp, HunkDiscard)
}

func (a *app) mountHunkDiscardDialog() {
	st := a.hunkDiscard
	if st == nil {
		return
	}
	a.dialogBase(st.open, "丢弃此块", 460, func() {
		t := ui.Untrack(ui.Current().Theme)
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Text("将撤销该块在工作区的改动，且无法恢复；未暂存的其他块保持不变。").Style(
				s.FontSize(13), s.TextColor(t.Text),
			)
			ui.Text(st.header).Style(
				s.Font("monospace"), s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill),
			)
		})
	},
		modalAction{label: "取消", autoFocus: true, onClick: func() { st.open.Set(false) }},
		modalAction{label: "确认丢弃", primary: true, danger: true, onClick: func() { a.acceptHunkDiscard() },
			disabled: func() bool { return a.busyCount.Get() > 0 }},
	)
}
