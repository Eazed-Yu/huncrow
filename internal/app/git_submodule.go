package app

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/fsutil"
	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/internal/workspace"
	"github.com/Licoy/huncrow/locales"
)

const (
	actionGitUpdateSubmodules = "git.updateSubmodules"
	actionGitSyncSubmodules   = "git.syncSubmodules"
)

type submoduleBanner struct {
	show    bool
	warning bool
	message string
	action  string
	options gitx.SubmoduleUpdateOptions
}

func submoduleStateTags(s gitx.SubmoduleState) []string {
	var tags []string
	if s.CommitChanged {
		tags = append(tags, locales.GitSubmoduleTagCommitChanged())
	}
	if s.Modified {
		tags = append(tags, locales.GitSubmoduleTagModified())
	}
	if s.Untracked {
		tags = append(tags, locales.GitSubmoduleTagUntracked())
	}
	return tags
}

func submoduleTags(c *ui.Context, p *theme.Palette, tags []string, selected bool) {
	if len(tags) == 0 {
		return
	}
	ui.Row(c).Gap(theme.Space4).AlignItems(ui.Center).MinWidth(0).Shrink(2).Clip().Children(func() {
		for _, tag := range tags {
			bg, fg := p.Chrome, p.Text2
			if selected {
				bg, fg = p.Elev, p.Text
			}
			ui.Row(c).Height(theme.ThemeBadgeHeight).Padding(0, theme.Space5).AlignItems(ui.Center).
				Radius(theme.RadiusFull).Background(bg).Border(theme.Hairline, p.Line).Shrink(0).
				Label(tag).Tooltip(tag).Children(func() {
				ui.Text(c, tag).FontSize(theme.FontCount).TextColor(fg).SingleLine()
			})
		}
	})
}

func submoduleBannerSpec(modules []gitx.Submodule) submoduleBanner {
	var uninitPaths, outOfDatePaths []string
	for _, m := range modules {
		switch m.Status {
		case gitx.SubmoduleUninitialized:
			uninitPaths = append(uninitPaths, m.Path)
		case gitx.SubmoduleOutOfDate:
			outOfDatePaths = append(outOfDatePaths, m.Path)
		}
	}
	uninitCount, outCount := len(uninitPaths), len(outOfDatePaths)
	switch {
	case uninitCount > 0 && outCount > 0:
		return submoduleBanner{
			show:    true,
			warning: true,
			message: locales.GitSubmoduleBothHint(uninitCount, outCount),
			action:  locales.GitSubmoduleInitAndUpdate(),
			options: gitx.SubmoduleUpdateOptions{Init: true, Recursive: true},
		}
	case uninitCount > 0:
		return submoduleBanner{
			show:    true,
			message: locales.GitSubmoduleUninitializedHint(uninitCount),
			action:  locales.GitSubmoduleInitAndUpdate(),
			options: gitx.SubmoduleUpdateOptions{Paths: uninitPaths, Init: true, Recursive: true},
		}
	case outCount > 0:
		return submoduleBanner{
			show:    true,
			warning: true,
			message: locales.GitSubmoduleOutOfDateHint(outCount),
			action:  locales.GitSubmoduleUpdateAction(),
			options: gitx.SubmoduleUpdateOptions{Paths: outOfDatePaths, Recursive: true},
		}
	default:
		return submoduleBanner{}
	}
}

func (w *Workbench) gitSubmoduleHintBar(c *ui.Context, p *theme.Palette) {
	g := &w.git
	spec := submoduleBannerSpec(g.submodules)
	if !spec.show {
		return
	}
	bg, icon, iconColor := p.InfoSoft, icons.Info, p.Info
	if spec.warning {
		bg, icon, iconColor = p.WarnSoft, icons.Warning, p.Warning
	}
	disabled, disabledReason := g.submoduleActionDisabled()
	ui.Column(c.Key("git-submodule-hint")).Shrink(0).Margin(0, theme.Space10, theme.Space6, theme.Space10).
		Padding(theme.Space6, theme.Space8).Gap(theme.Space6).AlignItems(ui.Stretch).
		Background(bg).Border(theme.Hairline, p.Line).Radius(theme.RadiusL).
		Role(ui.RoleStatus).Children(func() {
		ui.Row(c).Gap(theme.Space6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon).FontSize(theme.IconSmall).TextColor(iconColor).Shrink(0)
			ui.Text(c, spec.message).FontSize(theme.FontSmall).TextColor(p.Text).
				Grow(1).MinWidth(0)
		})
		ui.Row(c).Gap(theme.Space6).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			kind := buttonSmallPrimary
			if disabled {
				kind = buttonSmallDisabled
			}
			// A disabled button does not receive tooltip hover in MyGo, so attach
			// the reason tooltip to its non-disabled wrapper while keeping CursorDefault on the button.
			wrap := ui.Row(c.Key("git-submodule-hint-btn-tip"))
			if disabled && disabledReason != "" {
				wrap.Tooltip(disabledReason)
			}
			wrap.Children(func() {
				btn := setButtonDisabled(textButton(c.Key("git-submodule-hint-action"), p, spec.action, kind), disabled)
				if disabledReason != "" {
					btn.Description(disabledReason)
				}
				btn.OnClick(func() { w.runSubmoduleUpdate(spec.options) })
			})
		})
	})
}

