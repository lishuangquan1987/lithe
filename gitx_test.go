package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestClassifyGitError(t *testing.T) {
	cases := []struct {
		name, op, stderr string
		ctxErr           error
		want             ErrorKind
	}{
		{"cancel", "fetch", "", context.Canceled, ErrCanceled},
		{"timeout", "log", "", context.DeadlineExceeded, ErrTimeout},
		{"safe dir", "status", "fatal: detected dubious ownership in repository", nil, ErrUnsafeRepo},
		{"lock", "add", "fatal: Unable to create '/x/.git/index.lock': File exists.", nil, ErrLocked},
		{"auth", "fetch", "fatal: could not read Username for 'https://example.com': terminal prompts disabled", nil, ErrAuth},
		{"network", "fetch", "fatal: unable to access 'https://example.com/a.git': Could not resolve host", nil, ErrNetwork},
		{"non-ff", "push", "! [rejected] main -> main (non-fast-forward)\nerror: failed to push some refs", nil, ErrNonFastForward},
		{"stale-lease", "push", "! [rejected] main -> main (stale info)\nerror: failed to push some refs to 'origin'", nil, ErrNonFastForward},
		{"dirty", "switch", "error: Your local changes to the following files would be overwritten by checkout", nil, ErrDirtyOverwrite},
		{"nothing", "commit", "nothing to commit, working tree clean", nil, ErrNothingToDo},
		{"conflict", "merge", "CONFLICT (content): Merge conflict in a.txt", nil, ErrConflict},
		{"unmerged", "branch -d", "error: The branch 'x' is not fully merged.", nil, ErrBranchUnmerged},
		{"fallback", "status", "fatal: something else", nil, ErrGit},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyGitError(tc.op, tc.stderr, 1, tc.ctxErr)
			if got.Kind != tc.want {
				t.Fatalf("kind=%v want=%v (%v)", got.Kind, tc.want, got)
			}
			if got.Op != tc.op {
				t.Fatalf("op = %q, want %q", got.Op, tc.op)
			}
			if tc.ctxErr != nil && got.ExitCode != -1 {
				t.Fatalf("exit = %d for context error, want -1", got.ExitCode)
			}
			if tc.name == "lock" && got.LockPath != "/x/.git/index.lock" {
				t.Fatalf("lock path = %q", got.LockPath)
			}
		})
	}

	if got := classifyGitError("status", "CONFLICT (content): Merge conflict in a.txt", 1, nil); got.Kind != ErrGit {
		t.Fatalf("conflict outside merge-ish ops = %v, want ErrGit", got.Kind)
	}
	if got := classifyGitError("pull", "CONFLICT (content): Merge conflict in a.txt", 1, nil); got.Kind != ErrConflict {
		t.Fatalf("pull conflict = %v, want ErrConflict", got.Kind)
	}
	if got := classifyGitError("status", "fatal: detected dubious ownership", 1, context.DeadlineExceeded); got.Kind != ErrTimeout {
		t.Fatalf("timeout must beat stderr classification: %v", got.Kind)
	}
	if got := classifyGitError("add", "fatal: UNABLE TO CREATE 'C:\\\\repo\\\\.git\\\\index.lock': File exists.", 1, nil); got.Kind != ErrLocked || got.LockPath != "C:\\\\repo\\\\.git\\\\index.lock" {
		t.Fatalf("case-insensitive lock classification: %+v", got)
	}
	if got := classifyGitError("commit", "Aborting commit due to empty commit message.", 1, nil); got.Kind != ErrNothingToDo {
		t.Fatalf("empty commit message = %v, want ErrNothingToDo", got.Kind)
	}
	if got := classifyGitError("commit", "nothing added to commit but untracked files present", 1, nil); got.Kind != ErrNothingToDo {
		t.Fatalf("nothing added to commit = %v, want ErrNothingToDo", got.Kind)
	}
}

