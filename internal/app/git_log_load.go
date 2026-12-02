package app

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

func (w *Workbench) gitLogRepo() *repoState {
	s := &w.git.log
	if s.repo != nil {
		if w.git.repoValid(s.repo, s.repoGen) && s.repo.repo != nil {
			return s.repo
		}
		return nil
	}
	return w.git.repoState
}

func (w *Workbench) bindGitLogRepo(rs *repoState) {
	s := &w.git.log
	if rs == nil || rs == w.git.repoState {
		if s.repo != nil {
			s.repo, s.repoGen = nil, 0
			s.commits, s.graph, s.pinned, s.exact = nil, nil, nil, nil
			s.metadata = gitLogMetadata{}
			s.detailHash, s.detailError, s.detail = "", "", gitx.CommitDetail{}
			s.pushed = nil
			s.dirty = true
		}
		return
	}
	if s.repo == rs && s.repoGen == rs.gen {
		return
	}
	s.repo, s.repoGen = rs, rs.gen
	s.commits, s.graph, s.pinned, s.exact = nil, nil, nil, nil
	s.selected.Clear()
	s.metadata = gitLogMetadata{}
	s.detailGeneration++
	s.detailHash, s.detailError, s.detail = "", "", gitx.CommitDetail{}
	s.historyDiff = nil
	s.pushed = nil
	s.dirty = true
}

func (w *Workbench) updateGitLogRepo(rs *repoState, gen uint64, fn func()) {
	w.updateRepo(rs, gen, func() {
		if w.gitLogRepo() == rs {
			fn()
		}
	})
}

func (w *Workbench) showGitLog() {
	rs := w.gitLogRepo()
	if rs == nil || rs.repo == nil {
		return
	}
	w.bottomOpen, w.section = true, sectionGitLog
	w.bottomHeight = max(w.bottomHeight, theme.GitLogPanelHeight)
	w.git.log.focusTable = true
}

func (w *Workbench) invalidateGitLog() {
	s := &w.git.log
	s.dirty = true
	s.menuKey, s.menuCheck, s.menuAction = "", nil, ""
	s.pushed = nil
	if w.bottomOpen && w.section == sectionGitLog && s.debounce.IsZero() {
		w.loadGitLog(true, false)
		w.loadGitLogMetadata()
	}
}

func (w *Workbench) gitLogFilterChanged() {
	s := &w.git.log
	s.debounce = time.Now().Add(gitLogDebounce)
	s.generation++
	if s.cancel != nil {
		s.cancel()
	}
	s.pinned, s.exact, s.jumpExact = nil, nil, false
}

func (w *Workbench) loadGitLog(reset, newFilter bool) {
	s := &w.git.log
	rs := w.gitLogRepo()
	if rs == nil || rs.repo == nil || (!reset && (s.loading || !s.more || s.err != "" || !s.debounce.IsZero())) {
		return
	}
	if reset {
		s.dirty = false
	}
	s.debounce = time.Time{}
	opts, err := gitLogOptions(s.state, time.Now())
	if err != nil {
		s.err, s.loading, s.loaded = err.Error(), false, true
		return
	}
	s.generation++
	if s.cancel != nil {
		s.cancel()
	}
	parentCtx := rs.ctx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithCancel(parentCtx)
	s.cancel = cancel
	repo, gen, seq := rs.repo, rs.gen, s.generation
	opts.Limit = gitHistoryPageSize
	var selected []string
	if !reset {
		opts.Skip = s.offset
	} else if !newFilter {
		opts.Limit = max(opts.Limit, s.offset)
		for hash := range s.selected.All() {
			if s.pinned == nil || s.pinned.Hash != hash {
				selected = append(selected, hash)
			}
		}
	}
	s.loading = true
	s.err = ""
	go func() {
		res, err := readGitLogPage(ctx, repo.Log, opts, selected)
		w.updateGitLogRepo(rs, gen, func() {
			if !s.accepts(gen, rs.gen, seq) {
				return
			}
			s.loading, s.loaded = false, true
			if err != nil {
				s.err = gitMessage(err)
				w.logf(outputGit, true, locales.OutputGitCommandFailed("log", s.err))
				return
			}
			s.appliedFollowPath = ""
			if opts.Follow {
				s.appliedFollowPath = opts.Paths[0]
			}
			s.applyPage(res, reset, newFilter)
			if s.jumpExact {
				s.jumpExact = false
				if s.exact != nil {
					w.selectGitLogCommit(*s.exact)
				}
			}
			w.loadGitLogPushed(rs, ctx, seq, gen)
		})
	}()
}

