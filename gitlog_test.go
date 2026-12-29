package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseLogKeepsControlCharactersInMessage(t *testing.T) {
	mk := func(h, subject, body string) []byte {
		return []byte(h + "\x00h\x00\x00A U\x00a@x\x002026-12-29T08:00:00+08:00" +
			"\x00A U\x00a@x\x002026-12-29T08:00:00+08:00\x00HEAD -> refs/heads/main\x00" +
			subject + "\x00" + body + "\x00")
	}
	data := append(mk("aaaa", "subject \x1e stays", "body\x1fstays\nnext"), mk("bbbb", "two", "")...)
	got, err := parseLog(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Subject != "subject \x1e stays" || got[0].Body != "body\x1fstays\nnext" {
		t.Fatalf("parsed = %#v", got)
	}
	if len(got[0].Decorations) != 2 || got[0].Decorations[0].Kind != DecHead ||
		got[0].Decorations[1].Kind != DecLocalBranch || got[0].Decorations[1].Name != "main" ||
		!got[0].Decorations[1].Current {
		t.Fatalf("decorations=%#v", got[0].Decorations)
	}
}

func logRecord(hash, shortHash, parents, author, email, authorTime, committer, committerEmail, commitTime, decor, subject, body string) string {
	return strings.Join([]string{hash, shortHash, parents, author, email, authorTime, committer, committerEmail, commitTime, decor, subject, body}, "\x00")
}

func TestParseLogPreservesFieldsAndTimeZones(t *testing.T) {
	longHash := strings.Repeat("a1", 32)
	line := logRecord(longHash, "a1b2c3d", "p1 p2 p3", "Ann Author", "ann@example.invalid",
		"2025-01-02T03:04:05+05:30", "Bob Committer", "bob@example.invalid",
		"2025-06-07T08:09:10-03:00", "HEAD -> refs/heads/main, refs/remotes/origin/main, tag: refs/tags/v1",
		"subject 文字", "body line 1\nbody line 2\n")
	got, err := parseLog([]byte(line + "\x00"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("commits=%d", len(got))
	}
	c := got[0]
	if c.Hash != longHash || c.ShortHash != "a1b2c3d" || !reflect.DeepEqual(c.Parents, []string{"p1", "p2", "p3"}) {
		t.Fatalf("identity=%+v", c)
	}
	if c.AuthorName != "Ann Author" || c.AuthorEmail != "ann@example.invalid" ||
		c.CommitterName != "Bob Committer" || c.CommitterEmail != "bob@example.invalid" {
		t.Fatalf("names=%+v", c)
	}
	if c.AuthorTime.Format(time.RFC3339) != "2025-01-02T03:04:05+05:30" ||
		c.CommitTime.Format(time.RFC3339) != "2025-06-07T08:09:10-03:00" {
		t.Fatalf("times author=%v commit=%v", c.AuthorTime, c.CommitTime)
	}
	if c.Subject != "subject 文字" || c.Body != "body line 1\nbody line 2\n" {
		t.Fatalf("message=%q / %q", c.Subject, c.Body)
	}
	if len(c.Decorations) != 4 || c.Decorations[0].Kind != DecHead ||
		c.Decorations[1] != (Decoration{Kind: DecLocalBranch, Name: "main", Current: true}) ||
		c.Decorations[2] != (Decoration{Kind: DecRemoteBranch, Name: "origin/main"}) ||
		c.Decorations[3] != (Decoration{Kind: DecTag, Name: "v1"}) {
		t.Fatalf("decorations=%#v", c.Decorations)
	}
}

func TestParseLogRejectsIncompleteRecords(t *testing.T) {
	if commits, err := parseLog(nil); err != nil || len(commits) != 0 {
		t.Fatalf("empty input: %#v %v", commits, err)
	}
	good := logRecord("aaaa", "a", "", "A", "a@x", "2026-12-29T08:00:00+08:00",
		"A", "a@x", "2026-12-29T08:00:00+08:00", "", "s", "") + "\x00"
	bad := []string{
		good + "only\x00two\x00",
		good + "missing-time\x00\x00\x00\x00\x00\x00nope\x00\x00\x00\x00\x00\x00",
	}
	for _, in := range bad {
		if got, err := parseLog([]byte(in)); err == nil {
			t.Fatalf("parseLog succeeded: %#v", got)
		}
	}
	_, err := parseLog([]byte(good + "only\x00two\x00"))
	if err == nil || !strings.Contains(err.Error(), "record 2") {
		t.Fatalf("error must name the broken record: %v", err)
	}
}

func TestParseDecorations(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []Decoration
	}{
		{
			name: "head arrow to local",
			in:   "HEAD -> refs/heads/main",
			want: []Decoration{
				{Kind: DecHead, Name: "HEAD", Target: "main", Current: true},
				{Kind: DecLocalBranch, Name: "main", Current: true},
			},
		},
		{
			name: "local branch with slash",
			in:   "refs/heads/feature/x",
			want: []Decoration{{Kind: DecLocalBranch, Name: "feature/x"}},
		},
		{
			name: "remote branch",
			in:   "refs/remotes/origin/main",
			want: []Decoration{{Kind: DecRemoteBranch, Name: "origin/main"}},
		},
		{
			name: "tag",
			in:   "tag: refs/tags/v1",
			want: []Decoration{{Kind: DecTag, Name: "v1"}},
		},
		{
			name: "stash is other",
			in:   "refs/stash",
			want: []Decoration{{Kind: DecOther, Name: "refs/stash"}},
		},
		{
			name: "head alone",
			in:   "HEAD",
			want: []Decoration{{Kind: DecHead, Name: "HEAD"}},
		},
		{
			name: "remote head symbolic skipped",
			in:   "refs/remotes/origin/HEAD -> refs/remotes/origin/main",
			want: nil,
		},
		{
			name: "remote head skipped",
			in:   "refs/remotes/origin/HEAD",
			want: nil,
		},
		{
			name: "multiple badges keep order",
			in:   "HEAD -> refs/heads/main, refs/remotes/origin/main, tag: refs/tags/v1, refs/stash",
			want: []Decoration{
				{Kind: DecHead, Name: "HEAD", Target: "main", Current: true},
				{Kind: DecLocalBranch, Name: "main", Current: true},
				{Kind: DecRemoteBranch, Name: "origin/main"},
				{Kind: DecTag, Name: "v1"},
				{Kind: DecOther, Name: "refs/stash"},
			},
		},
		{
			name: "short head arrow",
			in:   "HEAD -> main",
			want: []Decoration{
				{Kind: DecHead, Name: "HEAD", Target: "main", Current: true},
				{Kind: DecLocalBranch, Name: "main", Current: true},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseDecorations(tc.in)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got=%#v want=%#v", got, tc.want)
			}
		})
	}
	if got := parseDecorations(""); len(got) != 0 {
		t.Fatalf("empty decorations=%#v", got)
	}
}

