package app

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

type gitGutterPopup struct {
	tab                          *docTab
	repo                         *repoState
	baseBuffer, workingBuffer    *editor.Buffer
	base, working, restored, old string
	baseVer, workingVer          uint64
	hunk                         editor.DiffHunk
	justOpened                   bool
}

func gutterHunkAt(hunks []editor.DiffHunk, line, lineCount int) int {
	for i, h := range hunks {
		if h.NewStart <= line && line < h.NewEnd ||
			h.NewStart == h.NewEnd && min(h.NewStart, lineCount-1) == line {
			return i
		}
	}
	return -1
}

func gutterStageSelection(hunks []gitx.Hunk, mark gitx.LineSelection, index, removed string) []gitx.LineSelection {
	var selections []gitx.LineSelection
	for _, h := range hunks {
		end := h.Start + h.Count
		if mark.NewStart == mark.NewEnd {
			if h.Count == 0 && mark.NewStart == h.Start {
				lines, deleted := gitTextLines(index), gitTextLines(removed)
				if len(deleted) == 0 {
					continue
				}
				for at := h.BaseStart; at+len(deleted) <= h.BaseStart+h.BaseCount; at++ {
					if slices.Equal(lines[at:at+len(deleted)], deleted) {
						selections = append(selections, gitx.LineSelection{OldStart: at, OldEnd: at + len(deleted)})
						break
					}
				}
			}
			continue
		}
		start, end := max(h.Start, mark.NewStart), min(end, mark.NewEnd)
		if start >= end {
			continue
		}
		sel := gitx.LineSelection{NewStart: start, NewEnd: end}
		if start == h.Start && end == h.Start+h.Count {
			sel.OldStart, sel.OldEnd = h.BaseStart, h.BaseStart+h.BaseCount
		}
		selections = append(selections, sel)
	}
	return selections
}

func (w *Workbench) gutterClick(t *docTab, line int) {
	w.readGutterChange(t, line, func(change *gitGutterPopup) {
		if change != nil {
			w.openGutterChange(change)
			return
		}
		b := t.st.Buffer
		start, end := b.Offset(editor.Pos{Line: line}), b.Len()
		if line+1 < b.LineCount() {
			end = b.Offset(editor.Pos{Line: line + 1})
		}
		t.st.Select(start, end)
	})
}

func (w *Workbench) readGutterChange(t *docTab, line int, done func(*gitGutterPopup)) {
	st := t.st
	if st == nil || st.DiffBase == nil {
		return
	}
	w.gen++
	t.gutterGen = w.gen
	gen := t.gutterGen
	base, buf := st.DiffBase, st.Buffer
	rs := t.baseRepo
	if rs == nil {
		rs = w.git.repoFor(t.path)
	}
	change := &gitGutterPopup{tab: t, repo: rs, baseBuffer: base, workingBuffer: buf, base: base.String(), working: buf.String(), baseVer: base.Version(), workingVer: buf.Version(), justOpened: true}
	go func() {
		d := editor.DiffState{Old: editor.NewBuffer(change.base), New: editor.NewBuffer(change.working), Editable: true}
		hunks := d.Hunks()
		i := gutterHunkAt(hunks, line, d.New.LineCount())
		if i >= 0 {
			change.hunk = hunks[i]
			start, end := lineRangeOffset(d.Old, change.hunk.OldStart), lineRangeOffset(d.Old, change.hunk.OldEnd)
			change.old = change.base[start:end]
			revertViewerHunk(&d, i)
			change.restored = d.New.String()
		}
		w.update(func() {
			if !w.hasTab(t) || t.gutterGen != gen || t.st != st || !change.current() {
				return
			}
			if i < 0 {
				done(nil)
			} else {
				done(change)
			}
		})
	}()
}

func lineRangeOffset(b *editor.Buffer, line int) int {
	if line >= b.LineCount() {
		return b.Len()
	}
	return b.Offset(editor.Pos{Line: line})
}

func (g *gitGutterPopup) current() bool {
	st := g.tab.st
	return st != nil && st.DiffBase == g.baseBuffer && st.Buffer == g.workingBuffer &&
		st.DiffBase.Version() == g.baseVer && st.Buffer.Version() == g.workingVer
}

func (w *Workbench) openGutterChange(change *gitGutterPopup) {
	w.closePopupMenu()
	w.gitGutter = change
}

func (w *Workbench) closeGutterChange(c *ui.Context, change *gitGutterPopup, focus bool) {
	w.gitGutter = nil
	if focus {
		change.tab.editorHandle.Focus(c)
	}
}

