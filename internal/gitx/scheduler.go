package gitx

import (
	"context"
	"sync"
	"time"
)

const workspaceDebounce = 300 * time.Millisecond

// Scheduler coalesces Git refresh notifications and can be called concurrently.
type Scheduler struct {
	mu         sync.Mutex
	ctx        context.Context
	cancel     context.CancelFunc
	refresh    func(context.Context)
	timer      *time.Timer
	generation uint64
	pending    bool
	running    bool
}

// NewScheduler creates a scheduler. It runs refresh asynchronously and passes
// a context that is cancelled on Close.
func NewScheduler(refresh func(ctx context.Context)) *Scheduler {
	ctx, cancel := context.WithCancel(context.Background())
	return &Scheduler{ctx: ctx, cancel: cancel, refresh: refresh}
}

// WorkspaceChanged requests a refresh after the workspace has been quiet for
// 300 ms. An earlier refresh can cover the change.
func (s *Scheduler) WorkspaceChanged() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return
	}
	s.stopTimer()
	s.generation++
	generation := s.generation
	s.timer = time.AfterFunc(workspaceDebounce, func() { s.workspaceReady(generation) })
}

// GitDirChanged requests a refresh without a debounce delay.
func (s *Scheduler) GitDirChanged() {
	s.request()
}

// Focused requests a refresh without a debounce delay.
func (s *Scheduler) Focused() {
	s.request()
}

// Close cancels the active refresh and drops pending requests. It can be called
// from refresh itself and does not wait for a refresh that has been selected to
// run.
func (s *Scheduler) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancel()
	s.stopTimer()
	s.pending = false
}

func (s *Scheduler) workspaceReady(generation uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timer == nil || generation != s.generation {
		return
	}
	s.timer = nil
	s.requestLocked()
}

func (s *Scheduler) stopTimer() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}

func (s *Scheduler) request() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() == nil {
		s.requestLocked()
	}
}

func (s *Scheduler) requestLocked() {
	s.pending = true
	if !s.running {
		s.running = true
		go s.run()
	}
}

func (s *Scheduler) run() {
	for s.beginRefresh() {
		if s.ctx.Err() == nil {
			s.refresh(s.ctx)
		}
	}
}

func (s *Scheduler) beginRefresh() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.pending {
		s.running = false
		return false
	}
	s.pending = false
	// This refresh covers workspace changes received before it was selected.
	s.stopTimer()
	return true
}
