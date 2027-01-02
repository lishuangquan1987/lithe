package main

import (
	"context"
	"testing"
	"time"
)

type fakeSchedulerClock struct {
	now    time.Time
	seq    int
	timers []*fakeSchedulerTimer
}

type fakeSchedulerTimer struct {
	clock   *fakeSchedulerClock
	at      time.Time
	seq     int
	fn      func()
	fired   bool
	stopped bool
}

func (c *fakeSchedulerClock) AfterFunc(d time.Duration, fn func()) schedulerTimer {
	c.seq++
	t := &fakeSchedulerTimer{clock: c, at: c.now.Add(d), seq: c.seq, fn: fn}
	c.timers = append(c.timers, t)
	return t
}

func (t *fakeSchedulerTimer) Stop() bool {
	if t.fired || t.stopped {
		return false
	}
	t.stopped = true
	return true
}

// Advance moves virtual time forward and runs due callbacks in due order.
func (c *fakeSchedulerClock) Advance(d time.Duration) {
	target := c.now.Add(d)
	for {
		var next *fakeSchedulerTimer
		for _, t := range c.timers {
			if t.fired || t.stopped || t.at.After(target) {
				continue
			}
			if next == nil || t.at.Before(next.at) ||
				(t.at.Equal(next.at) && t.seq < next.seq) {
				next = t
			}
		}
		if next == nil {
			break
		}
		c.now = next.at
		next.fired = true
		next.fn()
	}
	c.now = target
}

func (c *fakeSchedulerClock) pending() int {
	n := 0
	for _, t := range c.timers {
		if !t.fired && !t.stopped {
			n++
		}
	}
	return n
}

type schedulerProbe struct {
	clock     *fakeSchedulerClock
	s         *refreshScheduler
	refreshes []refreshReason
	completes int
	t         *testing.T
}

func newSchedulerProbe(t *testing.T, debounce, maxWait time.Duration) *schedulerProbe {
	t.Helper()
	p := &schedulerProbe{clock: &fakeSchedulerClock{now: time.Unix(0, 0)}, t: t}
	p.s = newRefreshScheduler(p.clock, debounce, maxWait,
		func(fn func()) { fn() },
		func(reason refreshReason) {
			if !p.s.inFlight {
				t.Errorf("onRefresh(%d) ran with inFlight=false", reason)
			}
			if len(p.refreshes) != p.completes {
				t.Errorf("onRefresh(%d) ran before the previous refresh completed (refreshes=%d completes=%d)",
					reason, len(p.refreshes), p.completes)
			}
			p.refreshes = append(p.refreshes, reason)
		})
	return p
}

func (p *schedulerProbe) complete(gen int) {
	p.completes++
	p.s.Complete(gen)
}

func TestRefreshSchedulerDebounce(t *testing.T) {
	p := newSchedulerProbe(t, 3*time.Second, 15*time.Second)
	p.s.Switch(1)
	if len(p.refreshes) != 1 || p.refreshes[0] != reasonSwitch {
		t.Fatalf("Switch refreshes = %v, want [switch]", p.refreshes)
	}
	p.complete(1)

	p.s.Event(1)
	p.clock.Advance(time.Second)
	p.s.Event(1)
	p.clock.Advance(time.Second)
	p.s.Event(1)
	if len(p.refreshes) != 1 {
		t.Fatalf("refreshed inside debounce window: %v", p.refreshes)
	}
	p.clock.Advance(2999 * time.Millisecond)
	if len(p.refreshes) != 1 {
		t.Fatalf("refreshed 1ms before debounce: %v", p.refreshes)
	}
	p.clock.Advance(time.Millisecond)
	if len(p.refreshes) != 2 || p.refreshes[1] != reasonWatch {
		t.Fatalf("refreshes at debounce deadline = %v, want one watch refresh", p.refreshes)
	}
	p.complete(1)
	p.clock.Advance(60 * time.Second)
	if len(p.refreshes) != 2 {
		t.Fatalf("stale timer produced an extra refresh: %v", p.refreshes)
	}
}

