package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestLargeWorkcopyStageAllKeepsListInteractive(t *testing.T) {
	if os.Getenv("LITHE_LARGE_STAGE_TEST") != "1" {
		t.Skip("set LITHE_LARGE_STAGE_TEST=1 to run the 2000-file staging acceptance test")
	}
	root := newTestRepo(t)
	if err := os.Mkdir(filepath.Join(root, "bulk"), 0o755); err != nil {
		t.Fatal(err)
	}
	const count = 2000
	const writers = 16
	errs := make(chan error, writers)
	var wg sync.WaitGroup
	wg.Add(writers)
	for w := 0; w < writers; w++ {
		go func(w int) {
			defer wg.Done()
			for i := w; i < count; i += writers {
				name := fmt.Sprintf("file-%04d.txt", i)
				if err := os.WriteFile(filepath.Join(root, "bulk", name), []byte(fmt.Sprintf("bulk %d\n", i)), 0o644); err != nil {
					errs <- err
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	rr, err := openRepo(context.Background(), newGitRunner(), root)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := loadMeta(context.Background(), newGitRunner(), rr)
	if err != nil {
		t.Fatal(err)
	}
	if len(meta.Changes) != count {
		t.Fatalf("fixture has %d changes, want %d", len(meta.Changes), count)
	}
	f := newWCFixture(t, meta)
	if !f.tt.HasText("未暂存文件 (2000 文件)") {
		t.Fatalf("2000-file workcopy not shown: %q", f.tt.Texts())
	}

	oldWrite := workcopyWrite
	stageStarted := make(chan struct{})
	stageExecuting := make(chan struct{})
	stageRelease := make(chan struct{})
	var startOnce, releaseOnce sync.Once
	workcopyWrite = func(a *app, op, label string, network bool, onSuccess func(), fn func(context.Context) error) {
		a.runWrite(op, label, network, onSuccess, func(ctx context.Context) error {
			startOnce.Do(func() { close(stageStarted) })
			select {
			case <-stageRelease:
				close(stageExecuting)
				return fn(ctx)
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}
	t.Cleanup(func() {
		releaseOnce.Do(func() { close(stageRelease) })
		workcopyWrite = oldWrite
	})

	if err := f.tt.Click("暂存所有"); err != nil {
		t.Fatalf("click stage all: %v", err)
	}
	select {
	case <-stageStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("stage-all did not reach the background write")
	}
	f.tt.Frame()
	if got := f.a.busyCount.Peek(); got != 1 {
		t.Fatalf("busyCount = %d, want 1 during stalled stage", got)
	}
	if b := workcopyButton(t, f.tt, "暂存所有"); !b.Disabled {
		t.Fatalf("stage-all stayed enabled while busy: %+v", b)
	}

	rect, ok := f.tt.Find("file-0000.txt")
	if !ok {
		t.Fatalf("first bulk file not visible before scroll: %q", f.tt.Texts())
	}
	f.tt.Scroll(ui.Point{X: rect.X + 20, Y: rect.Y + rect.H/2}, 0, 3000)
	f.tt.Frame()
	if after, ok := f.tt.Find("file-0000.txt"); ok && after.Y >= rect.Y-1 {
		t.Fatalf("workcopy list did not scroll during staging: before=%+v after=%+v", rect, after)
	}
	visibleAfter := ""
	var afterRect ui.Rect
	for i := 1; i < count; i++ {
		name := fmt.Sprintf("file-%04d.txt", i)
		r, ok := f.tt.Find(name)
		if !ok {
			continue
		}
		center := r.Y + r.H/2
		if center > rect.Y+rect.H && center < 650 {
			visibleAfter = name
			afterRect = r
			break
		}
	}
	if visibleAfter == "" {
		t.Fatal("scrolling revealed no subsequent file inside the visible viewport")
	}
	if got := f.a.busyCount.Peek(); got != 1 {
		t.Fatalf("busyCount = %d after scroll, want stage still in progress", got)
	}

	t.Logf("scroll rects: before=%+v revealed=%s %+v", rect, visibleAfter, afterRect)
	f.tt.ClickAt(ui.Point{X: afterRect.X + 20, Y: afterRect.Y + afterRect.H/2})
	f.tt.Frame()
	clicked, ok := changeByKey(meta.Changes, f.a.selectedWCFile.Peek())
	if !ok || clicked.Path == "bulk/file-0000.txt" {
		t.Fatalf("click during staging selected %q, want a scrolled file", f.a.selectedWCFile.Peek())
	}
	if err := f.tt.Focus("工作区文件"); err != nil {
		t.Fatalf("focus workcopy list while busy: %v", err)
	}
	f.tt.Key(0, ui.KeyDown)
	first := f.a.selectedWCFile.Peek()
	if first == "" || first == clicked.Key {
		t.Fatalf("keyboard selection did not move during staging: %q -> %q", clicked.Key, first)
	}
	if got := f.a.busyCount.Peek(); got != 1 {
		t.Fatalf("busyCount = %d after selection, want stage still in progress", got)
	}

	releaseAt := time.Now()
	releaseOnce.Do(func() { close(stageRelease) })
	select {
	case <-stageExecuting:
	case <-time.After(5 * time.Second):
		t.Fatal("released stage did not enter the real Stage call")
	}
	// Let the background goroutine spawn git before exercising the UI during
	// the actual execution phase rather than only during the gate.
	time.Sleep(200 * time.Millisecond)
	f.tt.Frame()
	if f.a.busyCount.Peek() == 1 {
		f.tt.Key(0, ui.KeyDown)
		after := f.a.selectedWCFile.Peek()
		if after == "" || after == first {
			t.Fatalf("KeyDown during real Stage did not move selection: %q -> %q", first, after)
		}
		t.Logf("during real Stage (busy=1, %s after release): KeyDown moved selection %q -> %q (busy after=%d)",
			time.Since(releaseAt), first, after, f.a.busyCount.Peek())
	} else {
		t.Log("note: real Stage completed within 200 ms; no actual-execution overlap claim")
	}
	deadline := time.Now().Add(120 * time.Second)
	for f.a.busyCount.Peek() != 0 {
		f.tt.Frame()
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for the real 2000-file stage write")
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.tt.Frame()
	if f.a.errorDialogOpen.Peek() {
		spec := f.a.errorDialog.Peek()
		t.Fatalf("stage-all reported an error: title=%q body=%q", spec.Title, dialogDetailText(spec))
	}
	cached := testGitBytes(t, root, "diff", "--cached", "--name-only", "-z")
	if got := bytes.Count(cached, []byte{0}); got != count {
		t.Fatalf("staged %d paths, want %d", got, count)
	}
	if unstaged := testGitBytes(t, root, "diff", "--name-only", "-z"); len(unstaged) != 0 {
		t.Fatalf("unstaged paths remain after stage-all: %q", unstaged)
	}
	t.Logf("real 2000-file stage-all: scroll revealed %s, click selected %q, KeyDown moved selection, and all %d paths staged", visibleAfter, clicked.Path, count)
}
