package app

import (
	"context"
	"errors"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/locales"
)

func (w *Workbench) selectedGitChanges() []gitx.FileStatus {
	g := &w.git
	var files []gitx.FileStatus
	for _, f := range g.status.Files {
		if g.changesSelection.paths[f.Path] {
			files = append(files, f)
		}
	}
	slices.SortFunc(files, func(a, b gitx.FileStatus) int { return strings.Compare(a.Path, b.Path) })
	return files
}

func (w *Workbench) changeRowMenu(row gitChangeRow) []menuEntry {
	if row.directory() {
		return w.gitChangeMenu(row.files)
	}
	selection := &w.git.changesSelection
	if !selection.paths[row.path] {
		selection.choose([]string{row.path}, 0, false, false)
	}
	return w.gitChangeMenu(w.selectedGitChanges())
}

func (w *Workbench) gitChangeMenu(files []gitx.FileStatus) []menuEntry {
	cap := gitCapabilities(files)
	busy := w.git.busy
	writeBlocked := w.git.writeBlocked()
	var entries []menuEntry
	if subPaths := submodulePathsFromFiles(files); len(subPaths) > 0 {
		if len(files) == 1 && files[0].Submodule {
			sub := files[0]
			entries = append(entries, menuEntry{
				Icon:  icons.Repo,
				Label: locales.GitSubmoduleOpenRepo(),
				Do:    func() { w.openSubmoduleRepo(sub) },
			})
		}
		entries = append(entries,
			menuEntry{
				Icon:     icons.Pull,
				Label:    locales.GitSubmoduleUpdateOne(),
				Disabled: writeBlocked,
				Do: func() {
					w.runSubmoduleUpdate(gitx.SubmoduleUpdateOptions{Paths: subPaths, Init: true, Recursive: true})
				},
			},
			menuEntry{
				Icon:     icons.Sync,
				Label:    locales.GitSubmoduleSyncURL(),
				Disabled: writeBlocked,
				Do:       func() { w.runSubmoduleSync(subPaths, true) },
			},
			menuEntry{Sep: true},
		)
	}
	if conflicts := w.gitConflictMenu(files); len(conflicts) > 0 {
		entries = append(entries, conflicts...)
		entries = append(entries, menuEntry{Sep: true})
	}
	return append(entries,
		menuEntry{Icon: icons.Add, Label: locales.GitStage(), Disabled: busy || !cap.stage, Do: func() { w.stageChanges(files, false) }},
		menuEntry{Icon: icons.Minus, Label: locales.GitUnstage(), Disabled: busy || !cap.unstage, Do: func() { w.stageChanges(files, true) }},
		menuEntry{Icon: icons.Diff, Label: locales.GitShowDiff(), Shortcut: w.shortcut("git.showChangesDiff").Text, Disabled: !cap.diff, Do: func() { w.showGitChangeDiffs(files) }},
		menuEntry{Icon: icons.OpenFile, Label: locales.GitOpenFile(), Shortcut: w.shortcut("git.openChangesFile").Text, Disabled: !cap.open, Do: func() { w.openGitChangeFiles(files) }},
		menuEntry{Icon: icons.Recent, Label: locales.GitStashSelected(), Disabled: busy || len(files) == 0, Do: func() {
			w.openStashForm(stashChangePaths(files))
		}},
		menuEntry{Icon: icons.Discard, Label: locales.GitRollbackMenu(), Shortcut: w.shortcut("git.rollbackChanges").Text, Danger: true, Disabled: busy || !cap.rollback, Do: func() { w.rollbackGitChanges(files) }},
		menuEntry{Sep: true},
		menuEntry{Icon: icons.Copy, Label: locales.ActionCopyPath(), Disabled: len(files) == 0, Do: func() { w.copyGitChangePaths(files, true) }},
		menuEntry{Icon: icons.Copy, Label: locales.ActionCopyRelativePath(), Disabled: len(files) == 0, Do: func() { w.copyGitChangePaths(files, false) }},
		menuEntry{Icon: icons.Files, Label: locales.ActionRevealInFiles(), Disabled: !cap.reveal, Do: func() { w.revealGitChanges(files) }},
		menuEntry{Label: locales.GitIgnore(), Disabled: busy || !cap.ignore, Sub: []menuEntry{
			{Label: locales.GitIgnoreFile(), Do: func() { w.ignoreGitChanges(files, false) }},
			{Label: locales.GitIgnoreExtension(), Disabled: !cap.extension, Do: func() { w.ignoreGitChanges(files, true) }},
		}},
		menuEntry{Icon: icons.Delete, Label: locales.ActionDelete(), Disabled: busy || !cap.delete, Danger: true, Do: func() { w.deleteGitChanges(files) }},
	)
}

