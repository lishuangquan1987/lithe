package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func searchTestRow(hash, short, subject, body, author, email string, paths ...string) CommitRow {
	return CommitRow{Commit: Commit{
		Hash: hash, ShortHash: short, Subject: subject, Body: body,
		AuthorName: author, AuthorEmail: email, Paths: paths,
	}}
}

func TestSearchCommitsPure(t *testing.T) {
	rows := []CommitRow{
		searchTestRow("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "aaaaaaa", "Fix login", "mentions BODY Needle", "Alice", "alice@example.invalid", "src/Login.go"),
		{Commit: Commit{Subject: "uncommitted", AuthorName: "Alice"}, Uncommitted: true},
		searchTestRow("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "bbbbbbb", "Docs", "plain", "Bob [Bot]", "bob@example.invalid", "docs/Guide.md"),
	}
	cases := []struct {
		name string
		q    SearchQuery
		want []string
	}{
		{"message case", SearchQuery{Field: SearchMessage, Text: "FIX LOGIN"}, []string{"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}},
		{"body", SearchQuery{Field: SearchMessage, Text: "body needle"}, []string{"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}},
		{"author name case", SearchQuery{Field: SearchAuthor, Text: "bob [bot]"}, []string{"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}},
		{"author email", SearchQuery{Field: SearchAuthor, Text: "ALICE@EXAMPLE"}, []string{"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}},
		{"hash short", SearchQuery{Field: SearchHash, Text: "bbbb"}, []string{"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}},
		{"path", SearchQuery{Field: SearchPath, Text: "docs/guide.md"}, []string{"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}},
		{"nomatch", SearchQuery{Field: SearchMessage, Text: "no such needle"}, nil},
		{"empty", SearchQuery{Field: SearchMessage, Text: "   "}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := searchCommits(rows, tc.q)
			if len(got) != len(tc.want) {
				t.Fatalf("got %d commits, want %v", len(got), tc.want)
			}
			for i, h := range tc.want {
				if got[i].Hash != h {
					t.Fatalf("commit %d hash = %q, want %q", i, got[i].Hash, h)
				}
			}
			for _, c := range got {
				if c.Subject == "uncommitted" {
					t.Fatal("uncommitted row must not be searched")
				}
			}
		})
	}
}

func TestSearchQueryValidationAndArgs(t *testing.T) {
	if _, err := buildSearchArgs(SearchQuery{Field: SearchMessage, Text: "x"}, 0); err == nil {
		t.Fatal("limit 0 should be rejected")
	}
	if _, err := buildSearchArgs(SearchQuery{Field: SearchMessage, Text: "x"}, 399); err == nil {
		t.Fatal("non-multiple limit should be rejected")
	}
	if args, err := buildSearchArgs(SearchQuery{Field: SearchMessage, Text: "  "}, 400); err != nil || args != nil {
		t.Fatalf("empty text args=%v err=%v, want nil/nil", args, err)
	}
	if err := searchQueryValidation(SearchQuery{Field: SearchMessage, Text: strings.Repeat("x", searchMaxTextRune+1)}); err == nil {
		t.Fatal("too-long query should be rejected")
	}
	if err := searchQueryValidation(SearchQuery{Field: SearchMessage, Text: "a\x00b"}); err == nil {
		t.Fatal("NUL query should be rejected")
	}
	for _, bad := range []string{"abc", "xyz12", strings.Repeat("a", 65)} {
		if err := searchQueryValidation(SearchQuery{Field: SearchHash, Text: bad}); err == nil {
			t.Fatalf("hash %q should be rejected", bad)
		}
	}
	if args, err := buildSearchArgs(SearchQuery{Field: SearchHash, Text: "A1b2"}, 400); err != nil ||
		len(args) != 4 || args[0] != "rev-parse" || args[2] != "--quiet" || args[3] != "a1b2^{commit}" {
		t.Fatalf("hash args=%v err=%v", args, err)
	}

	message, err := buildSearchArgs(SearchQuery{Field: SearchMessage, Text: "a.*[x]"}, 800)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(message, "\x1f")
	for _, want := range []string{"log", "--all", "-i", "--fixed-strings", "--grep=a.*[x]", "--date-order", "-n", "800", "--"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("message args %v missing %q", message, want)
		}
	}
	author, err := buildSearchArgs(SearchQuery{Field: SearchAuthor, Text: "Bob [Bot]"}, 400)
	if err != nil {
		t.Fatal(err)
	}
	joined = strings.Join(author, "\x1f")
	for _, want := range []string{"--fixed-strings", "--author=Bob [Bot]", "-i"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("author args %v missing %q", author, want)
		}
	}
	path, err := buildSearchArgs(SearchQuery{Field: SearchPath, Text: "Docs/Guide[1].md"}, 400)
	if err != nil {
		t.Fatal(err)
	}
	if got := path[len(path)-2]; got != "--" || path[len(path)-1] != "Docs/Guide[1].md" {
		t.Fatalf("path args tail = %v", path[len(path)-3:])
	}
	for _, bad := range []string{"../secret", "docs/../../secret", ""} {
		if bad == "" {
			continue
		}
		if _, err := buildSearchArgs(SearchQuery{Field: SearchPath, Text: bad}, 400); err == nil {
			t.Fatalf("path %q should be rejected", bad)
		}
	}
	if err := searchQueryValidation(SearchQuery{Field: SearchPath, Text: "../secret"}); err == nil {
		t.Fatal("path escaping the worktree must be rejected")
	}
	if err := searchQueryValidation(SearchQuery{Field: SearchField(99), Text: "x"}); err == nil {
		t.Fatal("unknown field must be rejected")
	}
}

func searchRealRepo(t *testing.T) (root string, rr RepoInfo, hash1, hash2, hash3 string) {
	t.Helper()
	root = newTestRepo(t)
	writeTestFile(t, root, "docs/Alpha.md", "alpha\n")
	writeTestFile(t, root, "docs/Alpha[1].md", "bracket\n")
	testGit(t, root, "config", "user.name", "Alice [Maintainer]")
	testGit(t, root, "config", "user.email", "alice@example.invalid")
	testGit(t, root, "add", "-A", "--")
	testGit(t, root, "commit", "-qm", "Alpha [bracket] token.*", "-m", "Body needle: x+y")
	hash1 = testGit(t, root, "rev-parse", "HEAD")

	writeTestFile(t, root, "docs/Guide.md", "guide\n")
	testGit(t, root, "config", "user.name", "Release [Bot]")
	testGit(t, root, "config", "user.email", "release@example.invalid")
	testGit(t, root, "add", "-A", "--")
	testGit(t, root, "commit", "-qm", "Beta feature")
	hash2 = testGit(t, root, "rev-parse", "HEAD")

	writeTestFile(t, root, "src/OnlyPath.go", "package src\n")
	testGit(t, root, "config", "user.name", "Gamma Dev")
	testGit(t, root, "config", "user.email", "gamma@example.invalid")
	testGit(t, root, "add", "-A", "--")
	testGit(t, root, "commit", "-qm", "Gamma unrelated")
	hash3 = testGit(t, root, "rev-parse", "HEAD")
	return root, opsRepoAt(t, root), hash1, hash2, hash3
}

func TestSearchLoadSearchAllRealGit(t *testing.T) {
	ctx := context.Background()
	g := newGitRunner()
	_, rr, hash1, hash2, hash3 := searchRealRepo(t)

	run := func(q SearchQuery) SearchResult {
		t.Helper()
		res, err := loadSearchAll(ctx, g, rr, q, 400, 7)
		if err != nil {
			t.Fatalf("loadSearchAll(%+v): %v", q, err)
		}
		if res.RepoGen != 7 || res.Query != q {
			t.Fatalf("result metadata = %#v", res)
		}
		return res
	}
	check := func(name string, q SearchQuery, want ...string) SearchResult {
		t.Helper()
		res := run(q)
		got := map[string]bool{}
		for _, c := range res.Commits {
			got[c.Hash] = true
		}
		if len(res.Commits) != len(want) {
			t.Fatalf("%s: got %d commits, want %d: %+v", name, len(res.Commits), len(want), got)
		}
		for _, w := range want {
			if !got[w] {
				t.Fatalf("%s: missing %s; got %v", name, w, got)
			}
		}
		return res
	}
	check("message literal case-insensitive", SearchQuery{Field: SearchMessage, Text: "alpha [BRACKET]"}, hash1)
	check("message regex is literal", SearchQuery{Field: SearchMessage, Text: ".*"}, hash1)
	check("message body", SearchQuery{Field: SearchMessage, Text: "BODY NEEDLE"}, hash1)
	check("author regex is literal and icase", SearchQuery{Field: SearchAuthor, Text: "RELEASE [bot]"}, hash2)
	check("author email", SearchQuery{Field: SearchAuthor, Text: "GAMMA@EXAMPLE.INVALID"}, hash3)
	check("path icase", SearchQuery{Field: SearchPath, Text: "SRC/onlypath.GO"}, hash3)
	check("path icase guide", SearchQuery{Field: SearchPath, Text: "docs/guide.MD"}, hash2)
	check("path regex chars literal", SearchQuery{Field: SearchPath, Text: "docs/alpha[1].MD"}, hash1)

	byHash := check("hash prefix upper", SearchQuery{Field: SearchHash, Text: strings.ToUpper(hash1[:8])}, hash1)
	if byHash.HasMore || byHash.Commits[0].Subject == "" || byHash.Commits[0].AuthorName != "Alice [Maintainer]" {
		t.Fatalf("hash result not a full commit: %#v", byHash)
	}
	check("hash missing", SearchQuery{Field: SearchHash, Text: "deadbeefdeadbeef"})
	if res := run(SearchQuery{Field: SearchMessage, Text: ""}); len(res.Commits) != 0 {
		t.Fatalf("empty query returned commits: %#v", res)
	}
	if _, err := loadSearchAll(ctx, g, rr, SearchQuery{Field: SearchPath, Text: "../escape"}, 400, 1); err == nil {
		t.Fatal("invalid path should fail loadSearchAll")
	}
	if _, err := loadSearchAll(ctx, g, rr, SearchQuery{Field: SearchMessage, Text: "alpha"}, 399, 1); err == nil {
		t.Fatal("bad limit should fail loadSearchAll")
	}
}

func writeCommitPairCollidingPrefix(t *testing.T, root string) string {
	t.Helper()
	tree := testGit(t, root, "rev-parse", "HEAD^{tree}")
	parent := testGit(t, root, "rev-parse", "HEAD")
	seen := make(map[string]string)
	for i := 0; i < 1_000_000; i++ {
		body := fmt.Sprintf("tree %s\nparent %s\nauthor Lithe Test <lithe-test@example.invalid> 1700000000 +0000\ncommitter Lithe Test <lithe-test@example.invalid> 1700000000 +0000\n\nlithe-search-collision-%d\n", tree, parent, i)
		h := sha1.Sum([]byte(fmt.Sprintf("commit %d\x00%s", len(body), body)))
		prefix := hex.EncodeToString(h[:])[:4]
		if first, ok := seen[prefix]; ok {
			for _, content := range []string{first, body} {
				cmd := exec.Command("git", "-C", root, "hash-object", "-t", "commit", "-w", "--stdin")
				cmd.Stdin = strings.NewReader(content)
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("writing collision commit: %v\n%s", err, out)
				}
			}
			return prefix
		}
		seen[prefix] = body
	}
	t.Fatal("could not find two commit objects with a shared prefix")
	return ""
}

func TestSearchLoadSearchAllAmbiguousHash(t *testing.T) {
	ctx := context.Background()
	root := newTestRepo(t)
	prefix := writeCommitPairCollidingPrefix(t, root)
	rr := opsRepoAt(t, root)
	_, err := loadSearchAll(ctx, newGitRunner(), rr, SearchQuery{Field: SearchHash, Text: prefix}, 400, 1)
	if err == nil {
		t.Fatalf("ambiguous commit prefix %q did not error", prefix)
	}
	if !strings.Contains(err.Error(), "歧义") || !strings.Contains(err.Error(), "更长的哈希") {
		t.Fatalf("ambiguity error = %q", err)
	}
}

func TestSearchParseCommitPathIndexAndRealPaths(t *testing.T) {
	h1 := strings.Repeat("a", 40)
	h2 := strings.Repeat("b", 40)
	data := append([]byte{0, 0}, []byte(h1)...)
	data = append(data, 0, 0, '\n')
	data = append(data, []byte("docs/Alpha.md\x00dir/a b.txt\x00")...)
	data = append(data, 0, 0)
	data = append(data, []byte(h2)...)
	data = append(data, 0, 0, '\n')
	data = append(data, []byte("new.txt\x00")...)
	got := parseCommitPathIndex(data)
	if len(got[h1]) != 2 || got[h1][0] != "docs/Alpha.md" || got[h1][1] != "dir/a b.txt" {
		t.Fatalf("h1 paths = %#v", got[h1])
	}
	if len(got[h2]) != 1 || got[h2][0] != "new.txt" {
		t.Fatalf("h2 paths = %#v", got[h2])
	}

	ctx := context.Background()
	g := newGitRunner()
	_, rr, hash1, hash2, hash3 := searchRealRepo(t)
	paths, err := loadSearchPaths(ctx, g, rr, []string{hash1, hash2, hash3}, 1)
	if err != nil {
		t.Fatal(err)
	}
	contains := func(xs []string, want string) bool {
		for _, x := range xs {
			if x == want {
				return true
			}
		}
		return false
	}
	if !contains(paths[hash1], "docs/Alpha.md") || !contains(paths[hash1], "docs/Alpha[1].md") {
		t.Fatalf("hash1 paths = %v", paths[hash1])
	}
	if !contains(paths[hash2], "docs/Guide.md") {
		t.Fatalf("hash2 paths = %v", paths[hash2])
	}
	if !contains(paths[hash3], "src/OnlyPath.go") {
		t.Fatalf("hash3 paths = %v", paths[hash3])
	}
	if len(paths[hash1]) != 2 {
		t.Fatalf("hash1 includes unrelated traversal paths: %v", paths[hash1])
	}
	if _, err := loadSearchPaths(ctx, g, rr, []string{"not-a-hash"}, 1); err == nil {
		t.Fatal("short hash should be rejected by path index")
	}
	if rows := attachCommitPaths([]CommitRow{searchTestRow(hash2, "", "", "", "", "")}, paths); rows[0].Paths == nil ||
		len(rows[0].Paths) != 1 || rows[0].Paths[0] != "docs/Guide.md" {
		t.Fatalf("attached paths = %#v", rows[0].Paths)
	}
}

func TestSearchViewDebouncesAndSearchButtonAccelerates(t *testing.T) {
	meta := shellTestMeta()
	a, clock := newShellFixture(t, meta)
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Query: q, Limit: limit, Ref: q.Ref, Commits: []CommitRow{
			{Commit: Commit{Hash: strings.Repeat("a", 40), ShortHash: "aaaaaaa", Subject: "alpha one", AuthorName: "Alice"}},
			{Commit: Commit{Hash: strings.Repeat("b", 40), ShortHash: "bbbbbbb", Subject: "beta two", AuthorName: "Bob"}},
		}}, nil
	}
	a.sidebarPick.Set("search")
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "search view", func() bool { return tt.HasText("搜索全部历史") })

	a.search.text.Set("alpha")
	tt.Frame()
	if got := a.search.executed.Peek().Text; got != "alpha" {
		t.Fatalf("first character did not search immediately: executed=%q", got)
	}
	waitTesterUntil(t, tt, "alpha result", func() bool { return tt.HasText("alpha one") })

	a.search.text.Set("alpha two")
	tt.Frame()
	if got := a.search.executed.Peek().Text; got != "alpha" {
		t.Fatalf("second keypress searched without debounce: %q", got)
	}
	if clock.pending() == 0 {
		t.Fatal("no debounce timer armed")
	}
	clock.Advance(searchDebounce)
	tt.Frame()
	if got := a.search.executed.Peek().Text; got != "alpha two" {
		t.Fatalf("debounced query not applied: %q", got)
	}

	a.search.text.Set("beta")
	tt.Frame()
	if got := a.search.executed.Peek().Text; got != "alpha two" {
		t.Fatalf("query changed before button: %q", got)
	}
	if err := tt.Click("搜索"); err != nil {
		t.Fatalf("click search: %v", err)
	}
	tt.Frame()
	if got := a.search.executed.Peek().Text; got != "beta" {
		t.Fatalf("search button did not accelerate: %q", got)
	}
	waitTesterUntil(t, tt, "beta result", func() bool { return tt.HasText("beta two") })
	if a.search.timer != nil {
		t.Fatal("Search button left the debounce timer armed")
	}

	// Clearing the query is immediate and returns to the empty guidance state.
	a.search.text.Set("")
	tt.Frame()
	if got := a.search.executed.Peek().Text; got != "" {
		t.Fatalf("cleared query not applied immediately: %q", got)
	}
	waitTesterUntil(t, tt, "empty search", func() bool { return tt.HasText("输入搜索内容开始查找") })
}

func TestSearchLoadedPathAndDetailNavigation(t *testing.T) {
	root, rr, hash1, hash2, _ := searchRealRepo(t)
	m, err := loadMeta(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := newShellFixture(t, m)
	a.hooks.loadHistory = loadHistory
	a.sidebarPick.Set("search")
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitDialogUntil(t, tt, "search view", func() bool { return tt.HasText("搜索全部历史") })
	a.search.field.Set("path")
	a.search.text.Set("docs/guide.md")
	waitDialogUntil(t, tt, "path search result", func() bool { return tt.HasText("Beta feature") })
	if !tt.HasText("命中 1 条") {
		t.Fatalf("expected one path hit: %q", tt.Texts())
	}
	if a.search.selected.Peek() != hash2 {
		t.Fatalf("search selection = %q, want %q", a.search.selected.Peek(), hash2)
	}
	waitDialogUntil(t, tt, "search detail", func() bool { return tt.HasText("提交： " + hash2) })
	// The detail's file list is fed by the loaded search results; selecting a
	// commit opens its file diff through the same History content.
	waitDialogUntil(t, tt, "detail files", func() bool { return tt.HasText("docs/Guide.md") })
	if err := tt.Click("docs/Guide.md"); err != nil {
		t.Fatalf("click search detail file: %v", err)
	}
	waitDialogUntil(t, tt, "search diff", func() bool { return tt.HasText("Old text") && tt.HasText("New text") })
	_ = hash1
	_ = root
}

func TestSearchEmptyAndRetryAfterError(t *testing.T) {
	meta := shellTestMeta()
	a, _ := newShellFixture(t, meta)
	calls := 0
	a.hooks.searchAll = func(_ context.Context, _ *gitRunner, _ RepoInfo, q SearchQuery, limit, gen int) (SearchResult, error) {
		calls++
		if calls == 1 {
			return SearchResult{}, fmt.Errorf("simulated search failure")
		}
		return SearchResult{RepoGen: gen, Query: q}, nil
	}
	a.sidebarPick.Set("search")
	a.search.allHistory.Set(true)
	a.search.text.Set("needle")
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "search error", func() bool { return tt.HasText("搜索失败") })
	if !tt.HasText("simulated search failure") {
		t.Fatalf("error detail missing: %q", tt.Texts())
	}
	if err := tt.Click("重试"); err != nil {
		t.Fatalf("click retry: %v", err)
	}
	waitTesterUntil(t, tt, "search empty after retry", func() bool { return tt.HasText("没有匹配的提交") })
	if calls < 2 {
		t.Fatalf("retry did not run another search, calls=%d", calls)
	}
	for i := 0; i < 5; i++ {
		tt.Frame()
	}
	if err := tt.Click("清除搜索"); err != nil {
		t.Fatalf("click clear search: %v", err)
	}
	waitTesterUntil(t, tt, "cleared query", func() bool { return a.search.executed.Peek().Text == "" })
}

func TestSearchAllLoadsMorePages(t *testing.T) {
	meta := shellTestMeta()
	a, _ := newShellFixture(t, meta)
	var limits []int
	page := func(q SearchQuery, limit, gen int) SearchResult {
		limits = append(limits, limit)
		res := SearchResult{RepoGen: gen, Query: q}
		res.Commits = []Commit{
			{Hash: strings.Repeat("a", 40), ShortHash: "aaaaaaa", Subject: "needle first"},
			{Hash: strings.Repeat("b", 40), ShortHash: "bbbbbbb", Subject: "needle second"},
		}
		if limit == 400 {
			res.HasMore = true
		}
		return res
	}
	a.hooks.searchAll = func(_ context.Context, _ *gitRunner, _ RepoInfo, q SearchQuery, limit, gen int) (SearchResult, error) {
		return page(q, limit, gen), nil
	}
	a.sidebarPick.Set("search")
	a.search.allHistory.Set(true)
	a.search.text.Set("needle")
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "all-history hits", func() bool { return tt.HasText("needle first") })
	for i := 0; i < 5; i++ {
		tt.Frame()
	}
	if !tt.HasText("已加载 2 条，继续向下滚动或点击“加载更多”") {
		t.Fatalf("has-more hint missing: %q", tt.Texts())
	}
	if err := tt.Click("加载更多"); err != nil {
		t.Fatalf("click load more: %v", err)
	}
	waitTesterUntil(t, tt, "all pages loaded", func() bool { return tt.HasText("已加载全部 2 条") })
	if len(limits) < 2 || limits[0] != 400 || limits[1] != 800 {
		t.Fatalf("search page limits = %v", limits)
	}
	if a.search.limit.Peek() != 800 {
		t.Fatalf("search limit = %d", a.search.limit.Peek())
	}
}

func TestSearchSwitchQueryCancelsInFlight(t *testing.T) {
	meta := shellTestMeta()
	a, clock := newShellFixture(t, meta)
	firstStarted := make(chan struct{})
	firstCanceled := make(chan struct{})
	release := make(chan struct{})
	a.hooks.searchAll = func(ctx context.Context, _ *gitRunner, _ RepoInfo, q SearchQuery, limit, gen int) (SearchResult, error) {
		if q.Text == "first" {
			close(firstStarted)
			select {
			case <-ctx.Done():
				close(firstCanceled)
				return SearchResult{}, ctx.Err()
			case <-release:
			}
		}
		return SearchResult{RepoGen: gen, Query: q, Commits: []Commit{{Hash: strings.Repeat("c", 40), ShortHash: "ccccccc", Subject: "second result"}}}, nil
	}
	a.sidebarPick.Set("search")
	a.search.allHistory.Set(true)
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "search view", func() bool { return tt.HasText("搜索全部历史") })
	a.search.text.Set("first")
	tt.Frame()
	for i := 0; i < 2000; i++ {
		tt.Frame()
		select {
		case <-firstStarted:
			goto started
		default:
		}
	}
	t.Fatal("first search did not start")
started:
	a.search.text.Set("second")
	tt.Frame()
	if a.search.executed.Peek().Text != "first" {
		t.Fatalf("second text applied before debounce: %q", a.search.executed.Peek().Text)
	}
	clock.Advance(searchDebounce)
	tt.Frame()
	waitTesterUntil(t, tt, "second result", func() bool { return tt.HasText("second result") })
	select {
	case <-firstCanceled:
	default:
		close(release)
		t.Fatal("first all-history search was not canceled by the new Async key")
	}
}

func TestSearchCrossRepoDropsLateResult(t *testing.T) {
	a, _ := newShellFixture(t, shellTestMeta())
	started := make(chan struct{})
	canceled := make(chan struct{})
	release := make(chan struct{})
	a.hooks.searchAll = func(ctx context.Context, _ *gitRunner, _ RepoInfo, q SearchQuery, limit, gen int) (SearchResult, error) {
		if gen == 1 {
			close(started)
			select {
			case <-ctx.Done():
				close(canceled)
				return SearchResult{RepoGen: 1, Query: q}, ctx.Err()
			case <-release:
				return SearchResult{RepoGen: 1, Query: q, Commits: []Commit{
					{Hash: strings.Repeat("d", 40), ShortHash: "ddddddd", Subject: "stale repo one result"},
				}}, nil
			}
		}
		return SearchResult{RepoGen: gen, Query: q, Commits: []Commit{
			{Hash: strings.Repeat("e", 40), ShortHash: "eeeeeee", Subject: "fresh repo two result"},
		}}, nil
	}
	a.sidebarPick.Set("search")
	a.search.allHistory.Set(true)
	a.search.text.Set("shared query")
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "first repo search view", func() bool { return tt.HasText("搜索全部历史") })
	for i := 0; i < 4000; i++ {
		tt.Frame()
		select {
		case <-started:
			goto searchStarted
		default:
		}
	}
	t.Fatal("first repo search did not start")
searchStarted:
	a.repoGen.Set(2)
	waitTesterUntil(t, tt, "second repo result", func() bool { return tt.HasText("fresh repo two result") })
	select {
	case <-canceled:
	case <-release:
		close(release)
		t.Fatal("first repo search was not canceled by switching repository generation")
	default:
		close(release)
		for i := 0; i < 50; i++ {
			tt.Frame()
		}
	}
	if tt.HasText("stale repo one result") {
		t.Fatalf("stale repository result leaked into the new search: %q", tt.Texts())
	}
}

func TestSearchLoadedPathRenameMergeHexRealGit(t *testing.T) {
	root := newTestRepo(t)
	writeTestFile(t, root, "old-name.txt", "one\n")
	c1 := opsCommitAll(t, root, "add old path")
	testGit(t, root, "mv", "old-name.txt", "new-name.txt")
	c2 := opsCommitAll(t, root, "rename old to new")
	hexPath := strings.Repeat("a", 40)
	writeTestFile(t, root, hexPath, "hex path name\n")
	c3 := opsCommitAll(t, root, "add hash-named path")
	testGit(t, root, "branch", "side")
	writeTestFile(t, root, "conflict.txt", "main\n")
	opsCommitAll(t, root, "main conflict side")
	testGit(t, root, "checkout", "-q", "side")
	writeTestFile(t, root, "conflict.txt", "side\n")
	opsCommitAll(t, root, "side conflict change")
	testGit(t, root, "checkout", "-q", "main")
	if err := opsGitErr(root, "merge", "--no-ff", "--no-edit", "side"); err == nil {
		t.Fatal("merge did not conflict")
	}
	writeTestFile(t, root, "conflict.txt", "resolved\n")
	testGit(t, root, "add", "--", "conflict.txt")
	testGit(t, root, "commit", "-qm", "merge side resolve conflict")
	c4 := testGit(t, root, "rev-parse", "HEAD")
	rr := opsRepoAt(t, root)
	g := newGitRunner()
	paths, err := loadSearchPaths(context.Background(), g, rr, []string{c1, c2, c3, c4}, 1)
	if err != nil {
		t.Fatalf("loadSearchPaths: %v", err)
	}
	if !slices.Contains(paths[c1], "old-name.txt") {
		t.Fatalf("add commit paths = %v", paths[c1])
	}
	if !slices.Contains(paths[c2], "old-name.txt") || !slices.Contains(paths[c2], "new-name.txt") {
		t.Fatalf("rename commit paths = %v, want old and new path", paths[c2])
	}
	if !slices.Equal(paths[c3], []string{hexPath}) {
		t.Fatalf("hex-named path was swallowed or joined: %v", paths[c3])
	}
	if !slices.Contains(paths[c4], "conflict.txt") {
		t.Fatalf("conflict-resolved merge paths = %v", paths[c4])
	}

	rows := []CommitRow{{Hash: c2}, {Hash: c4}}
	hits := searchCommits(attachCommitPaths(rows, paths), SearchQuery{Field: SearchPath, Text: "OLD-name.TXT"})
	if len(hits) != 1 || hits[0].Hash != c2 {
		t.Fatalf("loaded path search for old rename path = %+v", hits)
	}
	hits = searchCommits(attachCommitPaths(rows, paths), SearchQuery{Field: SearchPath, Text: "conflict.txt"})
	if len(hits) != 1 || hits[0].Hash != c4 {
		t.Fatalf("loaded path search for conflict path = %+v", hits)
	}
	for _, tc := range []struct {
		path, hash string
	}{
		{"OLD-NAME.TXT", c2},
		{"conflict.txt", c4},
	} {
		res, err := loadSearchAll(context.Background(), g, rr,
			SearchQuery{Field: SearchPath, Text: tc.path}, 400, 1)
		if err != nil {
			t.Fatalf("all-history path %q: %v", tc.path, err)
		}
		found := false
		for _, c := range res.Commits {
			if c.Hash == tc.hash {
				found = true
			}
		}
		if !found {
			t.Fatalf("all-history path %q did not hit %s; got %+v", tc.path, tc.hash, res.Commits)
		}
	}
}

func TestSearchParseNameStatusPathIndexSentinelAndHexPath(t *testing.T) {
	h1 := strings.Repeat("a", 40)
	h2 := strings.Repeat("b", 40)
	hexPath := strings.Repeat("c", 40)
	data := "\x00\x00lithe-commit:" + h1 +
		"\x00\x00\x00\nR100\x00old.txt\x00new.txt\x00\x00\x00lithe-commit:" + h1 +
		"\x00\x00\x00\nM\x00conflict.txt\x00\x00\x00lithe-commit:" + h2 +
		"\x00\x00\x00\nA\x00" + hexPath + "\x00"
	got := parseCommitPathIndex([]byte(data), h1, h2)
	if !slices.Equal(got[h1], []string{"old.txt", "new.txt", "conflict.txt"}) {
		t.Fatalf("merged rename+merge paths = %v", got[h1])
	}
	if !slices.Equal(got[h2], []string{hexPath}) {
		t.Fatalf("hex path after sentinel = %v", got[h2])
	}
	// A path that looks like a sentinel header is not a header: headers are
	// preceded by two empty tokens, paths never are.
	fakeHeader := "lithe-commit:" + h2
	data2 := "\x00\x00lithe-commit:" + h1 +
		"\x00\x00\x00\nA\x00" + fakeHeader + "\x00"
	got2 := parseCommitPathIndex([]byte(data2), h1, h2)
	if !slices.Equal(got2[h1], []string{fakeHeader}) || len(got2[h2]) != 0 {
		t.Fatalf("sentinel-looking path was treated as a commit: %v", got2)
	}
}

func TestSearchPathIndexEightHundredHashesViaStdin(t *testing.T) {
	const count = 805
	root := opsInitEmptyRepo(t)
	var stream strings.Builder
	for i := 0; i < count; i++ {
		msg := fmt.Sprintf("bulk %d", i)
		fmt.Fprintf(&stream, "commit refs/heads/main\nmark :%d\nauthor Lithe <lithe@example.invalid> %d +0000\ncommitter Lithe <lithe@example.invalid> %d +0000\ndata %d\n%s\n", i+1, 1700000000+i, 1700000000+i, len(msg), msg)
		if i > 0 {
			fmt.Fprintf(&stream, "from :%d\n", i)
		}
		content := fmt.Sprintf("content %d\n", i)
		fmt.Fprintf(&stream, "M 100644 inline bulk-%03d.txt\ndata %d\n%s\n", i, len(content), content)
	}
	cmd := exec.Command("git", "-C", root, "fast-import", "--quiet")
	cmd.Stdin = strings.NewReader(stream.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fast-import: %v\n%s", err, out)
	}
	raw := testGitBytes(t, root, "log", "--format=%H", "-n", fmt.Sprint(count), "main")
	hashes := strings.Fields(string(raw))
	if len(hashes) != count {
		t.Fatalf("hashes = %d, want %d", len(hashes), count)
	}
	if joined := strings.Join(hashes, "\n"); len(joined) <= 32767 {
		t.Fatalf("test input is only %d bytes; it would not exceed the Windows argv limit", len(joined))
	}
	rr := opsRepoAt(t, root)
	paths, err := loadSearchPaths(context.Background(), newGitRunner(), rr, hashes, 1)
	if err != nil {
		t.Fatalf("loadSearchPaths with %d hashes: %v", count, err)
	}
	if len(paths) != count {
		t.Fatalf("paths map len = %d, want %d", len(paths), count)
	}
	for i := 0; i < count; i++ {
		h := hashes[count-1-i]
		want := fmt.Sprintf("bulk-%03d.txt", i)
		if !slices.Contains(paths[h], want) {
			t.Fatalf("commit %d (%s) paths = %v, want %s", i, h, paths[h], want)
		}
	}
}

func TestSearchCancelAllHistoryIsImmediateAndHidesStaleResult(t *testing.T) {
	a, _ := newShellFixture(t, shellTestMeta())
	started := make(chan struct{})
	canceled := make(chan struct{})
	release := make(chan struct{})
	a.hooks.searchAll = func(ctx context.Context, _ *gitRunner, _ RepoInfo, q SearchQuery, limit, gen int) (SearchResult, error) {
		close(started)
		select {
		case <-ctx.Done():
			close(canceled)
			return SearchResult{RepoGen: gen, Query: q}, ctx.Err()
		case <-release:
			return SearchResult{RepoGen: gen, Query: q, Commits: []Commit{
				{Hash: strings.Repeat("f", 40), ShortHash: "fffffff", Subject: "slow result must not appear"},
			}}, nil
		}
	}
	a.sidebarPick.Set("search")
	a.search.allHistory.Set(true)
	a.search.text.Set("slow")
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "search view", func() bool { return tt.HasText("搜索全部历史") })
	for i := 0; i < 4000; i++ {
		tt.Frame()
		select {
		case <-started:
			goto cancelSearchStarted
		default:
		}
	}
	t.Fatal("slow all-history search did not start")
cancelSearchStarted:
	if _, ok := tt.AccessByRole(ui.RoleButton, "取消搜索"); !ok {
		t.Fatalf("all-history search has no visible cancel button: %q", tt.Texts())
	}
	clickRoleButton(t, tt, "取消搜索")
	waitTesterUntil(t, tt, "search cancellation", func() bool {
		return a.search.executed.Peek().Text == ""
	})
	select {
	case <-canceled:
	case <-release:
		t.Fatal("cancel search did not cancel the Async context")
	default:
		close(release)
		for i := 0; i < 200; i++ {
			tt.Frame()
		}
	}
	// The query key is cleared at once; its disabled async result still
	// needs frames to arrive. Wait for it without advancing the fake clock,
	// so the 250 ms debounce can never explain the empty guidance.
	waitTesterUntil(t, tt, "canceled search empty guidance", func() bool {
		return tt.HasText("输入搜索内容开始查找") || tt.HasText("slow result must not appear")
	})
	if tt.HasText("slow result must not appear") {
		t.Fatalf("canceled search result appeared later: %q", tt.Texts())
	}
	if a.search.text.Peek() != "" {
		t.Fatalf("canceled search did not clear its text: %q", a.search.text.Peek())
	}
}

func TestSearchLoadedPathPendingHidesFalseEmptyState(t *testing.T) {
	a, _ := newShellFixture(t, shellTestMeta())
	hash := strings.Repeat("d", 40)
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: []CommitRow{
			{Commit: Commit{Hash: hash, ShortHash: "ddddddd", Subject: "Doc commit", AuthorName: "Alice"}},
		}}, nil
	}
	pathsStarted := make(chan struct{})
	releasePaths := make(chan struct{})
	a.hooks.searchPaths = func(ctx context.Context, _ *gitRunner, _ RepoInfo, hashes []string, gen int) (map[string][]string, error) {
		close(pathsStarted)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-releasePaths:
			return map[string][]string{hash: {"docs/guide.md"}}, nil
		}
	}
	a.sidebarPick.Set("search")
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "search view", func() bool { return tt.HasText("搜索全部历史") })
	a.search.field.Set("path")
	a.search.text.Set("docs/guide.md")
	for i := 0; i < 4000; i++ {
		tt.Frame()
		select {
		case <-pathsStarted:
			goto pathsPending
		default:
		}
	}
	t.Fatal("path index did not start")
