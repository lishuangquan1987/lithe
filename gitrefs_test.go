package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func refLine(full, oid, upstream, track, head string, unix int64) string {
	return strings.Join([]string{full, oid, upstream, track, head, fmt.Sprintf("%d", unix)}, "\x1f")
}

func TestParseRefs(t *testing.T) {
	lines := []string{
		refLine("refs/heads/zeta", "1111111", "", "", " ", 300),
		refLine("refs/tags/v0.1.0", "2222222", "", "", " ", 400),
		refLine("refs/remotes/origin/HEAD", "3333333", "", "", " ", 500),
		refLine("refs/heads/feature/x", "4444444", "origin/feature/x", "[behind 3]", " ", 250),
		refLine("refs/heads/main", "5555555", "origin/main", "[ahead 2, behind 1]", "*", 200),
		refLine("refs/remotes/origin/main", "6666666", "", "", " ", 210),
		refLine("refs/tags/alpha", "7777777", "", "", " ", 100),
		refLine("refs/remotes/upstream/x", "8888888", "", "", " ", 220),
		refLine("refs/heads/gone", "9999999", "origin/gone", "[gone]", " ", 150),
	}
	got, err := parseRefs([]byte(strings.Join(lines, "\n") + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	type want struct {
		kind     RefKind
		name     string
		full     string
		upstream string
		ahead    int
		behind   int
		current  bool
		sec      int64
	}
	wants := []want{
		{RefLocalBranch, "main", "refs/heads/main", "origin/main", 2, 1, true, 200},
		{RefLocalBranch, "feature/x", "refs/heads/feature/x", "origin/feature/x", 0, 3, false, 250},
		{RefLocalBranch, "gone", "refs/heads/gone", "origin/gone", 0, 0, false, 150},
		{RefLocalBranch, "zeta", "refs/heads/zeta", "", 0, 0, false, 300},
		{RefRemoteBranch, "origin/main", "refs/remotes/origin/main", "", 0, 0, false, 210},
		{RefRemoteBranch, "upstream/x", "refs/remotes/upstream/x", "", 0, 0, false, 220},
		{RefTag, "alpha", "refs/tags/alpha", "", 0, 0, false, 100},
		{RefTag, "v0.1.0", "refs/tags/v0.1.0", "", 0, 0, false, 400},
	}
	if len(got) != len(wants) {
		t.Fatalf("refs=%d: %#v", len(got), got)
	}
	for i, w := range wants {
		r := got[i]
		if r.Kind != w.kind || r.Name != w.name || r.FullName != w.full || r.Upstream != w.upstream ||
			r.Ahead != w.ahead || r.Behind != w.behind || r.Current != w.current {
			t.Fatalf("ref[%d]=%+v want=%+v", i, r, w)
		}
		if r.ShortOID == "" || !r.CommitterDate.Equal(time.Unix(w.sec, 0).In(time.Local)) {
			t.Fatalf("ref[%d] oid/time=%+v", i, r)
		}
	}
	for _, r := range got {
		if strings.Contains(r.FullName, "/HEAD") {
			t.Fatalf("remote HEAD leaked into refs: %+v", r)
		}
	}
}

func TestParseRefsRejectsMalformed(t *testing.T) {
	if refs, err := parseRefs(nil); err != nil || len(refs) != 0 {
		t.Fatalf("empty input: refs=%v err=%v", refs, err)
	}
	single := refLine("refs/heads/main", "abc1234", "", "", "*", 10)
	if refs, err := parseRefs([]byte(single)); err != nil || len(refs) != 1 {
		t.Fatalf("no trailing newline: refs=%v err=%v", refs, err)
	}
	bad := map[string]string{
		"too few fields":   strings.Join([]string{"refs/heads/main", "abc1234", "", "", "*"}, "\x1f"),
		"too many fields":  refLine("refs/heads/main", "abc1234", "", "", "*", 10) + "\x1fextra",
		"bad upline track": refLine("refs/heads/main", "abc1234", "origin/main", "[ahead many]", "*", 10),
		"bad upline pair":  refLine("refs/heads/main", "abc1234", "origin/main", "[ahead 1, behind x]", "*", 10),
		"unclosed track":   refLine("refs/heads/main", "abc1234", "origin/main", "[ahead 1", "*", 10),
		"bad HEAD marker":  refLine("refs/heads/main", "abc1234", "", "", "x", 10),
		"bad date":         strings.Join([]string{"refs/heads/main", "abc1234", "", "", "*", "nope"}, "\x1f"),
		"missing date":     strings.Join([]string{"refs/heads/main", "abc1234", "", "", "*", ""}, "\x1f"),
		"unknown ref kind": refLine("refs/notes/x", "abc1234", "", "", " ", 10),
		"missing object":   refLine("refs/heads/main", "", "", "", "*", 10),
	}
	for name, in := range bad {
		t.Run(name, func(t *testing.T) {
			if refs, err := parseRefs([]byte(in)); err == nil {
				t.Fatalf("parseRefs succeeded: %#v", refs)
			}
		})
	}
}

func stashRecord(hash, selector, date, message string) string {
	return strings.Join([]string{hash, selector, date, message}, "\x1f")
}

func TestParseStashes(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*3600)
	h := func(c byte) string { return strings.Repeat(string(c), 40) }
	records := []string{
		stashRecord(h('c'), "stash@{2}", "2026-12-27 08:00:00 +0800", "WIP on main: aaaaaaa first stash"),
		stashRecord(h('a'), "stash@{0}", "2026-12-29 09:30:00 +0800", "WIP on main: "+h('d')+" 有 空格 和\n换行"),
		stashRecord(h('b'), "stash@{1}", "2026-12-28 10:00:00 +0800", "WIP on main: "+strings.Repeat("e", 64)+" third"),
		stashRecord(h('f'), "stash@{4}", "2026-12-25 08:00:00 +0800", "On main: On main: nested instruction"),
		stashRecord(h('g'), "stash@{3}", "2026-12-26 08:00:00 +0800", "On main: custom message with spaces"),
		stashRecord(h('h'), "stash@{7}", "2026-12-22 08:00:00 +0800", "WIP on main: notahash words"),
		stashRecord(h('i'), "stash@{5}", "2026-12-24 08:00:00 +0800", "plain message"),
		stashRecord(h('j'), "stash@{6}", "2026-12-23 08:00:00 +0800", "WIP on main: abcdef0 WIP on feature/x: 1234567 inner"),
	}
	data := []byte(strings.Join(records, "\x00") + "\x00")
	got, err := parseStashes(data, loc)
	if err != nil {
		t.Fatal(err)
	}
	wantMessages := []string{
		"有 空格 和\n换行",
		"third",
		"first stash",
		"custom message with spaces",
		"On main: nested instruction",
		"plain message",
		"WIP on feature/x: 1234567 inner",
		"WIP on main: notahash words",
	}
	if len(got) != len(wantMessages) {
		t.Fatalf("stashes=%d: %#v", len(got), got)
	}
	wantTimes := []time.Time{
		time.Date(2026, 12, 29, 9, 30, 0, 0, loc),
		time.Date(2026, 12, 28, 10, 0, 0, 0, loc),
		time.Date(2026, 12, 27, 8, 0, 0, 0, loc),
		time.Date(2026, 12, 26, 8, 0, 0, 0, loc),
		time.Date(2026, 12, 25, 8, 0, 0, 0, loc),
		time.Date(2026, 12, 24, 8, 0, 0, 0, loc),
		time.Date(2026, 12, 23, 8, 0, 0, 0, loc),
		time.Date(2026, 12, 22, 8, 0, 0, 0, loc),
	}
	for i, st := range got {
		if st.Index != i || st.Selector != fmt.Sprintf("stash@{%d}", i) {
			t.Fatalf("stash[%d]=%+v", i, st)
		}
		if st.Hash == "" || len(st.Hash) < 40 {
			t.Fatalf("stash[%d] hash=%q", i, st.Hash)
		}
		if st.Message != wantMessages[i] {
			t.Fatalf("stash[%d] message=%q want %q", i, st.Message, wantMessages[i])
		}
		if !st.Time.Equal(wantTimes[i]) {
			t.Fatalf("stash[%d] time=%v want %v", i, st.Time, wantTimes[i])
		}
		if st.Time.Location() != loc {
			t.Fatalf("stash[%d] location=%v want %v", i, st.Time.Location(), loc)
		}
	}
	if empty, err := parseStashes(nil, loc); err != nil || len(empty) != 0 {
		t.Fatalf("empty input: %v %v", empty, err)
	}
}

func TestParseStashesRejectsMalformed(t *testing.T) {
	date := "2026-12-29 09:30:00 +0800"
	bad := map[string]string{
		"too few fields": strings.Join([]string{"hash", "stash@{0}", date}, "\x1f"),
		"bad selector":   stashRecord("hash", "refs/stash", date, "msg"),
		"non numeric":    stashRecord("hash", "stash@{x}", date, "msg"),
		"negative index": stashRecord("hash", "stash@{-1}", date, "msg"),
		"bad date":       stashRecord("hash", "stash@{0}", "yesterday", "msg"),
		"missing hash":   stashRecord("", "stash@{0}", date, "msg"),
	}
	for name, rec := range bad {
		t.Run(name, func(t *testing.T) {
			if got, err := parseStashes([]byte(rec+"\x00"), time.Local); err == nil {
				t.Fatalf("parseStashes succeeded: %#v", got)
			}
		})
	}
}

func TestLoadMetaSortsRefsAndStashes(t *testing.T) {
	g := newGitRunner()
	root := newTestRepo(t)
	remote := filepath.Join(t.TempDir(), "origin.git")
	testGit(t, filepath.Dir(remote), "init", "-q", "--bare", remote)
	testGit(t, root, "remote", "add", "origin", remote)
	testGit(t, root, "push", "-q", "-u", "origin", "main")
	testGit(t, root, "remote", "set-head", "origin", "main")
	testGit(t, root, "branch", "zeta")
	testGit(t, root, "branch", "feature/x")
	testGit(t, root, "tag", "v0.1.0")
	testGit(t, root, "tag", "v0.0.9")

	writeTestFile(t, root, "seed.txt", "first change\n")
	testGit(t, root, "stash", "push", "-q", "-m", "说明 带 空格")
	writeTestFile(t, root, "seed.txt", "second change\n")
	testGit(t, root, "stash", "push", "-q", "-m", "second stash")

	rr, err := openRepo(context.Background(), g, root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := loadMeta(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	if got.Repo != rr || got.Repo.Root == "" {
		t.Fatalf("repo=%+v want %+v", got.Repo, rr)
	}
	head := testGit(t, root, "rev-parse", "HEAD")
	headShort := testGit(t, root, "rev-parse", "--short", "HEAD")
	if !got.Branch.HasHead || got.Branch.Detached || got.Branch.Name != "main" ||
		got.Branch.OID != head || got.Branch.ShortOID == "" || got.Branch.ShortOID != headShort ||
		got.Branch.Upstream != "origin/main" || got.Branch.Ahead != 0 || got.Branch.Behind != 0 {
		t.Fatalf("branch=%+v head=%q rev-parse-short=%q", got.Branch, head, headShort)
	}
	if len(got.Changes) != 0 || got.Ops != (OpsState{}) {
		t.Fatalf("changes=%#v ops=%+v", got.Changes, got.Ops)
	}
	if !reflect.DeepEqual(got.Remotes, []string{"origin"}) {
		t.Fatalf("remotes=%#v", got.Remotes)
	}

	type wantRef struct {
		kind     RefKind
		name     string
		full     string
		upstream string
		current  bool
	}
	wants := []wantRef{
		{RefLocalBranch, "main", "refs/heads/main", "origin/main", true},
		{RefLocalBranch, "feature/x", "refs/heads/feature/x", "", false},
		{RefLocalBranch, "zeta", "refs/heads/zeta", "", false},
		{RefRemoteBranch, "origin/main", "refs/remotes/origin/main", "", false},
		{RefTag, "v0.0.9", "refs/tags/v0.0.9", "", false},
		{RefTag, "v0.1.0", "refs/tags/v0.1.0", "", false},
	}
	if len(got.Refs) != len(wants) {
		t.Fatalf("refs=%d: %#v", len(got.Refs), got.Refs)
	}
	for i, w := range wants {
		r := got.Refs[i]
		if r.Kind != w.kind || r.Name != w.name || r.FullName != w.full ||
			r.Upstream != w.upstream || r.Current != w.current || r.ShortOID == "" || r.CommitterDate.IsZero() {
			t.Fatalf("ref[%d]=%+v want=%+v", i, r, w)
		}
		if r.FullName == "refs/remotes/origin/HEAD" {
			t.Fatalf("origin/HEAD entered refs: %+v", r)
		}
	}

	if len(got.Stashes) != 2 {
		t.Fatalf("stashes=%#v", got.Stashes)
	}
	for i, wantMsg := range []string{"second stash", "说明 带 空格"} {
		st := got.Stashes[i]
		if st.Index != i || st.Selector != fmt.Sprintf("stash@{%d}", i) {
			t.Fatalf("stash[%d]=%+v", i, st)
		}
		wantHash := strings.TrimSpace(string(testGitBytes(t, root, "rev-parse", st.Selector)))
		if st.Hash != wantHash || st.Message != wantMsg || st.Time.IsZero() {
			t.Fatalf("stash[%d]=%+v want message %q, hash=%q wantHash=%q", i, st, wantMsg, st.Hash, wantHash)
		}
		if st.Time.Location() != time.Local {
			t.Fatalf("stash[%d] location=%v want local", i, st.Time.Location())
		}
	}
}

func TestLoadMetaRefsKeepRealUpstreamTrack(t *testing.T) {
	g := newGitRunner()
	root := newTestRepo(t)
	remote := filepath.Join(t.TempDir(), "origin.git")
	testGit(t, filepath.Dir(remote), "init", "-q", "--bare", remote)
	testGit(t, remote, "symbolic-ref", "HEAD", "refs/heads/main")
	testGit(t, root, "remote", "add", "origin", remote)
	testGit(t, root, "push", "-q", "-u", "origin", "main")
	testGit(t, root, "branch", "behind")
	testGit(t, root, "branch", "--set-upstream-to=origin/main", "behind")
	testGit(t, root, "branch", "gone")
	testGit(t, root, "branch", "plain")
	testGit(t, root, "push", "-q", "origin", "main:refs/heads/gone")
	testGit(t, root, "fetch", "-q", "origin")
	testGit(t, root, "branch", "--set-upstream-to=origin/gone", "gone")
	testGit(t, root, "push", "-q", "origin", "--delete", "gone")
	testGit(t, root, "commit", "-q", "--allow-empty", "-m", "local ahead")

	other := filepath.Join(t.TempDir(), "other")
	testGit(t, filepath.Dir(other), "clone", "-q", remote, other)
	testGit(t, other, "config", "user.name", "Other")
	testGit(t, other, "config", "user.email", "other@example.invalid")
	testGit(t, other, "commit", "-q", "--allow-empty", "-m", "remote ahead")
	testGit(t, other, "push", "-q", "origin", "main")
	testGit(t, root, "fetch", "-q", "--prune", "origin")

	rr, err := openRepo(context.Background(), g, root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := loadMeta(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Ref{}
	for _, ref := range got.Refs {
		if ref.Kind == RefLocalBranch {
			byName[ref.Name] = ref
		}
	}
	main, ok := byName["main"]
	if !ok || main.Upstream != "origin/main" || main.Ahead != 1 || main.Behind != 1 {
		t.Fatalf("main ref = %+v, want origin/main ahead 1 behind 1", main)
	}
	behind, ok := byName["behind"]
	if !ok || behind.Upstream != "origin/main" || behind.Ahead != 0 || behind.Behind != 1 {
		t.Fatalf("behind ref = %+v, want origin/main behind 1", behind)
	}
	gone, ok := byName["gone"]
	if !ok || gone.Upstream != "origin/gone" || gone.Ahead != 0 || gone.Behind != 0 {
		t.Fatalf("gone ref = %+v, want origin/gone with zero counts", gone)
	}
	plain, ok := byName["plain"]
	if !ok || plain.Upstream != "" || plain.Ahead != 0 || plain.Behind != 0 {
		t.Fatalf("plain ref = %+v, want no upstream and zero counts", plain)
	}
}

func TestLoadMetaWithAnnotatedTag(t *testing.T) {
	g := newGitRunner()
	root := newTestRepo(t)
	testGit(t, root, "tag", "-a", "-m", "annotated tag", "annot")
	rr, err := openRepo(context.Background(), g, root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := loadMeta(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range got.Refs {
		if r.Kind == RefTag && r.Name == "annot" && r.FullName == "refs/tags/annot" && r.ShortOID != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("annotated tag missing from refs: %#v", got.Refs)
	}
}

func TestLoadMetaEmptyRepo(t *testing.T) {
	g := newGitRunner()
	root := t.TempDir()
	testGit(t, root, "init", "-q", "-b", "main")
	testGit(t, root, "config", "user.name", "Lithe Test")
	testGit(t, root, "config", "user.email", "lithe-test@example.invalid")
	rr, err := openRepo(context.Background(), g, root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := loadMeta(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	if got.Branch.HasHead || got.Branch.Detached || got.Branch.Name != "main" ||
		got.Branch.OID != "" || got.Branch.ShortOID != "" || got.Branch.Upstream != "" {
		t.Fatalf("branch=%+v", got.Branch)
	}
	if len(got.Refs) != 0 || len(got.Remotes) != 0 || len(got.Stashes) != 0 ||
		len(got.Changes) != 0 || got.Ops != (OpsState{}) {
		t.Fatalf("meta=%+v", got)
	}
	if got.Repo != rr {
		t.Fatalf("repo=%+v want %+v", got.Repo, rr)
	}
}

func TestLoadMetaDetached(t *testing.T) {
	g := newGitRunner()
	root := newTestRepo(t)
	head := testGit(t, root, "rev-parse", "HEAD")
	testGit(t, root, "checkout", "-q", "--detach", "HEAD")
	rr, err := openRepo(context.Background(), g, root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := loadMeta(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Branch.HasHead || !got.Branch.Detached || got.Branch.Name != "" ||
		got.Branch.OID != head || got.Branch.ShortOID != testGit(t, root, "rev-parse", "--short", "HEAD") {
		t.Fatalf("branch=%+v", got.Branch)
	}
	for _, r := range got.Refs {
		if r.Current {
			t.Fatalf("detached HEAD should not mark a branch current: %+v", r)
		}
	}
}

func TestLoadMetaRemotesWithoutFetch(t *testing.T) {
	g := newGitRunner()
	root := newTestRepo(t)
	bareDir := t.TempDir()
	origin := filepath.Join(bareDir, "origin.git")
	testGit(t, bareDir, "init", "-q", "--bare", origin)
	testGit(t, root, "remote", "add", "origin", origin)
	rr, err := openRepo(context.Background(), g, root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := loadMeta(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Remotes, []string{"origin"}) {
		t.Fatalf("remotes=%#v", got.Remotes)
	}
	for _, r := range got.Refs {
		if r.Kind == RefRemoteBranch {
			t.Fatalf("unfetched remote produced a tracking ref: %+v", r)
		}
	}
	if got.Branch.Upstream != "" || got.Branch.Ahead != 0 || got.Branch.Behind != 0 {
		t.Fatalf("branch=%+v", got.Branch)
	}

	upstream := filepath.Join(bareDir, "upstream.git")
	testGit(t, bareDir, "init", "-q", "--bare", upstream)
	testGit(t, root, "remote", "add", "upstream", upstream)
	got, err = loadMeta(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Remotes, []string{"origin", "upstream"}) {
		t.Fatalf("remotes=%#v", got.Remotes)
	}
}

func TestLoadMetaLinkedWorktree(t *testing.T) {
	g := newGitRunner()
	root := newTestRepo(t)
	wt := filepath.Join(t.TempDir(), "linked")
	testGit(t, root, "worktree", "add", "-q", "-b", "linked-test", wt)
	writeTestFile(t, wt, "seed.txt", "linked change\n")
	rr, err := openRepo(context.Background(), g, wt)
	if err != nil {
		t.Fatal(err)
	}
	if rr.GitDir == rr.CommonDir {
		t.Fatalf("worktree GitDir should differ from CommonDir: %+v", rr)
	}
	got, err := loadMeta(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	if got.Repo != rr || got.Branch.Name != "linked-test" || !got.Branch.HasHead || got.Branch.Detached {
		t.Fatalf("meta repo=%+v branch=%+v", got.Repo, got.Branch)
	}
	if len(got.Changes) != 1 || got.Changes[0].Path != "seed.txt" || got.Changes[0].Key != "u\x00seed.txt" {
		t.Fatalf("changes=%#v", got.Changes)
	}
	if len(got.Refs) == 0 || got.Refs[0].Name != "linked-test" || !got.Refs[0].Current {
		t.Fatalf("refs=%#v", got.Refs)
	}
}

func TestLoadMetaCarriesInProgressOps(t *testing.T) {
	g := newGitRunner()
	root := newTestRepo(t)
	rr, err := openRepo(context.Background(), g, root)
	if err != nil {
		t.Fatal(err)
	}
	head := testGit(t, root, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(rr.GitDir, "CHERRY_PICK_HEAD"), []byte(head+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := loadMeta(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Ops.CherryPick {
		t.Fatalf("ops=%+v", got.Ops)
	}
}

func TestLoadMetaRejectsEmptyRoot(t *testing.T) {
	if got, err := loadMeta(context.Background(), newGitRunner(), RepoInfo{}); err == nil {
		t.Fatalf("loadMeta succeeded: %+v", got)
	}
}

func TestCurrentRefShortOIDMatchesOnlySameCurrentRef(t *testing.T) {
	oid := "abc1234" + strings.Repeat("0", 33)
	refs := []Ref{
		{Kind: RefLocalBranch, Name: "other", ShortOID: "def5678"},
		{Kind: RefLocalBranch, Name: "main", ShortOID: "abc1234", Current: true},
		{Kind: RefTag, Name: "v1", ShortOID: "aaa1111", Current: true},
	}
	if got := currentRefShortOID(BranchInfo{HasHead: true, OID: oid}, refs); got != "abc1234" {
		t.Fatalf("matching current ref ShortOID = %q", got)
	}
	if got := currentRefShortOID(BranchInfo{HasHead: true, OID: "fffffff" + strings.Repeat("0", 33)}, refs); got != "" {
		t.Fatalf("mismatched OID reused ShortOID %q", got)
	}
	noCurrent := []Ref{{Kind: RefLocalBranch, Name: "main", ShortOID: "abc1234"}}
	if got := currentRefShortOID(BranchInfo{HasHead: true, OID: oid}, noCurrent); got != "" {
		t.Fatalf("no current ref reused ShortOID %q", got)
	}
	if got := currentRefShortOID(BranchInfo{HasHead: true, OID: oid, Detached: true}, noCurrent); got != "" {
		t.Fatalf("detached HEAD reused ShortOID %q", got)
	}
	if got := currentRefShortOID(BranchInfo{HasHead: false}, refs); got != "" {
		t.Fatalf("unborn HEAD reused ShortOID %q", got)
	}
}

func TestLoadMetaCanceledContextPropagatesErrCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := loadMeta(ctx, newGitRunner(), RepoInfo{Root: t.TempDir()})
	kind, ok := gitErrorKind(err)
	if !ok || kind != ErrCanceled {
		t.Fatalf("canceled loadMeta error = %#v (kind=%v ok=%v), want ErrCanceled", err, kind, ok)
	}
}

func TestLoadMetaMissingGitFailsConcurrently(t *testing.T) {
	g := newGitRunner()
	g.exe = filepath.Join(t.TempDir(), "no-such-git-executable")
	_, err := loadMeta(context.Background(), g, RepoInfo{Root: t.TempDir()})
	kind, ok := gitErrorKind(err)
	if !ok || kind != ErrGitMissing {
		t.Fatalf("missing git loadMeta error = %#v (kind=%v ok=%v), want ErrGitMissing", err, kind, ok)
	}
}

func TestParseSubmoduleStatus(t *testing.T) {
	sha := strings.Repeat("a", 40)
	zero40 := strings.Repeat("0", 40)
	zero64 := strings.Repeat("0", 64)
	known := []string{
		"vendor/changed", "vendor/conflict", "vendor/conflict (copy)",
		"vendor/lib", "vendor/lib (copy)", "vendor/my lib", "vendor/uninitialized",
	}
	data := " " + sha + " vendor/lib (heads/main)\n" +
		"+" + sha + " vendor/changed\n" +
		"-" + sha + " vendor/uninitialized\r\n" +
		"U" + zero40 + " vendor/conflict (v1.0)\n" +
		"-" + sha + " vendor/my lib\n" +
		"-" + sha + " vendor/lib (copy)\n" +
		"U" + zero64 + " vendor/conflict (copy)\n"
	got, err := parseSubmoduleStatus([]byte(data), known)
	if err != nil {
		t.Fatal(err)
	}
	want := []Submodule{
		{Path: "vendor/changed", Commit: sha, State: SubmoduleMismatch},
		{Path: "vendor/conflict", Commit: zero40, State: SubmoduleConflict},
		{Path: "vendor/conflict (copy)", Commit: zero64, State: SubmoduleConflict},
		{Path: "vendor/lib", Commit: sha, State: SubmoduleClean},
		{Path: "vendor/lib (copy)", Commit: sha, State: SubmoduleUninitialized},
		{Path: "vendor/my lib", Commit: sha, State: SubmoduleUninitialized},
		{Path: "vendor/uninitialized", Commit: sha, State: SubmoduleUninitialized},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseSubmoduleStatus = %+v, want %+v", got, want)
	}
	if empty, err := parseSubmoduleStatus(nil, known); err != nil || len(empty) != 0 {
		t.Fatalf("empty status = %v, %v", empty, err)
	}
	for name, bad := range map[string]string{
		"bad prefix":                "? " + sha + " vendor/lib\n",
		"short oid":                 " " + sha[:39] + " vendor/lib\n",
		"non hex oid":               " " + strings.Repeat("g", 40) + " vendor/lib\n",
		"no path":                   " " + sha + " \n",
		"extra blank":               " " + sha + " vendor/lib\n\n",
		"missing space":             " " + sha + "vendor/lib\n",
		"path not in gitmodules":    " " + sha + " vendor/not-listed\n",
		"known prefix not in paths": " " + sha + " vendor/lib2 (heads/main)\n",
	} {
		if got, err := parseSubmoduleStatus([]byte(bad), known); err == nil {
			t.Errorf("%s: accepted %+v", name, got)
		}
	}
}

func TestParseSubmodulePaths(t *testing.T) {
	data := []byte("submodule.vendor/my lib.path\nvendor/my lib\x00" +
		"submodule.vendor/lib (copy).path\nvendor/lib (copy)\x00" +
		"submodule.foo.url\nhttps://example.invalid/x\x00other.path\nignored\x00" +
		"submodule.vendor/my lib.active\x00submodule.vendor/my lib.fetchRecurseSubmodules\x00")
	got, err := parseSubmodulePaths(data)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"vendor/lib (copy)", "vendor/my lib"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseSubmodulePaths = %q, want %q", got, want)
	}
	if got, err := parseSubmodulePaths(nil); err != nil || len(got) != 0 {
		t.Fatalf("empty paths = %v, %v", got, err)
	}
	for name, bad := range map[string]string{
		"no terminator":     "submodule.foo.path\nunterminated",
		"no value":          "submodule.foo.path\n\x00",
		"path has no value": "submodule.foo.path\x00",
	} {
		if got, err := parseSubmodulePaths([]byte(bad)); err == nil {
			t.Errorf("%s: accepted %q", name, got)
		}
	}
}

func TestReadSubmodulesSkipsGitWithoutGitmodules(t *testing.T) {
	g := newGitRunner()
	g.exe = filepath.Join(t.TempDir(), "no-such-git-executable")
	got, err := readSubmodules(context.Background(), g, RepoInfo{Root: t.TempDir()})
	if err != nil || len(got) != 0 {
		t.Fatalf("readSubmodules without .gitmodules = %v, %v; want no git call", got, err)
	}
}

func TestLoadMetaReadsSubmodules(t *testing.T) {
	ctx := context.Background()
	g := newGitRunner()
	root := newTestRepo(t)
	child := newTestRepo(t)
	const subPath = "vendor/my lib (copy)"
	testGit(t, root, "-c", "protocol.file.allow=always", "submodule", "add", child, subPath)
	testGit(t, root, "commit", "-qm", "add submodule")
	rr, err := openRepo(ctx, g, root)
	if err != nil {
		t.Fatal(err)
	}
	wantCommit := strings.TrimSpace(testGit(t, root, "rev-parse", ":"+subPath))
	got, err := loadMeta(ctx, g, rr)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Submodules) != 1 || got.Submodules[0] != (Submodule{
		Path: subPath, Commit: wantCommit, State: SubmoduleClean,
	}) {
		t.Fatalf("clean submodules = %+v, want %s @ %s clean", got.Submodules, subPath, wantCommit)
	}
	testGit(t, root, "submodule", "deinit", "-f", "--", subPath)
	gmPath := filepath.Join(root, ".gitmodules")
	gm, err := os.ReadFile(gmPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gmPath, append(gm, "\tactive\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = loadMeta(ctx, g, rr)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Submodules) != 1 || got.Submodules[0] != (Submodule{
		Path: subPath, Commit: wantCommit, State: SubmoduleUninitialized,
	}) {
		t.Fatalf("deinitialized submodules = %+v, want %s @ %s uninitialized", got.Submodules, subPath, wantCommit)
	}
}