func stashChangePaths(files []gitx.FileStatus) []string {
	var paths []string
	for _, file := range files {
		paths = append(paths, file.Path)
		if file.OrigPath != "" {
			paths = append(paths, file.OrigPath)
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

func (w *Workbench) stageChanges(files []gitx.FileStatus, unstage bool) {
	rs := w.git.repoState
	if rs.busy || rs.repo == nil {
		return
	}
	var paths []string
	for _, f := range files {
		cap := gitCapabilities([]gitx.FileStatus{f})
		if rs.pending[f.Path] || (unstage && !cap.unstage) || (!unstage && !cap.stage) {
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
	op := "stage"
	if unstage {
		op = "unstage"
	}
	w.gitWriteFor(rs, func(ctx context.Context, r *gitx.Repo) error {
		if unstage {
			return r.Unstage(ctx, paths...)
		}
		return r.Stage(ctx, paths...)
	}, func(err error) {
		rs.busy = false
		if w.git.isActiveRepoState(rs) {
			w.gitFailed(err, op)
		}
	})
}

func (w *Workbench) toggleSelectedGitChanges() {
	files := w.selectedGitChanges()
	cap := gitCapabilities(files)
	w.stageChanges(files, !cap.stage)
}

func (w *Workbench) showGitChangeDiffs(files []gitx.FileStatus) {
	if len(files) == 1 && files[0].Submodule {
		if files[0].Conflict {
			w.openMergeConflict(files[0].Path)
		} else {
			w.openSubmoduleRepo(files[0])
		}
		return
	}
	for _, f := range files {
		if f.Submodule {
			continue
		}
		w.openGitFileDiff(f)
		if len(files) > 1 {
			w.pinGitFileDiff(f)
		}
	}
}

func (w *Workbench) openGitChangeFiles(files []gitx.FileStatus) {
	if len(files) == 1 && files[0].Submodule {
		if files[0].Conflict {
			w.openMergeConflict(files[0].Path)
		} else {
			w.openSubmoduleRepo(files[0])
		}
		return
	}
	for _, f := range files {
		if f.Submodule {
			continue
		}
		w.openGitChangeFile(f)
	}
}

func (w *Workbench) rollbackGitChanges(files []gitx.FileStatus) {
	if w.git.busy {
		return
	}
	var paths []string
	for _, f := range files {
		if !f.Conflict {
			paths = append(paths, f.Path)
		}
	}
	w.askDiscard(paths)
}

func (w *Workbench) copyGitChangePaths(files []gitx.FileStatus, absolute bool) {
	paths := make([]string, 0, len(files))
	for _, f := range files {
		p := f.Path
		if absolute {
			p = w.git.absPath(f.Path)
		}
		paths = append(paths, p)
	}
	w.services.WriteClipboard(strings.Join(paths, "\n"))
}

func (w *Workbench) revealGitChanges(files []gitx.FileStatus) {
	if w.ws == nil {
		return
	}
	for i := len(files) - 1; i >= 0; i-- {
		if gitChangeHasWorktree(files[i]) {
			w.revealPath(w.git.absPath(files[i].Path))
		}
	}
}

var gitIgnoreEscapes = strings.NewReplacer("\\", "\\\\", "*", "\\*", "?", "\\?", "[", "\\[", " ", "\\ ")

func gitIgnorePatterns(files []gitx.FileStatus, extension bool) []string {
	var patterns []string
	for _, f := range files {
		if f.Index != '?' {
			continue
		}
		pattern := "/" + gitIgnoreEscapes.Replace(f.Path)
		if extension {
			ext := path.Ext(f.Path)
			if ext == "" || ext == "." {
				continue
			}
			pattern = "*" + gitIgnoreEscapes.Replace(ext)
		}
		patterns = append(patterns, pattern)
	}
	slices.Sort(patterns)
	return slices.Compact(patterns)
}

func (w *Workbench) ignoreGitChanges(files []gitx.FileStatus, extension bool) {
	rs := w.git.repoState
	patterns := gitIgnorePatterns(files, extension)
	if rs.busy || rs.repo == nil || len(patterns) == 0 {
		return
	}
	rs.busy = true
	w.gitWriteFor(rs, func(ctx context.Context, r *gitx.Repo) error {
		return r.Ignore(ctx, patterns...)
	}, func(err error) {
		rs.busy = false
		if w.git.isActiveRepoState(rs) {
			w.gitFailed(err, "ignore")
		}
	})
}

func (w *Workbench) deleteGitChanges(files []gitx.FileStatus) {
	var paths []string
	for _, f := range files {
		if f.Index == '?' {
			paths = append(paths, w.git.absPath(f.Path))
		}
	}
	if len(paths) == 1 {
		w.trash(paths[0])
	} else if len(paths) > 1 && w.ws != nil {
		gen := w.wsGen
		w.ask = &askRequest{
			title: locales.ConfirmTrashTitle(strings.Join(gitChangeBaseNames(paths), ", ")),
			body:  locales.ConfirmTrashBody(), confirm: locales.ActionDelete(), danger: true, open: true,
			do: func() {
				if gen == w.wsGen {
					w.movePathsToTrash(paths)
				}
			},
		}
	}
}

func gitChangeBaseNames(paths []string) []string {
	names := make([]string, 0, len(paths))
	for _, file := range paths {
		names = append(names, filepath.Base(file))
	}
	return names
}

type gitLineCount struct{ added, deleted int }

func (w *Workbench) loadGitLineCounts() {
	g := &w.git
	rs := g.repoState
	if g.changesCancel != nil {
		g.changesCancel()
	}
	g.changesCountSeq++
	seq := g.changesCountSeq
	var paths []string
	for _, f := range rs.trackedFiles {
		if checkOf(f) == ui.CheckMixed {
			paths = append(paths, f.Path)
		}
	}
	if len(paths) == 0 || rs.repo == nil || rs.ctx == nil {
		g.changesCounts = nil
		return
	}
	ctx, cancel := context.WithCancel(rs.ctx)
	g.changesCancel = cancel
	repo, gen, enc := rs.repo, rs.gen, w.fallbackEncoding()
	go func() {
		defer cancel()
		counts := map[string]gitLineCount{}
		var failures []error
		for _, path := range paths {
			if ctx.Err() != nil {
				return
			}
			from, err := repo.FileVersions(ctx, path)
			if err != nil {
				if !errors.Is(err, context.Canceled) && !errors.Is(err, gitx.ErrChanged) {
					failures = append(failures, err)
				}
				continue
			}
			old, a := blobText(path, from.Head, enc)
			new, b := blobText(path, from.Worktree, enc)
			if !a || !b {
				continue
			}
			var count gitLineCount
			for _, h := range gitx.LineChanges(old, new) {
				count.added += h.Count
				count.deleted += h.BaseCount
			}
			counts[path] = count
		}
		w.updateCurrentRepo(rs, gen, func() {
			if seq == g.changesCountSeq {
				g.changesCounts = counts
				for _, err := range failures {
					w.logf(outputGit, true, locales.OutputGitCommandFailed("diff", gitMessage(err)))
				}
			}
		})
	}()
}
