package app

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/fsutil"
	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/session"
	"github.com/Licoy/huncrow/internal/workspace"
	"github.com/Licoy/huncrow/locales"
)

// gitDownloadURL is Git's download page, which the Git view offers when
// Git is not installed.
const gitDownloadURL = "https://git-scm.com/downloads"

// progressInterval is how often the progress of a push, pull or fetch
// shows anew.
const progressInterval = 80 * time.Millisecond

// gitHistoryPageSize is how many commits each page of the Git graph loads.
const gitHistoryPageSize = 100

// gitGraphRowKind identifies the kind of flattened row in the Git graph list.
type gitGraphRowKind uint8

const (
	graphRowCommit gitGraphRowKind = iota
	graphRowDetailLoading
	graphRowDetailError
	graphRowDetailMeta
	graphRowDetailFile
	graphRowLoadMore
)

// gitGraphRow is one row in the virtualized Git history graph list.
type gitGraphRow struct {
	kind      gitGraphRowKind
	commitIdx int
	hash      string
	file      gitx.CommitFile
}

// gitFailure is why the Git view shows no repository.
type gitFailure int

const (
	gitOK gitFailure = iota
	// gitMissing: Git is not installed, or not at the path the settings
	// give.
	gitMissing
	// gitTooOld: Git is older than 2.25.
	gitTooOld
	// gitNotRepo: the folder is no Git repository.
	gitNotRepo
	// gitBroken: Git failed to open the repository otherwise.
	gitBroken
)

// remoteKind is an exchange with the remote.
type remoteKind int

const (
	remotePush remoteKind = iota
	remotePull
	remoteFetch
	// remoteSync fetches, then pulls (fast-forward only).
	remoteSync
	remoteUpdate
	remoteSubmoduleUpdate
)

// remoteOp is an exchange with the remote under way: its last line of
// progress, and how to stop it.
type remoteOp struct {
	kind     remoteKind
	progress string
	cancel   context.CancelFunc
}

// markKind is how a file changed, as the tree and the Git view color it.
type markKind int

const (
	markNone markKind = iota
	// markAdded is a file added, or new and untracked.
	markAdded
	// markModified is a file modified or renamed, and a folder of
	// several kinds of changes.
	markModified
	markDeleted
	markConflict
)

// gitMark is how a file changed: its kind and its letter.
type gitMark struct {
	kind   markKind
	letter string
}

// gitRow is a row of the Git view's list: a group's title, or a file.
type gitRow struct {
	// group is the title of a group, "" for a file's row.
	group    string
	conflict bool
	file     gitx.FileStatus
}

// statusResult is the status read in the background: seq orders the
// reads, which apply only when newer than the last applied.
type statusResult struct {
	seq           uint64
	st            gitx.Status
	err           error
	last          gitx.Commit
	lastErr       error
	rebaseOnto    string
	rebaseRefsErr error
}

// gitState is the Git view's state: the repository of the folder open,
// the status last read, and what runs on it. Its methods run on the main
// thread, but for seq, which the reads take in the background.
type gitState struct {
	repo         *gitx.Repo
	blame        session.GitBlame
	fileHosting  editorGitHosting
	treeTracking gitTracking
	// failure tells why there is no repository, failMsg in Git's words.
	failure gitFailure
	failMsg string
	opening bool
	// gen orders the repositories opened, and stops the results of one
	// closed since; ctx is canceled as it closes.
	gen    uint64
	ctx    context.Context
	cancel context.CancelFunc
	sched  *gitx.Scheduler
	seq    atomic.Uint64
	// applied is the seq of the status shown.
	applied uint64

	// wsRoot is the folder open, as the workbench names its files; real
	// the repository's root, as Git names it; sub where wsRoot is in the
	// repository ("." when wsRoot is the repo root or contains the repo);
	// repoRel where the repository is in wsRoot in slash form ("" or "."
	// when the repository contains or equals wsRoot).
	wsRoot, real, sub, repoRel string

	// Multi-repository discovery and selection state. These fields persist
	// across closeRepo and are cleared when the workspace closes or trust is
	// revoked.
	discovery          gitx.Discovery
	discoverGen        uint64
	discovering        bool
	discoverCancel     context.CancelFunc
	discoverTimer      *time.Timer
	activeRepo         gitx.DiscoveredRepo
	hasActiveRepo      bool
	savedRepo          string
	reposHintDismissed bool

	stash      gitStashViewState
	status     gitx.Status
	loaded     bool
	rebaseOnto string
	last       gitx.Commit
	hasLast    bool
	// readErr is why the status last failed to read.
	readErr string
	// marks are the changed files by their paths; dirs the folders with
	// changes in them; byRel the files by their paths in the repository.
	marks               map[string]gitMark
	dirs                map[string]markKind
	byRel               map[string]gitx.FileStatus
	rows                []gitRow
	conflictFiles       []gitx.FileStatus
	conflictDialog      *gitConflictDialog
	conflictUnavailable map[string]string
	mergeRead           uint64
	mergeLoading        string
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
	pending map[string]bool
	busy    bool
	remote  *remoteOp

	// msg is the commit message; focusMsg asks for its box's focus.
	msg           string
	opMsg         string
	msgInput      ui.Handle
	focusMsg      bool
	commitOptions session.GitCommit
	commitEditor  commitEditorState
	autoFetch     *gitAutoFetchState

	// Section viewports and resizable split state.
	changesTree        bool
	changesCollapsed   map[string]bool
	changesRows        [3][]gitChangeRow
	changesSelection   gitChangeSelection
	changesFocused     bool
	changesCounts      map[string]gitLineCount
	changesCountSeq    uint64
	changesCancel      context.CancelFunc
	conflictList       ui.ListState
	trackedList        ui.ListState
	untrackedList      ui.ListState
	conflictCollapsed  bool
	trackedCollapsed   bool
	untrackedCollapsed bool
	trackedRatio       float32
	trackedPx          float32
	splitArea          ui.Handle
	splitInit          bool

	// Commit history graph state.
	historyScope      gitx.LogScope
	historyShownScope gitx.LogScope
	history           []gitx.LogCommit
	historyGraph      []gitx.GraphRow
	historyMore       bool
	historyLoaded     bool
	historyLoading    bool
	historyMoreBusy   bool
	historyErr        string
	historyKey        string
	historyDirty      atomic.Bool
	log               gitLogState
	historyGen        uint64
	historyList       ui.ListState
	historyScroll     ui.ScrollState
	historyLocateHead bool
	locateHash        string
	skipUpdateDialog  bool

	// Expanded commit inspection state.
	expandedHash  string
	detailLoading bool
	detailErr     string
	detailGen     uint64
	details       map[string]gitx.CommitDetail
	graphRows     []gitGraphRow

	// Graph section collapse and split state.
	graphCollapsed bool
	graphRatio     float32
	graphPx        float32
	graphArea      ui.Handle
	graphSplitInit bool
}

