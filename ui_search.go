package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lishuangquan1987/mygo-antdesign/v2/ant"
)

const (
	searchPageSize    = 400
	searchDebounce    = 250 * time.Millisecond
	searchMaxTextRune = 256
)

var searchHashTextRE = regexp.MustCompile(`^[0-9a-fA-F]{4,64}$`)

func searchFieldFromName(name string) SearchField {
	switch name {
	case "author":
		return SearchAuthor
	case "hash":
		return SearchHash
	case "path":
		return SearchPath
	default:
		return SearchMessage
	}
}

func searchFieldName(field SearchField) string {
	switch field {
	case SearchAuthor:
		return "author"
	case SearchHash:
		return "hash"
	case SearchPath:
		return "path"
	default:
		return "message"
	}
}

func searchFieldLabel(field SearchField) string {
	switch field {
	case SearchAuthor:
		return "作者"
	case SearchHash:
		return "提交哈希"
	case SearchPath:
		return "路径"
	default:
		return "消息 / 描述"
	}
}

// searchViewState is the per-repository Search draft and its debounced
// executed query. The view itself is rebuilt when switching tabs, so both
// belong to the tab snapshot rather than to local view variables.
type searchViewState struct {
	field      *ui.Signal[string]
	text       *ui.Signal[string]
	allHistory *ui.Signal[bool]
	limit      *ui.Signal[int]
	selected   *ui.Signal[string]
	executed   *ui.Signal[SearchQuery]

	timer     schedulerTimer
	timerSeq  int
	lastDraft SearchQuery
}

func newSearchViewState() *searchViewState {
	return &searchViewState{
		field:      ui.NewSignal("message"),
		text:       ui.NewSignal(""),
		allHistory: ui.NewSignal(false),
		limit:      ui.NewSignal(searchPageSize),
		selected:   ui.NewSignal(""),
		executed:   ui.NewSignal(SearchQuery{}),
	}
}

func (s *searchViewState) draft() SearchQuery {
	return SearchQuery{
		Field:      searchFieldFromName(s.field.Get()),
		Text:       strings.TrimSpace(s.text.Get()),
		AllHistory: s.allHistory.Get(),
	}
}

func (a *app) cancelSearchPending() {
	st := a.search
	if st == nil {
		return
	}
	st.timerSeq++
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
}

func (a *app) searchDraftChanged(q SearchQuery, initial bool) {
	st := a.search
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
	st.timerSeq++
	seq := st.timerSeq
	prev := st.lastDraft
	st.lastDraft = q
	if q == st.executed.Peek() {
		return
	}
	immediate := initial || q.Text == "" || (prev.Text == "" && q.Text != "")
	if immediate {
		a.applySearchQuery(q)
		return
	}
	st.timer = a.clock.AfterFunc(searchDebounce, func() {
		a.post(func() {
			if seq != st.timerSeq {
				return
			}
			st.timer = nil
			a.applySearchQuery(q)
		})
	})
}

func (a *app) applySearchQuery(q SearchQuery) {
	st := a.search
	old := st.executed.Peek()
	if old.Field != q.Field || old.Text != q.Text || old.AllHistory != q.AllHistory {
		st.selected.Set("")
		st.limit.Set(searchPageSize)
	}
	st.executed.Set(q)
}

func (a *app) searchNow() {
	st := a.search
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
	st.timerSeq++
	q := st.draft()
	st.lastDraft = q
	if q == st.executed.Peek() {
		a.refreshNow()
		return
	}
	a.applySearchQuery(q)
}

// cancelSearch drops the in-flight all-history query immediately. Clearing
// executed changes the Async key (cancelling its context) and clearing the
// text keeps the draft equal to the executed empty query, so no debounce
// timer revives it.
func (a *app) cancelSearch() {
	st := a.search
	a.cancelSearchPending()
	q := st.draft()
	q.Text = ""
	st.limit.Set(searchPageSize)
	st.selected.Set("")
	a.selectedDetFile.Set("")
	st.executed.Set(q)
	st.lastDraft = q
	st.text.Set("")
	st.timerSeq++
}