pathsPending:
	for i := 0; i < 10; i++ {
		tt.Frame()
	}
	if !tt.HasText("正在更新搜索结果…") {
		t.Fatalf("pending path index is not announced: %q", tt.Texts())
	}
	if tt.HasText("没有匹配的提交") || tt.HasText("清除搜索") {
		t.Fatalf("pending path index falsely reported no results: %q", tt.Texts())
	}
	close(releasePaths)
	waitTesterUntil(t, tt, "loaded path result after index", func() bool { return tt.HasText("Doc commit") })
	if !tt.HasText("命中 1 条") {
		t.Fatalf("loaded path result count missing: %q", tt.Texts())
	}
}

func TestSearchLoadedHashValidationMatchesAllHistory(t *testing.T) {
	a, _ := newShellFixture(t, shellTestMeta())
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: []CommitRow{
			{Commit: Commit{Hash: strings.Repeat("a", 40), ShortHash: "aaaaaaa", Subject: "alpha", AuthorName: "Alice"}},
		}}, nil
	}
	a.sidebarPick.Set("search")
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "search view", func() bool { return tt.HasText("搜索全部历史") })
	a.search.field.Set("hash")
	a.search.text.Set("not-hex")
	waitTesterUntil(t, tt, "loaded hash validation", func() bool {
		return tt.HasText("提交哈希必须是 4–64 位十六进制字符")
	})
	if tt.HasText("没有匹配的提交") {
		t.Fatalf("invalid loaded hash claimed no matches: %q", tt.Texts())
	}
}

