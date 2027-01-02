package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const refsFormat = "%(refname)%1f%(objectname:short)%1f%(upstream:short)%1f%(upstream:track)%1f%(HEAD)%1f%(committerdate:unix)"
const stashesFormat = "%H%x1f%gd%x1f%ci%x1f%gs"

func parseRefs(data []byte) ([]Ref, error) {
	text := strings.TrimSuffix(string(data), "\n")
	if text == "" {
		return nil, nil
	}
	var locals, remotes, tags []Ref
	for i, line := range strings.Split(text, "\n") {
		parts := strings.Split(line, "\x1f")
		if len(parts) != 6 {
			return nil, fmt.Errorf("refs: record %d has %d fields, want 6", i+1, len(parts))
		}
		refname, shortOID := parts[0], parts[1]
		if shortOID == "" {
			return nil, fmt.Errorf("refs: record %d is missing its object name", i+1)
		}
		head := strings.TrimSpace(parts[4])
		if head != "" && head != "*" {
			return nil, fmt.Errorf("refs: record %d: invalid HEAD marker %q", i+1, parts[4])
		}
		var ref Ref
		ref.ShortOID = shortOID
		switch {
		case strings.HasPrefix(refname, "refs/heads/"):
			ref.Kind = RefLocalBranch
			ref.Name = strings.TrimPrefix(refname, "refs/heads/")
			ref.Upstream = parts[2]
			if parts[3] != "" {
				var err error
				ref.Ahead, ref.Behind, err = parseUpstreamTrack(parts[3])
				if err != nil {
					return nil, fmt.Errorf("refs: record %d (%s): %w", i+1, refname, err)
				}
			}
			ref.Current = head == "*"
		case strings.HasPrefix(refname, "refs/remotes/"):
			if strings.HasSuffix(refname, "/HEAD") {
				continue
			}
			ref.Kind = RefRemoteBranch
			ref.Name = strings.TrimPrefix(refname, "refs/remotes/")
		case strings.HasPrefix(refname, "refs/tags/"):
			ref.Kind = RefTag
			ref.Name = strings.TrimPrefix(refname, "refs/tags/")
		default:
			return nil, fmt.Errorf("refs: record %d: unsupported ref name %q", i+1, refname)
		}
		if parts[5] != "" {
			sec, err := strconv.ParseInt(parts[5], 10, 64)
			if err != nil || sec < 0 {
				return nil, fmt.Errorf("refs: record %d: invalid committerdate %q", i+1, parts[5])
			}
			ref.CommitterDate = time.Unix(sec, 0).In(time.Local)
		} else if ref.Kind != RefTag {
			// Annotated tags do not expose committerdate through the fixed
			// format; branches and remotes always do.
			return nil, fmt.Errorf("refs: record %d is missing its committerdate", i+1)
		}
		ref.FullName = refname
		switch ref.Kind {
		case RefLocalBranch:
			locals = append(locals, ref)
		case RefRemoteBranch:
			remotes = append(remotes, ref)
		case RefTag:
			tags = append(tags, ref)
		}
	}
	sort.SliceStable(locals, func(i, j int) bool {
		if locals[i].Current != locals[j].Current {
			return locals[i].Current
		}
		return locals[i].Name < locals[j].Name
	})
	sort.SliceStable(remotes, func(i, j int) bool { return remotes[i].Name < remotes[j].Name })
	sort.SliceStable(tags, func(i, j int) bool { return tags[i].Name < tags[j].Name })
	refs := append(locals, remotes...)
	refs = append(refs, tags...)
	return refs, nil
}

func parseUpstreamTrack(track string) (ahead, behind int, err error) {
	track = strings.TrimSpace(track)
	if track == "" || track == "[gone]" {
		return 0, 0, nil
	}
	if len(track) < 3 || track[0] != '[' || track[len(track)-1] != ']' {
		return 0, 0, fmt.Errorf("invalid upstream track %q", track)
	}
	parts := strings.Split(track[1:len(track)-1], ", ")
	for _, part := range parts {
		fields := strings.Fields(part)
		if len(fields) != 2 {
			return 0, 0, fmt.Errorf("invalid upstream track %q", track)
		}
		n, convErr := strconv.Atoi(fields[1])
		if convErr != nil || n < 0 {
			return 0, 0, fmt.Errorf("invalid upstream track %q", track)
		}
		switch fields[0] {
		case "ahead":
			ahead = n
		case "behind":
			behind = n
		default:
			return 0, 0, fmt.Errorf("invalid upstream track %q", track)
		}
	}
	return ahead, behind, nil
}

