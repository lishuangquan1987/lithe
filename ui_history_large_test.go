package main

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestHistoryTenThousandRowsScrollLoadsNextPages(t *testing.T) {
	const count = 10000
	raw := benchCommits(count)
	rows, maxLanes := layoutGraph(raw)
	meta := shellTestMeta()
	a, _ := newViewTestApp(appTestConfig())
	a.repoInfo.Set(meta.Repo)
	a.repoPath.Set(meta.Repo.Root)
	a.repoGen.Set(1)
	a.hooks.loadMeta = func(context.Context, *gitRunner, RepoInfo) (Meta, error) { return meta, nil }
	loads := make(chan int, 64)
	a.hooks.loadHistory = func(_ context.Context, _ *gitRunner, _ RepoInfo, q HistoryQuery, limit, gen int) (LogModel, error) {
		if limit > count {
			limit = count
		}
		loads <- limit
		return LogModel{RepoGen: gen, Query: q, Limit: limit, Commits: rows[:limit],
			MaxLanes: maxLanes, HasMore: limit < count}, nil
	}
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	tt := ui.NewTester(a.view, 1280, 760)
	t.Cleanup(tt.Close)
	waitTesterUntil(t, tt, "repository loaded", func() bool { return a.sidebarPick.Peek() != "" })
	a.setSidebarPick(meta, sidebarRow{Key: "history", Kind: sideWorkspace})

	waitTesterUntil(t, tt, "history load 400", func() bool {
		select {
		case got := <-loads:
			return got == 400
		default:
			return false
		}
	})
	waitTesterUntil(t, tt, "first history rows", func() bool { return tt.HasText("commit 9999") })
	rect, ok := tt.Find("commit 9999")
	if !ok {
		t.Fatalf("first 10k commit row is not visible: %q", tt.Texts())
	}
	point := ui.Point{X: rect.X + 20, Y: rect.Y + rect.H/2}
	initialMade := tt.Stats().Made
	startFrames := tt.Stats().Frames

	var frames, slow, over8 int
	var maxFrame time.Duration
	record := func(d time.Duration) {
		frames++
		if d > maxFrame {
			maxFrame = d
		}
		if d > 8*time.Millisecond {
			over8++
		}
		if d > 50*time.Millisecond {
			slow++
		}
	}
	frame := func() {
		start := time.Now()
		tt.Frame()
		record(time.Since(start))
	}
	scrollDown := func() {
		start := time.Now()
		tt.Scroll(point, 0, 3000)
		record(time.Since(start))
	}
	scrollToBottom := func(wantLimit int) {
		for i := 0; i < 200 && a.logLimit.Peek() < wantLimit; i++ {
			scrollDown()
		}
		if a.logLimit.Peek() < wantLimit {
			t.Fatalf("scrolling did not reach limit %d (current %d)", wantLimit, a.logLimit.Peek())
		}
	}
	waitTimedLoad := func(want int) {
		for i := 0; i < 1000; i++ {
			frame()
			select {
			case got := <-loads:
				if got != want {
					t.Fatalf("unexpected history load %d while waiting for %d", got, want)
				}
				// Let the fetched rows apply and settle.
				frame()
				frame()
				return
			default:
			}
		}
		t.Fatalf("history did not load limit %d", want)
	}
	scrollToBottom(800)
	waitTimedLoad(800)
	scrollToBottom(1200)
	waitTimedLoad(1200)
	// Let the latest loaded rows apply and settle before reading stats.
	frame()
	frame()

	if got := a.logLimit.Peek(); got != 1200 {
		t.Fatalf("logLimit after stopping = %d, want 1200", got)
	}
	if slow != 0 {
		t.Fatalf("reaching two more history pages had %d frames over 50 ms (max %s)", slow, maxFrame)
	}
	if got := tt.Stats().Made - initialMade; got >= count/2 {
		t.Fatalf("loaded pages rebuilt %d nodes (initial=%d), want virtualized scrolling", got, initialMade)
	}
	select {
	case got := <-loads:
		t.Fatalf("history loaded an unexpected extra page limit %d after scrolling stopped", got)
	default:
	}
	t.Logf("10k history: measuredFrames=%d statsFramesDelta=%d maxFrame=%s >50ms=%d initialMade=%d finalMade=%d",
		frames, tt.Stats().Frames-startFrames, maxFrame, slow, initialMade, tt.Stats().Made)

	// Keep loading to the actual end of the 10k history, then scroll down to
	// the final row. The two earlier pages only proved the first reloads.
	for want := 1600; want <= count; want += 400 {
		scrollToBottom(want)
		waitTimedLoad(want)
	}
	frame()
	frame()
	if got := a.logLimit.Peek(); got != count {
		t.Fatalf("logLimit after loading all pages = %d, want %d", got, count)
	}
	atBottom := false
	for i := 0; i < 200; i++ {
		scrollDown()
		if tt.HasText("commit 0") {
			atBottom = true
			break
		}
	}
	if !atBottom {
		t.Fatalf("did not reach the final 10k row: logLimit=%d texts=%q", a.logLimit.Peek(), tt.Texts())
	}
	frame()
	frame()
	if slow != 0 {
		t.Fatalf("scrolling to the real bottom of 10k had %d frames over 50 ms (max %s)", slow, maxFrame)
	}
	select {
	case got := <-loads:
		t.Fatalf("history loaded an unexpected page limit %d after reaching the bottom", got)
	default:
	}
	t.Logf("10k history bottom: logLimit=%d measuredFrames=%d statsFramesDelta=%d maxFrame=%s >8ms=%d >50ms=%d madeDelta=%d",
		a.logLimit.Peek(), frames, tt.Stats().Frames-startFrames, maxFrame, over8, slow, tt.Stats().Made-initialMade)
}