func searchQueryValidation(q SearchQuery) error {
	text := strings.TrimSpace(q.Text)
	if text == "" {
		return nil
	}
	if strings.ContainsRune(text, 0) {
		return errors.New("搜索内容不能包含 NUL")
	}
	if len([]rune(text)) > searchMaxTextRune {
		return fmt.Errorf("搜索内容不能超过 %d 个字符", searchMaxTextRune)
	}
	switch q.Field {
	case SearchMessage, SearchAuthor:
		return nil
	case SearchHash:
		if !searchHashTextRE.MatchString(text) {
			return errors.New("提交哈希必须是 4–64 位十六进制字符")
		}
		return nil
	case SearchPath:
		if _, err := cleanGitPaths([]string{text}); err != nil {
			return fmt.Errorf("无效的搜索路径：%s", firstLine(readableError(err)))
		}
		return nil
	default:
		return errors.New("未知的搜索字段")
	}
}

// searchCommits is the pure in-memory query over the History rows already
// loaded in the current repository. Text matching is literal and
// case-insensitive; Paths comes from the lazy path index the Search view fills.
func searchCommits(rows []CommitRow, q SearchQuery) []Commit {
	needle := strings.ToLower(strings.TrimSpace(q.Text))
	if needle == "" {
		return nil
	}
	var out []Commit
	for _, row := range rows {
		if row.Uncommitted {
			continue
		}
		var hay string
		switch q.Field {
		case SearchAuthor:
			hay = row.AuthorName + "\n" + row.AuthorEmail
		case SearchHash:
			hay = row.Hash + "\n" + row.ShortHash
		case SearchPath:
			hay = strings.Join(row.Paths, "\n")
		default:
			hay = row.Subject + "\n" + row.Body
		}
		if strings.Contains(strings.ToLower(hay), needle) {
			out = append(out, row.Commit)
		}
	}
	return out
}

func buildSearchArgs(q SearchQuery, limit int) ([]string, error) {
	if limit <= 0 || limit%searchPageSize != 0 {
		return nil, fmt.Errorf("buildSearchArgs: limit %d must be a positive multiple of 400", limit)
	}
	text := strings.TrimSpace(q.Text)
	if text == "" {
		return nil, nil
	}
	if err := searchQueryValidation(q); err != nil {
		return nil, err
	}
	if q.Field == SearchHash {
		return []string{"rev-parse", "--verify", "--quiet", strings.ToLower(text) + "^{commit}"}, nil
	}
	args := []string{"log", "--all"}
	var path string
	switch q.Field {
	case SearchMessage:
		args = append(args, "-i", "--fixed-strings", "--grep="+text)
	case SearchAuthor:
		args = append(args, "-i", "--fixed-strings", "--author="+text)
	case SearchPath:
		cleaned, err := cleanGitPaths([]string{text})
		if err != nil {
			return nil, err
		}
		path = cleaned[0]
		args = append(args, "-i")
	default:
		return nil, fmt.Errorf("未知的搜索字段：%d", q.Field)
	}
	args = append(args, "--date-order", "-n", strconv.Itoa(limit),
		"--decorate=full", "-z", "--format="+logFormat, "--")
	if q.Field == SearchPath {
		args = append(args, path)
	}
	return args, nil
}

