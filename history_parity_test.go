package main

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
)

func argsContainInOrder(args []string, want ...string) bool {
	i := 0
	for _, arg := range args {
		if i < len(want) && arg == want[i] {
			i++
		}
	}
	return i == len(want)
}

func TestBuildHistoryArgsAllBranchesAndOrder(t *testing.T) {
	q := HistoryQuery{Scope: HistoryAllBranches, ShowRemote: true, Order: HistoryDateOrder, Author: "ignored"}
	args, err := buildHistoryArgs(q, 400)
	if err != nil {
		t.Fatal(err)
	}
	if !argsContainInOrder(args, "log", "--date-order", "-n", "400", "--decorate=full", "-z",
		"--format="+logFormat, "--branches", "--tags", "--remotes", "--") {
		t.Fatalf("args = %#v", args)
	}
	if args[len(args)-1] != "--" {
		t.Fatalf("missing terminator: %#v", args)
	}
	if !containsArg(args, "--no-show-signature") {
		t.Fatalf("history log must ignore log.showSignature config: %#v", args)
	}

	q.ShowRemote = false
	q.Author = ""
	args, err = buildHistoryArgs(q, 800)
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"--remotes", "--author=ignored"} {
		if containsArg(args, unwanted) {
			t.Fatalf("unexpected %q in %#v", unwanted, args)
		}
	}
	if !argsContainInOrder(args, "--branches", "--tags", "--") {
		t.Fatalf("args = %#v", args)
	}
}

func TestBuildHistoryArgsScopesAndErrors(t *testing.T) {
	args, err := buildHistoryArgs(HistoryQuery{Scope: HistoryCurrentBranch, Order: HistoryAncestorOrder}, 400)
	if err != nil {
		t.Fatal(err)
	}
	if !argsContainInOrder(args, "log", "--topo-order", "-n", "400", "HEAD", "--") {
		t.Fatalf("current args = %#v", args)
	}
	args, err = buildHistoryArgs(HistoryQuery{Scope: HistoryRef, Ref: "feature/x"}, 400)
	if err != nil || !argsContainInOrder(args, "--date-order", "feature/x", "--") {
		t.Fatalf("ref args = %#v err=%v", args, err)
	}
	for _, q := range []HistoryQuery{
		{Scope: HistoryRef},
		{Scope: HistoryRef, Ref: "-bad"},
		{Scope: HistoryCurrentBranch, Ref: "-bad"},
		{Scope: HistoryAllBranches, Ref: "main"},
		{Scope: HistoryScope(99)},
		{Scope: HistoryAllBranches, Order: HistoryOrder(9)},
	} {
		if _, err := buildHistoryArgs(q, 400); err == nil {
			t.Errorf("buildHistoryArgs(%#v) succeeded, want error", q)
		}
	}
	for _, limit := range []int{0, 1, 401, -400} {
		if _, err := buildHistoryArgs(HistoryQuery{}, limit); err == nil {
			t.Errorf("limit %d accepted", limit)
		}
	}
}

func containsArg(args []string, want string) bool {
	for _, a := range args {
		if a == want {
			return true
		}
	}
	return false
}

func subjectsOf(rows []CommitRow) map[string]bool {
	out := make(map[string]bool, len(rows))
	for _, r := range rows {
		out[r.Subject] = true
	}
	return out
}