// During a history refresh, a selected commit may move beyond the old page
// boundary. Continue until it is found or no longer belongs to these filters.
func readGitLogPage(ctx context.Context, read func(context.Context, gitx.LogOptions) (gitx.LogResult, error), opts gitx.LogOptions, selected []string) (gitx.LogResult, error) {
	result, err := read(ctx, opts)
	if err != nil || !result.HasMore || len(selected) == 0 {
		return result, err
	}
	pending := make(map[string]bool, len(selected))
	for _, hash := range selected {
		pending[hash] = true
	}
	for _, cm := range result.Commits {
		delete(pending, cm.Hash)
	}
	start := opts.Skip
	for result.HasMore && len(pending) > 0 {
		opts.Skip = start + len(result.Commits)
		page, err := read(ctx, opts)
		if err != nil {
			return gitx.LogResult{}, err
		}
		for _, cm := range page.Commits {
			delete(pending, cm.Hash)
		}
		result.Commits = append(result.Commits, page.Commits...)
		result.HasMore = page.HasMore
	}
	return result, nil
}

func (s *gitLogState) accepts(repoGen, currentRepo, generation uint64) bool {
	return repoGen == currentRepo && s.generation == generation
}

func (s *gitLogState) applyPage(res gitx.LogResult, reset, newFilter bool) {
	if reset {
		s.offset = 0
		s.commits = nil
	}
	s.offset += len(res.Commits)
	seen := make(map[string]bool, len(s.commits))
	for _, cm := range s.commits {
		seen[cm.Hash] = true
	}
	s.commits = slices.Clone(s.commits)
	for _, cm := range res.Commits {
		if !seen[cm.Hash] {
			s.commits = append(s.commits, cm)
			seen[cm.Hash] = true
		}
	}
	s.exact, s.more = res.Exact, res.HasMore
	if reset {
		for hash := range s.selected.All() {
			if !seen[hash] && (s.pinned == nil || s.pinned.Hash != hash) {
				s.selected.Remove(hash)
			}
		}
		if newFilter {
			s.scrollMode, s.scrollHash = gitLogScrollTop, ""
		} else if s.scrollMode == gitLogScrollNone {
			s.scrollMode = gitLogScrollRefresh
		}
	}
	s.graph = gitx.BuildGraph(s.commits)
	s.graphWidth = theme.GitGraphPadLeft + theme.GitGraphLaneWidth
	for _, row := range s.graph {
		s.graphWidth = min(theme.GitLogMaxGraphWidth, max(s.graphWidth, theme.GitGraphPadLeft+float32(row.MaxLane+1)*theme.GitGraphLaneWidth))
	}
}

// A refresh uses the keys and offset from the last layout, which remain
// available while the table is hidden or several refreshes finish together.
func (s *gitLogState) scrollTarget(rows []gitx.LogCommit, first, last int) int {
	hash := s.scrollHash
	target := 0
	if s.scrollMode == gitLogScrollRefresh && s.scroll.Y > 0 && last >= first && s.list.Key != nil {
		hash = s.list.Key(first).(string)
		target = min(first, len(rows)-1)
	}
	if hash != "" {
		if i := slices.IndexFunc(rows, func(cm gitx.LogCommit) bool { return cm.Hash == hash }); i >= 0 {
			return i
		}
	}
	return target
}

func (w *Workbench) loadGitLogPushed(rs *repoState, ctx context.Context, seq, gen uint64) {
	if rs == nil || rs.repo == nil {
		return
	}
	s, repo := &w.git.log, rs.repo
	var hashes []string
	for _, cm := range s.commits {
		if _, known := s.pushed[cm.Hash]; !known {
			hashes = append(hashes, cm.Hash)
		}
	}
	if len(hashes) == 0 {
		return
	}
	go func() {
		pushed, err := repo.Pushed(ctx, hashes...)
		w.updateGitLogRepo(rs, gen, func() {
			if !s.accepts(gen, rs.gen, seq) {
				return
			}
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					w.logf(outputGit, true, locales.OutputGitCommandFailed("pushed", gitMessage(err)))
				}
				return
			}
			if s.pushed == nil {
				s.pushed = map[string]bool{}
			}
			for hash, value := range pushed {
				s.pushed[hash] = value
			}
		})
	}()
}

func (w *Workbench) loadGitLogMetadata() {
	s := &w.git.log
	rs := w.gitLogRepo()
	if rs == nil || rs.repo == nil {
		return
	}
	repo, ctx, gen := rs.repo, rs.ctx, rs.gen
	if ctx == nil {
		ctx = context.Background()
	}
	s.metadataGeneration++
	seq := s.metadataGeneration
	go func() {
		m, errs := readGitLogMetadata(ctx, repo)
		w.updateGitLogRepo(rs, gen, func() {
			if seq != s.metadataGeneration {
				return
			}
			s.metadata = m
			for _, err := range errs {
				if err != nil && !errors.Is(err, context.Canceled) {
					w.logf(outputGit, true, locales.OutputGitCommandFailed("refs", gitMessage(err)))
				}
			}
		})
	}()
}

func readGitLogMetadata(ctx context.Context, repo *gitx.Repo) (gitLogMetadata, []error) {
	var m gitLogMetadata
	var errs [5]error
	m.branches, errs[0] = repo.Branches(ctx)
	m.tags, errs[1] = repo.Tags(ctx)
	m.authors, errs[2] = repo.Authors(ctx, 0)
	id, err := repo.Identity(ctx)
	m.email, errs[3] = id.Email, err
	m.remotes, err = repo.Remotes(ctx)
	errs[4] = err
	return m, errs[:]
}