func loadSearchAll(ctx context.Context, g *gitRunner, rr RepoInfo, q SearchQuery, limit, repoGen int) (SearchResult, error) {
	result := SearchResult{RepoGen: repoGen, Query: q}
	if strings.TrimSpace(q.Text) == "" {
		return result, nil
	}
	args, err := buildSearchArgs(q, limit)
	if err != nil {
		return result, err
	}
	if q.Field == SearchHash {
		hash := strings.ToLower(strings.TrimSpace(q.Text))
		out, err := g.read(ctx, rr.Root, "search-hash", 4096, args...)
		if err != nil {
			var ge *GitError
			if !errors.As(err, &ge) || ge.Kind != ErrGit {
				return result, err
			}
			// --quiet makes not-found and ambiguous object IDs look alike.
			// Re-run once without it on any rev-parse failure to give a
			// readable ambiguity error; a missing object is an empty result.
			probe, probeErr := g.read(ctx, rr.Root, "search-hash", 4096,
				"rev-parse", "--verify", hash+"^{commit}")
			if probeErr == nil {
				full := strings.TrimSpace(string(probe))
				if full == "" {
					return result, nil
				}
				commits, err := loadSearchHashCommits(ctx, g, rr, full, repoGen)
				if err != nil {
					return result, err
				}
				result.Commits = commits
				return result, nil
			}
			var pe *GitError
			if errors.As(probeErr, &pe) && strings.Contains(strings.ToLower(pe.Stderr), "ambiguous") {
				return result, fmt.Errorf("提交哈希 %s 有歧义，请提供更长的哈希", hash)
			}
			if errors.As(probeErr, &pe) && pe.Kind == ErrGit &&
				(pe.ExitCode == 1 || ge.ExitCode == 1) {
				return result, nil
			}
			return result, probeErr
		}
		full := strings.TrimSpace(string(out))
		if full == "" {
			return result, nil
		}
		commits, err := loadSearchHashCommits(ctx, g, rr, full, repoGen)
		if err != nil {
			return result, err
		}
		result.Commits = commits
		return result, nil
	}
	var data []byte
	if q.Field == SearchPath {
		// Keep buildSearchArgs' pathspec literal; the logger needs case-
		// insensitive matching too, so give this one request exclusive
		// literal+icase pathspec magic (Git forbids mixing that with the
		// process-wide GIT_LITERAL_PATHSPECS used for user paths).
		args[len(args)-1] = ":(literal,icase)" + args[len(args)-1]
		data, err = g.readWithoutLiteralPathspec(ctx, rr.Root, "search", maxStructuredOut, args...)
	} else {
		data, err = g.read(ctx, rr.Root, "search", maxStructuredOut, args...)
	}
	if err != nil {
		return result, err
	}
	commits, err := parseLog(data)
	if err != nil {
		return result, err
	}
	result.Commits = commits
	result.HasMore = len(commits) == limit
	return result, nil
}

func loadSearchHashCommits(ctx context.Context, g *gitRunner, rr RepoInfo, full string, repoGen int) ([]Commit, error) {
	_ = repoGen
	data, err := g.read(ctx, rr.Root, "search-hash", maxStructuredOut,
		"log", "-1", "--decorate=full", "-z", "--format="+logFormat, full, "--")
	if err != nil {
		return nil, err
	}
	commits, err := parseLog(data)
	if err != nil {
		return nil, err
	}
	return commits, nil
}

func commitHashSignature(rows []CommitRow) string {
	hashes := make([]string, 0, len(rows))
	for _, row := range rows {
		if !row.Uncommitted && row.Hash != "" {
			hashes = append(hashes, row.Hash)
		}
	}
	return strings.Join(hashes, "\x00")
}

func hashesFromSignature(sig string) []string {
	if sig == "" {
		return nil
	}
	return strings.Split(sig, "\x00")
}

func attachCommitPaths(rows []CommitRow, paths map[string][]string) []CommitRow {
	out := make([]CommitRow, len(rows))
	copy(out, rows)
	for i := range out {
		if p := paths[out[i].Hash]; len(p) > 0 {
			out[i].Paths = p
		}
	}
	return out
}

