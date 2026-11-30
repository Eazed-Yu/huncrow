package session

import (
	"log/slog"
	"slices"
	"sync"
	"time"
)

// Saver debounces session writes and is safe for concurrent use.
type Saver struct {
	mu         sync.Mutex
	dir        string
	delay      time.Duration
	timer      *time.Timer
	generation uint64
	pending    *State
	closed     bool
}

// NewSaver creates a Saver. A zero delay defaults to one second.
func NewSaver(dir string, delay time.Duration) *Saver {
	if delay == 0 {
		delay = time.Second
	}
	return &Saver{dir: dir, delay: delay}
}

// Update snapshots st and schedules it to be saved after the debounce delay.
// The caller may change st's slices after Update returns.
func (s *Saver) Update(st State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	st.Tabs = slices.Clone(st.Tabs)
	st.Expanded = slices.Clone(st.Expanded)
	s.pending = &st
	s.stopTimerLocked()
	s.generation++
	generation := s.generation
	s.timer = time.AfterFunc(s.delay, func() {
		if err := s.flushTimer(generation); err != nil {
			slog.Error("save session", "error", err)
		}
	})
}

// Flush saves the pending snapshot immediately. A failed write leaves it pending.
func (s *Saver) Flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.flushLocked()
}

// Close stops accepting updates and flushes the pending snapshot.
func (s *Saver) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return s.flushLocked()
}

func (s *Saver) flushTimer(generation uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timer == nil || generation != s.generation {
		return nil
	}
	return s.flushLocked()
}

func (s *Saver) flushLocked() error {
	s.stopTimerLocked()
	if s.pending == nil {
		return nil
	}
	// The lock serializes writes with updates and other flushes.
	if err := Save(s.dir, *s.pending); err != nil {
		return err
	}
	s.pending = nil
	return nil
}

func (s *Saver) stopTimerLocked() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}