func TestRedactDiagnostics(t *testing.T) {
	in := "fatal: unable to access 'https://alice:s3cret@example.com/repo.git'\nAuthorization: Basic ABC\npassword=hunter2\nTOKEN=tok\n"
	got := redactSecrets(in)
	for _, leak := range []string{"s3cret", "ABC", "hunter2", "tok"} {
		if strings.Contains(got, leak) {
			t.Fatalf("leaked %q in %q", leak, got)
		}
	}
	if !strings.Contains(got, "https://***@example.com/repo.git") {
		t.Fatalf("userinfo was not masked: %q", got)
	}
	if !strings.Contains(got, "Authorization: ***") {
		t.Fatalf("authorization was not masked: %q", got)
	}
	if !strings.Contains(got, "password=***") || !strings.Contains(got, "TOKEN=***") {
		t.Fatalf("assignments were not masked: %q", got)
	}

	for _, unchanged := range []string{
		"path=/tmp/password-notes/token.txt",
		"https://example.com/repo.git",
		"fatal: Could not resolve host: example.com",
	} {
		if out := redactSecrets(unchanged); out != unchanged {
			t.Fatalf("redactSecrets(%q) = %q, want unchanged", unchanged, out)
		}
	}
	for _, tc := range []struct {
		in, leak, want string
	}{
		{"ssh://git@github.com/org/repo", "git@", "ssh://***@github.com/org/repo"},
		{`password = "hunter two"`, "hunter", "password = ***"},
		{"token: abcdef", "abcdef", "token: ***"},
		{"https://example.com/?token=abc&x=1", "abc", "token=***"},
	} {
		out := redactSecrets(tc.in)
		if strings.Contains(out, tc.leak) || !strings.Contains(out, tc.want) {
			t.Fatalf("redactSecrets(%q) = %q, want %q without %q", tc.in, out, tc.want, tc.leak)
		}
	}
	if again := redactSecrets(got); again != got {
		t.Fatalf("redaction is not idempotent: %q -> %q", got, again)
	}
}

func TestParseGitVersion(t *testing.T) {
	for in, wantOK := range map[string]bool{
		"git version 2.30.0":             true,
		"git version 2.29.9.windows.1":   false,
		"git version 2.43.0.windows.1":   true,
		"git version 3.0.0":              true,
		"git version 2.30.0 (Apple Git)": true,
	} {
		major, minor, gotOK, err := parseGitVersion(in)
		if gotOK != wantOK || (wantOK && err != nil) {
			t.Fatalf("%q: ok=%v err=%v", in, gotOK, err)
		}
		if wantOK && major == 0 && minor == 0 {
			t.Fatalf("%q: parsed zero version", in)
		}
	}
	major, minor, ok, err := parseGitVersion("git version 2.43.0.windows.1\n")
	if err != nil || !ok || major != 2 || minor != 43 {
		t.Fatalf("parse = %d.%d ok=%v err=%v", major, minor, ok, err)
	}
	_, _, ok, err = parseGitVersion("git version nonsense")
	if ok || err == nil {
		t.Fatalf("malformed version: ok=%v err=%v", ok, err)
	}
	_, _, ok, err = parseGitVersion("git version 2.29.9.windows.1")
	if ok || err != nil {
		t.Fatalf("old version should parse but not be usable: ok=%v err=%v", ok, err)
	}
}

