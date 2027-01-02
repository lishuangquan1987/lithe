package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
)

func wcTestMeta() Meta {
	rr := fakeRepo("/repo/wc")
	return Meta{
		Repo:    rr,
		Branch:  BranchInfo{Name: "main", ShortOID: "abc1234", OID: "abc1234", HasHead: true, Upstream: "origin/main"},
		Remotes: []string{"origin"},
		Changes: []Change{
			{Group: GroupStaged, Status: 'A', Path: "new.go", Key: "s\x00new.go"},
			{Group: GroupUnstaged, Status: 'M', Path: "main.go", Key: "u\x00main.go"},
			{Group: GroupUnstaged, Status: '?', Path: "notes.txt", Key: "u\x00notes.txt"},
		},
	}
}

// wcTestPatch is the small actionable patch the default workcopy fixture
// serves: one hunk whose fingerprint is deterministic for its request.
func wcTestPatch(req DiffRequest) DiffPatch {
	h := DiffHunk{
		Header: "@@ -1 +1 @@",
		Lines: []DiffHunkLine{
			{Kind: '-', Text: "old"},
			{Kind: '+', Text: "new"},
		},
		Patch:       "@@ -1 +1 @@\n-old\n+new\n",
		Fingerprint: fmt.Sprintf("fp:%d:%s", req.Source, req.Path),
	}
	return DiffPatch{Digest: fmt.Sprintf("dg:%d:%s", req.Source, req.Path), Hunks: []DiffHunk{h}}
}

