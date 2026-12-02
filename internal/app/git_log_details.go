package app

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

func (w *Workbench) loadGitLogDetail(hash string) {
	s := &w.git.log
	rs := w.gitLogRepo()
	if rs == nil || rs.repo == nil || s.detailHash == hash {
		return
	}
	s.detailGeneration++
	seq, gen, repo, ctx := s.detailGeneration, rs.gen, rs.repo, rs.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	s.detailHash, s.detailError, s.detail = hash, "", gitx.CommitDetail{}
	s.files.Clear()
	s.fileCollapsed = nil
	s.fileList.ScrollTo(0, ui.Start)
	go func() {
		d, err := repo.CommitDetails(ctx, hash)
		w.updateGitLogRepo(rs, gen, func() {
			if s.detailGeneration != seq {
				return
			}
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					s.detailError = shortMessage(err)
				}
				return
			}
			s.detail = d
		})
	}()
}

func (w *Workbench) gitLogDetails(c *ui.Context, p *theme.Palette) {
	s := &w.git.log
	ui.Column(c.Key("git-log-details")).Grow(1).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch).Clip().Children(func() {
		switch {
		case s.detailHash == "":
			ui.Text(c, locales.GitLogSelectCommit()).FontSize(theme.FontUI).TextColor(p.Text2).Padding(theme.Space8)
		case s.detailError != "":
			ui.Text(c, s.detailError).FontSize(theme.FontUI).TextColor(p.Deleted).Padding(theme.Space8)
		case s.detail.Hash == "":
			ui.Text(c, locales.GitCommitLoading()).FontSize(theme.FontUI).TextColor(p.Text2).Padding(theme.Space8)
		default:
			w.gitLogDetailMessage(c, p, s.detail)
			if !w.gitFileHistoryDetail(c, p, s.detail) {
				w.gitLogDetailFiles(c, p, s.detail)
			}
		}
	})
}

func (w *Workbench) gitLogDetailMessage(c *ui.Context, p *theme.Palette, d gitx.CommitDetail) {
	s := &w.git.log
	ui.Scroll(c.Key("git-log-detail-meta")).Column().AlignItems(ui.Stretch).Shrink(0).
		MaxHeight(theme.GitLogMetadataHeight).Padding(theme.Space8).Gap(theme.Space4).Children(func() {
		ui.Text(c, d.Subject).FontSize(theme.FontBody).FontWeight(theme.WeightSemibold).TextColor(p.Text).Selectable()
		if d.Body != "" {
			ui.Text(c, d.Body).FontSize(theme.FontUI).TextColor(p.Text).Selectable()
		}
		author := d.Author
		if d.Email != "" {
			author += " <" + d.Email + ">"
		}
		ui.Text(c, locales.GitLogDetailAuthor(author, historyDisplayDate(d.When))).FontSize(theme.FontCaption).TextColor(p.Text2).Selectable()
		ui.Text(c, d.Hash).Font(theme.CodeFont).FontSize(theme.FontCaption).TextColor(p.Text2).Selectable()
		for _, cm := range s.tableCommits() {
			if cm.Hash == d.Hash && len(cm.Refs) > 0 {
				names := make([]string, len(cm.Refs))
				for i, ref := range cm.Refs {
					names[i] = ref.Name
				}
				ui.Text(c, locales.GitLogDetailRefs(strings.Join(names, ", "))).FontSize(theme.FontCaption).TextColor(p.Text2)
				break
			}
		}
		for _, parent := range d.Parents {
			branchMenuButton(c.Key("git-log-parent-"+parent), p, menuEntry{
				Icon: icons.Commit, Label: locales.GitLogParent(gitLogShort(parent)), Note: parent,
			}).OnClick(func() { w.jumpGitLogParent(parent) })
		}
	})
}

func gitLogShort(hash string) string { return hash[:min(len(hash), 7)] }

func (w *Workbench) jumpGitLogParent(hash string) {
	s := &w.git.log
	rs := w.gitLogRepo()
	for _, cm := range s.commits {
		if cm.Hash == hash {
			w.selectGitLogCommit(cm)
			return
		}
	}
	if rs == nil || rs.repo == nil {
		return
	}
	s.detailGeneration++
	seq, gen, repo, ctx := s.detailGeneration, rs.gen, rs.repo, rs.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		res, err := repo.Log(ctx, gitx.LogOptions{Text: hash, Limit: 1})
		w.updateGitLogRepo(rs, gen, func() {
			if seq != s.detailGeneration {
				return
			}
			if err != nil {
				w.gitFailed(err, "log")
				return
			}
			if res.Exact == nil {
				w.toast(locales.GitComparisonCommitMissing())
				return
			}
			w.selectGitLogCommit(*res.Exact)
		})
	}()
}

