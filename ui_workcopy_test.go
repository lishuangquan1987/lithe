package main

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func wcTestMeta() Meta {
	rr := fakeRepo("/repo/wc")
	return Meta{
		Repo:   rr,
		Branch: BranchInfo{Name: "main", ShortOID: "abc1234", OID: "abc1234", HasHead: true, Upstream: "origin/main"},
		Changes: []Change{
			{Group: GroupStaged, Status: 'A', Path: "new.go", Key: "s\x00new.go"},
			{Group: GroupUnstaged, Status: 'M', Path: "main.go", Key: "u\x00main.go"},
			{Group: GroupUnstaged, Status: '?', Path: "notes.txt", Key: "u\x00notes.txt"},
		},
	}
}

func TestWorkRows(t *testing.T) {
	changes := []Change{
		{Group: GroupUnstaged, Status: 'M', Path: "z.go", Key: "u\x00z.go"},
		{Group: GroupStaged, Status: 'M', Path: "b.go", Key: "s\x00b.go"},
		{Group: GroupUnstaged, Status: '?', Path: "a.txt", Key: "u\x00a.txt"},
		{Group: GroupStaged, Status: 'A', Path: "a.go", Key: "s\x00a.go"},
		{Group: GroupUnstaged, Status: 'M', Path: "a.go", Key: "u\x00a.go"},
	}
	rows := buildWorkRows(changes)
	wantKeys := []string{
		"h:staged", "s\x00a.go", "s\x00b.go",
		"h:unstaged", "u\x00a.go", "u\x00a.txt", "u\x00z.go",
	}
	if len(rows) != len(wantKeys) {
		t.Fatalf("rows = %d, want %d: %+v", len(rows), len(wantKeys), rows)
	}
	for i, want := range wantKeys {
		if rows[i].Key != want {
			t.Fatalf("row %d key = %q, want %q", i, rows[i].Key, want)
		}
	}
	if rows[0].Kind != workHeading || rows[0].Title != "已暂存" || rows[0].Count != 2 {
		t.Fatalf("staged heading = %+v", rows[0])
	}
	if rows[3].Kind != workHeading || rows[3].Title != "未暂存" || rows[3].Count != 3 {
		t.Fatalf("unstaged heading = %+v", rows[3])
	}
	if rows[1].Kind != workFile || rows[1].Title != "a.go" {
		t.Fatalf("staged row = %+v", rows[1])
	}

	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.Key] {
			t.Fatalf("duplicate row key %q", r.Key)
		}
		seen[r.Key] = true
	}
	// A partially staged path has two file rows with distinct keys.
	if rows[1].Change.Group != GroupStaged || rows[4].Change.Group != GroupUnstaged {
		t.Fatalf("partially staged rows = %+v / %+v", rows[1], rows[4])
	}
	if rows[1].Key == rows[4].Key {
		t.Fatal("partially staged path shares a key")
	}

	// Empty groups contribute no heading.
	if got := buildWorkRows(nil); len(got) != 0 {
		t.Fatalf("empty changes rows = %+v", got)
	}
	onlyStaged := buildWorkRows([]Change{{Group: GroupStaged, Status: 'A', Path: "a", Key: "s\x00a"}})
	if len(onlyStaged) != 2 || onlyStaged[0].Key != "h:staged" {
		t.Fatalf("only staged rows = %+v", onlyStaged)
	}
	for _, r := range onlyStaged {
		if r.Key == "h:unstaged" {
			t.Fatal("empty unstaged heading rendered")
		}
	}

	// A rename is displayed with its old path.
	renamed := buildWorkRows([]Change{{Group: GroupUnstaged, Status: 'R', Path: "new name", OrigPath: "old name", Key: "u\x00new name"}})
	if len(renamed) != 2 || renamed[1].Title != "old name → new name" {
		t.Fatalf("rename row = %+v", renamed)
	}
}

func TestChangeByKey(t *testing.T) {
	changes := wcTestMeta().Changes
	c, ok := changeByKey(changes, "u\x00main.go")
	if !ok || c.Path != "main.go" || c.Status != 'M' {
		t.Fatalf("changeByKey = %+v %v", c, ok)
	}
	if _, ok := changeByKey(changes, "h:staged"); ok {
		t.Fatal("a heading key resolved to a change")
	}
	if _, ok := changeByKey(changes, "gone"); ok {
		t.Fatal("a missing key resolved")
	}
}

