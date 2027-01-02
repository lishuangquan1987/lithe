package main

import (
	"context"
	"testing"
)

// TestM1FlowThroughServices walks the local half of the M1 journey using real
// git: status snapshot, stage, commit, history, and a branch checkout. Remote
// operations are covered independently with local bare remotes in gitops_test.
func TestM1FlowThroughServices(t *testing.T) {
	root := newTestRepo(t)
	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	svc := newGitService(newGitRunner())
	runner := newGitRunner()
	writeTestFile(t, root, "flow.txt", "first line\n")
	meta, err := loadMeta(context.Background(), runner, rr)
	if err != nil {
		t.Fatal(err)
	}
	var change Change
	for _, c := range meta.Changes {
		if c.Path == "flow.txt" {
			change = c
		}
	}
	if change.Status != '?' || change.Group != GroupUnstaged {
		t.Fatalf("new file not untracked: %+v", meta.Changes)
	}
	if err := svc.Stage(context.Background(), rr, []string{change.Path}); err != nil {
		t.Fatal(err)
	}
	meta, err = loadMeta(context.Background(), runner, rr)
	if err != nil {
		t.Fatal(err)
	}
	hasStaged := false
	for _, c := range meta.Changes {
		if c.Group == GroupStaged && c.Path == "flow.txt" && c.Status == 'A' {
			hasStaged = true
		}
	}
	if !hasStaged {
		t.Fatalf("stage did not create a staged add: %#v", meta.Changes)
	}
	if err := svc.Commit(context.Background(), rr, "feat: flow through services\n", false); err != nil {
		t.Fatal(err)
	}
	meta, err = loadMeta(context.Background(), runner, rr)
	if err != nil {
		t.Fatal(err)
	}
	if len(meta.Changes) != 0 {
		t.Fatalf("worktree not clean after commit: %#v", meta.Changes)
	}
	log, err := loadLog(context.Background(), runner, rr, "main", 400, 1)
	if err != nil || len(log.Commits) == 0 || log.Commits[0].Subject != "feat: flow through services" {
		t.Fatalf("log after commit = %+v, %v", log, err)
	}
	detail, err := loadCommitDetail(context.Background(), runner, rr, log.Commits[0].Commit)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range detail.Files {
		found = found || (f.Path == "flow.txt" && f.Status == 'A')
	}
	if !found {
		t.Fatalf("commit detail missing flow.txt: %+v", detail.Files)
	}
	if err := svc.CreateBranch(context.Background(), rr, "flow-branch", "HEAD"); err != nil {
		t.Fatal(err)
	}
	if err := svc.CheckoutBranch(context.Background(), rr, "flow-branch"); err != nil {
		t.Fatal(err)
	}
}
