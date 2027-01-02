package main

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func gitFlowTestConfig() GitFlowConfig {
	return GitFlowConfig{
		Master: "master", Develop: "develop",
		FeaturePrefix: "feature/", ReleasePrefix: "release/", HotfixPrefix: "hotfix/",
		VersionTagPrefix: "v",
	}
}

func gitFlowTestRepo(t *testing.T) (root string, rr RepoInfo, svc *gitService) {
	t.Helper()
	root = newTestRepo(t)
	testGit(t, root, "branch", "-m", "main", "master")
	rr = opsRepoAt(t, root)
	return root, rr, newGitService(newGitRunner())
}

func TestGitFlowInitStartFinishRealGit(t *testing.T) {
	ctx := context.Background()
	root, rr, svc := gitFlowTestRepo(t)
	cfg := gitFlowTestConfig()

	before, err := svc.ReadGitFlowConfig(ctx, rr)
	if err != nil {
		t.Fatalf("ReadGitFlowConfig before init: %v", err)
	}
	if before.Initialized || before.Master != "" || before.Develop != "" {
		t.Fatalf("fresh repo appears initialized: %+v", before)
	}
	if err := svc.InitGitFlow(ctx, rr, cfg); err != nil {
		t.Fatalf("InitGitFlow: %v", err)
	}
	after, err := svc.ReadGitFlowConfig(ctx, rr)
	if err != nil {
		t.Fatalf("ReadGitFlowConfig after init: %v", err)
	}
	if !after.Initialized || after.Master != "master" || after.Develop != "develop" ||
		after.FeaturePrefix != "feature/" || after.ReleasePrefix != "release/" ||
		after.HotfixPrefix != "hotfix/" || after.VersionTagPrefix != "v" {
		t.Fatalf("read config after init = %+v", after)
	}
	if got := testGit(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != "develop" {
		t.Fatalf("HEAD after init = %q, want develop", got)
	}
	if testGit(t, root, "rev-parse", "develop") != testGit(t, root, "rev-parse", "master") {
		t.Fatal("develop was not created at master")
	}
	if got := testGit(t, root, "config", "--local", "--get", "gitflow.branch.master"); got != "master" {
		t.Fatalf("gitflow.branch.master = %q", got)
	}
	if err := svc.InitGitFlow(ctx, rr, GitFlowConfig{Master: "master", Develop: "develop", FeaturePrefix: "bad prefix", ReleasePrefix: "release/", HotfixPrefix: "hotfix/"}); err == nil {
		t.Fatal("invalid prefix accepted during init")
	}

	// --- feature: start -> commit -> finish --------------------------------
	if err := svc.StartGitFlow(ctx, rr, cfg, GitFlowFeature, "login"); err != nil {
		t.Fatalf("StartGitFlow feature: %v", err)
	}
	if got := testGit(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != "feature/login" {
		t.Fatalf("HEAD after feature start = %q", got)
	}
	if testGit(t, root, "rev-parse", "HEAD") != testGit(t, root, "rev-parse", "develop") {
		t.Fatal("feature branch was not created at develop")
	}
	writeTestFile(t, root, "feature.txt", "feature\n")
	featureCommit := opsCommitAll(t, root, "feature login")
	if err := svc.FinishGitFlow(ctx, rr, cfg, GitFlowFeature, "feature/login"); err != nil {
		t.Fatalf("FinishGitFlow feature: %v", err)
	}
	if got := testGit(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != "develop" {
		t.Fatalf("HEAD after feature finish = %q", got)
	}
	if got := testGit(t, root, "branch", "--list", "feature/login"); got != "" {
		t.Fatalf("feature branch still exists: %q", got)
	}
	testGit(t, root, "merge-base", "--is-ancestor", featureCommit, "develop")
	if fields := strings.Fields(testGit(t, root, "rev-list", "--parents", "-n", "1", "develop")); len(fields) != 3 {
		t.Fatalf("feature finish did not create a merge commit: %v", fields)
	}

	// --- release: start -> commit -> finish (merge master, tag, merge develop)
	if err := svc.StartGitFlow(ctx, rr, cfg, GitFlowRelease, "1.0"); err != nil {
		t.Fatalf("StartGitFlow release: %v", err)
	}
	if got := testGit(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != "release/1.0" {
		t.Fatalf("HEAD after release start = %q", got)
	}
	if testGit(t, root, "rev-parse", "HEAD") != testGit(t, root, "rev-parse", "master") {
		t.Fatal("release branch was not created at master")
	}
	writeTestFile(t, root, "release.txt", "release\n")
	releaseCommit := opsCommitAll(t, root, "prepare release 1.0")
	if err := svc.FinishGitFlow(ctx, rr, cfg, GitFlowRelease, "release/1.0"); err != nil {
		t.Fatalf("FinishGitFlow release: %v", err)
	}
	if got := testGit(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != "develop" {
		t.Fatalf("HEAD after release finish = %q", got)
	}
	if got := testGit(t, root, "branch", "--list", "release/1.0"); got != "" {
		t.Fatalf("release branch still exists: %q", got)
	}
	if got := testGit(t, root, "tag", "--list", "v1.0"); got != "v1.0" {
		t.Fatalf("release tag missing: %q", got)
	}
	if testGit(t, root, "rev-parse", "v1.0^{commit}") != testGit(t, root, "rev-parse", "master") {
		t.Fatal("release tag does not point at master's merge commit")
	}
	testGit(t, root, "merge-base", "--is-ancestor", releaseCommit, "master")
	testGit(t, root, "merge-base", "--is-ancestor", releaseCommit, "develop")
	if fields := strings.Fields(testGit(t, root, "rev-list", "--parents", "-n", "1", "master")); len(fields) != 3 {
		t.Fatalf("release finish did not create a master merge commit: %v", fields)
	}

	// --- hotfix: start -> commit -> finish (merge master, tag, merge develop)
	if err := svc.StartGitFlow(ctx, rr, cfg, GitFlowHotfix, "1.0.1"); err != nil {
		t.Fatalf("StartGitFlow hotfix: %v", err)
	}
	if got := testGit(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != "hotfix/1.0.1" {
		t.Fatalf("HEAD after hotfix start = %q", got)
	}
	writeTestFile(t, root, "hotfix.txt", "hotfix\n")
	hotfixCommit := opsCommitAll(t, root, "fix 1.0.1")
	if err := svc.FinishGitFlow(ctx, rr, cfg, GitFlowHotfix, "hotfix/1.0.1"); err != nil {
		t.Fatalf("FinishGitFlow hotfix: %v", err)
	}
	if got := testGit(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != "develop" {
		t.Fatalf("HEAD after hotfix finish = %q", got)
	}
	if got := testGit(t, root, "branch", "--list", "hotfix/1.0.1"); got != "" {
		t.Fatalf("hotfix branch still exists: %q", got)
	}
	if got := testGit(t, root, "tag", "--list", "v1.0.1"); got != "v1.0.1" {
		t.Fatalf("hotfix tag missing: %q", got)
	}
	if testGit(t, root, "rev-parse", "v1.0.1^{commit}") != testGit(t, root, "rev-parse", "master") {
		t.Fatal("hotfix tag does not point at master's merge commit")
	}
	testGit(t, root, "merge-base", "--is-ancestor", hotfixCommit, "master")
	testGit(t, root, "merge-base", "--is-ancestor", hotfixCommit, "develop")
}

func TestGitFlowRejectsInvalidAndMissingPreconditions(t *testing.T) {
	if msg := validateGitFlowConfig(GitFlowConfig{Master: "master", Develop: "master", FeaturePrefix: "feature/", ReleasePrefix: "release/", HotfixPrefix: "hotfix/"}); msg == "" {
		t.Fatal("master and develop same branch accepted")
	}
	if msg := validateGitFlowConfig(GitFlowConfig{Master: "master", Develop: "develop", FeaturePrefix: "bad prefix", ReleasePrefix: "release/", HotfixPrefix: "hotfix/"}); msg == "" {
		t.Fatal("invalid feature prefix accepted")
	}
	if msg := validateGitFlowConfig(GitFlowConfig{Master: "master", Develop: "develop", FeaturePrefix: "feature/", ReleasePrefix: "", HotfixPrefix: "hotfix/"}); msg == "" {
		t.Fatal("empty release prefix accepted")
	}
	if msg := validateGitFlowConfig(GitFlowConfig{Master: "master", Develop: "develop", FeaturePrefix: "feature/", ReleasePrefix: "release/", HotfixPrefix: "hotfix/", VersionTagPrefix: "v bad"}); msg == "" {
		t.Fatal("invalid version tag prefix accepted")
	}
	cfg := gitFlowTestConfig()
	for _, suffix := range []string{"", "bad name", "..", "-x"} {
		if full, msg := gitFlowNewBranchName(cfg, GitFlowFeature, suffix); msg == "" {
			t.Fatalf("bad suffix %q accepted as %q", suffix, full)
		}
	}
	full, msg := gitFlowNewBranchName(cfg, GitFlowRelease, "2.0")
	if msg != "" || full != "release/2.0" {
		t.Fatalf("release branch name = %q msg=%q", full, msg)
	}
	if tag, msg := gitFlowFinishTag(cfg, GitFlowRelease, "release/2.0"); msg != "" || tag != "v2.0" {
		t.Fatalf("tag = %q msg=%q", tag, msg)
	}

	meta := shellTestMeta()
	meta.Branch = BranchInfo{Name: "master", HasHead: true}
	meta.Refs = []Ref{{Kind: RefLocalBranch, Name: "master", FullName: "refs/heads/master"}}
	if got := gitFlowStartReason(cfg, meta, GitFlowFeature, "x"); !strings.Contains(got, "缺少基础分支") {
		t.Fatalf("missing develop reason = %q", got)
	}
	if got := gitFlowInitReason(cfg, meta); got != "" {
		t.Fatalf("valid init reason = %q", got)
	}
	meta.Refs = append(meta.Refs, Ref{Kind: RefLocalBranch, Name: "develop", FullName: "refs/heads/develop"})
	if got := gitFlowFinishReason(cfg, meta, GitFlowFeature, ""); !strings.Contains(got, "没有可完成") {
		t.Fatalf("no feature finish reason = %q", got)
	}
	meta.Ops.Merge = true
	if got := gitFlowStartReason(cfg, meta, GitFlowFeature, "x"); !strings.Contains(got, "合并") {
		t.Fatalf("ongoing op start reason = %q", got)
	}
	meta.Ops.Merge = false
	meta.Refs = append(meta.Refs,
		Ref{Kind: RefLocalBranch, Name: "release/2.0", FullName: "refs/heads/release/2.0"},
		Ref{Kind: RefTag, Name: "v2.0", FullName: "refs/tags/v2.0"},
	)
	if got := gitFlowFinishReason(cfg, meta, GitFlowRelease, "release/2.0"); !strings.Contains(got, "标签已存在") {
		t.Fatalf("existing tag reason = %q", got)
	}
}

func TestGitFlowServiceFailuresDoNotPretendSuccess(t *testing.T) {
	ctx := context.Background()
	root, rr, svc := gitFlowTestRepo(t)
	cfg := gitFlowTestConfig()
	if err := svc.StartGitFlow(ctx, rr, cfg, GitFlowFeature, "x"); err == nil {
		t.Fatal("StartGitFlow succeeded before initialization/develop exists")
	}
	if got := testGit(t, root, "branch", "--format=%(refname:short)"); got != "master" {
		t.Fatalf("failed start created branches: %q", got)
	}
	if err := svc.FinishGitFlow(ctx, rr, cfg, GitFlowFeature, "feature/x"); err == nil {
		t.Fatal("FinishGitFlow succeeded for missing branch")
	}
	if err := svc.InitGitFlow(ctx, rr, cfg); err != nil {
		t.Fatalf("init: %v", err)
	}
	if err := svc.StartGitFlow(ctx, rr, cfg, GitFlowFeature, "x"); err != nil {
		t.Fatalf("start feature: %v", err)
	}
	if err := svc.StartGitFlow(ctx, rr, cfg, GitFlowFeature, "x"); err == nil {
		t.Fatal("duplicate branch start succeeded")
	}
	if err := svc.StartGitFlow(ctx, rr, cfg, GitFlowFeature, "bad name"); err == nil {
		t.Fatal("invalid name start succeeded")
	}
	if err := svc.FinishGitFlow(ctx, rr, cfg, GitFlowFeature, "feature/not-there"); err == nil {
		t.Fatal("finish nonexistent branch succeeded")
	}
	// A finished release with an existing tag must fail before mutating master.
	if err := svc.StartGitFlow(ctx, rr, cfg, GitFlowRelease, "3.0"); err != nil {
		t.Fatalf("start release: %v", err)
	}
	writeTestFile(t, root, "r3.txt", "r3\n")
	opsCommitAll(t, root, "release 3")
	if err := svc.FinishGitFlow(ctx, rr, cfg, GitFlowRelease, "release/3.0"); err != nil {
		t.Fatalf("finish release: %v", err)
	}
	beforeMaster := testGit(t, root, "rev-parse", "master")
	if err := svc.StartGitFlow(ctx, rr, cfg, GitFlowRelease, "3.0"); err != nil {
		t.Fatalf("start release with existing tag: %v", err)
	}
	if err := svc.FinishGitFlow(ctx, rr, cfg, GitFlowRelease, "release/3.0"); err == nil {
		t.Fatal("finish release succeeded although its tag already exists")
	}
	if after := testGit(t, root, "rev-parse", "master"); after != beforeMaster {
		t.Fatalf("failed finish moved master: %s -> %s", beforeMaster, after)
	}
}

func TestGitFlowDialogInitAndFlows(t *testing.T) {
	root, rr, _ := gitFlowTestRepo(t)
	_ = root
	m, err := loadMeta(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	a, _, tt := dialogFixture(t, m)
	a.hooks.loadMeta = func(ctx context.Context, g *gitRunner, rr RepoInfo) (Meta, error) {
		return loadMeta(ctx, g, rr)
	}
	// Open through the real toolbar action, not by calling the dialog hook.
	clickRoleButton(t, tt, "Git工作流")
	waitDialogUntil(t, tt, "Git Flow init form", func() bool { return tt.HasText("初始化 Git Flow") && tt.HasText("master 分支") })
	st := a.dialogs().gitFlow
	if st.master.Peek() != "master" || st.develop.Peek() != "develop" {
		t.Fatalf("init form defaults master=%q develop=%q", st.master.Peek(), st.develop.Peek())
	}
	if st.featurePrefix.Peek() != "feature/" {
		t.Fatalf("init form feature prefix=%q", st.featurePrefix.Peek())
	}
	// Claiming to initialize with an invalid prefix must keep an inline reason
	// and disabled button, never report success.
	st.featurePrefix.Set("bad prefix")
	tt.Frame()
	if !anyDisabledButton(tt, "初始化 Git Flow") || !tt.HasText("feature 分支前缀无效") {
		t.Fatalf("invalid prefix did not disable init with reason: %q", tt.Texts())
	}
	st.featurePrefix.Set("feature/")
	tt.Frame()
	clickRoleButton(t, tt, "初始化 Git Flow")
	waitDialogUntil(t, tt, "Git Flow initialized view", func() bool {
		_, ok := tt.AccessByRole(ui.RoleButton, "开始分支")
		return ok
	})
	if !st.cfg.Initialized {
		t.Fatalf("dialog config not initialized: %+v", st.cfg)
	}
	if got := testGit(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != "develop" {
		t.Fatalf("real init did not switch to develop: %q", got)
	}

	// Start and finish Feature through the actual dialog controls.
	st.suffix.Set("login")
	tt.Frame()
	tt.Frame()
	clickRoleButton(t, tt, "开始分支")
	waitDialogUntil(t, tt, "feature branch created", func() bool {
		return a.busyCount.Peek() == 0 && st.finishBranch.Peek() == "feature/login"
	})
	if got := testGit(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != "feature/login" {
		t.Fatalf("dialog start did not switch to feature branch: %q", got)
	}
	writeTestFile(t, root, "dialog-feature.txt", "x\n")
	opsCommitAll(t, root, "dialog feature")
	// The meta refresh after start populates the finish selection.
	waitDialogUntil(t, tt, "feature candidate listed", func() bool {
		info, ok := tt.AccessByRole(ui.RoleButton, "完成分支")
		return ok && !info.Disabled && st.finishBranch.Peek() == "feature/login"
	})
	clickRoleButton(t, tt, "完成分支")
	waitDialogUntil(t, tt, "feature branch finished", func() bool {
		return a.busyCount.Peek() == 0
	})
	if err := opsGitErr(root, "rev-parse", "--verify", "refs/heads/feature/login"); err == nil {
		t.Fatal("dialog finish left the feature branch behind")
	}
	if got := testGit(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != "develop" {
		t.Fatalf("dialog finish did not return to develop: %q", got)
	}
}

func TestGitFlowConflictFinishRefreshesOpsAndDisablesDialog(t *testing.T) {
	ctx := context.Background()
	root, rr, svc := gitFlowTestRepo(t)
	cfg := gitFlowTestConfig()
	if err := svc.InitGitFlow(ctx, rr, cfg); err != nil {
		t.Fatalf("init: %v", err)
	}
	if err := svc.StartGitFlow(ctx, rr, cfg, GitFlowFeature, "conflict"); err != nil {
		t.Fatalf("start feature: %v", err)
	}
	writeTestFile(t, root, "conflict.txt", "feature\n")
	opsCommitAll(t, root, "feature conflict")
	testGit(t, root, "switch", "-q", "develop")
	writeTestFile(t, root, "conflict.txt", "develop\n")
	opsCommitAll(t, root, "develop conflict")
	m, err := loadMeta(ctx, newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	if m.Ops.Merge {
		t.Fatal("fixture already in a merge")
	}
	a, _, tt := dialogFixture(t, m)
	a.hooks.loadMeta = func(ctx context.Context, g *gitRunner, rr RepoInfo) (Meta, error) {
		return loadMeta(ctx, g, rr)
	}
	clickRoleButton(t, tt, "Git工作流")
	waitDialogUntil(t, tt, "initialized Git Flow dialog", func() bool {
		return a.dialogs().gitFlow.cfg.Initialized && tt.HasText("Git Flow 已初始化")
	})
	st := a.dialogs().gitFlow
	waitDialogUntil(t, tt, "finish candidate ready", func() bool {
		info, ok := tt.AccessByRole(ui.RoleButton, "完成分支")
		return ok && !info.Disabled && st.finishBranch.Peek() == "feature/conflict"
	})
	clickRoleButton(t, tt, "完成分支")
	waitTesterReal(t, tt, "conflict meta refreshed", func() bool {
		return st.meta.Ops.Merge
	})
	tt.Frame()
	if !tt.HasText("操作产生了未合并的冲突") || !tt.HasText("请先完成或中止进行中的合并、变基、拣选或回退") {
		t.Fatalf("conflict dialog lacks refreshed error/disabled reason: %q", tt.Texts())
	}
	if !anyDisabledButton(tt, "开始分支") || !anyDisabledButton(tt, "完成分支") {
		t.Fatalf("Git Flow actions still enabled during merge conflict: %q", tt.Texts())
	}
}
