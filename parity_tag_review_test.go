package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestPushTagForceMoveUsesLeaseAndPushTag(t *testing.T) {
	root := opsInitEmptyRepo(t)
	writeTestFile(t, root, "a.txt", "a\n")
	headA := opsCommitAll(t, root, "A")
	bare := filepath.Join(t.TempDir(), "remote.git")
	testGit(t, filepath.Dir(bare), "init", "-q", "--bare", "-b", "main", bare)
	testGit(t, root, "remote", "add", "origin", bare)
	rr := opsRepoAt(t, root)
	svc := newGitService(newGitRunner())
	ctx := context.Background()

	if err := svc.CreateTag(ctx, rr, TagOptions{
		Name: "v1", Target: headA, Lightweight: true, PushRemote: "origin",
	}); err != nil {
		t.Fatalf("initial pushed lightweight tag: %v", err)
	}
	if got := testGit(t, bare, "rev-list", "-n1", "v1"); got != headA {
		t.Fatalf("remote v1 = %s, want %s", got, headA)
	}

	writeTestFile(t, root, "b.txt", "b\n")
	headB := opsCommitAll(t, root, "B")
	if err := svc.CreateTag(ctx, rr, TagOptions{
		Name: "v1", Target: headB, Message: "moved B", ForceMove: true, PushRemote: "origin",
	}); err != nil {
		t.Fatalf("forced move + pushed annotated tag: %v", err)
	}
	if got := testGit(t, bare, "rev-list", "-n1", "v1"); got != headB {
		t.Fatalf("remote forced v1 = %s, want %s", got, headB)
	}

	writeTestFile(t, root, "c.txt", "c\n")
	headC := opsCommitAll(t, root, "C")
	if err := svc.CreateTag(ctx, rr, TagOptions{
		Name: "v1", Target: headC, Message: "moved C", ForceMove: true,
	}); err != nil {
		t.Fatalf("local forced move: %v", err)
	}
	if err := svc.PushTag(ctx, rr, "origin", "v1", true); err != nil {
		t.Fatalf("PushTag force existing tag: %v", err)
	}
	if got := testGit(t, bare, "rev-list", "-n1", "v1"); got != headC {
		t.Fatalf("remote PushTag v1 = %s, want %s", got, headC)
	}

	writeTestFile(t, root, "d.txt", "d\n")
	headD := opsCommitAll(t, root, "D")
	if err := svc.CreateTag(ctx, rr, TagOptions{
		Name: "v2", Target: headD, Message: "new pushed tag",
	}); err != nil {
		t.Fatalf("local new tag: %v", err)
	}
	if err := svc.PushTag(ctx, rr, "origin", "v2", true); err != nil {
		t.Fatalf("PushTag force with missing remote tag: %v", err)
	}
	if got := testGit(t, bare, "rev-list", "-n1", "v2"); got != headD {
		t.Fatalf("new remote v2 = %s, want %s", got, headD)
	}

	// Plain PushTag uses an ordinary push; a forced push of a stale local tag
	// is rejected by the lease instead of silently rewriting the remote.
	writeTestFile(t, root, "e.txt", "e\n")
	headE := opsCommitAll(t, root, "E")
	if err := svc.CreateTag(ctx, rr, TagOptions{
		Name: "v2", Target: headE, Message: "moved E", ForceMove: true,
	}); err != nil {
		t.Fatalf("local v2 move: %v", err)
	}
	// Establish the remote value first, then make the local tag diverge from
	// the remote by changing it again through git directly.
	testGit(t, root, "push", "--force", "origin", "refs/tags/v2:refs/tags/v2")
	writeTestFile(t, root, "f.txt", "f\n")
	headF := opsCommitAll(t, root, "F")
	testGit(t, root, "tag", "-f", "v2", headF)
	if err := svc.PushTag(ctx, rr, "origin", "v2", false); err == nil {
		t.Fatal("plain PushTag should reject a non-fast-forward forced tag")
	}
	if got := testGit(t, bare, "rev-list", "-n1", "v2"); got != headE {
		t.Fatalf("rejected plain PushTag changed remote v2 to %s (want %s)", got, headE)
	}
}

func TestParseRemoteTagOID(t *testing.T) {
	oid := strings.Repeat("a", 40)
	data := []byte("deadbeef\trefs/tags/other\n" + oid + "\trefs/tags/v1^{}\n" + oid + "\trefs/tags/v1\n")
	if got := parseRemoteTagOID(data, "refs/tags/v1"); got != oid {
		t.Fatalf("parseRemoteTagOID = %q", got)
	}
	if got := parseRemoteTagOID([]byte("nope refs/tags/v1\n"), "refs/tags/v1"); got != "" {
		t.Fatalf("non-hex OID parsed as %q", got)
	}
}
