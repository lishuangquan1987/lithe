package main

import (
	"context"
	"errors"
	"fmt"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/fsnotify/fsnotify"
)

var (
	errWatchLimit    = errors.New("文件监听目录数量超过上限")
	errWatcherClosed = errors.New("文件监听通道意外关闭")
)

type repoWatcher struct {
	w             *fsnotify.Watcher
	root          string
	gitDir        string
	commonDir     string
	maxDirs       int
	watched       map[string]struct{}
	onChange      func()
	onUnavailable func(error)
	mu            sync.Mutex
	stopped       bool
	stopOnce      sync.Once
	cancel        context.CancelFunc
}

// startRepoWatcher adds the repository directories synchronously (call from a
// background goroutine) and closes ready once the initial watches are armed.
func startRepoWatcher(ctx context.Context, rr RepoInfo, maxDirs int,
	onChange func(), onUnavailable func(error)) (ready <-chan struct{}, stop func(), err error) {
	if maxDirs <= 0 {
		return nil, nil, errWatchLimit
	}
	if rr.Root == "" || rr.GitDir == "" || rr.CommonDir == "" {
		return nil, nil, errors.New("仓库路径不完整")
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, nil, err
	}
	childCtx, cancel := context.WithCancel(ctx)
	rw := &repoWatcher{
		w:             w,
		root:          filepath.Clean(rr.Root),
		gitDir:        filepath.Clean(rr.GitDir),
		commonDir:     filepath.Clean(rr.CommonDir),
		maxDirs:       maxDirs,
		watched:       make(map[string]struct{}),
		onChange:      onChange,
		onUnavailable: onUnavailable,
		cancel:        cancel,
	}
	if err := rw.addInitial(); err != nil {
		cancel()
		_ = w.Close()
		return nil, nil, err
	}
	readyCh := make(chan struct{})
	go rw.loop(childCtx)
	close(readyCh)
	return readyCh, rw.stop, nil
}

func (rw *repoWatcher) stop() {
	rw.stopOnce.Do(func() {
		rw.mu.Lock()
		rw.stopped = true
		rw.mu.Unlock()
		rw.cancel()
		_ = rw.w.Close()
	})
}

func (rw *repoWatcher) fail(err error) {
	rw.mu.Lock()
	if rw.stopped {
		rw.mu.Unlock()
		return
	}
	rw.stopped = true
	rw.mu.Unlock()
	rw.stopOnce.Do(func() {
		rw.cancel()
		_ = rw.w.Close()
	})
	rw.onUnavailable(err)
}

// emit calls onChange unless the watcher has been stopped. The lock makes
// stop() wait for an in-progress callback, so no onChange happens after stop
// returns.
func (rw *repoWatcher) emit() bool {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	if rw.stopped {
		return false
	}
	rw.onChange()
	return true
}

func (rw *repoWatcher) loop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			rw.stop()
			return
		case ev, ok := <-rw.w.Events:
			if !ok {
				rw.fail(errWatcherClosed)
				return
			}
			if !rw.handleEvent(ev) {
				return
			}
		case err, ok := <-rw.w.Errors:
			if !ok {
				rw.fail(errWatcherClosed)
				return
			}
			if err == nil {
				continue
			}
			rw.fail(err)
			return
		}
	}
}

func (rw *repoWatcher) relevant(name string) bool {
	if _, ok := rw.watched[name]; ok {
		return true
	}
	if _, ok := rw.watched[filepath.Dir(name)]; ok {
		return true
	}
	return false
}

func (rw *repoWatcher) handleEvent(ev fsnotify.Event) bool {
	if ev.Op == 0 {
		return true
	}
	name := filepath.Clean(ev.Name)
	if !rw.relevant(name) {
		return true
	}
	if rw.isIgnoredGitPath(name) {
		return true
	}
	if ev.Op&(fsnotify.Remove|fsnotify.Rename) != 0 {
		rw.forgetTree(name)
	}
	if ev.Op&fsnotify.Create != 0 {
		info, err := os.Lstat(name)
		if err == nil && info.IsDir() &&
			!strings.EqualFold(filepath.Base(name), ".git") {
			if err := rw.addTree(name); err != nil {
				rw.fail(err)
				return false
			}
		}
	}
	return rw.emit()
}