func (w *Workbench) loadSubmodules() {
	w.loadSubmodulesFor(w.git.repoState)
}

func (w *Workbench) loadSubmodulesFor(rs *repoState) {
	if rs == nil {
		return
	}
	if rs.submodulesCancel != nil {
		rs.submodulesCancel()
		rs.submodulesCancel = nil
	}
	repo, gen, ctx := rs.repo, rs.gen, rs.ctx
	if repo == nil || ctx == nil {
		return
	}
	rs.submodulesGen++
	sGen := rs.submodulesGen
	subCtx, cancel := context.WithCancel(ctx)
	rs.submodulesCancel = cancel
	go func() {
		defer cancel()
		modules, err := repo.Submodules(subCtx)
		w.updateRepo(rs, gen, func() {
			w.applySubmodulesFor(rs, gen, sGen, modules, err)
		})
	}()
}

func (w *Workbench) applySubmodules(gen, sGen uint64, modules []gitx.Submodule, err error) {
	w.applySubmodulesFor(w.git.repoState, gen, sGen, modules, err)
}

func (w *Workbench) applySubmodulesFor(rs *repoState, gen, sGen uint64, modules []gitx.Submodule, err error) {
	if rs == nil || gen != rs.gen || sGen != rs.submodulesGen {
		return
	}
	rs.submodulesCancel = nil
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		w.logf(outputGit, true, locales.OutputGitCommandFailed("submodule status", gitMessage(err)))
		return
	}
	rs.submodules = modules
	rs.submodulesLoaded = true
}

func gitmodulesStatusSig(files []gitx.FileStatus) string {
	for _, f := range files {
		if f.Path == ".gitmodules" {
			return string([]byte{f.Index, f.Worktree})
		}
	}
	return ""
}

func submoduleStatusSig(files []gitx.FileStatus) string {
	var entries []string
	for _, f := range files {
		if !f.Submodule {
			continue
		}
		flags := [2]byte{'0', '0'}
		if f.SubmoduleState.CommitChanged {
			flags[0] = '1'
		}
		if f.Conflict {
			flags[1] = '1'
		}
		entries = append(entries, f.Path+"\x00"+string(flags[:]))
	}
	if len(entries) == 0 {
		return ""
	}
	slices.Sort(entries)
	return strings.Join(entries, "\x01")
}

func changesAffectGitmodules(g *gitState, changes []workspace.Change) bool {
	return g.repoState.changesAffectGitmodules(g.discovery.Repos, changes)
}

func discoverySubmodulesChanged(prev, next gitx.Discovery) bool {
	extract := func(d gitx.Discovery) []gitx.DiscoveredRepo {
		var out []gitx.DiscoveredRepo
		for _, r := range d.Repos {
			if r.Kind == gitx.RepoSubmodule {
				out = append(out, r)
			}
		}
		return out
	}
	a, b := extract(prev), extract(next)
	if len(a) != len(b) {
		return true
	}
	for i := range a {
		if a[i].Rel != b[i].Rel || a[i].Initialized != b[i].Initialized ||
			a[i].NeedsConsent != b[i].NeedsConsent || !fsutil.EqualPath(a[i].Root, b[i].Root) {
			return true
		}
	}
	return false
}

func (w *Workbench) findSubmoduleRepo(relPath string) (gitx.DiscoveredRepo, bool) {
	return w.findSubmoduleRepoFor(w.git.repoState, relPath)
}

func (w *Workbench) findSubmoduleRepoFor(rs *repoState, relPath string) (gitx.DiscoveredRepo, bool) {
	g := &w.git
	if rs == nil {
		return gitx.DiscoveredRepo{}, false
	}
	abs := rs.absPath(relPath)
	for _, r := range g.discovery.Repos {
		if fsutil.EqualPath(r.Root, abs) {
			return r, true
		}
	}
	if rs.repo != nil {
		if realAbs, err := rs.repo.Abs(relPath); err == nil && !fsutil.EqualPath(realAbs, abs) {
			for _, r := range g.discovery.Repos {
				if fsutil.EqualPath(r.Root, realAbs) {
					return r, true
				}
			}
		}
	}
	return gitx.DiscoveredRepo{}, false
}

