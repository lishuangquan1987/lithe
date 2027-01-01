package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type renameRefState struct {
	head, current string
	local         map[string]string
	remotes       map[string]string
	config        []byte
	index         []byte
}

func snapshotRenameRepo(t *testing.T, dir string) renameRefState {
	t.Helper()
	config, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if err != nil {
		t.Fatal(err)
	}
	index, err := os.ReadFile(filepath.Join(dir, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	refs := testGitBytes(t, dir, "for-each-ref", "--format=%(refname)%00%(objectname)%00%(upstream)%00%(push)", "refs/heads", "refs/remotes")
	local, remotes := make(map[string]string), make(map[string]string)
	for _, row := range bytes.Split(bytes.TrimSuffix(refs, []byte{'\n'}), []byte{'\n'}) {
		fields := bytes.Split(row, []byte{0})
		if len(fields) != 4 {
			t.Fatalf("malformed ref row %q", row)
		}
		key := string(fields[0]) + "\x00" + string(fields[2]) + "\x00" + string(fields[3])
		if strings.HasPrefix(key, "refs/heads/") {
			local[key] = string(fields[1])
		} else {
			remotes[key] = string(fields[1])
		}
	}
	return renameRefState{
		head:    testGit(t, dir, "rev-parse", "HEAD"),
		current: testGit(t, dir, "branch", "--show-current"),
		local:   local,
		remotes: remotes,
		config:  config,
		index:   index,
	}
}

func assertRenameState(t *testing.T, dir string, want renameRefState) {
	t.Helper()
	got := snapshotRenameRepo(t, dir)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("repository changed:\ngot  %+v\nwant %+v", got, want)
	}
}

func newRenameRepo(t *testing.T) (string, RepoInfo, *gitService) {
	t.Helper()
	dir := newTestRepo(t)
	rr := opsRepoAt(t, dir)
	return dir, rr, newGitService(newGitRunner())
}

func requireRenameGitError(t *testing.T, err error) *GitError {
	t.Helper()
	if err == nil {
		t.Fatal("RenameBranch succeeded, want GitError")
	}
	var ge *GitError
	if !errors.As(err, &ge) || ge.Op != "rename-branch" || ge.Stderr == "" {
		t.Fatalf("RenameBranch error = %#v, want GitError with rename-branch operation and Git details", err)
	}
	if ge.Kind != ErrGit && ge.Kind != ErrLocked {
		t.Fatalf("RenameBranch error kind = %v (stderr %q), want Git error", ge.Kind, ge.Stderr)
	}
	return ge
}

func TestRenameCurrentBranchKeepsTip(t *testing.T) {
	dir, rr, svc := newRenameRepo(t)
	testGit(t, dir, "branch", "other")
	before := snapshotRenameRepo(t, dir)
	if err := svc.RenameBranch(context.Background(), rr, "main", "renamed"); err != nil {
		t.Fatalf("RenameBranch current: %v", err)
	}
	after := snapshotRenameRepo(t, dir)
	if after.current != "renamed" || after.head != before.head {
		t.Fatalf("current=%q head=%q, want renamed at %s", after.current, after.head, before.head)
	}
	if len(after.local) != len(before.local) || len(after.remotes) != len(before.remotes) {
		t.Fatalf("ref count changed: before %+v, after %+v", before, after)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "reflogs", "refs", "heads", "renamed")); err != nil {
		t.Fatalf("renamed branch reflog: %v", err)
	}
}

func TestRenameOtherBranchKeepsDetachedHead(t *testing.T) {
	dir, rr, svc := newRenameRepo(t)
	testGit(t, dir, "branch", "other")
	testGit(t, dir, "switch", "--detach", "other")
	before := snapshotRenameRepo(t, dir)
	oldTip := testGit(t, dir, "rev-parse", "other")
	if err := svc.RenameBranch(context.Background(), rr, "other", "renamed"); err != nil {
		t.Fatalf("RenameBranch other: %v", err)
	}
	if got := testGit(t, dir, "rev-parse", "renamed"); got != oldTip {
		t.Fatalf("renamed tip = %q, want %q", got, oldTip)
	}
	if err := opsGitErr(dir, "show-ref", "--verify", "--quiet", "refs/heads/other"); err == nil {
		t.Fatal("old branch still exists after rename")
	}
	after := snapshotRenameRepo(t, dir)
	if after.current != "" || after.head != before.head || testGit(t, dir, "symbolic-ref", "-q", "HEAD") != "" {
		t.Fatalf("detached HEAD moved: before %+v, after %+v", before, after)
	}
}