// loadSearchPaths returns changed paths for exactly the supplied commits in
// one git process. The NUL sentinel before %H is unambiguous because a path
// cannot contain NUL; --no-walk prevents traversing beyond the loaded page.
func loadSearchPaths(ctx context.Context, g *gitRunner, rr RepoInfo, hashes []string, repoGen int) (map[string][]string, error) {
	_ = repoGen
	out := make(map[string][]string, len(hashes))
	clean := make([]string, 0, len(hashes))
	seen := make(map[string]bool, len(hashes))
	for _, h := range hashes {
		h = strings.TrimSpace(h)
		if len(h) != 40 && len(h) != 64 {
			return nil, fmt.Errorf("搜索路径索引：无效的提交哈希 %q", h)
		}
		if !isHex(h) {
			return nil, fmt.Errorf("搜索路径索引：无效的提交哈希 %q", h)
		}
		if !seen[h] {
			seen[h] = true
			clean = append(clean, h)
		}
		out[h] = nil
	}
	if len(clean) == 0 {
		return out, nil
	}
	args := []string{"log", "--no-walk=unsorted", "--name-status", "-z", "-M", "-m",
		"--format=%x00%x00lithe-commit:%H%x00%x00", "--stdin", "--"}
	result, err := g.run(ctx, gitRequest{
		Dir:         rr.Root,
		Op:          "search-paths",
		Kind:        kindRead,
		Args:        args,
		Stdin:       []byte(strings.Join(clean, "\n") + "\n"),
		OutputLimit: maxStructuredOut,
	})
	if err != nil {
		return nil, err
	}
	if result.Truncated {
		return nil, &GitError{Kind: ErrGit, Op: "search-paths", ExitCode: -1, Stderr: "git 输出超过 16 MiB"}
	}
	for hash, paths := range parseCommitPathIndex(result.Data, clean...) {
		if seen[hash] {
			out[hash] = paths
		}
	}
	return out, nil
}

