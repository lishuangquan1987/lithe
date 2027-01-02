package main

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

const logFormat = "%H%x00%h%x00%P%x00%an%x00%ae%x00%aI%x00%cn%x00%ce%x00%cI%x00%D%x00%s%x00%b"

const commitSignatureFormat = "%G?%x00%GS%x00%GF"

func parseCommitSignature(data []byte) (CommitSignature, error) {
	fields := bytes.Split(data, []byte{0})
	if n := len(fields); n > 0 && len(fields[n-1]) == 0 {
		fields = fields[:n-1]
	}
	if len(fields) != 3 {
		return CommitSignature{}, fmt.Errorf("signature: got %d of 3 fields", len(fields))
	}
	if len(fields[0]) != 1 {
		return CommitSignature{}, fmt.Errorf("signature: status %q is not one byte", fields[0])
	}
	sig := CommitSignature{
		Signer:      strings.TrimSpace(string(fields[1])),
		Fingerprint: strings.TrimSpace(string(fields[2])),
	}
	switch fields[0][0] {
	case 'N':
		sig.Status = SignatureNone
	case 'G':
		sig.Status = SignatureGood
	case 'B':
		sig.Status = SignatureBad
	case 'U':
		sig.Status = SignatureUntrusted
	case 'E':
		sig.Status = SignatureCheckFailed
	case 'X':
		sig.Status = SignatureExpired
	case 'Y':
		sig.Status = SignatureKeyExpired
	case 'R':
		sig.Status = SignatureRevoked
	default:
		sig.Status = SignatureUnknown
	}
	return sig, nil
}

// commitHasSignatureHeader checks only the header paragraph of a raw commit
// object. Git returns %G?=N for an SSH-signed commit when no
// allowedSignersFile is configured, so presence of the header must be checked
// separately before treating N as an unsigned commit.
func commitHasSignatureHeader(data []byte) (bool, error) {
	for len(data) > 0 {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			break
		}
		line := bytes.TrimSuffix(data[:i], []byte{'\r'})
		if len(line) == 0 {
			return false, nil
		}
		if bytes.HasPrefix(line, []byte("gpgsig ")) || bytes.HasPrefix(line, []byte("gpgsig-sha256 ")) {
			return true, nil
		}
		data = data[i+1:]
	}
	return false, fmt.Errorf("signature: commit header is not terminated")
}

func readCommitSignature(ctx context.Context, g *gitRunner, rr RepoInfo, hash string) (CommitSignature, error) {
	probe, err := g.run(ctx, gitRequest{
		Dir:         rr.Root,
		Op:          "commit-signature",
		Kind:        kindRead,
		Args:        []string{"cat-file", "commit", hash},
		OutputLimit: 1 << 20,
	})
	if err != nil {
		return CommitSignature{}, err
	}
	hasSignature, err := commitHasSignatureHeader(probe.Data)
	if err != nil {
		return CommitSignature{}, err
	}
	if !hasSignature {
		return CommitSignature{Status: SignatureNone}, nil
	}
	data, err := g.read(ctx, rr.Root, "commit-signature", maxStructuredOut,
		"log", "-1", "--no-patch", "--no-show-signature", "--no-decorate", "-z",
		"--format="+commitSignatureFormat, hash, "--")
	if err != nil {
		return CommitSignature{}, err
	}
	sig, err := parseCommitSignature(data)
	if err != nil {
		return CommitSignature{}, err
	}
	if sig.Status == SignatureNone {
		sig.Status = SignatureUnverified
	}
	return sig, nil
}

func parseLog(data []byte) ([]Commit, error) {
	fields := bytes.Split(data, []byte{0})
	if n := len(fields); n > 0 && len(fields[n-1]) == 0 {
		fields = fields[:n-1]
	}
	if len(fields)%12 != 0 {
		record := len(fields)/12 + 1
		return nil, fmt.Errorf("log: record %d is incomplete: got %d of 12 fields", record, len(fields)%12)
	}
	commits := make([]Commit, 0, len(fields)/12)
	for i := 0; i < len(fields); i += 12 {
		record := i/12 + 1
		f := fields[i : i+12]
		authorTime, err := time.Parse(time.RFC3339, string(f[5]))
		if err != nil {
			return nil, fmt.Errorf("log: record %d: author time: %w", record, err)
		}
		commitTime, err := time.Parse(time.RFC3339, string(f[8]))
		if err != nil {
			return nil, fmt.Errorf("log: record %d: commit time: %w", record, err)
		}
		commits = append(commits, Commit{
			Hash:           string(f[0]),
			ShortHash:      string(f[1]),
			Parents:        strings.Fields(string(f[2])),
			AuthorName:     string(f[3]),
			AuthorEmail:    string(f[4]),
			AuthorTime:     authorTime,
			CommitterName:  string(f[6]),
			CommitterEmail: string(f[7]),
			CommitTime:     commitTime,
			Decorations:    parseDecorations(string(f[9])),
			Subject:        string(f[10]),
			Body:           string(f[11]),
		})
	}
	return commits, nil
}

