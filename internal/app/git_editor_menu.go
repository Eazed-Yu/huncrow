package app

import (
	"context"
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/locales"
)

type gitFileTarget struct {
	file, rel, reason string
	directory         bool
	tab               *docTab
}

func (w *Workbench) gitFileTarget(file string, directory bool, t *docTab) gitFileTarget {
	out := gitFileTarget{file: file, directory: directory, tab: t}
	if file == "" {
		out.reason = locales.GitFileUnavailable()
		return out
	}
	rel, ok := w.git.relPath(file)
	out.rel = rel
	if !ok || rel == "." && !directory {
		out.reason = locales.GitFileOutsideRepo()
		return out
	}
	if directory {
		return out
	}
	f := w.git.byRel[rel]
	id := blameIdentity{repoGen: w.git.gen, rel: rel, head: w.git.status.Head, status: f}
	tracking := w.git.treeTracking
	if t != nil && t.gitTracking.identity == id {
		tracking = t.gitTracking
	}
	out.reason = gitFileTrackingReason(w.git.loaded, id, tracking)

	return out
}

func gitFileTrackingReason(loaded bool, id blameIdentity, tracking gitTracking) string {
	switch {
	case !loaded:
		return locales.GitLoading()
	case id.status.Index == '?':
		return locales.GitFileUntracked()
	case tracking.identity != id:
		return ""
	case tracking.pending:
		return locales.GitLoading()
	case tracking.err != nil:
		return locales.GitFailed(gitMessage(tracking.err))
	case tracking.known && !tracking.tracked:
		return locales.GitFileUntracked()
	}
	return ""
}

// Files absent from porcelain may be either clean or ignored. Verify the path
// when opening its menu and let the live menu update when the Git read returns.
func (w *Workbench) liveTreeRowMenu(file string) []menuEntry {
	target := w.gitFileTarget(file, w.isDir(file), w.tabFor(file))
	g := &w.git
	if !target.directory && target.reason == "" {
		id := blameIdentity{repoGen: g.gen, rel: target.rel, head: g.status.Head, status: g.byRel[target.rel]}
		if id.status.Path == "" && g.treeTracking.identity != id &&
			(target.tab == nil || target.tab.gitTracking.identity != id || !target.tab.gitTracking.known) {
			g.treeTracking = gitTracking{identity: id, pending: true}
			repo, ctx := g.repo, g.ctx
			go func() {
				tracked, committed, err := readGitTracking(ctx, repo, id)
				w.update(func() {
					if g.gen == id.repoGen && g.treeTracking.identity == id {
						g.treeTracking = gitTracking{identity: id, known: true, tracked: tracked, committed: committed, err: err}
					}
				})
			}()
		}
	}
	return []menuEntry{{Dynamic: func() []menuEntry { return w.treeRowMenuEntries(file) }}}
}

func unavailableGitText(target gitFileTarget) string {
	if target.reason != "" {
		return target.reason
	}
	return locales.GitBlameTextOnly()
}

func (w *Workbench) annotateEntry(t *docTab) menuEntry {
	label := locales.GitAnnotate()
	if t != nil && t.blame.open {
		label = locales.GitAnnotateHide()
	}
	return w.gitFileMenuItem("git.annotate", label, icons.Blame, w.annotateDisabled(t), func() {
		w.toggleAnnotate(t)
	})
}

func (w *Workbench) gitFileMenuItem(id, label string, icon *ui.SVG, reason string, action func()) menuEntry {
	return menuEntry{Action: id, Label: label, Icon: icon, Shortcut: w.shortcut(id).Text,
		Disabled: reason != "", Note: reason, Do: action}
}

func (w *Workbench) editorGitMenu(t *docTab) menuEntry {
	if t.revision != nil {
		return menuEntry{Icon: icons.Git, Label: locales.GitMenu(), Sub: []menuEntry{w.annotateEntry(t)}}
	}
	target := w.gitFileTarget(t.path, false, t)
	selectionReason := target.reason
	if selectionReason == "" && !editorHasNonEmptySelection(t.st) {
		selectionReason = locales.GitSelectionHistorySelectLines()
	}
	entries := []menuEntry{
		w.annotateEntry(t),
		w.gitFileMenuItem("git.fileHistory", locales.GitFileHistory(), icons.Recent, target.reason,
			func() { w.openFileHistory(target) }),
		w.gitFileMenuItem("git.selectionHistory", locales.GitSelectionHistoryMenu(), icons.Recent, selectionReason,
			func() { w.openSelectionHistory(t) }),
		{Sep: true},
	}
	entries = append(entries, w.gitFileCompareEntries(target)...)
	entries = append(entries, menuEntry{Sep: true})
	entries = append(entries, w.gitFileEditEntries(t, target)...)
	entries = append(entries, menuEntry{Sep: true})
	link := w.editorHostingURL(t, target)
	reason := target.reason
	if reason == "" && link == "" {
		reason = locales.GitHostingUnavailable()
	}
	entries = append(entries,
		w.gitFileMenuItem("git.openOnHosting", locales.GitOpenOnHosting(), icons.ExternalLink, reason,
			func() { w.services.OpenURL(link) }),
		w.gitFileMenuItem("git.copyHostingLink", locales.GitCopyHostingLink(), icons.Copy, reason,
			func() { w.services.WriteClipboard(link) }),
	)
	return menuEntry{Icon: icons.Git, Label: locales.GitMenu(), Sub: entries}
}

