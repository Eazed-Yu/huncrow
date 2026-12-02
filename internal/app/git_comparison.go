package app

import (
	"context"
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

const gitComparisonPath = "\x00git-comparison"

type gitComparison struct {
	left, right       string
	leftRef, rightRef string
	repoRoot          string
	folder            string
	loading           bool
	which             int
	generation        uint64
	result            gitComparisonResult
	list, files       ui.ListState
	fileScroll        ui.ScrollState
}

type gitComparisonResult struct {
	left, right string
	commits     gitx.BranchComparison
	files       []gitx.CommitFile
	err         error
	commitErr   error
	fileErr     error
}

func (w *Workbench) openGitComparison(a, b, left, right string) {
	w.openGitComparisonForPath(a, b, left, right, "")
}

func (w *Workbench) openGitComparisonForPath(a, b, left, right, folder string) {
	if w.git.repo == nil {
		return
	}
	d := &gitComparison{left: left, right: right, leftRef: a, rightRef: b, repoRoot: w.git.repo.Root(), folder: folder}
	t := w.tabFor(gitComparisonPath)
	if t == nil {
		t = &docTab{id: w.nextID, group: w.activeGroup, path: gitComparisonPath, kind: kindDiff}
		w.nextID++
		w.tabs = append(w.tabs, t)
	}
	t.diff = &diffDoc{mode: diffCompare, comparison: d}
	w.activate(t.id, true)
	w.loadGitComparison(t, d)
}

func (w *Workbench) refreshGitComparison() {
	if t := w.tabFor(gitComparisonPath); t != nil && t.diff != nil {
		d := t.diff.comparison
		if d != nil && w.git.repo.Root() == d.repoRoot && (d.leftRef == "HEAD" || d.rightRef == "" || d.result.err == gitx.ErrNotRepo) {
			w.loadGitComparison(t, d)
		}
	}
}

func (w *Workbench) loadGitComparison(t *docTab, d *gitComparison) {
	rs := w.git.repoState
	d.loading = true
	d.generation++
	seq, previous := d.generation, d.result
	a, b, folder := d.leftRef, d.rightRef, d.folder
	repo, ctx, gen := rs.repo, rs.ctx, rs.gen
	go func() {
		result := readGitComparison(ctx, repo, a, b, previous)
		if folder != "" && folder != "." {
			result.files = slices.DeleteFunc(slices.Clone(result.files), func(file gitx.CommitFile) bool {
				return !historyPathWithin(file.Path, folder) && !historyPathWithin(file.OrigPath, folder)
			})
		}
		w.updateCurrentRepo(rs, gen, func() {
			if !w.hasTab(t) || t.diff == nil || t.diff.comparison != d || seq != d.generation {
				return
			}
			restoreComparisonFiles(d, result.files)
			d.loading, d.result = false, result
			if a == "HEAD" && result.left != "" && rs.status.Head == result.left {
				d.left = branchLabel(rs.status)
			}
		})
	}()
}

func readGitComparison(ctx context.Context, repo *gitx.Repo, a, b string, previous gitComparisonResult) gitComparisonResult {
	left, err := repo.ResolveRev(ctx, a)
	if err != nil {
		return gitComparisonResult{err: err}
	}
	if b == "" {
		files, err := repo.DiffFiles(ctx, left, "")
		return gitComparisonResult{left: left, files: files, fileErr: err}
	}
	right, err := repo.ResolveRev(ctx, b)
	if err != nil {
		return gitComparisonResult{err: err}
	}
	if left == previous.left && right == previous.right && previous.commitErr == nil && previous.fileErr == nil {
		return previous
	}
	r := gitComparisonResult{left: left, right: right}
	r.commits, r.commitErr = repo.CompareRefs(ctx, left, right, gitHistoryPageSize)
	r.files, r.fileErr = repo.DiffFiles(ctx, left, right)
	return r
}

func (w *Workbench) gitComparisonView(c *ui.Context, p *theme.Palette, d *gitComparison) {
	if w.git.repo == nil || w.git.repo.Root() != d.repoRoot {
		ui.Text(c, locales.GitNotRepoTitle()).FontSize(theme.FontUI).TextColor(p.Text2).Padding(theme.Space12)
		return
	}
	if d.result.left == "" {
		msg := locales.GitLoading()
		if !d.loading && d.result.err != nil {
			msg = gitMessage(d.result.err)
		}
		ui.Text(c, msg).FontSize(theme.FontUI).TextColor(p.Text2).Padding(theme.Space12)
		return
	}
	ui.Column(c.Key("git-comparison")).Grow(1).MinHeight(0).Padding(theme.Space12).Gap(theme.Space8).
		AlignItems(ui.Stretch).Children(func() {
		if d.rightRef != "" {
			Pills(c.Key("comparison-side"), locales.GitBranchCompare(), &d.which, []Pill{
				{Text: locales.GitComparisonOnly(d.left)},
				{Text: locales.GitComparisonOnly(d.right)},
			})
			w.gitComparisonCommits(c, p, d)
		}
		ui.Text(c, locales.GitComparisonFiles()).FontSize(theme.FontUI).TextColor(p.Text).FontWeight(theme.WeightSemibold)
		w.gitComparisonFiles(c, p, d)
	})
}

func (w *Workbench) gitComparisonCommits(c *ui.Context, p *theme.Palette, d *gitComparison) {
	commits := d.result.commits.OnlyA
	if d.which == 1 {
		commits = d.result.commits.OnlyB
	}
	if d.result.commitErr != nil {
		ui.Text(c, gitMessage(d.result.commitErr)).FontSize(theme.FontUI).TextColor(p.Deleted)
		return
	}
	if len(commits) == 0 {
		ui.Text(c, locales.GitComparisonNoCommits()).FontSize(theme.FontUI).TextColor(p.Text2)
		return
	}
	keyboardRows(&d.list)
	listTheme(c, p).Shrink(0).Children(func() {
		list := ui.List(c.Key("comparison-commits"), &d.list, len(commits)).MaxHeight(theme.DialogListMax).Shrink(0).
			ItemKey(func(i int) any { return commits[i].Hash })
		list.OnShortcut(0, ui.KeyEnter, func() {
			if i := *keyboardRows(&d.list); i >= 0 && i < len(commits) {
				w.locateGitCommit(commits[i].Hash)
			}
		})
		list.Rows(func(row ui.ListRow) {
			cm := commits[row.Index]
			color := p.Text
			if row.Selected() {
				color = p.AccentText
			}
			c := row.Context
			line := ui.Row(c.Key("comparison-commit-"+cm.Hash)).Height(theme.GitRowHeight).
				Padding(0, theme.Space6).Gap(theme.Space6).AlignItems(ui.Center).Cursor(ui.CursorPointer)
			line.Children(func() {
				ui.Icon(c, icons.Commit).FontSize(theme.IconSmall).TextColor(color).Shrink(0)
				ui.Text(c, cm.Short+"  "+cm.Subject).FontSize(theme.FontUI).TextColor(color).SingleLine()
			})
			if line.RowClicked() {
				w.locateGitCommit(cm.Hash)
			}
		})
	})
}

func restoreComparisonFiles(d *gitComparison, files []gitx.CommitFile) {
	first, last := d.files.Visible()
	key := d.files.Key
	if len(files) == 0 || key == nil || last < first {
		return
	}
	anchor := key(first)
	if first < len(files) && anchor == files[first].Path && key(0) == files[0].Path {
		return
	}
	target := 0
	if d.fileScroll.Y > 0 {
		target = slices.IndexFunc(files, func(file gitx.CommitFile) bool { return file.Path == anchor })
		if target < 0 {
			target = min(first, len(files)-1)
		}
	}
	d.files.ScrollTo(target, ui.Start)
}

func (w *Workbench) gitComparisonFiles(c *ui.Context, p *theme.Palette, d *gitComparison) {
	files := d.result.files
	if d.result.fileErr != nil {
		ui.Text(c, gitMessage(d.result.fileErr)).FontSize(theme.FontUI).TextColor(p.Deleted)
		return
	}
	if len(files) == 0 {
		ui.Text(c, locales.GitComparisonNoFiles()).FontSize(theme.FontUI).TextColor(p.Text2)
		return
	}
	open := func(i int) {
		if i < 0 || i >= len(files) {
			return
		}
		file := files[i]
		abs := w.git.absPath(file.Path)
		if d.folder != "" && d.result.right == "" && file.Status != 'D' && w.ws != nil && inside(abs, w.ws.Root()) {
			path := file.Path
			if file.OrigPath != "" {
				path = file.OrigPath
			}
			w.openWorktreeComparison(abs, gitCompareSource{revision: d.result.left, path: path, label: d.left})
			return
		}
		w.openComparisonDiff(d.result.left, d.result.right, file)
	}
	at := keyboardRows(&d.files)
	listTheme(c, p).Children(func() {
		list := ui.List(c.Key("comparison-files"), &d.files, len(files)).Grow(1).MinHeight(0).
			ItemKey(func(i int) any { return files[i].Path }).TrackScroll(&d.fileScroll).
			Padding(0, theme.ScrollbarGutter, 0, 0)
		list.OnShortcut(0, ui.KeyEnter, func() { open(*at) })
		list.Rows(func(row ui.ListRow) {
			file := files[row.Index]
			gitChangedFileButton(row.Context.Key("comparison-file-"+file.Path), p, file, row.Selected()).OnClick(func() {
				d.files.Choose(row.Index)
				open(row.Index)
			})
		})
	})
}

func (w *Workbench) openComparisonDiff(left, right string, f gitx.CommitFile) {
	if w.git.repo == nil {
		return
	}
	d := &diffDoc{mode: diffCompareFile, file: w.git.absPath(f.Path), parentHash: left, commitHash: right,
		relPath: f.Path, origPath: f.OrigPath, fileStatus: f.Status}
	w.openDiffDoc(diffPath(diffCompareFile, left+"\x00"+right+"\x00"+f.Path), d)
}

func (w *Workbench) locateGitCommit(hash string) {
	g := &w.git
	w.showView(viewGit)
	g.graphCollapsed = false
	g.stash.tab = gitGraphTab
	g.locateHash = hash
	if w.locateLoadedGitCommit() {
		return
	}
	if g.historyScope != gitx.LogAll {
		g.historyScope = gitx.LogAll
		w.loadGitHistory(true)
		return
	}
	w.continueGitCommitLocation()
}

func (w *Workbench) locateLoadedGitCommit() bool {
	g := &w.git
	for _, row := range g.graphRows {
		if row.kind == graphRowCommit && row.hash == g.locateHash {
			hash := g.locateHash
			g.locateHash = ""
			if g.expandedHash != hash {
				w.toggleCommitExpand(hash)
			}
			for i, current := range g.graphRows {
				if current.kind == graphRowCommit && current.hash == hash {
					g.historyList.ScrollIntoView(i)
					break
				}
			}
			return true
		}
	}
	return false
}

func (w *Workbench) continueGitCommitLocation() {
	g := &w.git
	if g.locateHash == "" || w.locateLoadedGitCommit() || g.historyLoading || g.historyMoreBusy {
		return
	}
	if g.historyMore {
		w.loadGitHistory(false)
		return
	}
	g.locateHash = ""
	w.toast(locales.GitComparisonCommitMissing())
}