func TestWorkRows(t *testing.T) {
	changes := []Change{
		{Group: GroupUnstaged, Status: 'M', Path: "z.go", Key: "u\x00z.go"},
		{Group: GroupStaged, Status: 'M', Path: "b.go", Key: "s\x00b.go"},
		{Group: GroupUnstaged, Status: '?', Path: "a.txt", Key: "u\x00a.txt"},
		{Group: GroupStaged, Status: 'A', Path: "a.go", Key: "s\x00a.go"},
		{Group: GroupUnstaged, Status: 'M', Path: "a.go", Key: "u\x00a.go"},
	}
	rows := buildWorkRows(changes, workcopyFilterAll, workcopySortPath, workcopyViewTree, "", nil)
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
	if rows[0].Kind != workHeading || rows[0].Title != "已暂存文件" || rows[0].Count != 2 {
		t.Fatalf("staged heading = %+v", rows[0])
	}
	if rows[3].Kind != workHeading || rows[3].Title != "未暂存文件" || rows[3].Count != 3 {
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

	// Both headings stay visible even when one group is empty; no changes at
	// all is the empty state rather than two empty headings.
	if got := buildWorkRows(nil, workcopyFilterAll, workcopySortPath, workcopyViewTree, "", nil); len(got) != 0 {
		t.Fatalf("empty changes rows = %+v", got)
	}
	onlyStaged := buildWorkRows([]Change{{Group: GroupStaged, Status: 'A', Path: "a", Key: "s\x00a"}},
		workcopyFilterAll, workcopySortPath, workcopyViewTree, "", nil)
	if len(onlyStaged) != 3 || onlyStaged[0].Key != "h:staged" || onlyStaged[2].Key != "h:unstaged" || onlyStaged[2].Count != 0 {
		t.Fatalf("only staged rows = %+v", onlyStaged)
	}

	// A rename is displayed with its old path in flat mode.
	renamed := buildWorkRows([]Change{{Group: GroupUnstaged, Status: 'R', Path: "new name", OrigPath: "old name", Key: "u\x00new name"}},
		workcopyFilterAll, workcopySortPath, workcopyViewFlat, "", nil)
	if len(renamed) != 3 || renamed[2].Title != "old name → new name" {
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

func TestCommitBlockReason(t *testing.T) {
	m := wcTestMeta()
	okID := authorIdentityState{Identity: AuthorIdentity{Name: "Ada", Email: "ada@example.invalid"}}
	if got := commitBlockReason(m, false, "feat", false, okID); got != "" {
		t.Fatalf("valid commit blocked: %q", got)
	}
	if got := commitBlockReason(m, false, " ", false, okID); got != "请输入提交信息" {
		t.Fatalf("empty message reason = %q", got)
	}
	if got := commitBlockReason(m, false, "feat", true, okID); got == "" {
		t.Fatal("busy commit accepted")
	}
	if got := commitBlockReason(m, false, "feat", false,
		authorIdentityState{Unconfigured: true}); got != "未配置作者身份" {
		t.Fatalf("unconfigured reason = %q", got)
	}
	if got := commitBlockReason(m, false, "feat", false,
		authorIdentityState{Failed: "boom"}); !strings.Contains(got, "失败") || strings.Contains(got, "未配置") {
		t.Fatalf("failure reason = %q", got)
	}
	if got := commitBlockReason(m, false, "feat", false,
		authorIdentityState{Loading: true}); !strings.Contains(got, "加载") {
		t.Fatalf("loading reason = %q", got)
	}
	conflict := wcTestMeta()
	conflict.Changes = append(conflict.Changes, Change{Group: GroupUnstaged, Status: 'U', Path: "c.go", Key: "u\x00c.go", Conflict: true})
	if got := commitBlockReason(conflict, false, "feat", false, okID); got != "请先解决冲突" {
		t.Fatalf("conflict reason = %q", got)
	}
	noStage := wcTestMeta()
	noStage.Changes = []Change{{Group: GroupUnstaged, Status: 'M', Path: "main.go", Key: "u\x00main.go"}}
	if got := commitBlockReason(noStage, false, "feat", false, okID); got != "请先暂存文件" {
		t.Fatalf("no staged reason = %q", got)
	}
	unborn := wcTestMeta()
	unborn.Branch.HasHead = false
	if got := commitBlockReason(unborn, true, "feat", false, okID); got == "" || !strings.Contains(got, "提交") {
		t.Fatalf("amend unborn reason = %q", got)
	}
}

func TestImmediatePushPlan(t *testing.T) {
	m := wcTestMeta()
	req, target, reason := immediatePushPlan(m)
	if reason != "" || target != "origin/main" || req.Remote != "origin" || len(req.Branches) != 1 {
		t.Fatalf("upstream plan = %+v %q %q", req, target, reason)
	}
	if req.Branches[0].Local != "main" || req.Branches[0].RemoteBranch != "main" || req.Branches[0].Track {
		t.Fatalf("upstream branch plan = %+v", req.Branches[0])
	}

	noUpstream := wcTestMeta()
	noUpstream.Branch.Upstream = ""
	noUpstream.Remotes = []string{"upstream"}
	req, target, reason = immediatePushPlan(noUpstream)
	if reason != "" || target != "upstream/main" || !req.Branches[0].Track {
		t.Fatalf("origin fallback plan = %+v %q %q", req, target, reason)
	}

	detached := wcTestMeta()
	detached.Branch.Detached = true
	if _, _, reason := immediatePushPlan(detached); reason == "" {
		t.Fatal("detached branch has no push target")
	}
	noRemote := wcTestMeta()
	noRemote.Branch.Upstream = ""
	noRemote.Remotes = nil
	if _, _, reason := immediatePushPlan(noRemote); reason == "" {
		t.Fatal("no remote accepted")
	}
	multi := wcTestMeta()
	multi.Branch.Upstream = ""
	multi.Remotes = []string{"one", "two"}
	if _, _, reason := immediatePushPlan(multi); reason == "" {
		t.Fatal("ambiguous remotes accepted")
	}
	stale := wcTestMeta()
	stale.Remotes = nil
	if _, _, reason := immediatePushPlan(stale); reason == "" {
		t.Fatal("stale upstream remote accepted after the remote was removed")
	}
}

func TestWorkcopyFilterChangesOnlyDisplay(t *testing.T) {
	changes := []Change{
		{Group: GroupStaged, Status: 'A', Path: "new.go", Key: "s\x00new.go"},
		{Group: GroupUnstaged, Status: 'M', Path: "main.go", Key: "u\x00main.go"},
		{Group: GroupUnstaged, Status: '?', Path: "notes.txt", Key: "u\x00notes.txt"},
		{Group: GroupUnstaged, Status: 'U', Path: "conflict.go", Key: "u\x00conflict.go", Conflict: true},
	}
	before := append([]Change(nil), changes...)
	if got := filterChanges(changes, workcopyFilterAll, ""); len(got) != 4 {
		t.Fatalf("all = %+v", got)
	}
	if got := filterChanges(changes, workcopyFilterStaged, ""); len(got) != 1 || got[0].Path != "new.go" {
		t.Fatalf("staged = %+v", got)
	}
	if got := filterChanges(changes, workcopyFilterUnstaged, ""); len(got) != 3 {
		t.Fatalf("unstaged = %+v (conflicts belong to unstaged)", got)
	}
	if got := filterChanges(changes, workcopyFilterConflict, ""); len(got) != 1 || got[0].Path != "conflict.go" {
		t.Fatalf("conflict = %+v", got)
	}
	if got := filterChanges(changes, workcopyFilterAll, "NOTES"); len(got) != 1 || got[0].Path != "notes.txt" {
		t.Fatalf("query = %+v", got)
	}
	if got := filterChanges(changes, workcopyFilterUnstaged, "NEW.GO"); len(got) != 0 {
		t.Fatalf("query widened the filter: %+v", got)
	}
	if string(changes[0].Path) != before[0].Path || len(changes) != len(before) {
		t.Fatal("filterChanges mutated the model slice")
	}

	byStatus := sortChanges(changes[1:], workcopySortStatus)
	wantStatus := []string{"notes.txt", "main.go", "conflict.go"} // '?', 'M', 'U'
	for i, want := range wantStatus {
		if byStatus[i].Path != want {
			t.Fatalf("status sort = %+v", byStatus)
		}
	}
	byPath := sortChanges(changes[1:], workcopySortPath)
	if byPath[0].Path != "conflict.go" || byPath[1].Path != "main.go" || byPath[2].Path != "notes.txt" {
		t.Fatalf("path sort = %+v", byPath)
	}
	if changes[1].Path != "main.go" {
		t.Fatal("sortChanges mutated its input")
	}

	rows := buildWorkRows(changes, workcopyFilterConflict, workcopySortPath, workcopyViewTree, "", nil)
	if len(rows) != 3 || rows[0].Key != "h:staged" || rows[0].Count != 0 ||
		rows[1].Key != "h:unstaged" || rows[1].Count != 1 || rows[2].Key != "u\x00conflict.go" {
		t.Fatalf("conflict rows = %+v", rows)
	}
}

func TestBuildFileTreeRows(t *testing.T) {
	changes := []Change{
		{Group: GroupUnstaged, Status: 'M', Path: "src/app/main.go", Key: "u\x00src/app/main.go"},
		{Group: GroupUnstaged, Status: 'M', Path: "src/readme.md", Key: "u\x00src/readme.md"},
		{Group: GroupUnstaged, Status: 'M', Path: "top.go", Key: "u\x00top.go"},
	}
	rows := buildFileTreeRows(changes, GroupUnstaged, nil)
	type shape struct {
		kind  workRowKind
		title string
		depth int
	}
	want := []shape{
		{workFolder, "src", 0},
		{workFolder, "app", 1},
		{workFile, "main.go", 2},
		{workFile, "readme.md", 1},
		{workFile, "top.go", 0},
	}
	if len(rows) != len(want) {
		t.Fatalf("tree rows = %+v", rows)
	}
	for i, w := range want {
		if rows[i].Kind != w.kind || rows[i].Title != w.title || rows[i].Depth != w.depth {
			t.Fatalf("tree row %d = %+v, want %+v", i, rows[i], w)
		}
	}
	collapsed := map[string]bool{workFolderKey(GroupUnstaged, "src"): true}
	rows = buildFileTreeRows(changes, GroupUnstaged, collapsed)
	if len(rows) != 2 || rows[0].Kind != workFolder || !rows[0].Collapsed || rows[1].Title != "top.go" {
		t.Fatalf("collapsed tree rows = %+v", rows)
	}
	// The same folder path in the two groups has distinct row keys.
	if workFolderKey(GroupStaged, "src") == workFolderKey(GroupUnstaged, "src") {
		t.Fatal("folder keys collide across groups")
	}
	flat := buildWorkRows(changes, workcopyFilterAll, workcopySortPath, workcopyViewFlat, "", nil)
	if len(flat) != 5 || flat[2].Title != "src/app/main.go" || flat[3].Title != "src/readme.md" || flat[4].Title != "top.go" {
		t.Fatalf("flat rows = %+v", flat)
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
	reqsMu       sync.Mutex
	diffReqs     []DiffRequest
	patchReqs    []DiffRequest
	loadFileDiff func(ctx context.Context, req DiffRequest) (FileDiff, error)
	loadPatch    func(ctx context.Context, req DiffRequest) (DiffPatch, error)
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
		f.reqsMu.Lock()
		f.diffReqs = append(f.diffReqs, req)
		load := f.loadFileDiff
		f.reqsMu.Unlock()
		if load != nil {
			return load(ctx, req)
		}
		return FileDiff{Key: diffKeyFor(req), Kind: DiffText, Old: "old\n", New: "new\n"}, nil
	}
	a.hooks.loadDiffPatch = func(ctx context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest) (DiffPatch, error) {
		f.reqsMu.Lock()
		f.patchReqs = append(f.patchReqs, req)
		load := f.loadPatch
		f.reqsMu.Unlock()
		if load != nil {
			return load(ctx, req)
		}
		return wcTestPatch(req), nil
	}
	a.scheduler.Switch(1)
	tt := ui.NewTester(func() {
		if a.ctx == nil {
			a.ctx = ui.Current()
		}
		f.metaAsync = a.newMetaAsync()
		workingCopyView(a, f.metaAsync)
		// The hunk-discard action now uses the shared Discard dialog; the
		// partial-view fixture must mount that dialog as the full app does.
		a.mountDiscardDialog()
	}, 1120, 720)
	f.tt = tt
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "workcopy meta loaded", func() bool {
		return f.metaAsync != nil && f.metaAsync.Peek().Repo.Root == meta.Repo.Root
	})
	waitTesterUntil(t, tt, "author identity loaded", func() bool {
		return tt.HasText("Lithe Test <lithe-test@example.invalid>")
	})
	return f
}

func (f *wcFixture) diffRequests() []DiffRequest {
	f.reqsMu.Lock()
	defer f.reqsMu.Unlock()
	return append([]DiffRequest(nil), f.diffReqs...)
}

func (f *wcFixture) patchRequests() []DiffRequest {
	f.reqsMu.Lock()
	defer f.reqsMu.Unlock()
	return append([]DiffRequest(nil), f.patchReqs...)
}

func (f *wcFixture) setPatchLoader(load func(context.Context, DiffRequest) (DiffPatch, error)) {
	f.reqsMu.Lock()
	f.loadPatch = load
	f.reqsMu.Unlock()
}

func TestWCFixtureRecordsConcurrentDiffLoads(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	const workers, loads = 8, 25
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(i int) {
			defer wg.Done()
			<-start
			for j := 0; j < loads; j++ {
				req := DiffRequest{Source: DiffUnstaged, Path: fmt.Sprintf("%d-%d", i, j)}
				_, _ = f.a.hooks.loadFileDiff(context.Background(), nil, RepoInfo{}, req, 0, 0, nil)
				_, _ = f.a.hooks.loadDiffPatch(context.Background(), nil, RepoInfo{}, req)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	if got, want := len(f.diffRequests()), workers*loads; got != want {
		t.Fatalf("recorded %d diff requests, want %d", got, want)
	}
	if got, want := len(f.patchRequests()), workers*loads; got != want {
		t.Fatalf("recorded %d patch requests, want %d", got, want)
	}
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
		if info.Role == ui.RoleButton && info.Name == label {
			return info
		}
	}
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && (info.Name == label || strings.Contains(info.Name, label)) {
			return info
		}
	}
	t.Fatalf("button %q not found; texts=%q", label, tt.Texts())
	return ui.AccessInfo{}
}

func workcopyAccess(t *testing.T, tt *ui.Tester, role ui.AccessRole, label string) ui.AccessInfo {
	t.Helper()
	for _, info := range tt.AccessAll() {
		if info.Role == role && (info.Name == label || strings.Contains(info.Name, label)) {
			return info
		}
	}
	t.Fatalf("%v %q not found", role, label)
	return ui.AccessInfo{}
}

func TestWorkingCopyView(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	for _, want := range []string{
		"已暂存文件 (1 文件)", "未暂存文件 (2 文件)", "new.go", "main.go", "notes.txt",
		"取消所有暂存", "取消选定暂存", "暂存所有", "暂存所选",
		"提交信息", "修改最后一次提交", "立即推送变更到 origin/main", "提交",
		"选择文件查看差异", "Lithe Test <lithe-test@example.invalid>",
	} {
		if !f.tt.HasText(want) {
			t.Errorf("workcopy does not show %q; texts=%q", want, f.tt.Texts())
		}
	}
	if reqs := f.diffRequests(); len(reqs) != 0 {
		t.Fatalf("a diff was loaded with no selected file: %+v", reqs)
	}
	if f.a.workcopySplit.Peek() != 48 {
		t.Fatalf("workcopySplit = %v, want 48 (percent units)", f.a.workcopySplit.Peek())
	}
	stagedHead, okSH := f.tt.Find("已暂存文件 (1 文件)")
	stagedFile, okSF := f.tt.Find("new.go")
	unstagedHead, okUH := f.tt.Find("未暂存文件 (2 文件)")
	if !okSH || !okSF || !okUH || !(stagedHead.Y < stagedFile.Y && stagedFile.Y < unstagedHead.Y) {
		t.Fatalf("sections are not staged-first: %+v %+v %+v", stagedHead, stagedFile, unstagedHead)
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
		return len(f.diffRequests()) == 1 && f.tt.HasText("Old text")
	})
	reqs := f.diffRequests()
	if len(reqs) != 1 || reqs[0].Source != DiffUnstaged || reqs[0].Path != "main.go" {
		t.Fatalf("diff requests = %+v", reqs)
	}
	for _, want := range []string{"并排", "统一", "打开", "main.go", "修改", "差异块 (1)", "暂存此块", "丢弃此块"} {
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
	for _, absent := range []string{"已暂存文件", "未暂存文件", "取消所有暂存", "取消选定暂存", "暂存所有", "暂存所选"} {
		if f.tt.HasText(absent) {
			t.Errorf("empty copy still shows %q", absent)
		}
	}
	if !f.tt.HasText("选择文件查看差异") {
		t.Fatal("empty diff pane missing")
	}
	// The commit box remains so the user can write a message and see why the
	// button is disabled.
	if !f.tt.HasText("提交信息") || !f.tt.HasText("修改最后一次提交") {
		t.Fatalf("empty copy lost the commit box: %q", f.tt.Texts())
	}
	if btn := workcopyButton(t, f.tt, "提交"); !btn.Disabled {
		t.Fatalf("commit enabled with no staged files: %+v", btn)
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
	info := workcopyAccess(t, f.tt, ui.RoleCheckBox, "修改最后一次提交")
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
	if !f.tt.HasText("已暂存文件 (2 文件)") || !f.tt.HasText("未暂存文件 (1 文件)") {
		t.Fatalf("group counts after refresh: %q", f.tt.Texts())
	}

	// "暂存所有" is one runWrite for all unstaged paths, not one per path.
	*calls = nil
	if err := f.tt.Click("暂存所有"); err != nil {
		t.Fatalf("click stage all: %v", err)
	}
	if len(*calls) != 1 || (*calls)[0].op != "stage" {
		t.Fatalf("stage all calls = %+v", *calls)
	}
	*calls = nil
	if err := f.tt.Click("取消所有暂存"); err != nil {
		t.Fatalf("click unstage all: %v", err)
	}
	if len(*calls) != 1 || (*calls)[0].op != "unstage" {
		t.Fatalf("unstage all calls = %+v", *calls)
	}
}

func TestWorkcopySectionButtonsFollowSelectionGroup(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	if b := workcopyButton(t, f.tt, "取消选定暂存"); !b.Disabled {
		t.Fatalf("unstage-selected enabled without a selection: %+v", b)
	}
	if b := workcopyButton(t, f.tt, "暂存所选"); !b.Disabled {
		t.Fatalf("stage-selected enabled without a selection: %+v", b)
	}
	if b := workcopyButton(t, f.tt, "取消所有暂存"); b.Disabled {
		t.Fatalf("unstage-all disabled with staged files: %+v", b)
	}
	if b := workcopyButton(t, f.tt, "暂存所有"); b.Disabled {
		t.Fatalf("stage-all disabled with unstaged files: %+v", b)
	}
	if err := f.tt.Click("new.go"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	if b := workcopyButton(t, f.tt, "取消选定暂存"); b.Disabled {
		t.Fatalf("unstage-selected disabled for a staged selection: %+v", b)
	}
	if b := workcopyButton(t, f.tt, "暂存所选"); !b.Disabled {
		t.Fatalf("stage-selected enabled for a staged selection: %+v", b)
	}
	if err := f.tt.Click("main.go"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	if b := workcopyButton(t, f.tt, "暂存所选"); b.Disabled {
		t.Fatalf("stage-selected disabled for an unstaged selection: %+v", b)
	}
	if b := workcopyButton(t, f.tt, "取消选定暂存"); !b.Disabled {
		t.Fatalf("unstage-selected enabled for an unstaged selection: %+v", b)
	}
}

func TestWorkcopyCheckboxStageAndUnstagePathsRealGit(t *testing.T) {
	root := newTestRepo(t)
	writeTestFile(t, root, "target.txt", "v2\n")
	testGit(t, root, "add", "--", "target.txt")
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := loadMeta(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	f := newWCFixture(t, meta)
	calls := f.withWriteProbe(t)

	// target.txt is staged after the fixture's loadMeta; unstage it first via
	// its checkbox, then stage it again and prove git saw the exact path.
	if err := f.tt.Click("暂存 target.txt"); err != nil {
		t.Fatalf("click staged checkbox: %v", err)
	}
	if len(*calls) != 1 || (*calls)[0].op != "unstage" {
		t.Fatalf("unstage checkbox write = %+v", *calls)
	}
	if err := (*calls)[0].fn(context.Background()); err != nil {
		t.Fatalf("real unstage: %v", err)
	}
	if got := testGit(t, root, "status", "--porcelain"); !strings.Contains(got, "target.txt") ||
		strings.Contains(got, "A  target.txt") {
		t.Fatalf("unstage did not unstage target.txt: %q", got)
	}
	updated, err := loadMeta(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	f.meta = updated
	f.a.refreshRev.Set(f.a.refreshRev.Peek() + 1)
	waitTesterUntil(t, f.tt, "target became unstaged", func() bool {
		c, ok := changeByKey(f.meta.Changes, "u\x00target.txt")
		return ok && c.Group == GroupUnstaged && f.tt.HasText("未暂存文件 (1 文件)")
	})
	*calls = nil
	if err := f.tt.Click("暂存 target.txt"); err != nil {
		t.Fatalf("click unstaged checkbox: %v", err)
	}
	if len(*calls) != 1 || (*calls)[0].op != "stage" {
		t.Fatalf("stage checkbox write = %+v", *calls)
	}
	if err := (*calls)[0].fn(context.Background()); err != nil {
		t.Fatalf("real stage: %v", err)
	}
	if got := testGit(t, root, "status", "--porcelain"); !strings.Contains(got, "A  target.txt") {
		t.Fatalf("stage did not stage target.txt: %q", got)
	}
}

func TestWorkcopyEmptyGroupButtonsDisabled(t *testing.T) {
	meta := wcTestMeta()
	meta.Changes = []Change{{Group: GroupUnstaged, Status: 'M', Path: "main.go", Key: "u\x00main.go"}}
	f := newWCFixture(t, meta)
	if b := workcopyButton(t, f.tt, "取消所有暂存"); !b.Disabled {
		t.Fatalf("unstage-all enabled with no staged files: %+v", b)
	}
	if b := workcopyButton(t, f.tt, "暂存所有"); b.Disabled {
		t.Fatalf("stage-all disabled with an unstaged file: %+v", b)
	}
	if !f.tt.HasText("已暂存文件 (0 文件)") || !f.tt.HasText("未暂存文件 (1 文件)") {
		t.Fatalf("zero staged heading missing: %q", f.tt.Texts())
	}
}

func TestImmediatePushCheckboxTogglesAndDisabledWithoutTarget(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	if err := f.tt.Click("立即推送变更到 origin/main"); err != nil {
		t.Fatalf("click immediate push: %v", err)
	}
	waitTesterUntil(t, f.tt, "immediate push checked", func() bool { return f.a.pushImmediately.Peek() })
	if err := f.tt.Click("立即推送变更到 origin/main"); err != nil {
		t.Fatalf("click immediate push again: %v", err)
	}
	waitTesterUntil(t, f.tt, "immediate push unchecked", func() bool { return !f.a.pushImmediately.Peek() })

	detached := wcTestMeta()
	detached.Branch.Detached = true
	f2 := newWCFixture(t, detached)
	box := workcopyAccess(t, f2.tt, ui.RoleCheckBox, "立即推送变更")
	if !box.Disabled {
		t.Fatalf("immediate push enabled on a detached HEAD: %+v", box)
	}
	if f2.a.pushImmediately.Peek() {
		t.Fatal("detached HEAD left the immediate push signal checked")
	}
}

func TestWorkcopyFilterSortAndSearchOnlyDisplay(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	modelBefore := append([]Change(nil), f.meta.Changes...)
	f.a.workcopyFilter.Set(workcopyFilterStaged)
	f.tt.Frame()
	if !f.tt.HasText("new.go") || f.tt.HasText("main.go") {
		t.Fatalf("staged filter did not change the list: %q", f.tt.Texts())
	}
	if !f.tt.HasText("未暂存文件 (0 文件)") {
		t.Fatalf("filter changed the model count: %q", f.tt.Texts())
	}
	if len(f.meta.Changes) != len(modelBefore) {
		t.Fatal("filter changed the model")
	}
	f.a.workcopyFilter.Set(workcopyFilterAll)
	f.a.workcopyQuery.Set("NOTES")
	f.tt.Frame()
	if !f.tt.HasText("notes.txt") || f.tt.HasText("main.go") || f.tt.HasText("new.go") {
		t.Fatalf("query did not filter the display: %q", f.tt.Texts())
	}
	f.a.workcopyQuery.Set("")
	f.tt.Frame()
	f.a.workcopySort.Set(workcopySortStatus)
	f.tt.Frame()
	rNotes, ok1 := f.tt.Find("notes.txt")
	rMain, ok2 := f.tt.Find("main.go")
	if !ok1 || !ok2 || rNotes.Y >= rMain.Y {
		t.Fatalf("status sort order wrong: notes=%v main=%v", rNotes.Y, rMain.Y)
	}
	f.a.workcopySort.Set(workcopySortPath)
	f.tt.Frame()
	rNotes, _ = f.tt.Find("notes.txt")
	rMain, _ = f.tt.Find("main.go")
	if rMain.Y >= rNotes.Y {
		t.Fatalf("path sort order wrong: main=%v notes=%v", rMain.Y, rNotes.Y)
	}
	if len(f.meta.Changes) != len(modelBefore) {
		t.Fatal("sort changed the model")
	}
}

func TestWorkcopyTreeViewToggleAndCollapse(t *testing.T) {
	meta := wcTestMeta()
	meta.Changes = []Change{
		{Group: GroupStaged, Status: 'A', Path: "deep/folder/new.go", Key: "s\x00deep/folder/new.go"},
		{Group: GroupUnstaged, Status: 'M', Path: "deep/folder/main.go", Key: "u\x00deep/folder/main.go"},
	}
	f := newWCFixture(t, meta)
	if !f.tt.HasText("deep") || f.tt.HasExactText("deep/folder/main.go") {
		t.Fatalf("tree view shows folder rows and basenames: %q", f.tt.Texts())
	}
	if err := f.tt.Click("平铺"); err != nil {
		t.Fatalf("click flat view: %v", err)
	}
	waitTesterUntil(t, f.tt, "flat view", func() bool { return f.a.workcopyViewMode.Peek() == workcopyViewFlat })
	if !f.tt.HasText("deep/folder/main.go") {
		t.Fatalf("flat view did not show the full path: %q", f.tt.Texts())
	}
	if err := f.tt.Click("树"); err != nil {
		t.Fatalf("click tree view: %v", err)
	}
	waitTesterUntil(t, f.tt, "tree view", func() bool { return f.a.workcopyViewMode.Peek() == workcopyViewTree })
	// Collapse the staged folder: its file disappears, the unstaged copy with
	// the same folder path is independent.
	if err := f.tt.Click("deep"); err != nil {
		t.Fatalf("click folder: %v", err)
	}
	f.tt.Frame()
	if !f.a.workcopyCollapsed.Peek()[workFolderKey(GroupStaged, "deep")] || f.tt.HasExactText("new.go") {
		t.Fatalf("staged folder did not collapse: %q", f.tt.Texts())
	}
	if !f.tt.HasText("main.go") {
		t.Fatalf("unstaged folder collapsed with the staged one: %q", f.tt.Texts())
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

func TestCommitCtrlEnterUsesSameAvailability(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	calls := f.withWriteProbe(t)
	if err := f.tt.Focus("提交信息"); err != nil {
		t.Fatalf("focus message: %v", err)
	}
	f.tt.Key(ui.Cmd, ui.KeyEnter)
	f.tt.Frame()
	if len(*calls) != 0 {
		t.Fatalf("Ctrl+Enter committed without a message: %+v", *calls)
	}
	f.a.commitMessage.Set("feat: enter")
	f.tt.Frame()
	if err := f.tt.Focus("提交信息"); err != nil {
		t.Fatalf("focus message: %v", err)
	}
	f.tt.Key(ui.Cmd, ui.KeyEnter)
	f.tt.Frame()
	if len(*calls) != 1 || (*calls)[0].op != "commit" {
		t.Fatalf("Ctrl+Enter commit calls = %+v", *calls)
	}
}

func TestWorkingCopyAmendFillAndClear(t *testing.T) {
	head := "feat: old subject\n\nold body"
	f := newWCFixture(t, wcTestMeta())
	f.a.hooks.headMessage = func(context.Context, *gitService, RepoInfo) (string, error) { return head, nil }
	if err := f.tt.Click("修改最后一次提交"); err != nil {
		t.Fatalf("check amend: %v", err)
	}
	waitTesterUntil(t, f.tt, "head message filled", func() bool { return f.a.commitMessage.Peek() == head })
	if !f.a.amend.Peek() {
		t.Fatal("amend signal not set by the checkbox")
	}
	// Unchecking clears a box still equal to the HEAD message.
	if err := f.tt.Click("修改最后一次提交"); err != nil {
		t.Fatalf("uncheck amend: %v", err)
	}
	waitTesterUntil(t, f.tt, "head message cleared", func() bool { return f.a.commitMessage.Peek() == "" })

	// User text survives both checking and unchecking.
	f.a.commitMessage.Set("my own message")
	f.tt.Frame()
	if err := f.tt.Click("修改最后一次提交"); err != nil {
		t.Fatalf("check amend with user text: %v", err)
	}
	f.tt.Frame()
	f.tt.Frame()
	if f.a.commitMessage.Peek() != "my own message" {
		t.Fatalf("checking overwrote user text: %q", f.a.commitMessage.Peek())
	}
	if err := f.tt.Click("修改最后一次提交"); err != nil {
		t.Fatalf("uncheck amend with user text: %v", err)
	}
	if f.a.commitMessage.Peek() != "my own message" {
		t.Fatalf("unchecking cleared user text: %q", f.a.commitMessage.Peek())
	}

	// A failed HEAD-message read changes nothing and opens no dialog.
	f2 := newWCFixture(t, wcTestMeta())
	f2.a.hooks.headMessage = func(context.Context, *gitService, RepoInfo) (string, error) {
		return "", errors.New("boom")
	}
	f2.a.commitMessage.Set("")
	f2.tt.Frame()
	if err := f2.tt.Click("修改最后一次提交"); err != nil {
		t.Fatalf("check amend with failing read: %v", err)
	}
	f2.tt.Frame()
	f2.tt.Frame()
	if f2.a.commitMessage.Peek() != "" || f2.a.errorDialogOpen.Peek() {
		t.Fatalf("failed head read changed state: msg=%q dialog=%v", f2.a.commitMessage.Peek(), f2.a.errorDialogOpen.Peek())
	}
}

func TestWorkingCopyRefreshPendingKeepsList(t *testing.T) {
	f := newWCFixture(t, wcTestMeta())
	release := make(chan struct{})
	var calls atomic.Int32
	f.a.hooks.loadMeta = func(ctx context.Context, _ *gitRunner, _ RepoInfo) (Meta, error) {
		calls.Add(1)
		select {
		case <-release:
		case <-ctx.Done():
			return Meta{}, ctx.Err()
		}
		return f.meta, nil
	}
	f.a.refreshRev.Set(f.a.refreshRev.Peek() + 1)
	waitTesterUntil(t, f.tt, "pending indicator", func() bool { return f.tt.HasText("正在刷新…") })
	if !f.tt.HasText("已暂存文件 (1 文件)") || !f.tt.HasText("main.go") {
		t.Fatalf("list disappeared while refreshing: %q", f.tt.Texts())
	}
	close(release)
	waitTesterUntil(t, f.tt, "pending cleared", func() bool { return !f.tt.HasText("正在刷新…") })
	if !f.tt.HasText("已暂存文件 (1 文件)") {
		t.Fatalf("list missing after refresh: %q", f.tt.Texts())
	}
}

// --- identity states ---------------------------------------------------------

func newIdentityTestFixture(t *testing.T, meta Meta, hook func(ctx context.Context) (AuthorIdentity, error)) (*app, *ui.Tester) {
	t.Helper()
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
	a.hooks.loadDiffPatch = func(_ context.Context, _ *gitRunner, _ RepoInfo, req DiffRequest) (DiffPatch, error) {
		return wcTestPatch(req), nil
	}
	a.hooks.loadAuthorIdentity = func(context.Context, *gitRunner, RepoInfo) (AuthorIdentity, error) {
		return hook(context.Background())
	}
	a.scheduler.Switch(1)
	tt := ui.NewTester(func() {
		if a.ctx == nil {
			a.ctx = ui.Current()
		}
		workingCopyView(a, a.newMetaAsync())
	}, 1120, 720)
	t.Cleanup(tt.Close)
	return a, tt
}

func TestWorkcopyIdentityUnconfigured(t *testing.T) {
	a, tt := newIdentityTestFixture(t, wcTestMeta(), func(context.Context) (AuthorIdentity, error) {
		return AuthorIdentity{}, errAuthorIdentityUnconfigured
	})
	waitTesterUntil(t, tt, "unconfigured identity", func() bool { return tt.HasText("未配置作者身份") })
	if tt.HasText("作者身份加载失败") {
		t.Fatalf("unconfigured was worded as a failure: %q", tt.Texts())
	}
	a.commitMessage.Set("feat")
	tt.Frame()
	if b := workcopyButton(t, tt, "提交"); !b.Disabled {
		t.Fatalf("commit enabled without identity: %+v", b)
	}
}

func TestWorkcopyIdentityFailureRetries(t *testing.T) {
	var fail atomic.Bool
	fail.Store(true)
	var calls atomic.Int32
	a, tt := newIdentityTestFixture(t, wcTestMeta(), func(context.Context) (AuthorIdentity, error) {
		calls.Add(1)
		if fail.Load() {
			return AuthorIdentity{}, errors.New("boom")
		}
		return AuthorIdentity{Name: "Ada Lovelace", Email: "ada@example.invalid"}, nil
	})
	waitTesterUntil(t, tt, "identity failure", func() bool { return tt.HasText("作者身份加载失败") })
	if tt.HasText("未配置作者身份") {
		t.Fatalf("a generic failure was worded as unconfigured: %q", tt.Texts())
	}
	a.commitMessage.Set("feat")
	tt.Frame()
	if b := workcopyButton(t, tt, "提交"); !b.Disabled {
		t.Fatalf("commit enabled after identity failure: %+v", b)
	}
	fail.Store(false)
	if err := tt.Click("重试"); err != nil {
		t.Fatalf("click retry: %v", err)
	}
	waitTesterUntil(t, tt, "identity retried", func() bool {
		return tt.HasText("Ada Lovelace <ada@example.invalid>")
	})
	if b := workcopyButton(t, tt, "提交"); b.Disabled {
		t.Fatalf("commit stayed disabled after a successful retry: %+v", b)
	}
	if calls.Load() < 2 {
		t.Fatalf("retry did not read identity again: calls=%d", calls.Load())
	}
}

func TestWorkcopyIdentityLoadingKeepsPanel(t *testing.T) {
	release := make(chan struct{})
	_, tt := newIdentityTestFixture(t, wcTestMeta(), func(context.Context) (AuthorIdentity, error) {
		<-release
		return AuthorIdentity{Name: "Ada Lovelace", Email: "ada@example.invalid"}, nil
	})
	waitTesterUntil(t, tt, "identity loading", func() bool { return tt.HasText("正在加载作者身份…") })
	if !tt.HasText("提交信息") {
		t.Fatalf("message box missing during identity load: %q", tt.Texts())
	}
	close(release)
	waitTesterUntil(t, tt, "identity loaded", func() bool {
		return tt.HasText("Ada Lovelace <ada@example.invalid>")
	})
}

func TestIdentityAsyncDoesNotReloadOnMetaRefresh(t *testing.T) {
	var calls atomic.Int32
	a, tt := newIdentityTestFixture(t, wcTestMeta(), func(context.Context) (AuthorIdentity, error) {
		calls.Add(1)
		return AuthorIdentity{Name: "Ada", Email: "ada@example.invalid"}, nil
	})
	waitTesterUntil(t, tt, "identity loaded", func() bool { return tt.HasText("Ada <ada@example.invalid>") })
	before := calls.Load()
	a.refreshRev.Set(a.refreshRev.Peek() + 1)
	for i := 0; i < 6; i++ {
		tt.Frame()
	}
	if calls.Load() != before {
		t.Fatalf("meta refresh reloaded identity: %d -> %d", before, calls.Load())
	}
	a.reloadAuthorIdentity()
	waitTesterUntil(t, tt, "identity reloaded after identityRev", func() bool {
		return calls.Load() > before
	})
	if calls.Load() != before+1 {
		t.Fatalf("identityRev did not reload identity: %d -> %d", before, calls.Load())
	}
}

func TestWorkcopyFolderRowsAreNotStickyAndKeepFileSelection(t *testing.T) {
	changes := make([]Change, 0, 61)
	for i := 0; i < 60; i++ {
		path := fmt.Sprintf("src/app/f%02d.go", i)
		changes = append(changes, Change{Group: GroupUnstaged, Status: 'M', Path: path, Key: "u\x00" + path})
	}
	changes = append(changes, Change{Group: GroupUnstaged, Status: 'M', Path: "src/readme.md", Key: "u\x00src/readme.md"})
	meta := wcTestMeta()
	meta.Changes = changes
	f := newWCFixture(t, meta)
	if !f.tt.HasText("app") || !f.tt.HasText("f00.go") || !f.tt.HasText("f10.go") {
		t.Fatalf("tree rows missing: %q", f.tt.Texts())
	}
	// Clicking a folder toggles it without clearing the selected change/file.
	f.a.selectedWCFile.Set(changes[0].Key)
	f.tt.Frame()
	if err := f.tt.Click("app"); err != nil {
		t.Fatalf("click app folder: %v", err)
	}
	waitTesterUntil(t, f.tt, "folder collapsed", func() bool { return !f.tt.HasText("f10.go") })
	if f.a.selectedWCFile.Peek() != changes[0].Key {
		t.Fatalf("folder click cleared or replaced the selected file: %q", f.a.selectedWCFile.Peek())
	}
	if err := f.tt.Click("app"); err != nil {
		t.Fatalf("click app folder again: %v", err)
	}
	waitTesterUntil(t, f.tt, "folder expanded", func() bool { return f.tt.HasText("f10.go") })
	if f.a.selectedWCFile.Peek() != changes[0].Key {
		t.Fatalf("folder re-expansion cleared the selected file: %q", f.a.selectedWCFile.Peek())
	}
	appRect, ok := f.tt.Find("app")
	if !ok {
		t.Fatal("app folder row not found before scroll")
	}
	firstRect, ok := f.tt.Find("f00.go")
	if !ok {
		t.Fatal("first file row not found before scroll")
	}
	f.tt.Scroll(ui.Point{X: firstRect.X + 20, Y: firstRect.Y + firstRect.H/2}, 0, 3000)
	f.tt.Frame()
	if appAfter, ok := f.tt.Find("app"); ok && appAfter.Y >= appRect.Y-1 {
		t.Fatalf("folder row stayed sticky at its old position after scrolling: before=%+v after=%+v",
			appRect, appAfter)
	}
	// Scrolling far enough must reveal the sibling file below the 60 files.
	for i := 0; i < 10 && !f.tt.HasText("readme.md"); i++ {
		f.tt.Scroll(ui.Point{X: firstRect.X + 20, Y: firstRect.Y + firstRect.H/2}, 0, 3000)
		f.tt.Frame()
	}
	if !f.tt.HasText("readme.md") {
		t.Fatalf("did not reach the end of the tree: %q", f.tt.Texts())
	}
}

func TestWorkcopyTreeKeyboardSkipsFolders(t *testing.T) {
	paths := []string{"src/app/f00.go", "src/app/f01.go", "src/app/sub/x.go"}
	changes := make([]Change, 0, len(paths))
	for _, path := range paths {
		changes = append(changes, Change{Group: GroupUnstaged, Status: 'M', Path: path, Key: "u\x00" + path})
	}
	meta := wcTestMeta()
	meta.Changes = changes
	f := newWCFixture(t, meta)
	if f.a.selectedWCFile.Peek() != "" {
		t.Fatalf("fixture unexpectedly selected a file: %q", f.a.selectedWCFile.Peek())
	}
	if err := f.tt.Focus("工作区文件"); err != nil {
		t.Fatalf("focus file list: %v", err)
	}
	wantSelected := func(want string) {
		t.Helper()
		if got := f.a.selectedWCFile.Peek(); got != want {
			t.Fatalf("selectedWCFile=%q, want %q", got, want)
		}
	}
	f.tt.Key(0, ui.KeyDown)
	wantSelected(changes[0].Key)
	f.tt.Key(0, ui.KeyDown)
	wantSelected(changes[1].Key)
	f.tt.Key(0, ui.KeyDown)
	wantSelected(changes[2].Key)
	f.tt.Key(0, ui.KeyDown)
	wantSelected(changes[2].Key)
	f.tt.Key(0, ui.KeyUp)
	wantSelected(changes[1].Key)
	f.tt.Key(0, ui.KeyHome)
	wantSelected(changes[0].Key)
	f.tt.Key(0, ui.KeyPageDown)
	wantSelected(changes[2].Key)
	f.tt.Key(0, ui.KeyPageUp)
	wantSelected(changes[0].Key)
	f.tt.Key(0, ui.KeyEnd)
	wantSelected(changes[2].Key)
	f.tt.Key(0, ui.KeyUp)
	wantSelected(changes[1].Key)
}