const gitxHelperSource = `package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

func main() {
	args := os.Args[1:]
	rest := args
	for i, a := range args {
		if a == "core.fsmonitor=false" && i+1 < len(args) {
			rest = args[i+1:]
			break
		}
	}
	if countFile := os.Getenv("LITHE_GITX_COUNT_FILE"); countFile != "" {
		f, err := os.OpenFile(countFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		if _, err := f.WriteString("1\n"); err != nil {
			fmt.Fprintln(os.Stderr, err)
			f.Close()
			os.Exit(2)
		}
		f.Close()
	}
	if len(rest) == 0 {
		fmt.Fprintln(os.Stderr, "helper: no mode")
		os.Exit(2)
	}
	mode := rest[0]
	switch {
	case mode == "--version":
		text := os.Getenv("LITHE_GITX_VERSION_TEXT")
		if text == "" {
			text = "git version 2.52.0\n"
		}
		io.WriteString(os.Stdout, text)
	case mode == "big" && len(rest) > 1:
		n, err := strconv.Atoi(rest[1])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		writeN(os.Stdout, n)
	case mode == "stderr-big" && len(rest) > 1:
		n, err := strconv.Atoi(rest[1])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		writeN(os.Stderr, n)
		os.Exit(1)
	case mode == "echo-stdin":
		io.Copy(os.Stdout, os.Stdin)
	case mode == "sleep" && len(rest) > 1:
		ms, err := strconv.Atoi(rest[1])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		time.Sleep(time.Duration(ms) * time.Millisecond)
	case mode == "env":
		keys := []string{
			"GIT_TERMINAL_PROMPT", "GIT_OPTIONAL_LOCKS", "GIT_LITERAL_PATHSPECS",
			"GIT_MERGE_AUTOEDIT", "GIT_EDITOR", "GIT_SEQUENCE_EDITOR",
			"GIT_PAGER", "LC_ALL", "LANG",
		}
		m := map[string]string{}
		for _, k := range keys {
			if v, ok := os.LookupEnv(k); ok {
				m[k] = v
			} else {
				m[k] = "<unset>"
			}
		}
		_ = json.NewEncoder(os.Stdout).Encode(m)
	case mode == "fail":
		fmt.Fprint(os.Stderr, os.Getenv("LITHE_GITX_STDERR"))
		fmt.Fprint(os.Stdout, os.Getenv("LITHE_GITX_STDOUT"))
		code := 1
		if v := os.Getenv("LITHE_GITX_EXIT"); v != "" {
			if n, err := strconv.Atoi(v); err == nil {
				code = n
			}
		}
		os.Exit(code)
	case mode == "conflict-big" && len(rest) > 2:
		nErr, err := strconv.Atoi(rest[1])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		nOut, err := strconv.Atoi(rest[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		writeN(os.Stderr, nErr)
		io.WriteString(os.Stdout, "CONFLICT (content): Merge conflict in tls-config.txt\n")
		writeN(os.Stdout, nOut)
		os.Exit(1)
	case mode == "clone" && os.Getenv("LITHE_GITX_CLONE_STDERR") == "tail":
		n, _ := strconv.Atoi(os.Getenv("LITHE_GITX_CLONE_STDERR_BYTES"))
		writeN(os.Stderr, n)
		fmt.Fprint(os.Stderr, os.Getenv("LITHE_GITX_CLONE_FATAL"))
		os.Exit(1)
	case mode == "all-args":
		io.WriteString(os.Stdout, strings.Join(args, "\x00"))
	default:
		fmt.Fprintln(os.Stderr, "helper: unknown mode", mode)
		os.Exit(2)
	}
}

func writeN(w io.Writer, n int) {
	if n < 0 {
		n = 0
	}
	chunk := []byte(strings.Repeat("0123456789abcdef", 4096))
	for n > 0 {
		part := chunk
		if n < len(part) {
			part = part[:n]
		}
		if _, err := w.Write(part); err != nil {
			os.Exit(2)
		}
		n -= len(part)
	}
}
`

var (
	gitxHelperOnce sync.Once
	gitxHelperPath string
	gitxHelperErr  error
)

func gitxHelperExe(t *testing.T) string {
	t.Helper()
	gitxHelperOnce.Do(func() {
		dir, err := os.MkdirTemp("", "lithe-gitx-helper-*")
		if err != nil {
			gitxHelperErr = err
			return
		}
		src := filepath.Join(dir, "main.go")
		if err := os.WriteFile(src, []byte(gitxHelperSource), 0o600); err != nil {
			gitxHelperErr = err
			return
		}
		exe := filepath.Join(dir, "gitx-helper")
		if runtime.GOOS == "windows" {
			exe += ".exe"
		}
		cmd := exec.Command("go", "build", "-o", exe, src)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			gitxHelperErr = fmt.Errorf("build gitx test helper: %w\n%s", err, out)
			return
		}
		gitxHelperPath = exe
	})
	if gitxHelperErr != nil {
		t.Fatal(gitxHelperErr)
	}
	return gitxHelperPath
}

func gitxAsGitError(t *testing.T, err error) *GitError {
	t.Helper()
	var ge *GitError
	if !errors.As(err, &ge) {
		t.Fatalf("error %v (%T) is not *GitError", err, err)
	}
	return ge
}

func gitxEnvValue(env []string, key string) (string, bool) {
	for _, entry := range env {
		i := strings.IndexByte(entry, '=')
		if i < 0 {
			continue
		}
		if strings.EqualFold(entry[:i], key) {
			return entry[i+1:], true
		}
	}
	return "", false
}

func gitxEnvCount(env []string, key string) int {
	n := 0
	for _, entry := range env {
		i := strings.IndexByte(entry, '=')
		if i < 0 {
			continue
		}
		if strings.EqualFold(entry[:i], key) {
			n++
		}
	}
	return n
}

