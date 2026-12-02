package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/settings"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

// gitAutoFetchState carries pauses across interval changes. Git writes may
// finish on workers after the old repository has closed.
type gitAutoFetchState struct {
	mu       sync.Mutex
	fetcher  *gitx.AutoFetcher
	interval time.Duration
	writes   int
	// Changed only on the main thread when replacing the scheduler.
	generation uint64
}

func (s *gitAutoFetchState) pauseWrite() func() {
	if s == nil {
		return func() {}
	}
	s.mu.Lock()
	s.writes++
	if s.fetcher != nil {
		s.fetcher.Pause()
	}
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.writes--
		if s.fetcher != nil {
			s.fetcher.Resume()
		}
	}
}

func (s *gitAutoFetchState) reconfigure(interval time.Duration, enabled bool, fetch func(context.Context) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fetcher == nil || s.interval != interval {
		s.stopLocked()
		s.interval = interval
		s.fetcher = gitx.NewAutoFetcher(interval, fetch)
		for range s.writes {
			s.fetcher.Pause()
		}
	}
	s.fetcher.SetEnabled(enabled)
}

func (s *gitAutoFetchState) stopLocked() {
	if s.fetcher != nil {
		s.fetcher.Close()
		s.fetcher = nil
	}
}

func (s *gitAutoFetchState) stop() {
	if s != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.stopLocked()
	}
}

func (s *gitAutoFetchState) last() (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fetcher != nil {
		return s.fetcher.Last()
	}
	return time.Time{}, nil
}

func gitAutoFetchInterval(repoOpen, trusted bool, s settings.Settings) time.Duration {
	if !repoOpen || !trusted {
		return 0
	}
	return time.Duration(min(max(s.GitAutoFetchPeriod, settings.MinGitAutoFetchPeriod), settings.MaxGitAutoFetchPeriod)) * time.Second
}

func (w *Workbench) syncGitAutoFetch() {
	g := &w.git
	interval := gitAutoFetchInterval(g.repo != nil, w.trust.ctx != nil && w.trust.ctx.Err() == nil, w.set)
	if interval == 0 {
		g.autoFetch.stop()
		g.autoFetch = nil
		return
	}
	if g.autoFetch == nil {
		g.autoFetch = &gitAutoFetchState{}
	}
	gen, repo, state := g.gen, g.repo, g.autoFetch
	if state.fetcher == nil || state.interval != interval {
		state.generation++
	}
	fetchGen := state.generation
	state.reconfigure(interval, w.set.GitAutoFetch, func(ctx context.Context) error {
		err := repo.Fetch(ctx, gitx.RemoteOptions{AllRemotes: true}, nil)
		if ctx.Err() == nil {
			w.update(func() {
				if g.gen != gen || g.autoFetch != state || state.generation != fetchGen {
					return
				}
				if err == nil {
					w.refreshGit()
					if w.branches.open {
						w.loadBranches()
					}
				} else if g.sched != nil {
					// The scheduler redraws after AutoFetcher records the failure.
					g.sched.Focused()
				}
			})
		}
		return err
	})
}

func (w *Workbench) statusGit(c *ui.Context, p *theme.Palette) {
	g := &w.git
	if g.repo == nil || !g.loaded {
		return
	}
	name := nonempty(w.repoBranchEntryLabel(branchDisplayLabel(g.status)), locales.ViewGit())
	button := statusButton(c.Key("status-git"), p, locales.ViewGit(), "", func() {
		ui.Icon(c, icons.Branch).FontSize(theme.IconSmall)
		ui.Text(c, name).SingleLine().MaxWidth(theme.MenuMinWidth)
	}).OnClick(func() { w.showView(viewGit) })
	tip := locales.ViewGit()
	if g.autoFetch != nil {
		when, err := g.autoFetch.last()
		if !when.IsZero() && !errors.Is(err, context.Canceled) {
			local := historyDisplayDate(when)
			tip = locales.GitAutoFetchLast(local)
			if err != nil {
				tip = locales.GitAutoFetchLastFailed(local, shortMessage(err))
				if errors.Is(err, gitx.ErrAuthRequired) {
					tip += "\n" + locales.GitAutoFetchAuthHint()
				}
			}
		}
	}
	gitOverlayTooltip(c.Key("status-git-tooltip"), p, button, tip)
}
