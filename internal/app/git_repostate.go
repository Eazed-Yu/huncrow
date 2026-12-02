package app

import (
	"context"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/workspace"
	"github.com/Licoy/huncrow/locales"
)

// repoState holds the state and background pipeline of one open Git
// repository. Its methods run on the main thread, except seq and historyDirty,
// which background workers update atomically.
type repoState struct {
	target gitx.DiscoveredRepo
	repo   *gitx.Repo
	// gen orders repository lifetimes and invalidates stale results when a
	// repository closes; ctx is canceled as it closes.
	gen     uint64
	ctx     context.Context
	cancel  context.CancelFunc
	sched   *gitx.Scheduler
	seq     atomic.Uint64
	applied uint64
	closed  bool

	// wsRoot is the folder open, as the workbench names its files; real
	// the repository's root, as Git names it; sub where wsRoot is in the
	// repository ("." when wsRoot is the repo root or contains the repo);
	// repoRel where the repository is in wsRoot in slash form ("" or "."
	// when the repository contains or equals wsRoot).
	wsRoot, real, sub, repoRel string

	fileHosting  editorGitHosting
	treeTracking gitTracking
	stash        gitStashViewState
	status       gitx.Status
	loaded       bool
	rebaseOnto   string
	last         gitx.Commit
	hasLast      bool
	// readErr is why the status last failed to read.
	readErr string
	// marks are the changed files by their paths; dirs the folders with
	// changes in them; byRel the files by their paths in the repository.
	marks               map[string]gitMark
	dirs                map[string]markKind
	byRel               map[string]gitx.FileStatus
	conflictFiles       []gitx.FileStatus
	conflictUnavailable map[string]string
	trackedFiles        []gitx.FileStatus
	untrackedFiles      []gitx.FileStatus
	// staged counts the files staged, tracked those of the changes that
	// Git tracks (which committing all takes), conflicts those
	// conflicting.
	staged, tracked, conflicts int
	// headRead tells that the gutters' bases are of the HEAD of the
	// status, head.
	headRead bool
	head     string

	submodules         []gitx.Submodule
	submodulesGen      uint64
	submodulesCancel   context.CancelFunc
	submodulesLoaded   bool
	submodulesDirty    bool
	submodulesHead     string
	submodulesHasHead  bool
	submodulesGitMod   string
	submodulesEntrySig string

	// pending are the files whose staging runs; busy tells that a
	// commit, a discard, an undo or a checkout runs; remote is an
	// exchange with the remote under way.
	pending   map[string]bool
	busy      bool
	remote    *remoteOp
	autoFetch *gitAutoFetchState

	// historyDirty signals that non-index Git metadata changed for this
	// repository since its last applied status.
	historyDirty atomic.Bool
}

// repoStateKey normalizes a repository root path according to fsutil.EqualPath
// semantics so repos map keys match case-insensitively on macOS and Windows.
func repoStateKey(root string) string {
	if root == "" {
		return ""
	}
	clean := filepath.Clean(root)
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return strings.ToLower(clean)
	}
	return clean
}

func newPlaceholderRepoState(gen, submodulesGen uint64) *repoState {
	return &repoState{
		gen:           gen,
		submodulesGen: submodulesGen,
		closed:        true,
		pending:       map[string]bool{},
	}
}

func (g *gitState) init() {
	if g.repoState == nil {
		g.repoState = newPlaceholderRepoState(0, 0)
	}
	if g.repos == nil {
		g.repos = map[string]*repoState{}
	}
}

func (g *gitState) allocGen() uint64 {
	if g.repoState != nil && g.nextGen < g.repoState.gen {
		g.nextGen = g.repoState.gen
	}
	g.nextGen++
	return g.nextGen
}

func (g *gitState) isActiveRepoState(rs *repoState) bool {
	return rs != nil && g.repoState == rs
}

func (g *gitState) repoValid(rs *repoState, gen uint64) bool {
	return rs != nil && rs.gen == gen
}