func TestGitEnvReplacesManagedKeys(t *testing.T) {
	t.Setenv("git_terminal_prompt", "inherited")
	t.Setenv("GIT_OPTIONAL_LOCKS", "1")
	t.Setenv("GIT_LITERAL_PATHSPECS", "0")
	t.Setenv("LITHE_GITX_TEST_KEEP", "keep-me")

	readEnv := gitEnv(kindRead)
	if got, ok := gitxEnvValue(readEnv, "GIT_TERMINAL_PROMPT"); !ok || got != "0" {
		t.Fatalf("read GIT_TERMINAL_PROMPT = %q, %v", got, ok)
	}
	if n := gitxEnvCount(readEnv, "GIT_TERMINAL_PROMPT"); n != 1 {
		t.Fatalf("read env has %d GIT_TERMINAL_PROMPT entries", n)
	}
	if got, ok := gitxEnvValue(readEnv, "GIT_OPTIONAL_LOCKS"); !ok || got != "0" {
		t.Fatalf("read GIT_OPTIONAL_LOCKS = %q, %v", got, ok)
	}
	if got, ok := gitxEnvValue(readEnv, "GIT_LITERAL_PATHSPECS"); !ok || got != "1" {
		t.Fatalf("read GIT_LITERAL_PATHSPECS = %q, %v", got, ok)
	}
	if got, ok := gitxEnvValue(readEnv, "LITHE_GITX_TEST_KEEP"); !ok || got != "keep-me" {
		t.Fatalf("unmanaged env was dropped: %q, %v", got, ok)
	}
	if _, ok := gitxEnvValue(readEnv, "PATH"); !ok {
		t.Fatal("PATH was dropped")
	}
	for key, want := range map[string]string{
		"GIT_MERGE_AUTOEDIT":  "no",
		"GIT_EDITOR":          "true",
		"GIT_SEQUENCE_EDITOR": "true",
		"GIT_PAGER":           "cat",
		"LC_ALL":              "C",
		"LANG":                "C",
	} {
		if got, ok := gitxEnvValue(readEnv, key); !ok || got != want {
			t.Fatalf("%s = %q, %v, want %q", key, got, ok, want)
		}
	}

	for _, kind := range []commandKind{kindLocalWrite, kindNetwork} {
		env := gitEnv(kind)
		if _, ok := gitxEnvValue(env, "GIT_OPTIONAL_LOCKS"); ok {
			t.Fatalf("kind %d env still has GIT_OPTIONAL_LOCKS", kind)
		}
		if got, ok := gitxEnvValue(env, "GIT_LITERAL_PATHSPECS"); !ok || got != "1" {
			t.Fatalf("kind %d env GIT_LITERAL_PATHSPECS = %q, %v", kind, got, ok)
		}
		if got, ok := gitxEnvValue(env, "GIT_TERMINAL_PROMPT"); !ok || got != "0" {
			t.Fatalf("kind %d env GIT_TERMINAL_PROMPT = %q, %v", kind, got, ok)
		}
		if n := gitxEnvCount(env, "GIT_TERMINAL_PROMPT"); n != 1 {
			t.Fatalf("kind %d env has %d GIT_TERMINAL_PROMPT entries", kind, n)
		}
	}
}

