package app

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

type revisionChoice struct {
	ref, label, detail string
	icon               *ui.SVG
}

type gitRevisionPicker struct {
	branchesOnly     bool
	query            string
	choices, visible []revisionChoice
	list             ui.ListState
	loading          bool
}

func (w *Workbench) gitFileCompareEntries(target gitFileTarget) []menuEntry {
	fileReason := target.reason
	if fileReason == "" && target.directory {
		fileReason = locales.GitCompareFileOnly()
	}
	return []menuEntry{
		w.gitFileMenuItem("git.compareWithRevision", locales.GitCompareRevisionMenu(), icons.Diff, fileReason,
			func() { w.openGitRevisionPicker(target, false) }),
		w.gitFileMenuItem("git.compareWithBranch", locales.GitCompareBranchMenu(), icons.Branch, target.reason,
			func() { w.openGitRevisionPicker(target, true) }),
		w.gitFileMenuItem("git.compareWithStaged", locales.GitCompareWithStaged(), icons.Diff, fileReason,
			func() { w.compareGitFile(target, "", locales.GitLogIndex()) }),
		w.gitFileMenuItem("git.compareWithHead", locales.GitCompareWithHead(), icons.Diff, fileReason,
			func() { w.compareGitFile(target, "HEAD", "HEAD") }),
	}
}

func (w *Workbench) openGitRevisionPicker(target gitFileTarget, branchesOnly bool) {
	if target.reason != "" {
		w.toast(target.reason)
		return
	}
	if target.directory && !branchesOnly {
		w.toast(locales.GitCompareFileOnly())
		return
	}
	picker := &gitRevisionPicker{branchesOnly: branchesOnly, loading: true}
	title := locales.GitCompareRevisionTitle()
	if branchesOnly {
		title = locales.GitCompareBranchTitle()
	}
	rs := target.repo
	if rs == nil {
		rs = w.git.repoState
	}
	if rs == nil || rs.repo == nil {
		w.toast(locales.GitFileOutsideRepo())
		return
	}
	rsGen := rs.gen
	d := &formDialog{id: "compare-revision-picker", title: title, primary: locales.GitCompareConfirm(),
		wide: true, repoBound: true, repo: rs, noEnterSubmit: true}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) { picker.view(c, p, d) }
	d.available = func() bool {
		return picker.revision() != "" && !picker.loading && w.git.repoValid(rs, rsGen) && rs.repo != nil
	}
	d.submit = func() { w.submitRevisionCompare(d, picker, target) }
	w.showForm(d)
	if w.form != d {
		return
	}
	gitFormRead(w, d, func(repo *gitx.Repo, ctx context.Context) ([]revisionChoice, error) {
		return readRevisionChoices(ctx, repo, branchesOnly)
	}, func(choices []revisionChoice, err error) {
		picker.loading, picker.choices = false, choices
		picker.filterChoices()
		if err != nil {
			d.err = gitMessage(err)
		}
	})
}

func readRevisionChoices(ctx context.Context, repo *gitx.Repo, branchesOnly bool) ([]revisionChoice, error) {
	branches, err := repo.Branches(ctx)
	if err != nil {
		return nil, err
	}
	var out []revisionChoice
	for _, branch := range branches {
		item := branchItem{branch: branch}
		out = append(out, revisionChoice{ref: item.ref(), label: branch.Name, detail: branch.Subject, icon: icons.Branch})
	}
	if branchesOnly {
		return out, nil
	}
	tags, err := repo.Tags(ctx)
	if err != nil {
		return out, err
	}
	for _, tag := range tags {
		if tag.Commit != "" {
			item := branchItem{tag: tag}
			out = append(out, revisionChoice{ref: item.ref(), label: tag.Name, detail: tag.Subject, icon: icons.KindField})
		}
	}
	log, err := repo.Log(ctx, gitx.LogOptions{Limit: gitHistoryPageSize, Scope: gitx.LogHead})
	for _, cm := range log.Commits {
		out = append(out, revisionChoice{ref: cm.Hash, label: cm.Short, detail: cm.Subject, icon: icons.Commit})
	}
	return out, err
}

func (p *gitRevisionPicker) revision() string {
	if p.list.Selected != nil {
		if i := *p.list.Selected; i >= 0 && i < len(p.visible) {
			return p.visible[i].ref
		}
	}
	if p.branchesOnly {
		return ""
	}
	return strings.TrimSpace(p.query)
}

