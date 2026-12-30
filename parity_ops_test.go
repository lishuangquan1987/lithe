package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPullArgsValidation(t *testing.T) {
	base := PullRequest{Remote: "origin", RemoteBranch: "main", LocalBranch: "main", CommitMerge: true}
	args, err := pullArgs(base)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"pull", "--no-edit", "--no-rebase", "origin", "main"}; !reflect.DeepEqual(args, want) {
		t.Fatalf("default pull args = %#v, want %#v", args, want)
	}
	all := base
	all.IncludeMessages, all.NoFastForward = true, true
	args, err = pullArgs(all)
	if err != nil || !containsArg(args, "--log") || !containsArg(args, "--no-ff") {
		t.Fatalf("options args=%#v err=%v", args, err)
	}
	rebase := base
	rebase.Rebase = true
	args, err = pullArgs(rebase)
	if err != nil || !containsArg(args, "--rebase") || containsArg(args, "--no-edit") || containsArg(args, "--no-rebase") {
		t.Fatalf("rebase args=%#v err=%v", args, err)
	}
	for _, bad := range []PullRequest{
		func() PullRequest { r := base; r.Rebase = true; r.NoFastForward = true; return r }(),
		func() PullRequest { r := base; r.Rebase = true; r.IncludeMessages = true; return r }(),
		func() PullRequest { r := base; r.Rebase = true; r.CommitMerge = false; return r }(),
		func() PullRequest { r := base; r.CommitMerge = false; r.IncludeMessages = true; return r }(),
		{Remote: "", RemoteBranch: "main", CommitMerge: true},
		{Remote: "-bad", RemoteBranch: "main", CommitMerge: true},
		{Remote: "origin", RemoteBranch: "", CommitMerge: true},
		{Remote: "origin", RemoteBranch: "main", LocalBranch: "bad name", CommitMerge: true},
	} {
		if _, err := pullArgs(bad); err == nil {
			t.Errorf("pullArgs(%#v) succeeded", bad)
		}
	}
}

func TestMergeArgsValidation(t *testing.T) {
	args, err := mergeArgs("feature", MergeOptions{IncludeMessages: true, NoFastForward: true, RenameThreshold: 90})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"merge", "--no-edit", "--log", "--no-ff", "-X", "find-renames=90%", "feature"}; !reflect.DeepEqual(args, want) {
		t.Fatalf("merge args = %#v, want %#v", args, want)
	}
	args, err = mergeArgs("feature", MergeOptions{Rebase: true})
	if err != nil || !reflect.DeepEqual(args, []string{"rebase", "feature"}) {
		t.Fatalf("rebase args=%#v err=%v", args, err)
	}
	for _, bad := range []struct {
		rev string
		o   MergeOptions
	}{
		{"-bad", MergeOptions{}},
		{"", MergeOptions{}},
		{"feature", MergeOptions{NoCommit: true, IncludeMessages: true}},
		{"feature", MergeOptions{Rebase: true, NoFastForward: true}},
		{"feature", MergeOptions{Rebase: true, NoCommit: true}},
		{"feature", MergeOptions{RenameThreshold: 101}},
		{"feature", MergeOptions{RenameThreshold: -1}},
	} {
		if _, err := mergeArgs(bad.rev, bad.o); err == nil {
			t.Errorf("mergeArgs(%q,%#v) succeeded", bad.rev, bad.o)
		}
	}
}