func parseStashes(data []byte, loc *time.Location) ([]Stash, error) {
	if loc == nil {
		loc = time.Local
	}
	fields := bytes.Split(data, []byte{0})
	if n := len(fields); n > 0 && len(fields[n-1]) == 0 {
		fields = fields[:n-1]
	}
	if len(fields) == 0 {
		return nil, nil
	}
	var stashes []Stash
	for i, rec := range fields {
		parts := bytes.SplitN(rec, []byte{0x1f}, 4)
		if len(parts) != 4 {
			return nil, fmt.Errorf("stash: record %d has %d fields, want 4", i+1, len(parts))
		}
		hash, selector, date, message := string(parts[0]), string(parts[1]), string(parts[2]), string(parts[3])
		if hash == "" || selector == "" || date == "" {
			return nil, fmt.Errorf("stash: record %d is missing hash, selector, or date", i+1)
		}
		index, err := parseStashSelector(selector)
		if err != nil {
			return nil, fmt.Errorf("stash: record %d: %w", i+1, err)
		}
		t, err := time.Parse("2006-01-02 15:04:05 -0700", date)
		if err != nil {
			return nil, fmt.Errorf("stash: record %d: invalid date %q: %w", i+1, date, err)
		}
		stashes = append(stashes, Stash{
			Index:    index,
			Selector: selector,
			Hash:     hash,
			Message:  stripStashMessage(message),
			Time:     t.In(loc),
		})
	}
	sort.SliceStable(stashes, func(i, j int) bool { return stashes[i].Index < stashes[j].Index })
	return stashes, nil
}

func parseStashSelector(selector string) (int, error) {
	if !strings.HasPrefix(selector, "stash@{") || !strings.HasSuffix(selector, "}") {
		return 0, fmt.Errorf("invalid stash selector %q", selector)
	}
	index, err := strconv.Atoi(selector[len("stash@{") : len(selector)-1])
	if err != nil || index < 0 {
		return 0, fmt.Errorf("invalid stash selector %q", selector)
	}
	return index, nil
}

// stripStashMessage removes git's reflog subject wrapper. Git writes
// "WIP on <branch>: <hash> <subject>" for its default stash message and
// "On <branch>: <message>" when a message is supplied with -m.
func stripStashMessage(message string) string {
	if rest, ok := strings.CutPrefix(message, "WIP on "); ok {
		if i := strings.Index(rest, ": "); i >= 0 {
			after := rest[i+2:]
			for _, n := range []int{7, 40, 64} {
				if len(after) > n && after[n] == ' ' && isHex(after[:n]) {
					return after[n+1:]
				}
			}
		}
		return message
	}
	if rest, ok := strings.CutPrefix(message, "On "); ok {
		if i := strings.Index(rest, ": "); i >= 0 {
			return rest[i+2:]
		}
	}
	return message
}

func isHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
			continue
		}
		return false
	}
	return true
}

func readRefs(ctx context.Context, g *gitRunner, rr RepoInfo) ([]Ref, error) {
	data, err := g.read(ctx, rr.Root, "for-each-ref", maxStructuredOut,
		"for-each-ref", "--format="+refsFormat, "refs/heads", "refs/remotes", "refs/tags")
	if err != nil {
		return nil, err
	}
	return parseRefs(data)
}

func readStashes(ctx context.Context, g *gitRunner, rr RepoInfo) ([]Stash, error) {
	data, err := g.read(ctx, rr.Root, "stash list", maxStructuredOut,
		"stash", "list", "-z", "--format="+stashesFormat)
	if err != nil {
		return nil, err
	}
	return parseStashes(data, time.Local)
}