func TestRefreshSchedulerMaxWait(t *testing.T) {
	p := newSchedulerProbe(t, 3*time.Second, 15*time.Second)
	p.s.Switch(1)
	p.complete(1)

	for i := 0; i < 8; i++ { // events at t=0,2,...,14
		if i > 0 {
			p.clock.Advance(2 * time.Second)
		}
		p.s.Event(1)
	}
	if len(p.refreshes) != 1 {
		t.Fatalf("refreshed before max wait: %v", p.refreshes)
	}
	p.clock.Advance(time.Second) // t=15
	if len(p.refreshes) != 2 || p.refreshes[1] != reasonWatch {
		t.Fatalf("max-wait refreshes = %v, want one watch refresh at t=15s", p.refreshes)
	}
	p.complete(1)
	p.clock.Advance(5 * time.Second)
	if len(p.refreshes) != 2 {
		t.Fatalf("refreshed again without events: %v", p.refreshes)
	}
}

func TestRefreshSchedulerInFlightRefreshesOnceAfterComplete(t *testing.T) {
	p := newSchedulerProbe(t, 3*time.Second, 15*time.Second)
	p.s.Switch(1)
	if len(p.refreshes) != 1 || !p.s.inFlight {
		t.Fatalf("Switch did not start an in-flight refresh: %v", p.refreshes)
	}
	p.s.Event(1)
	p.s.Event(1)
	if p.clock.pending() != 0 {
		t.Fatalf("events while in flight armed %d timers", p.clock.pending())
	}
	p.clock.Advance(30 * time.Second)
	if len(p.refreshes) != 1 {
		t.Fatalf("in-flight events caused a concurrent refresh: %v", p.refreshes)
	}
	p.complete(1)
	if p.clock.pending() == 0 {
		t.Fatal("Complete did not arm the trailing debounce")
	}
	p.clock.Advance(3 * time.Second)
	if len(p.refreshes) != 2 || p.refreshes[1] != reasonWatch {
		t.Fatalf("trailing refresh = %v, want one watch refresh", p.refreshes)
	}
	p.complete(1)
	p.clock.Advance(60 * time.Second)
	if len(p.refreshes) != 2 {
		t.Fatalf("extra refresh after trailing one: %v", p.refreshes)
	}
}

func TestRefreshSchedulerSwitchDropsOldGeneration(t *testing.T) {
	p := newSchedulerProbe(t, 3*time.Second, 15*time.Second)
	p.s.Switch(1)
	p.complete(1)
	p.s.Event(1)
	p.clock.Advance(time.Second)
	p.s.Switch(2)
	if len(p.refreshes) != 2 || p.refreshes[1] != reasonSwitch {
		t.Fatalf("Switch(2) refreshes = %v, want immediate switch", p.refreshes)
	}
	p.s.Event(1) // an old watcher event delivered after the switch must be ignored
	if p.clock.pending() != 0 {
		t.Fatalf("old generation event armed %d timers", p.clock.pending())
	}
	p.s.Complete(1) // late completion of the old generation
	if !p.s.inFlight {
		t.Fatal("late Complete(1) cleared gen 2's in-flight state")
	}
	p.clock.Advance(30 * time.Second)
	if len(p.refreshes) != 2 {
		t.Fatalf("old timer or late Complete triggered a refresh: %v", p.refreshes)
	}
	p.complete(2)
	p.s.Event(1) // an old-generation event after the new refresh finished is also stale
	p.clock.Advance(3 * time.Second)
	if len(p.refreshes) != 2 {
		t.Fatalf("generation 2 refreshed without new events: %v", p.refreshes)
	}
}