func TestLoadHistoryScopesAndRealGitFilter(t *testing.T) {
	root := newTestRepo(t)
	writeTestFile(t, root, "base.txt", "base\n")
	testGit(t, root, "add", "--", "base.txt")
	testGit(t, root, "commit", "-qm", "base")
	testGit(t, root, "branch", "feature")
	writeTestFile(t, root, "main.txt", "main\n")
	testGit(t, root, "add", "--", "main.txt")
	testGit(t, root, "commit", "-qm", "main work")

	testGit(t, root, "checkout", "-q", "feature")
	writeTestFile(t, root, "feature.txt", "feature\n")
	testGit(t, root, "add", "--", "feature.txt")
	testGit(t, root, "-c", "user.name=Grace Hopper", "-c", "user.email=grace@example.invalid",
		"commit", "-qm", "feature work")

	testGit(t, root, "checkout", "-q", "main")
	testGit(t, root, "branch", "remote-seed")
	testGit(t, root, "checkout", "-q", "remote-seed")
	writeTestFile(t, root, "remote.txt", "remote\n")
	testGit(t, root, "add", "--", "remote.txt")
	testGit(t, root, "-c", "user.name=Remote Author", "-c", "user.email=remote@example.invalid",
		"commit", "-qm", "remote work")
	remoteHash := testGit(t, root, "rev-parse", "HEAD")
	testGit(t, root, "update-ref", "refs/remotes/origin/remote-seed", remoteHash)
	testGit(t, root, "checkout", "-q", "main")
	testGit(t, root, "branch", "-D", "remote-seed")

	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	g := newGitRunner()
	allNoRemote, err := loadHistory(ctx, g, rr, HistoryQuery{Scope: HistoryAllBranches}, 400, 1)
	if err != nil {
		t.Fatal(err)
	}
	got := subjectsOf(allNoRemote.Commits)
	if !got["base"] || !got["main work"] || !got["feature work"] || got["remote work"] {
		t.Fatalf("all without remotes subjects=%v", got)
	}
	allWithRemote, err := loadHistory(ctx, g, rr, HistoryQuery{Scope: HistoryAllBranches, ShowRemote: true}, 400, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !subjectsOf(allWithRemote.Commits)["remote work"] {
		t.Fatalf("show remote did not include remote-only commit: %v", subjectsOf(allWithRemote.Commits))
	}
	current, err := loadHistory(ctx, g, rr, HistoryQuery{Scope: HistoryCurrentBranch, Ref: "main"}, 400, 1)
	if err != nil {
		t.Fatal(err)
	}
	got = subjectsOf(current.Commits)
	if !got["base"] || !got["main work"] || got["feature work"] || got["remote work"] {
		t.Fatalf("current branch subjects=%v", got)
	}
	ref, err := loadHistory(ctx, g, rr, HistoryQuery{Scope: HistoryRef, Ref: "feature", Order: HistoryAncestorOrder}, 400, 1)
	if err != nil {
		t.Fatal(err)
	}
	got = subjectsOf(ref.Commits)
	if !got["base"] || !got["feature work"] || got["main work"] || got["remote work"] {
		t.Fatalf("feature subjects=%v", got)
	}

	grace := filterHistoryByAuthor(allNoRemote.Commits, "GRACE")
	if len(grace) != 1 || grace[0].Subject != "feature work" {
		t.Fatalf("author filter = %#v", grace)
	}
	byEmail := filterHistoryByAuthor(allNoRemote.Commits, "example.invalid")
	if len(byEmail) != len(allNoRemote.Commits) {
		t.Fatalf("email filter got %d of %d", len(byEmail), len(allNoRemote.Commits))
	}
	if got := filterHistoryByAuthor(allNoRemote.Commits, `[a.+`); len(got) != 0 {
		t.Fatalf("literal regex-like filter matched %d", len(got))
	}
	if got := filterHistoryByAuthor(allNoRemote.Commits, "  "); len(got) != len(allNoRemote.Commits) {
		t.Fatalf("empty filter changed rows: %d", len(got))
	}
}

func TestHistoryAuthorFilterDoesNotReloadGit(t *testing.T) {
	meta := shellTestMeta()
	raw := []Commit{
		{Hash: strings.Repeat("a", 40), ShortHash: "aaaaaaa", Subject: "one", AuthorName: "Ada Lovelace", AuthorEmail: "ada@example.invalid"},
		{Hash: strings.Repeat("b", 40), ShortHash: "bbbbbbb", Subject: "two", AuthorName: "Grace Hopper", AuthorEmail: "grace@example.invalid"},
	}
	rows, maxLanes := layoutGraph(raw)
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
	var loads atomic.Int32
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		loads.Add(1)
		return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: rows, MaxLanes: maxLanes}, nil
	}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	a.setSidebarPick(meta, sidebarRow{Key: "history", Kind: sideWorkspace})
	waitTesterUntil(t, tt, "history loaded", func() bool { return loads.Load() >= 1 })
	before := loads.Load()
	a.historyAuthor.Set("Ada")
	for i := 0; i < 8; i++ {
		tt.Frame()
	}
	if after := loads.Load(); after != before {
		t.Fatalf("author filter reloaded git: loads %d -> %d", before, after)
	}
	if got := filterHistoryByAuthor(rows, "ada"); len(got) != 1 || got[0].Subject != "one" {
		t.Fatalf("author rows = %#v", got)
	}
}

