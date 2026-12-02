package app

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

type branchPicker struct {
	open, loading   bool
	repo            *repoState
	repoGen         uint64
	text, built     string
	input           ui.Handle
	sel, subSel     int
	list            ui.ListState
	branches        []gitx.Branch
	tags            []gitx.Tag
	remotes         []gitx.Remote
	hostingDefaults map[string]string
	recent          []string
	collapsed       map[string]bool
	sub             branchItem
	err             string
	gen             uint64
}

type branchItem struct {
	id, group, header, remote string
	branch                    gitx.Branch
	tag                       gitx.Tag
	hl                        []int
}

func (it branchItem) name() string {
	if it.tag.Name != "" {
		return it.tag.Name
	}
	return it.branch.Name
}

func (it branchItem) ref() string {
	switch {
	case it.tag.Name != "":
		return "refs/tags/" + it.tag.Name
	case it.branch.Remote:
		return "refs/remotes/" + it.branch.Name
	default:
		return "refs/heads/" + it.branch.Name
	}
}

func branchLabel(st gitx.Status) string {
	if st.Detached || st.Branch == "" {
		return st.Head[:min(7, len(st.Head))]
	}
	return st.Branch
}

func branchDisplayLabel(st gitx.Status) string {
	if st.Detached && st.Operation.Kind == gitx.OpRebase {
		return locales.GitRebaseBranch(nonempty(st.Operation.Head, branchLabel(st)))
	}
	return branchLabel(st)
}

func (w *Workbench) branchRepo() *repoState {
	b := &w.branches
	if b.repo != nil && w.git.repoValid(b.repo, b.repoGen) {
		return b.repo
	}
	return w.git.repoState
}

func (w *Workbench) toggleBranches() {
	w.toggleBranchesFor(w.statusRepo())
}

func (w *Workbench) toggleBranchesFor(rs *repoState) {
	b := &w.branches
	if b.open {
		b.open = false
		return
	}
	if rs == nil {
		rs = w.git.repoState
	}
	w.repoPicker.open = false
	b.open, b.text, b.built, b.sel, b.err = true, "", "", -1, ""
	b.repo, b.repoGen = rs, 0
	if rs != nil {
		b.repoGen = rs.gen
	}
	b.sub = branchItem{}
	b.list.ScrollTo(0, ui.Start)
	b.collapsed = map[string]bool{"tags": true}
	w.loadBranches()
}

func (w *Workbench) loadBranches() {
	b, g := &w.branches, &w.git
	rs := w.branchRepo()
	b.gen++
	b.loading = (rs == g.repoState && g.opening) || (rs != nil && rs.repo != nil)
	if rs == nil || rs.repo == nil {
		return
	}
	seq, gen, repo, ctx := b.gen, rs.gen, rs.repo, rs.ctx
	go func() {
		branches, tags, remotes, recent, err := readBranchPicker(ctx, repo)
		defaults, defaultErrs := readHostingDefaults(ctx, repo, remotes, branches)
		w.updateRepo(rs, gen, func() {
			if seq != b.gen || !b.open || w.branchRepo() != rs {
				return
			}
			b.loading = false
			if err != nil {
				b.err = gitMessage(err)
				return
			}
			b.err = ""
			for _, readErr := range defaultErrs {
				w.logf(outputGit, true, locales.OutputGitCommandFailed("rev-parse", gitMessage(readErr)))
			}
			b.applyBranchPickerRows(branches, tags, remotes, recent, defaults)
		})
	}()
}

