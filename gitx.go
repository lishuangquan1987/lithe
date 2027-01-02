package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type commandKind uint8

const (
	kindRead commandKind = iota
	kindLocalWrite
	kindNetwork
)

const (
	readTimeout       = 10 * time.Second
	localWriteTimeout = 300 * time.Second
	networkTimeout    = 120 * time.Second
	cloneTimeout      = 600 * time.Second
	maxDiagnostic     = 64 << 10
	maxStructuredOut  = 16 << 20
)

type gitRequest struct {
	Dir         string
	Op          string
	Kind        commandKind
	Args        []string
	Stdin       []byte
	OutputLimit int
	Timeout     time.Duration
	// NoLiteralPathspec clears GIT_LITERAL_PATHSPECS for the few requests that
	// supply their own pathspec rules: stash --include-untracked/--all/
	// --keep-index with no paths (Git rejects its internal pathspec in forced
	// literal mode) and Search's explicit :(literal,icase) path. User paths
	// normally stay in literal mode.
	NoLiteralPathspec bool
}

type gitOutput struct {
	Data      []byte
	Truncated bool
}

type gitRunner struct {
	exe      string
	sem      chan struct{}
	mu       sync.Mutex
	verOK    bool
	version  string
	verMajor int
	verMinor int
}

func newGitRunner() *gitRunner {
	return &gitRunner{
		exe: "git",
		sem: make(chan struct{}, 4),
	}
}

var gitCommonArgs = []string{
	"--no-pager",
	"-c", "core.quotepath=false",
	"-c", "color.ui=false",
	"-c", "core.fsmonitor=false",
}

func gitCommandArgs(args []string) []string {
	full := make([]string, 0, len(gitCommonArgs)+len(args))
	full = append(full, gitCommonArgs...)
	full = append(full, args...)
	return full
}

var managedGitEnv = map[string]bool{
	"GIT_TERMINAL_PROMPT":   true,
	"GIT_MERGE_AUTOEDIT":    true,
	"GIT_EDITOR":            true,
	"GIT_SEQUENCE_EDITOR":   true,
	"GIT_PAGER":             true,
	"LC_ALL":                true,
	"LANG":                  true,
	"GIT_LITERAL_PATHSPECS": true,
	"GIT_OPTIONAL_LOCKS":    true,
}

func gitEnv(kind commandKind) []string {
	return gitEnvMode(kind, false)
}

func gitEnvMode(kind commandKind, noLiteralPathspec bool) []string {
	env := make([]string, 0, len(os.Environ())+9)
	for _, entry := range os.Environ() {
		key := entry
		if i := strings.IndexByte(entry, '='); i >= 0 {
			key = entry[:i]
		}
		if managedGitEnv[strings.ToUpper(key)] ||
			(noLiteralPathspec && strings.EqualFold(key, "GIT_LITERAL_PATHSPECS")) {
			continue
		}
		env = append(env, entry)
	}
	env = append(env,
		"GIT_TERMINAL_PROMPT=0",
		"GIT_MERGE_AUTOEDIT=no",
		"GIT_EDITOR=true",
		"GIT_SEQUENCE_EDITOR=true",
		"GIT_PAGER=cat",
		"LC_ALL=C",
		"LANG=C",
	)
	if !noLiteralPathspec {
		env = append(env, "GIT_LITERAL_PATHSPECS=1")
	}
	if kind == kindRead {
		env = append(env, "GIT_OPTIONAL_LOCKS=0")
	}
	return env
}

type limitedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	remaining := b.limit - b.buf.Len()
	if remaining >= len(p) {
		_, _ = b.buf.Write(p)
		return len(p), nil
	}
	b.truncated = true
	if remaining > 0 {
		_, _ = b.buf.Write(p[:remaining])
	}
	return len(p), nil
}