// forgetTree drops watches for a removed or renamed directory. A new
// directory created at the same path is added again by the Create event.
func (rw *repoWatcher) forgetTree(name string) {
	if _, ok := rw.watched[name]; !ok {
		return
	}
	prefix := name + string(filepath.Separator)
	for p := range rw.watched {
		if p == name || strings.HasPrefix(p, prefix) {
			_ = rw.w.Remove(p)
			delete(rw.watched, p)
		}
	}
}

func (rw *repoWatcher) addInitial() error {
	root := rw.root
	err := filepath.WalkDir(root, func(path string, d iofs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() {
			return nil
		}
		p := filepath.Clean(path)
		if p != root && (strings.EqualFold(d.Name(), ".git") || rw.isGitTree(p)) {
			return filepath.SkipDir
		}
		return rw.addDir(p)
	})
	if err != nil {
		return err
	}
	if err := rw.addDir(rw.commonDir); err != nil {
		return err
	}
	if rw.gitDir != rw.commonDir {
		if err := rw.addDir(rw.gitDir); err != nil {
			return err
		}
	}
	if err := rw.addRefsTree(filepath.Join(rw.commonDir, "refs")); err != nil {
		return err
	}
	if rw.gitDir != rw.commonDir {
		if err := rw.addRefsTree(filepath.Join(rw.gitDir, "refs")); err != nil {
			return err
		}
	}
	return nil
}

func (rw *repoWatcher) addRefsTree(dir string) error {
	if _, err := os.Lstat(dir); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return rw.addTree(dir)
}

func (rw *repoWatcher) addTree(root string) error {
	root = filepath.Clean(root)
	return filepath.WalkDir(root, func(path string, d iofs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if !d.IsDir() {
			return nil
		}
		p := filepath.Clean(path)
		if p != root && strings.EqualFold(d.Name(), ".git") {
			return filepath.SkipDir
		}
		return rw.addDir(p)
	})
}

func (rw *repoWatcher) addDir(path string) error {
	path = filepath.Clean(path)
	if _, ok := rw.watched[path]; ok {
		return nil
	}
	if len(rw.watched) >= rw.maxDirs {
		return errWatchLimit
	}
	if err := rw.w.Add(path); err != nil {
		if _, statErr := os.Lstat(path); statErr != nil && os.IsNotExist(statErr) {
			return nil
		}
		return fmt.Errorf("添加监听目录 %q：%w", path, err)
	}
	rw.watched[path] = struct{}{}
	return nil
}

func (rw *repoWatcher) isGitTree(path string) bool {
	return pathWithinDir(rw.gitDir, path) || pathWithinDir(rw.commonDir, path)
}

func (rw *repoWatcher) isIgnoredGitPath(path string) bool {
	if pathWithinDir(rw.gitDir, path) {
		return gitIgnoredWatchPath(rw.gitDir, path)
	}
	if rw.commonDir != rw.gitDir && pathWithinDir(rw.commonDir, path) {
		return gitIgnoredWatchPath(rw.commonDir, path)
	}
	return false
}

func pathWithinDir(dir, path string) bool {
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(path))
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// gitIgnoredWatchPath reports whether a path inside gitDir belongs to a
// directory whose changes never affect the visible snapshot.
func gitIgnoredWatchPath(gitDir, path string) bool {
	rel, err := filepath.Rel(filepath.Clean(gitDir), filepath.Clean(path))
	if err != nil {
		return false
	}
	if rel == "." || rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	first := strings.Split(rel, string(filepath.Separator))[0]
	switch first {
	case "objects", "logs", "hooks", "lost-found", "worktrees":
		return true
	}
	return false
}