func (g *gitState) repoIsCurrent(rs *repoState, gen uint64) bool {
	return rs != nil && g.repoState == rs && rs.gen == gen
}

func (g *gitState) openRepoStates() []*repoState {
	out := make([]*repoState, 0, len(g.repos)+1)
	seenCurrent := false
	for _, rs := range g.repos {
		if rs == nil || rs.closed {
			continue
		}
		if rs == g.repoState {
			seenCurrent = true
		}
		out = append(out, rs)
	}
	if !seenCurrent && g.repoState != nil && (g.repoState.repo != nil || g.repoState.sched != nil) {
		out = append(out, g.repoState)
	}
	return out
}

func (rs *repoState) key() string {
	root := rs.real
	if root == "" && rs.repo != nil {
		root = rs.repo.Root()
	}
	if root == "" {
		root = rs.target.Root
	}
	return repoStateKey(root)
}

// read reads the status and the last commit of repo. It runs in the
// background.
func (rs *repoState) read(ctx context.Context, repo *gitx.Repo) statusResult {
	r := statusResult{seq: rs.seq.Add(1)}
	r.st, r.err = repo.Status(ctx)
	if r.err == nil {
		r.last, r.lastErr = repo.LastCommit(ctx)
		if op := r.st.Operation; op.Kind == gitx.OpRebase && op.Onto != "" {
			branches, err := repo.Branches(ctx)
			r.rebaseOnto, r.rebaseRefsErr = rebaseOntoLabel(op.Onto, branches), err
		}
	}
	return r
}

// pathAnchor returns the matching workbench-space directory wsBase and
// repository-relative slash prefix repoBase that denote the same directory on
// disk, unifying both containment relationships:
//   - workspace inside or equal to repository: (wsRoot, sub)
//   - repository strictly inside workspace:    (wsRoot/repoRel, ".")
func (rs *repoState) pathAnchor() (wsBase, repoBase string) {
	if rs.wsRoot == "" {
		return "", "."
	}
	if rs.repoRel != "" && rs.repoRel != "." {
		return filepath.Join(rs.wsRoot, filepath.FromSlash(rs.repoRel)), "."
	}
	sub := rs.sub
	if sub == "" {
		sub = "."
	}
	return rs.wsRoot, sub
}

// forEachChildRepo calls fn for each initialized discovered repository whose
// root lies strictly inside rs.
func (rs *repoState) forEachChildRepo(discovered []gitx.DiscoveredRepo, fn func(wsRoot, realRoot, relInCurrent string) bool) {
	if len(discovered) == 0 {
		return
	}
	currentRel := rs.repoRel
	sub := rs.sub
	if sub == "" {
		sub = "."
	}
	for _, r := range discovered {
		if !r.Initialized || r.Rel == "" || r.Rel == "." {
			continue
		}
		var relInCurrent string
		if currentRel == "" || currentRel == "." {
			if sub == "." {
				relInCurrent = r.Rel
			} else {
				relInCurrent = sub + "/" + r.Rel
			}
		} else {
			rest, ok := cutRelPrefix(r.Rel, currentRel)
			if !ok || rest == "." {
				continue
			}
			relInCurrent = rest
		}
		childWS := ""
		if rs.wsRoot != "" {
			childWS = filepath.Join(rs.wsRoot, filepath.FromSlash(r.Rel))
		}
		if !fn(childWS, r.Root, relInCurrent) {
			return
		}
	}
}

func (rs *repoState) inChildRepo(discovered []gitx.DiscoveredRepo, path string, includeRoot bool) bool {
	matched := false
	rs.forEachChildRepo(discovered, func(childWS, childReal, _ string) bool {
		if rel, ok := relWithin(childWS, path); ok && (includeRoot || rel != ".") {
			matched = true
			return false
		}
		if rel, ok := relWithin(childReal, path); ok && (includeRoot || rel != ".") {
			matched = true
			return false
		}
		return true
	})
	return matched
}