func (g *gitRunner) run(ctx context.Context, req gitRequest) (gitOutput, error) {
	fullArgs := gitCommandArgs(req.Args)
	args := redactArgs(fullArgs)

	if ctxErr := ctx.Err(); ctxErr != nil {
		ge := classifyGitError(req.Op, "", -1, ctxErr)
		ge.Args = args
		return gitOutput{}, ge
	}
	select {
	case g.sem <- struct{}{}:
	case <-ctx.Done():
		ge := classifyGitError(req.Op, "", -1, ctx.Err())
		ge.Args = args
		return gitOutput{}, ge
	}
	defer func() { <-g.sem }()

	timeout := req.Timeout
	if timeout <= 0 {
		switch req.Kind {
		case kindLocalWrite:
			timeout = localWriteTimeout
		case kindNetwork:
			timeout = networkTimeout
		default:
			timeout = readTimeout
		}
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	limit := req.OutputLimit
	if limit <= 0 {
		limit = maxStructuredOut
	}
	stdout := &limitedBuffer{limit: limit}
	stderr := &limitedBuffer{limit: maxDiagnostic}

	cmd := exec.CommandContext(runCtx, g.exe, fullArgs...)
	cmd.Dir = req.Dir
	cmd.Env = gitEnvMode(req.Kind, req.NoLiteralPathspec)
	if req.Stdin != nil {
		cmd.Stdin = bytes.NewReader(req.Stdin)
	}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	hideGitWindow(cmd)

	runErr := cmd.Run()
	if runErr == nil {
		return gitOutput{Data: stdout.buf.Bytes(), Truncated: stdout.truncated}, nil
	}

	ctxErr := runCtx.Err()
	if ctxErr == nil {
		ctxErr = ctx.Err()
	}
	exitCode := -1
	var exitErr *exec.ExitError
	isExitErr := errors.As(runErr, &exitErr)
	if isExitErr {
		exitCode = exitErr.ExitCode()
	}
	stderrText := stderr.buf.String()
	if (errors.Is(runErr, exec.ErrNotFound) || errors.Is(runErr, os.ErrNotExist)) && ctxErr == nil {
		ge := &GitError{
			Kind:     ErrGitMissing,
			Op:       req.Op,
			Args:     args,
			ExitCode: -1,
			Stderr:   redactSecrets(runErr.Error()),
		}
		return gitOutput{}, ge
	}

	ge := classifyGitError(req.Op, stderrText, exitCode, ctxErr)
	ge.Args = args
	if ge.Kind == ErrTimeout {
		ge.Timeout = timeout
	}
	if ge.Kind == ErrGit && ctxErr == nil && stderrText == "" && !isExitErr {
		ge.Stderr = redactSecrets(runErr.Error())
	} else if isConflictGitOp(req.Op) && stdout.buf.Len() > 0 {
		// git merge reports conflict details on stdout, not stderr. Use it
		// only as diagnostics after classifying the raw stderr, so names
		// such as tls-config.txt or index.lock cannot trigger other rules.
		out := stdout.buf.Bytes()
		if ge.Kind == ErrGit && stdoutReportsConflict(out) {
			ge.Kind = ErrConflict
		}
		ge.Stderr = redactSecrets(boundedDiagnostic(stderr.buf.Bytes(), out,
			stderr.truncated || stdout.truncated))
	} else if stderr.truncated {
		ge.Stderr = redactSecrets(boundedDiagnostic(stderr.buf.Bytes(), nil, true))
	}
	return gitOutput{}, ge
}

func stdoutReportsConflict(stdout []byte) bool {
	for len(stdout) > 0 {
		line := stdout
		if i := bytes.IndexByte(stdout, '\n'); i >= 0 {
			line, stdout = stdout[:i], stdout[i+1:]
		} else {
			stdout = nil
		}
		lower := bytes.ToLower(bytes.TrimSpace(line))
		if bytes.HasPrefix(lower, []byte("conflict (")) ||
			bytes.Contains(lower, []byte("automatic merge failed; fix conflicts")) {
			return true
		}
	}
	return false
}

// boundedDiagnostic joins the streams Git used for a failed command and keeps
// the result, including the truncation notice, within maxDiagnostic.
func boundedDiagnostic(stderr, stdout []byte, truncated bool) string {
	const notice = "\n输出已截断（上限 64 KiB）"
	joined := len(stderr) + len(stdout)
	if len(stderr) > 0 && len(stdout) > 0 {
		joined++
	}
	if joined > maxDiagnostic {
		truncated = true
	}
	budget := maxDiagnostic
	if truncated {
		budget -= len(notice)
	}
	var b bytes.Buffer
	b.Grow(budget + len(notice))
	writePart := func(p []byte) {
		if len(p) == 0 {
			return
		}
		if b.Len() > 0 {
			if b.Len() >= budget {
				return
			}
			b.WriteByte('\n')
		}
		if room := budget - b.Len(); len(p) > room {
			p = p[:room]
		}
		b.Write(p)
	}
	writePart(stderr)
	writePart(stdout)
	if truncated {
		b.WriteString(notice)
	}
	return b.String()
}

func (g *gitRunner) read(ctx context.Context, dir, op string, limit int, args ...string) ([]byte, error) {
	out, err := g.run(ctx, gitRequest{
		Dir:         dir,
		Op:          op,
		Kind:        kindRead,
		Args:        args,
		OutputLimit: limit,
	})
	if err != nil {
		return nil, err
	}
	if out.Truncated {
		return nil, &GitError{
			Kind:     ErrGit,
			Op:       op,
			ExitCode: -1,
			Stderr:   "git 输出超过 16 MiB",
		}
	}
	return out.Data, nil
}

// readWithoutLiteralPathspec lets a read pass an explicit pathspec magic such
// as :(literal,icase). Git rejects that magic while GIT_LITERAL_PATHSPECS=1.
func (g *gitRunner) readWithoutLiteralPathspec(ctx context.Context, dir, op string, limit int, args ...string) ([]byte, error) {
	out, err := g.run(ctx, gitRequest{
		Dir:               dir,
		Op:                op,
		Kind:              kindRead,
		Args:              args,
		OutputLimit:       limit,
		NoLiteralPathspec: true,
	})
	if err != nil {
		return nil, err
	}
	if out.Truncated {
		return nil, &GitError{
			Kind:     ErrGit,
			Op:       op,
			ExitCode: -1,
			Stderr:   "git 输出超过 16 MiB",
		}
	}
	return out.Data, nil
}

func (g *gitRunner) readAllowTruncated(ctx context.Context, dir, op string, limit int, args ...string) (gitOutput, error) {
	return g.run(ctx, gitRequest{
		Dir:         dir,
		Op:          op,
		Kind:        kindRead,
		Args:        args,
		OutputLimit: limit,
	})
}

func (g *gitRunner) localWrite(ctx context.Context, dir, op string, stdin []byte, args ...string) error {
	_, err := g.run(ctx, gitRequest{
		Dir:   dir,
		Op:    op,
		Kind:  kindLocalWrite,
		Args:  args,
		Stdin: stdin,
	})
	return err
}

func (g *gitRunner) localWriteWithoutLiteralPathspec(ctx context.Context, dir, op string, stdin []byte, args ...string) error {
	_, err := g.run(ctx, gitRequest{
		Dir:               dir,
		Op:                op,
		Kind:              kindLocalWrite,
		Args:              args,
		Stdin:             stdin,
		NoLiteralPathspec: true,
	})
	return err
}

func (g *gitRunner) networkWrite(ctx context.Context, dir, op string, args ...string) error {
	_, err := g.run(ctx, gitRequest{
		Dir:  dir,
		Op:   op,
		Kind: kindNetwork,
		Args: args,
	})
	return err
}

func redactArgs(args []string) []string {
	out := make([]string, len(args))
	for i, arg := range args {
		out[i] = redactSecrets(arg)
	}
	return out
}

func classifyGitError(op, stderr string, exit int, ctxErr error) *GitError {
	ge := &GitError{
		Op:       op,
		ExitCode: exit,
		Stderr:   redactSecrets(stderr),
	}
	switch {
	case errors.Is(ctxErr, context.DeadlineExceeded):
		ge.Kind = ErrTimeout
		ge.ExitCode = -1
	case errors.Is(ctxErr, context.Canceled):
		ge.Kind = ErrCanceled
		ge.ExitCode = -1
	default:
		ge.Kind = classifyGitStderr(op, stderr)
	}
	if ge.Kind == ErrLocked {
		ge.LockPath = extractLockPath(stderr)
	}
	return ge
}

func classifyGitStderr(op, stderr string) ErrorKind {
	lower := strings.ToLower(stderr)
	if strings.Contains(lower, "detected dubious ownership") || strings.Contains(lower, "safe.directory") {
		return ErrUnsafeRepo
	}
	if isGitLockError(lower) {
		return ErrLocked
	}
	if containsAny(lower,
		"authentication failed",
		"could not read username",
		"terminal prompts disabled",
		"permission denied (publickey)",
		"host key verification failed",
		"access denied",
	) {
		return ErrAuth
	}
	if containsAny(lower,
		"could not resolve host",
		"connection timed out",
		"connection refused",
		"unable to access",
		"could not read from remote repository",
		"ssl",
		"tls",
		"the remote end hung up",
	) {
		return ErrNetwork
	}
	if containsAny(lower,
		"non-fast-forward",
		"fetch first",
		"updates were rejected",
		"failed to push some refs",
	) {
		return ErrNonFastForward
	}
	if containsAny(lower,
		"your local changes to the following files would be overwritten",
		"please commit your changes or stash them",
	) {
		return ErrDirtyOverwrite
	}
	if strings.Contains(lower, "not fully merged") {
		return ErrBranchUnmerged
	}
	if containsAny(lower,
		"nothing to commit",
		"nothing added to commit",
		"no changes added to commit",
		"empty commit message",
	) {
		return ErrNothingToDo
	}
	if isConflictGitOp(op) && strings.Contains(lower, "conflict") {
		return ErrConflict
	}
	return ErrGit
}

func containsAny(s string, patterns ...string) bool {
	for _, p := range patterns {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

func isGitLockError(lower string) bool {
	if strings.Contains(lower, "index.lock") || strings.Contains(lower, "another git process") {
		return true
	}
	return strings.Contains(lower, "unable to create") && strings.Contains(lower, ".lock")
}

var (
	lockPathCreatedRE = regexp.MustCompile(`(?i)unable to create\s+['"]([^'"]+\.lock)['"]`)
	lockPathSingleRE  = regexp.MustCompile(`'([^']+\.lock)'`)
	lockPathDoubleRE  = regexp.MustCompile(`"([^"]+\.lock)"`)
)

func extractLockPath(stderr string) string {
	for _, re := range []*regexp.Regexp{lockPathCreatedRE, lockPathSingleRE, lockPathDoubleRE} {
		if m := re.FindStringSubmatch(stderr); m != nil {
			return m[1]
		}
	}
	return ""
}

func isConflictGitOp(op string) bool {
	op = strings.ToLower(strings.TrimSpace(op))
	for _, name := range []string{"merge", "rebase", "cherry-pick", "revert", "pull", "stash-apply", "stash-pop", "gitflow-finish"} {
		if op == name || strings.HasPrefix(op, name+" ") ||
			strings.HasPrefix(op, name+"-") || strings.HasPrefix(op, name+"_") {
			return true
		}
	}
	return false
}

var (
	urlUserinfoRE = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)([^/\s@'"<>]+)@`)
	authHeaderRE  = regexp.MustCompile(`(?i)(authorization\s*:\s*)[^\r\n]*`)
	secretValueRE = regexp.MustCompile(`(?i)\b(password|token)\s*[=:]\s*("[^"]*"|'[^']*'|[^\s&;,'"]+)`)
)

func redactSecrets(s string) string {
	s = urlUserinfoRE.ReplaceAllString(s, "${1}***@")
	s = authHeaderRE.ReplaceAllString(s, "${1}***")
	s = secretValueRE.ReplaceAllStringFunc(s, func(match string) string {
		loc := secretValueRE.FindStringSubmatchIndex(match)
		if len(loc) < 6 {
			return match
		}
		return match[:loc[4]] + "***"
	})
	return s
}

var gitVersionRE = regexp.MustCompile(`^git version (\d+)\.(\d+)(?:[.\s]|$)`)

func parseGitVersion(text string) (major, minor int, ok bool, err error) {
	line := strings.TrimSpace(text)
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	m := gitVersionRE.FindStringSubmatch(line)
	if m == nil {
		return 0, 0, false, fmt.Errorf("无法解析 git 版本输出 %q", line)
	}
	major, err = strconv.Atoi(m[1])
	if err != nil {
		return 0, 0, false, err
	}
	minor, err = strconv.Atoi(m[2])
	if err != nil {
		return 0, 0, false, err
	}
	ok = major > 2 || (major == 2 && minor >= 30)
	return major, minor, ok, nil
}

func gitVersionLabel(text string) string {
	line := strings.TrimSpace(text)
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	return strings.TrimPrefix(line, "git version ")
}

func ensureGit(ctx context.Context, g *gitRunner) error {
	g.mu.Lock()
	okCached := g.verOK
	g.mu.Unlock()
	if okCached {
		return nil
	}

	raw, err := g.read(ctx, "", "version", 1024, "--version")
	if err != nil {
		return err
	}
	text := strings.TrimSpace(string(raw))
	major, minor, ok, parseErr := parseGitVersion(text)
	if parseErr != nil {
		ge := &GitError{
			Kind:     ErrGit,
			Op:       "version",
			Args:     redactArgs(gitCommandArgs([]string{"--version"})),
			ExitCode: -1,
			Stderr:   redactSecrets(parseErr.Error()),
		}
		return ge
	}
	if !ok {
		ge := &GitError{
			Kind:     ErrGitOld,
			Op:       "version",
			Args:     redactArgs(gitCommandArgs([]string{"--version"})),
			ExitCode: -1,
			Stderr:   redactSecrets(text),
			Version:  gitVersionLabel(text),
		}
		return ge
	}

	g.mu.Lock()
	g.verOK = true
	g.version = text
	g.verMajor = major
	g.verMinor = minor
	g.mu.Unlock()
	return nil
}

func (g *gitRunner) supportsStashStaged(ctx context.Context) (bool, error) {
	if err := ensureGit(ctx, g); err != nil {
		return false, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.verMajor > 2 || (g.verMajor == 2 && g.verMinor >= 35), nil
}