func (w *Workbench) openSubmoduleRepo(f gitx.FileStatus) {
	w.openSubmoduleRepoFor(w.git.repoState, f)
}

func (w *Workbench) openSubmoduleRepoFor(rs *repoState, f gitx.FileStatus) {
	if rs == nil {
		rs = w.git.repoState
	}
	if r, ok := w.findSubmoduleRepoFor(rs, f.Path); ok {
		w.chooseRepoEntry(r)
		return
	}
	for _, m := range rs.submodules {
		if m.Path == f.Path && m.Status == gitx.SubmoduleUninitialized {
			w.toast(locales.GitRepoSubmoduleInitFirst())
			return
		}
	}
	w.toast(locales.GitSubmoduleRepoUnavailable())
}

func submodulePathsFromFiles(files []gitx.FileStatus) []string {
	var paths []string
	for _, f := range files {
		if f.Submodule {
			paths = append(paths, f.Path)
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

func submoduleCommandName(argv []string, shell string) string {
	if len(argv) == 0 {
		return "submodule update"
	}
	return strings.TrimPrefix(shellLine(argv, shell), "git ")
}

func submoduleSyncCommandName(paths []string, recursive bool, shell string) string {
	args := []string{"submodule", "sync"}
	if recursive {
		args = append(args, "--recursive")
	}
	if len(paths) > 0 {
		args = append(args, "--")
		args = append(args, paths...)
	}
	return shellLine(args, shell)
}

func (w *Workbench) runSubmoduleUpdate(o gitx.SubmoduleUpdateOptions) {
	w.runSubmoduleUpdateFor(w.git.repoState, o)
}

func (w *Workbench) runSubmoduleUpdateFor(rs *repoState, o gitx.SubmoduleUpdateOptions) {
	if rs == nil || rs.repo == nil || rs.writeBlocked() {
		return
	}
	opts := gitx.SubmoduleUpdateOptions{
		Paths:     slices.Clone(o.Paths),
		Init:      o.Init,
		Recursive: o.Recursive,
	}
	root, shell := rs.repo.Root(), w.goos
	argv := rs.repo.SubmoduleUpdateCommandLine(opts)
	command := submoduleCommandName(argv, shell)
	authLine := shellLine(argv, shell)
	w.startGitRemoteFor(rs, remoteSubmoduleUpdate, command, false, func(ctx context.Context, repo *gitx.Repo, progress func(string)) error {
		return repo.SubmoduleUpdate(ctx, opts, progress)
	}, func(err error) {
		w.finishSubmoduleUpdateFor(rs, root, command, authLine, err)
	})
}

func (w *Workbench) finishSubmoduleUpdate(root, command, authLine string, err error) {
	w.finishSubmoduleUpdateFor(w.git.repoState, root, command, authLine, err)
}

func (w *Workbench) finishSubmoduleUpdateFor(rs *repoState, root, command, authLine string, err error) {
	w.loadSubmodulesFor(rs)
	w.scheduleDiscoverRepos()
	if rs == nil {
		return
	}
	switch {
	case err == nil:
		w.toast(locales.GitSubmoduleUpdated())
	case errors.Is(err, gitx.ErrAuthRequired):
		w.logf(outputGit, true, locales.OutputGitCommandFailed(command, gitMessage(err)))
		w.offerGitTerminal(root, authLine)
	default:
		w.gitFailed(err, command)
	}
}

func (w *Workbench) runSubmoduleSync(paths []string, recursive bool) {
	w.runSubmoduleSyncFor(w.git.repoState, paths, recursive)
}

func (w *Workbench) runSubmoduleSyncFor(rs *repoState, paths []string, recursive bool) {
	if rs == nil || rs.repo == nil || rs.writeBlocked() {
		return
	}
	cloned := slices.Clone(paths)
	command := submoduleSyncCommandName(cloned, recursive, w.goos)
	w.startGitMutationFor(rs, command, false, func(ctx context.Context, repo *gitx.Repo) error {
		return repo.SubmoduleSync(ctx, cloned, recursive)
	}, func(err error) {
		w.loadSubmodulesFor(rs)
		if err != nil {
			w.gitFailed(err, command)
			return
		}
		w.toast(locales.GitSubmoduleSynced())
	})
}