// read reads the status and the last commit of repo. It runs in the
// background.
func (g *gitState) read(ctx context.Context, repo *gitx.Repo) statusResult {
	r := statusResult{seq: g.seq.Add(1)}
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
func (g *gitState) pathAnchor() (wsBase, repoBase string) {
	if g.wsRoot == "" {
		return "", "."
	}
	if g.repoRel != "" && g.repoRel != "." {
		return filepath.Join(g.wsRoot, filepath.FromSlash(g.repoRel)), "."
	}
	sub := g.sub
	if sub == "" {
		sub = "."
	}
	return g.wsRoot, sub
}

func equalRel(a, b string) bool {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func cutRelPrefix(rel, dir string) (string, bool) {
	if dir == "" || dir == "." {
		return rel, true
	}
	if equalRel(rel, dir) {
		return ".", true
	}
	prefix := dir + "/"
	if len(rel) > len(prefix) && equalRel(rel[:len(prefix)], prefix) {
		return rel[len(prefix):], true
	}
	return "", false
}

// relWithin reports whether target is base or lexically inside base (ignoring
// case on macOS and Windows), returning the slash-separated relative path.
func relWithin(base, target string) (string, bool) {
	if base == "" || target == "" {
		return "", false
	}
	base = filepath.Clean(base)
	target = filepath.Clean(target)
	if fsutil.EqualPath(base, target) {
		return ".", true
	}
	if rel, err := filepath.Rel(base, target); err == nil && filepath.IsLocal(rel) {
		return filepath.ToSlash(rel), true
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		sep := string(filepath.Separator)
		prefix := base
		if !strings.HasSuffix(prefix, sep) {
			prefix += sep
		}
		if len(target) > len(prefix) && strings.EqualFold(target[:len(prefix)], prefix) {
			return filepath.ToSlash(target[len(prefix):]), true
		}
	}
	return "", false
}

// forEachChildRepo calls fn for each initialized discovered repository whose
// root lies strictly inside the current repository.
func (g *gitState) forEachChildRepo(fn func(wsRoot, realRoot, relInCurrent string) bool) {
	if len(g.discovery.Repos) == 0 {
		return
	}
	currentRel := g.repoRel
	sub := g.sub
	if sub == "" {
		sub = "."
	}
	for _, r := range g.discovery.Repos {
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
		if g.wsRoot != "" {
			childWS = filepath.Join(g.wsRoot, filepath.FromSlash(r.Rel))
		}
		if !fn(childWS, r.Root, relInCurrent) {
			return
		}
	}
}

func (g *gitState) inChildRepo(path string, includeRoot bool) bool {
	matched := false
	g.forEachChildRepo(func(childWS, childReal, _ string) bool {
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

func (g *gitState) relInChildRepo(rel string, includeRoot bool) bool {
	matched := false
	g.forEachChildRepo(func(_, _, childRel string) bool {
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
func (g *gitState) absPath(rel string) string {
	wsBase, repoBase := g.pathAnchor()
	if wsBase != "" {
		if rest, ok := cutRelPrefix(rel, repoBase); ok {
			if rest == "." || rest == "" {
				return wsBase
			}
			return filepath.Join(wsBase, filepath.FromSlash(rest))
		}
	}
	if g.repo != nil {
		if abs, err := g.repo.Abs(rel); err == nil {
			return abs
		}
	}
	return filepath.Join(g.real, filepath.FromSlash(rel))
}

// relPath is the path in the repository of path, which the workbench
// names; false for one outside it or inside a nested repository/submodule of
// the current repository.
func (g *gitState) relPath(path string) (string, bool) {
	if g.repo == nil {
		return "", false
	}
	if g.inChildRepo(path, false) {
		return "", false
	}
	wsBase, repoBase := g.pathAnchor()
	if rel, ok := relWithin(wsBase, path); ok {
		if repoBase == "." {
			return rel, true
		}
		if rel == "." {
			return repoBase, true
		}
		return repoBase + "/" + rel, true
	}
	if rel, err := g.repo.Rel(path); err == nil && rel != "." {
		if g.relInChildRepo(rel, false) {
			return "", false
		}
		return rel, true
	}
	return "", false
}

// failureOf is the failure of err, as Detect or Open give it.
func failureOf(err error) gitFailure {
	switch {
	case errors.Is(err, gitx.ErrGitMissing):
		return gitMissing
	case errors.Is(err, gitx.ErrGitTooOld):
		return gitTooOld
	case errors.Is(err, gitx.ErrNotRepo):
		return gitNotRepo
	}
	return gitBroken
}

// gitMessage is err in Git's words: what it said, without the wrappers
// of gitx and the exit status.
func gitMessage(err error) string {
	s := strings.TrimPrefix(err.Error(), "gitx: ")
	if i := strings.Index(s, ": gitx: "); i > 0 {
		s = s[:i]
	}
	if i := strings.LastIndex(s, ": exit status"); i > 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// shortMessage is a toast's line of err in Git's words, without its
// hints.
func shortMessage(err error) string {
	var lines []string
	for line := range strings.SplitSeq(gitMessage(err), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "hint:") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, " ")
}

// openDiscoveredRepo opens target in the background in place of the current
// repository, revalidating workspace trust before opening target.Identity.
func (w *Workbench) openDiscoveredRepo(target gitx.DiscoveredRepo, userSwitch bool) {
	w.closeRepo()
	g := &w.git
	g.failure, g.failMsg = gitOK, ""
	if w.ws == nil || w.trust.ctx == nil || !w.gitReady {
		return
	}
	if err := w.gitEnv.err; err != nil {
		g.failure, g.failMsg = failureOf(err), gitMessage(err)
		if g.failure == gitTooOld {
			g.failMsg = w.gitEnv.bin.Version
		}
		return
	}
	g.activeRepo, g.hasActiveRepo = target, true
	g.opening = true
	gen, bin, root := g.gen, w.gitEnv.bin, w.ws.Root()
	ctx, check, id := w.trust.ctx, w.trustGuard(), target.Identity
	trasher, quarantine, stateDir := w.opts.Trasher, w.opts.Quarantine, w.stateDir()
	go func() {
		var repo *gitx.Repo
		err := check()
		if err == nil {
			repo, err = bin.OpenTrusted(ctx, id)
		}
		real, sub, repoRel := "", ".", target.Rel
		if err == nil {
			if trasher != nil {
				repo.SetTrasher(trasher)
			}
			if quarantine != nil {
				repo.SetQuarantine(quarantine)
			}
			if stateDir != "" {
				repo.SetBackupDir(filepath.Join(stateDir, "discard"))
			}
			real = repo.Root()
			if target.Kind == gitx.RepoEnclosing {
				repoRel = "."
				if rel, relErr := repo.Rel(root); relErr == nil {
					sub = rel
				}
			} else {
				sub = "."
			}
		}
		w.update(func() {
			g := &w.git
			if gen != g.gen {
				return
			}
			g.opening = false
			if err != nil {
				g.failure, g.failMsg = failureOf(err), gitMessage(err)
				if g.failure == gitNotRepo {
					g.activeRepo, g.hasActiveRepo = gitx.DiscoveredRepo{}, false
				} else {
					w.logf(outputGit, true, locales.OutputGitCommandFailed("open", g.failMsg))
				}
				return
			}
			g.wsRoot, g.real, g.sub, g.repoRel = root, real, sub, repoRel
			if userSwitch {
				w.logf(outputGit, false, locales.OutputGitRepoSwitched(repoDisplayName(target)))
			} else {
				w.logf(outputGit, false, locales.OutputGitRepoOpened(real))
			}
			w.setRepo(repo)
		})
	}()
}

// setRepo makes repo the folder's repository: its status refreshes as the
// folder or its Git directory change, and as the window gets the focus.
func (w *Workbench) setRepo(repo *gitx.Repo) {
	g := &w.git
	g.repo = repo
	g.ctx, g.cancel = context.WithCancel(w.trust.ctx)
	gen := g.gen
	g.sched = gitx.NewScheduler(func(ctx context.Context) {
		res := w.git.read(ctx, repo)
		if ctx.Err() != nil {
			return
		}
		w.update(func() {
			if gen == w.git.gen {
				w.applyStatus(res)
			}
		})
	})
	w.watchGitDir(g.ctx, repo, g.sched)
	w.syncGitAutoFetch()
	w.loadEditorGitHosting()
	w.loadSubmodules()
	g.sched.Focused()
	w.loadGitHistory(true)
	if w.branches.open {
		w.loadBranches()
	}
}

// closeRepo forgets the repository open, stopping what runs on it.
func (w *Workbench) closeRepo() {
	g := &w.git
	defer w.continueClose()
	g.gen++
	g.autoFetch.stop()
	g.autoFetch = nil
	g.commitEditor.closeRepo()
	if g.sched != nil {
		g.sched.Close()
		g.sched = nil
	}
	if g.cancel != nil {
		g.cancel()
		g.cancel = nil
	}
	g.repo, g.opening, g.loaded, g.hasLast = nil, false, false, false
	g.activeRepo, g.hasActiveRepo = gitx.DiscoveredRepo{}, false
	g.fileHosting = editorGitHosting{}
	g.treeTracking = gitTracking{}
	g.stash = gitStashViewState{}
	g.status, g.last, g.readErr, g.rebaseOnto = gitx.Status{}, gitx.Commit{}, "", ""
	g.opMsg, g.conflictDialog, g.conflictUnavailable = "", nil, nil
	g.mergeLoading = ""
	g.marks, g.dirs, g.byRel, g.rows = nil, nil, nil, nil
	g.conflictFiles, g.trackedFiles, g.untrackedFiles = nil, nil, nil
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
	g.staged, g.tracked, g.conflicts = 0, 0, 0
	g.headRead, g.head = false, ""
	g.submodulesGen++
	if g.submodulesCancel != nil {
		g.submodulesCancel()
		g.submodulesCancel = nil
	}
	g.submodules = nil
	g.submodulesLoaded = false
	g.submodulesDirty = false
	g.submodulesHead = ""
	g.submodulesHasHead = false
	g.submodulesGitMod = ""
	g.submodulesEntrySig = ""
	g.pending = map[string]bool{}
	g.busy, g.remote = false, nil
	g.conflictList.ScrollTo(0, ui.Start)
	g.trackedList.ScrollTo(0, ui.Start)
	g.untrackedList.ScrollTo(0, ui.Start)
	g.splitInit = false
	g.historyGen++
	g.history, g.historyGraph, g.graphRows = nil, nil, nil
	g.historyMore, g.historyLoaded, g.historyLoading, g.historyMoreBusy = false, false, false, false
	g.historyErr, g.historyKey = "", ""
	g.historyDirty.Store(false)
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
	if w.form != nil && w.form.repoBound {
		w.form = nil
	}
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

// watchGitDir refreshes the status as the Git directory changes: HEAD,
// the index and the other files at the top of the worktree's own (GitDir),
// and the refs and packed-refs of the shared one (CommonDir), which differ
// in a linked worktree.
func (w *Workbench) watchGitDir(ctx context.Context, repo *gitx.Repo, s *gitx.Scheduler) {
	watch := w.opts.Watcher
	if watch == nil {
		return
	}
	type dirWatch struct {
		dir       string
		recursive bool
	}
	dirs := []dirWatch{{repo.GitDir(), false}, {filepath.Join(repo.CommonDir(), "refs"), true}}
	if repo.CommonDir() != repo.GitDir() {
		dirs = append(dirs, dirWatch{repo.CommonDir(), false})
	}
	for _, o := range dirs {
		go func() {
			wt, err := watch(ctx, o.dir, workspace.WatchOptions{Recursive: o.recursive})
			if err != nil {
				return
			}
			defer wt.Close()
			for {
				events, err := wt.Next(ctx)
				if err != nil {
					return
				}
				if slices.ContainsFunc(events, func(e workspace.WatchEvent) bool {
					return !strings.HasSuffix(e.Path, ".lock")
				}) {
					if slices.ContainsFunc(events, func(e workspace.WatchEvent) bool {
						if strings.HasSuffix(e.Path, ".lock") {
							return false
						}
						return filepath.Base(e.Path) != "index"
					}) {
						w.git.historyDirty.Store(true)
					}
					s.GitDirChanged()
				}
			}
		}()
	}
}

// gitWorkspaceChanged refreshes repository discovery when .git or .gitmodules
// entries change, and refreshes status when files belonging to the current
// repository change outside its Git directory, which watchGitDir follows.
func (w *Workbench) gitWorkspaceChanged(changes []workspace.Change) {
	if w.ws != nil && changesAffectDiscovery(w.ws.Root(), changes) {
		w.scheduleDiscoverRepos()
	}
	g := &w.git
	if changesAffectGitmodules(g, changes) {
		g.submodulesDirty = true
	}
	if g.sched == nil {
		return
	}
	if g.changesAffectRepo(changes) {
		g.sched.WorkspaceChanged()
	}
}

func changesAffectDiscovery(wsRoot string, changes []workspace.Change) bool {
	if wsRoot == "" {
		return false
	}
	for _, ch := range changes {
		if ch.Op == workspace.Degraded {
			continue
		}
		for _, p := range []string{ch.Path, ch.OldPath} {
			if p == "" {
				continue
			}
			if rel, ok := relWithin(wsRoot, p); ok && gitx.DiscoveryAffected(rel) {
				return true
			}
		}
	}
	return false
}

func (g *gitState) changesAffectRepo(changes []workspace.Change) bool {
	gitDir := g.absPath(".git")
	if g.repo != nil {
		if rel, err := filepath.Rel(g.real, g.repo.GitDir()); err == nil && filepath.IsLocal(rel) {
			gitDir = g.absPath(filepath.ToSlash(rel))
		}
	}
	wsBase, _ := g.pathAnchor()
	for _, ch := range changes {
		if ch.Op == workspace.Degraded {
			continue
		}
		if ch.Op == workspace.Hint {
			if g.hintAffectsRepo(ch.Path, wsBase, gitDir) {
				return true
			}
			continue
		}
		for _, p := range []string{ch.Path, ch.OldPath} {
			if p == "" {
				continue
			}
			if g.pathChangeAffectsRepo(p, wsBase, gitDir) {
				return true
			}
		}
	}
	return false
}

func (g *gitState) pathChangeAffectsRepo(p, wsBase, gitDir string) bool {
	if _, inGit := relWithin(gitDir, p); inGit {
		return false
	}
	inCurrent := false
	if wsBase != "" {
		_, inCurrent = relWithin(wsBase, p)
	}
	if !inCurrent && g.real != "" {
		_, inCurrent = relWithin(g.real, p)
	}
	if !inCurrent {
		return false
	}
	return !g.inChildRepo(p, true)
}

func (g *gitState) hintAffectsRepo(dir, wsBase, gitDir string) bool {
	if dir == "" {
		return false
	}
	if _, inGit := relWithin(gitDir, dir); inGit {
		return false
	}
	for _, base := range []string{wsBase, g.real} {
		if base == "" {
			continue
		}
		if _, anc := relWithin(dir, base); anc {
			return true
		}
		if _, sub := relWithin(base, dir); sub {
			return !g.inChildRepo(dir, true)
		}
	}
	return false
}

// gitFocused refreshes the status as the window gets the focus.
func (w *Workbench) gitFocused() {
	if s := w.git.sched; s != nil {
		s.Focused()
	}
}

// refreshGit reads the status and commit history again now.
func (w *Workbench) refreshGit() {
	w.scheduleDiscoverRepos()
	if s := w.git.sched; s != nil {
		w.git.historyDirty.Store(true)
		s.GitDirChanged()
	}
	w.loadSubmodules()
	w.loadGitHistory(true)
	w.invalidateGitLog()
}

// historyStatusKey identifies branch/head/upstream changes that invalidate
// the displayed commit graph.
func historyStatusKey(st gitx.Status) string {
	return st.Head + "\x00" + st.Branch + "\x00" + strconv.Itoa(st.Ahead) + "\x00" + strconv.Itoa(st.Behind)
}

// applyStatus shows a status read, unless a newer one shows already.
func (w *Workbench) applyStatus(res statusResult) {
	g := &w.git
	if res.seq < g.applied {
		return
	}
	g.applied = res.seq
	if res.err != nil {
		switch {
		case errors.Is(res.err, context.Canceled):
		case errors.Is(res.err, gitx.ErrNotRepo):
			w.closeRepo()
			g.failure = gitNotRepo
			if w.ws != nil && w.trust.ctx != nil && w.gitReady {
				w.discoverRepos()
			}
		default:
			g.readErr = gitMessage(res.err)
			w.logf(outputGit, true, locales.OutputGitCommandFailed("status", g.readErr))
		}
		return
	}
	g.readErr = ""
	g.updateOperationDraft(res.st)
	if g.status.Operation != res.st.Operation || g.status.Head != res.st.Head {
		g.conflictUnavailable = nil
	}
	changedFiles := !slices.Equal(g.status.Files, res.st.Files)
	g.status, g.loaded, g.rebaseOnto = res.st, true, res.rebaseOnto
	if res.rebaseRefsErr != nil && !errors.Is(res.rebaseRefsErr, context.Canceled) {
		w.logf(outputGit, true, locales.OutputGitCommandFailed("for-each-ref", gitMessage(res.rebaseRefsErr)))
	}
	g.last, g.hasLast = res.last, res.lastErr == nil
	w.fillAmendMessage()
	w.indexStatus()
	for rel := range g.conflictUnavailable {
		if !g.byRel[rel].Conflict {
			delete(g.conflictUnavailable, rel)
		}
	}
	if d := g.conflictDialog; d != nil {
		w.refreshConflictDialog(d)
	}
	w.loadGitLineCounts()
	w.loadGitStash()
	w.gitRebaseStashReminder()
	gitModSig := gitmodulesStatusSig(res.st.Files)
	subSig := submoduleStatusSig(res.st.Files)
	needSubmodules := g.submodulesDirty
	if g.submodulesHasHead {
		needSubmodules = needSubmodules || g.submodulesHead != res.st.Head ||
			g.submodulesGitMod != gitModSig || g.submodulesEntrySig != subSig
	}
	g.submodulesHasHead = true
	g.submodulesHead = res.st.Head
	g.submodulesGitMod = gitModSig
	g.submodulesEntrySig = subSig
	if needSubmodules {
		g.submodulesDirty = false
		w.loadSubmodules()
	}
	if !g.headRead || g.head != res.st.Head {
		g.headRead, g.head = true, res.st.Head
		for _, t := range w.tabs {
			w.loadBase(t)
		}
	}
	key := historyStatusKey(res.st)
	dirty := g.historyDirty.Swap(false)
	if dirty {
		w.invalidateEditorGitHosting()
	}
	if !g.historyLoaded || g.historyKey != key || dirty {
		g.historyKey = key
		w.loadGitHistory(true)
		w.invalidateGitLog()
	}
	w.refreshDiffs()
	if changedFiles {
		if tab := w.tabFor(gitComparisonPath); tab != nil && tab.diff.comparison.rightRef == "" {
			w.refreshGitComparison()
		}
	}
}

// loadGitHistory reads a page of commits in the background. When reset is
// true, it reloads from the top; otherwise it appends the next page.
func (w *Workbench) loadGitHistory(reset bool) {
	g := &w.git
	repo, gen, ctx := g.repo, g.gen, g.ctx
	if repo == nil || ctx == nil {
		return
	}
	if !reset && (g.historyLoading || g.historyMoreBusy || !g.historyMore) {
		return
	}
	g.historyGen++
	hGen := g.historyGen
	scope := g.historyScope
	skip, limit := 0, gitHistoryPageSize
	sameScope := g.historyLoaded && scope == g.historyShownScope
	if reset {
		if sameScope {
			limit = max(limit, len(g.history))
		}
		g.historyLoading = true
		g.historyMoreBusy = false
		g.historyErr = ""
		w.refreshGitComparison()
	} else {
		g.historyMoreBusy = true
		skip = len(g.history)
	}
	go func() {
		res, err := repo.Log(ctx, gitx.LogOptions{
			Scope: scope,
			Skip:  skip,
			Limit: limit,
		})
		w.update(func() {
			g := &w.git
			if gen != g.gen || hGen != g.historyGen {
				return
			}
			g.historyLoading = false
			g.historyMoreBusy = false
			if err != nil {
				if errors.Is(err, context.Canceled) {
					return
				}
				g.historyErr = shortMessage(err)
				g.historyLocateHead = false
				if g.locateHash != "" {
					g.locateHash = ""
					w.toast(locales.GitComparisonCommitMissing())
				}
				w.logf(outputGit, true, locales.OutputGitCommandFailed("log", gitMessage(err)))
				return
			}
			g.historyErr = ""
			g.historyLoaded = true
			g.historyShownScope = scope
			if reset {
				g.history = res.Commits
			} else {
				seen := make(map[string]struct{}, len(g.history))
				for _, c := range g.history {
					seen[c.Hash] = struct{}{}
				}
				for _, c := range res.Commits {
					if _, dup := seen[c.Hash]; !dup {
						g.history = append(g.history, c)
						seen[c.Hash] = struct{}{}
					}
				}
			}
			g.historyMore = res.HasMore
			g.historyGraph = gitx.BuildGraph(g.history)
			if g.expandedHash != "" && !slices.ContainsFunc(g.history, func(c gitx.LogCommit) bool {
				return c.Hash == g.expandedHash
			}) {
				g.expandedHash = ""
				g.detailLoading = false
				g.detailErr = ""
			}
			previousRows := g.graphRows
			w.rebuildGraphRows()
			if reset {
				if sameScope {
					g.restoreGraphView(previousRows)
				} else {
					g.historyList.ScrollTo(0, ui.Start)
				}
			}
			if g.historyLocateHead {
				w.locateHeadCommit()
			}
			w.continueGitCommitLocation()
		})
	}()
}

// toggleHistoryScope switches between showing all branches and only HEAD.
func (w *Workbench) toggleHistoryScope() {
	g := &w.git
	if g.historyScope == gitx.LogAll {
		g.historyScope = gitx.LogHead
	} else {
		g.historyScope = gitx.LogAll
	}
	g.historyScroll.Y = 0
	g.historyLocateHead = false
	g.historyList.ScrollTo(0, ui.Start)
	w.loadGitHistory(true)
}

// locateHeadCommit scrolls the history graph to the current HEAD commit.
func (w *Workbench) locateHeadCommit() {
	g := &w.git
	g.historyLocateHead = g.historyLoading
	for i, r := range g.graphRows {
		if r.kind == graphRowCommit && r.commitIdx < len(g.history) && g.history[r.commitIdx].IsHead {
			g.historyList.ScrollTo(i, ui.Start)
			return
		}
	}
	if len(g.graphRows) > 0 {
		g.historyList.ScrollTo(0, ui.Start)
	}
}

// toggleCommitExpand expands or collapses the commit's inline detail drawer,
// fetching changed files in the background on first expansion.
func (w *Workbench) toggleCommitExpand(hash string) {
	g := &w.git
	if hash == "" {
		return
	}
	if g.expandedHash == hash {
		g.expandedHash = ""
		g.detailLoading = false
		g.detailErr = ""
		w.rebuildGraphRows()
		return
	}
	g.expandedHash = hash
	g.detailErr = ""
	if g.details != nil {
		if _, ok := g.details[hash]; ok {
			g.detailLoading = false
			w.rebuildGraphRows()
			return
		}
	}
	repo, gen, ctx := g.repo, g.gen, g.ctx
	if repo == nil || ctx == nil {
		w.rebuildGraphRows()
		return
	}
	g.detailLoading = true
	g.detailGen++
	dGen := g.detailGen
	w.rebuildGraphRows()
	go func() {
		detail, err := repo.CommitDetails(ctx, hash)
		w.update(func() {
			g := &w.git
			if gen != g.gen || dGen != g.detailGen || g.expandedHash != hash {
				return
			}
			g.detailLoading = false
			if err != nil {
				if errors.Is(err, context.Canceled) {
					return
				}
				g.detailErr = shortMessage(err)
				w.rebuildGraphRows()
				return
			}
			if g.details == nil {
				g.details = make(map[string]gitx.CommitDetail)
			}
			g.details[hash] = detail
			g.detailErr = ""
			w.rebuildGraphRows()
		})
	}()
}

// rebuildGraphRows builds the flattened row slice for the Git history list,
// interleaving expanded commit metadata and changed files right beneath the
// expanded commit row.
func (w *Workbench) rebuildGraphRows() {
	g := &w.git
	rows := make([]gitGraphRow, 0, len(g.history)+1)
	for i, c := range g.history {
		rows = append(rows, gitGraphRow{
			kind:      graphRowCommit,
			commitIdx: i,
			hash:      c.Hash,
		})
		if g.expandedHash == c.Hash {
			switch {
			case g.detailLoading:
				rows = append(rows, gitGraphRow{kind: graphRowDetailLoading, commitIdx: i, hash: c.Hash})
			case g.detailErr != "":
				rows = append(rows, gitGraphRow{kind: graphRowDetailError, commitIdx: i, hash: c.Hash})
			case g.details != nil:
				if d, ok := g.details[c.Hash]; ok {
					rows = append(rows, gitGraphRow{kind: graphRowDetailMeta, commitIdx: i, hash: c.Hash})
					for _, f := range d.Files {
						rows = append(rows, gitGraphRow{
							kind:      graphRowDetailFile,
							commitIdx: i,
							hash:      c.Hash,
							file:      f,
						})
					}
				}
			}
		}
	}
	if g.historyMore {
		rows = append(rows, gitGraphRow{kind: graphRowLoadMore})
	}
	g.graphRows = rows
}

// markOf is how f changed, by its letter: M, A, D, R, U (untracked) or !
// (conflicting).
func markOf(f gitx.FileStatus) gitMark {
	switch {
	case f.Conflict:
		return gitMark{markConflict, "!"}
	case f.Index == '?':
		return gitMark{markAdded, "U"}
	}
	code := f.Worktree
	if code == '.' || f.Index == 'A' || f.Index == 'R' || f.Index == 'C' {
		code = f.Index
	}
	switch code {
	case 'A':
		return gitMark{markAdded, "A"}
	case 'D':
		return gitMark{markDeleted, "D"}
	case 'R', 'C':
		return gitMark{markModified, "R"}
	}
	return gitMark{markModified, "M"}
}

// checkOf is the check box of f: checked once staged, mixed while some of
// its changes are, unchecked for an untracked or conflicting file.
func checkOf(f gitx.FileStatus) ui.CheckState {
	if f.Conflict || f.Index == '?' {
		return ui.CheckOff
	}
	staged, unstaged := f.Index != '.', f.Worktree != '.'
	switch {
	case staged && unstaged:
		return ui.CheckMixed
	case staged:
		return ui.CheckOn
	}
	return ui.CheckOff
}

// indexStatus makes what the views show of the status: the marks of the
// files and folders, and the rows of the Git view.
func (w *Workbench) indexStatus() {
	g := &w.git
	files := slices.Clone(g.status.Files)
	slices.SortFunc(files, func(a, b gitx.FileStatus) int { return strings.Compare(a.Path, b.Path) })
	g.marks = make(map[string]gitMark, len(files))
	g.dirs = map[string]markKind{}
	g.byRel = make(map[string]gitx.FileStatus, len(files))
	g.staged, g.tracked, g.conflicts = 0, 0, 0
	g.conflictFiles = g.conflictFiles[:0]
	g.trackedFiles = g.trackedFiles[:0]
	g.untrackedFiles = g.untrackedFiles[:0]
	var conflicts, tracked, untracked []gitRow
	for _, f := range files {
		m := markOf(f)
		abs := g.absPath(f.Path)
		g.marks[abs] = m
		g.byRel[f.Path] = f
		wsRoot := ""
		if g.wsRoot != "" {
			wsRoot = filepath.Clean(g.wsRoot)
		}
		for d := filepath.Dir(abs); wsRoot != "" && inside(d, wsRoot) && d != wsRoot; {
			switch old, ok := g.dirs[d]; {
			case !ok, old == m.kind:
				g.dirs[d] = m.kind
			case old == markConflict:
			case m.kind == markConflict:
				g.dirs[d] = markConflict
			default:
				g.dirs[d] = markModified
			}
			parent := filepath.Dir(d)
			if parent == d {
				break
			}
			d = parent
		}
		switch {
		case f.Conflict:
			g.conflicts++
			g.conflictFiles = append(g.conflictFiles, f)
			conflicts = append(conflicts, gitRow{file: f})
		case f.Index == '?':
			g.untrackedFiles = append(g.untrackedFiles, f)
			untracked = append(untracked, gitRow{file: f})
		default:
			g.tracked++
			if f.Index != '.' {
				g.staged++
			}
			g.trackedFiles = append(g.trackedFiles, f)
			tracked = append(tracked, gitRow{file: f})
		}
	}
	g.rows = g.rows[:0]
	for _, grp := range []struct {
		title    string
		conflict bool
		rows     []gitRow
	}{
		{locales.GitGroupConflicts(), true, conflicts},
		{locales.GitGroupTracked(), false, tracked},
		{locales.GitGroupUntracked(), false, untracked},
	} {
		if len(grp.rows) > 0 {
			g.rows = append(g.rows, gitRow{group: grp.title, conflict: grp.conflict})
			g.rows = append(g.rows, grp.rows...)
		}
	}
	g.changesSelection.retain(g.byRel)
	g.rebuildChangeRows()
}

// gitWrite runs op on the repository in the background, then reads the
// status again and shows it, done having seen op's error first.
func (w *Workbench) gitWrite(op gitMutation, done func(error)) {
	w.gitWriteStatus(op, func(err error, status statusResult) {
		if done != nil {
			done(err)
		}
		w.applyStatus(status)
	})
}

func (w *Workbench) gitWriteStatus(op gitMutation, done func(error, statusResult)) {
	g := &w.git
	repo, gen, ctx := g.repo, g.gen, g.ctx
	if repo == nil {
		return
	}
	resume := g.autoFetch.pauseWrite()
	go func() {
		defer resume()
		err := op(ctx, repo)
		res := w.git.read(ctx, repo)
		w.update(func() {
			if gen != w.git.gen {
				return
			}
			done(err, res)
		})
	}()
}

// gitFailed tells of a Git command's failure: op, "push", "pull" or
// "fetch", names a command that may need credentials, which the user can
// run in a terminal.
func (w *Workbench) gitFailed(err error, op string) {
	if err != nil && !errors.Is(err, context.Canceled) {
		cmd := op
		if cmd == "" {
			cmd = "command"
		}
		w.logf(outputGit, true, locales.OutputGitCommandFailed(cmd, gitMessage(err)))
	}
	switch {
	case err == nil, errors.Is(err, context.Canceled):
	case errors.Is(err, gitx.ErrLocked):
		w.toast(locales.GitLocked())
	case errors.Is(err, gitx.ErrAuthRequired) && (op == "push" || op == "pull" || op == "fetch"):
		w.authNeeded(op)
	case errors.Is(err, gitx.ErrPushed):
		w.toast(locales.GitUndoPushed())
	default:
		w.toast(locales.GitFailed(shortMessage(err)))
	}
}

// authNeeded offers to run a remote command needing credentials in an
// integrated terminal: writes the command without pressing Enter so the
// user can inspect and confirm it.
func (w *Workbench) authNeeded(op string) {
	repo := w.git.repo
	if repo == nil {
		return
	}
	gen, dir, goos := w.git.gen, repo.Root(), w.goos
	go func() {
		line := shellLine(repo.CommandLine(op, gitx.RemoteOptions{}), goos)
		w.update(func() {
			if gen != w.git.gen {
				return
			}
			if line == "" {
				w.toast(locales.GitAuthRequired())
				return
			}
			w.toastAction(locales.GitAuthRequired(), locales.GitRunInTerminal(), func() {
				w.runInTerminal(dir, line)
			})
		})
	}()
}

// shellLine is argv as a line of a shell of goos, quoted where needed.
func shellLine(argv []string, goos string) string {
	parts := make([]string, len(argv))
	for i, a := range argv {
		switch {
		case a != "" && !strings.ContainsAny(a, " \t\n\"'\\$`&|;<>()*?[]{}!#~"):
			parts[i] = a
		case goos == "windows":
			parts[i] = `"` + strings.ReplaceAll(a, `"`, `\"`) + `"`
		default:
			parts[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
	}
	return strings.Join(parts, " ")
}

// toggleStage stages f, or unstages it once staged: its check box's
// click.
func (w *Workbench) toggleStage(f gitx.FileStatus) {
	g := &w.git
	if g.repo == nil || g.pending[f.Path] {
		return
	}
	unstage := checkOf(f) == ui.CheckOn
	paths := []string{f.Path}
	if unstage && f.OrigPath != "" {
		paths = append(paths, f.OrigPath)
	}
	g.pending[f.Path] = true
	if unstage {
		w.logf(outputGit, false, locales.OutputGitCommand("reset HEAD -- "+f.Path))
	} else {
		w.logf(outputGit, false, locales.OutputGitCommand("add -- "+f.Path))
	}
	w.gitWrite(func(ctx context.Context, r *gitx.Repo) error {
		if unstage {
			return r.Unstage(ctx, paths...)
		}
		return r.Stage(ctx, paths...)
	}, func(err error) {
		delete(w.git.pending, f.Path)
		op := "stage"
		if unstage {
			op = "unstage"
		}
		w.gitFailed(err, op)
	})
}

// allStaged tells whether every change but the conflicts is staged, which
// makes the summary's button unstage them all.
func (g *gitState) allStaged() bool {
	for _, f := range g.status.Files {
		if !f.Conflict && checkOf(f) != ui.CheckOn {
			return false
		}
	}
	return len(g.status.Files) > g.conflicts
}

// stageAll stages every change but the conflicts, or unstages them all
// once they are.
func (w *Workbench) stageAll() {
	g := &w.git
	if g.repo == nil || g.busy {
		return
	}
	unstage := g.allStaged()
	var paths []string
	for _, f := range g.status.Files {
		if f.Conflict {
			continue
		}
		paths = append(paths, f.Path)
		if unstage && f.OrigPath != "" {
			paths = append(paths, f.OrigPath)
		}
	}
	if len(paths) == 0 {
		return
	}
	g.busy = true
	if unstage {
		w.logf(outputGit, false, locales.OutputGitCommand("reset HEAD -- ."))
	} else {
		w.logf(outputGit, false, locales.OutputGitCommand("add --all"))
	}
	w.gitWrite(func(ctx context.Context, r *gitx.Repo) error {
		if unstage {
			return r.Unstage(ctx, paths...)
		}
		return r.Stage(ctx, paths...)
	}, func(err error) {
		w.git.busy = false
		op := "stage"
		if unstage {
			op = "unstage"
		}
		w.gitFailed(err, op)
	})
}

// askDiscard asks whether to discard the changes of files, by their paths
// in the repository.
func (w *Workbench) askDiscard(files []string) {
	if len(files) == 0 || w.git.repo == nil {
		return
	}
	title := locales.GitDiscardMany(len(files))
	if len(files) == 1 {
		title = locales.GitDiscardOne(filepath.Base(files[0]))
	}
	gen := w.git.gen
	w.ask = &askRequest{
		title: title, body: locales.GitDiscardHint(), confirm: locales.GitDiscardConfirm(), danger: true,
		do: func() {
			if gen == w.git.gen {
				w.discard(files)
			}
		}, open: true,
	}
}

// discard discards the changes of files, backed up first, and offers to
// undo it for a while.
func (w *Workbench) discard(files []string) {
	g := &w.git
	if g.repo == nil || g.busy {
		return
	}
	g.busy = true
	w.logf(outputGit, false, locales.OutputGitDiscard(strings.Join(files, ", ")))
	var undo gitx.Undo
	w.gitWrite(func(ctx context.Context, r *gitx.Repo) error {
		u, err := r.Discard(ctx, files...)
		undo = u
		return err
	}, func(err error) {
		w.git.busy = false
		for _, f := range files {
			if t := w.tabFor(w.git.absPath(f)); t != nil {
				w.check(t)
			}
		}
		if err != nil {
			if !undo.Empty() {
				w.logf(outputGit, true, locales.OutputGitCommandFailed("discard", gitMessage(err)))
				w.toastAction(locales.GitDiscardPartial(shortMessage(err)), locales.GitRecoveryTitle(), w.gitRecoveryAction())
			} else {
				w.gitFailed(err, "discard")
			}
			return
		}
		if undo.Empty() {
			// Only untracked files, which went to the trash.
			w.toast(locales.GitDiscarded(len(files)))
			return
		}
		gen := w.git.gen
		w.toastAction(locales.GitDiscarded(len(files)), locales.ActionUndo(), func() {
			if gen == w.git.gen {
				w.restore(undo)
			}
		})
	})
}

// restore undoes a discard in the background.
func (w *Workbench) restore(undo gitx.Undo) {
	gen, ctx := w.git.gen, w.git.ctx
	go func() {
		err := undo.RestoreContext(ctx)
		w.update(func() {
			if gen != w.git.gen {
				return
			}
			if err != nil {
				w.logf(outputGit, true, locales.OutputGitCommandFailed("restore", gitMessage(err)))
				w.toastAction(locales.GitRestoreFailed(shortMessage(err)), locales.GitRecoveryTitle(), w.gitRecoveryAction())
			} else {
				w.logf(outputGit, false, locales.OutputGitCommand("restore"))
				w.toast(locales.GitRestored())
			}
			w.refreshGit()
		})
	}()
}

// commitMode is how the commit box commits.
type commitMode int

const (
	commitPlain commitMode = iota
	commitAndPush
)

// commit commits the staged changes with the message typed, or every
// tracked change when none is staged.
func (w *Workbench) commit(mode commitMode) {
	g := &w.git
	if g.repo == nil || g.writeBlocked() {
		w.showView(viewGit)
		return
	}
	if g.conflicts > 0 {
		w.toast(locales.GitCommitConflicted())
		return
	}
	if g.integrationBlocked() {
		if mode == commitPlain {
			w.continueGitOperation()
		} else {
			w.toast(locales.GitOperationInProgress())
		}
		return
	}
	if !g.commitEditor.loaded {
		w.showView(viewGit)
		w.loadCommitEditor()
		return
	}
	msg := g.msg
	if strings.TrimSpace(msg) == "" {
		w.showView(viewGit)
		g.focusMsg = true
		w.toast(locales.GitCommitNeedsMessage())
		return
	}
	if g.commitOptions.Amend && !g.hasLast {
		return
	}
	if !validCommitAuthor(g.commitOptions.Author) {
		g.commitEditor.optionsForm.attempted = true
		w.openCommitOptions()
		return
	}
	o := g.commitRequestOptions(w.set, time.Now())
	if g.staged == 0 && !o.Amend {
		if g.tracked == 0 {
			w.toast(locales.GitNothingToCommit())
			return
		}
		o.All = true
	}
	w.runCommit(commitRequest{message: msg, options: o, mode: mode, head: g.status.Head})
}

// undoCommit undoes the last commit, keeping its changes staged, unless
// it is pushed.
func (w *Workbench) undoCommit() {
	g := &w.git
	if g.repo == nil || g.busy || !g.hasLast || g.integrationBlocked() || g.conflicts > 0 {
		return
	}
	subject := g.last.Subject
	g.busy = true
	w.logf(outputGit, false, locales.OutputGitCommand("reset --soft HEAD~1"))
	w.gitWrite(func(ctx context.Context, r *gitx.Repo) error {
		return r.UndoLastCommit(ctx)
	}, func(err error) {
		w.git.busy = false
		if err != nil {
			w.gitFailed(err, "reset")
			return
		}
		if strings.TrimSpace(w.git.msg) == "" {
			w.git.msg = subject
		}
		w.toast(locales.GitUndoDone())
	})
}

// runRemote pushes, pulls, fetches or syncs in the background, showing
// its progress in the branch card until it is done or canceled.
func (w *Workbench) runRemote(kind remoteKind) {
	command := "push"
	switch kind {
	case remotePull:
		command = "pull"
	case remoteFetch:
		command = "fetch"
	case remoteSync:
		command = "fetch && pull"
	}
	w.startGitRemote(kind, command, kind != remoteFetch, func(ctx context.Context, r *gitx.Repo, progress func(string)) error {
		o := gitx.RemoteOptions{}
		switch kind {
		case remotePush:
			return r.Push(ctx, o, progress)
		case remotePull:
			return r.Pull(ctx, o, progress)
		case remoteFetch:
			return r.Fetch(ctx, o, progress)
		}
		if err := r.Fetch(ctx, o, progress); err != nil {
			command = "fetch"
			return err
		}
		command = "pull"
		return r.Pull(ctx, o, progress)
	}, func(err error) {
		if err != nil {
			w.gitFailed(err, command)
			return
		}
		w.toast(remoteDone(kind))
	})
}

// remoteDone is the toast of an exchange with the remote done.
func remoteDone(kind remoteKind) string {
	switch kind {
	case remotePull:
		return locales.GitPullDone()
	case remoteFetch:
		return locales.GitFetchDone()
	case remoteSync:
		return locales.GitSyncDone()
	}
	return locales.GitPushDone()
}

// remoteRunning is the branch card's text while an exchange starts.
func remoteRunning(kind remoteKind) string {
	switch kind {
	case remoteUpdate:
		return locales.GitUpdating()
	case remoteSubmoduleUpdate:
		return locales.GitSubmoduleUpdating()
	case remotePull:
		return locales.GitPulling()
	case remoteFetch:
		return locales.GitFetching()
	case remoteSync:
		return locales.GitSyncing()
	}
	return locales.GitPushing()
}

// cancelRemote stops the exchange with the remote under way.
func (w *Workbench) cancelRemote() {
	if op := w.git.remote; op != nil {
		op.cancel()
	}
}

// initRepo makes the folder open a Git repository.
func (w *Workbench) initRepo() {
	g := &w.git
	if w.ws == nil || w.trust.ctx == nil || !w.gitReady || g.busy || w.gitEnv.err != nil {
		return
	}
	g.busy = true
	w.logf(outputGit, false, locales.OutputGitCommand("init"))
	bin, gen := w.gitEnv.bin, g.gen
	ctx, id := w.trust.ctx, w.trust.id
	go func() {
		next, err := bin.InitTrusted(ctx, id)
		w.update(func() {
			if gen != w.git.gen {
				return
			}
			w.git.busy = false
			if err != nil {
				w.gitFailed(err, "init")
				return
			}
			w.saveWorkspaceTrust(next)
		})
	}()
}

// openGitDownload opens Git's download page in the browser.
func (w *Workbench) openGitDownload() {
	go func() { _ = mygo.Shell.OpenExternal(gitDownloadURL) }()
}

// openGitPathSetting opens the settings page at Git's path.
func (w *Workbench) openGitPathSetting() {
	w.openSettingsPage()
	w.page.cat, w.page.filter = catGit, ""
}