func TestSearchParentNavigationDoesNotPolluteHistory(t *testing.T) {
	a, _ := newShellFixture(t, shellTestMeta())
	parent := strings.Repeat("a", 40)
	child := strings.Repeat("b", 40)
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: []CommitRow{
			{Commit: Commit{Hash: child, ShortHash: "bbbbbbb", Subject: "match child", AuthorName: "Alice", Parents: []string{parent}}},
			{Commit: Commit{Hash: parent, ShortHash: "aaaaaaa", Subject: "match parent", AuthorName: "Alice"}},
		}}, nil
	}
	a.hooks.loadCommitDetail = func(_ context.Context, _ *gitRunner, _ RepoInfo, commit Commit) (CommitDetail, error) {
		return CommitDetail{Hash: commit.Hash}, nil
	}
	a.sidebarPick.Set("search")
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "search view", func() bool { return tt.HasText("搜索全部历史") })
	a.search.text.Set("match")
	waitTesterUntil(t, tt, "search results and child detail", func() bool {
		return a.search.selected.Peek() == child && tt.HasText("提交： "+child)
	})
	clickRoleButton(t, tt, shortHashLabel(parent))
	waitTesterUntil(t, tt, "search parent selected", func() bool {
		return a.search.selected.Peek() == parent && tt.HasText("提交： "+parent)
	})
	if a.selectedCommit.Peek() != "" || a.logQuery.Peek() != "" || a.historyAuthor.Peek() != "" || a.historyRef.Peek() != "" {
		t.Fatalf("Search parent navigation changed History state: selected=%q query=%q author=%q ref=%q",
			a.selectedCommit.Peek(), a.logQuery.Peek(), a.historyAuthor.Peek(), a.historyRef.Peek())
	}
}

