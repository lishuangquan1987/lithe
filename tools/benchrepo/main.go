// Command benchrepo builds a deterministic repository for manual performance
// measurements. It never reads a user's repository.
package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	dir := flag.String("dir", "", "new or empty directory")
	commits := flag.Int("commits", 10000, "number of commits")
	branches := flag.Int("branches", 300, "number of local branches")
	files := flag.Int("files", 2000, "number of changed worktree files")
	binaryMB := flag.Int("binary-mb", 20, "size of the untracked binary")
	flag.Parse()
	if err := build(*dir, *commits, *branches, *files, *binaryMB); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func build(dir string, commits, branches, files, binaryMB int) error {
	if dir == "" || commits < 2 || branches < 0 || files < 0 || binaryMB < 0 {
		return errors.New("invalid flags: dir is required; commits >= 2")
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) != 0 {
		return fmt.Errorf("directory %q is not empty", dir)
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	run(dir, "init", "-q", "-b", "main")
	run(dir, "config", "user.name", "Lithe Benchmark")
	run(dir, "config", "user.email", "benchmark@example.invalid")

	cmd := exec.Command("git", "-C", dir, "fast-import", "--quiet")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	w := bufio.NewWriterSize(stdin, 1<<20)
	const blob = 1
	fmt.Fprintf(w, "blob\nmark :%d\ndata 2\nx\n", blob)
	const epoch = 1700000000
	for i := 0; i < commits; i++ {
		mark := blob + 1 + i
		fmt.Fprintf(w, "commit refs/heads/main\nmark :%d\n", mark)
		fmt.Fprintf(w, "author Bench <bench@example.invalid> %d +0000\n", epoch+i)
		fmt.Fprintf(w, "committer Bench <bench@example.invalid> %d +0000\n", epoch+i)
		message := fmt.Sprintf("benchmark commit %d\n", i)
		fmt.Fprintf(w, "data %d\n%s", len(message), message)
		if i > 0 {
			fmt.Fprintf(w, "from :%d\n", mark-1)
		}
		fmt.Fprintf(w, "M 100644 :%d file.txt\n\n", blob)
	}
	for i := 0; i < branches; i++ {
		mark := blob + 1 + (i*997)%(commits-1)
		fmt.Fprintf(w, "reset refs/heads/bench/branch-%03d\nfrom :%d\n\n", i, mark)
	}
	fmt.Fprintln(w, "done")
	if err := w.Flush(); err != nil {
		return err
	}
	if err := stdin.Close(); err != nil {
		return err
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("git fast-import: %w\n%s", err, stderr.String())
	}
	run(dir, "reset", "--hard", "main")

	for i := 0; i < files; i++ {
		name := fmt.Sprintf("changed/file %04d 中文.txt", i)
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, bytes.Repeat([]byte("benchmark\n"), 3), 0o644); err != nil {
			return err
		}
	}
	if binaryMB > 0 {
		if err := os.WriteFile(filepath.Join(dir, "big.bin"), bytes.Repeat([]byte{0}, binaryMB<<20), 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("created %s with %d commits, %d branches, %d files, %d MiB binary\n", dir, commits, branches, files, binaryMB)
	return nil
}

func run(dir string, args ...string) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Stdout = io.Discard
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "git %s: %v\n", strings.Join(args, " "), err)
		os.Exit(1)
	}
}