// parseDecorations parses git's %D field produced with --decorate=full.
// Output order follows git's decoration order.
func parseDecorations(field string) []Decoration {
	if strings.TrimSpace(field) == "" {
		return nil
	}
	var out []Decoration
	for _, raw := range strings.Split(field, ", ") {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		if item == "HEAD" {
			out = append(out, Decoration{Kind: DecHead, Name: "HEAD"})
			continue
		}
		if rest, ok := strings.CutPrefix(item, "tag: "); ok {
			name := strings.TrimSpace(rest)
			name = strings.TrimPrefix(name, "refs/tags/")
			if name != "" {
				out = append(out, Decoration{Kind: DecTag, Name: name})
			}
			continue
		}
		if left, right, ok := strings.Cut(item, " -> "); ok {
			if left != "HEAD" {
				// Remote symbolic refs such as refs/remotes/origin/HEAD are
				// not branch tips and do not get a badge.
				continue
			}
			right = strings.TrimSpace(right)
			out = append(out, Decoration{Kind: DecHead, Name: "HEAD", Target: displayRefName(right), Current: true})
			out = append(out, refDecoration(right, true)...)
			continue
		}
		out = append(out, refDecoration(item, false)...)
	}
	return out
}

func refDecoration(ref string, current bool) []Decoration {
	switch {
	case strings.HasPrefix(ref, "refs/heads/"):
		return []Decoration{{Kind: DecLocalBranch, Name: strings.TrimPrefix(ref, "refs/heads/"), Current: current}}
	case strings.HasPrefix(ref, "refs/remotes/"):
		if strings.HasSuffix(ref, "/HEAD") {
			return nil
		}
		return []Decoration{{Kind: DecRemoteBranch, Name: strings.TrimPrefix(ref, "refs/remotes/")}}
	case strings.HasPrefix(ref, "refs/tags/"):
		return []Decoration{{Kind: DecTag, Name: strings.TrimPrefix(ref, "refs/tags/")}}
	case current && !strings.HasPrefix(ref, "refs/"):
		return []Decoration{{Kind: DecLocalBranch, Name: ref, Current: true}}
	default:
		return []Decoration{{Kind: DecOther, Name: ref}}
	}
}

func displayRefName(ref string) string {
	for _, prefix := range []string{"refs/heads/", "refs/remotes/", "refs/tags/"} {
		if strings.HasPrefix(ref, prefix) {
			return strings.TrimPrefix(ref, prefix)
		}
	}
	return ref
}

func buildHistoryArgs(q HistoryQuery, limit int) ([]string, error) {
	if limit <= 0 || limit%400 != 0 {
		return nil, fmt.Errorf("buildHistoryArgs: limit %d must be a positive multiple of 400", limit)
	}
	var order string
	switch q.Order {
	case HistoryDateOrder:
		order = "--date-order"
	case HistoryAncestorOrder:
		order = "--topo-order"
	default:
		return nil, fmt.Errorf("buildHistoryArgs: invalid order %d", q.Order)
	}
	args := []string{"log", order, "-n", strconv.Itoa(limit), "--decorate=full", "--no-show-signature", "-z", "--format=" + logFormat}
	switch q.Scope {
	case HistoryAllBranches:
		if q.Ref != "" {
			return nil, fmt.Errorf("buildHistoryArgs: all-branches query has ref %q", q.Ref)
		}
		args = append(args, "--branches", "--tags")
		if q.ShowRemote {
			args = append(args, "--remotes")
		}
	case HistoryCurrentBranch, HistoryRef:
		ref := q.Ref
		if q.Scope == HistoryCurrentBranch && ref == "" {
			ref = "HEAD"
		}
		if ref == "" || strings.HasPrefix(ref, "-") {
			return nil, fmt.Errorf("buildHistoryArgs: invalid ref %q", ref)
		}
		args = append(args, ref)
	default:
		return nil, fmt.Errorf("buildHistoryArgs: invalid scope %d", q.Scope)
	}
	return append(args, "--"), nil
}