func TestLoadLogUsesFullDecorations(t *testing.T) {
	g := newGitRunner()
	root := newTestRepo(t)
	testGit(t, root, "branch", "b1")
	testGit(t, root, "branch", "b2")
	testGit(t, root, "branch", "b3")

	testGit(t, root, "checkout", "-q", "b1")
	writeTestFile(t, root, "b1.txt", "b1\n")
	testGit(t, root, "add", "--", "b1.txt")
	testGit(t, root, "commit", "-qm", "b1")
	testGit(t, root, "checkout", "-q", "b2")
	writeTestFile(t, root, "b2.txt", "b2\n")
	testGit(t, root, "add", "--", "b2.txt")
	testGit(t, root, "commit", "-qm", "b2")
	testGit(t, root, "checkout", "-q", "b3")
	writeTestFile(t, root, "b3.txt", "b3\n")
	testGit(t, root, "add", "--", "b3.txt")
	testGit(t, root, "commit", "-qm", "b3")
	testGit(t, root, "checkout", "-q", "main")
	writeTestFile(t, root, "main.txt", "main\n")
	testGit(t, root, "add", "--", "main.txt")
	testGit(t, root, "commit", "-qm", "main")
	testGit(t, root, "merge", "--no-edit", "-q", "b1", "b2", "b3")

	msgFile := filepath.Join(t.TempDir(), "commit-msg.txt")
	if err := os.WriteFile(msgFile, []byte("subject \x1e stays\n\nbody \x1f stays\nnext line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testGit(t, root, "commit", "-q", "--allow-empty", "-F", msgFile)
	testGit(t, root, "branch", "feature/x")
	head := testGit(t, root, "rev-parse", "HEAD")
	testGit(t, root, "update-ref", "refs/remotes/origin/feature/y", head)
	testGit(t, root, "tag", "v1.0", head)

	rr, err := openRepo(context.Background(), g, root)
	if err != nil {
		t.Fatal(err)
	}
	model, err := loadLog(context.Background(), newGitRunner(), rr, "HEAD", 400, 7)
	if err != nil {
		t.Fatal(err)
	}
	if model.RepoGen != 7 || model.Ref != "HEAD" || model.Limit != 400 {
		t.Fatalf("model header=%+v", model)
	}
	if model.HasMore {
		t.Fatalf("HasMore should be false for a short history")
	}
	if len(model.Commits) != 7 {
		t.Fatalf("commits=%d", len(model.Commits))
	}
	top := model.Commits[0]
	if top.Hash != head || top.ShortHash != testGit(t, root, "rev-parse", "--short", "HEAD") {
		t.Fatalf("top commit identity=%+v head=%s", top.Commit, head)
	}
	if !strings.Contains(top.Subject, "\x1e") || !strings.Contains(top.Body, "\x1f") {
		t.Fatalf("control characters lost: subject=%q body=%q", top.Subject, top.Body)
	}
	var headDeco, currentLocal, slashLocal, slashRemote, tagDeco bool
	for _, d := range top.Decorations {
		switch {
		case d.Kind == DecHead && d.Name == "HEAD" && d.Current:
			headDeco = true
		case d.Kind == DecLocalBranch && d.Name == "main" && d.Current:
			currentLocal = true
		case d.Kind == DecLocalBranch && d.Name == "feature/x":
			slashLocal = true
		case d.Kind == DecRemoteBranch && d.Name == "origin/feature/y":
			slashRemote = true
		case d.Kind == DecTag && d.Name == "v1.0":
			tagDeco = true
		}
	}
	if !headDeco || !currentLocal || !slashLocal || !slashRemote || !tagDeco {
		t.Fatalf("missing decorations: %#v", top.Decorations)
	}
	if len(top.Parents) == 0 {
		t.Fatalf("top commit has no parents")
	}
	var octopus *CommitRow
	for i := range model.Commits {
		row := &model.Commits[i]
		if len(row.Parents) == 4 && row.IsMerge {
			octopus = row
		}
		if row.ShortHash == "" || row.Hash == "" {
			t.Fatalf("row %d missing identity: %+v", i, row)
		}
	}
	if octopus == nil {
		t.Fatalf("octopus merge with four parents not found in log")
	}
	if model.MaxLanes < 2 {
		t.Fatalf("merge history should use at least two lanes: %d", model.MaxLanes)
	}
}

func fastImportCommits(t *testing.T, dir, ref string, count int) {
	t.Helper()
	base := testGit(t, dir, "rev-parse", "HEAD")
	var script strings.Builder
	for i := 0; i < count; i++ {
		fmt.Fprintf(&script, "commit refs/heads/%s\n", ref)
		fmt.Fprintf(&script, "mark :%d\n", i+1)
		fmt.Fprintf(&script, "committer Lithe Test <lithe-test@example.invalid> %d +0000\n", 1700000000+i)
		msg := fmt.Sprintf("c%04d\n", i)
		fmt.Fprintf(&script, "data %d\n%s", len(msg), msg)
		if i == 0 {
			fmt.Fprintf(&script, "from %s\n", base)
		} else {
			fmt.Fprintf(&script, "from :%d\n", i)
		}
		script.WriteString("\n")
	}
	cmd := exec.Command("git", "-C", dir, "fast-import", "--quiet")
	cmd.Stdin = strings.NewReader(script.String())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("git fast-import: %v\n%s", err, stderr.Bytes())
	}
}

func TestLoadLogHasMoreAtLimit(t *testing.T) {
	g := newGitRunner()
	root := newTestRepo(t)
	fastImportCommits(t, root, "many", 400)
	rr, err := openRepo(context.Background(), g, root)
	if err != nil {
		t.Fatal(err)
	}
	model, err := loadLog(context.Background(), newGitRunner(), rr, "many", 400, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Commits) != 400 || !model.HasMore || model.RepoGen != 3 ||
		model.Ref != "many" || model.Limit != 400 {
		t.Fatalf("model len=%d hasMore=%v ref=%q gen=%d limit=%d",
			len(model.Commits), model.HasMore, model.Ref, model.RepoGen, model.Limit)
	}
	if model.MaxLanes != 1 {
		t.Fatalf("linear many-branch max lanes=%d", model.MaxLanes)
	}
}

func TestLoadLogRejectsBadArguments(t *testing.T) {
	ctx := context.Background()
	for _, limit := range []int{0, -400, 7, 401} {
		if _, err := loadLog(ctx, newGitRunner(), RepoInfo{}, "HEAD", limit, 1); err == nil {
			t.Fatalf("loadLog accepted limit %d", limit)
		}
	}
	for _, ref := range []string{"", "-p"} {
		if _, err := loadLog(ctx, newGitRunner(), RepoInfo{}, ref, 400, 1); err == nil {
			t.Fatalf("loadLog accepted ref %q", ref)
		}
	}
}

func TestParseNameStatus(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []FileChange
	}{
		{"added", "A\x00new\x00", []FileChange{{Status: 'A', Path: "new"}}},
		{"modified unicode", "M\x00中 文\x00", []FileChange{{Status: 'M', Path: "中 文"}}},
		{"deleted", "D\x00old\x00", []FileChange{{Status: 'D', Path: "old"}}},
		{"renamed with score", "R100\x00old\x00new\x00", []FileChange{{Status: 'R', Path: "new", OrigPath: "old"}}},
		{"copied with score", "C75\x00old\x00new\x00", []FileChange{{Status: 'C', Path: "new", OrigPath: "old"}}},
		{"type change", "T\x00x\x00", []FileChange{{Status: 'T', Path: "x"}}},
		{"empty", "", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseNameStatus([]byte(tc.in))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got=%#v want=%#v", got, tc.want)
			}
		})
	}
	sorted, err := parseNameStatus([]byte("M\x00b\x00A\x00a\x00R100\x00oldc\x00cnew\x00T\x00d\x00"))
	if err != nil {
		t.Fatal(err)
	}
	wantOrder := []string{"a", "b", "cnew", "d"}
	if len(sorted) != len(wantOrder) {
		t.Fatalf("sorted=%#v", sorted)
	}
	for i, path := range wantOrder {
		if sorted[i].Path != path {
			t.Fatalf("sorted[%d]=%+v want path %q", i, sorted[i], path)
		}
	}
	if sorted[2].OrigPath != "oldc" {
		t.Fatalf("rename lost original path: %+v", sorted[2])
	}

	bad := map[string]string{
		"unknown status":          "Z\x00x\x00",
		"empty status":            "\x00x\x00",
		"missing path":            "A\x00",
		"rename missing new path": "R100\x00old\x00",
	}
	for name, in := range bad {
		t.Run(name, func(t *testing.T) {
			if got, err := parseNameStatus([]byte(in)); err == nil {
				t.Fatalf("parseNameStatus succeeded: %#v", got)
			}
		})
	}
}