func TestGitRunnerSuccessAndArgs(t *testing.T) {
	h := gitxHelperExe(t)
	g := newGitRunner()
	g.exe = h
	ctx := context.Background()
	dir := t.TempDir()

	out, err := g.run(ctx, gitRequest{
		Dir:         dir,
		Op:          "echo",
		Kind:        kindRead,
		Args:        []string{"echo-stdin"},
		Stdin:       []byte("hello 123\nline2"),
		OutputLimit: 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	if string(out.Data) != "hello 123\nline2" || out.Truncated {
		t.Fatalf("echo output = %q truncated=%v", out.Data, out.Truncated)
	}

	raw, err := g.read(ctx, dir, "args", 4096, "all-args", "a b", "c'd", "-n")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(string(raw), "\x00")
	wantPrefix := []string{
		"--no-pager", "-c", "core.quotepath=false", "-c", "color.ui=false",
		"-c", "core.fsmonitor=false", "all-args", "a b", "c'd", "-n",
	}
	if len(got) != len(wantPrefix) {
		t.Fatalf("args = %#v", got)
	}
	for i := range wantPrefix {
		if got[i] != wantPrefix[i] {
			t.Fatalf("arg %d = %q, want %q (all=%#v)", i, got[i], wantPrefix[i], got)
		}
	}
}

func TestGitRunnerEnvironmentPassedToProcess(t *testing.T) {
	h := gitxHelperExe(t)
	g := newGitRunner()
	g.exe = h
	t.Setenv("GIT_OPTIONAL_LOCKS", "1")
	ctx := context.Background()
	dir := t.TempDir()

	readOut, err := g.run(ctx, gitRequest{
		Dir: dir, Op: "env", Kind: kindRead, Args: []string{"env"}, OutputLimit: 4096,
	})
	if err != nil {
		t.Fatal(err)
	}
	var readEnv map[string]string
	if err := json.Unmarshal(readOut.Data, &readEnv); err != nil {
		t.Fatalf("env output %q: %v", readOut.Data, err)
	}
	if readEnv["GIT_OPTIONAL_LOCKS"] != "0" ||
		readEnv["GIT_LITERAL_PATHSPECS"] != "1" ||
		readEnv["GIT_TERMINAL_PROMPT"] != "0" ||
		readEnv["LC_ALL"] != "C" {
		t.Fatalf("read env = %#v", readEnv)
	}

	writeOut, err := g.run(ctx, gitRequest{
		Dir: dir, Op: "env", Kind: kindLocalWrite, Args: []string{"env"}, OutputLimit: 4096,
	})
	if err != nil {
		t.Fatal(err)
	}
	var writeEnv map[string]string
	if err := json.Unmarshal(writeOut.Data, &writeEnv); err != nil {
		t.Fatalf("env output %q: %v", writeOut.Data, err)
	}
	if writeEnv["GIT_OPTIONAL_LOCKS"] != "<unset>" ||
		writeEnv["GIT_LITERAL_PATHSPECS"] != "1" {
		t.Fatalf("write env = %#v", writeEnv)
	}

	if err := g.localWrite(ctx, dir, "write-env", nil, "env"); err != nil {
		t.Fatalf("localWrite(env): %v", err)
	}
	if err := g.networkWrite(ctx, dir, "network-env", "env"); err != nil {
		t.Fatalf("networkWrite(env): %v", err)
	}
}

func TestGitRunnerReadEnforcesStructuredLimit(t *testing.T) {
	h := gitxHelperExe(t)
	g := newGitRunner()
	g.exe = h
	ctx := context.Background()
	dir := t.TempDir()

	out, err := g.run(ctx, gitRequest{
		Dir: dir, Op: "big", Kind: kindRead, Args: []string{"big", "32"}, OutputLimit: 16,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Truncated || len(out.Data) != 16 {
		t.Fatalf("run output: truncated=%v len=%d", out.Truncated, len(out.Data))
	}

	out, err = g.readAllowTruncated(ctx, dir, "big", 16, "big", "32")
	if err != nil || !out.Truncated || len(out.Data) != 16 {
		t.Fatalf("readAllowTruncated: out=%+v err=%v", out, err)
	}

	out, err = g.run(ctx, gitRequest{
		Dir: dir, Op: "big", Kind: kindRead, Args: []string{"big", "16"}, OutputLimit: 16,
	})
	if err != nil || out.Truncated || len(out.Data) != 16 {
		t.Fatalf("exact-limit output: out=%+v err=%v", out, err)
	}

	_, err = g.read(ctx, dir, "big", 16, "big", "32")
	ge := gitxAsGitError(t, err)
	if ge.Kind != ErrGit || ge.Op != "big" || ge.ExitCode != -1 ||
		ge.Stderr != "git 输出超过 16 MiB" {
		t.Fatalf("read limit error = %+v", ge)
	}

	_, err = g.read(ctx, dir, "big", maxStructuredOut, "big", fmt.Sprint(maxStructuredOut+1))
	ge = gitxAsGitError(t, err)
	if ge.Kind != ErrGit || ge.Stderr != "git 输出超过 16 MiB" {
		t.Fatalf("read >16MiB error = %+v", ge)
	}
}

func TestGitRunnerStderrTruncation(t *testing.T) {
	h := gitxHelperExe(t)
	g := newGitRunner()
	g.exe = h
	_, err := g.read(context.Background(), t.TempDir(), "stderr-big", 4096, "stderr-big", "65600")
	ge := gitxAsGitError(t, err)
	if ge.Kind != ErrGit {
		t.Fatalf("kind = %v, want ErrGit", ge.Kind)
	}
	if !strings.HasSuffix(ge.Stderr, "输出已截断（上限 64 KiB）") {
		t.Fatalf("stderr missing truncation notice: %q", ge.Stderr)
	}
	if !strings.HasPrefix(ge.Stderr, "0123456789abcdef") {
		t.Fatalf("stderr lost prefix: %q", ge.Stderr[:20])
	}
	if len(ge.Stderr) != maxDiagnostic {
		t.Fatalf("stderr length %d, want exactly %d including notice", len(ge.Stderr), maxDiagnostic)
	}
	if strings.Count(ge.Stderr, "输出已截断（上限 64 KiB）") != 1 {
		t.Fatal("stderr must carry exactly one truncation notice")
	}
}

func TestGitRunnerConflictStdoutDiagnostic(t *testing.T) {
	h := gitxHelperExe(t)
	g := newGitRunner()
	g.exe = h
	cases := []struct {
		name, stderr, stdout string
		want                 ErrorKind
	}{
		{"tls path", "", "Auto-merging tls-config.txt\nCONFLICT (content): Merge conflict in tls-config.txt\n", ErrConflict},
		{"ssl path", "", "Auto-merging ssl-config.txt\nCONFLICT (content): Merge conflict in ssl-config.txt\n", ErrConflict},
		{"index lock path", "", "Auto-merging index.lock\nCONFLICT (content): Merge conflict in index.lock\n", ErrConflict},
		{"no conflict marker", "", "Auto-merging tls-config.txt\nfatal: unrelated failure\n", ErrGit},
		{"stderr auth wins", "fatal: Authentication failed for 'https://example.invalid/repo'\n", "CONFLICT (content): Merge conflict in tls.txt\n", ErrAuth},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LITHE_GITX_STDERR", tc.stderr)
			t.Setenv("LITHE_GITX_STDOUT", tc.stdout)
			err := g.localWrite(context.Background(), t.TempDir(), "merge", nil, "fail", "x")
			ge := gitxAsGitError(t, err)
			if ge.Kind != tc.want {
				t.Fatalf("kind = %v, want %v; error=%+v", ge.Kind, tc.want, ge)
			}
		})
	}

	t.Run("stdout is redacted", func(t *testing.T) {
		t.Setenv("LITHE_GITX_STDERR", "")
		t.Setenv("LITHE_GITX_STDOUT", "CONFLICT (content): Merge conflict in tls.txt\nURL=https://alice:s3cret@example.invalid/repo?token=abc123\n")
		err := g.localWrite(context.Background(), t.TempDir(), "merge", nil, "fail", "x")
		ge := gitxAsGitError(t, err)
		if ge.Kind != ErrConflict {
			t.Fatalf("kind = %v, want ErrConflict", ge.Kind)
		}
		for _, leak := range []string{"s3cret", "abc123", "alice:"} {
			if strings.Contains(ge.Stderr, leak) {
				t.Fatalf("stdout diagnostic leaked %q: %q", leak, ge.Stderr)
			}
		}
	})
}

func TestGitRunnerConflictDiagnosticSharedLimit(t *testing.T) {
	h := gitxHelperExe(t)
	g := newGitRunner()
	g.exe = h
	for _, tc := range []struct {
		name           string
		stderr, stdout int
		truncated      bool
	}{
		{"stdout only", 0, 65600, true},
		{"both streams", 65600, 65600, true},
		{"stdout exactly max", 0, maxDiagnostic - len("CONFLICT (content): Merge conflict in tls-config.txt\n"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			err := g.localWrite(context.Background(), dir, "merge", nil,
				"conflict-big", fmt.Sprint(tc.stderr), fmt.Sprint(tc.stdout))
			ge := gitxAsGitError(t, err)
			if ge.Kind != ErrConflict {
				t.Fatalf("kind = %v, want ErrConflict", ge.Kind)
			}
			if len(ge.Stderr) != maxDiagnostic {
				t.Fatalf("diagnostic length = %d, want %d including notice", len(ge.Stderr), maxDiagnostic)
			}
			noticeCount := strings.Count(ge.Stderr, "输出已截断（上限 64 KiB）")
			if tc.truncated {
				if noticeCount != 1 || !strings.HasSuffix(ge.Stderr, "输出已截断（上限 64 KiB）") {
					t.Fatalf("diagnostic must end in exactly one truncation notice: %q", ge.Stderr[len(ge.Stderr)-80:])
				}
			} else if noticeCount != 0 {
				t.Fatal("an exact-limit stdout must not get a truncation notice")
			}
		})
	}
}

func TestGitRunnerRedactsErrorAndCredentials(t *testing.T) {
	h := gitxHelperExe(t)
	g := newGitRunner()
	g.exe = h
	t.Setenv("LITHE_GITX_STDERR",
		"fatal: Authentication failed for 'https://alice:s3cret@example.com/repo.git/'\nTOKEN=abc123\n")
	t.Setenv("LITHE_GITX_EXIT", "7")

	url := "https://alice:s3cret@example.com/repo.git"
	err := g.localWrite(context.Background(), t.TempDir(), "fetch", nil, "fail", url)
	ge := gitxAsGitError(t, err)
	if ge.Kind != ErrAuth || ge.ExitCode != 7 {
		t.Fatalf("error = %+v", ge)
	}
	for _, leak := range []string{"s3cret", "abc123", "alice:"} {
		if strings.Contains(ge.Stderr, leak) {
			t.Fatalf("stderr leaked %q: %q", leak, ge.Stderr)
		}
		if strings.Contains(strings.Join(ge.Args, " "), leak) {
			t.Fatalf("args leaked %q: %#v", leak, ge.Args)
		}
	}
	if !strings.Contains(ge.Stderr, "https://***@example.com/repo.git/") {
		t.Fatalf("stderr userinfo not masked: %q", ge.Stderr)
	}
	if !strings.Contains(strings.Join(ge.Args, " "), "https://***@example.com/repo.git") {
		t.Fatalf("args userinfo not masked: %#v", ge.Args)
	}
	if len(ge.Args) == 0 || ge.Args[0] != "--no-pager" {
		t.Fatalf("args should carry the full command: %#v", ge.Args)
	}
}

func TestGitRunnerTimeoutAndCancel(t *testing.T) {
	h := gitxHelperExe(t)
	g := newGitRunner()
	g.exe = h
	dir := t.TempDir()

	start := time.Now()
	_, err := g.run(context.Background(), gitRequest{
		Dir: dir, Op: "sleep", Kind: kindRead, Args: []string{"sleep", "10000"},
		Timeout: 40 * time.Millisecond,
	})
	ge := gitxAsGitError(t, err)
	if ge.Kind != ErrTimeout || ge.ExitCode != -1 {
		t.Fatalf("timeout error = %+v", ge)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("timeout took %v", elapsed)
	}

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(40*time.Millisecond, cancel)
	defer cancel()
	_, err = g.run(ctx, gitRequest{
		Dir: dir, Op: "sleep", Kind: kindRead, Args: []string{"sleep", "10000"}, Timeout: 5 * time.Second,
	})
	ge = gitxAsGitError(t, err)
	if ge.Kind != ErrCanceled || ge.ExitCode != -1 {
		t.Fatalf("cancel error = %+v", ge)
	}
}

func TestGitRunnerSemaphoreWaitHonorsContext(t *testing.T) {
	h := gitxHelperExe(t)
	g := newGitRunner()
	g.exe = h
	for range 4 {
		g.sem <- struct{}{}
	}
	t.Cleanup(func() {
		for range 4 {
			<-g.sem
		}
	})

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(40*time.Millisecond, cancel)
	done := make(chan error, 1)
	go func() {
		_, err := g.run(ctx, gitRequest{
			Dir: t.TempDir(), Op: "wait", Kind: kindRead, Args: []string{"sleep", "10000"},
		})
		done <- err
	}()
	select {
	case err := <-done:
		ge := gitxAsGitError(t, err)
		if ge.Kind != ErrCanceled {
			t.Fatalf("waiting for semaphore: kind = %v, want ErrCanceled", ge.Kind)
		}
		if len(ge.Args) == 0 || ge.Args[0] != "--no-pager" {
			t.Fatalf("canceled request args = %#v", ge.Args)
		}
	case <-time.After(time.Second):
		t.Fatal("run did not return after its context was canceled")
	}

	parentDir := t.TempDir()
	cancelled, cancel2 := context.WithCancel(context.Background())
	cancel2()
	_, err := g.run(cancelled, gitRequest{Dir: parentDir, Op: "wait", Kind: kindRead, Args: []string{"sleep", "10000"}})
	ge := gitxAsGitError(t, err)
	if ge.Kind != ErrCanceled {
		t.Fatalf("pre-canceled context: kind = %v, want ErrCanceled", ge.Kind)
	}
}

func TestEnsureGitCachesSuccess(t *testing.T) {
	h := gitxHelperExe(t)
	countFile := filepath.Join(t.TempDir(), "count.txt")
	t.Setenv("LITHE_GITX_COUNT_FILE", countFile)
	t.Setenv("LITHE_GITX_VERSION_TEXT", "git version 2.52.0.windows.1\n")
	g := newGitRunner()
	g.exe = h
	ctx := context.Background()

	if err := ensureGit(ctx, g); err != nil {
		t.Fatal(err)
	}
	if err := ensureGit(ctx, g); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(countFile)
	if err != nil {
		t.Fatalf("version invocation was not counted: %v", err)
	}
	if got := strings.Count(string(raw), "\n"); got != 1 {
		t.Fatalf("git --version ran %d times, want 1", got)
	}
	g.mu.Lock()
	verOK, version := g.verOK, g.version
	g.mu.Unlock()
	if !verOK || !strings.Contains(version, "2.52.0") {
		t.Fatalf("cache = %v %q", verOK, version)
	}
}

func TestEnsureGitRetriesAfterFailure(t *testing.T) {
	h := gitxHelperExe(t)
	countFile := filepath.Join(t.TempDir(), "count.txt")
	t.Setenv("LITHE_GITX_COUNT_FILE", countFile)
	t.Setenv("LITHE_GITX_VERSION_TEXT", "git version 2.52.0\n")
	g := newGitRunner()
	g.exe = filepath.Join(t.TempDir(), "no-such-git-executable")
	ctx := context.Background()

	err := ensureGit(ctx, g)
	ge := gitxAsGitError(t, err)
	if ge.Kind != ErrGitMissing {
		t.Fatalf("missing git kind = %v, want ErrGitMissing", ge.Kind)
	}
	g.mu.Lock()
	verOKAfterFailure := g.verOK
	g.mu.Unlock()
	if verOKAfterFailure {
		t.Fatal("failure was cached as success")
	}

	g.exe = h
	if err := ensureGit(ctx, g); err != nil {
		t.Fatalf("retry after failure = %v", err)
	}
	raw, err := os.ReadFile(countFile)
	if err != nil || strings.Count(string(raw), "\n") != 1 {
		t.Fatalf("retry count = %q, %v", raw, err)
	}
}

func TestEnsureGitOldVersion(t *testing.T) {
	h := gitxHelperExe(t)
	countFile := filepath.Join(t.TempDir(), "count.txt")
	t.Setenv("LITHE_GITX_COUNT_FILE", countFile)
	t.Setenv("LITHE_GITX_VERSION_TEXT", "git version 2.29.9.windows.1\n")
	g := newGitRunner()
	g.exe = h
	ctx := context.Background()

	err := ensureGit(ctx, g)
	ge := gitxAsGitError(t, err)
	if ge.Kind != ErrGitOld || !strings.Contains(ge.Version, "2.29.9") {
		t.Fatalf("old git error = %+v", ge)
	}
	g.mu.Lock()
	verOK := g.verOK
	g.mu.Unlock()
	if verOK {
		t.Fatal("old git version was cached")
	}

	t.Setenv("LITHE_GITX_VERSION_TEXT", "git version 2.30.0\n")
	if err := ensureGit(ctx, g); err != nil {
		t.Fatalf("retry with newer git = %v", err)
	}
	raw, _ := os.ReadFile(countFile)
	if got := strings.Count(string(raw), "\n"); got != 2 {
		t.Fatalf("version checks = %d, want 2 (old failure must not cache)", got)
	}
}

func TestEnsureGitMalformedVersion(t *testing.T) {
	h := gitxHelperExe(t)
	t.Setenv("LITHE_GITX_VERSION_TEXT", "not a git version\n")
	g := newGitRunner()
	g.exe = h
	err := ensureGit(context.Background(), g)
	ge := gitxAsGitError(t, err)
	if ge.Kind != ErrGit {
		t.Fatalf("malformed version kind = %v, want ErrGit", ge.Kind)
	}
}

func TestGitEnvNoLiteralPathspecException(t *testing.T) {
	has := func(env []string, entry string) bool {
		for _, e := range env {
			if e == entry {
				return true
			}
		}
		return false
	}
	if env := gitEnv(kindLocalWrite); !has(env, "GIT_LITERAL_PATHSPECS=1") {
		t.Fatal("default git env lost literal pathspec mode")
	}
	if env := gitEnvMode(kindLocalWrite, true); has(env, "GIT_LITERAL_PATHSPECS=1") ||
		!has(env, "GIT_EDITOR=true") || !has(env, "LC_ALL=C") {
		t.Fatalf("no-literal git env = %v", env)
	}
}

func TestGitRunnerReadsRealGitOutput(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command("git", "init", "-q", dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	g := newGitRunner()
	ctx := context.Background()
	if err := ensureGit(ctx, g); err != nil {
		t.Fatalf("ensureGit with real git: %v", err)
	}
	raw, err := g.read(ctx, dir, "rev-parse", 4096, "rev-parse", "--is-inside-work-tree")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(raw)); got != "true" {
		t.Fatalf("rev-parse output = %q, want true", got)
	}
}