func (rs *repoState) relInChildRepo(discovered []gitx.DiscoveredRepo, rel string, includeRoot bool) bool {
	matched := false
	rs.forEachChildRepo(discovered, func(_, _, childRel string) bool {
		if rest, ok := cutRelPrefix(rel, childRel); ok && (includeRoot || rest != ".") {
			matched = true
			return false
		}
		return true
	})
	return matched
}

// absPath is the path of rel, a path in the repository, as the workbench
// names it: in the folder open when it is in it, else in the repository.
func (rs *repoState) absPath(rel string) string {
	wsBase, repoBase := rs.pathAnchor()
	if wsBase != "" {
		if rest, ok := cutRelPrefix(rel, repoBase); ok {
			if rest == "." || rest == "" {
				return wsBase
			}
			return filepath.Join(wsBase, filepath.FromSlash(rest))
		}
	}
	if rs.repo != nil {
		if abs, err := rs.repo.Abs(rel); err == nil {
			return abs
		}
	}
	return filepath.Join(rs.real, filepath.FromSlash(rel))
}

// relPath is the path in rs of path, which the workbench names; false for one
// outside rs or inside a nested repository/submodule of rs.
func (rs *repoState) relPath(discovered []gitx.DiscoveredRepo, path string) (string, bool) {
	if rs.repo == nil {
		return "", false
	}
	if rs.inChildRepo(discovered, path, false) {
		return "", false
	}
	wsBase, repoBase := rs.pathAnchor()
	if rel, ok := relWithin(wsBase, path); ok {
		if repoBase == "." {
			return rel, true
		}
		if rel == "." {
			return repoBase, true
		}
		return repoBase + "/" + rel, true
	}
	if rel, err := rs.repo.Rel(path); err == nil && rel != "." {
		if rs.relInChildRepo(discovered, rel, false) {
			return "", false
		}
		return rel, true
	}
	return "", false
}

func (g *gitState) relPath(path string) (string, bool) {
	return g.repoState.relPath(g.discovery.Repos, path)
}

func (rs *repoState) changesAffectRepo(discovered []gitx.DiscoveredRepo, changes []workspace.Change) bool {
	gitDir := rs.absPath(".git")
	if rs.repo != nil {
		if rel, err := filepath.Rel(rs.real, rs.repo.GitDir()); err == nil && filepath.IsLocal(rel) {
			gitDir = rs.absPath(filepath.ToSlash(rel))
		}
	}
	wsBase, _ := rs.pathAnchor()
	for _, ch := range changes {
		if ch.Op == workspace.Degraded {
			continue
		}
		if ch.Op == workspace.Hint {
			if rs.hintAffectsRepo(discovered, ch.Path, wsBase, gitDir) {
				return true
			}
			continue
		}
		for _, p := range []string{ch.Path, ch.OldPath} {
			if p == "" {
				continue
			}
			if rs.pathChangeAffectsRepo(discovered, p, wsBase, gitDir) {
				return true
			}
		}
	}
	return false
}

func (g *gitState) changesAffectRepo(changes []workspace.Change) bool {
	return g.repoState.changesAffectRepo(g.discovery.Repos, changes)
}

func (rs *repoState) pathChangeAffectsRepo(discovered []gitx.DiscoveredRepo, p, wsBase, gitDir string) bool {
	if _, inGit := relWithin(gitDir, p); inGit {
		return false
	}
	inCurrent := false
	if wsBase != "" {
		_, inCurrent = relWithin(wsBase, p)
	}
	if !inCurrent && rs.real != "" {
		_, inCurrent = relWithin(rs.real, p)
	}
	if !inCurrent {
		return false
	}
	return !rs.inChildRepo(discovered, p, true)
}

func (rs *repoState) hintAffectsRepo(discovered []gitx.DiscoveredRepo, dir, wsBase, gitDir string) bool {
	if dir == "" {
		return false
	}
	if _, inGit := relWithin(gitDir, dir); inGit {
		return false
	}
	for _, base := range []string{wsBase, rs.real} {
		if base == "" {
			continue
		}
		if _, anc := relWithin(dir, base); anc {
			return true
		}
		if _, sub := relWithin(base, dir); sub {
			return !rs.inChildRepo(discovered, dir, true)
		}
	}
	return false
}

