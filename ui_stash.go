package main

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

// stashViewKey ties the stash detail component to the repository generation,
// the selector, and the immutable stash hash. A selector can name another
// stash after a push/drop, so the hash must be part of the key.
func stashViewKey(m Meta, pick string) string {
	for _, st := range m.Stashes {
		if "st:"+st.Selector == pick {
			return pick + "\x00" + st.Hash
		}
	}
	return pick + "\x00"
}

func findStash(m Meta, pick string) (Stash, bool) {
	for _, st := range m.Stashes {
		if "st:"+st.Selector == pick {
			return st, true
		}
	}
	return Stash{}, false
}

func stashDiffRequest(d StashDetail, f FileChange) DiffRequest {
	return DiffRequest{
		Source:          DiffCommit,
		Path:            f.Path,
		OrigPath:        f.OrigPath,
		Hash:            d.Stash.Hash,
		ParentHash:      d.Base,
		ExpectedDeleted: f.Status == 'D',
	}
}

// stashDetailView shows one stash read-only: message, time, file tree and
// a DiffCommit whose Hash/Base come from the loaded detail. It never starts
// a write when the selection changes.
func (a *app) stashDetailView(meta *ui.Async[Meta], key string) {
	pick, _, _ := strings.Cut(key, "\x00")
	m := meta.Peek()
	st, ok := findStash(m, pick)
	t := ui.Untrack(ui.Current().Theme)
	if !ok {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.Align(s.Center),
			s.Justify(s.Center), s.Padding(24)).Children(func() {
			ant.Empty(ant.EmptyDescription("该贮藏已不存在"))
		})
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.Shrink(1), s.Padding(12), s.Gap(6)).
		Children(func() {
			ui.Text("贮藏 "+st.Selector).Style(s.FontSize(18), s.FontWeight(s.Bold), s.TextColor(t.Text))
			if strings.TrimSpace(st.Message) != "" {
				ui.Text(st.Message).Style(s.FontSize(13), s.TextColor(t.Text), s.Width(s.Fill)).Selectable()
			} else {
				ui.Text("（没有贮藏说明）").Style(s.FontSize(13), s.TextColor(t.TextMuted))
			}
			ui.Text("时间："+st.Time.In(time.Local).Format("2006-01-02 15:04")).
				Style(s.FontSize(12), s.TextColor(t.TextMuted))
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text("哈希 "+st.Hash).Style(s.Font("monospace"), s.FontSize(12),
					s.TextColor(t.TextMuted), s.SingleLine(true), s.Grow(1)).TruncateMiddle().Tooltip(st.Hash)
				ant.Button("复制哈希", ant.ButtonText(), ant.Size(ant.Small),
					ant.OnClick(func() { a.copyText(st.Hash) }))
			})
			ui.Text("只读差异：贮藏基线 → 贮藏提交").Style(s.FontSize(12), s.TextColor(t.TextMuted))
			detail := a.newStashDetailAsync(st)
			ui.Errored(func(err error, reset func()) { stashDetailError(a, err, reset) }, func() {
				ui.Loading(stashDetailLoading, func() {
					stashDetailLoaded(a, detail)
				})
			})
		})
}

func stashDetailLoading() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Padding(8), s.Gap(6)).Label("贮藏详情加载中").Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			ant.Spinner()
			ui.Text("正在加载贮藏详情…").Style(s.FontSize(12), s.TextColor(t.TextMuted))
		})
		ant.Skeleton(ant.SkeletonRows(6), ant.SkeletonTitle(false))
	})
}

func stashDetailError(a *app, err error, reset func()) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Padding(24), s.Gap(8)).Children(func() {
		ui.Text("加载贮藏详情失败").Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(t.Text))
		ui.Text(readableError(err)).Style(s.FontSize(12), s.TextColor(t.TextMuted))
		ant.Button("重试", ant.Primary(), ant.OnClick(func() {
			if reset != nil {
				reset()
			}
		}))
	})
}

func stashDetailLoaded(a *app, detail *ui.Async[StashDetail]) {
	ui.Watch(func() historyFileSelection {
		d := detail.Get()
		sel := a.selectedDetFile.Get()
		return historyFileSelection{Selected: sel, Next: historyFileFallback(d.Files, sel)}
	}, func(cur, _ historyFileSelection) {
		if cur.Next != cur.Selected {
			a.selectedDetFile.Set(cur.Next)
		}
	})
	fc := newHistoryFileControls()
	// The stash detail sits in the History workspace but its horizontal file /
	// diff split is independent from the History list's vertical proportion.
	ui.SplitPercent(ui.NewSignal[float32](45), func() {
		a.historyFilesPane(func() []FileChange { return detail.Get().Files }, a.selectedDetFile, fc,
			"该贮藏没有文件变更")
	}, func() {
		ui.DynamicOn(func() string { return a.selectedDetFile.Get() }, func(path string) {
			d := detail.Peek()
			for _, f := range d.Files {
				if f.Path == path {
					diffPane(a, stashDiffRequest(d, f), f.Status)
					return
				}
			}
			diffPane(a, DiffRequest{}, 0)
		})
	}).Style(s.Width(s.Fill), s.Height(s.Fill))
}