func loadMeta(ctx context.Context, g *gitRunner, rr RepoInfo) (Meta, error) {
	if rr.Root == "" {
		return Meta{}, fmt.Errorf("loadMeta: RepoInfo.Root is empty")
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var firstErr error
	var errOnce sync.Once
	fail := func(err error) {
		if err != nil {
			errOnce.Do(func() {
				firstErr = err
				cancel()
			})
		}
	}
	var snap statusSnapshot
	var refs []Ref
	var stashes []Stash
	var remoteOut []byte
	wg.Add(4)
	go func() {
		defer wg.Done()
		s, err := readStatus(runCtx, g, rr)
		if err != nil {
			fail(err)
			return
		}
		snap = s
	}()
	go func() {
		defer wg.Done()
		r, err := readRefs(runCtx, g, rr)
		if err != nil {
			fail(err)
			return
		}
		refs = r
	}()
	go func() {
		defer wg.Done()
		s, err := readStashes(runCtx, g, rr)
		if err != nil {
			fail(err)
			return
		}
		stashes = s
	}()
	go func() {
		defer wg.Done()
		out, err := g.read(runCtx, rr.Root, "remote", maxStructuredOut, "remote")
		if err != nil {
			fail(err)
			return
		}
		remoteOut = out
	}()
	wg.Wait()
	if firstErr != nil {
		return Meta{}, firstErr
	}
	branch := snap.Branch
	if branch.HasHead {
		branch.ShortOID = currentRefShortOID(branch, refs)
		if branch.ShortOID == "" {
			short, err := g.read(runCtx, rr.Root, "rev-parse", 1<<10, "rev-parse", "--short", "HEAD")
			if err != nil {
				return Meta{}, err
			}
			branch.ShortOID = strings.TrimSpace(string(short))
			if branch.ShortOID == "" {
				return Meta{}, fmt.Errorf("loadMeta: git rev-parse --short HEAD returned an empty object name")
			}
		}
	}
	ops, err := detectOps(rr.GitDir)
	if err != nil {
		return Meta{}, err
	}
	submodules, err := readSubmodules(runCtx, g, rr)
	if err != nil {
		return Meta{}, err
	}
	return Meta{
		Repo:       rr,
		Branch:     branch,
		Refs:       refs,
		Remotes:    parseRemotes(remoteOut),
		Stashes:    stashes,
		Submodules: submodules,
		Changes:    snap.Changes,
		Ops:        ops,
	}, nil
}

// currentRefShortOID reuses the abbreviated object name that for-each-ref
// already reported, but only when it is the Current local branch and still
// abbreviates the full OID from the same refresh's status.
func currentRefShortOID(branch BranchInfo, refs []Ref) string {
	if !branch.HasHead {
		return ""
	}
	for _, ref := range refs {
		if ref.Kind == RefLocalBranch && ref.Current &&
			strings.HasPrefix(strings.ToLower(branch.OID), strings.ToLower(ref.ShortOID)) {
			return ref.ShortOID
		}
	}
	return ""
}

func parseRemotes(data []byte) []string {
	text := strings.TrimSuffix(string(data), "\n")
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	remotes := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSuffix(line, "\r")
		if line != "" {
			remotes = append(remotes, line)
		}
	}
	sort.Strings(remotes)
	return remotes
}

func parseSubmodulePaths(data []byte) ([]string, error) {
	if len(data) == 0 {
		return nil, nil
	}
	if data[len(data)-1] != 0 {
		return nil, fmt.Errorf("submodule paths: missing trailing NUL")
	}
	var paths []string
	for _, record := range bytes.Split(data, []byte{0}) {
		if len(record) == 0 {
			continue
		}
		key, value, ok := bytes.Cut(record, []byte("\n"))
		name := string(key)
		if !strings.HasPrefix(name, "submodule.") || !strings.HasSuffix(name, ".path") {
			continue
		}
		if !ok || len(value) == 0 {
			return nil, fmt.Errorf("submodule paths: %s has no path", name)
		}
		paths = append(paths, string(value))
	}
	sort.Strings(paths)
	return paths, nil
}

func submodulePathFromStatus(rest string, knownPaths []string) (string, bool) {
	for _, path := range knownPaths {
		if rest == path {
			return path, true
		}
	}
	best := ""
	for _, path := range knownPaths {
		if len(path) > len(best) && strings.HasPrefix(rest, path+" (") && strings.HasSuffix(rest, ")") {
			best = path
		}
	}
	if best == "" {
		return "", false
	}
	return best, true
}

