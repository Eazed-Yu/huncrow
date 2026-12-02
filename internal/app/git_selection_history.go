package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/document"
	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

const gitSelectionHistoryPath = "\x00selection-history"

type gitSelectionHistory struct {
	repo                       *repoState
	file, head, headText       string
	start, end                 int
	selectedStart, selectedEnd int
	repoGen, run               uint64
	loading                    bool
	err                        error
	commits                    []gitx.LogCommit
	list                       ui.ListState
	scroll                     ui.ScrollState
	selection                  ui.Selection[string]
	split                      float32
	diff                       *historyDiff
}

func editorLineRange(st *editor.State) (start, end int, selected bool) {
	start = st.Buffer.LineCount()
	for _, sel := range st.Selections() {
		if sel.Anchor == sel.Head {
			continue
		}
		lo, hi := st.Buffer.Pos(min(sel.Anchor, sel.Head)), st.Buffer.Pos(max(sel.Anchor, sel.Head))
		last := hi.Line + 1
		if hi.Col == 0 {
			last--
		}
		start, end, selected = min(start, lo.Line), max(end, last), true
	}
	if !selected {
		start = st.CursorPos().Line
		end = start + 1
	}
	return start, end, selected
}

// mapSelectionToBase maps surviving and replaced lines onto the base. A
// surplus run on the current side has no corresponding committed line.
func mapSelectionToBase(base, current string, start, end int) (int, int, bool) {
	oldEnd, newEnd := len(gitTextLines(base)), len(gitTextLines(current))
	start, end = max(start, 0), min(end, newEnd)
	if start >= end || oldEnd == 0 {
		return 0, 0, false
	}
	first, last := oldEnd, 0
	oldPos, newPos := 0, 0
	match := func(old, next, count int) {
		lo, hi := max(start, next), min(end, next+count)
		if lo < hi {
			first, last = min(first, old+lo-next), max(last, old+hi-next)
		}
	}
	for _, h := range gitx.LineChanges(base, current) {
		match(oldPos, newPos, h.Start-newPos)
		match(h.BaseStart, h.Start, min(h.BaseCount, h.Count))
		oldPos, newPos = h.BaseStart+h.BaseCount, h.Start+h.Count
	}
	match(oldPos, newPos, min(oldEnd-oldPos, newEnd-newPos))
	return first, last, first < last
}

func (w *Workbench) openSelectionHistory(t *docTab) {
	if t == nil {
		w.toast(locales.GitFileUnavailable())
		return
	}
	target := w.gitFileTarget(t.path, false, t)
	if target.reason != "" || t.kind != kindText || t.st == nil {
		w.toast(unavailableGitText(target))
		return
	}
	rs := target.repo
	if rs == nil || rs.repo == nil {
		w.toast(locales.GitFileOutsideRepo())
		return
	}
	start, end, _ := editorLineRange(t.st)
	snapshot := t.st.Buffer.Snapshot()
	head := rs.status.Head
	headPath := w.blameIdentity(t).headPath()
	s := w.tabFor(gitSelectionHistoryPath)
	if s == nil {
		s = &docTab{id: w.nextID, group: t.group, path: gitSelectionHistoryPath, kind: kindSelectionHistory,
			selectionHistory: &gitSelectionHistory{split: theme.GitSelectionListRatio}}
		w.nextID++
		w.tabs = append(w.tabs, s)
	}
	d := s.selectionHistory
	d.run++
	d.loading, d.err, d.diff = true, nil, nil
	d.repo, d.repoGen, d.file, d.head = rs, rs.gen, target.rel, head
	d.selectedStart, d.selectedEnd = start, end
	w.activate(s.id, true)
	repo, ctx, run, gen := rs.repo, rs.ctx, d.run, rs.gen
	if ctx == nil {
		ctx = context.Background()
	}
	fallback := w.fallbackEncoding()
	go func() {
		base, commits, first, last, err := readSelectionHistory(ctx, repo, head, headPath, snapshot.String(), start, end, fallback)
		w.updateRepo(rs, gen, func() {
			if !w.hasTab(s) || d.run != run {
				return
			}
			if rs.status.Head != head {
				err = fmt.Errorf("%s", locales.GitSelectionHistoryHeadChanged())
			}
			d.loading, d.err = false, err
			d.headText, d.start, d.end = base, first, last
			d.setCommits(commits)
		})
	}()
}

func readSelectionHistory(ctx context.Context, repo *gitx.Repo, head, rel, text string, start, end int, fallback document.Encoding) (string, []gitx.LogCommit, int, int, error) {
	uncommitted := func() error { return fmt.Errorf("%s", locales.GitSelectionHistoryUncommitted()) }
	if head == "" {
		return "", nil, 0, 0, uncommitted()
	}
	base, isText, err := showHistoryText(ctx, repo, head, rel, fallback)
	if historyIsMissing(err) {
		return "", nil, 0, 0, uncommitted()
	}
	if err != nil {
		return "", nil, 0, 0, err
	}
	if !isText {
		return "", nil, 0, 0, fmt.Errorf("%s", locales.DiffNotText())
	}
	first, last, ok := mapSelectionToBase(base, text, start, end)
	if !ok {
		return "", nil, 0, 0, uncommitted()
	}
	commits, err := repo.LineHistory(ctx, rel, first, last, 0)
	if err != nil {
		return "", nil, 0, 0, err
	}
	currentHead, err := repo.ResolveRev(ctx, "HEAD")
	if err != nil {
		return "", nil, 0, 0, err
	}
	if currentHead != head {
		return "", nil, 0, 0, fmt.Errorf("%s", locales.GitSelectionHistoryHeadChanged())
	}
	return base, commits, first, last, nil
}

