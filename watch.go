package main

import "time"

type refreshReason uint8

const (
	reasonSwitch refreshReason = iota
	reasonImmediate
	reasonWatch
)

type schedulerTimer interface {
	Stop() bool
}

type schedulerClock interface {
	AfterFunc(time.Duration, func()) schedulerTimer
}

// refreshScheduler merges file-watch and explicit refresh requests. Every
// method runs on the main thread (or a synchronous test post); it has no
// mutex on purpose. Timers post their callback so the state is only touched
// on that thread.
type refreshScheduler struct {
	clock     schedulerClock
	debounce  time.Duration
	maxWait   time.Duration
	post      func(func())
	onRefresh func(refreshReason)
	gen       int
	visible   bool
	dirty     bool
	inFlight  bool
	pending   bool
	tokenSeq  int
	debTimer  schedulerTimer
	debToken  int
	maxTimer  schedulerTimer
	maxToken  int
}

func newRefreshScheduler(clock schedulerClock, debounce, maxWait time.Duration,
	post func(func()), onRefresh func(refreshReason)) *refreshScheduler {
	return &refreshScheduler{
		clock:     clock,
		debounce:  debounce,
		maxWait:   maxWait,
		post:      post,
		onRefresh: onRefresh,
		visible:   true,
	}
}

func (s *refreshScheduler) stopTimers() {
	if s.debTimer != nil {
		s.debTimer.Stop()
	}
	if s.maxTimer != nil {
		s.maxTimer.Stop()
	}
	s.debTimer = nil
	s.maxTimer = nil
	s.debToken = 0
	s.maxToken = 0
}

// SetTiming applies changed watcher debounce settings to future events. Any
// pending timer belongs to the old timing and is discarded.
func (s *refreshScheduler) SetTiming(debounce, maxWait time.Duration) {
	s.stopTimers()
	s.debounce = debounce
	s.maxWait = maxWait
}

func (s *refreshScheduler) start(reason refreshReason) {
	s.stopTimers()
	s.inFlight = true
	s.dirty = false
	s.pending = false
	s.onRefresh(reason)
}

// arm resets the debounce timer and starts the max-wait timer only when the
// current event window does not have one yet.
func (s *refreshScheduler) arm() {
	if s.debTimer != nil {
		s.debTimer.Stop()
	}
	s.tokenSeq++
	token := s.tokenSeq
	s.debToken = token
	s.debTimer = s.clock.AfterFunc(s.debounce, func() {
		s.post(func() { s.timerFired(token) })
	})
	if s.maxTimer == nil && s.maxWait > 0 {
		s.tokenSeq++
		maxToken := s.tokenSeq
		s.maxToken = maxToken
		s.maxTimer = s.clock.AfterFunc(s.maxWait, func() {
			s.post(func() { s.timerFired(maxToken) })
		})
	}
}

func (s *refreshScheduler) timerFired(token int) {
	if token == 0 || (token != s.debToken && token != s.maxToken) {
		return
	}
	s.stopTimers()
	s.dirty = false
	if s.inFlight {
		s.pending = true
		return
	}
	s.start(reasonWatch)
}

func (s *refreshScheduler) Switch(gen int) {
	s.stopTimers()
	s.gen = gen
	s.dirty = false
	s.inFlight = false
	s.pending = false
	s.start(reasonSwitch)
}

func (s *refreshScheduler) Event(gen int) {
	if gen != s.gen {
		return
	}
	s.dirty = true
	if s.debounce <= 0 || !s.visible || s.inFlight {
		return
	}
	s.arm()
}

func (s *refreshScheduler) Complete(gen int) {
	if gen != s.gen || !s.inFlight {
		return
	}
	s.inFlight = false
	if s.visible && s.pending {
		s.start(reasonImmediate)
		return
	}
	if s.visible && s.dirty && s.debounce > 0 {
		s.arm()
	}
}

func (s *refreshScheduler) Immediate(gen int) {
	if gen != s.gen {
		return
	}
	s.stopTimers()
	s.dirty = false
	if s.inFlight {
		s.pending = true
		return
	}
	s.start(reasonImmediate)
}

func (s *refreshScheduler) SetVisible(gen int, visible bool) {
	if gen != s.gen || s.visible == visible {
		return
	}
	if !visible {
		s.stopTimers()
		s.pending = false
		s.visible = false
		return
	}
	s.visible = true
	s.Immediate(gen)
}