func (w *Workbench) gitFileEditEntries(t *docTab, target gitFileTarget) []menuEntry {
	stage, revert := target.reason, target.reason
	f := w.git.byRel[target.rel]
	switch {
	case stage != "":
	case w.git.writeBlocked() || f.Conflict:
		stage, revert = locales.GitOperationInProgress(), locales.GitOperationInProgress()
	case stage == "" && t.dirty():
		stage = locales.GitFileSaveBeforeStage()
	case f.Path == "" || f.Worktree == '.':
		stage = locales.GitNoUnstagedLines()
	}
	if revert == "" && (t.st.ReadOnly || t.st.DiffBase == nil) {
		revert = locales.GitNoUnstagedLines()
	}
	return []menuEntry{
		{Icon: icons.Discard, Label: locales.GitRollbackMenu(), Danger: true, Disabled: revert != "", Note: revert,
			Shortcut: w.shortcut("git.rollback").Text, Do: func() {
				w.readGutterChange(t, t.st.CursorPos().Line, func(change *gitGutterPopup) {
					if change != nil && w.activeTab() == t {
						w.revertGutterChange(change)
					}
				})
			}},
		{Icon: icons.Add, Label: locales.GitStageWholeFile(), Disabled: stage != "", Note: stage,
			Do: func() { w.stageDiffFile(t.path) }},
	}
}

func (w *Workbench) treeGitMenu(file string, directory bool) menuEntry {
	target := w.gitFileTarget(file, directory, w.tabFor(file))
	entries := []menuEntry{
		w.gitFileMenuItem("git.fileHistory", locales.GitFileHistory(), icons.Recent, target.reason,
			func() { w.openFileHistory(target) }),
		{Sep: true},
	}
	entries = append(entries, w.gitFileCompareEntries(target)...)
	return menuEntry{Icon: icons.Git, Label: locales.GitMenu(), Sub: entries}
}

func (w *Workbench) activeGitFileTarget() gitFileTarget {
	if t := w.activeTab(); t != nil && t.file() != "" {
		return w.gitFileTarget(t.file(), false, w.tabFor(t.file()))
	}
	path := w.selectedPath()
	return w.gitFileTarget(path, w.isDir(path), w.tabFor(path))
}

func (w *Workbench) gitFileAction(action string) {
	t := w.activeTab()
	target := w.activeGitFileTarget()
	switch action {
	case "git.annotate":
		w.toggleAnnotate(t)
	case "git.fileHistory":
		w.openFileHistory(target)
	case "git.selectionHistory":
		w.openSelectionHistory(t)
	case "git.compareWithRevision":
		w.openGitRevisionPicker(target, false)
	case "git.compareWithBranch":
		w.openGitRevisionPicker(target, true)
	case "git.compareWithStaged":
		w.compareGitFile(target, "", locales.GitLogIndex())
	case "git.compareWithHead":
		w.compareGitFile(target, "HEAD", "HEAD")
	case "git.openOnHosting", "git.copyHostingLink":
		if target.reason != "" {
			w.toast(target.reason)
			return
		}
		link := w.editorHostingURL(t, target)
		if link == "" {
			w.toast(locales.GitHostingUnavailable())
		} else if action == "git.openOnHosting" {
			w.services.OpenURL(link)
		} else {
			w.services.WriteClipboard(link)
		}
	}
}

type editorGitHosting struct {
	generation     uint64
	pending, ready bool
	remotes        []gitx.Remote
}

func (w *Workbench) invalidateEditorGitHosting() {
	g := &w.git
	g.fileHosting = editorGitHosting{generation: g.fileHosting.generation + 1}
}

func (w *Workbench) loadEditorGitHosting() {
	g := &w.git
	if g.repo == nil || g.fileHosting.ready || g.fileHosting.pending {
		return
	}
	g.fileHosting.pending = true
	repo, ctx, gen, seq := g.repo, g.ctx, g.gen, g.fileHosting.generation
	go func() {
		remotes, err := repo.Remotes(ctx)
		w.update(func() {
			if g.gen != gen || g.fileHosting.generation != seq {
				return
			}
			g.fileHosting = editorGitHosting{generation: seq, ready: true, remotes: remotes}
			if err != nil && !errors.Is(err, context.Canceled) {
				w.logf(outputGit, true, locales.OutputGitCommandFailed("remote", gitMessage(err)))
			}
		})
	}()
}

func hostingCurrentRef(status gitx.Status) string {
	if status.Detached || strings.TrimSpace(status.Branch) == "" {
		return status.Head
	}
	return status.Branch
}

func (w *Workbench) editorHostingURL(t *docTab, target gitFileTarget) string {
	if t == nil || t.kind != kindText || t.st == nil || t.path != target.file || target.reason != "" {
		return ""
	}
	start, end, selected := editorLineRange(t.st)
	if !selected {
		start, end = 0, 0
	}
	if w.git.status.Head == "" {
		return ""
	}
	id := w.blameIdentity(t)
	if id.status.Index == 'A' || t.gitTracking.identity == id && t.gitTracking.known && !t.gitTracking.committed {
		return ""
	}
	ref, path := hostingCurrentRef(w.git.status), id.headPath()
	return editorHostingLink(w.git.fileHosting.remotes, func(h gitx.Hosting) string {
		return h.FileURL(ref, path, start, end)
	})
}

func editorHostingLink(remotes []gitx.Remote, build func(gitx.Hosting) string) string {
	var first string
	for _, remote := range remotes {
		h, ok := gitx.ParseHosting(remote.FetchURL, gitx.HostUnknown)
		if !ok {
			continue
		}
		if link := build(h); link != "" {
			if remote.Name == "origin" {
				return link
			}
			if first == "" {
				first = link
			}
		}
	}
	return first
}

func (w *Workbench) hostingCommitURL(hash string) string {
	return editorHostingLink(w.git.fileHosting.remotes, func(h gitx.Hosting) string {
		return h.CommitURL(hash)
	})
}