func (w *Workbench) gitLogDetailFiles(c *ui.Context, p *theme.Palette, d gitx.CommitDetail) {
	s := &w.git.log
	if folder := historyFolder(s.state); folder != "" && folder != "." {
		d.Files = slices.DeleteFunc(slices.Clone(d.Files), func(file gitx.CommitFile) bool {
			return !historyPathWithin(file.Path, folder) && !historyPathWithin(file.OrigPath, folder)
		})
	}
	ui.Row(c.Key("git-log-file-tools")).Shrink(0).Height(theme.GitRowHeight).Padding(0, theme.Space8).
		BorderWidth(theme.Hairline, 0, theme.Hairline, 0).BorderColor(p.Line).Children(func() {
		gitLogCell(c, p.Text2, locales.GitLogChangedFiles(), 0)
		icon, label := icons.ListTree, locales.GitChangesTree()
		if s.state.FileTree {
			icon, label = icons.List, locales.GitChangesFlat()
		}
		IconButton{Icon: icon, Label: label}.Build(c.Key("git-log-file-layout")).OnClick(func() { s.state.FileTree = !s.state.FileTree })
	})
	if len(d.Files) == 0 {
		ui.Text(c, locales.GitComparisonNoFiles()).FontSize(theme.FontUI).TextColor(p.Text2).Padding(theme.Space8)
		return
	}
	byPath := make(map[string]gitx.CommitFile, len(d.Files))
	files := make([]gitx.FileStatus, len(d.Files))
	for i, file := range d.Files {
		byPath[file.Path] = file
		files[i] = gitx.FileStatus{Path: file.Path, OrigPath: file.OrigPath, Worktree: file.Status}
	}
	rows := gitChangeRows(files, s.state.FileTree, s.fileCollapsed)
	listTheme(c, p).Children(func() {
		ui.List(c.Key("git-log-changed-files"), &s.fileList, len(rows)).Grow(1).MinHeight(0).
			ItemKey(func(i int) any { return rows[i].path }).Selection(&s.files).
			Rows(func(row ui.ListRow) {
				item := rows[row.Index]
				w.gitLogDetailFileRow(row, p, d, byPath[item.path], item)
			})
	})
}

func (w *Workbench) gitLogDetailFileRow(row ui.ListRow, p *theme.Palette, d gitx.CommitDetail, file gitx.CommitFile, item gitChangeRow) {
	c, s := row.Context, &w.git.log
	base := gitChangedFileStyle(ui.Row(c.Key(item.path))).
		Padding(0, theme.Space6, 0, theme.Space6+float32(item.depth)*theme.Space10)
	color := p.Text
	if row.Selected() {
		color = p.AccentText
	}
	if item.directory() {
		icon := icons.ChevronDown
		if s.fileCollapsed[item.path] {
			icon = icons.ChevronRight
		}
		base.Children(func() {
			ui.Icon(c, icon).FontSize(theme.TreeChevron).TextColor(color).Shrink(0)
			ui.Text(c, item.name).FontSize(theme.FontUI).TextColor(color).SingleLine().MinWidth(0).Grow(1)
		})
		if base.RowClicked() {
			if s.fileCollapsed == nil {
				s.fileCollapsed = map[string]bool{}
			}
			s.fileCollapsed[item.path] = !s.fileCollapsed[item.path]
		}
		return
	}
	base.Label(file.Path).Tooltip(file.Path).Children(func() {
		label := file.Path
		if s.state.FileTree {
			label = item.name
		}
		gitChangedFileContent(c, p, file, label, color)
	})
	if base.RowClicked() {
		w.openCommitDiffFor(w.gitLogRepo(), d, file)
	}
	w.contextMenu(base, func() []menuEntry {
		if !s.files.Has(file.Path) {
			s.files.Clear()
			s.files.Add(file.Path)
			s.fileList.Choose(row.Index)
		}
		var paths []string
		for _, f := range d.Files {
			if s.files.Has(f.Path) {
				paths = append(paths, f.Path)
			}
		}
		return []menuEntry{{Icon: icons.Diff, Label: locales.GitLogCompareLocal(), Do: func() { w.openGitLogLocalFiles(d.Hash, paths) }}}
	})
}

func (w *Workbench) openFirstGitLogFile() {
	s := &w.git.log
	d := s.detail
	rows := s.tableCommits()
	if i := *keyboardRows(&s.list); i < 0 || i >= len(rows) || rows[i].Hash != d.Hash {
		return
	}
	if cm, ok := s.fileHistoryDetailCommit(d.Hash); ok {
		if f, found := historyCommitFile(d.Files, cm.Path); found {
			w.openCommitDiffFor(w.gitLogRepo(), d, f)
		}
		return
	}
	if len(d.Files) > 0 {
		w.openCommitDiffFor(w.gitLogRepo(), d, d.Files[0])
	}
}

func (w *Workbench) openGitLogLocalFiles(hash string, paths []string) {
	rs := w.gitLogRepo()
	if rs == nil || rs.repo == nil {
		return
	}
	repo, ctx, gen := rs.repo, rs.ctx, rs.gen
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		files, err := repo.DiffFiles(ctx, hash, "")
		w.updateGitLogRepo(rs, gen, func() {
			if err != nil {
				w.gitFailed(err, "diff")
				return
			}
			opened := false
			for _, file := range files {
				if slices.Contains(paths, file.Path) || slices.Contains(paths, file.OrigPath) {
					w.openComparisonDiffFor(rs, hash, "", file)
					opened = true
				}
			}
			if !opened {
				w.toast(locales.GitComparisonNoFiles())
			}
		})
	}()
}
