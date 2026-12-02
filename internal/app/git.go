package app

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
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

// gitState is the Git view's state: the active repository embedded as
// *repoState, the set of open repositories, and view-shared state. Its methods
// run on the main thread.
type gitState struct {
	*repoState
	repos   map[string]*repoState
	nextGen uint64

	blame session.GitBlame
	// failure tells why there is no repository, failMsg in Git's words.
	failure gitFailure
	failMsg string
	opening bool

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

	rows           []gitRow
	conflictDialog *gitConflictDialog
	mergeRead      uint64
	mergeLoading   string

	// msg is the commit message; focusMsg asks for its box's focus.
	msg           string
	opMsg         string
	msgInput      ui.Handle
	focusMsg      bool
	commitOptions session.GitCommit
	commitEditor  commitEditorState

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
	placeholder := g.repoState
	gen, bin, root := placeholder.gen, w.gitEnv.bin, w.ws.Root()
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
			if g.repoState != placeholder || placeholder.gen != gen {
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
			if userSwitch {
				w.logf(outputGit, false, locales.OutputGitRepoSwitched(repoDisplayName(target)))
			} else {
				w.logf(outputGit, false, locales.OutputGitRepoOpened(real))
			}
			rs := w.openRepoState(target, repo, root, real, sub, repoRel)
			w.activateRepoState(rs)
			w.setRepo(rs)
		})
	}()
}

// setRepo starts the background pipelines for rs, which is now the active
// repository.
func (w *Workbench) setRepo(rs *repoState) {
	w.syncGitAutoFetchFor(rs)
	w.loadEditorGitHostingFor(rs)
	w.loadSubmodulesFor(rs)
	if rs.sched != nil {
		rs.sched.Focused()
	}
	w.loadGitHistory(true)
	if w.branches.open {
		w.loadBranches()
	}
}

// closeRepo forgets the repository open, stopping what runs on it and clearing
// view state bound to the active repository.
func (w *Workbench) closeRepo() {
	g := &w.git
	g.init()
	defer w.continueClose()
	old := g.repoState
	w.closeRepoState(old)
	g.repoState = newPlaceholderRepoState(old.gen, old.submodulesGen)
	w.clearGitViewState()
}

// watchGitDir refreshes the status as the Git directory changes: HEAD,
// the index and the other files at the top of the worktree's own (GitDir),
// and the refs and packed-refs of the shared one (CommonDir), which differ
// in a linked worktree.
func (w *Workbench) watchGitDir(rs *repoState) {
	watch := w.opts.Watcher
	if watch == nil || rs == nil || rs.repo == nil || rs.sched == nil || rs.repo.GitDir() == "" {
		return
	}
	ctx, repo, s := rs.ctx, rs.repo, rs.sched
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
						rs.historyDirty.Store(true)
					}
					s.GitDirChanged()
				}
			}
		}()
	}
}

