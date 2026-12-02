package app

import (
	"context"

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
	loading           bool
	which             int
	generation        uint64
	result            gitComparisonResult
	list, files       ui.ListState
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
	if w.git.repo == nil {
		return
	}
	d := &gitComparison{left: left, right: right, leftRef: a, rightRef: b, repoRoot: w.git.repo.Root()}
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
		if d != nil && w.git.repo.Root() == d.repoRoot && (d.leftRef == "HEAD" || d.result.err == gitx.ErrNotRepo) {
			w.loadGitComparison(t, d)
		}
	}
}

func (w *Workbench) loadGitComparison(t *docTab, d *gitComparison) {
	d.loading = true
	d.generation++
	seq, previous := d.generation, d.result
	a, b := d.leftRef, d.rightRef
	repo, ctx, gen := w.git.repo, w.git.ctx, w.git.gen
	go func() {
		result := readGitComparison(ctx, repo, a, b, previous)
		w.update(func() {
			if gen != w.git.gen || !w.hasTab(t) || t.diff == nil || t.diff.comparison != d || seq != d.generation {
				return
			}
			d.loading, d.result = false, result
			if a == "HEAD" && result.left != "" && w.git.status.Head == result.left {
				d.left = branchLabel(w.git.status)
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
	ui.List(c.Key("comparison-commits"), &d.list, len(commits)).MaxHeight(theme.DialogListMax).Shrink(0).
		ItemKey(func(i int) any { return commits[i].Hash }).Rows(func(row ui.ListRow) {
		cm := commits[row.Index]
		branchMenuButton(row.Context, p, menuEntry{Label: cm.Short + "  " + cm.Subject, Icon: icons.Commit}).
			OnClick(func() { w.locateGitCommit(cm.Hash) })
	})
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
	left, right := d.result.left, d.result.right
	ui.List(c.Key("comparison-files"), &d.files, len(files)).Grow(1).MinHeight(0).
		ItemKey(func(i int) any { return files[i].Path }).Rows(func(row ui.ListRow) {
		f := files[row.Index]
		gitChangedFileButton(row.Context, p, f).OnClick(func() { w.openComparisonDiff(left, right, f) })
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
