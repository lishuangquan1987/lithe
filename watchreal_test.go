package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type realWatchRefresh struct {
	at     time.Time
	reason refreshReason
}

type realWatchHarness struct {
	t      *testing.T
	rr     RepoInfo
	ctx    context.Context
	cancel context.CancelFunc
	stop   func()

	mu          sync.Mutex
	closed      bool
	s           *refreshScheduler
	events      int
	lastEvent   time.Time
	refreshes   []realWatchRefresh
	unavailable error
}

func newRealWatchHarness(t *testing.T) *realWatchHarness {
	t.Helper()
	if os.Getenv("LITHE_REAL_WATCH_TEST") != "1" {
		t.Skip("set LITHE_REAL_WATCH_TEST=1 to run the real-clock watcher acceptance test")
	}
	dir := newTestRepo(t)
	rr := opsRepoAt(t, dir)
	ctx, cancel := context.WithCancel(context.Background())
	h := &realWatchHarness{t: t, rr: rr, ctx: ctx, cancel: cancel}
	h.s = newRefreshScheduler(realSchedulerClock{}, 3*time.Second, 15*time.Second,
		h.post,
		func(reason refreshReason) {
			// h.mu is held while the scheduler invokes onRefresh.
			h.refreshes = append(h.refreshes, realWatchRefresh{at: time.Now(), reason: reason})
			gen := h.s.gen
			time.AfterFunc(20*time.Millisecond, func() {
				h.do(func() { h.s.Complete(gen) })
			})
		})
	ready, stop, err := startRepoWatcher(ctx, rr, 10000, func() {
		h.do(func() {
			h.events++
			h.lastEvent = time.Now()
			h.s.Event(1)
		})
	}, func(err error) {
		h.do(func() {
			if h.unavailable == nil {
				h.unavailable = err
			}
		})
	})
	if err != nil {
		cancel()
		t.Fatalf("startRepoWatcher: %v", err)
	}
	h.stop = stop
	t.Cleanup(func() {
		h.mu.Lock()
		h.closed = true
		h.s.stopTimers()
		h.mu.Unlock()
		stop()
		cancel()
	})
	watchWaitReady(t, ready)
	h.do(func() { h.s.Switch(1) })
	h.waitIdle(2 * time.Second)
	return h
}

// post is the scheduler's main-thread callback: serialising it with the same
// mutex as all test calls keeps the scheduler's state single-threaded.
func (h *realWatchHarness) post(fn func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.closed {
		fn()
	}
}

func (h *realWatchHarness) do(fn func()) {
	h.post(fn)
}

func (h *realWatchHarness) snapshot() realWatchHarnessSnapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	return realWatchHarnessSnapshot{
		events:      h.events,
		lastEvent:   h.lastEvent,
		refreshes:   append([]realWatchRefresh(nil), h.refreshes...),
		inFlight:    h.s.inFlight,
		unavailable: h.unavailable,
	}
}

type realWatchHarnessSnapshot struct {
	events      int
	lastEvent   time.Time
	refreshes   []realWatchRefresh
	inFlight    bool
	unavailable error
}