func isNameStatus(s string) bool {
	if len(s) == 0 || len(s) > 4 {
		return false
	}
	if !strings.ContainsRune("ACDMRTUX", rune(s[0])) {
		return false
	}
	for _, r := range s[1:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func appendUniquePath(paths []string, path string) []string {
	for _, existing := range paths {
		if existing == path {
			return paths
		}
	}
	return append(paths, path)
}

// parseCommitPathIndex reads the structured name-status stream produced by
// loadSearchPaths. Commit headers use the "lithe-commit:" sentinel, so a
// changed file whose name is exactly a 40/64 hex object id is still a path.
func parseCommitPathIndex(data []byte, hashes ...string) map[string][]string {
	tokens := bytes.Split(data, []byte{0})
	hasHeader := false
	for _, tok := range tokens {
		if bytes.HasPrefix(tok, []byte("lithe-commit:")) {
			hasHeader = true
			break
		}
	}
	if hasHeader {
		return parseNameStatusPathIndex(tokens, hashes)
	}
	// Compatibility for the previous name-only stream (without statuses).
	// New output always carries the sentinel above.
	return parseOldPathIndex(tokens, hashes)
}

func parseNameStatusPathIndex(tokens [][]byte, hashes []string) map[string][]string {
	out := make(map[string][]string)
	expected := make(map[string]bool, len(hashes))
	for _, h := range hashes {
		expected[h] = true
	}
	current := ""
	emptyRun := 0
	for i := 0; i < len(tokens); {
		raw := tokens[i]
		i++
		if len(raw) == 0 {
			emptyRun++
			continue
		}
		text := string(raw)
		if hash, ok := strings.CutPrefix(text, "lithe-commit:"); ok &&
			(len(hash) == 40 || len(hash) == 64) && isHex(hash) &&
			emptyRun >= 2 && (len(expected) == 0 || expected[hash]) {
			current = hash
			emptyRun = 0
			if _, exists := out[hash]; !exists {
				out[hash] = nil
			}
			continue
		}
		emptyRun = 0
		if current == "" {
			continue
		}
		status := strings.TrimLeft(text, "\r\n")
		if !isNameStatus(status) {
			continue
		}
		count := 1
		if status[0] == 'R' || status[0] == 'C' {
			count = 2
		}
		for j := 0; j < count; j++ {
			for i < len(tokens) && len(tokens[i]) == 0 {
				i++
			}
			if i >= len(tokens) {
				break
			}
			path := string(tokens[i])
			i++
			if path == "" {
				continue
			}
			out[current] = appendUniquePath(out[current], path)
		}
	}
	return out
}

func parseOldPathIndex(tokens [][]byte, hashes []string) map[string][]string {
	out := make(map[string][]string)
	expected := make(map[string]bool, len(hashes))
	for _, h := range hashes {
		expected[h] = true
	}
	prevEmpty := true
	afterHash := false
	current := ""
	for _, tok := range tokens {
		if len(tok) == 0 {
			prevEmpty = true
			continue
		}
		text := string(tok)
		if prevEmpty && (len(text) == 40 || len(text) == 64) && isHex(text) &&
			(len(expected) == 0 || expected[text]) {
			current = text
			if _, ok := out[current]; !ok {
				out[current] = nil
			}
			afterHash = true
			prevEmpty = false
			continue
		}
		if current != "" {
			if afterHash {
				text = strings.TrimPrefix(text, "\n")
				afterHash = false
			}
			out[current] = appendUniquePath(out[current], text)
		}
		prevEmpty = false
	}
	return out
}

type searchAllKey struct {
	RepoGen int
	Query   SearchQuery
	Limit   int
	Rev     int
	Enabled bool
}

func (a *app) newSearchAllAsync() *ui.Async[SearchResult] {
	rr := a.repoInfo.Peek()
	return ui.NewAsync(
		func() searchAllKey {
			q := a.search.executed.Get()
			return searchAllKey{
				RepoGen: a.repoGen.Get(), Query: q, Limit: a.search.limit.Get(),
				Rev: a.refreshRev.Get(), Enabled: q.AllHistory && strings.TrimSpace(q.Text) != "",
			}
		},
		func(fctx context.Context, key searchAllKey) (SearchResult, error) {
			if !key.Enabled || rr.Root == "" || key.RepoGen == 0 {
				return SearchResult{RepoGen: key.RepoGen, Query: key.Query}, nil
			}
			return a.hooks.searchAll(fctx, a.runner, rr, key.Query, key.Limit, key.RepoGen)
		},
	)
}

type searchPathKey struct {
	RepoGen int
	Rev     int
	Enabled bool
	Hashes  string
}

func (a *app) newSearchPathsAsync(log *ui.Async[LogModel]) *ui.Async[map[string][]string] {
	rr := a.repoInfo.Peek()
	return ui.NewAsync(
		func() searchPathKey {
			q := a.search.executed.Get()
			if q.AllHistory || q.Field != SearchPath || strings.TrimSpace(q.Text) == "" ||
				searchQueryValidation(q) != nil {
				return searchPathKey{Enabled: false}
			}
			return searchPathKey{RepoGen: a.repoGen.Get(), Rev: a.refreshRev.Get(),
				Enabled: true, Hashes: commitHashSignature(log.Get().Commits)}
		},
		func(fctx context.Context, key searchPathKey) (map[string][]string, error) {
			if !key.Enabled || rr.Root == "" {
				return map[string][]string{}, nil
			}
			return a.hooks.searchPaths(fctx, a.runner, rr, hashesFromSignature(key.Hashes), key.RepoGen)
		},
	)
}

type searchHits struct {
	Commits []Commit
	HasMore bool
	Pending bool
	Err     string
}

// searchView is the real Search destination. Draft changes are debounced by
// 250 ms; the executed query is the only input that starts all-history git.
func searchView(a *app, meta *ui.Async[Meta]) {
	st := a.search
	seen := false
	ui.Watch(func() SearchQuery { return st.draft() }, func(q, _ SearchQuery) {
		a.searchDraftChanged(q, !seen)
		seen = true
	})
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.Shrink(1), s.Padding(12), s.Gap(8)).Children(func() {
		ui.Text("Search").Style(s.FontSize(18), s.FontWeight(s.Bold), s.TextColor(t.Text))
		searchControls(a, st)
		ui.Show(func() bool { return st.executed.Get().AllHistory }, func() {
			searchAllPane(a)
		}, func() {
			searchLoadedPane(a, meta)
		})
	})
}

func searchControls(a *app, st *searchViewState) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			field := ant.SelectOf(st.field, []ant.SelectItem[string]{
				{Label: "消息 / 描述", Value: "message"},
				{Label: "作者", Value: "author"},
				{Label: "提交哈希", Value: "hash"},
				{Label: "路径", Value: "path"},
			}, ant.AriaLabel("搜索字段"))
			field.Style(s.Width(150))
			input := ui.TextInput(st.text)
			input.Label("搜索内容")
			input.Placeholder("输入提交消息、作者、哈希或路径")
			input.Style(s.Width(s.Fill))
			input.AutoFocus()
			input.OnSubmit(func() { a.searchNow() })
			focusSearchInput = func(a *app) bool {
				if input.Valid() {
					input.Focus()
					return true
				}
				return false
			}
			ant.Button("搜索", ant.Primary(), ant.OnClick(func() { a.searchNow() }))
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
			ant.Checkbox(st.allHistory, "搜索全部历史")
			ui.Text(func() string {
				if st.allHistory.Get() {
					return "范围：全部历史（git log --all，每批 400 条）"
				}
				return "范围：当前 History 已加载的提交"
			}).Style(s.FontSize(12), s.TextColor(t.TextMuted))
			ui.Show(func() bool {
				return st.allHistory.Get() &&
					(strings.TrimSpace(st.text.Get()) != "" ||
						strings.TrimSpace(st.executed.Get().Text) != "")
			}, func() {
				ant.Button("取消搜索", ant.OnClick(func() { a.cancelSearch() }))
			})
		})
		ui.Text("输入后 250 ms 自动搜索；首个字符与“搜索”会立即执行，切换字段/范围后同样去抖。").
			Style(s.FontSize(12), s.TextColor(t.TextMuted))
		ui.Show(func() bool { return st.field.Get() == "path" }, func() {
			ui.Text("路径：已加载范围按路径片段包含匹配（大小写不敏感）；全部历史按 Git 字面路径匹配（大小写不敏感）。").
				Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
		})
		ui.Show(func() bool { return st.text.Get() != "" && st.draft() != st.executed.Get() }, func() {
			ui.Text("搜索内容已修改，等待查询应用…").Style(s.FontSize(12), s.TextColor(t.Warning))
		})
	})
}