func (p *gitRevisionPicker) filterChoices() {
	query := strings.TrimSpace(p.query)
	filter := strings.ToLower(query)
	var visible []revisionChoice
	for _, item := range p.choices {
		if filter == "" || strings.Contains(strings.ToLower(item.label+" "+item.detail+" "+item.ref), filter) {
			visible = append(visible, item)
		}
	}
	p.visible = visible
	selected := -1
	if len(visible) > 0 {
		selected = max(0, slices.IndexFunc(visible, func(item revisionChoice) bool {
			return item.ref == query || item.label == query
		}))
	}
	keyboardRows(&p.list)
	p.list.Choose(selected)
	p.list.ScrollTo(max(0, selected), ui.Start)
}

func resolveComparisonRevision(ctx context.Context, repo *gitx.Repo, ref string) (string, error) {
	return repo.ResolveRev(ctx, strings.TrimSpace(ref))
}

func (w *Workbench) submitRevisionCompare(d *formDialog, p *gitRevisionPicker, target gitFileTarget) {
	ref := p.revision()
	if ref == "" {
		return
	}
	d.running, d.err = true, ""
	gitFormRead(w, d, func(repo *gitx.Repo, ctx context.Context) (string, error) {
		return resolveComparisonRevision(ctx, repo, ref)
	}, func(hash string, err error) {
		d.running = false
		if err != nil {
			d.err = locales.GitCompareInvalidRevision(gitMessage(err))
			return
		}
		w.dismissForm(d)
		label := ref
		if i := slices.IndexFunc(p.choices, func(item revisionChoice) bool { return item.ref == ref }); i >= 0 {
			label = p.choices[i].label
		}
		if target.directory {
			w.openGitComparisonForPathIn(d.repo, hash, "", label, locales.GitLogWorkingTree(), target.rel)
		} else {
			w.compareGitFile(target, hash, label)
		}
	})
}

func (p *gitRevisionPicker) view(c *ui.Context, palette *theme.Palette, d *formDialog) {
	placeholder := locales.GitCompareRevisionPlaceholder()
	if p.branchesOnly {
		placeholder = locales.GitCompareBranchPlaceholder()
	}
	d.input(c.Key("compare-revision-search"), palette, locales.GitCompareSearch(), &p.query, true).
		Grow(0).Shrink(0).Basis(theme.ButtonHeight).Placeholder(placeholder).OnChange(func() {
		d.err = ""
		p.filterChoices()
	}).OnSubmit(d.trySubmit)
	if p.loading {
		ui.Text(c, locales.GitLoading()).TextColor(palette.Text2)
		return
	}
	visible := p.visible
	if len(visible) == 0 {
		ui.Text(c, locales.GitCompareNoMatchingItems()).TextColor(palette.Text2)
		return
	}
	height := min(theme.GitRevisionListHeight, float32(len(visible))*theme.GitRowHeight)
	listTheme(c, palette).Grow(0).Shrink(0).Basis(height).Children(func() {
		ui.List(c.Key("compare-revision-list"), &p.list, len(visible)).Grow(1).MinHeight(0).
			ItemKey(func(i int) any { return visible[i].ref }).OnChange(func() { d.err = "" }).OnSubmit(d.trySubmit).
			Rows(func(row ui.ListRow) { revisionPickerRow(row, palette, visible[row.Index]) })
	})
}

func revisionPickerRow(row ui.ListRow, palette *theme.Palette, item revisionChoice) {
	c, color := row.Context, palette.Text
	if row.Selected() {
		color = palette.AccentText
	}
	ui.Row(c.Key("compare-revision-"+item.ref)).Height(theme.GitRowHeight).Gap(theme.Space6).
		Padding(0, theme.Space6).Cursor(ui.CursorPointer).Label(item.label).Tooltip(item.ref).Children(func() {
		ui.Icon(c, item.icon).FontSize(theme.IconSmall).TextColor(color).Shrink(0)
		ui.Text(c, item.label).FontSize(theme.FontUI).TextColor(color).SingleLine()
		ui.Text(c, item.detail).FontSize(theme.FontCaption).TextColor(palette.Text3).SingleLine().MinWidth(0).Grow(1)
	})
}