func (rs *repoState) changesAffectGitmodules(discovered []gitx.DiscoveredRepo, changes []workspace.Change) bool {
	if rs.repo == nil {
		return false
	}
	gitDir := rs.absPath(".git")
	if rel, err := filepath.Rel(rs.real, rs.repo.GitDir()); err == nil && filepath.IsLocal(rel) {
		gitDir = rs.absPath(filepath.ToSlash(rel))
	}
	wsBase, _ := rs.pathAnchor()
	for _, ch := range changes {
		if ch.Op == workspace.Degraded {
			continue
		}
		for _, p := range []string{ch.Path, ch.OldPath} {
			if p != "" && filepath.Base(p) == ".gitmodules" && rs.pathChangeAffectsRepo(discovered, p, wsBase, gitDir) {
				return true
			}
		}
	}
	return false
}

func (rs *repoState) writeBlocked() bool {
	return rs.busy || rs.remote != nil || len(rs.pending) != 0
}

func (rs *repoState) integrationBlocked() bool {
	return rs.status.Operation.Kind != gitx.OpNone
}

func (rs *repoState) submoduleActionDisabled() (bool, string) {
	if rs.remote != nil && rs.remote.kind == remoteSubmoduleUpdate {
		return true, locales.GitSubmoduleUpdating()
	}
	if rs.writeBlocked() {
		return true, locales.GitSubmoduleWriteInProgress()
	}
	return false, ""
}

func (rs *repoState) operationStatus() (title, subject string) {
	status := rs.status
	if status.Operation.Kind == gitx.OpRebase && rs.rebaseOnto != "" {
		status.Operation.Onto = rs.rebaseOnto
	}
	return operationStatus(status)
}

// allStaged tells whether every change but the conflicts is staged, which
// makes the summary's button unstage them all.
func (rs *repoState) allStaged() bool {
	for _, f := range rs.status.Files {
		if !f.Conflict && checkOf(f) != ui.CheckOn {
			return false
		}
	}
	return len(rs.status.Files) > rs.conflicts
}

// indexStatusData updates rs's marks, directory marks, lookup table, counts,
// and categorized file slices from rs.status.Files.
func (rs *repoState) indexStatusData() {
	files := slices.Clone(rs.status.Files)
	slices.SortFunc(files, func(a, b gitx.FileStatus) int { return strings.Compare(a.Path, b.Path) })
	rs.marks = make(map[string]gitMark, len(files))
	rs.dirs = map[string]markKind{}
	rs.byRel = make(map[string]gitx.FileStatus, len(files))
	rs.staged, rs.tracked, rs.conflicts = 0, 0, 0
	rs.conflictFiles = rs.conflictFiles[:0]
	rs.trackedFiles = rs.trackedFiles[:0]
	rs.untrackedFiles = rs.untrackedFiles[:0]
	wsRoot := ""
	if rs.wsRoot != "" {
		wsRoot = filepath.Clean(rs.wsRoot)
	}
	for _, f := range files {
		m := markOf(f)
		abs := rs.absPath(f.Path)
		rs.marks[abs] = m
		rs.byRel[f.Path] = f
		for d := filepath.Dir(abs); wsRoot != "" && inside(d, wsRoot) && d != wsRoot; {
			switch old, ok := rs.dirs[d]; {
			case !ok, old == m.kind:
				rs.dirs[d] = m.kind
			case old == markConflict:
			case m.kind == markConflict:
				rs.dirs[d] = markConflict
			default:
				rs.dirs[d] = markModified
			}
			parent := filepath.Dir(d)
			if parent == d {
				break
			}
			d = parent
		}
		switch {
		case f.Conflict:
			rs.conflicts++
			rs.conflictFiles = append(rs.conflictFiles, f)
		case f.Index == '?':
			rs.untrackedFiles = append(rs.untrackedFiles, f)
		default:
			rs.tracked++
			if f.Index != '.' {
				rs.staged++
			}
			rs.trackedFiles = append(rs.trackedFiles, f)
		}
	}
}