func searchSkeleton(label string) {
	ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(8, 12)).Children(func() {
		ant.Spinner()
		ui.Text(label).Style(s.FontSize(12), s.TextColor(ui.Untrack(ui.Current().Theme).TextMuted))
	})
}

func searchErrorView(a *app, err error, reset func()) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(s.Width(s.Fill), s.Padding(24), s.Gap(8)).Children(func() {
		ui.Text("搜索失败").Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(t.Text))
		ui.Text(readableError(err)).Style(s.FontSize(12), s.TextColor(t.TextMuted))
		ant.Button("重试", ant.Primary(), ant.OnClick(func() {
			if reset != nil {
				reset()
			} else {
				a.refreshNow()
			}
		}))
	})
}

func searchAllPane(a *app) {
	res := a.newSearchAllAsync()
	ui.Errored(func(err error, reset func()) { searchErrorView(a, err, reset) }, func() {
		ui.Loading(func() { searchSkeleton("正在搜索全部历史…") }, func() {
			ui.Show(func() bool { return ui.IsPending(func() { _ = res.Get() }) }, func() {
				searchSkeleton("正在更新搜索结果…")
			})
			hits := ui.NewMemoFunc(func() searchHits {
				q := a.search.executed.Get()
				r := res.Get()
				pending := ui.IsPending(func() { _ = res.Get() })
				if strings.TrimSpace(q.Text) == "" || !q.AllHistory ||
					r.Query != q || r.RepoGen != a.repoGen.Get() {
					return searchHits{Pending: pending}
				}
				return searchHits{Commits: r.Commits, HasMore: r.HasMore, Pending: pending}
			}, func(a, b searchHits) bool { return reflect.DeepEqual(a, b) })
			searchResultLayout(a, hits, func() {
				a.search.limit.Set(a.search.limit.Peek() + searchPageSize)
			})
		})
	})
}