func loadHistory(ctx context.Context, g *gitRunner, rr RepoInfo,
	q HistoryQuery, limit, repoGen int) (LogModel, error) {
	args, err := buildHistoryArgs(q, limit)
	if err != nil {
		return LogModel{}, err
	}
	data, err := g.read(ctx, rr.Root, "log", maxStructuredOut, args...)
	if err != nil {
		return LogModel{}, err
	}
	commits, err := parseLog(data)
	if err != nil {
		return LogModel{}, err
	}
	rows, maxLanes := layoutGraph(commits)
	return LogModel{
		RepoGen:  repoGen,
		Ref:      q.Ref,
		Query:    q,
		Limit:    limit,
		Commits:  rows,
		HasMore:  len(commits) == limit,
		MaxLanes: maxLanes,
	}, nil
}

func loadLog(ctx context.Context, g *gitRunner, rr RepoInfo, ref string, limit, repoGen int) (LogModel, error) {
	return loadHistory(ctx, g, rr, HistoryQuery{Scope: HistoryRef, Ref: ref}, limit, repoGen)
}

func filterHistoryByAuthor(rows []CommitRow, author string) []CommitRow {
	q := strings.ToLower(strings.TrimSpace(author))
	if q == "" {
		return rows
	}
	out := make([]CommitRow, 0, len(rows))
	for _, r := range rows {
		if strings.Contains(strings.ToLower(r.AuthorName), q) ||
			strings.Contains(strings.ToLower(r.AuthorEmail), q) {
			out = append(out, r)
		}
	}
	return out
}

// parseNameStatus reads a NUL field stream of status/path pairs. Rename and
// copy records carry the old path first and the new path second.
func parseNameStatus(data []byte) ([]FileChange, error) {
	if len(data) == 0 {
		return nil, nil
	}
	fields := bytes.Split(data, []byte{0})
	if n := len(fields); n > 0 && len(fields[n-1]) == 0 {
		fields = fields[:n-1]
	}
	var files []FileChange
	for i := 0; i < len(fields); {
		statusField := fields[i]
		i++
		if len(statusField) == 0 {
			return nil, fmt.Errorf("name-status: record %d has an empty status", len(files)+1)
		}
		status := statusField[0]
		if !strings.ContainsRune("AMDRCT", rune(status)) {
			return nil, fmt.Errorf("name-status: record %d has unknown status %q", len(files)+1, statusField)
		}
		if i >= len(fields) || len(fields[i]) == 0 {
			return nil, fmt.Errorf("name-status: record %d (%c) has no path", len(files)+1, status)
		}
		oldOrOnly := string(fields[i])
		i++
		change := FileChange{Status: ChangeStatus(status), Path: oldOrOnly}
		if status == 'R' || status == 'C' {
			if i >= len(fields) || len(fields[i]) == 0 {
				return nil, fmt.Errorf("name-status: record %d (%c) has no new path", len(files)+1, status)
			}
			change.OrigPath = oldOrOnly
			change.Path = string(fields[i])
			i++
		}
		files = append(files, change)
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

func loadCommitDetail(ctx context.Context, g *gitRunner, rr RepoInfo, commit Commit) (CommitDetail, error) {
	var args []string
	if len(commit.Parents) > 0 {
		args = []string{"diff", "--no-ext-diff", "--no-textconv", "--name-status", "-z", "-M",
			commit.Parents[0], commit.Hash, "--"}
	} else {
		args = []string{"diff-tree", "--no-ext-diff", "--no-textconv", "--root", "--no-commit-id",
			"-r", "-z", "--name-status", "-M", commit.Hash}
	}
	data, err := g.read(ctx, rr.Root, "diff", maxStructuredOut, args...)
	if err != nil {
		return CommitDetail{}, err
	}
	files, err := parseNameStatus(data)
	if err != nil {
		return CommitDetail{}, err
	}
	sig, err := readCommitSignature(ctx, g, rr, commit.Hash)
	if err != nil {
		return CommitDetail{}, err
	}
	return CommitDetail{Hash: commit.Hash, Files: files, IsMerge: len(commit.Parents) > 1, Signature: sig}, nil
}