func (b *branchPicker) applyBranchPickerRows(branches []gitx.Branch, tags []gitx.Tag, remotes []gitx.Remote, recent []string, defaults map[string]string) {
	old := b.branchItems()
	first, _ := b.list.Visible()
	selected := ""
	if b.sel >= 0 && b.sel < len(old) {
		selected = old[b.sel].id
	}
	b.branches, b.tags, b.remotes, b.recent, b.hostingDefaults = branches, tags, remotes, recent, defaults
	next := b.branchItems()
	b.sel = slices.IndexFunc(next, func(it branchItem) bool { return it.id == selected })
	if first >= 0 && first < len(old) {
		if row := slices.IndexFunc(next, func(it branchItem) bool { return it.id == old[first].id }); row >= 0 && row != first {
			b.list.ScrollTo(row, ui.Start)
		}
	}
}

func readBranchPicker(ctx context.Context, repo *gitx.Repo) ([]gitx.Branch, []gitx.Tag, []gitx.Remote, []string, error) {
	branches, err := repo.Branches(ctx)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	tags, err := repo.Tags(ctx)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	remotes, err := repo.Remotes(ctx)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	recent, err := repo.RecentBranches(ctx, 5)
	return branches, tags, remotes, recent, err
}

// splitRemoteBranch uses the longest configured remote name for refs with slashes.
func splitRemoteBranch(ref string, remotes []gitx.Remote) (remote, branch string) {
	ref = strings.TrimPrefix(ref, "refs/remotes/")
	for _, r := range remotes {
		if len(r.Name) > len(remote) && strings.HasPrefix(ref, r.Name+"/") {
			remote = r.Name
		}
	}
	if remote != "" {
		return remote, strings.TrimPrefix(ref, remote+"/")
	}
	remote, branch, _ = strings.Cut(ref, "/")
	return remote, branch
}

func (b *branchPicker) branchItems() []branchItem {
	var items []branchItem
	query := strings.TrimSpace(b.text)
	add := func(id, label string, children []branchItem) {
		var matches []branchItem
		for _, it := range children {
			hl, _, ok := fuzzy(query, it.name())
			if ok {
				it.group, it.id, it.hl = id, id+":"+it.name(), hl
				matches = append(matches, it)
			}
		}
		if len(matches) > 0 {
			items = append(items, branchItem{id: id, group: id, header: label})
			if !b.collapsed[id] || query != "" {
				items = append(items, matches...)
			}
		}
	}
	local := make(map[string]branchItem)
	var locals, recent, tags []branchItem
	remote := make(map[string][]branchItem)
	for _, br := range b.branches {
		it := branchItem{branch: br}
		if br.Remote {
			it.remote, _ = splitRemoteBranch(br.Name, b.remotes)
			remote[it.remote] = append(remote[it.remote], it)
		} else {
			local[br.Name] = it
			locals = append(locals, it)
		}
	}
	for _, name := range b.recent {
		if it, ok := local[name]; ok && !it.branch.Current && len(recent) < 5 {
			recent = append(recent, it)
		}
	}
	add("recent", locales.GitBranchRecent(), recent)
	add("local", locales.BranchLocal(), locals)
	var remoteNames []string
	for name, group := range remote {
		if slices.ContainsFunc(group, func(it branchItem) bool {
			_, _, ok := fuzzy(query, it.name())
			return ok
		}) {
			remoteNames = append(remoteNames, name)
		}
	}
	sort.Strings(remoteNames)
	if len(remoteNames) != 0 {
		items = append(items, branchItem{id: "remotes", group: "remotes", header: locales.BranchRemote()})
	}
	if !b.collapsed["remotes"] || query != "" {
		for _, name := range remoteNames {
			add("remote:"+name, locales.GitBranchGroup(name), remote[name])
		}
	}
	for _, tag := range b.tags {
		tags = append(tags, branchItem{tag: tag})
	}
	add("tags", locales.GitBranchTags(), tags)
	return items
}

func (b *branchPicker) move(items []branchItem, step int) {
	n, at := len(items), b.sel
	if at < 0 && step < 0 {
		at = 0
	}
	for i := 1; i <= n; i++ {
		next := ((at+step*i)%n + n) % n
		if items[next].header == "" {
			b.sel = next
			b.list.ScrollIntoView(next)
			return
		}
	}
}