func searchLoadedPane(a *app, meta *ui.Async[Meta]) {
	log := a.newLogAsync(meta)
	paths := a.newSearchPathsAsync(log)
	ui.Errored(func(err error, reset func()) { searchErrorView(a, err, reset) }, func() {
		ui.Loading(historySkeleton, func() {
			hits := ui.NewMemoFunc(func() searchHits {
				q := a.search.executed.Get()
				if q.AllHistory || strings.TrimSpace(q.Text) == "" {
					return searchHits{}
				}
				pending := ui.IsPending(func() {
					_ = log.Get()
					_ = paths.Get()
				})
				if err := searchQueryValidation(q); err != nil {
					return searchHits{Pending: pending, Err: err.Error()}
				}
				rows := log.Get().Commits
				if q.Field == SearchPath {
					rows = attachCommitPaths(rows, paths.Get())
				}
				return searchHits{Commits: searchCommits(rows, q), Pending: pending}
			}, func(a, b searchHits) bool { return reflect.DeepEqual(a, b) })
			ui.Show(func() bool {
				return ui.IsPending(func() {
					_ = log.Get()
					_ = paths.Get()
				})
			}, func() { searchSkeleton("正在更新搜索结果…") })
			searchResultLayout(a, hits, nil)
		})
	})
}

func searchRowsFromCommits(commits []Commit) []CommitRow {
	rows := make([]CommitRow, len(commits))
	for i, c := range commits {
		rows[i] = CommitRow{Commit: c, IsMerge: len(c.Parents) > 1}
	}
	return rows
}

type searchSelectionPlan struct {
	Selected, Next string
}

func searchResultLayout(a *app, hits *ui.Memo[searchHits], loadMore func()) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Watch(func() searchSelectionPlan {
		list := hits.Get().Commits
		sel := a.search.selected.Get()
		for _, c := range list {
			if c.Hash == sel {
				return searchSelectionPlan{Selected: sel, Next: sel}
			}
		}
		next := ""
		if len(list) > 0 {
			next = list[0].Hash
		}
		return searchSelectionPlan{Selected: sel, Next: next}
	}, func(cur, _ searchSelectionPlan) {
		if cur.Next != cur.Selected {
			a.search.selected.Set(cur.Next)
			a.selectedDetFile.Set("")
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.Shrink(1)).Children(func() {
		ui.SplitVerticalPercent(ui.NewSignal[float32](45), func() {
			searchResultList(a, hits, loadMore, t)
		}, func() {
			searchDetailPane(a, func() []Commit { return hits.Get().Commits })
		}).Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1))
	})
}