func TestSearchResultAuthorStaysSingleLine(t *testing.T) {
	a, _ := newShellFixture(t, shellTestMeta())
	const longAuthor = "Lithe CUA Acceptance Maintainer With Long Name"
	hash := strings.Repeat("c", 40)
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: []CommitRow{
			{Commit: Commit{Hash: hash, ShortHash: "ccccccc", Subject: "needle result", AuthorName: longAuthor}},
		}}, nil
	}
	a.hooks.loadCommitDetail = func(_ context.Context, _ *gitRunner, _ RepoInfo, c Commit) (CommitDetail, error) {
		return CommitDetail{Hash: c.Hash}, nil
	}
	a.sidebarPick.Set("search")
	tt := ui.NewTester(a.view, 1080, 700)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "search controls", func() bool { return tt.HasText("搜索全部历史") })
	a.search.text.Set("needle")
	waitTesterUntil(t, tt, "long author result", func() bool { return tt.HasText(longAuthor) })
	for i := 0; i < 4; i++ {
		tt.Frame()
	}
	rect, ok := tt.Find(longAuthor)
	if !ok {
		t.Fatalf("long author text not laid out: %q", tt.Texts())
	}
	t.Logf("long author rect: %+v", rect)
	if rect.H > 24 {
		t.Fatalf("Search author wrapped to %.1f DIP high inside a 34 DIP row: %+v", rect.H, rect)
	}
}