// rebuildStatusView rebuilds the Git view's flattened rows and change tree
// rows from the active repository's indexed status.
func (g *gitState) rebuildStatusView() {
	g.rows = g.rows[:0]
	for _, grp := range []struct {
		title    string
		conflict bool
		files    []gitx.FileStatus
	}{
		{locales.GitGroupConflicts(), true, g.conflictFiles},
		{locales.GitGroupTracked(), false, g.trackedFiles},
		{locales.GitGroupUntracked(), false, g.untrackedFiles},
	} {
		if len(grp.files) > 0 {
			g.rows = append(g.rows, gitRow{group: grp.title, conflict: grp.conflict})
			for _, f := range grp.files {
				g.rows = append(g.rows, gitRow{file: f})
			}
		}
	}
	g.changesSelection.retain(g.byRel)
	g.rebuildChangeRows()
}

// updateRepo runs fn on the main thread only if rs still holds gen.
func (w *Workbench) updateRepo(rs *repoState, gen uint64, fn func()) {
	w.update(func() {
		if w.git.repoValid(rs, gen) {
			fn()
		}
	})
}

// updateCurrentRepo runs fn on the main thread only if rs is still the active
// repository and still holds gen.
func (w *Workbench) updateCurrentRepo(rs *repoState, gen uint64, fn func()) {
	w.update(func() {
		if w.git.repoIsCurrent(rs, gen) {
			fn()
		}
	})
}

// openRepoState allocates a new repoState with its own generation, context,
// scheduler, and Git-directory watcher, and registers it in w.git.repos.
func (w *Workbench) openRepoState(target gitx.DiscoveredRepo, repo *gitx.Repo, root, real, sub, repoRel string) *repoState {
	g := &w.git
	g.init()
	parentCtx := w.trust.ctx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithCancel(parentCtx)
	rs := &repoState{
		target:  target,
		repo:    repo,
		gen:     g.allocGen(),
		ctx:     ctx,
		cancel:  cancel,
		wsRoot:  root,
		real:    real,
		sub:     sub,
		repoRel: repoRel,
		pending: map[string]bool{},
	}
	gen := rs.gen
	if repo != nil {
		rs.sched = gitx.NewScheduler(func(sctx context.Context) {
			res := rs.read(sctx, repo)
			if sctx.Err() != nil {
				return
			}
			w.updateRepo(rs, gen, func() {
				w.applyStatus(rs, res)
			})
		})
		w.watchGitDir(rs)
	}
	if key := rs.key(); key != "" {
		if old := g.repos[key]; old != nil && old != rs {
			w.closeRepoState(old)
		}
		g.repos[key] = rs
	}
	return rs
}