func TestAppOldWatcherChangeAfterRepoSwitchDoesNotRefresh(t *testing.T) {
	cfg := appTestConfig()
	cfg.Watch = WatchConfig{DebounceMs: 3000, MaxWaitMs: 15000}
	a, clock, q := newAppTestEnv(t, cfg)
	rr := fakeRepo(t.TempDir())
	a.repoInfo.Set(rr)
	a.repoPath.Set(rr.Root)
	a.repoGen.Set(1)
	a.scheduler.Switch(1)
	a.scheduler.Complete(1)
	before := a.refreshRev.Peek()

	changes := make(chan func(), 1)
	a.hooks.startWatcher = func(_ context.Context, _ RepoInfo, _ int, onChange func(), _ func(error)) (<-chan struct{}, func(), error) {
		changes <- onChange
		return make(chan struct{}), func() {}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go a.startWatcher(ctx, 1, rr, a.beginWatcherStart())
	oldChange := <-changes
	q.drain()

	// A switch sets repoGen before the scheduler's generation changes; an old
	// watcher callback posted in that window must not trigger a refresh.
	a.repoGen.Set(2)
	oldChange()
	q.drain()
	clock.Advance(30 * time.Second)
	q.drain()
	if a.refreshRev.Peek() != before {
		t.Fatalf("old watcher event refreshed after repo switch: before=%d after=%d", before, a.refreshRev.Peek())
	}
	if clock.pending() != 0 {
		t.Fatalf("old watcher event armed %d timers", clock.pending())
	}
	a.stopWatcher()
}

func TestRefreshSchedulerHiddenAndDebounceZero(t *testing.T) {
	p := newSchedulerProbe(t, 3*time.Second, 15*time.Second)
	p.s.Switch(1)
	p.complete(1)
	p.s.SetVisible(1, false)
	p.s.Event(1)
	if p.clock.pending() != 0 {
		t.Fatalf("hidden Event armed %d timers", p.clock.pending())
	}
	p.clock.Advance(100 * time.Second)
	if len(p.refreshes) != 1 {
		t.Fatalf("hidden events refreshed: %v", p.refreshes)
	}
	p.s.SetVisible(1, true)
	if len(p.refreshes) != 2 || p.refreshes[1] != reasonImmediate {
		t.Fatalf("becoming visible refreshes = %v, want one immediate refresh", p.refreshes)
	}
	p.complete(1)
	p.clock.Advance(100 * time.Second)
	if len(p.refreshes) != 2 {
		t.Fatalf("extra refresh after becoming visible: %v", p.refreshes)
	}

	p2 := newSchedulerProbe(t, 0, 15*time.Second)
	p2.s.Switch(1)
	p2.complete(1)
	p2.s.Event(1)
	if p2.clock.pending() != 0 {
		t.Fatalf("debounce=0 Event armed %d timers", p2.clock.pending())
	}
	p2.clock.Advance(100 * time.Second)
	if len(p2.refreshes) != 1 {
		t.Fatalf("debounce=0 watch event refreshed: %v", p2.refreshes)
	}
	p2.s.Immediate(1)
	if len(p2.refreshes) != 2 || p2.refreshes[1] != reasonImmediate {
		t.Fatalf("debounce=0 Immediate refreshes = %v, want one immediate refresh", p2.refreshes)
	}
	p2.complete(1)
}

func TestRefreshSchedulerImmediateCoalescesWhileInFlight(t *testing.T) {
	p := newSchedulerProbe(t, 3*time.Second, 15*time.Second)
	p.s.Switch(1)
	p.s.Immediate(1)
	p.s.Immediate(1)
	if len(p.refreshes) != 1 {
		t.Fatalf("Immediate while in flight started %d refreshes", len(p.refreshes))
	}
	p.complete(1)
	if len(p.refreshes) != 2 || p.refreshes[1] != reasonImmediate {
		t.Fatalf("pending immediate refreshes = %v, want one immediate refresh", p.refreshes)
	}
	p.complete(1)
	p.clock.Advance(100 * time.Second)
	if len(p.refreshes) != 2 {
		t.Fatalf("pending immediate was not coalesced: %v", p.refreshes)
	}

	q := newSchedulerProbe(t, 3*time.Second, 15*time.Second)
	q.s.Switch(1)
	q.complete(1)
	q.s.Event(1)
	q.clock.Advance(3 * time.Second) // timer fires and starts refresh #2
	if len(q.refreshes) != 2 || q.refreshes[1] != reasonWatch {
		t.Fatalf("timer refresh = %v, want watch", q.refreshes)
	}
	q.s.Immediate(1)
	q.s.Immediate(1)
	q.complete(1)
	if len(q.refreshes) != 3 || q.refreshes[2] != reasonImmediate {
		t.Fatalf("timer/manual overlap = %v, want one extra immediate refresh", q.refreshes)
	}
	q.complete(1)
	q.clock.Advance(60 * time.Second)
	if len(q.refreshes) != 3 {
		t.Fatalf("overlap produced extra refreshes: %v", q.refreshes)
	}
}