func parseSubmoduleStatus(data []byte, knownPaths []string) ([]Submodule, error) {
	text := strings.TrimSuffix(string(data), "\n")
	if text == "" {
		return nil, nil
	}
	lines := strings.Split(text, "\n")
	out := make([]Submodule, 0, len(lines))
	for i, line := range lines {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			return nil, fmt.Errorf("submodule status: line %d is empty", i+1)
		}
		var state SubmoduleState
		switch line[0] {
		case ' ':
			state = SubmoduleClean
		case '+':
			state = SubmoduleMismatch
		case '-':
			state = SubmoduleUninitialized
		case 'U':
			state = SubmoduleConflict
		default:
			return nil, fmt.Errorf("submodule status: line %d has unknown prefix %q", i+1, line[:1])
		}
		commit, rest, ok := strings.Cut(line[1:], " ")
		if !ok || (len(commit) != 40 && len(commit) != 64) || !isHex(commit) {
			return nil, fmt.Errorf("submodule status: line %d has invalid commit %q", i+1, commit)
		}
		path, ok := submodulePathFromStatus(rest, knownPaths)
		if !ok {
			return nil, fmt.Errorf("submodule status: line %d path %q is not in .gitmodules", i+1, rest)
		}
		out = append(out, Submodule{Path: path, Commit: commit, State: state})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func readSubmodules(ctx context.Context, g *gitRunner, rr RepoInfo) ([]Submodule, error) {
	if _, err := os.Stat(filepath.Join(rr.Root, ".gitmodules")); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("readSubmodules: %w", err)
	}
	pathData, err := g.read(ctx, rr.Root, "submodule paths", maxStructuredOut, "config", "-f", ".gitmodules", "--null", "--list")
	if err != nil {
		return nil, err
	}
	paths, err := parseSubmodulePaths(pathData)
	if err != nil {
		return nil, err
	}
	data, err := g.read(ctx, rr.Root, "submodule status", maxStructuredOut, "submodule", "status", "--")
	if err != nil {
		return nil, err
	}
	return parseSubmoduleStatus(data, paths)
}

var errAuthorIdentityUnconfigured = errors.New("author identity is not configured")

func readAuthorIdentity(ctx context.Context, g *gitRunner, rr RepoInfo) (AuthorIdentity, error) {
	if rr.Root == "" {
		return AuthorIdentity{}, fmt.Errorf("readAuthorIdentity: RepoInfo.Root is empty")
	}
	raw, err := g.read(ctx, rr.Root, "author-identity", 1<<12, "var", "GIT_AUTHOR_IDENT")
	if err != nil {
		if isAuthorIdentityUnconfigured(err) {
			return AuthorIdentity{}, errAuthorIdentityUnconfigured
		}
		return AuthorIdentity{}, err
	}
	identity, parseErr := parseAuthorIdentity(raw)
	if parseErr != nil {
		return AuthorIdentity{}, parseErr
	}
	return identity, nil
}

func isAuthorIdentityUnconfigured(err error) bool {
	var ge *GitError
	if !errors.As(err, &ge) || ge.Kind != ErrGit {
		return false
	}
	lower := strings.ToLower(ge.Stderr)
	return strings.Contains(lower, "author identity unknown") ||
		strings.Contains(lower, "empty ident name") ||
		strings.Contains(lower, "unable to auto-detect email address")
}

func parseAuthorIdentity(data []byte) (AuthorIdentity, error) {
	text := strings.TrimSpace(string(data))
	lt := strings.IndexByte(text, '<')
	gt := strings.IndexByte(text, '>')
	if lt <= 0 || gt <= lt+1 || strings.TrimSpace(text[lt+1:gt]) == "" {
		return AuthorIdentity{}, fmt.Errorf("parseAuthorIdentity: malformed identity %q", text)
	}
	name := strings.TrimSpace(text[:lt])
	if name == "" {
		return AuthorIdentity{}, fmt.Errorf("parseAuthorIdentity: empty name in %q", text)
	}
	return AuthorIdentity{Name: name, Email: strings.TrimSpace(text[lt+1 : gt])}, nil
}