func (w *Workbench) gitGutterView(c *ui.Context, p *theme.Palette) {
	g := w.gitGutter
	if g == nil {
		return
	}
	t := g.tab
	if !w.hasTab(t) || w.activeTabIn(t.group) != t || !g.current() || t.mdMode == mdModePreview || w.menu.ctx || w.menu.id != "" {
		w.gitGutter = nil
		return
	}
	bounds := t.editorHandle.Bounds(c)
	st := t.st
	line := min(g.hunk.NewStart, st.Buffer.LineCount()-1)
	top := float32(st.LineTop(line) - st.ScrollY())
	if top < 0 || top >= bounds.H {
		w.gitGutter = nil
		return
	}
	ui.Overlay(c, func() {
		anchor := ui.Box(c.Key("git-gutter-anchor")).Absolute().Left(bounds.X+theme.GitGutterOffset).
			Top(bounds.Y+top).Size(0, 0).PassThrough()
		panel := ui.Column(c.Key("git-gutter-popup")).AttachTo(anchor, ui.AnchorTopStart, ui.AnchorBottomStart).
			Gap(theme.Space4).Padding(theme.Space4).Radius(theme.RadiusL).Border(theme.Hairline, p.Line).
			Background(p.Elev).Role(ui.RoleGroup).Label(locales.GitChangeActions())
		escape := panel.OverlayShortcut(0, ui.KeyEscape)
		if escape || !g.justOpened && panel.PressedOutside() {
			w.closeGutterChange(c, g, escape)
			return
		}
		panel.Children(func() {
			w.gitGutterButtons(c, g)
			if g.old != "" {
				font := w.codeFont()
				ui.Scroll(c.Key("git-gutter-original")).MaxHeight(theme.GitGutterPreviewHeight).MaxWidth(theme.MenuMaxWidth).
					Padding(theme.Space4).Background(p.ErrSoft).Radius(theme.RadiusS).Children(func() {
					ui.Text(c, g.old).Font(font.Family).FontSize(font.Size).TextColor(p.Deleted).
						Label(locales.GitOriginalContent())
				})
			}
		})
		g.justOpened = false
	})
}

func (w *Workbench) gitGutterButtons(c *ui.Context, g *gitGutterPopup) {
	t, line := g.tab, g.hunk.NewStart
	st := t.st
	ui.Row(c).Gap(theme.Space2).Children(func() {
		button := func(key string, icon *ui.SVG, label, action string, disabled, danger bool, do func()) ui.Element {
			return IconButton{Icon: icon, Label: label, Keys: w.shortcut(action), Disabled: disabled, Danger: danger}.
				Build(c.Key(key)).OnClick(do)
		}
		prev := button("prev", icons.ChevronUp, locales.GitPrevChange(), "git.prevChange", false, false, func() {
			w.moveGutterChange(t, line, editor.PreviousHunk)
		})
		if g.justOpened {
			prev.Focus(ui.FocusOptions{PreventScroll: true})
		}
		button("next", icons.ChevronDown, locales.GitNextChange(), "git.nextChange", false, false, func() {
			w.moveGutterChange(t, line, editor.NextHunk)
		})
		button("revert", icons.Discard, locales.GitRollbackHunk(), "git.rollback", st.ReadOnly, true, func() {
			w.revertGutterChange(g)
			w.closeGutterChange(c, g, true)
		})
		rs := g.repo
		if rs == nil {
			rs = w.git.repoFor(t.path)
		}
		button("stage", icons.Add, locales.GitStageHunk(), "git.stageHunk", rs == nil || rs.busy, false, func() {
			w.stageGutterChange(g)
			w.closeGutterChange(c, g, true)
		})
		button("diff", icons.Diff, locales.GitShowDiff(), "", false, false, func() {
			w.gitGutter = nil
			w.openDiffFor(rs, diffWorking, t.path, line)
		})
		button("copy", icons.Copy, locales.GitCopyOriginal(), "", g.old == "", false, func() {
			w.services.WriteClipboard(g.old)
		})
	})
}

func (w *Workbench) moveGutterChange(t *docTab, line int, cmd editor.Command) {
	t.st.GoTo(editor.Pos{Line: min(line, t.st.Buffer.LineCount()-1)})
	if t.st.Run(cmd) {
		w.readGutterChange(t, t.st.CursorPos().Line, func(g *gitGutterPopup) {
			if g != nil {
				w.openGutterChange(g)
			}
		})
	}
}

func (w *Workbench) revertGutterChange(g *gitGutterPopup) {
	if !g.tab.st.ReadOnly && g.current() && g.working != g.restored {
		g.tab.st.Buffer.Edit(textEdit(g.working, g.restored))
	}
}

func (w *Workbench) stageGutterChange(g *gitGutterPopup) {
	rs := g.repo
	if rs == nil {
		rs = w.git.repoFor(g.tab.path)
	}
	req := gitLineRequest{file: g.tab.path, old: g.base, new: g.working, mode: diffWorking, action: stageLines,
		encoding: w.fallbackEncoding(), selection: hunkSelection(g.hunk), gutter: true, editable: true, gutterOld: g.old}
	w.applyGitLinesFor(rs, req, func() bool {
		return w.hasTab(g.tab) && g.tab.path == req.file && g.tab.st != nil
	}, func() { w.loadBase(g.tab) })
}