func (d *gitSelectionHistory) setCommits(commits []gitx.LogCommit) {
	first, last := d.list.Visible()
	key := d.list.Key
	if len(commits) > 0 && key != nil && last >= first && first >= 0 && first < len(d.commits) {
		anchor := key(first)
		if first >= len(commits) || anchor != commits[first].Hash || key(0) != commits[0].Hash {
			target := slices.IndexFunc(commits, func(cm gitx.LogCommit) bool { return cm.Hash == anchor })
			if target < 0 {
				target = min(first, len(commits)-1)
			}
			if d.scroll.Y <= 0 {
				target = 0
			}
			d.list.ScrollTo(target, ui.Start)
		}
	}
	chosen := slices.IndexFunc(commits, func(cm gitx.LogCommit) bool { return d.selection.Has(cm.Hash) })
	if chosen < 0 && len(commits) > 0 {
		chosen = 0
	}
	d.selection.Clear()
	if chosen >= 0 {
		d.selection.Add(commits[chosen].Hash)
		keyboardRows(&d.list)
		d.list.Choose(chosen)
	}
	d.commits = commits
}

func (w *Workbench) selectionHistoryView(c *ui.Context, p *theme.Palette, t *docTab) {
	d := t.selectionHistory
	first, last := d.selectedStart+1, d.selectedEnd
	title := locales.GitSelectionHistoryLine(d.file, first)
	if first < last {
		title = locales.GitSelectionHistoryRange(d.file, first, last)
	}
	ui.Column(c.Key("selection-history")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		ui.Text(c, title).FontSize(theme.FontUI).TextColor(p.Text2).SingleLine().Padding(theme.Space8)
		repoInvalid := d.repoGen != w.git.gen
		if d.repo != nil {
			repoInvalid = !w.git.repoValid(d.repo, d.repoGen)
		}
		switch {
		case repoInvalid:
			ui.Text(c, locales.GitNotRepoTitle()).TextColor(p.Text2).Padding(theme.Space8)
		case d.loading:
			ui.Text(c, locales.GitLoading()).TextColor(p.Text2).Padding(theme.Space8)
		case d.err != nil:
			ui.Text(c, gitMessage(d.err)).TextColor(p.Deleted).Padding(theme.Space8)
		case len(d.commits) == 0:
			ui.Text(c, locales.GitNoCommits()).TextColor(p.Text2).Padding(theme.Space8)
		default:
			ui.SplitPercent(c.Key("selection-history-split"), &d.split, func() {
				w.selectionHistoryCommits(c, p, d)
			}, func() {
				w.selectionHistoryDiff(c, p, t, d)
			}).Grow(1).MinHeight(0).SplitReset(theme.GitSelectionListRatio)
		}
	})
}

func (w *Workbench) selectionHistoryCommits(c *ui.Context, p *theme.Palette, d *gitSelectionHistory) {
	commits := d.commits
	listTheme(c, p).Children(func() {
		ui.List(c.Key("selection-history-commits"), &d.list, len(commits)).Grow(1).MinHeight(0).
			ItemKey(func(i int) any { return commits[i].Hash }).Selection(&d.selection).
			TrackScroll(&d.scroll).Padding(0, theme.ScrollbarGutter, 0, 0).Rows(func(row ui.ListRow) {
			selectionHistoryCommitRow(row, p, commits[row.Index])
		})
	})
}

func selectionHistoryCommitRow(row ui.ListRow, p *theme.Palette, cm gitx.LogCommit) {
	c := row.Context
	color := p.Text
	if row.Selected() {
		color = p.AccentText
	}
	ui.Column(c.Key("selection-history-commit-"+cm.Hash)).Padding(theme.Space4, theme.Space8).
		AlignItems(ui.Stretch).Cursor(ui.CursorPointer).Label(cm.Subject).Tooltip(commitTooltip(cm, c.Now())).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(theme.Space6).Children(func() {
			ui.Text(c, cm.Subject).FontSize(theme.FontUI).TextColor(color).SingleLine().MinWidth(0).Grow(1)
			ui.Text(c, cm.Short).Font(theme.CodeFont).FontSize(theme.FontCaption).TextColor(p.Text3).Shrink(0)
		})
		ui.Text(c, locales.GitLogDetailAuthor(cm.Author, historyDisplayDate(cm.When))).
			FontSize(theme.FontCaption).TextColor(color).SingleLine()
	})
}

func (w *Workbench) selectionHistoryDiff(c *ui.Context, p *theme.Palette, t *docTab, d *gitSelectionHistory) {
	for i, cm := range d.commits {
		if !d.selection.Has(cm.Hash) {
			continue
		}
		if d.diff == nil || d.diff.hash != cm.Hash {
			d.diff = w.loadHistoryDiffFor(d.repo, cm.Hash, cm.Path, d.headText, d.start, d.end, func(out *historyDiff) bool {
				return w.hasTab(t) && d.diff == out
			})
		}
		w.historyDiffView(c.Key("selection-history-diff-"+strconv.Itoa(i)), p, d.diff)
		return
	}
}