func TestHistoryQueryControlsDriveLoad(t *testing.T) {
	meta := shellTestMeta()
	rows, maxLanes := layoutGraph([]Commit{
		{Hash: strings.Repeat("a", 40), ShortHash: "aaaaaaa", Subject: "one", AuthorName: "Ada Lovelace"},
	})
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
	queries := make(chan HistoryQuery, 16)
	var loads atomic.Int32
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		loads.Add(1)
		queries <- q
		return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: rows, MaxLanes: maxLanes}, nil
	}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	a.setSidebarPick(meta, sidebarRow{Key: "history", Kind: sideWorkspace})
	waitTesterUntil(t, tt, "initial history query", func() bool { return loads.Load() >= 1 })

	waitQuery := func(what string, want func(HistoryQuery) bool) HistoryQuery {
		t.Helper()
		var got HistoryQuery
		found := false
		waitTesterUntil(t, tt, what, func() bool {
			for {
				select {
				case got = <-queries:
					if want(got) {
						found = true
						return true
					}
				default:
					return false
				}
			}
		})
		if !found {
			t.Fatalf("%s: no matching query", what)
		}
		return got
	}
	q := waitQuery("default all-branches query", func(q HistoryQuery) bool { return q.Scope == HistoryAllBranches })
	if q.ShowRemote != true || q.Order != HistoryDateOrder || q.Author != "" {
		t.Fatalf("default query = %#v", q)
	}
	a.historyShowRemote.Set(false)
	q = waitQuery("show remote toggle", func(q HistoryQuery) bool { return !q.ShowRemote })
	if q.Scope != HistoryAllBranches {
		t.Fatalf("show remote changed scope: %#v", q)
	}
	a.historyOrder.Set(HistoryAncestorOrder)
	q = waitQuery("ancestor order", func(q HistoryQuery) bool { return q.Order == HistoryAncestorOrder })
	if q.Scope != HistoryAllBranches || q.ShowRemote {
		t.Fatalf("order query = %#v", q)
	}
	a.historyAllBranches.Set(false)
	q = waitQuery("current branch query", func(q HistoryQuery) bool { return q.Scope == HistoryCurrentBranch })
	if q.Ref != "main" {
		t.Fatalf("current query ref = %#v", q)
	}
	a.historyRef.Set("feature/x")
	q = waitQuery("explicit ref query", func(q HistoryQuery) bool { return q.Scope == HistoryRef })
	if q.Ref != "feature/x" {
		t.Fatalf("explicit query = %#v", q)
	}
}

func TestHistoryDeletedRefFallsBackToAll(t *testing.T) {
	a, _ := newViewTestApp(appTestConfig())
	meta := Meta{Repo: fakeRepo("/repo/lithe"), Branch: BranchInfo{Name: "main", HasHead: true}}
	a.sidebarPick.Set("b:refs/heads/gone")
	a.historyRef.Set("gone")
	a.historyAllBranches.Set(false)
	a.applyMetaDefaults(meta)
	if a.sidebarPick.Peek() != "history" || a.historyRef.Peek() != "" || !a.historyAllBranches.Peek() {
		t.Fatalf("fallback pick=%q ref=%q all=%v", a.sidebarPick.Peek(), a.historyRef.Peek(), a.historyAllBranches.Peek())
	}
}

func TestHistoryScopeControlSurvivesMetaRefresh(t *testing.T) {
	a, _ := newViewTestApp(appTestConfig())
	meta := shellTestMeta()
	branchRow := sidebarRow{Key: "b:refs/heads/feature/x", Kind: sideLocalBranch, Ref: "feature/x"}
	a.setSidebarPick(meta, branchRow)
	if a.historyRef.Peek() != "feature/x" || a.historyAllBranches.Peek() {
		t.Fatalf("branch pick ref=%q all=%v", a.historyRef.Peek(), a.historyAllBranches.Peek())
	}
	a.applyMetaDefaults(meta)
	if a.historyRef.Peek() != "feature/x" || a.historyAllBranches.Peek() {
		t.Fatalf("branch pick not stable: ref=%q all=%v", a.historyRef.Peek(), a.historyAllBranches.Peek())
	}
	a.setHistoryScope(true)
	a.applyMetaDefaults(meta)
	if a.sidebarPick.Peek() != "history" || a.historyRef.Peek() != "" || !a.historyAllBranches.Peek() {
		t.Fatalf("all-branches control rolled back: pick=%q ref=%q all=%v",
			a.sidebarPick.Peek(), a.historyRef.Peek(), a.historyAllBranches.Peek())
	}
	a.setHistoryScope(false)
	a.applyMetaDefaults(meta)
	if a.historyRef.Peek() != "" || a.historyAllBranches.Peek() {
		t.Fatalf("current-branch control rolled back: ref=%q all=%v",
			a.historyRef.Peek(), a.historyAllBranches.Peek())
	}
}

