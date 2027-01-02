package main

import (
	"context"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

func statusOne(xy, path string) string {
	return "1 " + xy + " N... 100644 100644 100644 aaa bbb " + path + "\x00"
}

func statusTwo(xy, score, newPath, oldPath string) string {
	return "2 " + xy + " N... 100644 100644 100644 aaa bbb " + score + " " + newPath + "\x00" + oldPath + "\x00"
}

func TestParseStatusGroupsAndSpecialPaths(t *testing.T) {
	in := []byte("# branch.oid 1111111111111111111111111111111111111111\x00" +
		"# branch.head main\x00" +
		"# branch.upstream origin/main\x00" +
		"# branch.ab +2 -1\x00" +
		"1 M. N... 100644 100644 100644 aaa bbb src/空格 名字.go\x00" +
		"1 .M N... 100644 100644 100644 aaa bbb quote\"name.txt\x00" +
		"2 RM N... 100644 100644 100644 aaa bbb R100 new name.txt\x00old name.txt\x00" +
		"? notes\x00" +
		"u UU N... 100644 100644 100644 100644 aaa bbb ccc conflict.go\x00")
	got, err := parseStatus(in)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Branch.HasHead || got.Branch.Name != "main" ||
		got.Branch.Upstream != "origin/main" || got.Branch.Ahead != 2 || got.Branch.Behind != 1 {
		t.Fatalf("branch=%+v", got.Branch)
	}
	if len(got.Changes) != 6 {
		t.Fatalf("changes=%#v", got.Changes)
	}
	if got.Changes[0].Key != "s\x00new name.txt" || got.Changes[0].OrigPath != "old name.txt" {
		t.Fatalf("rename staged=%+v", got.Changes[0])
	}
	var conflict, untracked, unstagedRename bool
	for _, c := range got.Changes {
		conflict = conflict || (c.Key == "u\x00conflict.go" && c.Conflict && c.Status == 'U')
		untracked = untracked || (c.Key == "u\x00notes" && c.Status == '?')
		if c.Key == "u\x00new name.txt" {
			unstagedRename = c.Status == 'M' && c.OrigPath == ""
		}
	}
	if !conflict || !untracked || !unstagedRename {
		t.Fatalf("missing derived entries: %#v", got.Changes)
	}
}

func TestParseStatusEmptyRepoAndDetached(t *testing.T) {
	got, err := parseStatus([]byte("# branch.oid (initial)\x00# branch.head main\x00"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Branch.HasHead || got.Branch.Name != "main" || got.Branch.Detached || len(got.Changes) != 0 {
		t.Fatalf("empty repo=%+v changes=%#v", got.Branch, got.Changes)
	}

	hash := strings.Repeat("ab", 32)
	got, err = parseStatus([]byte("# branch.oid " + hash + "\x00# branch.head (detached)\x00"))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Branch.HasHead || !got.Branch.Detached || got.Branch.Name != "" || got.Branch.OID != hash {
		t.Fatalf("detached=%+v", got.Branch)
	}
}

func TestParseStatusExpandsRecords(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []Change
	}{
		{
			name: "added staged",
			in:   statusOne("A.", "added.txt"),
			want: []Change{{Group: GroupStaged, Status: 'A', Path: "added.txt", X: 'A', Y: '.', Key: "s\x00added.txt"}},
		},
		{
			name: "deleted unstaged",
			in:   statusOne(".D", "deleted.txt"),
			want: []Change{{Group: GroupUnstaged, Status: 'D', Path: "deleted.txt", X: '.', Y: 'D', Key: "u\x00deleted.txt"}},
		},
		{
			name: "typechange staged",
			in:   statusOne("T.", "type.txt"),
			want: []Change{{Group: GroupStaged, Status: 'T', Path: "type.txt", X: 'T', Y: '.', Key: "s\x00type.txt"}},
		},
		{
			name: "copied staged",
			in:   statusTwo("C.", "C75", "copy new.txt", "copy old.txt"),
			want: []Change{{Group: GroupStaged, Status: 'C', Path: "copy new.txt", OrigPath: "copy old.txt", X: 'C', Y: '.', Key: "s\x00copy new.txt"}},
		},
		{
			name: "renamed unstaged",
			in:   statusTwo(".R", "R100", "new name.txt", "old name.txt"),
			want: []Change{{Group: GroupUnstaged, Status: 'R', Path: "new name.txt", OrigPath: "old name.txt", X: '.', Y: 'R', Key: "u\x00new name.txt"}},
		},
		{
			name: "partially staged",
			in:   statusOne("MM", "both.txt"),
			want: []Change{
				{Group: GroupStaged, Status: 'M', Path: "both.txt", X: 'M', Y: 'M', Key: "s\x00both.txt"},
				{Group: GroupUnstaged, Status: 'M', Path: "both.txt", X: 'M', Y: 'M', Key: "u\x00both.txt"},
			},
		},
		{
			name: "rename with worktree edit only keeps original path on rename entry",
			in:   statusTwo("RM", "R100", "move new.txt", "move old.txt"),
			want: []Change{
				{Group: GroupStaged, Status: 'R', Path: "move new.txt", OrigPath: "move old.txt", X: 'R', Y: 'M', Key: "s\x00move new.txt"},
				{Group: GroupUnstaged, Status: 'M', Path: "move new.txt", X: 'R', Y: 'M', Key: "u\x00move new.txt"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseStatus([]byte(tc.in))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Changes, tc.want) {
				t.Fatalf("changes=%#v want %#v", got.Changes, tc.want)
			}
		})
	}
}

func TestParseStatusRejectsMalformedRecords(t *testing.T) {
	cases := []struct {
		name string
		in   string
	}{
		{"unknown record type", "x something\x00"},
		{"truncated one record", "1 M.\x00"},
		{"truncated two record", "2 RM N... 100644 100644 100644 aaa bbb R100 new.txt\x00"},
		{"two record without original path", "2 RM N... 100644 100644 100644 aaa bbb R100 new.txt\x00"},
		{"truncated unmerged record", "u UU N... 100644 100644 100644 100644 aaa bbb\x00"},
		{"malformed untracked record", "?notes\x00"},
		{"invalid branch.ab", "# branch.upstream origin/main\x00# branch.ab +2 -1 0\x00"},
		{"non numeric branch.ab", "# branch.upstream origin/main\x00# branch.ab +x -1\x00"},
		{"negative branch.ab", "# branch.upstream origin/main\x00# branch.ab +1 --2\x00"},
		{"branch.ab without upstream", "# branch.oid abc\x00# branch.head main\x00# branch.ab +1 -2\x00"},
		{"unknown branch header", "# branch.whatever foo\x00"},
		{"empty record in the middle", statusOne("M.", "a.txt") + "\x00" + statusOne("M.", "b.txt")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := parseStatus([]byte(tc.in)); err == nil {
				t.Fatalf("parseStatus succeeded: %#v", got)
			}
		})
	}
}

func TestParseStatusFromRealRepo(t *testing.T) {
	t.Run("special paths and grouped states", func(t *testing.T) {
		root := newTestRepo(t)
		writeTestFile(t, root, "rename old.txt", "rename me\n")
		writeTestFile(t, root, "delete me.txt", "delete me\n")
		testGit(t, root, "add", "--", "rename old.txt", "delete me.txt")
		testGit(t, root, "commit", "-qm", "extra files")

		writeTestFile(t, root, "seed.txt", "seed staged\n")
		testGit(t, root, "add", "--", "seed.txt")
		writeTestFile(t, root, "seed.txt", "seed worktree\n")

		writeTestFile(t, root, "笔记 备注.txt", "untracked\n")
		writeTestFile(t, root, "-dash name.txt", "leading dash\n")

		testGit(t, root, "mv", "--", "rename old.txt", "rename new 名字.txt")
		testGit(t, root, "rm", "-q", "--", "delete me.txt")

		data := testGitBytes(t, root, "status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all")
		got, err := parseStatus(data)
		if err != nil {
			t.Fatalf("parseStatus: %v\n%q", err, data)
		}
		want := []Change{
			{Group: GroupStaged, Status: 'D', Path: "delete me.txt", X: 'D', Y: '.', Key: "s\x00delete me.txt"},
			{Group: GroupStaged, Status: 'R', Path: "rename new 名字.txt", OrigPath: "rename old.txt", X: 'R', Y: '.', Key: "s\x00rename new 名字.txt"},
			{Group: GroupStaged, Status: 'M', Path: "seed.txt", X: 'M', Y: 'M', Key: "s\x00seed.txt"},
			{Group: GroupUnstaged, Status: '?', Path: "-dash name.txt", X: '?', Y: '?', Key: "u\x00-dash name.txt"},
			{Group: GroupUnstaged, Status: 'M', Path: "seed.txt", X: 'M', Y: 'M', Key: "u\x00seed.txt"},
			{Group: GroupUnstaged, Status: '?', Path: "笔记 备注.txt", X: '?', Y: '?', Key: "u\x00笔记 备注.txt"},
		}
		if !reflect.DeepEqual(got.Changes, want) {
			t.Fatalf("changes=%#v\nwant=%#v", got.Changes, want)
		}
		if got.Branch.Name != "main" || !got.Branch.HasHead || got.Branch.Detached ||
			got.Branch.Upstream != "" || got.Branch.ShortOID != "" {
			t.Fatalf("branch=%+v", got.Branch)
		}
		head := testGit(t, root, "rev-parse", "HEAD")
		if got.Branch.OID != head || len(got.Branch.OID) < 40 {
			t.Fatalf("oid=%q head=%q", got.Branch.OID, head)
		}
	})

	t.Run("merge conflict", func(t *testing.T) {
		root := newTestRepo(t)
		writeTestFile(t, root, "conflict.txt", "base\n")
		testGit(t, root, "add", "--", "conflict.txt")
		testGit(t, root, "commit", "-qm", "base")
		testGit(t, root, "checkout", "-q", "-b", "side")
		writeTestFile(t, root, "conflict.txt", "side\n")
		testGit(t, root, "add", "--", "conflict.txt")
		testGit(t, root, "commit", "-qm", "side")
		testGit(t, root, "checkout", "-q", "main")
		writeTestFile(t, root, "conflict.txt", "main\n")
		testGit(t, root, "add", "--", "conflict.txt")
		testGit(t, root, "commit", "-qm", "main")

		cmd := exec.Command("git", "-C", root, "merge", "--no-edit", "side")
		if err := cmd.Run(); err == nil {
			t.Fatal("merge unexpectedly succeeded")
		}
		data := testGitBytes(t, root, "status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all")
		got, err := parseStatus(data)
		if err != nil {
			t.Fatalf("parseStatus: %v\n%q", err, data)
		}
		want := []Change{{Group: GroupUnstaged, Status: 'U', Path: "conflict.txt", X: 'U', Y: 'U', Conflict: true, Key: "u\x00conflict.txt"}}
		if !reflect.DeepEqual(got.Changes, want) {
			t.Fatalf("changes=%#v want %#v", got.Changes, want)
		}
	})

	t.Run("sha256 object names are kept whole", func(t *testing.T) {
		dir := t.TempDir()
		cmd := exec.Command("git", "-C", dir, "init", "-q", "-b", "main", "--object-format=sha256")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("git does not support --object-format=sha256: %v\n%s", err, out)
		}
		testGit(t, dir, "config", "user.name", "Lithe Test")
		testGit(t, dir, "config", "user.email", "lithe-test@example.invalid")
		writeTestFile(t, dir, "seed.txt", "seed\n")
		testGit(t, dir, "add", "--", "seed.txt")
		testGit(t, dir, "commit", "-qm", "seed")
		testGit(t, dir, "mv", "--", "seed.txt", "renamed.txt")

		data := testGitBytes(t, dir, "status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all")
		got, err := parseStatus(data)
		if err != nil {
			t.Fatalf("parseStatus: %v\n%q", err, data)
		}
		head := strings.TrimSpace(string(testGitBytes(t, dir, "rev-parse", "HEAD")))
		if len(head) != 64 {
			t.Fatalf("sha256 head length=%d %q", len(head), head)
		}
		if !got.Branch.HasHead || got.Branch.OID != head {
			t.Fatalf("oid=%q head=%q", got.Branch.OID, head)
		}
		if len(got.Changes) != 1 || got.Changes[0].Status != 'R' || got.Changes[0].OrigPath != "seed.txt" ||
			got.Changes[0].Path != "renamed.txt" {
			t.Fatalf("changes=%#v", got.Changes)
		}
	})
}

func TestReadStatusRealRepo(t *testing.T) {
	rr := testRepoInfo(t)
	writeTestFile(t, rr.Root, "new file.txt", "new\n")
	got, err := readStatus(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Branch.HasHead || got.Branch.Name != "main" || len(got.Changes) != 1 ||
		got.Changes[0].Key != "u\x00new file.txt" || got.Changes[0].Status != '?' {
		t.Fatalf("snapshot=%+v", got)
	}
	if _, err := readStatus(context.Background(), newGitRunner(), RepoInfo{}); err == nil {
		t.Fatal("readStatus accepted an empty RepoInfo.Root")
	}
}