func TestCanCommit(t *testing.T) {
	cases := []struct {
		name             string
		hasHead, amend   bool
		staged, unstaged int
		message          string
		busy             bool
		want             bool
	}{
		{"staged message", true, false, 1, 2, "feat", false, true},
		{"empty message", true, false, 1, 0, "", false, false},
		{"blank message", true, false, 1, 0, " \t\n", false, false},
		{"nothing staged", true, false, 0, 3, "feat", false, false},
		{"amend with head", true, true, 0, 0, "feat", false, true},
		{"amend unborn", false, true, 3, 0, "feat", false, false},
		{"busy", true, false, 1, 0, "feat", true, false},
		{"unstaged only does not help", true, false, 0, 1, "feat", false, false},
		{"amend with staged", true, true, 1, 0, "feat", false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := canCommit(tc.hasHead, tc.amend, tc.staged, tc.unstaged, tc.message, tc.busy); got != tc.want {
				t.Fatalf("canCommit = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestWCDiffRequest(t *testing.T) {
	rr := RepoInfo{Root: "/repo", GitDir: "/repo/.git", CommonDir: "/repo/.git"}
	head := BranchInfo{HasHead: true}

	c := Change{Group: GroupUnstaged, Status: 'M', Path: "src/main.go", OrigPath: "src/old.go", Key: "u\x00src/main.go"}
	req, ok := wcDiffRequest(rr, c, head)
	if !ok || req.Source != DiffUnstaged || req.Repo != rr || req.Path != "src/main.go" ||
		req.OrigPath != "src/old.go" || req.Untracked || req.ExpectedDeleted || req.Hash != "" || req.ParentHash != "" {
		t.Fatalf("unstaged request = %+v ok=%v", req, ok)
	}

	c = Change{Group: GroupStaged, Status: 'M', Path: "src/main.go", OrigPath: "src/old.go", Key: "s\x00src/main.go"}
	req, ok = wcDiffRequest(rr, c, head)
	if !ok || req.Source != DiffStaged || req.Path != "src/main.go" || req.OrigPath != "src/old.go" || req.Untracked {
		t.Fatalf("staged request = %+v ok=%v", req, ok)
	}

	c = Change{Group: GroupUnstaged, Status: '?', Path: "notes.txt", Key: "u\x00notes.txt"}
	req, ok = wcDiffRequest(rr, c, head)
	if !ok || req.Source != DiffUnstaged || !req.Untracked || req.ExpectedDeleted {
		t.Fatalf("untracked request = %+v ok=%v", req, ok)
	}

	for _, group := range []ChangeGroup{GroupUnstaged, GroupStaged} {
		c = Change{Group: group, Status: 'D', Path: "gone.go", Key: string(rune('a'+group)) + "\x00gone.go"}
		req, ok = wcDiffRequest(rr, c, head)
		if !ok || !req.ExpectedDeleted {
			t.Fatalf("deleted %v request = %+v ok=%v", group, req, ok)
		}
	}

	if _, ok := wcDiffRequest(RepoInfo{}, c, head); ok {
		t.Fatal("request without a repository accepted")
	}
	if _, ok := wcDiffRequest(rr, Change{Group: GroupUnstaged, Status: 'M'}, head); ok {
		t.Fatal("request without a path accepted")
	}
}

func TestCommitDiffRequest(t *testing.T) {
	file := FileChange{Status: 'R', Path: "new.go", OrigPath: "old.go"}
	root := Commit{Hash: "root", Parents: nil}
	req := commitDiffRequest(root, file)
	if req.Source != DiffCommit || req.Hash != "root" || req.ParentHash != "" ||
		req.Path != "new.go" || req.OrigPath != "old.go" {
		t.Fatalf("root commit request = %+v", req)
	}
	merge := Commit{Hash: "m", Parents: []string{"p1", "p2"}}
	req = commitDiffRequest(merge, file)
	if req.ParentHash != "p1" {
		t.Fatalf("merge parent = %q, want first parent", req.ParentHash)
	}
	deleted := commitDiffRequest(merge, FileChange{Status: 'D', Path: "gone.go"})
	if !deleted.ExpectedDeleted {
		t.Fatal("a deleted commit file did not mark ExpectedDeleted")
	}
}

func TestAmend(t *testing.T) {
	head := "feat: subject\n\nbody line"
	if got, base := applyAmendCheck(false, true, "", head); got != head || base != head {
		t.Fatalf("check empty = %q %q", got, base)
	}
	if got, base := applyAmendCheck(false, true, " \n ", head); got != head || base != head {
		t.Fatalf("check whitespace = %q %q", got, base)
	}
	if got, base := applyAmendCheck(true, true, head, head); got != head || base != head {
		t.Fatalf("check equal = %q %q", got, base)
	}
	if got, base := applyAmendCheck(false, true, "my text", head); got != "my text" || base != head {
		t.Fatalf("check user text = %q %q", got, base)
	}
	if got, base := applyAmendCheck(true, false, head, head); got != "" || base != "" {
		t.Fatalf("uncheck equal = %q %q", got, base)
	}
	if got, base := applyAmendCheck(true, false, "my text", head); got != "my text" || base != "" {
		t.Fatalf("uncheck user text = %q %q", got, base)
	}
	if got, base := applyAmendCheck(false, false, head, head); got != head || base != "" {
		t.Fatalf("staying unchecked = %q %q", got, base)
	}
}

func TestWorkMenuItems(t *testing.T) {
	modified := Change{Group: GroupUnstaged, Status: 'M', Path: "main.go", Key: "u\x00main.go"}
	untracked := Change{Group: GroupUnstaged, Status: '?', Path: "notes.txt", Key: "u\x00notes.txt"}
	staged := Change{Group: GroupStaged, Status: 'A', Path: "new.go", Key: "s\x00new.go"}

	items := workMenuItemList(modified, false, true)
	if len(items) != 3 || items[0].ID != wcMenuDiscard || items[0].Label != "丢弃改动…" ||
		items[1].ID != wcMenuReveal || items[2].ID != wcMenuCopyPath {
		t.Fatalf("modified menu = %+v", items)
	}
	if items := workMenuItemList(untracked, false, true); items[0].ID != wcMenuDelete || items[0].Label != "删除文件…" {
		t.Fatalf("untracked menu = %+v", items)
	}
	if items := workMenuItemList(untracked, false, workFilePresent(untracked)); items[1].Disabled {
		t.Fatalf("untracked reveal should be available: %+v", items[1])
	}
	items = workMenuItemList(staged, false, workFilePresent(staged))
	if len(items) != 3 || items[0].Label != "取消暂存" {
		t.Fatalf("staged menu = %+v", items)
	}
	for i, it := range items {
		if i == 0 && it.Disabled {
			t.Fatalf("unstage disabled while idle: %+v", it)
		}
		if i == 1 && it.Disabled {
			t.Fatalf("staged reveal should be available for an existing non-deleted path: %+v", it)
		}
		if i == 2 && it.Disabled {
			t.Fatalf("copy disabled: %+v", it)
		}
	}
	for _, it := range workMenuItemList(modified, true, true) {
		if it.ID == wcMenuDiscard && (!it.Disabled || it.Reason == "") {
			t.Fatalf("busy discard = %+v", it)
		}
	}
	if items := workMenuItemList(modified, false, false); !items[1].Disabled || items[1].Reason == "" {
		t.Fatalf("missing reveal = %+v", items[1])
	}
}

// --- view harness -----------------------------------------------------------

type wcWriteCall struct {
	op        string
	label     string
	network   bool
	onSuccess func()
	fn        func(context.Context) error
}

type wcFixture struct {
	t            *testing.T
	a            *app
	tt           *ui.Tester
	meta         Meta
	metaAsync    *ui.Async[Meta]
	clock        *fakeSchedulerClock
	writes       []wcWriteCall
	diffReqs     []DiffRequest
	loadFileDiff func(ctx context.Context, req DiffRequest) (FileDiff, error)
}

func newWCFixture(t *testing.T, meta Meta) *wcFixture {
	t.Helper()
	a, clock := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	f := &wcFixture{t: t, a: a, meta: meta, clock: clock}
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) {
		return f.meta, nil
	}
	a.hooks.loadFileDiff = func(ctx context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest, _, _ int, _ *diffCache) (FileDiff, error) {
		f.diffReqs = append(f.diffReqs, req)
		if f.loadFileDiff != nil {
			return f.loadFileDiff(ctx, req)
		}
		return FileDiff{Key: diffKeyFor(req), Kind: DiffText, Old: "old\n", New: "new\n"}, nil
	}
	a.scheduler.Switch(1)
	tt := ui.NewTester(func() {
		if a.ctx == nil {
			a.ctx = ui.Current()
		}
		f.metaAsync = a.newMetaAsync()
		workingCopyView(a, f.metaAsync)
	}, 1120, 720)
	f.tt = tt
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "workcopy meta loaded", func() bool {
		return f.metaAsync != nil && f.metaAsync.Peek().Repo.Root == meta.Repo.Root
	})
	return f
}

func (f *wcFixture) withWriteProbe(t *testing.T) *[]wcWriteCall {
	t.Helper()
	old := workcopyWrite
	f.writes = nil
	workcopyWrite = func(a *app, op, label string, network bool, onSuccess func(), fn func(context.Context) error) {
		f.writes = append(f.writes, wcWriteCall{op: op, label: label, network: network, onSuccess: onSuccess, fn: fn})
	}
	t.Cleanup(func() { workcopyWrite = old })
	return &f.writes
}

func workcopyButton(t *testing.T, tt *ui.Tester, label string) ui.AccessInfo {
	t.Helper()
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && (info.Name == label || strings.Contains(info.Name, label)) {
			return info
		}
	}
	t.Fatalf("button %q not found; texts=%q", label, tt.Texts())
	return ui.AccessInfo{}
}

func TestWorkingCopyView(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	for _, want := range []string{
		"已暂存 (1)", "未暂存 (2)", "new.go", "main.go", "notes.txt",
		"全部取消暂存", "全部暂存", "提交信息", "修订上次提交", "提交",
		"选择文件查看差异",
	} {
		if !f.tt.HasText(want) {
			t.Errorf("workcopy does not show %q; texts=%q", want, f.tt.Texts())
		}
	}
	if len(f.diffReqs) != 0 {
		t.Fatalf("a diff was loaded with no selected file: %+v", f.diffReqs)
	}
	if f.a.workcopySplit.Peek() != 48 {
		t.Fatalf("workcopySplit = %v, want 48 (percent units)", f.a.workcopySplit.Peek())
	}
	r1, ok1 := f.tt.Find("main.go")
	r2, ok2 := f.tt.Find("notes.txt")
	if !ok1 || !ok2 {
		t.Fatalf("list text bounds missing: %v %v", ok1, ok2)
	}
	if d := float64(r2.Y - r1.Y); math.Abs(d-28) > 1 {
		t.Errorf("file row distance = %.1f DIP, want 28", d)
	}

	// Clicking the row selects it and loads the unstaged diff; it never writes.
	if err := f.tt.Click("main.go"); err != nil {
		t.Fatalf("click file row: %v", err)
	}
	if f.a.selectedWCFile.Peek() != "u\x00main.go" {
		t.Fatalf("selectedWCFile = %q", f.a.selectedWCFile.Peek())
	}
	waitTesterUntil(t, f.tt, "unstaged diff loaded", func() bool {
		return len(f.diffReqs) == 1 && f.tt.HasText("Old text")
	})
	if f.diffReqs[0].Source != DiffUnstaged || f.diffReqs[0].Path != "main.go" {
		t.Fatalf("diff request = %+v", f.diffReqs[0])
	}
	for _, want := range []string{"并排", "统一", "打开", "main.go", "修改"} {
		if !f.tt.HasText(want) {
			t.Errorf("loaded diff does not show %q: %q", want, f.tt.Texts())
		}
	}
	oldSide, ok := f.tt.AccessByRole(ui.RoleTextField, "Old text")
	if !ok || !oldSide.ReadOnly {
		t.Fatalf("diff old side is not a read-only text field: %+v ok=%v", oldSide, ok)
	}
	if u := f.tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if eff := f.tt.StaticEffects(); len(eff) > 0 {
		t.Errorf("static effects: %v", eff)
	}
}

func TestWorkingCopyEmptyState(t *testing.T) {
	meta := wcTestMeta()
	meta.Changes = nil
	f := newWCFixture(t, meta)
	if !f.tt.HasText("工作区干净") || !f.tt.HasText("没有需要提交的改动") {
		t.Fatalf("empty copy missing its empty state: %q", f.tt.Texts())
	}
	for _, absent := range []string{"已暂存", "未暂存", "全部暂存", "全部取消暂存"} {
		if f.tt.HasText(absent) {
			t.Errorf("empty copy still shows %q", absent)
		}
	}
	if !f.tt.HasText("选择文件查看差异") {
		t.Fatal("empty diff pane missing")
	}
	if u := f.tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if eff := f.tt.StaticEffects(); len(eff) > 0 {
		t.Errorf("static effects: %v", eff)
	}
}

func TestWorkcopyEmptyRepoAmendDisabled(t *testing.T) {
	meta := wcTestMeta()
	meta.Branch = BranchInfo{Name: "main", HasHead: false}
	meta.Changes = []Change{{Group: GroupUnstaged, Status: '?', Path: "notes.txt", Key: "u\x00notes.txt"}}
	f := newWCFixture(t, meta)
	info, ok := f.tt.AccessByRole(ui.RoleCheckBox, "修订上次提交")
	if !ok {
		// The checkbox's accessible name may include its text; find it by role.
		infos := f.tt.AccessAll()
		for _, in := range infos {
			if in.Role == ui.RoleCheckBox && strings.Contains(in.Name, "修订上次提交") {
				info, ok = in, true
				break
			}
		}
	}
	if !ok {
		t.Fatalf("amend checkbox not found: %+v", f.tt.AccessAll())
	}
	if !info.Disabled {
		t.Fatalf("amend is enabled in an unborn repository: %+v", info)
	}
	btn := workcopyButton(t, f.tt, "提交")
	if !btn.Disabled {
		t.Fatalf("commit is enabled with no message and no staged change: %+v", btn)
	}
}

func TestWorkingCopyStageClickAndSelectionClear(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	calls := f.withWriteProbe(t)

	if err := f.tt.Click("notes.txt"); err != nil {
		t.Fatalf("select notes: %v", err)
	}
	if f.a.selectedWCFile.Peek() != "u\x00notes.txt" {
		t.Fatalf("selected = %q", f.a.selectedWCFile.Peek())
	}
	if err := f.tt.Click("暂存 notes.txt"); err != nil {
		t.Fatalf("click checkbox: %v", err)
	}
	if len(*calls) != 1 || (*calls)[0].op != "stage" || (*calls)[0].network {
		t.Fatalf("stage write calls = %+v", *calls)
	}

	// Simulate the successful refresh: notes.txt moved to the staged group
	// with a new Change.Key. The old selection must be cleared, not re-guessed.
	m := f.meta
	m.Changes = []Change{
		{Group: GroupStaged, Status: 'A', Path: "new.go", Key: "s\x00new.go"},
		{Group: GroupStaged, Status: 'A', Path: "notes.txt", Key: "s\x00notes.txt"},
		{Group: GroupUnstaged, Status: 'M', Path: "main.go", Key: "u\x00main.go"},
	}
	f.meta = m
	f.a.refreshRev.Set(f.a.refreshRev.Peek() + 1)
	waitTesterUntil(t, f.tt, "selection cleared after key change", func() bool {
		return f.a.selectedWCFile.Peek() == ""
	})
	if !f.tt.HasText("已暂存 (2)") || !f.tt.HasText("未暂存 (1)") {
		t.Fatalf("group counts after refresh: %q", f.tt.Texts())
	}

	// "全部暂存" is one runWrite for all unstaged paths, not one per path.
	*calls = nil
	if err := f.tt.Click("全部暂存"); err != nil {
		t.Fatalf("click stage all: %v", err)
	}
	if len(*calls) != 1 || (*calls)[0].op != "stage" {
		t.Fatalf("stage all calls = %+v", *calls)
	}
	*calls = nil
	if err := f.tt.Click("全部取消暂存"); err != nil {
		t.Fatalf("click unstage all: %v", err)
	}
	if len(*calls) != 1 || (*calls)[0].op != "unstage" {
		t.Fatalf("unstage all calls = %+v", *calls)
	}
}

func TestWorkingCopyCommitForm(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	calls := f.withWriteProbe(t)

	btn := workcopyButton(t, f.tt, "提交")
	if !btn.Disabled {
		t.Fatalf("commit enabled with an empty message: %+v", btn)
	}
	f.a.commitMessage.Set("feat: workcopy")
	f.tt.Frame()
	area, ok := f.tt.AccessByRole(ui.RoleTextField, "提交信息")
	if !ok || area.Value != "feat: workcopy" {
		t.Fatalf("commit draft not shown: %+v ok=%v", area, ok)
	}
	btn = workcopyButton(t, f.tt, "提交")
	if btn.Disabled {
		t.Fatalf("commit stayed disabled with staged files and a message: %+v", btn)
	}
	if err := f.tt.Click("提交"); err != nil {
		t.Fatalf("click commit: %v", err)
	}
	if len(*calls) != 1 || (*calls)[0].op != "commit" {
		t.Fatalf("commit calls = %+v", *calls)
	}
	// Success clears the draft, amend, baseline and shows the notice.
	f.a.amend.Set(true)
	(*calls)[0].onSuccess()
	if f.a.commitMessage.Peek() != "" || f.a.amend.Peek() || f.a.lastNotice.Peek() != "已提交" {
		t.Fatalf("successful commit did not clear the form: msg=%q amend=%v notice=%q",
			f.a.commitMessage.Peek(), f.a.amend.Peek(), f.a.lastNotice.Peek())
	}

	// Failure leaves the draft alone (runWrite calls onSuccess only on nil).
	*calls = nil
	f.a.commitMessage.Set("feat: keep me")
	f.tt.Frame()
	if err := f.tt.Click("提交"); err != nil {
		t.Fatalf("click commit again: %v", err)
	}
	if f.a.commitMessage.Peek() != "feat: keep me" {
		t.Fatalf("draft changed without a success callback: %q", f.a.commitMessage.Peek())
	}
}

func TestWorkingCopyAmendFillAndClear(t *testing.T) {
	oldFetch := fetchWorkcopyHeadMessage
	t.Cleanup(func() { fetchWorkcopyHeadMessage = oldFetch })
	head := "feat: old subject\n\nold body"
	fetchWorkcopyHeadMessage = func(context.Context, *app, RepoInfo) (string, error) { return head, nil }

	f := newWCFixture(t, wcTestMeta())
	if err := f.tt.Click("修订上次提交"); err != nil {
		t.Fatalf("check amend: %v", err)
	}
	waitTesterUntil(t, f.tt, "head message filled", func() bool { return f.a.commitMessage.Peek() == head })
	if !f.a.amend.Peek() {
		t.Fatal("amend signal not set by the checkbox")
	}
	// Unchecking clears a box still equal to the HEAD message.
	if err := f.tt.Click("修订上次提交"); err != nil {
		t.Fatalf("uncheck amend: %v", err)
	}
	waitTesterUntil(t, f.tt, "head message cleared", func() bool { return f.a.commitMessage.Peek() == "" })

	// User text survives both checking and unchecking.
	f.a.commitMessage.Set("my own message")
	f.tt.Frame()
	if err := f.tt.Click("修订上次提交"); err != nil {
		t.Fatalf("check amend with user text: %v", err)
	}
	f.tt.Frame()
	f.tt.Frame()
	if f.a.commitMessage.Peek() != "my own message" {
		t.Fatalf("checking overwrote user text: %q", f.a.commitMessage.Peek())
	}
	if err := f.tt.Click("修订上次提交"); err != nil {
		t.Fatalf("uncheck amend with user text: %v", err)
	}
	if f.a.commitMessage.Peek() != "my own message" {
		t.Fatalf("unchecking cleared user text: %q", f.a.commitMessage.Peek())
	}

	// A failed HEAD-message read changes nothing and opens no dialog.
	oldFetch = fetchWorkcopyHeadMessage
	fetchWorkcopyHeadMessage = func(context.Context, *app, RepoInfo) (string, error) {
		return "", errors.New("boom")
	}
	f.a.commitMessage.Set("")
	f.tt.Frame()
	if err := f.tt.Click("修订上次提交"); err != nil {
		t.Fatalf("check amend with failing read: %v", err)
	}
	f.tt.Frame()
	f.tt.Frame()
	if f.a.commitMessage.Peek() != "" || f.a.errorDialogOpen.Peek() {
		t.Fatalf("failed head read changed state: msg=%q dialog=%v", f.a.commitMessage.Peek(), f.a.errorDialogOpen.Peek())
	}
}

func TestWorkingCopyRefreshPendingKeepsList(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	release := make(chan struct{})
	var calls int
	f.a.hooks.loadMeta = func(ctx context.Context, _ *gitRunner, _ RepoInfo) (Meta, error) {
		calls++
		select {
		case <-release:
		case <-ctx.Done():
			return Meta{}, ctx.Err()
		}
		return f.meta, nil
	}
	f.a.refreshRev.Set(f.a.refreshRev.Peek() + 1)
	waitTesterUntil(t, f.tt, "pending indicator", func() bool { return f.tt.HasText("正在刷新…") })
	if !f.tt.HasText("已暂存 (1)") || !f.tt.HasText("main.go") {
		t.Fatalf("list disappeared while refreshing: %q", f.tt.Texts())
	}
	close(release)
	waitTesterUntil(t, f.tt, "pending cleared", func() bool { return !f.tt.HasText("正在刷新…") })
	if !f.tt.HasText("已暂存 (1)") {
		t.Fatalf("list missing after refresh: %q", f.tt.Texts())
	}
}