func TestPushCommandsAndRemoteURLRedaction(t *testing.T) {
	req := PushRequest{Remote: "origin", AllTags: true, Branches: []PushBranchPlan{
		{Local: "main", RemoteBranch: "main"},
		{Local: "work", RemoteBranch: "team/work", Track: true, Force: true},
	}}
	cmds, err := pushCommands(req)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"push", "origin", "main:main"},
		{"push", "-u", "--force-with-lease", "origin", "work:team/work"},
		{"push", "origin", "--tags"},
	}
	if !reflect.DeepEqual(cmds, want) {
		t.Fatalf("push commands = %#v, want %#v", cmds, want)
	}
	for _, bad := range []PushRequest{
		{Remote: "origin"},
		{Remote: "", Branches: []PushBranchPlan{{Local: "main"}}},
		{Remote: "origin", Branches: []PushBranchPlan{{Local: ""}}},
		{Remote: "origin", Branches: []PushBranchPlan{{Local: "main", RemoteBranch: "bad name"}}},
	} {
		if _, err := pushCommands(bad); err == nil {
			t.Errorf("pushCommands(%#v) succeeded", bad)
		}
	}

	root := opsInitEmptyRepo(t)
	writeTestFile(t, root, "base.txt", "base\n")
	testGit(t, root, "add", "--", "base.txt")
	testGit(t, root, "commit", "-qm", "base")
	testGit(t, root, "remote", "add", "secret", "https://user:secret@example.invalid/repo.git")
	testGit(t, root, "remote", "add", "query1", "https://host.invalid/repo.git?access_token=SECRET123")
	testGit(t, root, "remote", "add", "query2", "https://host.invalid/repo.git?private_token=SECRET456")
	testGit(t, root, "remote", "add", "rawat", "https://user:p@ss@host.invalid/repo.git")
	rr := opsRepoAt(t, root)
	urls, err := newGitService(newGitRunner()).RemoteURLs(context.Background(), rr)
	if err != nil {
		t.Fatal(err)
	}
	if got := urls["secret"]; strings.Contains(got, "user") || strings.Contains(got, "secret") ||
		!strings.Contains(got, "example.invalid/repo.git") {
		t.Fatalf("credential URL not redacted: %q", got)
	}
	for name, secret := range map[string]string{
		"query1": "SECRET123", "query2": "SECRET456", "rawat": "p@ss",
	} {
		if got := urls[name]; strings.Contains(got, secret) {
			t.Errorf("%s URL leaked %q: %q", name, secret, got)
		}
	}
}