func TestLoadCommitDetail(t *testing.T) {
	g := newGitRunner()
	root := newTestRepo(t)
	rr, err := openRepo(context.Background(), g, root)
	if err != nil {
		t.Fatal(err)
	}
	headCommit := func(ref string) Commit {
		t.Helper()
		model, err := loadLog(context.Background(), newGitRunner(), rr, ref, 400, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(model.Commits) == 0 {
			t.Fatalf("no commits for %s", ref)
		}
		return model.Commits[0].Commit
	}

	// Root commit: every file is an addition.
	rootCommit := headCommit("HEAD")
	if len(rootCommit.Parents) != 0 {
		t.Fatalf("fixture root has parents: %#v", rootCommit.Parents)
	}
	rootDetail, err := loadCommitDetail(context.Background(), newGitRunner(), rr, rootCommit)
	if err != nil {
		t.Fatal(err)
	}
	if rootDetail.Hash != rootCommit.Hash || rootDetail.IsMerge ||
		!reflect.DeepEqual(rootDetail.Files, []FileChange{{Status: 'A', Path: "seed.txt"}}) {
		t.Fatalf("root detail=%+v", rootDetail)
	}

	writeTestFile(t, root, "delete-me.txt", "delete me\n")
	writeTestFile(t, root, "modified.txt", "one\n")
	writeTestFile(t, root, "old name.txt", "rename content that is kept\n")
	testGit(t, root, "add", "--", "delete-me.txt", "modified.txt", "old name.txt")
	testGit(t, root, "commit", "-qm", "base")

	testGit(t, root, "mv", "--", "old name.txt", "new name.txt")
	testGit(t, root, "rm", "-q", "--", "delete-me.txt")
	writeTestFile(t, root, "modified.txt", "two\n")
	writeTestFile(t, root, "a 中文.txt", "new file\n")
	testGit(t, root, "add", "--", "modified.txt", "a 中文.txt")
	testGit(t, root, "commit", "-qm", "changes")

	changesCommit := headCommit("HEAD")
	changesDetail, err := loadCommitDetail(context.Background(), newGitRunner(), rr, changesCommit)
	if err != nil {
		t.Fatal(err)
	}
	wantFiles := []FileChange{
		{Status: 'A', Path: "a 中文.txt"},
		{Status: 'D', Path: "delete-me.txt"},
		{Status: 'M', Path: "modified.txt"},
		{Status: 'R', Path: "new name.txt", OrigPath: "old name.txt"},
	}
	if changesDetail.Hash != changesCommit.Hash || changesDetail.IsMerge ||
		!reflect.DeepEqual(changesDetail.Files, wantFiles) {
		t.Fatalf("changes detail=%+v want=%#v", changesDetail, wantFiles)
	}

	// Empty commits still have a valid detail.
	testGit(t, root, "commit", "-q", "--allow-empty", "-m", "empty")
	emptyCommit := headCommit("HEAD")
	emptyDetail, err := loadCommitDetail(context.Background(), newGitRunner(), rr, emptyCommit)
	if err != nil {
		t.Fatal(err)
	}
	if emptyDetail.Hash != emptyCommit.Hash || emptyDetail.IsMerge || len(emptyDetail.Files) != 0 {
		t.Fatalf("empty detail=%+v", emptyDetail)
	}

	// Merge commits compare against their first parent only.
	testGit(t, root, "checkout", "-q", "-b", "side", "HEAD~1")
	writeTestFile(t, root, "side.txt", "from side\n")
	testGit(t, root, "add", "--", "side.txt")
	testGit(t, root, "commit", "-qm", "side work")
	testGit(t, root, "checkout", "-q", "main")
	writeTestFile(t, root, "main.txt", "from main\n")
	testGit(t, root, "add", "--", "main.txt")
	testGit(t, root, "commit", "-qm", "main work")
	testGit(t, root, "merge", "--no-edit", "-q", "side")

	mergeCommit := headCommit("HEAD")
	if len(mergeCommit.Parents) != 2 {
		t.Fatalf("merge fixture parents=%#v", mergeCommit.Parents)
	}
	mergeDetail, err := loadCommitDetail(context.Background(), newGitRunner(), rr, mergeCommit)
	if err != nil {
		t.Fatal(err)
	}
	if mergeDetail.Hash != mergeCommit.Hash || !mergeDetail.IsMerge ||
		!reflect.DeepEqual(mergeDetail.Files, []FileChange{{Status: 'A', Path: "side.txt"}}) {
		t.Fatalf("merge detail=%+v want first-parent diff", mergeDetail)
	}
}