func TestRenameBranchKeepsRemoteTrackingRefs(t *testing.T) {
	dir, rr, svc := newRenameRepo(t)
	remote := t.TempDir()
	testGit(t, remote, "init", "--bare", "-q")
	testGit(t, dir, "remote", "add", "origin", remote)
	testGit(t, dir, "config", "branch.main.remote", "origin")
	testGit(t, dir, "config", "branch.main.merge", "refs/heads/main")
	testGit(t, dir, "push", "-qu", "origin", "main")
	testGit(t, dir, "config", "--unset", "branch.main.remote")
	testGit(t, dir, "config", "--unset", "branch.main.merge")
	testGit(t, dir, "branch", "--track", "other", "refs/remotes/origin/main")
	before := snapshotRenameRepo(t, dir)
	remoteRefs := testGit(t, dir, "for-each-ref", "--format=%(refname) %(objectname)", "refs/remotes/")
	if !strings.Contains(remoteRefs, "refs/remotes/origin/main ") {
		t.Fatalf("remote tracking fixture: %q", remoteRefs)
	}
	if err := svc.RenameBranch(context.Background(), rr, "other", "renamed"); err != nil {
		t.Fatalf("RenameBranch tracked: %v", err)
	}
	after := snapshotRenameRepo(t, dir)
	if !reflect.DeepEqual(after.remotes, before.remotes) {
		t.Fatalf("rename changed remote tracking refs:\nbefore=%+v\nafter=%+v", before.remotes, after.remotes)
	}
	// Git updates branch.<name>.remote/merge to follow the local branch rename.
	// The remote settings must keep their values; no remote branch is renamed.
	if got := testGit(t, dir, "config", "--get", "branch.renamed.remote"); got != "origin" {
		t.Fatalf("renamed branch tracking remote = %q, want origin", got)
	}
	if got := testGit(t, dir, "config", "--get", "branch.renamed.merge"); got != "refs/heads/main" {
		t.Fatalf("renamed branch tracking merge = %q, want refs/heads/main", got)
	}
	remoteBranches := testGitBytes(t, remote, "for-each-ref", "--format=%(refname)", "refs/heads/")
	if string(remoteBranches) != "refs/heads/main\n" {
		t.Fatalf("remote branches = %q, want unchanged main", remoteBranches)
	}
}

func TestRenameCurrentBranchRefusesExistingTarget(t *testing.T) {
	dir, rr, svc := newRenameRepo(t)
	testGit(t, dir, "branch", "other")
	before := snapshotRenameRepo(t, dir)
	oldTip := testGit(t, dir, "rev-parse", "main")
	err := svc.RenameBranch(context.Background(), rr, "main", "other")
	ge := requireRenameGitError(t, err)
	if !strings.Contains(ge.Stderr, "already exists") {
		t.Fatalf("existing branch stderr = %q", ge.Stderr)
	}
	if got := testGit(t, dir, "rev-parse", "other"); got == oldTip || got == testGit(t, dir, "rev-parse", "main") {
		t.Fatalf("branch tips did not diverge: other=%s main=%s", got, oldTip)
	}
	assertRenameState(t, dir, before)
}

func TestRenameOtherBranchRefusesNestedExistingTarget(t *testing.T) {
	dir, rr, svc := newRenameRepo(t)
	testGit(t, dir, "switch", "-q", "-c", "other")
	writeTestFile(t, dir, "other.txt", "other tip\n")
	oldTip := opsCommitAll(t, dir, "other tip")
	testGit(t, dir, "switch", "-q", "main")
	writeTestFile(t, dir, "main.txt", "main tip\n")
	mainTip := opsCommitAll(t, dir, "main tip")
	testGit(t, dir, "branch", "--", "other/target")
	before := snapshotRenameRepo(t, dir)
	ge := requireRenameGitError(t, svc.RenameBranch(context.Background(), rr, "other", "other/target"))
	if !strings.Contains(ge.Stderr, "cannot lock ref") {
		t.Fatalf("nested target stderr = %q", ge.Stderr)
	}
	if got := testGit(t, dir, "rev-parse", "other"); got != oldTip {
		t.Fatalf("existing old branch changed: got %s want %s", got, oldTip)
	}
	if got := testGit(t, dir, "rev-parse", "other/target"); got != mainTip {
		t.Fatalf("existing nested target changed: got %s want %s", got, mainTip)
	}
	if got := testGit(t, dir, "show", "other:other.txt"); !strings.Contains(got, "other tip") {
		t.Fatalf("old branch content changed: %q", got)
	}
	assertRenameState(t, dir, before)
}

func TestRenameMissingBranchLeavesRepoUnchanged(t *testing.T) {
	dir, rr, svc := newRenameRepo(t)
	before := snapshotRenameRepo(t, dir)
	ge := requireRenameGitError(t, svc.RenameBranch(context.Background(), rr, "missing", "renamed"))
	if !strings.Contains(ge.Stderr, "no branch named") {
		t.Fatalf("missing branch stderr = %q", ge.Stderr)
	}
	assertRenameState(t, dir, before)
}