func TestHistoryTitleAndShowRemoteQuery(t *testing.T) {
	meta := shellTestMeta()
	if got := historyDisplayRef(meta, "", true); got != "所有分支" {
		t.Fatalf("all-branches title = %q", got)
	}
	if got := historyDisplayRef(meta, "", false); got != meta.Branch.Name {
		t.Fatalf("current title = %q", got)
	}
	all := historyQueryFor(meta, true, "", false, HistoryAncestorOrder)
	if all.Scope != HistoryAllBranches || all.ShowRemote || all.Order != HistoryAncestorOrder {
		t.Fatalf("all query = %#v", all)
	}
	current := historyQueryFor(meta, false, "", true, HistoryDateOrder)
	if current.Scope != HistoryCurrentBranch || current.ShowRemote {
		t.Fatalf("current query must not include irrelevant show-remote: %#v", current)
	}
	explicit := historyQueryFor(meta, false, "feature/x", true, HistoryDateOrder)
	if explicit.Scope != HistoryRef || explicit.ShowRemote {
		t.Fatalf("ref query must not include irrelevant show-remote: %#v", explicit)
	}
}

func TestUnbornRepositoryDoesNotLoadHistory(t *testing.T) {
	meta := shellTestMeta()
	meta.Branch = BranchInfo{Name: "main", HasHead: false}
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
	var loads atomic.Int32
	a.hooks.loadHistory = func(context.Context, *gitRunner, RepoInfo, HistoryQuery, int, int) (LogModel, error) {
		loads.Add(1)
		return LogModel{}, nil
	}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "empty repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	a.openHistoryWorkspace()
	waitTesterUntil(t, tt, "unborn synthetic uncommitted row", func() bool {
		return tt.HasText("未提交的更改") && tt.HasText("2 个文件")
	})
	if loads.Load() != 0 {
		t.Fatalf("unborn repository called loadHistory %d times", loads.Load())
	}
	if err := tt.Click("未提交的更改"); err != nil {
		t.Fatalf("select unborn synthetic row: %v", err)
	}
	waitTesterUntil(t, tt, "unborn synthetic row shows shared file area", func() bool {
		return a.selectedCommit.Peek() == historyUncommittedHash &&
			tt.HasText("已暂存文件 (1 文件)") && tt.HasText("未暂存文件 (1 文件)")
	})
	if loads.Load() != 0 {
		t.Fatalf("unborn repository loaded history after synthetic selection: %d", loads.Load())
	}
	if tt.HasText("提交信息") || tt.HasText("立即推送变更") {
		t.Fatalf("unborn History showed the File Status commit box: %q", tt.Texts())
	}
}

func TestUnbornRepositoryWithoutChangesKeepsEmptyHistory(t *testing.T) {
	meta := shellTestMeta()
	meta.Branch = BranchInfo{Name: "main", HasHead: false}
	meta.Changes = nil
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
	var loads atomic.Int32
	a.hooks.loadHistory = func(context.Context, *gitRunner, RepoInfo, HistoryQuery, int, int) (LogModel, error) {
		loads.Add(1)
		return LogModel{}, nil
	}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "empty repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	a.openHistoryWorkspace()
	waitTesterUntil(t, tt, "empty history state", func() bool { return tt.HasText("还没有提交") })
	if tt.HasText("未提交的更改") {
		t.Fatalf("clean unborn repository rendered a synthetic change row: %q", tt.Texts())
	}
	if loads.Load() != 0 {
		t.Fatalf("clean unborn repository called loadHistory %d times", loads.Load())
	}
}

func TestCurrentHistoryQueryDefaultsAndScopes(t *testing.T) {
	a, _ := newViewTestApp(appTestConfig())
	meta := Meta{Branch: BranchInfo{Name: "main", HasHead: true}}
	q := a.currentHistoryQuery(meta)
	if q.Scope != HistoryAllBranches || !q.ShowRemote || q.Order != HistoryDateOrder || q.Author != "" {
		t.Fatalf("default query = %#v", q)
	}
	a.historyAllBranches.Set(false)
	a.historyRef.Set("feature/x")
	q = a.currentHistoryQuery(meta)
	if q.Scope != HistoryRef || q.Ref != "feature/x" {
		t.Fatalf("ref query = %#v", q)
	}
	a.historyRef.Set("")
	meta.Branch.Detached = true
	q = a.currentHistoryQuery(meta)
	if q.Scope != HistoryCurrentBranch || q.Ref != "HEAD" {
		t.Fatalf("detached query = %#v", q)
	}
}