// closeRepoState stops all background activity belonging to rs, invalidates
// its generation, marks it closed, and removes it from w.git.repos.
func (w *Workbench) closeRepoState(rs *repoState) {
	if rs == nil {
		return
	}
	g := &w.git
	key := rs.key()
	rs.closed = true
	rs.gen = g.allocGen()
	rs.autoFetch.stop()
	rs.autoFetch = nil
	if g.commitEditor.repo == rs || g.repoState == rs {
		g.commitEditor.closeRepo()
	}
	if rs.sched != nil {
		rs.sched.Close()
		rs.sched = nil
	}
	if rs.cancel != nil {
		rs.cancel()
		rs.cancel = nil
	}
	rs.repo, rs.loaded, rs.hasLast = nil, false, false
	rs.fileHosting = editorGitHosting{}
	rs.treeTracking = gitTracking{}
	rs.stash = gitStashViewState{}
	rs.status, rs.last, rs.readErr, rs.rebaseOnto = gitx.Status{}, gitx.Commit{}, "", ""
	rs.conflictUnavailable = nil
	rs.marks, rs.dirs, rs.byRel = nil, nil, nil
	rs.conflictFiles, rs.trackedFiles, rs.untrackedFiles = nil, nil, nil
	rs.staged, rs.tracked, rs.conflicts = 0, 0, 0
	rs.headRead, rs.head = false, ""
	rs.submodulesGen++
	if rs.submodulesCancel != nil {
		rs.submodulesCancel()
		rs.submodulesCancel = nil
	}
	rs.submodules = nil
	rs.submodulesLoaded = false
	rs.submodulesDirty = false
	rs.submodulesHead = ""
	rs.submodulesHasHead = false
	rs.submodulesGitMod = ""
	rs.submodulesEntrySig = ""
	rs.pending = map[string]bool{}
	rs.busy, rs.remote = false, nil
	rs.historyDirty.Store(false)
	if key != "" && g.repos[key] == rs {
		delete(g.repos, key)
	}
	if w.form != nil && w.form.repoBound && (w.form.repo == rs || (w.form.repo == nil && g.repoState == rs)) {
		w.form = nil
	}
}

// activateRepoState makes rs the active repository embedded in w.git.
func (w *Workbench) activateRepoState(rs *repoState) {
	g := &w.git
	g.init()
	if rs == nil {
		g.repoState = newPlaceholderRepoState(g.allocGen(), 0)
		return
	}
	g.repoState = rs
}

// clearGitViewState resets shared Git view state when the active repository is
// closed or switched.
func (w *Workbench) clearGitViewState() {
	g := &w.git
	g.opening = false
	g.activeRepo, g.hasActiveRepo = gitx.DiscoveredRepo{}, false
	g.opMsg, g.conflictDialog = "", nil
	g.mergeLoading = ""
	g.rows = nil
	g.changesRows = [3][]gitChangeRow{}
	g.changesSelection = gitChangeSelection{}
	g.changesFocused = false
	g.changesCounts = nil
	g.changesCountSeq++
	if g.changesCancel != nil {
		g.changesCancel()
		g.changesCancel = nil
	}
	w.gitGutter = nil
	g.conflictList.ScrollTo(0, ui.Start)
	g.trackedList.ScrollTo(0, ui.Start)
	g.untrackedList.ScrollTo(0, ui.Start)
	g.splitInit = false
	g.historyGen++
	g.history, g.historyGraph, g.graphRows = nil, nil, nil
	g.historyMore, g.historyLoaded, g.historyLoading, g.historyMoreBusy = false, false, false, false
	g.historyErr, g.historyKey = "", ""
	g.log = gitLogState{state: g.log.state}
	g.historyScroll.X, g.historyScroll.Y = 0, 0
	g.historyList.Key = nil
	g.historyList.ScrollTo(0, ui.Start)
	g.historyLocateHead = false
	g.locateHash = ""
	g.detailGen++
	g.expandedHash, g.detailLoading, g.detailErr = "", false, ""
	g.details = nil
	g.graphSplitInit = false
	w.branches = branchPicker{}
	for _, t := range w.tabs {
		if t.merge != nil {
			t.merge.saving = false
		}
		if t.st != nil {
			w.setBase(t, nil)
			t.baseHead = ""
			t.blame.open = false
			t.blame.reset(blameKey{})
			t.setBlameInlay(nil)
		}
		if d := t.diff; d != nil {
			switch d.mode {
			case diffCompare:
				if compare := d.comparison; compare.loading {
					compare.loading = false
					if compare.result.left == "" {
						compare.result.err = gitx.ErrNotRepo
					}
				}
			case diffCompareFile, diffRevisionWorking:
				if d.loading {
					d.loading = false
					d.err = locales.GitNotRepoTitle()
				}
			}
		}
	}
}

func (w *Workbench) closeAllRepos() {
	for _, rs := range slices.Clone(w.git.openRepoStates()) {
		if rs != w.git.repoState {
			w.closeRepoState(rs)
		}
	}
	w.closeRepo()
}
