package app

import (
	"context"
	"errors"
	"path/filepath"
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

func (g *gitState) submoduleActionDisabled() (bool, string) {
	if g.remote != nil && g.remote.kind == remoteSubmoduleUpdate {
		return true, locales.GitSubmoduleUpdating()
	}
	if g.writeBlocked() {
		return true, locales.GitSubmoduleWriteInProgress()
	}
	return false, ""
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
	g := &w.git
	if g.submodulesCancel != nil {
		g.submodulesCancel()
		g.submodulesCancel = nil
	}
	repo, gen, ctx := g.repo, g.gen, g.ctx
	if repo == nil || ctx == nil {
		return
	}
	g.submodulesGen++
	sGen := g.submodulesGen
	subCtx, cancel := context.WithCancel(ctx)
	g.submodulesCancel = cancel
	go func() {
		defer cancel()
		modules, err := repo.Submodules(subCtx)
		w.update(func() {
			w.applySubmodules(gen, sGen, modules, err)
		})
	}()
}

func (w *Workbench) applySubmodules(gen, sGen uint64, modules []gitx.Submodule, err error) {
	g := &w.git
	if gen != g.gen || sGen != g.submodulesGen {
		return
	}
	g.submodulesCancel = nil
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		w.logf(outputGit, true, locales.OutputGitCommandFailed("submodule status", gitMessage(err)))
		return
	}
	g.submodules = modules
	g.submodulesLoaded = true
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
	if g.repo == nil {
		return false
	}
	gitDir := g.absPath(".git")
	if rel, err := filepath.Rel(g.real, g.repo.GitDir()); err == nil && filepath.IsLocal(rel) {
		gitDir = g.absPath(filepath.ToSlash(rel))
	}
	wsBase, _ := g.pathAnchor()
	for _, ch := range changes {
		if ch.Op == workspace.Degraded {
			continue
		}
		for _, p := range []string{ch.Path, ch.OldPath} {
			if p != "" && filepath.Base(p) == ".gitmodules" && g.pathChangeAffectsRepo(p, wsBase, gitDir) {
				return true
			}
		}
	}
	return false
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
	g := &w.git
	abs := g.absPath(relPath)
	for _, r := range g.discovery.Repos {
		if fsutil.EqualPath(r.Root, abs) {
			return r, true
		}
	}
	if g.repo != nil {
		if realAbs, err := g.repo.Abs(relPath); err == nil && !fsutil.EqualPath(realAbs, abs) {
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
	if r, ok := w.findSubmoduleRepo(f.Path); ok {
		w.chooseRepoEntry(r)
		return
	}
	for _, m := range w.git.submodules {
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
	g := &w.git
	if g.repo == nil || g.writeBlocked() {
		return
	}
	opts := gitx.SubmoduleUpdateOptions{
		Paths:     slices.Clone(o.Paths),
		Init:      o.Init,
		Recursive: o.Recursive,
	}
	root, shell := g.repo.Root(), w.goos
	argv := g.repo.SubmoduleUpdateCommandLine(opts)
	command := submoduleCommandName(argv, shell)
	authLine := shellLine(argv, shell)
	w.startGitRemote(remoteSubmoduleUpdate, command, false, func(ctx context.Context, repo *gitx.Repo, progress func(string)) error {
		return repo.SubmoduleUpdate(ctx, opts, progress)
	}, func(err error) {
		w.finishSubmoduleUpdate(root, command, authLine, err)
	})
}

func (w *Workbench) finishSubmoduleUpdate(root, command, authLine string, err error) {
	w.loadSubmodules()
	w.scheduleDiscoverRepos()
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
	g := &w.git
	if g.repo == nil || g.writeBlocked() {
		return
	}
	cloned := slices.Clone(paths)
	command := submoduleSyncCommandName(cloned, recursive, w.goos)
	w.startGitMutation(command, false, func(ctx context.Context, repo *gitx.Repo) error {
		return repo.SubmoduleSync(ctx, cloned, recursive)
	}, func(err error) {
		w.loadSubmodules()
		if err != nil {
			w.gitFailed(err, command)
			return
		}
		w.toast(locales.GitSubmoduleSynced())
	})
}