func (w *Workbench) branchPanel(c *ui.Context, p *theme.Palette, entry ui.Element) {
	b := &w.branches
	if !b.open {
		return
	}
	items := b.branchItems()
	if b.built != b.text {
		b.built, b.sel = b.text, -1
	}
	if b.sel >= len(items) || b.sel < 0 || items[b.sel].header != "" {
		b.sel = slices.IndexFunc(items, func(it branchItem) bool { return it.header == "" })
	}
	ui.Overlay(c, func() {
		panel := ui.Column(c.Key("branch-popup")).AttachTo(entry, ui.AnchorBottomStart, ui.AnchorTopStart).
			Width(theme.BranchPickerWidth).AlignItems(ui.Stretch).Background(p.Elev).Border(theme.Hairline, p.Line).
			Radius(theme.RadiusXL).Clip().Role(ui.RoleDialog).Label(locales.TitleSwitchBranch())
		theme.ShadowPopover.On(panel, p)
		panel.Children(func() {
			if b.sub.id != "" {
				w.branchSubmenu(c, p, panel)
			} else {
				w.branchInput(c, p, items)
				w.branchActions(c, p)
				ui.Box(c).Height(theme.Hairline).Background(p.Line)
				w.branchList(c, p, items)
			}
		})
		if panel.PressedOutside() {
			b.open = false
		} else if panel.OverlayShortcut(0, ui.KeyEscape) {
			if b.sub.id == "" {
				b.open = false
			} else {
				b.sub = branchItem{}
				b.input.Focus(c)
			}
		}
	})
}

func (w *Workbench) branchInput(c *ui.Context, p *theme.Palette, items []branchItem) {
	b := &w.branches
	ui.Row(c).Height(theme.OmniInputHeight).Padding(0, theme.Space12).Gap(theme.Space8).Children(func() {
		ui.Icon(c, icons.Search).FontSize(theme.IconSize).TextColor(p.Text3)
		ph := locales.BranchPlaceholder()
		in := ui.TextInputBase(c.Key("branch-input"), &b.text).Bind(&b.input).Grow(1).MinWidth(0).
			FontSize(theme.FontBody).TextColor(p.Text).Placeholder(ph).PlaceholderColor(p.Text3).Label(ph).AutoFocus()
		in.OnShortcut(0, ui.KeyDown, func() { b.move(items, 1) }).
			OnShortcut(0, ui.KeyUp, func() { b.move(items, -1) }).
			OnSubmit(func() {
				if b.sel >= 0 && b.sel < len(items) {
					w.chooseBranch(items[b.sel])
				}
			})
		in.OnTextKey(func(key ui.TextKey) bool {
			if key.Key == ui.KeyRight && key.Mods == 0 && b.sel >= 0 && b.sel < len(items) {
				b.sub, b.subSel = items[b.sel], -1
				return true
			}
			return false
		})
	})
}

func (w *Workbench) branchList(c *ui.Context, p *theme.Palette, items []branchItem) {
	b := &w.branches
	rs := w.branchRepo()
	if len(items) == 0 {
		msg := locales.BranchNone()
		switch {
		case b.loading && ((rs != nil && rs.repo != nil) || (rs == w.git.repoState && w.git.opening)):
			msg = locales.BranchLoading()
		case b.err != "":
			msg = b.err
		case rs != nil && rs.readErr != "":
			msg = rs.readErr
		case rs == w.git.repoState && w.git.failMsg != "":
			msg = w.git.failMsg
		case rs == nil || rs.repo == nil:
			msg = locales.GitNotRepoTitle()
		}
		ui.Text(c, msg).FontSize(theme.FontUI).TextColor(p.Text3).Padding(theme.Space10, theme.Space14)
		return
	}
	ui.List(c.Key("branch-list"), &b.list, len(items)).ItemKey(func(i int) any { return items[i].id }).
		MaxHeight(theme.BranchListMax).Padding(theme.Space4, theme.ScrollbarGutter, theme.Space4, theme.Space4).
		Label(locales.TitleSwitchBranch()).Rows(func(row ui.ListRow) {
		it := items[row.Index]
		if it.header != "" {
			w.branchHeader(row.Context, p, it)
		} else {
			w.branchRow(row, p, it)
		}
	})
}