func TestStashArgsValidation(t *testing.T) {
	cases := []struct {
		o        StashOptions
		supports bool
		want     []string
		wantErr  bool
	}{
		{StashOptions{}, true, []string{"stash", "push"}, false},
		{StashOptions{Message: "wip"}, true, []string{"stash", "push", "-m", "wip"}, false},
		{StashOptions{IncludeUntracked: true}, true, []string{"stash", "push", "--include-untracked"}, false},
		{StashOptions{StagedOnly: true}, true, []string{"stash", "push", "--staged"}, false},
		{StashOptions{StagedOnly: true}, false, nil, true},
		{StashOptions{AllStash: true}, true, []string{"stash", "push", "--all"}, false},
		{StashOptions{KeepIndex: true}, true, []string{"stash", "push", "--keep-index"}, false},
		{StashOptions{Paths: []string{"a.txt"}}, true, []string{"stash", "push", "--", "a.txt"}, false},
		{StashOptions{StagedOnly: true, Paths: []string{"a.txt"}}, true, nil, true},
		{StashOptions{AllStash: true, Paths: []string{"a.txt"}}, true, nil, true},
		{StashOptions{StagedOnly: true, KeepIndex: true}, true, nil, true},
		{StashOptions{IncludeUntracked: true, KeepIndex: true}, true, nil, true},
		{StashOptions{AllStash: true, IncludeUntracked: true}, true, nil, true},
		{StashOptions{IncludeUntracked: true, StagedOnly: true}, true, nil, true},
	}
	for _, tc := range cases {
		got, err := stashArgs(tc.o, tc.supports)
		if tc.wantErr {
			if err == nil {
				t.Errorf("stashArgs(%#v,%v) = %#v, want error", tc.o, tc.supports, got)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("stashArgs(%#v,%v) = %#v err=%v, want %#v", tc.o, tc.supports, got, err, tc.want)
		}
	}
}

func TestStashStagedRequiresGit235(t *testing.T) {
	for _, tc := range []struct {
		version string
		want    bool
	}{
		{"git version 2.34.1\n", false},
		{"git version 2.35.0\n", true},
		{"git version 3.0.0\n", true},
	} {
		t.Run(strings.TrimSpace(tc.version), func(t *testing.T) {
			h := gitxHelperExe(t)
			t.Setenv("LITHE_GITX_VERSION_TEXT", tc.version)
			g := newGitRunner()
			g.exe = h
			got, err := g.supportsStashStaged(context.Background())
			if err != nil || got != tc.want {
				t.Fatalf("supports=%v err=%v want=%v", got, err, tc.want)
			}
		})
	}
}

func TestOpControlArgs(t *testing.T) {
	for _, tc := range []struct {
		op, control string
		want        []string
		wantErr     bool
	}{
		{"merge", "continue", []string{"merge", "--continue"}, false},
		{"merge", "abort", []string{"merge", "--abort"}, false},
		{"merge", "skip", nil, true},
		{"rebase", "skip", []string{"rebase", "--skip"}, false},
		{"cherry-pick", "abort", []string{"cherry-pick", "--abort"}, false},
		{"revert", "continue", []string{"revert", "--continue"}, false},
		{"unknown", "abort", nil, true},
		{"rebase", "nope", nil, true},
	} {
		got, err := opControlArgs(tc.op, tc.control)
		if tc.wantErr {
			if err == nil {
				t.Errorf("opControlArgs(%s,%s) succeeded: %#v", tc.op, tc.control, got)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("opControlArgs(%s,%s) = %#v err=%v", tc.op, tc.control, got, err)
		}
	}
}

func TestRemoteAndPushAndPullOperations(t *testing.T) {
	bare := filepath.Join(t.TempDir(), "remote.git")
	testGit(t, filepath.Dir(bare), "init", "--bare", "-q", "-b", "main", bare)
	root := opsInitEmptyRepo(t)
	writeTestFile(t, root, "base.txt", "base\n")
	opsCommitAll(t, root, "base")
	testGit(t, root, "remote", "add", "origin", bare)
	testGit(t, root, "push", "-u", "origin", "main")
	svc := newGitService(newGitRunner())
	ctx := context.Background()
	rr := opsRepoAt(t, root)
	testGit(t, root, "tag", "v1")
	if err := svc.PushWithOptions(ctx, rr, PushRequest{Remote: "origin", AllTags: true}); err != nil {
		t.Fatalf("push tags only: %v", err)
	}
	if out := testGit(t, bare, "tag", "--list"); !strings.Contains(out, "v1") {
		t.Fatalf("pushtags: %q", out)
	}
	if err := svc.CreateBranchEx(ctx, rr, "work", "HEAD", false); err != nil {
		t.Fatal(err)
	}
	if err := svc.PushWithOptions(ctx, rr, PushRequest{Remote: "origin", Branches: []PushBranchPlan{{Local: "work", RemoteBranch: "work", Track: true}}}); err != nil {
		t.Fatal(err)
	}
	if out := testGit(t, bare, "branch", "--list", "work"); !strings.Contains(out, "work") {
		t.Fatalf("remote branch missing: %q", out)
	}
	if err := svc.DeleteRemoteBranch(ctx, rr, "origin", "work"); err != nil {
		t.Fatalf("delete remote branch: %v", err)
	}
	if out := testGit(t, bare, "branch", "--list", "work"); out != "" {
		t.Fatalf("remote branch still exists: %q", out)
	}

	peer := filepath.Join(t.TempDir(), "peer")
	testGit(t, filepath.Dir(peer), "clone", "-q", bare, peer)
	opsConfigureGitUser(t, peer)
	writeTestFile(t, peer, "peer.txt", "peer\n")
	opsCommitAll(t, peer, "peer change")
	peerHead := testGit(t, peer, "rev-parse", "HEAD")
	testGit(t, peer, "push", "origin", "main")
	if err := svc.FetchWithOptions(ctx, rr, FetchOptions{AllRemotes: true, Prune: true, Tags: true}); err != nil {
		t.Fatalf("fetch options: %v", err)
	}
	if got := testGit(t, root, "rev-parse", "origin/main"); got != peerHead {
		t.Fatalf("after fetch origin/main=%s want %s", got, peerHead)
	}
	testGit(t, root, "branch", "dest")
	if err := svc.PullWithOptions(ctx, rr, PullRequest{Remote: "origin", RemoteBranch: "main", LocalBranch: "dest", CommitMerge: true}); err != nil {
		t.Fatalf("pull options: %v", err)
	}
	if got := testGit(t, root, "symbolic-ref", "--short", "HEAD"); got != "dest" {
		t.Fatalf("pull did not switch to requested local branch: %q", got)
	}
	if got := testGit(t, root, "rev-parse", "HEAD"); got != peerHead {
		t.Fatalf("after pull HEAD=%s want %s", got, peerHead)
	}
	testGit(t, root, "branch", "partial-ok")
	err := svc.PushWithOptions(ctx, rr, PushRequest{Remote: "origin", Branches: []PushBranchPlan{
		{Local: "partial-ok", RemoteBranch: "partial-ok"},
		{Local: "definitely-missing", RemoteBranch: "definitely-missing"},
	}})
	if err == nil {
		t.Fatal("push with a missing local branch succeeded")
	}
	if got := testGit(t, bare, "rev-parse", "--verify", "--quiet", "refs/heads/partial-ok"); got == "" {
		t.Fatal("push did not preserve the branch that was pushed before the failure")
	}
}

func TestCreateBranchExCheckout(t *testing.T) {
	root := opsInitEmptyRepo(t)
	writeTestFile(t, root, "a.txt", "a\n")
	opsCommitAll(t, root, "base")
	rr := opsRepoAt(t, root)
	svc := newGitService(newGitRunner())
	ctx := context.Background()
	if err := svc.CreateBranchEx(ctx, rr, "topic", "HEAD", true); err != nil {
		t.Fatal(err)
	}
	if got := testGit(t, root, "symbolic-ref", "--short", "HEAD"); got != "topic" {
		t.Fatalf("HEAD branch = %q, want topic", got)
	}
	if err := svc.CreateBranchEx(ctx, rr, "no-checkout", "HEAD", false); err != nil {
		t.Fatal(err)
	}
	if err := svc.CreateBranchEx(ctx, rr, "whitespace-start", "   ", false); err != nil {
		t.Fatalf("whitespace-only start should use default start: %v", err)
	}
	if got := testGit(t, root, "symbolic-ref", "--short", "HEAD"); got != "topic" {
		t.Fatalf("HEAD changed unexpectedly: %q", got)
	}
	for _, bad := range []string{"", "-bad", "bad name"} {
		if err := svc.CreateBranchEx(ctx, rr, bad, "HEAD", false); err == nil {
			t.Errorf("CreateBranchEx accepted %q", bad)
		}
	}
}

func TestMergeConflictContinueAndAbort(t *testing.T) {
	root := opsInitEmptyRepo(t)
	writeTestFile(t, root, "shared.txt", "base\n")
	opsCommitAll(t, root, "base")
	testGit(t, root, "checkout", "-qb", "feature")
	writeTestFile(t, root, "shared.txt", "feature\n")
	opsCommitAll(t, root, "feature")
	testGit(t, root, "checkout", "-q", "main")
	writeTestFile(t, root, "shared.txt", "main\n")
	opsCommitAll(t, root, "main")
	rr := opsRepoAt(t, root)
	svc := newGitService(newGitRunner())
	ctx := context.Background()
	err := svc.Merge(ctx, rr, "feature", MergeOptions{})
	if err == nil {
		t.Fatal("conflicting merge succeeded")
	}
	var ge *GitError
	if !errors.As(err, &ge) || ge.Kind != ErrConflict {
		t.Fatalf("conflicting merge error kind = %#v, want ErrConflict", err)
	}
	if got := readableError(err); got != "操作产生了未合并的冲突" {
		t.Fatalf("conflicting merge readable error = %q", got)
	}
	if ops, err := detectOps(rr.GitDir); err != nil || !ops.Merge {
		t.Fatalf("merge state not detected: %+v err=%v", ops, err)
	}
	if err := svc.AbortOp(ctx, rr, "merge"); err != nil {
		t.Fatalf("abort merge: %v", err)
	}
	if ops, _ := detectOps(rr.GitDir); ops.Merge {
		t.Fatal("merge state remains after abort")
	}
	if got := testGit(t, root, "show", "HEAD:shared.txt"); got != "main" {
		t.Fatalf("after abort HEAD file = %q", got)
	}
	if err := svc.Merge(ctx, rr, "feature", MergeOptions{}); err == nil {
		t.Fatal("second conflicting merge succeeded")
	}
	writeTestFile(t, root, "shared.txt", "resolved\n")
	testGit(t, root, "add", "--", "shared.txt")
	if err := svc.ContinueOp(ctx, rr, "merge"); err != nil {
		t.Fatalf("continue merge: %v", err)
	}
	if ops, _ := detectOps(rr.GitDir); ops.Merge {
		t.Fatal("merge state remains after continue")
	}
	if parents := testGit(t, root, "rev-list", "--parents", "-n", "1", "HEAD"); len(strings.Fields(parents)) != 3 {
		t.Fatalf("merge commit parents = %q", parents)
	}
}

func TestRebaseConflictAbortAndSkip(t *testing.T) {
	root := opsInitEmptyRepo(t)
	writeTestFile(t, root, "shared.txt", "base\n")
	opsCommitAll(t, root, "base")
	testGit(t, root, "checkout", "-qb", "feature")
	writeTestFile(t, root, "shared.txt", "feature\n")
	opsCommitAll(t, root, "feature")
	featureHash := testGit(t, root, "rev-parse", "HEAD")
	testGit(t, root, "checkout", "-q", "main")
	writeTestFile(t, root, "shared.txt", "main\n")
	opsCommitAll(t, root, "main")
	mainHash := testGit(t, root, "rev-parse", "HEAD")
	testGit(t, root, "checkout", "-q", "feature")
	rr := opsRepoAt(t, root)
	svc := newGitService(newGitRunner())
	ctx := context.Background()
	if err := svc.Rebase(ctx, rr, "main"); err == nil {
		t.Fatal("conflicting rebase succeeded")
	}
	if ops, _ := detectOps(rr.GitDir); !ops.Rebase {
		t.Fatal("rebase conflict state not detected")
	}
	if err := svc.AbortOp(ctx, rr, "rebase"); err != nil {
		t.Fatalf("abort rebase: %v", err)
	}
	if ops, _ := detectOps(rr.GitDir); ops.Rebase {
		t.Fatal("rebase state remained after abort")
	}
	if got := testGit(t, root, "rev-parse", "HEAD"); got != featureHash {
		t.Fatalf("rebase abort HEAD=%s want %s", got, featureHash)
	}
	if err := svc.Rebase(ctx, rr, "main"); err == nil {
		t.Fatal("second conflicting rebase succeeded")
	}
	if err := svc.SkipOp(ctx, rr, "rebase"); err != nil {
		t.Fatalf("skip rebase commit: %v", err)
	}
	if ops, _ := detectOps(rr.GitDir); ops.Rebase {
		t.Fatal("rebase state remained after skip")
	}
	if got := testGit(t, root, "rev-parse", "HEAD"); got != mainHash {
		t.Fatalf("rebase skip HEAD=%s want %s", got, mainHash)
	}
	if got := testGit(t, root, "symbolic-ref", "--short", "HEAD"); got != "feature" {
		t.Fatalf("rebase skip left branch %q", got)
	}
}

func TestCherryPickConflictAbort(t *testing.T) {
	root := opsInitEmptyRepo(t)
	writeTestFile(t, root, "shared.txt", "base\n")
	opsCommitAll(t, root, "base")
	testGit(t, root, "checkout", "-qb", "feature")
	writeTestFile(t, root, "shared.txt", "feature\n")
	opsCommitAll(t, root, "feature")
	featureHash := testGit(t, root, "rev-parse", "HEAD")
	testGit(t, root, "checkout", "-q", "main")
	writeTestFile(t, root, "shared.txt", "main\n")
	opsCommitAll(t, root, "main")
	mainHash := testGit(t, root, "rev-parse", "HEAD")
	rr := opsRepoAt(t, root)
	svc := newGitService(newGitRunner())
	ctx := context.Background()
	if err := svc.CherryPick(ctx, rr, featureHash); err == nil {
		t.Fatal("conflicting cherry-pick succeeded")
	}
	if ops, _ := detectOps(rr.GitDir); !ops.CherryPick {
		t.Fatal("cherry-pick conflict state not detected")
	}
	if err := svc.AbortOp(ctx, rr, "cherry-pick"); err != nil {
		t.Fatalf("abort cherry-pick: %v", err)
	}
	if ops, _ := detectOps(rr.GitDir); ops.CherryPick {
		t.Fatal("cherry-pick state remained after abort")
	}
	if got := testGit(t, root, "rev-parse", "HEAD"); got != mainHash {
		t.Fatalf("cherry-pick abort HEAD=%s want %s", got, mainHash)
	}
}

func TestRebaseCherryPickRevertReset(t *testing.T) {
	root := opsInitEmptyRepo(t)
	writeTestFile(t, root, "a.txt", "base\n")
	opsCommitAll(t, root, "base")
	testGit(t, root, "checkout", "-qb", "feature")
	writeTestFile(t, root, "b.txt", "feature\n")
	opsCommitAll(t, root, "feature")
	featureHash := testGit(t, root, "rev-parse", "HEAD")
	testGit(t, root, "checkout", "-q", "main")
	writeTestFile(t, root, "c.txt", "main\n")
	opsCommitAll(t, root, "main")
	mainHash := testGit(t, root, "rev-parse", "HEAD")
	rr := opsRepoAt(t, root)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	testGit(t, root, "checkout", "-q", "feature")
	if err := svc.Rebase(ctx, rr, "main"); err != nil {
		t.Fatalf("rebase: %v", err)
	}
	if got := testGit(t, root, "rev-parse", "HEAD^"); got != mainHash {
		t.Fatalf("rebase parent = %s, want %s", got, mainHash)
	}

	testGit(t, root, "checkout", "-q", "main")
	if err := svc.CherryPick(ctx, rr, featureHash); err != nil {
		t.Fatalf("cherry-pick: %v", err)
	}
	picked := testGit(t, root, "rev-parse", "HEAD")
	if got := testGit(t, root, "show", "HEAD:b.txt"); got != "feature" {
		t.Fatalf("cherry-picked file = %q", got)
	}
	if err := svc.Revert(ctx, rr, picked); err != nil {
		t.Fatalf("revert: %v", err)
	}
	if out := testGit(t, root, "ls-files", "--", "b.txt"); out != "" {
		t.Fatalf("revert did not remove b.txt: %q", out)
	}
	beforeSoft := testGit(t, root, "rev-parse", "HEAD")
	if err := svc.Reset(ctx, rr, "HEAD~1", "soft"); err != nil {
		t.Fatalf("reset soft: %v", err)
	}
	if got := testGit(t, root, "rev-parse", "HEAD"); got == beforeSoft {
		t.Fatal("reset soft did not move HEAD")
	}
	if out := testGit(t, root, "diff", "--cached", "--name-only"); out == "" {
		t.Fatal("reset soft cleared index unexpectedly")
	}
	if err := svc.Reset(ctx, rr, "HEAD", "hard"); err != nil {
		t.Fatalf("reset hard: %v", err)
	}
	if out := testGit(t, root, "status", "--porcelain"); out != "" {
		t.Fatalf("reset hard left status: %q", out)
	}
	if err := svc.Reset(ctx, rr, "HEAD", "sideways"); err == nil {
		t.Fatal("invalid reset mode accepted")
	}
}

func TestStashRealOperationsAndDetail(t *testing.T) {
	root := opsInitEmptyRepo(t)
	writeTestFile(t, root, "a.txt", "base\n")
	opsCommitAll(t, root, "base")
	base := testGit(t, root, "rev-parse", "HEAD")
	rr := opsRepoAt(t, root)
	svc := newGitService(newGitRunner())
	ctx := context.Background()
	writeTestFile(t, root, "a.txt", "changed\n")
	writeTestFile(t, root, "new.txt", "new\n")
	if err := svc.StashPush(ctx, rr, StashOptions{Message: "save both", IncludeUntracked: true}); err != nil {
		t.Fatalf("stash push: %v", err)
	}
	if out := testGit(t, root, "status", "--porcelain"); out != "" {
		t.Fatalf("worktree not clean after stash: %q", out)
	}
	meta, err := loadMeta(ctx, newGitRunner(), rr)
	if err != nil || len(meta.Stashes) != 1 {
		t.Fatalf("stashes=%d err=%v", len(meta.Stashes), err)
	}
	st := meta.Stashes[0]
	detail, err := loadStashDetail(ctx, newGitRunner(), rr, st)
	if err != nil || detail.Base != base || len(detail.Files) != 1 || detail.Files[0].Path != "a.txt" {
		t.Fatalf("stash detail=%#v err=%v", detail, err)
	}
	diff, err := loadFileDiff(ctx, newGitRunner(), rr, DiffRequest{
		Source: DiffCommit, Path: "a.txt", Hash: st.Hash, ParentHash: detail.Base,
	}, 1, 1, nil)
	if err != nil || diff.Kind != DiffText || !strings.Contains(diff.Old, "base") ||
		!strings.Contains(diff.New, "changed") {
		t.Fatalf("stash diff=%#v err=%v", diff, err)
	}
	if err := svc.StashApply(ctx, rr, st.Selector, true); err != nil {
		t.Fatalf("stash pop: %v", err)
	}
	if got := testGit(t, root, "stash", "list"); got != "" {
		t.Fatalf("stash list after pop: %q", got)
	}
	raw, err := os.ReadFile(filepath.Join(root, "a.txt"))
	if err != nil || string(raw) != "changed\n" {
		t.Fatalf("worktree after stash pop = %q err=%v", raw, err)
	}
	if _, err := os.Stat(filepath.Join(root, "new.txt")); err != nil {
		t.Fatalf("untracked file not restored by stash pop: %v", err)
	}

	testGit(t, root, "checkout", "--", "a.txt")
	if err := os.Remove(filepath.Join(root, "new.txt")); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, root, "a.txt", "again\n")
	if err := svc.StashPush(ctx, rr, StashOptions{Message: "again"}); err != nil {
		t.Fatal(err)
	}
	meta, err = loadMeta(ctx, newGitRunner(), rr)
	if err != nil || len(meta.Stashes) != 1 {
		t.Fatalf("second stash meta=%#v err=%v", meta, err)
	}
	if err := svc.StashApply(ctx, rr, meta.Stashes[0].Selector, false); err != nil {
		t.Fatalf("stash apply: %v", err)
	}
	if err := svc.StashDrop(ctx, rr, meta.Stashes[0].Selector); err != nil {
		t.Fatalf("stash drop: %v", err)
	}
	if got := testGit(t, root, "stash", "list"); got != "" {
		t.Fatalf("stash list after drop: %q", got)
	}
}

func TestStashSelectedPaths(t *testing.T) {
	root := opsInitEmptyRepo(t)
	writeTestFile(t, root, "a.txt", "a\n")
	writeTestFile(t, root, "b.txt", "b\n")
	opsCommitAll(t, root, "base")
	rr := opsRepoAt(t, root)
	writeTestFile(t, root, "a.txt", "A\n")
	writeTestFile(t, root, "b.txt", "B\n")
	if err := newGitService(newGitRunner()).StashPush(context.Background(), rr,
		StashOptions{Paths: []string{"a.txt"}}); err != nil {
		t.Fatalf("stash selected path: %v", err)
	}
	rawA, _ := os.ReadFile(filepath.Join(root, "a.txt"))
	rawB, _ := os.ReadFile(filepath.Join(root, "b.txt"))
	if string(rawA) != "a\n" || string(rawB) != "B\n" {
		t.Fatalf("selected stash affected wrong files: a=%q b=%q", rawA, rawB)
	}
}

func TestStashStagedOnlyAndAllReal(t *testing.T) {
	t.Run("staged-only", func(t *testing.T) {
		root := opsInitEmptyRepo(t)
		writeTestFile(t, root, "a.txt", "a\n")
		writeTestFile(t, root, "b.txt", "b\n")
		opsCommitAll(t, root, "base")
		rr := opsRepoAt(t, root)
		writeTestFile(t, root, "a.txt", "A\n")
		testGit(t, root, "add", "--", "a.txt")
		writeTestFile(t, root, "b.txt", "B\n")
		writeTestFile(t, root, "new.txt", "new\n")
		svc := newGitService(newGitRunner())
		ctx := context.Background()
		ok, err := svc.g.supportsStashStaged(ctx)
		if err != nil || !ok {
			t.Skipf("git version does not support stash --staged: %v", err)
		}
		if err := svc.StashPush(ctx, rr, StashOptions{StagedOnly: true}); err != nil {
			t.Fatalf("staged-only stash: %v", err)
		}
		if got := testGit(t, root, "diff", "--cached", "--name-only"); got != "" {
			t.Fatalf("staged-only stash left cached changes: %q", got)
		}
		if got := testGit(t, root, "status", "--porcelain"); !strings.Contains(got, "b.txt") ||
			!strings.Contains(got, "new.txt") {
			t.Fatalf("staged-only stash touched other changes: %q", got)
		}
		if got := testGit(t, root, "stash", "list"); got == "" {
			t.Fatal("staged-only stash created no stash")
		}
	})
	t.Run("all", func(t *testing.T) {
		root := opsInitEmptyRepo(t)
		writeTestFile(t, root, ".gitignore", "ignored.txt\n")
		writeTestFile(t, root, "a.txt", "a\n")
		opsCommitAll(t, root, "base")
		rr := opsRepoAt(t, root)
		writeTestFile(t, root, "a.txt", "A\n")
		writeTestFile(t, root, "new.txt", "new\n")
		writeTestFile(t, root, "ignored.txt", "ignored\n")
		if err := newGitService(newGitRunner()).StashPush(context.Background(), rr,
			StashOptions{AllStash: true}); err != nil {
			t.Fatalf("all stash: %v", err)
		}
		if got := testGit(t, root, "status", "--porcelain", "--ignored"); got != "" {
			t.Fatalf("all stash left changes: %q", got)
		}
		if got := testGit(t, root, "stash", "list"); got == "" {
			t.Fatal("all stash created no stash")
		}
	})
}

func TestStashKeepIndexReal(t *testing.T) {
	root := opsInitEmptyRepo(t)
	writeTestFile(t, root, "a.txt", "a\n")
	writeTestFile(t, root, "b.txt", "b\n")
	opsCommitAll(t, root, "base")
	rr := opsRepoAt(t, root)
	writeTestFile(t, root, "a.txt", "A\n")
	testGit(t, root, "add", "--", "a.txt")
	writeTestFile(t, root, "b.txt", "B\n")
	if err := newGitService(newGitRunner()).StashPush(context.Background(), rr,
		StashOptions{Message: "keep staged", KeepIndex: true}); err != nil {
		t.Fatalf("keep-index stash: %v", err)
	}
	if got := testGit(t, root, "diff", "--cached", "--name-only"); got != "a.txt" {
		t.Fatalf("keep-index did not preserve staged file: %q", got)
	}
	if got := testGit(t, root, "show", ":a.txt"); got != "A" {
		t.Fatalf("staged content changed: %q", got)
	}
	if got := testGit(t, root, "diff", "--name-only"); got != "" {
		t.Fatalf("unstaged change not stashed: %q", got)
	}
	rawB, err := os.ReadFile(filepath.Join(root, "b.txt"))
	if err != nil || string(rawB) != "b\n" {
		t.Fatalf("worktree b.txt after keep-index stash = %q err=%v", rawB, err)
	}
	if got := testGit(t, root, "stash", "list"); got == "" {
		t.Fatal("keep-index stash created no stash")
	}
}

func TestStashInvalidSelectorsAndStaleDetailSelector(t *testing.T) {
	root := opsInitEmptyRepo(t)
	writeTestFile(t, root, "a.txt", "a\n")
	opsCommitAll(t, root, "base")
	rr := opsRepoAt(t, root)
	svc := newGitService(newGitRunner())
	ctx := context.Background()
	for _, bad := range []string{"", "stash@{x}", "stash@{-1}", "-bad", "stash@{0} --all"} {
		if err := svc.StashApply(ctx, rr, bad, false); err == nil {
			t.Errorf("StashApply accepted invalid selector %q", bad)
		}
		if err := svc.StashDrop(ctx, rr, bad); err == nil {
			t.Errorf("StashDrop accepted invalid selector %q", bad)
		}
		if _, err := loadStashDetail(ctx, newGitRunner(), rr, Stash{Selector: bad, Hash: strings.Repeat("a", 40)}); err == nil {
			t.Errorf("loadStashDetail accepted invalid selector %q", bad)
		}
	}
	if err := svc.StashApply(ctx, rr, "stash@{0}", false); err == nil {
		t.Fatal("StashApply with no stash succeeded")
	}
	writeTestFile(t, root, "a.txt", "one\n")
	if err := svc.StashPush(ctx, rr, StashOptions{Message: "one"}); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, root, "a.txt", "two\n")
	if err := svc.StashPush(ctx, rr, StashOptions{Message: "two"}); err != nil {
		t.Fatal(err)
	}
	meta, err := loadMeta(ctx, newGitRunner(), rr)
	if err != nil || len(meta.Stashes) != 2 {
		t.Fatalf("stashes=%d err=%v", len(meta.Stashes), err)
	}
	var newest, older Stash
	for _, s := range meta.Stashes {
		if s.Index == 0 {
			newest = s
		} else {
			older = s
		}
	}
	if err := svc.StashDrop(ctx, rr, newest.Selector); err != nil {
		t.Fatal(err)
	}
	// older.Selector is now stale ("stash@{1}" no longer exists); detail must
	// be loaded by its immutable hash, not by re-resolving the selector.
	detail, err := loadStashDetail(ctx, newGitRunner(), rr, older)
	if err != nil || len(detail.Files) != 1 || detail.Files[0].Path != "a.txt" {
		t.Fatalf("stale stash detail=%#v err=%v", detail, err)
	}
}