func TestRenameSameNameKeepsGitBehavior(t *testing.T) {
	dir, rr, svc := newRenameRepo(t)
	testGit(t, dir, "switch", "-q", "-c", "other")
	writeTestFile(t, dir, "other.txt", "other tip\n")
	otherTip := opsCommitAll(t, dir, "other tip")
	testGit(t, dir, "switch", "-q", "main")
	before := snapshotRenameRepo(t, dir)
	ge := requireRenameGitError(t, svc.RenameBranch(context.Background(), rr, "other", "other"))
	if !strings.Contains(ge.Stderr, "no branch named") {
		t.Fatalf("same existing name stderr = %q", ge.Stderr)
	}
	if got := testGit(t, dir, "rev-parse", "other"); got != otherTip {
		t.Fatalf("other same-name rename changed the branch")
	}
	assertRenameState(t, dir, before)
	// With a distinct branch already named main, Git's omitted-old form
	// would overwrite it. Both names must reach Git as written.
	ge = requireRenameGitError(t, svc.RenameBranch(context.Background(), rr, "main", "main"))
	if !strings.Contains(ge.Stderr, "already exists") {
		t.Fatalf("same current name stderr = %q, ge = %#v", ge.Stderr, ge)
	}
	if got := testGit(t, dir, "rev-parse", "main"); got != before.head {
		t.Fatalf("main was overwritten by other: got %s want %s", got, before.head)
	}
	assertRenameState(t, dir, before)
	testGit(t, dir, "branch", "-D", "other")
	before = snapshotRenameRepo(t, dir)
	// Git treats the first positional argument as the target when renaming
	// the current branch. Passing both names unchanged lets Git report that.
	ge = requireRenameGitError(t, svc.RenameBranch(context.Background(), rr, "main", "main"))
	if !strings.Contains(ge.Stderr, "no branch named") {
		t.Fatalf("same current name stderr = %q", ge.Stderr)
	}
	assertRenameState(t, dir, before)
}

func TestRenameBranchRejectsInvalidExactNames(t *testing.T) {
	dir, rr, svc := newRenameRepo(t)
	before := snapshotRenameRepo(t, dir)
	for _, tc := range []struct{ old, new string }{
		{"", "renamed"}, {"   ", "renamed"}, {"\t", "renamed"}, {"\x00", "renamed"},
		{"main\x00", "renamed"}, {"main\x00suffix", "renamed"}, {" main", "renamed"}, {"main ", "renamed"},
		{"main\x0b", "renamed"}, {"main\x0c", "renamed"}, {"main\u0085", "renamed"}, {"main\u008c", "renamed"},
		{"main\r", "renamed"}, {"main\n", "renamed"}, {"main\t", "renamed"},
		{"-main", "renamed"}, {"main", ""}, {"main", "   "}, {"main", "\t"}, {"main", "\x00"},
		{"main", "renamed\x00"}, {"main", "renamed\x00suffix"}, {"main", " renamed"}, {"main", "renamed "},
		{"main", "renamed\x0b"}, {"main", "renamed\x0c"}, {"main", "renamed\u0085"}, {"main", "renamed\r"},
		{"main", "renamed\n"}, {"main", "renamed\t"},
		{"main", "-renamed"}, {"main", "--renamed"}, {"main", "-m"},
		{"main", "renamed name"}, {"main", "renamed..name"}, {"main", "renamed~name"}, {"main", "renamed@{"},
		{"main", "renamed.lock"}, {"main", "@"}, {"main", "/renamed"}, {"main", "renamed//name"},
	} {
		err := svc.RenameBranch(context.Background(), rr, tc.old, tc.new)
		var ge *GitError
		if !errors.As(err, &ge) || ge.Op != "rename-branch" || ge.ExitCode != -1 || !strings.Contains(ge.Stderr, "分支名称") {
			t.Errorf("RenameBranch(%q, %q) error = %#v, want local branch-name validation", tc.old, tc.new, ge)
		}
		assertRenameState(t, dir, before)
	}
}

func TestRenameBranchKeepsPathspacedName(t *testing.T) {
	dir, rr, svc := newRenameRepo(t)
	old := "feature/old"
	renamed := "feature/new-name"
	testGit(t, dir, "branch", old)
	before := snapshotRenameRepo(t, dir)
	if err := svc.RenameBranch(context.Background(), rr, old, renamed); err != nil {
		t.Fatalf("RenameBranch(%q, %q): %v", old, renamed, err)
	}
	after := snapshotRenameRepo(t, dir)
	if after.current != before.current || after.head != before.head {
		t.Fatalf("current branch moved: before=%+v, after=%+v", before, after)
	}
	if _, exists := after.local["refs/heads/"+renamed+"\x00\x00"]; !exists {
		t.Fatalf("renamed branch missing: %+v", after.local)
	}
	if _, exists := after.local["refs/heads/"+old+"\x00\x00"]; exists {
		t.Fatalf("old branch still present: %+v", after.local)
	}
}