func (w *Workbench) branchHeader(c *ui.Context, p *theme.Palette, it branchItem) {
	b := &w.branches
	icon := icons.ChevronDown
	if b.collapsed[it.group] && strings.TrimSpace(b.text) == "" {
		icon = icons.ChevronRight
	}
	e := branchMenuButton(c.Key(it.id), p, menuEntry{Label: it.header, Icon: icon})
	e.OnClick(func() {
		b.collapsed[it.group] = !b.collapsed[it.group]
		b.sel = -1
		b.input.Focus(c)
	})
}

func (w *Workbench) branchRow(row ui.ListRow, p *theme.Palette, it branchItem) {
	c, b := row.Context, &w.branches
	name, icon, subject, when := it.name(), icons.Branch, it.branch.Subject, it.branch.When
	switch {
	case it.tag.Name != "":
		icon, subject, when = icons.Pin, it.tag.Subject, it.tag.When
	case it.branch.Current:
		icon = icons.Check
	case it.branch.Remote:
		icon = icons.Remote
	}
	selected := row.Index == b.sel
	e := ui.Row(c.Key("branch-row")).Height(theme.OmniRowHeight).Padding(0, theme.Space4).Gap(theme.Space2).
		Radius(theme.RadiusM).AlignItems(ui.Center).Selected(selected)
	if row.Hovered() {
		e.Background(p.Hover)
	}
	if selected {
		e.Background(p.Select)
	}
	if !when.IsZero() {
		e.Tooltip(locales.GitBranchTip(subject, relTime(when, time.Now())))
	}
	rs := w.branchRepo()
	integrationBlocked := rs != nil && rs.integrationBlocked()
	writeBlocked := rs != nil && rs.writeBlocked()
	if integrationBlocked && !it.branch.Current {
		e.Tooltip(locales.GitOperationInProgress())
	}
	e.Children(func() {
		disabled := !it.branch.Current && (integrationBlocked || writeBlocked || it.tag.Name != "" && it.tag.Commit == "")
		r := ui.ButtonBase(c.Key("checkout")).Row().Grow(1).MinWidth(0).Justify(ui.Start).Gap(theme.Space8).
			FontSize(theme.FontUI).TextColor(p.Text).Label(name)
		setButtonDisabled(r, disabled).OnClick(func() { w.chooseBranch(it) })
		r.Children(func() {
			color := p.Text
			if selected && !it.branch.Current {
				color = p.AccentText
			}
			iconColor := color
			if it.branch.Current {
				iconColor = p.AccentText
			}
			ui.Icon(c, icon).FontSize(theme.IconSize).TextColor(iconColor).Shrink(0)
			ui.RichText(c, highlight(name, it.hl, p)...).TextColor(color).SingleLine().MinWidth(0).Shrink(1)
			ui.Spacer(c)
			if br := it.branch; !br.Remote && br.Upstream != "" {
				ui.Text(c, locales.GitBranchCounts(br.Ahead, br.Behind)).FontSize(theme.FontSmall).TextColor(color).SingleLine()
			}
			if it.branch.Gone {
				ui.Icon(c, icons.Warning).FontSize(theme.IconSmall).TextColor(p.Deleted).Tooltip(locales.GitBranchGone())
			}
		})
		IconButton{Icon: icons.ChevronRight, Label: locales.GitBranchActions(name), Size: Compact}.
			Build(c.Key("actions")).OnClick(func() { b.sub, b.subSel = it, -1 })
	})
}