// gitWorkspaceChanged refreshes repository discovery when .git or .gitmodules
// entries change, and refreshes status for every open repository affected by
// changes outside its Git directory, which watchGitDir follows.
func (w *Workbench) gitWorkspaceChanged(changes []workspace.Change) {
	if w.ws != nil && changesAffectDiscovery(w.ws.Root(), changes) {
		w.scheduleDiscoverRepos()
	}
	discovered := w.git.discovery.Repos
	for _, rs := range w.git.openRepoStates() {
		if rs.changesAffectGitmodules(discovered, changes) {
			rs.submodulesDirty = true
		}
		if rs.sched != nil && rs.changesAffectRepo(discovered, changes) {
			rs.sched.WorkspaceChanged()
		}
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

// gitFocused refreshes the status as the window gets the focus.
func (w *Workbench) gitFocused() {
	for _, rs := range w.git.openRepoStates() {
		if rs.sched != nil {
			rs.sched.Focused()
		}
	}
}

// refreshGit reads the status and commit history again now.
func (w *Workbench) refreshGit() {
	w.scheduleDiscoverRepos()
	for _, rs := range w.git.openRepoStates() {
		if rs.sched != nil {
			rs.historyDirty.Store(true)
			rs.sched.GitDirChanged()
		}
		w.loadSubmodulesFor(rs)
	}
	w.loadGitHistory(true)
	w.invalidateGitLog()
}

// historyStatusKey identifies branch/head/upstream changes that invalidate
// the displayed commit graph.
func historyStatusKey(st gitx.Status) string {
	return st.Head + "\x00" + st.Branch + "\x00" + strconv.Itoa(st.Ahead) + "\x00" + strconv.Itoa(st.Behind)
}

// applyStatus shows a status read, unless a newer one shows already.
func (w *Workbench) applyStatus(rs *repoState, res statusResult) {
	if rs == nil || rs.closed {
		return
	}
	g := &w.git
	if res.seq < rs.applied {
		return
	}
	rs.applied = res.seq
	active := rs == g.repoState
	if res.err != nil {
		switch {
		case errors.Is(res.err, context.Canceled):
		case errors.Is(res.err, gitx.ErrNotRepo):
			if active {
				w.closeRepo()
				g.failure = gitNotRepo
				if w.ws != nil && w.trust.ctx != nil && w.gitReady {
					w.discoverRepos()
				}
			} else {
				w.closeRepoState(rs)
			}
		default:
			rs.readErr = gitMessage(res.err)
			w.logf(outputGit, true, locales.OutputGitCommandFailed("status", rs.readErr))
		}
		return
	}
	rs.readErr = ""
	if active {
		g.updateOperationDraft(res.st)
	}
	if rs.status.Operation != res.st.Operation || rs.status.Head != res.st.Head {
		rs.conflictUnavailable = nil
	}
	changedFiles := !slices.Equal(rs.status.Files, res.st.Files)
	rs.status, rs.loaded, rs.rebaseOnto = res.st, true, res.rebaseOnto
	if res.rebaseRefsErr != nil && !errors.Is(res.rebaseRefsErr, context.Canceled) {
		w.logf(outputGit, true, locales.OutputGitCommandFailed("for-each-ref", gitMessage(res.rebaseRefsErr)))
	}
	rs.last, rs.hasLast = res.last, res.lastErr == nil
	rs.indexStatusData()
	for rel := range rs.conflictUnavailable {
		if !rs.byRel[rel].Conflict {
			delete(rs.conflictUnavailable, rel)
		}
	}
	w.loadGitStashFor(rs)
	gitModSig := gitmodulesStatusSig(res.st.Files)
	subSig := submoduleStatusSig(res.st.Files)
	needSubmodules := rs.submodulesDirty
	if rs.submodulesHasHead {
		needSubmodules = needSubmodules || rs.submodulesHead != res.st.Head ||
			rs.submodulesGitMod != gitModSig || rs.submodulesEntrySig != subSig
	}
	rs.submodulesHasHead = true
	rs.submodulesHead = res.st.Head
	rs.submodulesGitMod = gitModSig
	rs.submodulesEntrySig = subSig
	if needSubmodules {
		rs.submodulesDirty = false
		w.loadSubmodulesFor(rs)
	}
	dirty := rs.historyDirty.Swap(false)
	if dirty {
		w.invalidateEditorGitHostingFor(rs)
	}
	if !active {
		return
	}
	w.fillAmendMessage()
	g.rebuildStatusView()
	if d := g.conflictDialog; d != nil {
		w.refreshConflictDialog(d)
	}
	w.loadGitLineCounts()
	w.gitRebaseStashReminder()
	if !rs.headRead || rs.head != res.st.Head {
		rs.headRead, rs.head = true, res.st.Head
		for _, t := range w.tabs {
			w.loadBase(t)
		}
	}
	key := historyStatusKey(res.st)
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
	rs := g.repoState
	repo, gen, ctx := rs.repo, rs.gen, rs.ctx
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
		w.updateCurrentRepo(rs, gen, func() {
			g := &w.git
			if hGen != g.historyGen {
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
	rs := g.repoState
	repo, gen, ctx := rs.repo, rs.gen, rs.ctx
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
		w.updateCurrentRepo(rs, gen, func() {
			g := &w.git
			if dGen != g.detailGen || g.expandedHash != hash {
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
	w.git.repoState.indexStatusData()
	w.git.rebuildStatusView()
}

// gitWrite runs op on the active repository in the background, then reads the
// status again and applies it, done having seen op's error first.
func (w *Workbench) gitWrite(op gitMutation, done func(error)) {
	w.gitWriteFor(w.git.repoState, op, done)
}

func (w *Workbench) gitWriteFor(rs *repoState, op gitMutation, done func(error)) {
	w.gitWriteStatusFor(rs, op, func(err error, status statusResult) {
		if done != nil {
			done(err)
		}
		w.applyStatus(rs, status)
	})
}

func (w *Workbench) gitWriteStatus(op gitMutation, done func(error, statusResult)) {
	w.gitWriteStatusFor(w.git.repoState, op, done)
}

func (w *Workbench) gitWriteStatusFor(rs *repoState, op gitMutation, done func(error, statusResult)) {
	if rs == nil || rs.repo == nil {
		return
	}
	repo, gen, ctx := rs.repo, rs.gen, rs.ctx
	resume := rs.autoFetch.pauseWrite()
	go func() {
		defer resume()
		err := op(ctx, repo)
		res := rs.read(ctx, repo)
		w.updateRepo(rs, gen, func() {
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
	rs := w.git.repoState
	repo := rs.repo
	if repo == nil {
		return
	}
	gen, dir, goos := rs.gen, repo.Root(), w.goos
	go func() {
		line := shellLine(repo.CommandLine(op, gitx.RemoteOptions{}), goos)
		w.updateCurrentRepo(rs, gen, func() {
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
	rs := w.git.repoState
	if rs.repo == nil || rs.pending[f.Path] {
		return
	}
	unstage := checkOf(f) == ui.CheckOn
	paths := []string{f.Path}
	if unstage && f.OrigPath != "" {
		paths = append(paths, f.OrigPath)
	}
	if rs.pending == nil {
		rs.pending = map[string]bool{}
	}
	rs.pending[f.Path] = true
	if unstage {
		w.logf(outputGit, false, locales.OutputGitCommand("reset HEAD -- "+f.Path))
	} else {
		w.logf(outputGit, false, locales.OutputGitCommand("add -- "+f.Path))
	}
	w.gitWriteFor(rs, func(ctx context.Context, r *gitx.Repo) error {
		if unstage {
			return r.Unstage(ctx, paths...)
		}
		return r.Stage(ctx, paths...)
	}, func(err error) {
		delete(rs.pending, f.Path)
		if !w.git.isActiveRepoState(rs) {
			return
		}
		op := "stage"
		if unstage {
			op = "unstage"
		}
		w.gitFailed(err, op)
	})
}

// stageAll stages every change but the conflicts, or unstages them all
// once they are.
func (w *Workbench) stageAll() {
	rs := w.git.repoState
	if rs.repo == nil || rs.busy {
		return
	}
	unstage := rs.allStaged()
	var paths []string
	for _, f := range rs.status.Files {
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
	rs.busy = true
	if unstage {
		w.logf(outputGit, false, locales.OutputGitCommand("reset HEAD -- ."))
	} else {
		w.logf(outputGit, false, locales.OutputGitCommand("add --all"))
	}
	w.gitWriteFor(rs, func(ctx context.Context, r *gitx.Repo) error {
		if unstage {
			return r.Unstage(ctx, paths...)
		}
		return r.Stage(ctx, paths...)
	}, func(err error) {
		rs.busy = false
		if !w.git.isActiveRepoState(rs) {
			return
		}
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
	rs := w.git.repoState
	if len(files) == 0 || rs.repo == nil {
		return
	}
	title := locales.GitDiscardMany(len(files))
	if len(files) == 1 {
		title = locales.GitDiscardOne(filepath.Base(files[0]))
	}
	gen := rs.gen
	w.ask = &askRequest{
		title: title, body: locales.GitDiscardHint(), confirm: locales.GitDiscardConfirm(), danger: true,
		do: func() {
			if w.git.repoIsCurrent(rs, gen) {
				w.discardFor(rs, files)
			}
		}, open: true,
	}
}

// discard discards the changes of files, backed up first, and offers to
// undo it for a while.
func (w *Workbench) discard(files []string) {
	w.discardFor(w.git.repoState, files)
}

func (w *Workbench) discardFor(rs *repoState, files []string) {
	if rs == nil || rs.repo == nil || rs.busy {
		return
	}
	rs.busy = true
	w.logf(outputGit, false, locales.OutputGitDiscard(strings.Join(files, ", ")))
	var undo gitx.Undo
	w.gitWriteFor(rs, func(ctx context.Context, r *gitx.Repo) error {
		u, err := r.Discard(ctx, files...)
		undo = u
		return err
	}, func(err error) {
		rs.busy = false
		for _, f := range files {
			if t := w.tabFor(rs.absPath(f)); t != nil {
				w.check(t)
			}
		}
		if !w.git.isActiveRepoState(rs) {
			return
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
		gen := rs.gen
		w.toastAction(locales.GitDiscarded(len(files)), locales.ActionUndo(), func() {
			if w.git.repoIsCurrent(rs, gen) {
				w.restoreFor(rs, undo)
			}
		})
	})
}

// restore undoes a discard in the background.
func (w *Workbench) restore(undo gitx.Undo) {
	w.restoreFor(w.git.repoState, undo)
}

func (w *Workbench) restoreFor(rs *repoState, undo gitx.Undo) {
	if rs == nil {
		return
	}
	gen, ctx := rs.gen, rs.ctx
	go func() {
		err := undo.RestoreContext(ctx)
		w.updateRepo(rs, gen, func() {
			if err != nil {
				w.logf(outputGit, true, locales.OutputGitCommandFailed("restore", gitMessage(err)))
				if w.git.isActiveRepoState(rs) {
					w.toastAction(locales.GitRestoreFailed(shortMessage(err)), locales.GitRecoveryTitle(), w.gitRecoveryAction())
				}
			} else {
				w.logf(outputGit, false, locales.OutputGitCommand("restore"))
				if w.git.isActiveRepoState(rs) {
					w.toast(locales.GitRestored())
				}
			}
			if w.git.isActiveRepoState(rs) {
				w.refreshGit()
			} else if rs.sched != nil {
				rs.historyDirty.Store(true)
				rs.sched.GitDirChanged()
			}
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
	rs := w.git.repoState
	if rs.repo == nil || rs.busy || !rs.hasLast || rs.integrationBlocked() || rs.conflicts > 0 {
		return
	}
	subject := rs.last.Subject
	rs.busy = true
	w.logf(outputGit, false, locales.OutputGitCommand("reset --soft HEAD~1"))
	w.gitWriteFor(rs, func(ctx context.Context, r *gitx.Repo) error {
		return r.UndoLastCommit(ctx)
	}, func(err error) {
		rs.busy = false
		if !w.git.isActiveRepoState(rs) {
			return
		}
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
	rs := w.git.repoState
	command := "push"
	switch kind {
	case remotePull:
		command = "pull"
	case remoteFetch:
		command = "fetch"
	case remoteSync:
		command = "fetch && pull"
	}
	w.startGitRemoteFor(rs, kind, command, kind != remoteFetch, func(ctx context.Context, r *gitx.Repo, progress func(string)) error {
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
		if !w.git.isActiveRepoState(rs) {
			return
		}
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
	rs := w.git.repoState
	if w.ws == nil || w.trust.ctx == nil || !w.gitReady || rs.busy || w.gitEnv.err != nil {
		return
	}
	rs.busy = true
	w.logf(outputGit, false, locales.OutputGitCommand("init"))
	bin, gen := w.gitEnv.bin, rs.gen
	ctx, id := w.trust.ctx, w.trust.id
	go func() {
		next, err := bin.InitTrusted(ctx, id)
		w.updateCurrentRepo(rs, gen, func() {
			rs.busy = false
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