func TestTagOperationsAndRemotePush(t *testing.T) {
	bare := filepath.Join(t.TempDir(), "remote.git")
	testGit(t, filepath.Dir(bare), "init", "--bare", "-q", "-b", "main", bare)
	root := opsInitEmptyRepo(t)
	writeTestFile(t, root, "a.txt", "a\n")
	head := opsCommitAll(t, root, "base")
	testGit(t, root, "remote", "add", "origin", bare)
	rr := opsRepoAt(t, root)
	svc := newGitService(newGitRunner())
	ctx := context.Background()
	if err := svc.CreateTag(ctx, rr, TagOptions{Name: "v1", Target: head, Lightweight: true}); err != nil {
		t.Fatal(err)
	}
	if err := svc.CreateTag(ctx, rr, TagOptions{Name: "v2", Target: head, Message: "release two", PushRemote: "origin"}); err != nil {
		t.Fatal(err)
	}
	if out := testGit(t, root, "tag", "--list"); !strings.Contains(out, "v1") || !strings.Contains(out, "v2") {
		t.Fatalf("local tags = %q", out)
	}
	if out := testGit(t, bare, "tag", "--list"); !strings.Contains(out, "v2") {
		t.Fatalf("pushed tag missing: %q", out)
	}
	if err := svc.DeleteTagRemote(ctx, rr, "origin", "v2"); err != nil {
		t.Fatalf("delete remote tag: %v", err)
	}
	if out := testGit(t, bare, "tag", "--list"); strings.Contains(out, "v2") {
		t.Fatalf("remote tag still exists: %q", out)
	}
	if err := svc.DeleteTag(ctx, rr, "v1"); err != nil {
		t.Fatal(err)
	}
	if out := testGit(t, root, "tag", "--list"); strings.Contains(out, "v1") {
		t.Fatalf("local tag still exists: %q", out)
	}
	for _, bad := range []TagOptions{
		{Name: "bad name", Lightweight: true},
		{Name: "v3", Lightweight: false},
		{Name: "v3", Lightweight: true, Message: "not allowed"},
		{Name: "v3", Lightweight: false, Message: "ok", PushRemote: "-bad"},
	} {
		if err := svc.CreateTag(ctx, rr, bad); err == nil {
			t.Errorf("CreateTag accepted %#v", bad)
		}
	}
}