func TestRenameBranchStartFromDashRefused(t *testing.T) {
	dir, rr, svc := newRenameRepo(t)
	before := snapshotRenameRepo(t, dir)
	for _, newName := range []string{"--", "-m", "--option"} {
		ge := requireRenameGitError(t, svc.RenameBranch(context.Background(), rr, "main", newName))
		if !strings.Contains(ge.Stderr, "分支名称") && !strings.Contains(ge.Stderr, "invalid branch name") {
			t.Errorf("RenameBranch(main, %q) error = %#v, want rejected option", newName, ge)
		}
		assertRenameState(t, dir, before)
	}
}

func TestRenameBranchSerializedWithStageAndCommit(t *testing.T) {
	for _, op := range []string{"stage", "commit"} {
		t.Run(op, func(t *testing.T) {
			dir, rr, svc := newRenameRepo(t)
			ctx := context.Background()
			writeTestFile(t, dir, "seed.txt", "staged after rename\n")
			if op == "commit" {
				if err := svc.Stage(ctx, rr, []string{"seed.txt"}); err != nil {
					t.Fatal(err)
				}
			}
			started, release := make(chan struct{}), make(chan struct{})
			holding := make(chan error, 1)
			go func() {
				holding <- svc.writes.Do(ctx, "held-"+op, func(context.Context) error {
					close(started)
					<-release
					return nil
				})
			}()
			<-started
			renameDone := make(chan error, 1)
			go func() { renameDone <- svc.RenameBranch(ctx, rr, "main", "renamed") }()
			waitCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
			defer cancel()
			select {
			case err := <-renameDone:
				close(release)
				t.Fatalf("rename bypassed held write queue: %v", err)
			case <-waitCtx.Done():
			}
			if got := testGit(t, dir, "branch", "--show-current"); got != "main" {
				close(release)
				t.Fatalf("rename ran while queue was held: current = %q", got)
			}
			var writeDone chan error
			if op == "stage" {
				writeDone = make(chan error, 1)
				go func() { writeDone <- svc.Stage(ctx, rr, []string{"seed.txt"}) }()
			}
			close(release)
			if err := <-holding; err != nil {
				t.Fatal(err)
			}
			if err := <-renameDone; err != nil {
				t.Fatalf("rename after held write: %v", err)
			}
			if op == "stage" {
				if err := <-writeDone; err != nil {
					t.Fatalf("stage after rename: %v", err)
				}
				if got := testGit(t, dir, "show", ":seed.txt"); got != "staged after rename" {
					t.Fatalf("staged content = %q, want the new content", got)
				}
			} else if err := svc.Commit(ctx, rr, "after rename", false); err != nil {
				t.Fatalf("commit after rename: %v", err)
			}
			// The queue is released and the writes have actually taken effect,
			// not merely been accepted on the way to a later git operation.
			if got := testGit(t, dir, "branch", "--show-current"); got != "renamed" {
				t.Fatalf("current branch after serialized writes = %q, want renamed", got)
			}
			wantContent := "staged after rename"
			check := ":seed.txt"
			if op == "stage" {
				wantContent = "staged after rename"
			} else {
				check = "HEAD:seed.txt"
			}
			if got := testGit(t, dir, "show", check); got != wantContent {
				t.Fatalf("post-queue %s content = %q, want %q", check, got, wantContent)
			}
		})
	}
}

func TestRenameBranchGitOutput(t *testing.T) {
	dir, rr, svc := newRenameRepo(t)
	before := snapshotRenameRepo(t, dir)
	testGit(t, dir, "branch", "missing-target")
	before = snapshotRenameRepo(t, dir)
	ge := requireRenameGitError(t, svc.RenameBranch(context.Background(), rr, "not-present", "new-name"))
	if !strings.Contains(ge.Stderr, "no branch named") || ge.ExitCode == 0 || ge.ExitCode == -1 {
		t.Fatalf("Git error = %#v, want non-zero exit and Git details", ge)
	}
	wantTail := []string{"branch", "-m", "--", "not-present", "new-name"}
	if len(ge.Args) < len(wantTail) || !reflect.DeepEqual(ge.Args[len(ge.Args)-len(wantTail):], wantTail) {
		t.Fatalf("Git error args = %#v, want checked local git arguments %#v", ge.Args, wantTail)
	}
	assertRenameState(t, dir, before)
}