func (h *realWatchHarness) waitIdle(timeout time.Duration) {
	h.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		snap := h.snapshot()
		if snap.unavailable != nil {
			h.t.Fatalf("watcher unavailable: %v", snap.unavailable)
		}
		if !snap.inFlight {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatal("timed out waiting for scheduler idle")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitQuiet waits until there has been no new event for quiet and the last
// watch refresh has completed. It returns the final snapshot.
func (h *realWatchHarness) waitQuiet(quiet, timeout time.Duration) realWatchHarnessSnapshot {
	h.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		snap := h.snapshot()
		if snap.unavailable != nil {
			h.t.Fatalf("watcher unavailable: %v", snap.unavailable)
		}
		if !snap.inFlight && !snap.lastEvent.IsZero() && time.Since(snap.lastEvent) >= quiet {
			return snap
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("timed out waiting for quiet (last event %s ago, inFlight=%v)", time.Since(snap.lastEvent), snap.inFlight)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func watchRefreshesSince(refreshes []realWatchRefresh, startAt int) (watch []time.Time) {
	for _, r := range refreshes[startAt:] {
		if r.reason == reasonWatch {
			watch = append(watch, r.at)
		}
	}
	return watch
}

func TestRealWatchBurstCoalescesToSingleDebouncedRefresh(t *testing.T) {
	h := newRealWatchHarness(t)
	before := h.snapshot()
	start := time.Now()
	const workers = 16
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func(w int) {
			defer wg.Done()
			for i := w; i < 1000; i += workers {
				path := filepath.Join(h.rr.Root, fmt.Sprintf("storm-%04d.txt", i))
				if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
					errs <- fmt.Errorf("write storm file %d: %w", i, err)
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
	writeDuration := time.Since(start)
	if writeDuration >= 3*time.Second {
		t.Fatalf("writing 1000 files took %s; does not satisfy the 3s burst precondition", writeDuration)
	}
	after := h.waitQuiet(3500*time.Millisecond, 12*time.Second)
	for _, r := range after.refreshes[len(before.refreshes):] {
		if r.reason != reasonWatch {
			t.Fatalf("unexpected non-watch refresh during burst: %v at %s", r.reason, r.at.Sub(start))
		}
	}
	watch := watchRefreshesSince(after.refreshes, len(before.refreshes))
	if len(watch) != 1 {
		t.Fatalf("1000 files in %s produced %d watch refreshes, want exactly 1: %v", writeDuration, len(watch), watch)
	}
	delay := watch[0].Sub(after.lastEvent)
	if delay < 2900*time.Millisecond || delay > 4500*time.Millisecond {
		t.Fatalf("watch refresh happened %s after the last event, want about the 3s debounce", delay)
	}
	if got := after.events - before.events; got < 1 {
		t.Fatalf("watcher produced %d onChange callbacks for 1000 wrote files", got)
	}
	t.Logf("real watch burst: wrote 1000 files in %s, fsnotify callbacks=%d, watch refreshes=%d, delay after last event=%s",
		writeDuration, after.events-before.events, len(watch), delay)
}

func TestRealWatchContinuousWritesRefreshAtMaxWait(t *testing.T) {
	h := newRealWatchHarness(t)
	before := h.snapshot()
	const interval = 500 * time.Millisecond
	start := time.Now()
	for i := 0; i <= 60; i++ {
		if i > 0 {
			if d := time.Until(start.Add(time.Duration(i) * interval)); d > 0 {
				time.Sleep(d)
			}
		}
		path := filepath.Join(h.rr.Root, "stream.txt")
		if err := os.WriteFile(path, []byte(fmt.Sprintf("%d\n", i)), 0o644); err != nil {
			t.Fatalf("write stream file %d: %v", i, err)
		}
	}
	lastWrite := time.Now()
	if lastWrite.Sub(start) < 29*time.Second {
		t.Fatalf("continuous writes lasted only %s, want about 30s", lastWrite.Sub(start))
	}
	after := h.waitQuiet(3500*time.Millisecond, 12*time.Second)
	for _, r := range after.refreshes[len(before.refreshes):] {
		if r.reason != reasonWatch {
			t.Fatalf("unexpected non-watch refresh during continuous writes: %v at %s", r.reason, r.at.Sub(start))
		}
	}
	watch := watchRefreshesSince(after.refreshes, len(before.refreshes))
	if len(watch) < 1 {
		t.Fatal("continuous 30s writes produced no watch refresh")
	}
	first := watch[0].Sub(start)
	if first < 14*time.Second || first > 18*time.Second {
		t.Fatalf("first watch refresh happened %s after writes start, want about the 15s max wait", first)
	}
	if len(watch) > 3 {
		t.Fatalf("continuous 30s writes produced %d watch refreshes, want no storm (<=3): %v", len(watch), watch)
	}
	offsets := make([]time.Duration, len(watch))
	for i, at := range watch {
		offsets[i] = at.Sub(start).Round(time.Millisecond)
	}
	t.Logf("real watch continuous: 61 writes at 500ms over %s, fsnotify callbacks=%d, watch refreshes=%d at offsets %v",
		lastWrite.Sub(start), after.events-before.events, len(watch), offsets)
}