func searchResultList(a *app, hits *ui.Memo[searchHits], loadMore func(), t *ui.Theme) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(8), s.Gap(4)).Children(func() {
		ui.Text(func() string {
			q := a.search.executed.Get()
			h := hits.Get()
			if strings.TrimSpace(q.Text) == "" {
				return "输入搜索内容开始查找"
			}
			if h.Err != "" {
				return h.Err
			}
			if h.Pending && len(h.Commits) == 0 {
				return "正在更新搜索结果…"
			}
			if len(h.Commits) == 0 {
				return "没有匹配的提交"
			}
			if loadMore != nil {
				if h.HasMore {
					return fmt.Sprintf("已加载 %d 条，继续向下滚动或点击“加载更多”", len(h.Commits))
				}
				return fmt.Sprintf("已加载全部 %d 条", len(h.Commits))
			}
			return fmt.Sprintf("命中 %d 条", len(h.Commits))
		}).Style(s.FontSize(12), s.TextColor(t.TextMuted))
		ui.Show(func() bool {
			q := a.search.executed.Get()
			h := hits.Get()
			return strings.TrimSpace(q.Text) != "" && len(h.Commits) == 0 && h.Err == "" && !h.Pending
		}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
				ant.Empty(ant.EmptyDescription("没有匹配的提交"))
				ant.Button("清除搜索", ant.OnClick(func() { a.search.text.Set("") }))
			})
		})
		ui.Show(func() bool { return len(hits.Get().Commits) > 0 }, func() {
			list := ui.List(func() []Commit { return hits.Get().Commits },
				func(c Commit) string { return c.Hash }, func(c Commit, _ ui.ListRow) {
					searchCommitRow(a, c)
				})
			list.Select(a.search.selected)
			list.RowHeight(34)
			list.Label("搜索结果")
			list.SelectionColor(t.SurfacePressed).SelectionTextColor(t.Text)
			list.RowStyle(s.Of(s.Direction(s.Horizontal), s.Padding(0, 10), s.Hover(s.Background(t.SurfaceHover))))
			list.Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1))
			if loadMore != nil {
				list.NearEnd(50).EndReached(func(int) {
					if hits.Peek().HasMore {
						loadMore()
					}
				})
			}
		})
		ui.Show(func() bool { return loadMore != nil && hits.Get().HasMore }, func() {
			ant.Button("加载更多", ant.OnClick(func() { loadMore() }))
		})
	})
}

func searchCommitRow(a *app, c Commit) {
	t := ui.Untrack(ui.Current().Theme)
	row := ui.Row().Style(s.Width(s.Fill), s.Height(34), s.Align(s.Center), s.Gap(8))
	row.OnClick(func() {
		a.search.selected.Set(c.Hash)
		a.selectedDetFile.Set("")
	})
	row.Children(func() {
		ui.Text(shortHashLabel(c.Hash)).Style(s.Font("monospace"), s.FontSize(12),
			s.TextColor(t.TextMuted), s.Shrink(0), s.Width(70))
		ui.Text(c.Subject).Style(s.FontSize(13), s.TextColor(t.Text), s.Grow(1), s.SingleLine(true)).
			Tooltip(c.Subject)
		ui.Text(c.AuthorName).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Shrink(0), s.Width(110), s.SingleLine(true)).
			Tooltip(c.AuthorName + " <" + c.AuthorEmail + ">")
	})
}

func searchDetailPane(a *app, matches func() []Commit) {
	ui.DynamicOn(func() string { return a.search.selected.Get() }, func(hash string) {
		if hash == "" {
			diffPane(a, DiffRequest{}, 0)
			return
		}
		var commit Commit
		ok := false
		for _, c := range matches() {
			if c.Hash == hash {
				commit, ok = c, true
				break
			}
		}
		if !ok {
			diffPane(a, DiffRequest{}, 0)
			return
		}
		row := CommitRow{Commit: commit, IsMerge: len(commit.Parents) > 1}
		detail := a.newCommitDetailAsync(commit)
		ui.Errored(func(err error, reset func()) { historyDetailError(a, err, reset) }, func() {
			ui.Loading(func() {
				ant.Skeleton(ant.SkeletonRows(8), ant.SkeletonTitle(false))
			}, func() {
				historyDetailLoaded(a, row, detail, func(parent string) bool {
					for _, c := range matches() {
						if c.Hash == parent {
							a.search.selected.Set(parent)
							a.selectedDetFile.Set("")
							return true
						}
					}
					return false
				})
			})
		})
	})
}
